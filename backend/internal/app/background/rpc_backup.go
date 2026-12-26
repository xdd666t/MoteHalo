package background

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/freebies"
	"motehalo/backend/internal/feature/settings"
	"motehalo/backend/internal/feature/systools"
)

func (g *RuntimeGraph) handleExportBackupRPC(ctx context.Context, raw json.RawMessage) (any, error) {
	p, err := contract.DecodeParams[struct {
		Passphrase string `json:"passphrase"`
	}](raw)
	if err != nil {
		return nil, err
	}
	extra := map[string]any{
		"aiBundle": g.AIRuntime.Transfer.ExportSyncBundle(ctx),
	}
	if g.SysToolsRuntime != nil {
		extra["taskbarConfig"] = g.SysToolsRuntime.ExportTaskbarConfig()
		extra["hostsProfiles"] = g.SysToolsRuntime.ExportHostsProfiles()
	}
	if g.FreebiesRuntime != nil {
		fb, fbErr := g.FreebiesRuntime.ExportPortableBundle(ctx)
		if fbErr != nil {
			return nil, fbErr
		}
		extra["freebies"] = fb
	}
	if g.Store != nil {
		extra["trace"] = g.Store.PortableTraceSnapshot()
	}
	backupPath, htmlPath, expErr := g.SettingsRuntime.ExportBackup(p.Passphrase, extra)
	if expErr != nil {
		return nil, expErr
	}
	return map[string]any{"backupPath": backupPath, "decryptorHtmlPath": htmlPath}, nil
}

type decodedBackupModules struct {
	hasTaskbar  bool
	taskbarCfg  contract.TaskbarMonitorConfig
	hasHosts    bool
	hosts       []systools.HostsProfile
	hasFreebies bool
	freebies    freebies.PortableBundle
	hasAI       bool
	aiBundle    spi.PortableBundleV2
}

