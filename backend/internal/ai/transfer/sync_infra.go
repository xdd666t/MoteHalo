package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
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
		base = filepath.Join(home, ".motehalo")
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

func idSetFromSlice[T any](items []T, keyFn func(T) string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[keyFn(it)] = true
	}
	return out
}

func idSetFromMap[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

func addCalibrationKeys(dst map[string]bool, b spi.PortableCalibrationBundle) {
	for _, m := range b.Memories {
		dst[strings.ToLower(m.Platform)+"::"+m.Kind+"::"+m.Key] = true
	}
	for _, d := range b.DeviceLedgers {
		dst[strings.ToLower(d.Platform)+"::dev::"+d.DeviceID+"::"+d.AccountKey+"::"+d.BucketKey] = true
	}
	for _, h := range b.WeeklyHistory {
		dst[strings.ToLower(h.Platform)+"::hist::"+h.ID] = true
	}
}

func (s *Service) diffInfraSyncModules(
	ctx context.Context,
	incoming spi.PortableBundleV2,
	_ string,
	diffIDs func(label string, localIDs, inIDs map[string]bool),
) {
	locProxies, _ := s.repo.ListProxyProfiles(ctx)
	diffIDs(i18n.T("ai.transfer.diffProxies"), idSetFromSlice(locProxies, func(p spi.StoredProxyProfile) string { return p.ID }), idSetFromSlice(incoming.Proxies, func(p spi.PortableProxyProfile) string { return p.ID }))
	diffIDs(i18n.T("ai.transfer.diffProxyBindings"), idSetFromMap(s.repo.ListAllProxyBindings(ctx)), idSetFromMap(incoming.ProxyBindings))

	locFPs, _ := s.repo.ListFingerprintProfiles(ctx)
	diffIDs(i18n.T("ai.transfer.diffFingerprints"), idSetFromSlice(locFPs, func(f spi.DeviceFingerprintProfile) string { return f.ID }), idSetFromSlice(incoming.Fingerprints, func(f spi.DeviceFingerprintProfile) string { return f.ID }))
	diffIDs(i18n.T("ai.transfer.diffFingerprintBindings"), idSetFromMap(s.repo.ListAllFingerprintBindings(ctx)), idSetFromMap(incoming.FingerprintBindings))

	locInsts, _ := s.repo.ListInstances(ctx, "all")
	diffIDs(i18n.T("ai.transfer.diffInstances"), idSetFromSlice(locInsts, func(i spi.ManagedInstance) string { return i.ID }), idSetFromSlice(incoming.Instances, func(i spi.PortableManagedInstance) string { return i.ID }))
	diffIDs(i18n.T("ai.transfer.diffCheckinSchedules"), idSetFromMap(s.repo.ListAllCheckinSchedules(ctx)), idSetFromMap(incoming.CheckinSchedules))

	prefKey := func(p spi.AccountUsagePref) string { return strings.ToLower(p.Platform) + "::" + strings.ToLower(p.AccountKey) }
	diffIDs(i18n.T("ai.transfer.diffUsagePrefs"), idSetFromSlice(s.repo.ListAllAccountUsagePrefs(ctx), prefKey), idSetFromSlice(incoming.AccountUsagePrefs, prefKey))

	locCalSet := make(map[string]bool)
	if s.host != nil {
		for _, plug := range s.host.AllPlugins() {
			if cc := spi.ResolveCapabilities(plug).Usage.Calibration; cc != nil {
				addCalibrationKeys(locCalSet, cc.ExportUsageCalibrationBundle())
			}
		}
	}
	inCalSet := make(map[string]bool, len(incoming.UsageCalibrationMemories)+len(incoming.UsageDeviceCycleLedgers)+len(incoming.UsageWeeklyHistory))
	addCalibrationKeys(inCalSet, spi.PortableCalibrationBundle{
		Memories:      incoming.UsageCalibrationMemories,
		DeviceLedgers: incoming.UsageDeviceCycleLedgers,
		WeeklyHistory: incoming.UsageWeeklyHistory,
	})
	diffIDs(i18n.T("ai.transfer.diffCalibration"), locCalSet, inCalSet)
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

func (s *Service) applySyncedGroupsAndTags(ctx context.Context, incoming spi.PortableBundleV2, touched map[string]bool) map[string]map[string]string {
	remapByPlat := make(map[string]map[string]string)
	for _, g := range incoming.Groups {
		saved, err := s.repo.UpsertGroup(ctx, g.Platform, g.ID, g.Name)
		if err != nil {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(saved.Platform))
		if plat != "" {
			touched[plat] = true
		}
		oldID := strings.TrimSpace(g.ID)
		if oldID == "" || saved.ID == "" || oldID == saved.ID {
			continue
		}
		if remapByPlat[plat] == nil {
			remapByPlat[plat] = make(map[string]string)
		}
		remapByPlat[plat][oldID] = saved.ID
		_, _ = s.repo.RebindOrphanGroupID(ctx, plat, oldID, saved.ID)
	}
	for _, t := range incoming.Tags {
		if saved, err := s.repo.UpsertTag(ctx, t.Platform, t.ID, t.Name); err == nil {
			if plat := strings.ToLower(strings.TrimSpace(saved.Platform)); plat != "" {
				touched[plat] = true
			}
		}
	}
	return remapByPlat
}

func remapPlatformSettingGroupIDs(raw json.RawMessage, remap map[string]string) json.RawMessage {
	if len(raw) == 0 || len(remap) == 0 {
		return raw
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return raw
	}
	if !remapCandidateGroupIDNode(root, remap) {
		return raw
	}
	if out, err := json.Marshal(root); err == nil {
		return out
	}
	return raw
}

func remapCandidateGroupIDNode(node any, remap map[string]string) bool {
	changed := false
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			if k != "candidateGroupId" {
				if remapCandidateGroupIDNode(val, remap) {
					changed = true
				}
				continue
			}
			cur, ok := val.(string)
			if !ok {
				continue
			}
			if mapped := remap[strings.TrimSpace(cur)]; mapped != "" && mapped != cur {
				v[k] = mapped
				changed = true
			}
		}
	case []any:
		for _, item := range v {
			if remapCandidateGroupIDNode(item, remap) {
				changed = true
			}
		}
	}
	return changed
}

