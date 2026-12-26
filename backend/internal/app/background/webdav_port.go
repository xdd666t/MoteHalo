package background

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/freebies"
	"motehalo/backend/internal/feature/settings"
	"motehalo/backend/internal/feature/systools"
	"motehalo/backend/internal/feature/webdav"
)

func (p *backgroundWebdavPort) filterPortableTrace(all map[string]string) map[string]string {
	out := make(map[string]string, len(all))
	for k, v := range all {
		if p.g.Store.IsNonPortableTraceKey(k) {
			continue
		}
		out[k] = v
	}
	return out
}

func decodeInto[T any](v any, dst *T) bool {
	if v == nil {
		return false
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

type backgroundWebdavPort struct {
	g *RuntimeGraph
}

func (g *RuntimeGraph) newWebdavDataPort() webdav.DataPort {
	return &backgroundWebdavPort{g: g}
}

func (p *backgroundWebdavPort) CollectPortableData() (webdav.PortableData, webdav.ManifestStats, error) {
	curSettings := p.g.SettingsRuntime.Snapshot().Settings
	aiBundle := p.g.AIRuntime.Transfer.ExportSyncBundle(context.Background())
	taskbarCfg := p.g.SysToolsRuntime.ExportTaskbarConfig()
	hosts := p.g.SysToolsRuntime.ExportHostsProfiles()
	var freebiesBundle *freebies.PortableBundle
	var freebiesKeys int
	if p.g.FreebiesRuntime != nil {
		fb, fbErr := p.g.FreebiesRuntime.ExportPortableBundle(context.Background())
		if fbErr != nil {
			return webdav.PortableData{}, webdav.ManifestStats{}, fbErr
		}
		freebiesBundle = &fb
		freebiesKeys = len(fb.VaultKeys)
	}
	trace := p.g.Store.PortableTraceSnapshot()

	counts := make(map[string]int)
	for _, a := range aiBundle.Accounts {
		counts[a.Platform]++
	}
	stats := webdav.ManifestStats{
		HasSettings:        true,
		HasAISettings:      aiBundle.GlobalSettings != nil || len(aiBundle.PlatformSettings) > 0,
		HasTaskbarConfig:   true,
		GroupCount:         len(aiBundle.Groups),
		WakeupTaskCount:    len(aiBundle.WakeupTasks),
		ProxyCount:         len(aiBundle.Proxies),
		FingerprintCount:   len(aiBundle.Fingerprints),
		InstanceCount:      len(aiBundle.Instances),
		HostsProfileCount: len(hosts),
		FreebiesKeyCount:  freebiesKeys,
		TraceKeyCount:     len(trace),
	}
	stats.ApplyAIPlatformCounts(counts)
	return webdav.PortableData{
		Settings:        curSettings,
		AI:              aiBundle,
		TaskbarConfig:   taskbarCfg,
		HostsProfile:    hosts,
		Freebies:        freebiesBundle,
		Trace:           trace,
	}, stats, nil
}

func (p *backgroundWebdavPort) DiffPortableData(incoming webdav.PortableData, mode string) (webdav.SyncDiffPreview, error) {
	if mode != "replace" {
		mode = "merge"
	}
	var modules []webdav.ModuleDiff
	addMod := func(label string, added, updated, kept, removed int) {
		if added == 0 && updated == 0 && kept == 0 && removed == 0 {
			return
		}
		modules = append(modules, webdav.ModuleDiff{
			Label:     label,
			Added:     added,
			Updated:   updated,
			KeptLocal: kept,
			Removed:   removed,
		})
	}

	inSettings := settings.DefaultSettings()
	if decodeInto(incoming.Settings, &inSettings) {
		localSettings := p.g.SettingsRuntime.Snapshot().Settings
		if reflect.DeepEqual(localSettings, inSettings) {
			addMod(i18n.T("background.webdavDiff.settings"), 0, 0, 1, 0)
		} else {
			addMod(i18n.T("background.webdavDiff.settings"), 0, 1, 0, 0)
		}
	}

	var inAI spi.PortableBundleV2
	if decodeInto(incoming.AI, &inAI) {
		for _, m := range p.g.AIRuntime.Transfer.DiffSyncModules(context.Background(), inAI, mode) {
			addMod(m.Label, m.Added, m.Updated, m.KeptLocal, m.Removed)
		}
	}

	var inTaskbar contract.TaskbarMonitorConfig
	if decodeInto(incoming.TaskbarConfig, &inTaskbar) {
		u, k := p.g.SysToolsRuntime.DiffTaskbarConfig(inTaskbar)
		addMod(i18n.T("background.webdavDiff.taskbar"), 0, u, k, 0)
	}

	var inHosts []systools.HostsProfile
	if decodeInto(incoming.HostsProfile, &inHosts) {
		a, u, k, r := p.g.SysToolsRuntime.DiffHostsProfiles(inHosts, mode)
		addMod(i18n.T("background.webdavDiff.hosts"), a, u, k, r)
	}

	var inFreebies freebies.PortableBundle
	if p.g.FreebiesRuntime != nil && decodeInto(incoming.Freebies, &inFreebies) {
		a, u, k, r := p.g.FreebiesRuntime.DiffPortableBundle(context.Background(), inFreebies, mode)
		addMod(i18n.T("background.webdavDiff.freebies"), a, u, k, r)
	}

	if len(incoming.Trace) > 0 || mode == "replace" {
		a, u, k, r := p.diffPortableTrace(incoming.Trace, mode)
		addMod(i18n.T("background.webdavDiff.trace"), a, u, k, r)
	}

	out := webdav.SyncDiffPreview{Mode: mode, Modules: modules}
	for _, m := range modules {
		out.TotalAdded += m.Added
		out.TotalUpdated += m.Updated
		out.TotalKept += m.KeptLocal
		out.TotalRemoved += m.Removed
	}
	return out, nil
}

func (p *backgroundWebdavPort) diffPortableTrace(incoming map[string]string, mode string) (added, updated, kept, removed int) {
	localTrace := p.g.Store.PortableTraceSnapshot()
	inTrace := p.filterPortableTrace(incoming)
	for k, v := range inTrace {
		lv, exists := localTrace[k]
		if !exists {
			added++
		} else if lv != v {
			updated++
		} else {
			kept++
		}
	}
	if mode != "replace" {
		return added, updated, kept, 0
	}
	defaults := p.g.Store.AllowedTraceDefaults()
	for k, lv := range localTrace {
		if _, inIncoming := inTrace[k]; inIncoming {
			continue
		}
		if defVal, isStatic := defaults[k]; !isStatic || lv != defVal {
			removed++
		}
	}
	return added, updated, kept, removed
}

func (p *backgroundWebdavPort) ApplyPortableData(ctx context.Context, incoming webdav.PortableData, mode string) (webdav.SyncDiffPreview, error) {
	if mode != "replace" {
		mode = "merge"
	}
	diff, err := p.DiffPortableData(incoming, mode)
	if err != nil {
		return webdav.SyncDiffPreview{}, err
	}

	inSettings := settings.DefaultSettings()
	if decodeInto(incoming.Settings, &inSettings) {
		if _, sErr := p.g.SettingsRuntime.UpdateFromBackup(ctx, inSettings); sErr != nil {
			return webdav.SyncDiffPreview{}, sErr
		}
	}

	var inAI spi.PortableBundleV2
	if decodeInto(incoming.AI, &inAI) {
		if aErr := p.g.AIRuntime.Transfer.ApplySyncBundle(ctx, inAI, mode); aErr != nil {
			return webdav.SyncDiffPreview{}, aErr
		}
	}

	var inTaskbar contract.TaskbarMonitorConfig
	if decodeInto(incoming.TaskbarConfig, &inTaskbar) {
		if tbErr := p.g.SysToolsRuntime.ApplyTaskbarConfig(ctx, inTaskbar, mode); tbErr != nil {
			return webdav.SyncDiffPreview{}, tbErr
		}
	}

	var inHosts []systools.HostsProfile
	if decodeInto(incoming.HostsProfile, &inHosts) {
		if _, _, _, _, hErr := p.g.SysToolsRuntime.ApplyHostsProfiles(ctx, inHosts, mode); hErr != nil {
			return webdav.SyncDiffPreview{}, hErr
		}
	}

	var inFreebies freebies.PortableBundle
	if p.g.FreebiesRuntime != nil && decodeInto(incoming.Freebies, &inFreebies) {
		if fErr := p.g.FreebiesRuntime.ApplyPortableBundle(ctx, inFreebies, mode); fErr != nil {
			return webdav.SyncDiffPreview{}, fErr
		}
	}

	if len(incoming.Trace) > 0 || mode == "replace" {
		inTrace := p.filterPortableTrace(incoming.Trace)
		cleanUpdates := make(map[string]string, len(inTrace))
		for k, v := range inTrace {
			if strings.TrimSpace(k) != "" {
				cleanUpdates[k] = v
			}
		}
		if mode == "replace" {
			fullSnap, tErr := p.g.Store.ReplacePortableTrace(ctx, cleanUpdates, time.Now().UnixMilli())
			if tErr != nil {
				return webdav.SyncDiffPreview{}, tErr
			}
			p.g.applyTraceSideEffects(fullSnap)
			if p.g.RPCServer != nil {
				p.g.RPCServer.Broadcast("trace.updated", map[string]any{"updates": fullSnap, "replace": true})
			}
		} else if len(cleanUpdates) > 0 {
			if _, tErr := p.g.Store.WriteTraceBatch(ctx, cleanUpdates, time.Now().UnixMilli()); tErr != nil {
				return webdav.SyncDiffPreview{}, tErr
			}
			p.g.applyTraceSideEffects(cleanUpdates)
			if p.g.RPCServer != nil {
				p.g.RPCServer.Broadcast("trace.updated", map[string]any{"updates": cleanUpdates})
			}
		}
	}

	return diff, nil
}
