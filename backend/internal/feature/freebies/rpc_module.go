package freebies

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// Contract 返回「羊毛雷达」独立业务模块的权威契约清单。
func Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:               "freebies",
		RPCPrefixes:      []string{"freebies."},
		FrontendPkg:      "feature/freebies-ui",
		TraceConstPrefix: "Freebies",
		TSImports: []string{
			`import type { FreebiesSnapshot, SmartVaultImportResult } from "../types";`,
		},
		Trace: &contract.TraceNamespace{
			Prefix: "freebies",
			Defaults: map[string]string{
				"freebies.active_tool":        "overview",
				"freebies.radar_category":     "all",
				"freebies.radar_query":        "",
				"freebies.radar_only_diff":    "false",
				"freebies.radar_hide_ignored": "true",
			},
		},
		EventTopics: []contract.EventTopicEntry{
			{Topic: "freebies.updated", PayloadTS: "{ updatedAtMs: number }"},
			{Topic: "freebies.navigateTool", PayloadTS: "{ tool: string }"},
		},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "freebies.snapshot", ReqTS: "Record<string, never>", RespTS: "FreebiesSnapshot"},
			{Method: "freebies.triggerAICheckinAll", ReqTS: "{ platformId: string }", RespTS: "Record<string, unknown>"},
			{Method: "freebies.runAllDueCheckins", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
			{Method: "freebies.cancelTask", ReqTS: "{ taskId: string }", RespTS: "{ ok: boolean }"},
			{Method: "freebies.refreshFeeds", ReqTS: "{ feedId?: string; force?: boolean }", RespTS: "{ results: unknown[] }"},
			{Method: "freebies.upsertFeed", ReqTS: "object", RespTS: "Record<string, unknown>"},
			{Method: "freebies.deleteFeed", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "freebies.setOfferState", ReqTS: "object", RespTS: "{ ok: boolean }"},
			{Method: "freebies.upsertCustomOffer", ReqTS: "object", RespTS: "Record<string, unknown>"},
			{Method: "freebies.deleteCustomOffer", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "freebies.upsertVaultKey", ReqTS: "object", RespTS: "Record<string, unknown>"},
			{Method: "freebies.smartImportVaultKey", ReqTS: "object", RespTS: "SmartVaultImportResult"},
			{Method: "freebies.deleteVaultKey", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "freebies.probeVaultKey", ReqTS: "{ id: string }", RespTS: "Record<string, unknown>"},
			{Method: "freebies.probeAllVaultKeys", ReqTS: "Record<string, never>", RespTS: "{ total: number; healthy: number }"},
			{Method: "freebies.copyVaultSnippet", ReqTS: "{ id: string; format: string }", RespTS: "{ snippet: string }"},
			{Method: "freebies.updatePolicy", ReqTS: "object", RespTS: "Record<string, unknown>"},
			{Method: "freebies.upsertProxy", ReqTS: "object", RespTS: "Record<string, unknown>"},
			{Method: "freebies.deleteProxy", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "freebies.testProxy", ReqTS: "{ id: string; probeUrl?: string }", RespTS: "Record<string, unknown>"},
		},
	}
}

// RegisterRPC 自治注册羊毛雷达模块全部 JSON-RPC 方法。
func (rt *Runtime) RegisterRPC(reg contract.RPCRegistrar) {
	rt.registerOverviewAndFeedRPC(reg)
	rt.registerVaultRPC(reg)
	rt.registerPolicyAndProxyRPC(reg)
}

func (rt *Runtime) registerOverviewAndFeedRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("freebies.snapshot", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return rt.Snapshot(ctx)
	})
	bind("freebies.triggerAICheckinAll", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ PlatformID string `json:"platformId"` }](raw)
		if err != nil {
			return nil, err
		}
		if rt.aiCheckins == nil {
			return nil, errors.New(i18n.T("freebies.checkinBridgeMissing"))
		}
		runtimeCtx, done := rt.tasks.Register(ctx, TaskRunAllDueCheckins)
		defer done()
		res, err := rt.aiCheckins.TriggerPlatformCheckinAll(runtimeCtx, p.PlatformID, "freebies_overview")
		if err != nil {
			if runtimeCtx.Err() != nil && ctx.Err() == nil {
				rt.notifyUpdated()
				return map[string]any{"cancelled": true}, nil
			}
			return nil, err
		}
		rt.notifyUpdated()
		return res, nil
	})
	bind("freebies.cancelTask", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ TaskID string `json:"taskId"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": rt.CancelTask(p.TaskID)}, nil
	})
	bind("freebies.runAllDueCheckins", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return rt.RunAllDueCheckins(ctx, "manual")
	})
	bind("freebies.refreshFeeds", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			FeedID string `json:"feedId"`
			Force  bool   `json:"force"`
		}](raw)
		if err != nil {
			return nil, err
		}
		results, err := rt.RefreshFeeds(ctx, p.FeedID, p.Force)
		return map[string]any{"results": results}, err
	})
	bind("freebies.upsertFeed", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[FeedSource](raw)
		if err != nil {
			return nil, err
		}
		return rt.UpsertFeed(ctx, p)
	})
	bind("freebies.deleteFeed", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, rt.DeleteFeed(ctx, p.ID)
	})
	bind("freebies.setOfferState", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[OfferState](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, rt.SetOfferState(ctx, p)
	})
	bind("freebies.upsertCustomOffer", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[OfferItem](raw)
		if err != nil {
			return nil, err
		}
		return rt.UpsertCustomOffer(ctx, p)
	})
	bind("freebies.deleteCustomOffer", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, rt.DeleteCustomOffer(ctx, p.ID)
	})
}

func (rt *Runtime) registerVaultRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("freebies.upsertVaultKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[VaultKeyUpsertInput](raw)
		if err != nil {
			return nil, err
		}
		return rt.UpsertVaultKey(ctx, p)
	})
	bind("freebies.smartImportVaultKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[SmartVaultImportInput](raw)
		if err != nil {
			return nil, err
		}
		return rt.SmartImportVaultKey(ctx, p)
	})
	bind("freebies.deleteVaultKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, rt.DeleteVaultKey(ctx, p.ID)
	})
	bind("freebies.probeVaultKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return rt.ProbeVaultKey(ctx, p.ID)
	})
	bind("freebies.probeAllVaultKeys", func(ctx context.Context, _ json.RawMessage) (any, error) {
		total, healthy, err := rt.ProbeAllVaultKeys(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"total": total, "healthy": healthy}, nil
	})
	bind("freebies.copyVaultSnippet", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID     string `json:"id"`
			Format string `json:"format"`
		}](raw)
		if err != nil {
			return nil, err
		}
		snippet, err := rt.BuildVaultSnippet(ctx, p.ID, p.Format)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(snippet) == "" {
			return nil, errors.New(i18n.T("freebies.apiKeyNotSaved"))
		}
		return map[string]any{"snippet": snippet}, nil
	})
}

func (rt *Runtime) registerPolicyAndProxyRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("freebies.updatePolicy", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[PolicyConfig](raw)
		if err != nil {
			return nil, err
		}
		return rt.UpdatePolicy(ctx, p)
	})
	bind("freebies.upsertProxy", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[ProxyUpsertInput](raw)
		if err != nil {
			return nil, err
		}
		return rt.UpsertProxy(ctx, p)
	})
	bind("freebies.deleteProxy", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, rt.DeleteProxy(ctx, p.ID)
	})
	bind("freebies.testProxy", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID       string `json:"id"`
			ProbeURL string `json:"probeUrl"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return rt.TestProxy(ctx, p.ID, p.ProbeURL)
	})
}