func (s *Service) applyInfraSyncBundle(ctx context.Context, incoming spi.PortableBundleV2, mode string, touched map[string]bool) {
	if mode == "replace" {
		s.pruneInfraForReplace(ctx, incoming, touched)
	}
	s.applySyncedProxiesAndFingerprints(ctx, incoming)
	s.applySyncedInstancesAndSchedules(ctx, incoming, touched)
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

func (s *Service) pruneInfraForReplace(ctx context.Context, incoming spi.PortableBundleV2, touched map[string]bool) {
	inProxyIDs := idSetFromSlice(incoming.Proxies, func(p spi.PortableProxyProfile) string { return p.ID })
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
	inFPIDs := idSetFromSlice(incoming.Fingerprints, func(fp spi.DeviceFingerprintProfile) string { return fp.ID })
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
	inInstIDs := idSetFromSlice(incoming.Instances, func(inst spi.PortableManagedInstance) string { return inst.ID })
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

func (s *Service) applySyncedProxiesAndFingerprints(ctx context.Context, incoming spi.PortableBundleV2) {
	for _, pp := range incoming.Proxies {
		if strings.TrimSpace(pp.ID) == "" {
			continue
		}
		stored := spi.StoredProxyProfile{
			ID: pp.ID, Name: pp.Name, Scheme: pp.Scheme, Host: pp.Host, Port: pp.Port,
			Username: pp.Username, ExpectedCountry: pp.ExpectedCountry, BypassList: pp.BypassList,
			Notes: pp.Notes, CreatedAt: pp.CreatedAt, UpdatedAt: pp.UpdatedAt,
		}
		if strings.TrimSpace(pp.Password) != "" && s.env != nil {
			if sealed, err := s.env.SealSecret(pp.Password); err == nil {
				stored.PasswordSealed = sealed
			}
		}
		_ = s.repo.SaveProxyProfile(ctx, stored)
	}
	for k, pb := range incoming.ProxyBindings {
		if strings.TrimSpace(k) != "" {
			cfg := s.importProxyBinding(pb)
			_ = s.repo.SetProxyBinding(ctx, k, &cfg)
		}
	}
	for _, fp := range incoming.Fingerprints {
		if strings.TrimSpace(fp.ID) != "" {
			_ = s.repo.SaveFingerprintProfile(ctx, fp)
		}
	}
	for k, fpID := range incoming.FingerprintBindings {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(fpID) != "" {
			_ = s.repo.SetAccountFingerprintBinding(ctx, k, fpID)
		}
	}
}

func (s *Service) applySyncedInstancesAndSchedules(ctx context.Context, incoming spi.PortableBundleV2, touched map[string]bool) {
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
			ID: pin.ID, Platform: pin.Platform, Name: pin.Name, IsDefault: pin.IsDefault,
			ProfileDir: profileDir, BindAccountID: pin.BindAccountID, LaunchMode: pin.LaunchMode,
			TargetVariant: pin.TargetVariant, ExtensionsMode: pin.ExtensionsMode, SyncEditorPrefs: pin.SyncEditorPrefs,
			WorkDir: localWorkDirs[pin.ID], ExtraArgs: pin.ExtraArgs, FingerprintMode: pin.FingerprintMode,
			FingerprintID: pin.FingerprintID, InlineFingerprint: pin.InlineFingerprint, DisableTelemetry: pin.DisableTelemetry,
			Proxy: s.importProxyBinding(pin.Proxy), CreatedAt: pin.CreatedAt,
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
}
