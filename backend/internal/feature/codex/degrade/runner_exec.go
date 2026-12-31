package degrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

const codexDegradeDeliveryInstructions = "Follow the output format requested by the user. For HTML or SVG creation tasks, return a complete standalone HTML document without Markdown fences or external dependencies. For other tasks, answer directly in the requested format; do not wrap plain text or JSON in HTML. Do not use external tools or search."

type degradeExecOutcome struct {
	artifact      DegradeArtifact
	usage         *DegradeTokenUsage
	quota         *DegradeQuotaSnapshot
	responseModel string
	reroutedFrom  string
	errMsg        string
	cancelled     bool
}

func (e *Engine) runAccountSessionDegrade(
	jobCtx context.Context,
	job *degradeActiveJob,
	itemIdx int,
	acc spi.StoredAccount,
	snap DegradeBatch,
	beforeQuota *proto.Quota,
) degradeExecOutcome {
	itemCtx, cancelItem := context.WithTimeout(jobCtx, codexDegradeTotalTimeout)
	defer cancelItem()

	opened, err := e.deps.AppServer.OpenAccountSession(itemCtx, acc, appserver.AccountSessionOptions{})
	if err != nil {
		if jobCtx.Err() != nil {
			return degradeExecOutcome{cancelled: true}
		}
		return degradeExecOutcome{errMsg: e.formatDegradeError(jobCtx, acc, proto.DecodePayload(acc), proto.Credentials{}, "", err)}
	}
	reconcileCtx, cancelReconcile := e.reconcileContext(jobCtx)
	defer func() {
		opened.Close(reconcileCtx)
		cancelReconcile()
	}()

	var out degradeExecOutcome
	var latestRL *appserver.RateLimitsResult
	if snap.BenchmarkID == "modeltrace" {
		out, latestRL = e.runModelTraceInSession(itemCtx, jobCtx, job, itemIdx, opened, snap)
	} else {
		out, latestRL = e.runSinglePromptInSession(itemCtx, jobCtx, job, itemIdx, opened, snap)
	}
	if out.cancelled || out.errMsg != "" {
		return out
	}
	out.quota = e.resolvePostRunQuota(itemCtx, opened, beforeQuota, latestRL, snap.RefreshAfter)
	return out
}

func (e *Engine) runSinglePromptInSession(
	itemCtx, jobCtx context.Context,
	job *degradeActiveJob,
	itemIdx int,
	opened *appserver.OpenedAccountSession,
	snap DegradeBatch,
) (degradeExecOutcome, *appserver.RateLimitsResult) {
	progressFn := makeThrottledProgressEmitter(job, itemIdx)
	res, err := opened.Session.RunTurn(itemCtx, appserver.TurnRequest{
		Prompt:                snap.Prompt,
		Model:                 snap.Model,
		Effort:                snap.Effort,
		DeveloperInstructions: codexDegradeDeliveryInstructions,
		WorkspaceDir:          opened.WorkspaceDir,
		IdleTimeout:           appserver.TurnIdleTimeoutForEffort(snap.Effort),
		OnProgress:            progressFn,
	})
	usage := convertTokenUsage(res.Usage)
	if jobCtx.Err() != nil {
		return degradeExecOutcome{usage: usage, responseModel: res.ResponseModel, reroutedFrom: res.ReroutedFrom, cancelled: true}, res.RateLimits
	}
	if err != nil {
		errMsg := e.formatDegradeError(itemCtx, opened.Account, opened.Payload, opened.Creds, opened.CLI.BinaryPath, err)
		return degradeExecOutcome{usage: usage, responseModel: res.ResponseModel, reroutedFrom: res.ReroutedFrom, errMsg: errMsg}, res.RateLimits
	}
	return degradeExecOutcome{
		artifact:      DegradeArtifact{RawReply: res.Reply, HTML: ExtractDegradeHTML(res.Reply)},
		usage:         usage,
		responseModel: res.ResponseModel,
		reroutedFrom:  res.ReroutedFrom,
	}, res.RateLimits
}

