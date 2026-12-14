package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"mote/backend/internal/ai/spi"
)

func (s *Service) exportProxyBinding(cfg spi.ProxyBindingConfig) spi.PortableProxyBinding {
	out := spi.PortableProxyBinding{
		Mode:              cfg.Mode,
		ProfileID:         cfg.ProfileID,
		CustomURL:         cfg.CustomURL,
		CustomURLRedacted: cfg.CustomURLRedacted,
		ExpectedCountry:   cfg.ExpectedCountry,
		BypassList:        cfg.BypassList,
		FailClosed:        cfg.FailClosed,
		StrictDNSGuard:    cfg.StrictDNSGuard,
		WebRTCLeakGuard:   cfg.WebRTCLeakGuard,
	}
	if cfg.CustomAuthSealed != "" && s.env != nil {
		out.CustomAuthPlain = s.env.OpenSecret(cfg.CustomAuthSealed)
	}
	return out
}

func (s *Service) importProxyBinding(in spi.PortableProxyBinding) spi.ProxyBindingConfig {
	out := spi.ProxyBindingConfig{
		Mode:              in.Mode,
		ProfileID:         in.ProfileID,
		CustomURL:         in.CustomURL,
		CustomURLRedacted: in.CustomURLRedacted,
		ExpectedCountry:   in.ExpectedCountry,
		BypassList:        in.BypassList,
		FailClosed:        in.FailClosed,
		StrictDNSGuard:    in.StrictDNSGuard,
		WebRTCLeakGuard:   in.WebRTCLeakGuard,
	}
	if strings.TrimSpace(in.CustomAuthPlain) != "" && s.env != nil {
		if sealed, err := s.env.SealSecret(in.CustomAuthPlain); err == nil {
			out.CustomAuthSealed = sealed
		}
	}
	return out
}

func (s *Service) managedInstancesRoot() string {
	base := ""
	home := ""
	if s.env != nil {
		base = strings.TrimSpace(s.env.AppPaths.DataDir)
		home = s.env.Home
	}
	if base == "" {
		base = filepath.Join(home, ".mote")
	}
	return filepath.Join(base, "ai_instances")
}

func isInsideDir(targetPath, rootDir string) bool {
	if strings.TrimSpace(targetPath) == "" || strings.TrimSpace(rootDir) == "" {
		return false
	}
	absTarget, err1 := filepath.Abs(targetPath)
	absRoot, err2 := filepath.Abs(rootDir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	return rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

func (s *Service) exportUsagePortableData(ctx context.Context, platformFilter string, bundle *spi.PortableBundleV2) {
	if bundle == nil || s.repo == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformFilter))
	allPrefs := s.repo.ListAllAccountUsagePrefs(ctx)
	for _, pref := range allPrefs {
		if plat == "" || plat == "all" || strings.EqualFold(pref.Platform, plat) {
			bundle.AccountUsagePrefs = append(bundle.AccountUsagePrefs, pref)
		}
	}
	if s.host != nil {
		for _, plug := range s.host.AllPlugins() {
			cc := spi.ResolveCapabilities(plug).Usage.Calibration
			ok := cc != nil
			if !ok {
				continue
			}
			pid := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
			if plat != "" && plat != "all" && pid != plat {
				continue
			}
			if b := cc.ExportUsageCalibrationBundle(); len(b.Memories) > 0 || len(b.DeviceLedgers) > 0 || len(b.WeeklyHistory) > 0 || len(b.OfficialShifts) > 0 {
				bundle.UsageCalibrationMemories = append(bundle.UsageCalibrationMemories, b.Memories...)
				bundle.UsageDeviceCycleLedgers = append(bundle.UsageDeviceCycleLedgers, b.DeviceLedgers...)
				bundle.UsageWeeklyHistory = append(bundle.UsageWeeklyHistory, b.WeeklyHistory...)
				bundle.UsageOfficialShifts = append(bundle.UsageOfficialShifts, b.OfficialShifts...)
			}
		}
	}
}

