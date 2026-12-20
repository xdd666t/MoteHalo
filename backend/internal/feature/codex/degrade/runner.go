package degrade

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	codexDegradeTotalTimeout           = 15 * time.Minute
	codexDegradeModelTraceRoundTimeout = 5 * time.Minute
)

type degradeActiveJob struct {
	mu            sync.Mutex
	batch         DegradeBatch
	ctx           context.Context
	cancel        context.CancelFunc
	sem           chan struct{}
	activeWorkers int
	dismissed     bool
}

func cloneDegradeBatch(b DegradeBatch) DegradeBatch {
	cp := b
	cp.Items = make([]DegradeItem, len(b.Items))
	for i, it := range b.Items {
		cp.Items[i] = it
		if it.Usage != nil {
			u := *it.Usage
			cp.Items[i].Usage = &u
		}
		if it.Quota != nil {
			q := *it.Quota
			cp.Items[i].Quota = &q
		}
	}
	return cp
}

func (j *degradeActiveJob) snapshot() DegradeBatch {
	j.mu.Lock()
	defer j.mu.Unlock()
	return cloneDegradeBatch(j.batch)
}

func (j *degradeActiveJob) update(fn func(*DegradeBatch)) DegradeBatch {
	j.mu.Lock()
	fn(&j.batch)
	j.batch.Revision++
	snap := cloneDegradeBatch(j.batch)
	j.mu.Unlock()
	return snap
}

func (e *Engine) getStore() *degradeStore {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.store == nil {
		dataDir := ""
		if e.deps.Svc.Host != nil {
			dataDir = e.deps.Svc.Host.Paths().DataDir
		}
		e.store = NewStore(dataDir)
	}
	return e.store
}

func (e *Engine) Store() *degradeStore { return e.getStore() }

func (e *Engine) backgroundContext() context.Context {
	if e.deps.Svc.Events != nil && e.deps.Svc.Events.BackgroundContext() != nil {
		return e.deps.Svc.Events.BackgroundContext()
	}
	return context.Background()
}

func (e *Engine) trackBGStart() {
	if e.deps.Svc.Events != nil && e.deps.Svc.Events.BackgroundWG() != nil {
		e.deps.Svc.Events.BackgroundWG().Add(1)
	}
}

func (e *Engine) trackBGDone() {
	if e.deps.Svc.Events != nil && e.deps.Svc.Events.BackgroundWG() != nil {
		e.deps.Svc.Events.BackgroundWG().Done()
	}
}

// StartDegradeCheck 启动一次纯官方 Codex CLI app-server 隔离降智检测批次。
func (e *Engine) StartDegradeCheck(ctx context.Context, in DegradeStartInput) (DegradeBatch, error) {
	benchmarkID, model, effort, concurrency, prompt, err := validateDegradeStartInput(in)
	if err != nil {
		return DegradeBatch{}, err
	}
	if e.deps.AppServer == nil {
		return DegradeBatch{}, errors.New(i18n.T("codex.appServerNotReady"))
	}
	if _, err := e.deps.AppServer.RequireCompatibleCLI(ctx); err != nil {
		return DegradeBatch{}, err
	}

	targets, err := e.resolveDegradeTargetAccounts(ctx, in.AccountIDs)
	if err != nil {
		return DegradeBatch{}, err
	}
	batch := buildInitialDegradeBatch(targets, benchmarkID, prompt, model, effort, concurrency, in.RefreshAfter)
	jobCtx, cancel := context.WithCancel(e.backgroundContext())
	job := &degradeActiveJob{
		batch: cloneDegradeBatch(batch), ctx: jobCtx, cancel: cancel,
		sem: make(chan struct{}, concurrency), activeWorkers: len(batch.Items),
	}
	if err := e.activateDegradeJob(job, &batch, cancel); err != nil {
		return DegradeBatch{}, err
	}
	initialSnap := cloneDegradeBatch(batch)
	for idx := range batch.Items {
		e.spawnDegradeWorker(jobCtx, job, idx, idx)
	}
	return initialSnap, nil
}

