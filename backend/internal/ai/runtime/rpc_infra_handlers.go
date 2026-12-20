package runtime

import (
	"context"
	"encoding/json"
	"fmt"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

func (r *Runtime) registerInfraRPC(reg contract.RPCRegistrar) {
	r.registerRecycleAndHistoryRPC(reg)
	r.registerSettingsAndWakeupRPC(reg)
	r.registerProxyRPC(reg)
	r.registerFingerprintRPC(reg)
}

func (r *Runtime) registerRecycleAndHistoryRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.listRecycled", func(ctx context.Context, p platformParam) ([]spi.RecycledAccountView, error) {
		return r.Repo.ListRecycled(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.restoreRecycled", func(ctx context.Context, p struct {
		RecycleID string `json:"recycleId"`
	}) (spi.OverviewSnapshot, error) {
		acc, err := r.Repo.RestoreRecycled(ctx, p.RecycleID)
		if err != nil {
			return spi.OverviewSnapshot{}, err
		}
		r.NotifyPlatformChanged(acc.Platform)
		return r.BuildOverview(ctx), nil
	})
	contract.Handle(reg, "ai.purgeRecycled", func(ctx context.Context, p struct {
		RecycleIDs []string `json:"recycleIds"`
	}) ([]spi.RecycledAccountView, error) {
		if err := r.Repo.PurgeRecycled(ctx, p.RecycleIDs); err != nil {
			return nil, err
		}
		r.BroadcastOverview()
		return r.Repo.ListRecycled(ctx, "all")
	})
	contract.Handle(reg, "ai.emptyRecycleBin", func(ctx context.Context, p platformParam) (map[string]any, error) {
		if err := r.Repo.EmptyRecycleBin(ctx, p.Platform); err != nil {
			return nil, err
		}
		r.BroadcastOverview()
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.exportRecycled", func(ctx context.Context, p struct {
		RecycleIDs []string `json:"recycleIds"`
		Passphrase string   `json:"passphrase"`
	}) (map[string]any, error) {
		content, encrypted, err := r.Transfer.ExportRecycled(ctx, p.RecycleIDs, p.Passphrase)
		if err != nil {
			return nil, err
		}
		return map[string]any{"content": content, "encrypted": encrypted}, nil
	})
	contract.Handle(reg, "ai.listSwitchHistory", func(ctx context.Context, p platformParam) ([]spi.SwitchHistoryEntry, error) {
		return r.Automation.Safety.ListHistory(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.rollbackSwitch", func(ctx context.Context, p struct {
		SnapshotID string `json:"snapshotId"`
	}) (spi.OverviewSnapshot, error) {
		plat, err := r.Automation.Safety.RollbackSnapshot(ctx, p.SnapshotID)
		if err != nil {
			return spi.OverviewSnapshot{}, err
		}
		r.InvalidateReconcileCache()
		if plat != "" {
			r.ReconcilePlatform(ctx, plat)
			r.BroadcastPlatform(plat)
		}
		ov := r.BuildOverview(ctx)
		r.BroadcastOverviewWith(ov)
		return ov, nil
	})
}