func (e *Engine) runModelTraceInSession(
	itemCtx, jobCtx context.Context,
	job *degradeActiveJob,
	itemIdx int,
	opened *appserver.OpenedAccountSession,
	snap DegradeBatch,
) (degradeExecOutcome, *appserver.RateLimitsResult) {
	challenges := BuildModelTraceChallenges()
	artifact := DegradeArtifact{
		SubReplies:        make([]string, len(challenges)),
		SubExpectedCounts: make([]int, len(challenges)),
	}
	var combined strings.Builder
	var totalUsage *DegradeTokenUsage
	var responseModel, reroutedFrom string
	var latestRL *appserver.RateLimitsResult

	for rIdx, ch := range challenges {
		if jobCtx.Err() != nil {
			return degradeExecOutcome{artifact: artifact, usage: totalUsage, responseModel: responseModel, reroutedFrom: reroutedFrom, cancelled: true}, latestRL
		}
		if rIdx > 0 && !e.DegradeSkipJitter && e.deps.Svc.Host != nil && !e.deps.Svc.Host.SleepWithJitter(jobCtx, 500, 1200) {
			return degradeExecOutcome{artifact: artifact, usage: totalUsage, responseModel: responseModel, reroutedFrom: reroutedFrom, cancelled: true}, latestRL
		}
		upd := job.update(func(b *DegradeBatch) {
			b.Items[itemIdx].RoundIndex = rIdx + 1
			b.Items[itemIdx].TotalRounds = len(challenges)
			b.Items[itemIdx].Stage = "connecting"
		})
		_ = e.getStore().SaveBatch(&upd)

		roundCtx, cancelRound := context.WithTimeout(itemCtx, codexDegradeModelTraceRoundTimeout)
		res, err := opened.Session.RunTurn(roundCtx, appserver.TurnRequest{
			Prompt:                ch.PromptText,
			Model:                 snap.Model,
			Effort:                snap.Effort,
			DeveloperInstructions: codexDegradeDeliveryInstructions,
			WorkspaceDir:          opened.WorkspaceDir,
			IdleTimeout:           appserver.TurnIdleTimeoutForEffort(snap.Effort),
			OnProgress:            makeThrottledProgressEmitter(job, itemIdx),
		})
		cancelRound()

		totalUsage = mergeTokenUsage(totalUsage, convertTokenUsage(res.Usage))
		if res.ResponseModel != "" {
			responseModel = res.ResponseModel
		}
		if res.ReroutedFrom != "" {
			reroutedFrom = res.ReroutedFrom
		}
		if res.RateLimits != nil {
			latestRL = res.RateLimits
		}
		if jobCtx.Err() != nil {
			return degradeExecOutcome{artifact: artifact, usage: totalUsage, responseModel: responseModel, reroutedFrom: reroutedFrom, cancelled: true}, latestRL
		}
		if err != nil {
			detail := e.formatDegradeError(itemCtx, opened.Account, opened.Payload, opened.Creds, opened.CLI.BinaryPath, err)
			return degradeExecOutcome{
				artifact: artifact, usage: totalUsage, responseModel: responseModel, reroutedFrom: reroutedFrom,
				errMsg: i18n.T("codex.degradeRoundFailed", rIdx+1, len(challenges), detail),
			}, latestRL
		}
		artifact.SubReplies[rIdx], artifact.SubExpectedCounts[rIdx] = res.Reply, ch.ExpectedCount
		if combined.Len() > 0 {
			combined.WriteString("\n\n---\n\n")
		}
		combined.WriteString(fmt.Sprintf("[Round %d/%d · expect %d]\n%s", rIdx+1, len(challenges), ch.ExpectedCount, res.Reply))
	}
	artifact.RawReply = combined.String()
	return degradeExecOutcome{artifact: artifact, usage: totalUsage, responseModel: responseModel, reroutedFrom: reroutedFrom}, latestRL
}

