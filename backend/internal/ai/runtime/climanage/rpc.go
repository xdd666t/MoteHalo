package climanage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

// AllPluginsFunc 提供当前已注册的全部平台插件列表。
type AllPluginsFunc func() []spi.PlatformPlugin

// RPCContracts 返回统一 CLI 版本管理中心的核心 RPC 契约声明。
func RPCContracts() []contract.RPCSchemaEntry {
	return []contract.RPCSchemaEntry{
		{Method: "ai.listManagedCLIs", ReqTS: "{ checkRemote?: boolean; forceRemote?: boolean }", RespTS: "{ items: CLIStatusItem[] }"},
		{Method: "ai.startCLIUpgrade", ReqTS: "{ id: string; preferManaged?: boolean }", RespTS: "CLIStatusItem", RespType: spi.CLIStatusItem{}},
		{Method: "ai.cancelCLIUpgrade", ReqTS: "{ id: string }", RespTS: "CLIStatusItem", RespType: spi.CLIStatusItem{}},
		{Method: "ai.setCLICustomPath", ReqTS: "{ id: string; path: string }", RespTS: "CLIStatusItem", RespType: spi.CLIStatusItem{}},
		{Method: "ai.openCLIDirectory", ReqTS: "{ path: string }", RespTS: "{ ok: boolean; dir: string }"},
	}
}

// RegisterRPC 向统一 JSON-RPC 服务器注册平台无关的 CLI 管理路由。
func RegisterRPC(reg contract.RPCRegistrar, repo *store.Repository, allPlugins AllPluginsFunc) {
	contract.Handle(reg, "ai.listManagedCLIs", func(ctx context.Context, p struct {
		CheckRemote bool `json:"checkRemote"`
		ForceRemote bool `json:"forceRemote"`
	}) (map[string]any, error) {
		return map[string]any{"items": listManagedCLIs(ctx, allPlugins(), p.CheckRemote, p.ForceRemote)}, nil
	})
	contract.Handle(reg, "ai.startCLIUpgrade", func(ctx context.Context, p struct {
		ID            string `json:"id"`
		PreferManaged bool   `json:"preferManaged"`
	}) (spi.CLIStatusItem, error) {
		prov, _, err := resolveCLIProvider(ctx, allPlugins(), p.ID)
		if err != nil {
			return spi.CLIStatusItem{}, err
		}
		return prov.StartCLIUpgrade(ctx, strings.TrimSpace(p.ID), spi.CLIUpgradeOptions{PreferManaged: p.PreferManaged})
	})
	contract.Handle(reg, "ai.cancelCLIUpgrade", func(ctx context.Context, p struct {
		ID string `json:"id"`
	}) (spi.CLIStatusItem, error) {
		prov, _, err := resolveCLIProvider(ctx, allPlugins(), p.ID)
		if err != nil {
			return spi.CLIStatusItem{}, err
		}
		return prov.CancelCLIUpgrade(ctx, strings.TrimSpace(p.ID))
	})
	contract.Handle(reg, "ai.setCLICustomPath", func(ctx context.Context, p struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}) (spi.CLIStatusItem, error) {
		return handleSetCLICustomPath(ctx, repo, allPlugins(), p.ID, p.Path)
	})
	contract.Handle(reg, "ai.openCLIDirectory", func(_ context.Context, p struct {
		Path string `json:"path"`
	}) (map[string]any, error) {
		dir, err := resolveOpenableDirectory(p.Path)
		if err != nil {
			return nil, err
		}
		if err := foundation.OpenPath(dir); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "dir": dir}, nil
	})
}

func listManagedCLIs(ctx context.Context, plugins []spi.PlatformPlugin, checkRemote, forceRemote bool) []spi.CLIStatusItem {
	var providers []spi.CLIManageCapable
	for _, plug := range plugins {
		if mgr := spi.ResolveCapabilities(plug).Meta.CLIManage; mgr != nil {
			providers = append(providers, mgr)
		}
	}
	if len(providers) == 0 {
		return []spi.CLIStatusItem{}
	}
	results := make([][]spi.CLIStatusItem, len(providers))
	if len(providers) == 1 {
		results[0] = providers[0].ListCLIStatuses(ctx, checkRemote, forceRemote)
	} else {
		var wg sync.WaitGroup
		for i, prov := range providers {
			wg.Add(1)
			go func(idx int, p spi.CLIManageCapable) {
				defer wg.Done()
				results[idx] = p.ListCLIStatuses(ctx, checkRemote, forceRemote)
			}(i, prov)
		}
		wg.Wait()
	}
	out := make([]spi.CLIStatusItem, 0, len(providers))
	for _, slice := range results {
		out = append(out, slice...)
	}
	return out
}

func resolveCLIProvider(ctx context.Context, plugins []spi.PlatformPlugin, cliID string) (spi.CLIManageCapable, spi.CLIStatusItem, error) {
	want := strings.TrimSpace(cliID)
	for _, plug := range plugins {
		mgr := spi.ResolveCapabilities(plug).Meta.CLIManage
		if mgr == nil {
			continue
		}
		for _, item := range mgr.ListCLIStatuses(ctx, false, false) {
			if strings.EqualFold(item.ID, want) {
				return mgr, item, nil
			}
		}
	}
	return nil, spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliNotFound", i18n.Vars{"id": want}))
}

func handleSetCLICustomPath(ctx context.Context, repo *store.Repository, plugins []spi.PlatformPlugin, cliID, rawPath string) (spi.CLIStatusItem, error) {
	prov, item, err := resolveCLIProvider(ctx, plugins, cliID)
	if err != nil {
		return spi.CLIStatusItem{}, err
	}
	key := strings.TrimSpace(item.CustomPathKey)
	if key == "" {
		return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliCustomPathUnsupported"))
	}
	cleaned := strings.Trim(strings.TrimSpace(rawPath), `"'`)
	if cleaned != "" {
		st, statErr := os.Stat(cleaned)
		if statErr != nil || st.IsDir() {
			return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliCustomPathInvalid", i18n.Vars{"path": cleaned}))
		}
	}
	if _, err := repo.UpdateGlobalSettings(ctx, func(gs *spi.GlobalAISettings) {
		if gs.CustomClientPaths == nil {
			gs.CustomClientPaths = make(map[string]string)
		}
		if cleaned == "" {
			delete(gs.CustomClientPaths, key)
		} else {
			gs.CustomClientPaths[key] = cleaned
		}
	}); err != nil {
		return spi.CLIStatusItem{}, err
	}
	prov.OnCLICustomPathChanged(ctx, item.ID)
	for _, updated := range prov.ListCLIStatuses(ctx, false, false) {
		if strings.EqualFold(updated.ID, item.ID) {
			return updated, nil
		}
	}
	return item, nil
}

func resolveOpenableDirectory(raw string) (string, error) {
	cleaned := strings.Trim(strings.TrimSpace(raw), `"'`)
	if cleaned == "" {
		return "", fmt.Errorf("%s", i18n.T("ai.runtime.cliDirInvalid", i18n.Vars{"path": raw}))
	}
	st, err := os.Stat(cleaned)
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.runtime.cliDirInvalid", i18n.Vars{"path": cleaned}))
	}
	dir := cleaned
	if !st.IsDir() {
		dir = filepath.Dir(cleaned)
		if dst, dErr := os.Stat(dir); dErr != nil || !dst.IsDir() {
			return "", fmt.Errorf("%s", i18n.T("ai.runtime.cliDirInvalid", i18n.Vars{"path": dir}))
		}
	}
	return dir, nil
}
