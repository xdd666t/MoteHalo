package degrade

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/codex/proto"
)

const (
	codexDegradeTotalTimeout           = 15 * time.Minute
	codexDegradeModelTraceRoundTimeout = 5 * time.Minute
	codexDegradeCLIIdleTimeout         = 5 * time.Minute
)

type degradeCLIStatus = proto.CodexCLIStatus

type degradeActiveJob struct {
	mu            sync.Mutex
	batch         DegradeBatch
	cli           degradeCLIStatus
	caps          DegradeCLICapabilities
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

func (e *Engine) detectCLI(ctx context.Context) proto.CodexCLIStatus {
	if e.deps.DetectCLI != nil {
		return e.deps.DetectCLI(ctx)
	}
	return proto.CodexCLIStatus{}
}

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

// StartDegradeCheck 启动一次纯官方 Codex CLI 只读沙盒隔离降智检测批次。
func (e *Engine) StartDegradeCheck(ctx context.Context, in DegradeStartInput) (DegradeBatch, error) {
	benchmarkID, model, effort, concurrency, prompt, err := validateDegradeStartInput(in)
	if err != nil {
		return DegradeBatch{}, err
	}
	cli := e.detectCLI(ctx)
	if !cli.Available {
		return DegradeBatch{}, errors.New("未检测到本机官方 Codex CLI，请先在弹窗内点击「一键安装 CLI」后再执行安全检测")
	}
	caps := e.probeCLICapabilities(ctx, cli.BinaryPath)

	targets, err := e.resolveDegradeTargetAccounts(ctx, in.AccountIDs)
	if err != nil {
		return DegradeBatch{}, err
	}
	batch := buildInitialDegradeBatch(targets, benchmarkID, prompt, model, effort, concurrency, in.RefreshAfter)
	jobCtx, cancel := context.WithCancel(e.backgroundContext())
	job := &degradeActiveJob{
		batch: cloneDegradeBatch(batch), cli: cli, caps: caps,
		ctx: jobCtx, cancel: cancel, sem: make(chan struct{}, concurrency), activeWorkers: len(batch.Items),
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
	effort = proto.NormalizeWakeupReasoningEffort(in.ReasoningEffort)
	concurrency, err = normalizeDegradeConcurrency(in.Concurrency)
	if err != nil {
		return "", "", "", 0, "", err
	}
	prompt = strings.TrimSpace(in.Prompt)
	if benchmarkID != "modeltrace" {
		if prompt == "" {
			return "", "", "", 0, "", errors.New("检测提示词不能为空")
		}
		if len(prompt) > MaxDegradePromptBytes {
			return "", "", "", 0, "", errors.New("检测提示词长度超过上限")
		}
	}
	return benchmarkID, model, effort, concurrency, prompt, nil
}

func (e *Engine) resolveDegradeTargetAccounts(ctx context.Context, rawIDs []string) ([]spi.StoredAccount, error) {
	if e.deps.Svc.Store == nil {
		return nil, errors.New("Codex 账号存储未就绪")
	}
	allAccs, err := e.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 Codex 账号列表失败: %w", err)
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
		return nil, errors.New("请至少选择一个有效的 Codex OAuth 账号")
	}
	if len(targets) > MaxDegradeAccounts {
		return nil, fmt.Errorf("单批最多同时检测 %d 个账号", MaxDegradeAccounts)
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
		return errors.New("已有降智检测批次正在运行，请先等待完成或终止")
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
			b.Items[itemIdx].FinishedAt = time.Now().UnixMilli()
			b.Items[itemIdx].Error = "已终止检测"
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
		if !e.deps.Svc.Host.SleepWithJitter(jobCtx, 2000, 4500) {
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
		b.Items[itemIdx].Status = DegradeItemRunning
		b.Items[itemIdx].StartedAt = time.Now().UnixMilli()
		b.Items[itemIdx].FinishedAt = 0
		b.Items[itemIdx].Error = ""
		b.Items[itemIdx].RoundIndex = 1
	})
	_ = e.getStore().SaveBatch(&snap)

	item := snap.Items[itemIdx]
	acc, found, err := e.deps.Svc.Store.GetAccount(jobCtx, item.AccountID)
	if err != nil || !found {
		e.finishDegradeItemFailure(job, itemIdx, "", nil, "未找到对应 Codex 账号", false)
		return
	}
	beforeQuota := decodeAccountQuota(acc)
	var artifact DegradeArtifact
	var totalUsage *DegradeTokenUsage
	var responseModel, runErrMsg string
	var cancelled bool
	if snap.BenchmarkID == "modeltrace" {
		artifact, totalUsage, responseModel, runErrMsg, cancelled = e.runModelTraceItem(jobCtx, job, itemIdx, acc, snap)
	} else {
		artifact, totalUsage, responseModel, runErrMsg, cancelled = e.runSinglePromptItem(jobCtx, job, acc, snap)
	}
	if cancelled {
		e.finishDegradeItemFailure(job, itemIdx, "", nil, "已终止检测", true)
		return
	}
	if runErrMsg != "" {
		e.finishDegradeItemFailure(job, itemIdx, responseModel, totalUsage, runErrMsg, false)
		return
	}
	if err := e.getStore().SaveArtifact(snap.ID, item.ID, artifact); err != nil {
		e.finishDegradeItemFailure(job, itemIdx, "", nil, err.Error(), false)
		return
	}
	quotaSnap := buildDegradeQuotaSnapshot(beforeQuota, nil)
	if snap.RefreshAfter {
		quotaSnap = e.snapshotItemQuotaAfterRun(jobCtx, acc, beforeQuota)
	}
	doneSnap := job.update(func(b *DegradeBatch) {
		it := &b.Items[itemIdx]
		it.Status, it.FinishedAt = DegradeItemCompleted, time.Now().UnixMilli()
		it.ReplyPreview = proto.TruncateRunes(artifact.RawReply, DegradePreviewRunes)
		it.HasHTML, it.ResponseModel, it.Usage, it.Quota, it.Error = artifact.HTML != "", responseModel, totalUsage, quotaSnap, ""
	})
	_ = e.getStore().SaveBatch(&doneSnap)
}

func (e *Engine) runModelTraceItem(jobCtx context.Context, job *degradeActiveJob, itemIdx int, acc spi.StoredAccount, snap DegradeBatch) (DegradeArtifact, *DegradeTokenUsage, string, string, bool) {
	challenges := BuildModelTraceChallenges()
	artifact := DegradeArtifact{
		SubReplies:        make([]string, len(challenges)),
		SubExpectedCounts: make([]int, len(challenges)),
	}
	var combined strings.Builder
	var totalUsage *DegradeTokenUsage
	var responseModel string

	itemCtx, cancelItem := context.WithTimeout(jobCtx, codexDegradeTotalTimeout)
	defer cancelItem()
	for rIdx, ch := range challenges {
		if jobCtx.Err() != nil {
			return artifact, totalUsage, responseModel, "", true
		}
		if rIdx > 0 && !e.DegradeSkipJitter && e.deps.Svc.Host != nil && !e.deps.Svc.Host.SleepWithJitter(jobCtx, 600, 1400) {
			return artifact, totalUsage, responseModel, "", true
		}
		upd := job.update(func(b *DegradeBatch) {
			b.Items[itemIdx].RoundIndex = rIdx + 1
			b.Items[itemIdx].TotalRounds = len(challenges)
		})
		_ = e.getStore().SaveBatch(&upd)

		roundCtx, cancelRound := context.WithTimeout(itemCtx, codexDegradeModelTraceRoundTimeout)
		res := e.runDegradeCLISinglePrompt(roundCtx, job.cli, job.caps, acc, snap.Model, snap.Effort, ch.PromptText)
		cancelRound()
		totalUsage = mergeTokenUsage(totalUsage, res.Usage)
		if res.ResponseModel != "" {
			responseModel = res.ResponseModel
		}
		if jobCtx.Err() != nil {
			return artifact, totalUsage, responseModel, "", true
		}
		if res.Error != "" {
			return artifact, totalUsage, responseModel, fmt.Sprintf("第 %d/%d 轮失败：%s", rIdx+1, len(challenges), res.Error), false
		}
		artifact.SubReplies[rIdx], artifact.SubExpectedCounts[rIdx] = res.Reply, ch.ExpectedCount
		if combined.Len() > 0 {
			combined.WriteString("\n\n---\n\n")
		}
		combined.WriteString(fmt.Sprintf("[Round %d/%d · expect %d]\n%s", rIdx+1, len(challenges), ch.ExpectedCount, res.Reply))
	}
	artifact.RawReply = combined.String()
	return artifact, totalUsage, responseModel, "", false
}

func (e *Engine) runSinglePromptItem(jobCtx context.Context, job *degradeActiveJob, acc spi.StoredAccount, snap DegradeBatch) (DegradeArtifact, *DegradeTokenUsage, string, string, bool) {
	itemCtx, cancelItem := context.WithTimeout(jobCtx, codexDegradeTotalTimeout)
	res := e.runDegradeCLISinglePrompt(itemCtx, job.cli, job.caps, acc, snap.Model, snap.Effort, snap.Prompt)
	cancelItem()
	if jobCtx.Err() != nil {
		return DegradeArtifact{}, res.Usage, res.ResponseModel, "", true
	}
	if res.Error != "" {
		return DegradeArtifact{}, res.Usage, res.ResponseModel, res.Error, false
	}
	return DegradeArtifact{RawReply: res.Reply, HTML: ExtractDegradeHTML(res.Reply)}, res.Usage, res.ResponseModel, "", false
}

func (e *Engine) finishDegradeItemFailure(job *degradeActiveJob, itemIdx int, responseModel string, totalUsage *DegradeTokenUsage, errMsg string, cancelled bool) {
	status := DegradeItemFailed
	if cancelled {
		status = DegradeItemCancelled
	}
	snap := job.update(func(b *DegradeBatch) {
		it := &b.Items[itemIdx]
		it.Status, it.FinishedAt, it.Error = status, time.Now().UnixMilli(), errMsg
		if responseModel != "" {
			it.ResponseModel = responseModel
		}
		if totalUsage != nil {
			it.Usage = totalUsage
		}
	})
	_ = e.getStore().SaveBatch(&snap)
}