func (r *Runtime) registerSettingsAndWakeupRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "ai.getGlobalSettings", func(ctx context.Context) (spi.GlobalAISettings, error) {
		return r.Repo.GetGlobalSettings(ctx), nil
	})
	contract.Handle(reg, "ai.updateGlobalSettings", func(ctx context.Context, gs spi.GlobalAISettings) (spi.GlobalAISettings, error) {
		gs.ScheduledPollingResetV1 = true
		spi.NormalizeGlobalAISettings(&gs)
		gs, err := r.Repo.UpdateGlobalSettings(ctx, func(current *spi.GlobalAISettings) {
			gs.PlatformStrategies = current.PlatformStrategies
			gs.PlatformStrategiesMigratedV1 = current.PlatformStrategiesMigratedV1
			gs.PlatformDefaultModeMigratedV1 = current.PlatformDefaultModeMigratedV1
			gs.LocalFirstZeroAutoMigratedV1 = current.LocalFirstZeroAutoMigratedV1
			*current = gs
		})
		if err != nil {
			return spi.GlobalAISettings{}, err
		}
		r.Automation.WakeAll()
		r.BroadcastOverview()
		return gs, nil
	})
	contract.Handle(reg, "ai.updatePlatformQuotaStrategy", r.handleUpdatePlatformQuotaStrategy)
	contract.Handle(reg, "ai.getPlatformSettings", func(ctx context.Context, p platformParam) (json.RawMessage, error) {
		cfg := r.Repo.GetPlatformSettings(ctx, p.Platform)
		if plug, ok := r.Plugin(p.Platform); ok {
			if sc := spi.ResolveCapabilities(plug).Meta.Settings; sc != nil {
				if len(cfg) == 0 {
					cfg = sc.DefaultPlatformSettings()
				} else {
					cfg = sc.NormalizePlatformSettings(cfg)
				}
			}
		}
		if len(cfg) == 0 {
			cfg = json.RawMessage(`{}`)
		}
		return cfg, nil
	})
	contract.Handle(reg, "ai.updatePlatformSettings", func(ctx context.Context, p struct {
		Platform string          `json:"platform"`
		Settings json.RawMessage `json:"settings"`
	}) (spi.PlatformSnapshot, error) {
		cfg := p.Settings
		if plug, ok := r.Plugin(p.Platform); ok {
			if sc := spi.ResolveCapabilities(plug).Meta.Settings; sc != nil {
				cfg = sc.NormalizePlatformSettings(cfg)
			}
		}
		if err := r.Repo.SavePlatformSettings(ctx, p.Platform, cfg); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		r.Automation.WakeAll()
		r.Automation.TriggerImmediateGuardCheck(p.Platform)
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.dryRunAutoSwitch", func(ctx context.Context, p platformParam) (spi.AutoSwitchDryRunResult, error) {
		return r.Automation.DryRunAutoSwitch(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.resetAutoSwitchGuard", func(ctx context.Context, p platformParam) (spi.PlatformSnapshot, error) {
		if err := r.Automation.ResetAutoSwitchGuard(ctx, p.Platform); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.upsertWakeupTask", func(ctx context.Context, in spi.WakeupTaskInput) (spi.WakeupTask, error) {
		task, err := r.Automation.UpsertWakeupTask(ctx, in)
		if err != nil {
			return spi.WakeupTask{}, err
		}
		r.NotifyPlatformChanged(task.Platform)
		return task, nil
	})
	contract.Handle(reg, "ai.deleteWakeupTask", func(ctx context.Context, p platformIDParam) (map[string]any, error) {
		if err := r.Automation.DeleteWakeupTask(ctx, p.ID); err != nil {
			return nil, err
		}
		if p.Platform != "" {
			r.NotifyPlatformChanged(p.Platform)
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.runWakeupTaskNow", func(ctx context.Context, p idParam) (spi.WakeupHistoryEntry, error) {
		return r.Automation.RunWakeupTaskNow(ctx, p.ID)
	})
	contract.Handle(reg, "ai.listWakeupHistory", func(ctx context.Context, p platformParam) ([]spi.WakeupHistoryEntry, error) {
		return r.Automation.ListWakeupHistory(ctx, p.Platform)
	})
}

type updateQuotaStrategyReq struct {
	Platform        string                          `json:"platform"`
	Entry           *spi.PlatformQuotaStrategyEntry `json:"entry"`
	PricingMode     string                          `json:"pricingMode"`
	DisplayCurrency string                          `json:"displayCurrency"`
}

func (r *Runtime) handleUpdatePlatformQuotaStrategy(ctx context.Context, p updateQuotaStrategyReq) (spi.GlobalAISettings, error) {
	plugin, ok := r.Plugin(p.Platform)
	if !ok {
		return spi.GlobalAISettings{}, fmt.Errorf("%s", i18n.T("ai.runtime.unknownPlatform", i18n.Vars{"platform": p.Platform}))
	}
	desc := plugin.Descriptor()
	hasPricing := p.PricingMode == "standard" || p.PricingMode == "promo"
	normCurrency := spi.NormalizeOptionalCurrency(p.DisplayCurrency)
	hasCurrency := normCurrency != ""
	if p.Entry == nil && !hasPricing && !hasCurrency {
		return spi.GlobalAISettings{}, fmt.Errorf("%s", i18n.T("ai.runtime.missingQuotaStrategyReq"))
	}
	gs, err := r.Repo.UpdateGlobalSettings(ctx, func(settings *spi.GlobalAISettings) {
		if settings.PlatformStrategies == nil {
			settings.PlatformStrategies = make(map[string]spi.PlatformQuotaStrategyEntry)
		}
		if p.Entry == nil {
			entry, exists := settings.PlatformStrategies[desc.ID]
			if !exists {
				entry.Strategy, entry.PricingMode = spi.ResolvePlatformQuotaStrategy(*settings, desc)
			}
			if hasPricing {
				entry.PricingMode = p.PricingMode
			}
			if hasCurrency {
				entry.DisplayCurrency = normCurrency
			}
			settings.PlatformStrategies[desc.ID] = spi.NormalizePlatformQuotaStrategyEntry(desc.ID, entry)
			return
		}
		prevCurrency := settings.PlatformStrategies[desc.ID].DisplayCurrency
		entry := spi.NormalizePlatformQuotaStrategyEntry(desc.ID, *p.Entry)
		if entry.DisplayCurrency == "" && prevCurrency != "" {
			entry.DisplayCurrency = spi.NormalizeOptionalCurrency(prevCurrency)
		}
		if hasCurrency {
			entry.DisplayCurrency = normCurrency
		}
		entry.PluginSettings = desc.SanitizeQuotaStrategySettings(entry.PluginSettings)
		entry.CustomPluginSettings = desc.SanitizeQuotaStrategySettings(entry.CustomPluginSettings)
		settings.PlatformStrategies[desc.ID] = entry
	})
	if err != nil {
		return spi.GlobalAISettings{}, err
	}
	r.Automation.WakeAll()
	r.NotifyPlatformChanged(desc.ID)
	r.BroadcastUsageUpdated(desc.ID)
	return gs, nil
}

func (r *Runtime) registerProxyRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "ai.listProxyProfiles", func(ctx context.Context) ([]spi.ProxyProfileView, error) {
		return r.Proxy.ListProfiles(ctx), nil
	})
	contract.Handle(reg, "ai.upsertProxyProfile", func(ctx context.Context, in spi.ProxyProfileInput) (spi.ProxyProfileView, error) {
		return r.Proxy.UpsertProfile(ctx, in)
	})
	contract.Handle(reg, "ai.deleteProxyProfile", func(ctx context.Context, p idParam) (map[string]any, error) {
		if err := r.Proxy.DeleteProfile(ctx, p.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.setAccountProxy", func(ctx context.Context, p struct {
		Platform  string                 `json:"platform"`
		AccountID string                 `json:"accountId"`
		Binding   spi.ProxyBindingConfig `json:"binding"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Proxy.SetAccountBinding(ctx, p.Platform, p.AccountID, p.Binding); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.setPlatformProxy", func(ctx context.Context, p struct {
		Platform string                 `json:"platform"`
		Binding  spi.ProxyBindingConfig `json:"binding"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Proxy.SetPlatformDefault(ctx, p.Platform, p.Binding); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.probeProxyProfile", func(ctx context.Context, p idParam) (spi.ProxyProbeResult, error) {
		return r.Proxy.ProbeProfile(ctx, p.ID)
	})
	contract.HandleNoParams(reg, "ai.probeAllProxies", func(ctx context.Context) (map[string]spi.ProxyProbeResult, error) {
		runCtx, done := r.Tasks.Register(ctx, ProbeAllProxiesTaskID)
		defer done()
		return r.Proxy.ProbeAll(runCtx), nil
	})
	contract.Handle(reg, "ai.probeProxyBinding", func(ctx context.Context, p struct {
		Binding       spi.ProxyBindingConfig `json:"binding"`
		Platform      string                 `json:"platform"`
		BindAccountID string                 `json:"bindAccountId"`
	}) (spi.ProxyProbeResult, error) {
		return r.Proxy.ProbeBinding(ctx, p.Binding, p.Platform, p.BindAccountID), nil
	})
}

