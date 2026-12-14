package degrade

import (
	"context"
	"errors"

	"mote/backend/internal/ai/spi"
)

func (e *Engine) ActiveDegradeBatch() *DegradeBatch {
	e.mu.Lock()
	job := e.active
	e.mu.Unlock()
	if job == nil {
		return nil
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.dismissed {
		return nil
	}
	cp := cloneDegradeBatch(job.batch)
	return &cp
}

func (e *Engine) GetDegradeBatch(batchID string) (DegradeBatch, error) {
	e.mu.Lock()
	job := e.active
	e.mu.Unlock()
	if job != nil {
		if snap := job.snapshot(); snap.ID == batchID {
			return snap, nil
		}
	}
	return e.getStore().GetBatch(batchID)
}

func (e *Engine) GetDegradeArtifact(batchID, itemID string) (DegradeArtifact, error) {
	return e.getStore().GetArtifact(batchID, itemID)
}

func (e *Engine) RetryDegradeItem(ctx context.Context, batchID, itemID string) (DegradeBatch, error) {
	e.mu.Lock()
	job := e.active
	e.mu.Unlock()
	if job == nil {
		return DegradeBatch{}, errors.New("仅当前活动批次支持单条重测，请从历史记录新建相同配置检测")
	}
	cli := e.detectCLI(ctx)
	if !cli.Available {
		return DegradeBatch{}, errors.New(spi.NonEmptyOr(cli.Message, "未检测到本机官方 Codex CLI"))
	}
	caps := e.probeCLICapabilities(ctx, cli.BinaryPath)

	snap, useCtx, idx, err := e.resetDegradeItemForRetry(job, batchID, itemID, cli, caps)
	if err != nil {
		return DegradeBatch{}, err
	}
	_ = e.getStore().SaveBatch(&snap)
	e.spawnDegradeWorker(useCtx, job, idx, 0)
	return snap, nil
}

func (e *Engine) resetDegradeItemForRetry(job *degradeActiveJob, batchID, itemID string, cli any, caps DegradeCLICapabilities) (DegradeBatch, context.Context, int, error) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.batch.ID != batchID || job.dismissed {
		return DegradeBatch{}, nil, -1, errors.New("未找到对应活动检测批次")
	}
	if job.batch.Status == DegradeStatusCancelling {
		return DegradeBatch{}, nil, -1, errors.New("批次正在终止，请稍后再试")
	}
	idx := findDegradeItemIndex(job.batch.Items, itemID)
	if idx < 0 {
		return DegradeBatch{}, nil, -1, errors.New("未找到对应账号条目")
	}
	st := job.batch.Items[idx].Status
	if st != DegradeItemFailed && st != DegradeItemCancelled && st != DegradeItemInterrupted {
		return DegradeBatch{}, nil, -1, errors.New("仅失败或已终止的条目可以重测")
	}
	job.cli = cli.(degradeCLIStatus)
	job.caps = caps
	if job.ctx == nil || job.ctx.Err() != nil || job.cancel == nil {
		job.ctx, job.cancel = context.WithCancel(e.backgroundContext())
	}
	job.batch.Status = DegradeStatusRunning
	job.batch.FinishedAt = 0
	it := &job.batch.Items[idx]
	it.Status, it.StartedAt, it.FinishedAt, it.RoundIndex = DegradeItemQueued, 0, 0, 0
	it.ReplyPreview, it.HasHTML, it.Error, it.ResponseModel, it.Usage = "", false, "", "", nil
	job.batch.Revision++
	job.activeWorkers++
	return cloneDegradeBatch(job.batch), job.ctx, idx, nil
}

func findDegradeItemIndex(items []DegradeItem, itemID string) int {
	for i := range items {
		if items[i].ID == itemID {
			return i
		}
	}
	return -1
}

func (e *Engine) CancelDegradeBatch(batchID string) (DegradeBatch, error) {
	e.mu.Lock()
	job := e.active
	e.mu.Unlock()
	if job == nil {
		return DegradeBatch{}, errors.New("当前没有运行中的检测任务")
	}
	job.mu.Lock()
	if job.batch.ID != batchID {
		job.mu.Unlock()
		return DegradeBatch{}, errors.New("未找到对应检测批次")
	}
	if isDegradeBatchRunningStatus(job.batch.Status) {
		job.batch.Status = DegradeStatusCancelling
		job.batch.Revision++
		if job.cancel != nil {
			job.cancel()
		}
	}
	snap := cloneDegradeBatch(job.batch)
	job.mu.Unlock()
	_ = e.getStore().SaveBatch(&snap)
	return snap, nil
}

func (e *Engine) DismissDegradeBatch(batchID string) error {
	e.mu.Lock()
	job := e.active
	e.mu.Unlock()
	if job == nil {
		return nil
	}
	job.mu.Lock()
	if job.batch.ID != batchID {
		job.mu.Unlock()
		return nil
	}
	if isDegradeBatchRunningStatus(job.batch.Status) {
		job.batch.Status = DegradeStatusCancelling
		job.batch.Revision++
		if job.cancel != nil {
			job.cancel()
		}
	}
	job.dismissed = true
	snap := cloneDegradeBatch(job.batch)
	job.mu.Unlock()

	_ = e.getStore().SaveBatch(&snap)
	e.mu.Lock()
	if e.active == job {
		e.active = nil
	}
	e.mu.Unlock()
	return nil
}
