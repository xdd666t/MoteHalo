package degrade

import (
	"context"
	"encoding/json"
	"time"

	"motehalo/backend/internal/core/contract"
)

func RPCSchemas() []contract.RPCSchemaEntry {
	const usageTS = "{ inputTokens?: number; cachedInputTokens?: number; outputTokens?: number; totalTokens?: number }"
	const quotaTS = "{ consumedPercent?: number; beforeRemainingPercent?: number; remainingPercent?: number; windowMinutes?: number; resetAt?: number }"
	const itemTS = "{ id: string; accountId: string; accountEmail: string; workspaceName?: string; planType?: string; status: \"queued\" | \"running\" | \"completed\" | \"failed\" | \"cancelled\" | \"interrupted\"; stage?: string; streamChars?: number; startedAt?: number; finishedAt?: number; roundIndex?: number; totalRounds?: number; replyPreview?: string; hasHtml: boolean; error?: string; responseModel?: string; reroutedFrom?: string; usage?: " + usageTS + "; quota?: " + quotaTS + " }"
	const batchTS = "{ id: string; revision: number; createdAt: number; finishedAt?: number; status: \"running\" | \"cancelling\" | \"completed\" | \"cancelled\" | \"interrupted\"; benchmarkId: string; prompt: string; model: string; effort: string; concurrency: number; refreshAfter: boolean; transport: string; items: Array<" + itemTS + ">; error?: string }"
	const summaryTS = "{ id: string; createdAt: number; finishedAt?: number; status: \"running\" | \"cancelling\" | \"completed\" | \"cancelled\" | \"interrupted\"; benchmarkId: string; model: string; effort: string; total: number; completed: number; failed: number }"

	return []contract.RPCSchemaEntry{
		{Method: "codex.degradeStart", ReqTS: "{ accountIds: string[]; benchmarkId: string; prompt?: string; model: string; reasoningEffort?: string; concurrency?: number; refreshAfter?: boolean }", RespTS: batchTS},
		{Method: "codex.degradeActive", ReqTS: "Record<string, never>", RespTS: "{ batch: " + batchTS + " | null }"},
		{Method: "codex.degradeGetBatch", ReqTS: "{ batchId: string }", RespTS: batchTS},
		{Method: "codex.degradeArtifact", ReqTS: "{ batchId: string; itemId: string }", RespTS: "{ rawReply: string; html?: string; subReplies?: string[]; subExpectedCounts?: number[] }"},
		{Method: "codex.degradeRetryItem", ReqTS: "{ batchId: string; itemId: string }", RespTS: batchTS},
		{Method: "codex.degradeCancel", ReqTS: "{ batchId: string }", RespTS: batchTS},
		{Method: "codex.degradeDismiss", ReqTS: "{ batchId: string }", RespTS: "{ ok: boolean }"},
		{Method: "codex.degradeHistory", ReqTS: "{ offset?: number; limit?: number }", RespTS: "{ items: Array<" + summaryTS + ">; hasMore: boolean; total: number }"},
		{Method: "codex.degradeDelete", ReqTS: "{ batchId: string }", RespTS: "{ ok: boolean }"},
		{Method: "codex.degradeClearAll", ReqTS: "Record<string, never>", RespTS: "{ deletedCount: number }"},
		{Method: "codex.degradeRetentionGet", ReqTS: "Record<string, never>", RespTS: "{ days: number }"},
		{Method: "codex.degradeRetentionSet", ReqTS: "{ days: number }", RespTS: "{ days: number }"},
		{Method: "codex.degradeCleanupExpired", ReqTS: "Record<string, never>", RespTS: "{ deletedCount: number }"},
	}
}

func MergeTraceDefaults(dst map[string]string) map[string]string {
	dst["codex.degrade_benchmark_id"] = DefaultDegradeBenchmarkID
	dst["codex.degrade_model"] = DefaultDegradeModel
	dst["codex.degrade_reasoning_effort"] = DefaultDegradeEffort
	dst["codex.degrade_concurrency"] = "1"
	dst["codex.degrade_refresh_after"] = "false"
	dst["codex.degrade_result_density"] = "standard"
	dst["codex.degrade_dialog_expanded"] = "false"
	return dst
}

func (e *Engine) RegisterRPC(reg contract.RPCRegistrar) {
	e.registerDegradeExecutionRPC(reg)
	e.registerDegradeHistoryRPC(reg)
}

func (e *Engine) registerDegradeExecutionRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.degradeStart", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[DegradeStartInput](raw)
		if err != nil {
			return nil, err
		}
		return e.StartDegradeCheck(ctx, in)
	})
	reg.Register("codex.degradeActive", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"batch": e.ActiveDegradeBatch()}, nil
	})
	reg.Register("codex.degradeGetBatch", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.GetDegradeBatch(in.BatchID)
	})
	reg.Register("codex.degradeArtifact", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
			ItemID  string `json:"itemId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.GetDegradeArtifact(in.BatchID, in.ItemID)
	})
	reg.Register("codex.degradeRetryItem", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
			ItemID  string `json:"itemId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.RetryDegradeItem(ctx, in.BatchID, in.ItemID)
	})
	reg.Register("codex.degradeCancel", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.CancelDegradeBatch(in.BatchID)
	})
	reg.Register("codex.degradeDismiss", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err := e.DismissDegradeBatch(in.BatchID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
}

func (e *Engine) registerDegradeHistoryRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.degradeHistory", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Offset int `json:"offset"`
			Limit  int `json:"limit"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.getStore().History(in.Offset, in.Limit)
	})
	reg.Register("codex.degradeDelete", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			BatchID string `json:"batchId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err := e.getStore().DeleteBatch(in.BatchID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("codex.degradeClearAll", func(_ context.Context, _ json.RawMessage) (any, error) {
		activeID := ""
		if b := e.ActiveDegradeBatch(); b != nil {
			activeID = b.ID
		}
		cnt, err := e.getStore().ClearAll(activeID)
		if err != nil {
			return nil, err
		}
		return DegradeCleanupSummary{DeletedCount: cnt}, nil
	})
	reg.Register("codex.degradeRetentionGet", func(_ context.Context, _ json.RawMessage) (any, error) {
		days, err := e.getStore().GetRetention()
		if err != nil {
			return nil, err
		}
		return DegradeRetentionSettings{Days: days}, nil
	})
	reg.Register("codex.degradeRetentionSet", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Days int `json:"days"`
		}](raw)
		if err != nil {
			return nil, err
		}
		days, err := e.getStore().SetRetention(in.Days)
		if err != nil {
			return nil, err
		}
		return DegradeRetentionSettings{Days: days}, nil
	})
	reg.Register("codex.degradeCleanupExpired", func(_ context.Context, _ json.RawMessage) (any, error) {
		cnt, err := e.getStore().CleanupExpired(time.Now())
		if err != nil {
			return nil, err
		}
		return DegradeCleanupSummary{DeletedCount: cnt}, nil
	})
}