func (s *Service) exportInfraIntoBundle(ctx context.Context, bundle *spi.PortableBundleV2) {
	if bundle == nil || s.repo == nil {
		return
	}
	if schedules := s.repo.ListAllCheckinSchedules(ctx); len(schedules) > 0 {
		bundle.CheckinSchedules = schedules
	}
	if proxies, err := s.repo.ListProxyProfiles(ctx); err == nil && len(proxies) > 0 {
		out := make([]spi.PortableProxyProfile, 0, len(proxies))
		for _, p := range proxies {
			pp := spi.PortableProxyProfile{
				ID:              p.ID,
				Name:            p.Name,
				Scheme:          p.Scheme,
				Host:            p.Host,
				Port:            p.Port,
				Username:        p.Username,
				ExpectedCountry: p.ExpectedCountry,
				BypassList:      p.BypassList,
				Notes:           p.Notes,
				CreatedAt:       p.CreatedAt,
				UpdatedAt:       p.UpdatedAt,
			}
			if p.PasswordSealed != "" && s.env != nil {
				pp.Password = s.env.OpenSecret(p.PasswordSealed)
			}
			out = append(out, pp)
		}
		bundle.Proxies = out
	}
	if bindings := s.repo.ListAllProxyBindings(ctx); len(bindings) > 0 {
		out := make(map[string]spi.PortableProxyBinding, len(bindings))
		for k, v := range bindings {
			out[k] = s.exportProxyBinding(v)
		}
		bundle.ProxyBindings = out
	}
	if fps, err := s.repo.ListFingerprintProfiles(ctx); err == nil && len(fps) > 0 {
		bundle.Fingerprints = fps
	}
	if fpBindings := s.repo.ListAllFingerprintBindings(ctx); len(fpBindings) > 0 {
		bundle.FingerprintBindings = fpBindings
	}
	if insts, err := s.repo.ListInstances(ctx, "all"); err == nil && len(insts) > 0 {
		out := make([]spi.PortableManagedInstance, 0, len(insts))
		for _, inst := range insts {
			out = append(out, spi.PortableManagedInstance{
				ID:                inst.ID,
				Platform:          inst.Platform,
				Name:              inst.Name,
				IsDefault:         inst.IsDefault,
				ProfileDir:        "",
				BindAccountID:     inst.BindAccountID,
				LaunchMode:        inst.LaunchMode,
				TargetVariant:     inst.TargetVariant,
				ExtensionsMode:    inst.ExtensionsMode,
				SyncEditorPrefs:   inst.SyncEditorPrefs,
				WorkDir:           "",
				ExtraArgs:         inst.ExtraArgs,
				FingerprintMode:   inst.FingerprintMode,
				FingerprintID:     inst.FingerprintID,
				InlineFingerprint: inst.InlineFingerprint,
				DisableTelemetry:  inst.DisableTelemetry,
				Proxy:             s.exportProxyBinding(inst.Proxy),
				CreatedAt:         inst.CreatedAt,
			})
		}
		bundle.Instances = out
	}
}

