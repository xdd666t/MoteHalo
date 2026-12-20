package wakeup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/feature/codex/appserver"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
)

type Deps struct {
	Svc            spi.RuntimeServices
	AppServer      *appserver.Manager
	SaveRateLimits func(ctx context.Context, acc spi.StoredAccount, rl appserver.RateLimitsResult) (*proto.Quota, error)
}

type Manager struct {
	deps Deps

	WakeupSkipJitter bool

	wakeupMu         sync.Mutex
	wakeupGeneration uint64
	wakeupCancel     context.CancelFunc
}

func NewManager(deps Deps) *Manager { return &Manager{deps: deps} }

func (m *Manager) UpdateDeps(deps Deps) {
	m.wakeupMu.Lock()
	m.deps = deps
	m.wakeupMu.Unlock()
}

type WakeupAccountsInput struct {
	AccountIDs      []string `json:"accountIds"`
	Prompt          string   `json:"prompt,omitempty"`
	Model           string   `json:"model,omitempty"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
	RefreshAfter    *bool    `json:"refreshAfter,omitempty"`
}

type WakeupAccountResult struct {
	AccountID         string `json:"accountId"`
	Email             string `json:"email"`
	WorkspaceName     string `json:"workspaceName,omitempty"`
	Engine            string `json:"engine"`
	Success           bool   `json:"success"`
	Model             string `json:"model"`
	ReasoningEffort   string `json:"reasoningEffort"`
	Reply             string `json:"reply,omitempty"`
	Error             string `json:"error,omitempty"`
	QuotaRefreshError string `json:"quotaRefreshError,omitempty"`
	DurationMs        int64  `json:"durationMs"`
}

type WakeupAccountsResult struct {
	Total        int                   `json:"total"`
	SuccessCount int                   `json:"successCount"`
	FailureCount int                   `json:"failureCount"`
	Cancelled    bool                  `json:"cancelled,omitempty"`
	Engine       string                `json:"engine"`
	Model        string                `json:"model"`
	Prompt       string                `json:"prompt"`
	DurationMs   int64                 `json:"durationMs"`
	Records      []WakeupAccountResult `json:"records"`
}

// WakeupAccount 执行 Codex 定时/单账号窗口唤醒（纯官方 Codex CLI app-server 单轨）。
func (m *Manager) WakeupAccount(ctx context.Context, acc spi.StoredAccount, model string) error {
	ctx, cancel := context.WithTimeout(ctx, proto.CLIAccountTimeout+proto.CLIVersionTimeout)
	defer cancel()
	normModel := proto.NormalizeWakeupModel(model)
	rec := m.wakeupSingleAccount(ctx, acc, normModel, proto.DefaultWakeupReasoningEffort, proto.DefaultWakeupPrompt, true)
	if !rec.Success {
		return errors.New(spi.NonEmptyOr(rec.Error, i18n.T("codex.wakeupFailed")))
	}
	return nil
}

// CancelWakeup 中止当前正在进行的 Codex 一键唤醒批次。
func (m *Manager) CancelWakeup() bool {
	m.wakeupMu.Lock()
	cancel := m.wakeupCancel
	m.wakeupCancel = nil
	m.wakeupMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// WakeupAccounts 按序批量执行 Codex OAuth 账号唤醒（纯官方 CLI app-server 隔离模式）。
func (m *Manager) WakeupAccounts(ctx context.Context, in WakeupAccountsInput) (WakeupAccountsResult, error) {
	if m.deps.AppServer == nil {
		return WakeupAccountsResult{}, errors.New(i18n.T("codex.appServerNotReady"))
	}
	if _, err := m.deps.AppServer.RequireCompatibleCLI(ctx); err != nil {
		return WakeupAccountsResult{}, err
	}
	model := proto.NormalizeWakeupModel(in.Model)
	effort := proto.NormalizeWakeupReasoningEffort(in.ReasoningEffort)
	prompt := spi.NonEmptyOr(strings.TrimSpace(in.Prompt), proto.DefaultWakeupPrompt)
	refreshAfter := in.RefreshAfter == nil || *in.RefreshAfter

	targets, err := m.resolveWakeupTargets(ctx, in.AccountIDs)
	if err != nil {
		return WakeupAccountsResult{}, err
	}

	batchCtx, releaseBatch := m.beginWakeupBatch(ctx)
	defer releaseBatch()

	startedAt := time.Now()
	res := WakeupAccountsResult{
		Total: len(targets), Engine: proto.WakeupEngineCLI, Model: model, Prompt: prompt,
		Records: make([]WakeupAccountResult, 0, len(targets)),
	}
	m.runWakeupBatchLoop(batchCtx, targets, model, effort, prompt, refreshAfter, &res)
	res.DurationMs = time.Since(startedAt).Milliseconds()
	if m.deps.Svc.Events != nil {
		m.deps.Svc.Events.NotifyPlatformChanged(proto.PlatformID)
	}
	return res, nil
}

func (m *Manager) resolveWakeupTargets(ctx context.Context, rawIDs []string) ([]spi.StoredAccount, error) {
	if m.deps.Svc.Store == nil {
		return nil, errors.New(i18n.T("codex.accountStoreNotReady"))
	}
	allAccs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.readAccountListFailed"), err)
	}
	byID := make(map[string]spi.StoredAccount, len(allAccs))
	for _, a := range allAccs {
		byID[a.ID] = a
	}
	seen := make(map[string]struct{}, len(rawIDs))
	targets := make([]spi.StoredAccount, 0, len(rawIDs))
	for _, rawID := range rawIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if acc, ok := byID[id]; ok {
			targets = append(targets, acc)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New(i18n.T("codex.selectValidOAuthAccount"))
	}
	return targets, nil
}

func (m *Manager) beginWakeupBatch(ctx context.Context) (context.Context, func()) {
	batchCtx, cancel := context.WithCancel(ctx)
	m.wakeupMu.Lock()
	if prev := m.wakeupCancel; prev != nil {
		prev()
	}
	m.wakeupGeneration++
	gen := m.wakeupGeneration
	m.wakeupCancel = cancel
	m.wakeupMu.Unlock()
	return batchCtx, func() {
		cancel()
		m.wakeupMu.Lock()
		if gen == m.wakeupGeneration {
			m.wakeupCancel = nil
		}
		m.wakeupMu.Unlock()
	}
}

func (m *Manager) runWakeupBatchLoop(batchCtx context.Context, targets []spi.StoredAccount, model, effort, prompt string, refreshAfter bool, res *WakeupAccountsResult) {
	appendCancelled := func(acc spi.StoredAccount) {
		res.Cancelled = true
		pl := proto.DecodePayload(acc)
		res.Records = append(res.Records, WakeupAccountResult{
			AccountID: acc.ID, Email: spi.NonEmptyOr(acc.Identity, acc.DisplayName), WorkspaceName: pl.AccountName,
			Engine: proto.WakeupEngineCLI, Model: model, ReasoningEffort: effort, Error: i18n.T("codex.wakeupCancelled"),
		})
		res.FailureCount++
	}
	for idx, acc := range targets {
		if batchCtx.Err() != nil {
			appendCancelled(acc)
			continue
		}
		if idx > 0 && !m.WakeupSkipJitter && m.deps.Svc.Host != nil && !m.deps.Svc.Host.SleepWithJitter(batchCtx, 2000, 4500) {
			appendCancelled(acc)
			continue
		}
		accCtx, accCancel := context.WithTimeout(batchCtx, proto.CLIAccountTimeout)
		rec := m.wakeupSingleAccount(accCtx, acc, model, effort, prompt, refreshAfter)
		accCancel()
		if batchCtx.Err() != nil && !rec.Success {
			res.Cancelled = true
			rec.Error = i18n.T("codex.wakeupCancelled")
		}
		if rec.Success {
			res.SuccessCount++
		} else {
			res.FailureCount++
		}
		res.Records = append(res.Records, rec)
	}
}

func (m *Manager) wakeupSingleAccount(ctx context.Context, acc spi.StoredAccount, model, effort, prompt string, refreshAfter bool) WakeupAccountResult {
	startedAt := time.Now()
	pl := proto.DecodePayload(acc)
	rec := WakeupAccountResult{
		AccountID: acc.ID, Email: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		WorkspaceName: pl.AccountName, Engine: proto.WakeupEngineCLI, Model: model, ReasoningEffort: effort,
	}
	finish := func(errMsg string) WakeupAccountResult {
		rec.DurationMs = time.Since(startedAt).Milliseconds()
		if errMsg != "" {
			rec.Error = logging.RedactSecrets(errMsg)
		}
		return rec
	}
	if m.deps.AppServer == nil {
		return finish(i18n.T("codex.appServerNotReady"))
	}

	opened, err := m.deps.AppServer.OpenAccountSession(ctx, acc, appserver.AccountSessionOptions{})
	if err != nil {
		return finish(m.handleWakeupError(ctx, acc, pl, "", err))
	}
	defer opened.Close(ctx)

	turnRes, err := opened.Session.RunTurn(ctx, appserver.TurnRequest{
		Prompt: prompt, Model: model, Effort: effort,
		WorkspaceDir: opened.WorkspaceDir, IdleTimeout: proto.CLIAccountTimeout,
	})
	if err != nil {
		return finish(m.handleWakeupError(ctx, opened.Account, opened.Payload, opened.CLI.BinaryPath, err))
	}
	rec.Success = true
	rec.Reply = proto.TruncateRunes(spi.NonEmptyOr(turnRes.Reply, i18n.T("codex.wakeupDone")), 240)
	if refreshAfter {
		rec.QuotaRefreshError = m.refreshQuotaInSession(ctx, opened, turnRes.RateLimits)
	}
	return finish("")
}

func (m *Manager) refreshQuotaInSession(ctx context.Context, opened *appserver.OpenedAccountSession, streamedRL *appserver.RateLimitsResult) string {
	readCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rl, err := opened.Session.ReadRateLimits(readCtx)
	if err != nil {
		if streamedRL != nil {
			rl = *streamedRL
			err = nil
		} else {
			return logging.RedactSecrets(err.Error())
		}
	}
	if m.deps.SaveRateLimits != nil {
		if _, sErr := m.deps.SaveRateLimits(readCtx, opened.Account, rl); sErr != nil {
			return logging.RedactSecrets(sErr.Error())
		}
	}
	return ""
}

func (m *Manager) handleWakeupError(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, binaryPath string, err error) string {
	if errors.Is(err, context.Canceled) {
		return i18n.T("codex.wakeupCancelled")
	}
	if binaryPath != "" && m.deps.AppServer != nil {
		m.deps.AppServer.MarkIncompatibleIfMethodNotFound(binaryPath, err)
	}
	var rpcErr *appserver.RPCError
	if errors.As(err, &rpcErr) {
		if rpcErr.IsDeviceLimited {
			m.markDeviceLimited(ctx, acc.ID, pl)
			return proto.DeviceLimitMsg()
		}
		if rpcErr.IsRateLimited && m.deps.Svc.Host != nil {
			m.deps.Svc.Host.RecordRateLimit(proto.PlatformID, acc.ID, 0, "codex_wakeup_429", false)
		}
		if rpcErr.IsMethodNotFound {
			return i18n.T("codex.degradeCliTooLowRetry")
		}
	}
	if proto.IsDeviceLimitMessage([]byte(err.Error())) {
		m.markDeviceLimited(ctx, acc.ID, pl)
		return proto.DeviceLimitMsg()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.T("codex.wakeupTimeout")
	}
	return err.Error()
}

func (m *Manager) markDeviceLimited(ctx context.Context, accID string, pl proto.Payload) {
	pl.DeviceRestricted = true
	pl.DeviceRestrictedReason = proto.DeviceLimitMsg()
	if m.deps.Svc.Store != nil {
		_, _ = m.deps.Svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
			Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(proto.DeviceLimitMsg()),
		})
	}
}