func validateDegradeStartInput(in DegradeStartInput) (benchmarkID, model, effort string, concurrency int, prompt string, err error) {
	benchmarkID = normalizeDegradeBenchmarkID(in.BenchmarkID)
	model = proto.NormalizeWakeupModel(in.Model)
	if strings.TrimSpace(in.ReasoningEffort) == "" {
		in.ReasoningEffort = DefaultDegradeEffort
	}
	effort = proto.NormalizeWakeupReasoningEffort(in.ReasoningEffort)
	concurrency, err = normalizeDegradeConcurrency(in.Concurrency)
	if err != nil {
		return "", "", "", 0, "", err
	}
	prompt = strings.TrimSpace(in.Prompt)
	if benchmarkID != "modeltrace" {
		if prompt == "" {
			return "", "", "", 0, "", errors.New(i18n.T("codex.degradePromptEmpty"))
		}
		if len(prompt) > MaxDegradePromptBytes {
			return "", "", "", 0, "", errors.New(i18n.T("codex.degradePromptTooLong"))
		}
	}
	return benchmarkID, model, effort, concurrency, prompt, nil
}

func (e *Engine) resolveDegradeTargetAccounts(ctx context.Context, rawIDs []string) ([]spi.StoredAccount, error) {
	if e.deps.Svc.Store == nil {
		return nil, errors.New(i18n.T("codex.accountStoreNotReady"))
	}
	allAccs, err := e.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.readAccountListFailed"), err)
	}
	byID := make(map[string]spi.StoredAccount, len(allAccs))
	for _, a := range allAccs {
		byID[a.ID] = a
	}
	seen := make(map[string]struct{}, len(rawIDs))
	var targets []spi.StoredAccount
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
	if len(targets) > MaxDegradeAccounts {
		return nil, errors.New(i18n.T("codex.degradeMaxAccounts", MaxDegradeAccounts))
	}
	return targets, nil
}

func buildInitialDegradeBatch(targets []spi.StoredAccount, benchmarkID, prompt, model, effort string, concurrency int, refreshAfter bool) DegradeBatch {
	totalRounds := 1
	if benchmarkID == "modeltrace" {
		totalRounds = 3
	}
	items := make([]DegradeItem, 0, len(targets))
	for _, acc := range targets {
		pl := proto.DecodePayload(acc)
		items = append(items, DegradeItem{
			ID: newDegradeUUIDv4(), AccountID: acc.ID,
			AccountEmail: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
			WorkspaceName: pl.AccountName, PlanType: pl.PlanType,
			Status: DegradeItemQueued, TotalRounds: totalRounds,
		})
	}
	return DegradeBatch{
		ID: newDegradeUUIDv4(), Revision: 1, CreatedAt: time.Now().UnixMilli(), Status: DegradeStatusRunning,
		BenchmarkID: benchmarkID, Prompt: prompt, Model: model, Effort: effort,
		Concurrency: concurrency, RefreshAfter: refreshAfter, Transport: DegradeTransportCLI, Items: items,
	}
}

func (e *Engine) activateDegradeJob(job *degradeActiveJob, batch *DegradeBatch, cancel context.CancelFunc) error {
	e.mu.Lock()
	if e.active != nil && isDegradeBatchRunningStatus(e.active.snapshot().Status) {
		e.mu.Unlock()
		cancel()
		return errors.New(i18n.T("codex.degradeBatchAlreadyRunning"))
	}
	e.active = job
	e.mu.Unlock()

	if saveErr := e.getStore().SaveBatch(batch); saveErr != nil {
		e.mu.Lock()
		if e.active == job {
			e.active = nil
		}
		e.mu.Unlock()
		cancel()
		return saveErr
	}
	return nil
}

func (e *Engine) spawnDegradeWorker(jobCtx context.Context, job *degradeActiveJob, itemIdx, staggerIdx int) {
	e.trackBGStart()
	go func() {
		defer e.trackBGDone()
		defer e.finishDegradeWorker(job)
		if !e.waitDegradeWorkerSlot(jobCtx, job, itemIdx, staggerIdx) {
			return
		}
		defer func() { <-job.sem }()
		e.executeDegradeItem(jobCtx, job, itemIdx)
	}()
}

func (e *Engine) waitDegradeWorkerSlot(jobCtx context.Context, job *degradeActiveJob, itemIdx, staggerIdx int) bool {
	markCancelled := func() bool {
		snap := job.update(func(b *DegradeBatch) {
			b.Items[itemIdx].Status = DegradeItemCancelled
			b.Items[itemIdx].Stage = ""
			b.Items[itemIdx].FinishedAt = time.Now().UnixMilli()
			b.Items[itemIdx].Error = i18n.T("codex.degradeCancelled")
		})
		_ = e.getStore().SaveBatch(&snap)
		return false
	}
	if jobCtx.Err() != nil {
		return markCancelled()
	}
	select {
	case job.sem <- struct{}{}:
	case <-jobCtx.Done():
		return markCancelled()
	}
	if staggerIdx > 0 && !e.DegradeSkipJitter && e.deps.Svc.Host != nil {
		if !e.deps.Svc.Host.SleepWithJitter(jobCtx, 1500, 3500) {
			<-job.sem
			return markCancelled()
		}
	}
	return true
}

