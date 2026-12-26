package accountdetail

import (
	"context"
	"fmt"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// PluginLookup 抽象按平台 ID 查找已注册插件的只读端口。
type PluginLookup func(platformID string) (spi.PlatformPlugin, bool)

// RPCContracts 返回账号详情与风控时间线相关的全部核心 RPC 契约声明。
func RPCContracts() []contract.RPCSchemaEntry {
	return []contract.RPCSchemaEntry{
		{Method: "ai.getAccountDetail", ReqTS: "{ platform: string; accountId: string }", RespTS: "AccountDetailView", RespType: spi.AccountDetailView{}},
		{Method: "ai.addAccountRiskEvent", ReqTS: "{ platform: string; accountId: string; kind: string; reasonCode?: string; summary: string; note?: string; occurredAt?: number }", RespTS: "AccountDetailView", RespType: spi.AccountDetailView{}},
		{Method: "ai.updateAccountRiskEventNote", ReqTS: "{ platform: string; accountId: string; eventId: string; note: string }", RespTS: "AccountDetailView", RespType: spi.AccountDetailView{}},
		{Method: "ai.deleteAccountRiskEvent", ReqTS: "{ platform: string; accountId: string; eventId: string }", RespTS: "AccountDetailView", RespType: spi.AccountDetailView{}},
	}
}

// RegisterRPC 向统一 JSON-RPC 服务器注册账号详情与风控时间线路由。
func RegisterRPC(reg contract.RPCRegistrar, repo *store.Repository, usageEngine *usage.Engine, lookup PluginLookup, checkSnapshots ...func([]spi.SwitchHistoryEntry)) {
	applySnapshots := func(view spi.AccountDetailView) spi.AccountDetailView {
		for _, fn := range checkSnapshots {
			if fn != nil {
				fn(view.LocalActivity.SwitchHistory)
			}
		}
		return view
	}
	contract.Handle(reg, "ai.getAccountDetail", func(ctx context.Context, p struct {
		Platform  string `json:"platform"`
		AccountID string `json:"accountId"`
	}) (spi.AccountDetailView, error) {
		plug, ok := lookup(p.Platform)
		if !ok {
			return spi.AccountDetailView{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		view, err := GetDetail(ctx, repo, usageEngine, plug, p.AccountID)
		if err != nil {
			return spi.AccountDetailView{}, err
		}
		return applySnapshots(view), nil
	})
	contract.Handle(reg, "ai.addAccountRiskEvent", func(ctx context.Context, in spi.AddAccountRiskEventInput) (spi.AccountDetailView, error) {
		plug, ok := lookup(in.Platform)
		if !ok {
			return spi.AccountDetailView{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": in.Platform}))
		}
		view, err := AddManualEvent(ctx, repo, usageEngine, plug, in)
		if err != nil {
			return spi.AccountDetailView{}, err
		}
		return applySnapshots(view), nil
	})
	contract.Handle(reg, "ai.updateAccountRiskEventNote", func(ctx context.Context, p struct {
		Platform  string `json:"platform"`
		AccountID string `json:"accountId"`
		EventID   string `json:"eventId"`
		Note      string `json:"note"`
	}) (spi.AccountDetailView, error) {
		plug, ok := lookup(p.Platform)
		if !ok {
			return spi.AccountDetailView{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		view, err := UpdateEventNote(ctx, repo, usageEngine, plug, p.AccountID, p.EventID, p.Note)
		if err != nil {
			return spi.AccountDetailView{}, err
		}
		return applySnapshots(view), nil
	})
	contract.Handle(reg, "ai.deleteAccountRiskEvent", func(ctx context.Context, p struct {
		Platform  string `json:"platform"`
		AccountID string `json:"accountId"`
		EventID   string `json:"eventId"`
	}) (spi.AccountDetailView, error) {
		plug, ok := lookup(p.Platform)
		if !ok {
			return spi.AccountDetailView{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		view, err := DeleteManualEvent(ctx, repo, usageEngine, plug, p.AccountID, p.EventID)
		if err != nil {
			return spi.AccountDetailView{}, err
		}
		return applySnapshots(view), nil
	})
}