func (r *Runtime) registerFingerprintRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "ai.listFingerprintProfiles", func(ctx context.Context) ([]spi.DeviceFingerprintProfile, error) {
		return r.Fingerprint.ListProfiles(ctx), nil
	})
	contract.Handle(reg, "ai.generateFingerprint", func(ctx context.Context, p struct {
		Name         string `json:"name"`
		PlatformHint string `json:"platformHint"`
	}) (spi.DeviceFingerprintProfile, error) {
		return r.Fingerprint.GenerateProfile(ctx, p.Name, p.PlatformHint)
	})
	contract.Handle(reg, "ai.captureHostFingerprint", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		Name     string `json:"name"`
	}) (spi.DeviceFingerprintProfile, error) {
		return r.Fingerprint.CaptureHostFingerprint(ctx, p.Platform, p.Name)
	})
	contract.Handle(reg, "ai.upsertFingerprint", func(ctx context.Context, in spi.FingerprintProfileInput) (spi.DeviceFingerprintProfile, error) {
		return r.Fingerprint.UpsertProfile(ctx, in)
	})
	contract.Handle(reg, "ai.deleteFingerprint", func(ctx context.Context, p idParam) (map[string]any, error) {
		if err := r.Fingerprint.DeleteProfile(ctx, p.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.setAccountFingerprint", func(ctx context.Context, p struct {
		Platform  string `json:"platform"`
		AccountID string `json:"accountId"`
		ProfileID string `json:"profileId"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Fingerprint.SetAccountBinding(ctx, p.Platform, p.AccountID, p.ProfileID); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
}