func (s *Service) diffInfraSyncModules(
	ctx context.Context,
	incoming spi.PortableBundleV2,
	mode string,
	diffIDs func(label string, localIDs, inIDs map[string]bool),
) {
	locProxies, _ := s.repo.ListProxyProfiles(ctx)
	locPSet, inPSet := make(map[string]bool, len(locProxies)), make(map[string]bool, len(incoming.Proxies))
	for _, p := range locProxies {
		locPSet[p.ID] = true
	}
	for _, p := range incoming.Proxies {
		inPSet[p.ID] = true
	}
	diffIDs("代理池节点", locPSet, inPSet)

	locPBind := s.repo.ListAllProxyBindings(ctx)
	locPBSet, inPBSet := make(map[string]bool, len(locPBind)), make(map[string]bool, len(incoming.ProxyBindings))
	for k := range locPBind {
		locPBSet[k] = true
	}
	for k := range incoming.ProxyBindings {
		inPBSet[k] = true
	}
	diffIDs("代理绑定策略", locPBSet, inPBSet)

	locFPs, _ := s.repo.ListFingerprintProfiles(ctx)
	locFSet, inFSet := make(map[string]bool, len(locFPs)), make(map[string]bool, len(incoming.Fingerprints))
	for _, f := range locFPs {
		locFSet[f.ID] = true
	}
	for _, f := range incoming.Fingerprints {
		inFSet[f.ID] = true
	}
	diffIDs("设备指纹库", locFSet, inFSet)

	locFPBind := s.repo.ListAllFingerprintBindings(ctx)
	locFBSet, inFBSet := make(map[string]bool, len(locFPBind)), make(map[string]bool, len(incoming.FingerprintBindings))
	for k := range locFPBind {
		locFBSet[k] = true
	}
	for k := range incoming.FingerprintBindings {
		inFBSet[k] = true
	}
	diffIDs("设备指纹绑定", locFBSet, inFBSet)

	locInsts, _ := s.repo.ListInstances(ctx, "all")
	locISet, inISet := make(map[string]bool, len(locInsts)), make(map[string]bool, len(incoming.Instances))
	for _, inst := range locInsts {
		locISet[inst.ID] = true
	}
	for _, inst := range incoming.Instances {
		inISet[inst.ID] = true
	}
	diffIDs("多开实例配置", locISet, inISet)

	locCk := s.repo.ListAllCheckinSchedules(ctx)
	locCSet, inCSet := make(map[string]bool, len(locCk)), make(map[string]bool, len(incoming.CheckinSchedules))
	for k := range locCk {
		locCSet[k] = true
	}
	for k := range incoming.CheckinSchedules {
		inCSet[k] = true
	}
	diffIDs("每日签到计划", locCSet, inCSet)

	locPrefs := s.repo.ListAllAccountUsagePrefs(ctx)
	locPrefSet, inPrefSet := make(map[string]bool, len(locPrefs)), make(map[string]bool, len(incoming.AccountUsagePrefs))
	for _, p := range locPrefs {
		locPrefSet[strings.ToLower(p.Platform)+"::"+strings.ToLower(p.AccountKey)] = true
	}
	for _, p := range incoming.AccountUsagePrefs {
		inPrefSet[strings.ToLower(p.Platform)+"::"+strings.ToLower(p.AccountKey)] = true
	}
	diffIDs("账号用量偏好", locPrefSet, inPrefSet)

	locCalSet := make(map[string]bool)
	if s.host != nil {
		for _, plug := range s.host.AllPlugins() {
			if cc := spi.ResolveCapabilities(plug).Usage.Calibration; cc != nil {
				b := cc.ExportUsageCalibrationBundle()
				for _, m := range b.Memories {
					locCalSet[strings.ToLower(m.Platform)+"::"+m.Kind+"::"+m.Key] = true
				}
				for _, d := range b.DeviceLedgers {
					locCalSet[strings.ToLower(d.Platform)+"::dev::"+d.DeviceID+"::"+d.AccountKey+"::"+d.BucketKey] = true
				}
				for _, h := range b.WeeklyHistory {
					locCalSet[strings.ToLower(h.Platform)+"::hist::"+h.ID] = true
				}
			}
		}
	}
	inCalSet := make(map[string]bool, len(incoming.UsageCalibrationMemories)+len(incoming.UsageDeviceCycleLedgers)+len(incoming.UsageWeeklyHistory))
	for _, m := range incoming.UsageCalibrationMemories {
		inCalSet[strings.ToLower(m.Platform)+"::"+m.Kind+"::"+m.Key] = true
	}
	for _, d := range incoming.UsageDeviceCycleLedgers {
		inCalSet[strings.ToLower(d.Platform)+"::dev::"+d.DeviceID+"::"+d.AccountKey+"::"+d.BucketKey] = true
	}
	for _, h := range incoming.UsageWeeklyHistory {
		inCalSet[strings.ToLower(h.Platform)+"::hist::"+h.ID] = true
	}
	diffIDs("周额校准记忆与历史", locCalSet, inCalSet)
	_ = mode
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if t := strings.TrimSpace(v); t != "" {
			out[k] = t
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isMachineLocalSettingPathKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	return strings.HasSuffix(lower, "path") ||
		strings.HasSuffix(lower, "paths") ||
		strings.HasSuffix(lower, "dir") ||
		strings.HasSuffix(lower, "workdir")
}

func stripMachineLocalPlatformSettingPaths(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || len(m) == 0 {
		return raw
	}
	changed := false
	for k := range m {
		if isMachineLocalSettingPathKey(k) {
			delete(m, k)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	if out, err := json.Marshal(m); err == nil {
		return out
	}
	return raw
}

func preserveLocalPlatformSettingPaths(incoming, local json.RawMessage) json.RawMessage {
	var inMap map[string]json.RawMessage
	if err := json.Unmarshal(incoming, &inMap); err != nil || inMap == nil {
		return incoming
	}
	for k := range inMap {
		if isMachineLocalSettingPathKey(k) {
			delete(inMap, k)
		}
	}
	if len(local) > 0 {
		var locMap map[string]json.RawMessage
		if err := json.Unmarshal(local, &locMap); err == nil {
			for k, v := range locMap {
				if isMachineLocalSettingPathKey(k) {
					inMap[k] = v
				}
			}
		}
	}
	if out, err := json.Marshal(inMap); err == nil {
		return out
	}
	return incoming
}

func (s *Service) applyInfraSyncBundle(ctx context.Context, incoming spi.PortableBundleV2, mode string, touched map[string]bool) {
	if mode == "replace" {
		inProxyIDs := make(map[string]bool, len(incoming.Proxies))
		for _, p := range incoming.Proxies {
			inProxyIDs[p.ID] = true
		}
		if curProxies, err := s.repo.ListProxyProfiles(ctx); err == nil {
			for _, p := range curProxies {
				if !inProxyIDs[p.ID] {
					_ = s.repo.DeleteProxyProfile(ctx, p.ID)
				}
			}
		}
		for k := range s.repo.ListAllProxyBindings(ctx) {
			if _, ok := incoming.ProxyBindings[k]; !ok {
				_ = s.repo.SetProxyBinding(ctx, k, nil)
			}
		}

		inFPIDs := make(map[string]bool, len(incoming.Fingerprints))
		for _, fp := range incoming.Fingerprints {
			inFPIDs[fp.ID] = true
		}
		if curFPs, err := s.repo.ListFingerprintProfiles(ctx); err == nil {
			for _, fp := range curFPs {
				if !inFPIDs[fp.ID] {
					_ = s.repo.DeleteFingerprintProfile(ctx, fp.ID)
				}
			}
		}
		for k := range s.repo.ListAllFingerprintBindings(ctx) {
			if _, ok := incoming.FingerprintBindings[k]; !ok {
				_ = s.repo.SetAccountFingerprintBinding(ctx, k, "")
			}
		}

		inInstIDs := make(map[string]bool, len(incoming.Instances))
		for _, inst := range incoming.Instances {
			inInstIDs[inst.ID] = true
		}
		if curInsts, err := s.repo.ListInstances(ctx, "all"); err == nil {
			for _, inst := range curInsts {
				if !inInstIDs[inst.ID] {
					_, _ = s.repo.DeleteInstance(ctx, inst.ID)
					if inst.Platform != "" {
						touched[inst.Platform] = true
					}
				}
			}
		}
		for plat := range s.repo.ListAllCheckinSchedules(ctx) {
			if _, ok := incoming.CheckinSchedules[plat]; !ok {
				_ = s.repo.DeleteCheckinSchedule(ctx, plat)
				touched[plat] = true
			}
		}
	}

	for _, pp := range incoming.Proxies {
		if strings.TrimSpace(pp.ID) == "" {
			continue
		}
		stored := spi.StoredProxyProfile{
			ID:              pp.ID,
			Name:            pp.Name,
			Scheme:          pp.Scheme,
			Host:            pp.Host,
			Port:            pp.Port,
			Username:        pp.Username,
			ExpectedCountry: pp.ExpectedCountry,
			BypassList:      pp.BypassList,
			Notes:           pp.Notes,
			CreatedAt:       pp.CreatedAt,
			UpdatedAt:       pp.UpdatedAt,
		}
		if strings.TrimSpace(pp.Password) != "" && s.env != nil {
			if sealed, err := s.env.SealSecret(pp.Password); err == nil {
				stored.PasswordSealed = sealed
			}
		}
		_ = s.repo.SaveProxyProfile(ctx, stored)
	}
	for k, pb := range incoming.ProxyBindings {
		if strings.TrimSpace(k) == "" {
			continue
		}
		cfg := s.importProxyBinding(pb)
		_ = s.repo.SetProxyBinding(ctx, k, &cfg)
	}
	for _, fp := range incoming.Fingerprints {
		if strings.TrimSpace(fp.ID) == "" {
			continue
		}
		_ = s.repo.SaveFingerprintProfile(ctx, fp)
	}
	for k, fpID := range incoming.FingerprintBindings {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(fpID) == "" {
			continue
		}
		_ = s.repo.SetAccountFingerprintBinding(ctx, k, fpID)
	}

	managedRoot := s.managedInstancesRoot()
	localWorkDirs := make(map[string]string)
	if existingInsts, err := s.repo.ListInstances(ctx, "all"); err == nil {
		for _, ei := range existingInsts {
			if wd := strings.TrimSpace(ei.WorkDir); wd != "" {
				localWorkDirs[ei.ID] = wd
			}
		}
	}
	for _, pin := range incoming.Instances {
		if strings.TrimSpace(pin.ID) == "" || strings.TrimSpace(pin.Platform) == "" {
			continue
		}
		profileDir := strings.TrimSpace(pin.ProfileDir)
		if !isInsideDir(profileDir, managedRoot) {
			profileDir = filepath.Join(managedRoot, strings.ToLower(strings.TrimSpace(pin.Platform)), strings.TrimSpace(pin.ID))
		}
		inst := spi.ManagedInstance{
			ID:                pin.ID,
			Platform:          pin.Platform,
			Name:              pin.Name,
			IsDefault:         pin.IsDefault,
			ProfileDir:        profileDir,
			BindAccountID:     pin.BindAccountID,
			LaunchMode:        pin.LaunchMode,
			TargetVariant:     pin.TargetVariant,
			ExtensionsMode:    pin.ExtensionsMode,
			SyncEditorPrefs:   pin.SyncEditorPrefs,
			WorkDir:           localWorkDirs[pin.ID],
			ExtraArgs:         pin.ExtraArgs,
			FingerprintMode:   pin.FingerprintMode,
			FingerprintID:     pin.FingerprintID,
			InlineFingerprint: pin.InlineFingerprint,
			DisableTelemetry:  pin.DisableTelemetry,
			Proxy:             s.importProxyBinding(pin.Proxy),
			CreatedAt:         pin.CreatedAt,
		}
		_ = s.repo.SaveInstance(ctx, inst)
		touched[strings.ToLower(strings.TrimSpace(pin.Platform))] = true
	}
	for plat, raw := range incoming.CheckinSchedules {
		if strings.TrimSpace(plat) == "" || len(raw) == 0 {
			continue
		}
		var probe json.RawMessage
		if json.Unmarshal(raw, &probe) == nil {
			_ = s.repo.SaveCheckinSchedule(ctx, plat, raw)
			touched[strings.ToLower(strings.TrimSpace(plat))] = true
		}
	}
	if len(incoming.AccountUsagePrefs) > 0 || mode == "replace" {
		if err := s.repo.MergeAccountUsagePrefs(ctx, incoming.AccountUsagePrefs, mode); err == nil {
			for _, p := range incoming.AccountUsagePrefs {
				if pl := strings.ToLower(strings.TrimSpace(p.Platform)); pl != "" {
					touched[pl] = true
				}
			}
			if s.env != nil {
				s.env.Broadcast("ai.usagePrefsReset", map[string]any{"mode": mode})
			}
		}
	}
	s.importUsageCalibrationBundle(spi.PortableCalibrationBundle{
		Memories:       incoming.UsageCalibrationMemories,
		DeviceLedgers:  incoming.UsageDeviceCycleLedgers,
		WeeklyHistory:  incoming.UsageWeeklyHistory,
		OfficialShifts: incoming.UsageOfficialShifts,
	}, mode, touched)
}