func hasJSONPayload(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

func (g *RuntimeGraph) decodeBackupModules(restoreSettings, restoreAI bool, bundle *settings.DecodedBackupBundle) (decodedBackupModules, error) {
	var dec decodedBackupModules
	if restoreSettings {
		if hasJSONPayload(bundle.TaskbarConfig) {
			if err := json.Unmarshal(bundle.TaskbarConfig, &dec.taskbarCfg); err != nil {
				return decodedBackupModules{}, fmt.Errorf("%s", i18n.T("background.rpc.invalidBackupModule", "taskbarConfig", err.Error()))
			}
			dec.hasTaskbar = true
		}
		if hasJSONPayload(bundle.HostsProfiles) {
			if err := json.Unmarshal(bundle.HostsProfiles, &dec.hosts); err != nil {
				return decodedBackupModules{}, fmt.Errorf("%s", i18n.T("background.rpc.invalidBackupModule", "hostsProfiles", err.Error()))
			}
			dec.hasHosts = true
		}
		if hasJSONPayload(bundle.Freebies) {
			if err := json.Unmarshal(bundle.Freebies, &dec.freebies); err != nil {
				return decodedBackupModules{}, fmt.Errorf("%s", i18n.T("background.rpc.invalidBackupModule", "freebies", err.Error()))
			}
			if err := freebies.ValidatePortableBundle(dec.freebies); err != nil {
				return decodedBackupModules{}, fmt.Errorf("%s", i18n.T("background.rpc.invalidBackupModule", "freebies", err.Error()))
			}
			dec.hasFreebies = true
		}
	}
	if restoreAI && hasJSONPayload(bundle.AIBundle) {
		if err := json.Unmarshal(bundle.AIBundle, &dec.aiBundle); err != nil {
			return decodedBackupModules{}, fmt.Errorf("%s", i18n.T("background.rpc.invalidBackupModule", "aiBundle", err.Error()))
		}
		dec.hasAI = true
	}
	return dec, nil
}

type backupRestoreCounts struct {
	restoredSettings bool
	restoredTaskbar  bool
	restoredHosts    int
	restoredFreebies int
	restoredTrace    int
	restoredAccounts int
}

func (g *RuntimeGraph) handleImportBackupRPC(ctx context.Context, raw json.RawMessage) (any, error) {
	p, err := contract.DecodeParams[struct {
		Path            string `json:"path"`
		Passphrase      string `json:"passphrase"`
		RestoreSettings bool   `json:"restoreSettings"`
		RestoreAI       bool   `json:"restoreAI"`
	}](raw)
	if err != nil {
		return nil, err
	}
	prev, bundle, err := settings.PreviewBackup(p.Path, p.Passphrase)
	if err != nil {
		return nil, err
	}
	if prev.NeedsPassword || bundle == nil {
		return nil, fmt.Errorf("%s", i18n.T("background.rpc.encryptedBackupNeedPass"))
	}
	dec, err := g.decodeBackupModules(p.RestoreSettings, p.RestoreAI, bundle)
	if err != nil {
		return nil, err
	}
	counts, err := g.restoreBackupSettingsDomain(ctx, p.RestoreSettings, bundle, dec)
	if err != nil {
		return nil, err
	}
	traceCnt, err := g.restoreBackupTrace(ctx, p.RestoreSettings, p.RestoreAI, bundle.Trace)
	if err != nil {
		return nil, err
	}
	counts.restoredTrace = traceCnt
	if dec.hasAI {
		if err = g.AIRuntime.Transfer.ApplySyncBundle(ctx, dec.aiBundle, "merge"); err != nil {
			return nil, err
		}
		counts.restoredAccounts = len(dec.aiBundle.Accounts)
	}
	return map[string]any{
		"restoredSettings": counts.restoredSettings,
		"restoredTaskbar":  counts.restoredTaskbar,
		"restoredHosts":    counts.restoredHosts,
		"restoredFreebies": counts.restoredFreebies,
		"restoredTrace":    counts.restoredTrace,
		"restoredAccounts": counts.restoredAccounts,
	}, nil
}

func (g *RuntimeGraph) restoreBackupSettingsDomain(ctx context.Context, restoreSettings bool, bundle *settings.DecodedBackupBundle, dec decodedBackupModules) (backupRestoreCounts, error) {
	var counts backupRestoreCounts
	if !restoreSettings {
		return counts, nil
	}
	if bundle.Settings != nil {
		if _, err := g.SettingsRuntime.UpdateFromBackup(ctx, *bundle.Settings); err != nil {
			return counts, err
		}
		counts.restoredSettings = true
	}
	if g.SysToolsRuntime != nil {
		if dec.hasTaskbar {
			if err := g.SysToolsRuntime.ApplyTaskbarConfig(ctx, dec.taskbarCfg, "merge"); err != nil {
				return counts, err
			}
			counts.restoredTaskbar = true
		}
		if dec.hasHosts {
			if _, _, _, _, err := g.SysToolsRuntime.ApplyHostsProfiles(ctx, dec.hosts, "merge"); err != nil {
				return counts, err
			}
			counts.restoredHosts = len(dec.hosts)
		}
	}
	if g.FreebiesRuntime != nil && dec.hasFreebies {
		if err := g.FreebiesRuntime.ApplyPortableBundle(ctx, dec.freebies, "merge"); err != nil {
			return counts, err
		}
		counts.restoredFreebies = len(dec.freebies.VaultKeys) + len(dec.freebies.Proxies) +
			len(dec.freebies.CustomFeeds) + len(dec.freebies.CustomOffers) + len(dec.freebies.OfferStates)
	}
	return counts, nil
}

func (g *RuntimeGraph) restoreBackupTrace(ctx context.Context, restoreSettings, restoreAI bool, trace map[string]string) (int, error) {
	if (!restoreSettings && !restoreAI) || g.Store == nil || len(trace) == 0 {
		return 0, nil
	}
	cleanTrace := make(map[string]string, len(trace))
	for k, v := range trace {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" || g.Store.IsNonPortableTraceKey(cleanKey) {
			continue
		}
		isAIKey := isAITraceNamespaceKey(cleanKey)
		if (isAIKey && !restoreAI) || (!isAIKey && !restoreSettings) {
			continue
		}
		cleanTrace[cleanKey] = v
	}
	if len(cleanTrace) == 0 {
		return 0, nil
	}
	if _, err := g.Store.WriteTraceBatch(ctx, cleanTrace, time.Now().UnixMilli()); err != nil {
		return 0, err
	}
	g.applyTraceSideEffects(cleanTrace)
	if g.RPCServer != nil {
		g.RPCServer.Broadcast("trace.updated", map[string]any{"updates": cleanTrace})
	}
	return len(cleanTrace), nil
}

func isAITraceNamespaceKey(key string) bool {
	if strings.HasPrefix(key, "ai.") {
		return true
	}
	for _, plug := range defaultAIPlugins() {
		id := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
		if id != "" && strings.HasPrefix(key, id+".") {
			return true
		}
	}
	return false
}