func makeThrottledProgressEmitter(job *degradeActiveJob, itemIdx int) func(appserver.TurnProgress) {
	var mu sync.Mutex
	var lastEmit time.Time
	var lastStage string
	return func(p appserver.TurnProgress) {
		mu.Lock()
		now := time.Now()
		if p.Stage == lastStage && now.Sub(lastEmit) < 250*time.Millisecond {
			mu.Unlock()
			return
		}
		lastEmit = now
		lastStage = p.Stage
		mu.Unlock()

		job.update(func(b *DegradeBatch) {
			it := &b.Items[itemIdx]
			if it.Status != DegradeItemRunning {
				return
			}
			it.Stage = p.Stage
			if p.AccumulatedChars > 0 {
				it.StreamChars = p.AccumulatedChars
			}
			if p.Preview != "" {
				it.ReplyPreview = p.Preview
			}
		})
	}
}

func (e *Engine) resolvePostRunQuota(
	ctx context.Context,
	opened *appserver.OpenedAccountSession,
	beforeQuota *proto.Quota,
	streamedRL *appserver.RateLimitsResult,
	refreshAfter bool,
) *DegradeQuotaSnapshot {
	if !refreshAfter && streamedRL == nil {
		return buildDegradeQuotaSnapshot(beforeQuota, nil)
	}
	rl := streamedRL
	if refreshAfter {
		readCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		fresh, err := opened.Session.ReadRateLimits(readCtx)
		cancel()
		if err == nil && (fresh.Primary != nil || fresh.Secondary != nil) {
			rl = &fresh
		}
	}
	if rl == nil {
		return buildDegradeQuotaSnapshot(beforeQuota, nil)
	}
	var afterQuota *proto.Quota
	if e.deps.SaveRateLimits != nil {
		if saved, err := e.deps.SaveRateLimits(ctx, opened.Account, *rl); err == nil && saved != nil {
			afterQuota = saved
		}
	}
	if afterQuota == nil {
		afterQuota = rl.ToQuota()
	}
	return buildDegradeQuotaSnapshot(beforeQuota, afterQuota)
}

func (e *Engine) formatDegradeError(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials, binaryPath string, err error) string {
	if errors.Is(err, context.Canceled) {
		return i18n.T("codex.degradeCancelled")
	}
	if binaryPath != "" && e.deps.AppServer != nil {
		e.deps.AppServer.MarkIncompatibleIfMethodNotFound(binaryPath, err)
	}
	var rpcErr *appserver.RPCError
	if errors.As(err, &rpcErr) {
		if rpcErr.IsDeviceLimited {
			e.markDeviceLimited(ctx, acc.ID, pl)
			return proto.DeviceLimitMsg()
		}
		if rpcErr.IsRateLimited && e.deps.Svc.Host != nil {
			e.deps.Svc.Host.RecordRateLimit(proto.PlatformID, acc.ID, 0, "codex_degrade_429", false)
		}
		if rpcErr.IsMethodNotFound {
			return i18n.T("codex.degradeCliTooLowRetry")
		}
	}
	if proto.IsDeviceLimitMessage([]byte(err.Error())) {
		e.markDeviceLimited(ctx, acc.ID, pl)
		return proto.DeviceLimitMsg()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.T("codex.degradeTimeout")
	}
	return appserver.RedactError(creds, err.Error())
}

func (e *Engine) markDeviceLimited(ctx context.Context, accID string, pl proto.Payload) {
	pl.DeviceRestricted = true
	pl.DeviceRestrictedReason = proto.DeviceLimitMsg()
	if e.deps.Svc.Store != nil {
		_, _ = e.deps.Svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
			Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(proto.DeviceLimitMsg()),
		})
	}
}

func (e *Engine) reconcileContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return ctx, func() {}
	}
	return context.WithTimeout(e.backgroundContext(), 5*time.Second)
}

func convertTokenUsage(u *appserver.TokenUsage) *DegradeTokenUsage {
	if u == nil {
		return nil
	}
	return &DegradeTokenUsage{
		InputTokens: u.InputTokens, CachedInputTokens: u.CachedInputTokens,
		OutputTokens: u.OutputTokens, TotalTokens: u.TotalTokens,
	}
}

func decodeAccountQuota(acc spi.StoredAccount) *proto.Quota {
	if len(acc.Quota) == 0 || string(acc.Quota) == "null" {
		return nil
	}
	var q proto.Quota
	if json.Unmarshal(acc.Quota, &q) != nil {
		return nil
	}
	return &q
}