func (e *Engine) finishDegradeWorker(job *degradeActiveJob) {
	var finalSnap *DegradeBatch
	job.mu.Lock()
	if job.activeWorkers > 0 {
		job.activeWorkers--
	}
	if job.activeWorkers == 0 {
		if job.batch.Status == DegradeStatusCancelling || anyItemCancelled(job.batch.Items) {
			job.batch.Status = DegradeStatusCancelled
		} else {
			job.batch.Status = DegradeStatusCompleted
		}
		job.batch.FinishedAt = time.Now().UnixMilli()
		job.batch.Revision++
		cp := cloneDegradeBatch(job.batch)
		finalSnap = &cp
		if job.cancel != nil {
			job.cancel()
			job.cancel = nil
		}
	}
	job.mu.Unlock()

	if finalSnap != nil {
		if err := e.getStore().SaveBatch(finalSnap); err != nil {
			job.update(func(b *DegradeBatch) { b.Error = err.Error() })
		}
		if finalSnap.RefreshAfter && e.deps.Svc.Events != nil {
			e.deps.Svc.Events.NotifyPlatformChanged(proto.PlatformID)
		}
	}
}

func anyItemCancelled(items []DegradeItem) bool {
	for _, it := range items {
		if it.Status == DegradeItemCancelled {
			return true
		}
	}
	return false
}

func (e *Engine) executeDegradeItem(jobCtx context.Context, job *degradeActiveJob, itemIdx int) {
	snap := job.update(func(b *DegradeBatch) {
		it := &b.Items[itemIdx]
		it.Status, it.Stage, it.StreamChars = DegradeItemRunning, "connecting", 0
		it.StartedAt, it.FinishedAt, it.Error, it.RoundIndex = time.Now().UnixMilli(), 0, "", 1
		it.ReroutedFrom = ""
	})
	_ = e.getStore().SaveBatch(&snap)

	item := snap.Items[itemIdx]
	acc, found, err := e.deps.Svc.Store.GetAccount(jobCtx, item.AccountID)
	if err != nil || !found {
		e.finishDegradeItemFailure(job, itemIdx, "", "", nil, i18n.T("codex.accountNotFound"), false)
		return
	}
	beforeQuota := decodeAccountQuota(acc)
	res := e.runAccountSessionDegrade(jobCtx, job, itemIdx, acc, snap, beforeQuota)
	if res.cancelled {
		e.finishDegradeItemFailure(job, itemIdx, "", "", nil, i18n.T("codex.degradeCancelled"), true)
		return
	}
	if res.errMsg != "" {
		e.finishDegradeItemFailure(job, itemIdx, res.responseModel, res.reroutedFrom, res.usage, res.errMsg, false)
		return
	}
	if err := e.getStore().SaveArtifact(snap.ID, item.ID, res.artifact); err != nil {
		e.finishDegradeItemFailure(job, itemIdx, "", "", nil, err.Error(), false)
		return
	}
	doneSnap := job.update(func(b *DegradeBatch) {
		it := &b.Items[itemIdx]
		it.Status, it.Stage, it.FinishedAt = DegradeItemCompleted, "", time.Now().UnixMilli()
		it.ReplyPreview = proto.TruncateRunes(res.artifact.RawReply, DegradePreviewRunes)
		it.StreamChars = len([]rune(res.artifact.RawReply))
		it.HasHTML, it.ResponseModel, it.ReroutedFrom = res.artifact.HTML != "", res.responseModel, res.reroutedFrom
		it.Usage, it.Quota, it.Error = res.usage, res.quota, ""
	})
	_ = e.getStore().SaveBatch(&doneSnap)
}

func (e *Engine) finishDegradeItemFailure(job *degradeActiveJob, itemIdx int, responseModel, reroutedFrom string, totalUsage *DegradeTokenUsage, errMsg string, cancelled bool) {
	status := DegradeItemFailed
	if cancelled {
		status = DegradeItemCancelled
	}
	snap := job.update(func(b *DegradeBatch) {
		it := &b.Items[itemIdx]
		it.Status, it.Stage, it.FinishedAt, it.Error = status, "", time.Now().UnixMilli(), errMsg
		if responseModel != "" {
			it.ResponseModel = responseModel
		}
		if reroutedFrom != "" {
			it.ReroutedFrom = reroutedFrom
		}
		if totalUsage != nil {
			it.Usage = totalUsage
		}
	})
	_ = e.getStore().SaveBatch(&snap)
}
