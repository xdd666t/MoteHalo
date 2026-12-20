package instances

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

// PluginResolver 解析已注册平台插件与多开能力接口（避免 instances 反向依赖 runtime）。
type PluginResolver interface {
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	NotifyChanged(platformID string)
}

// Service 编排全平台受管多开实例生命周期、合规预检、隔离目录、代理桥与设备指纹（完全零平台分支）。
type Service struct {
	lifecycle sync.Mutex
	repo      *store.Repository
	env       *hostenv.Env
	proxy     *proxy.Service
	fp        *fingerprint.Service
	resolver  PluginResolver
}

func NewService(repo *store.Repository, env *hostenv.Env, proxySvc *proxy.Service, fpSvc *fingerprint.Service, resolver PluginResolver) *Service {
	return &Service{repo: repo, env: env, proxy: proxySvc, fp: fpSvc, resolver: resolver}
}

func (s *Service) launcher() spi.ClientLauncher {
	if s.env != nil && s.env.ProcLauncher != nil {
		return s.env.ProcLauncher
	}
	return hostenv.NoopClientLauncher{}
}

func (s *Service) ManagedRoot() string {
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

func (s *Service) instanceCapable(platformID string) (spi.PlatformPlugin, spi.InstanceCapable, error) {
	if s.resolver == nil {
		return nil, nil, errors.New(i18n.T("ai.instances.errRegistryUninit"))
	}
	plug, ok := s.resolver.Plugin(platformID)
	if !ok {
		return nil, nil, fmt.Errorf("%s", i18n.T("ai.instances.errUnsupportedPlatform", i18n.Vars{"platform": platformID}))
	}
	ic := spi.ResolveCapabilities(plug).Instances.Lifecycle
	if ic == nil {
		return plug, nil, fmt.Errorf("%s", i18n.T("ai.instances.errPlatformNoInstances", i18n.Vars{"name": plug.Descriptor().DisplayName}))
	}
	return plug, ic, nil
}

func NormalizeExtensionsMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), spi.ExtensionsModeIsolated) {
		return spi.ExtensionsModeIsolated
	}
	return spi.ExtensionsModeShared
}

func IsPathInsideDir(targetPath, rootDir string) bool {
	absTarget, err1 := filepath.Abs(targetPath)
	absRoot, err2 := filepath.Abs(rootDir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func CanonicalizePathForOverlap(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	cleaned := filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned, nil
}

func PathsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(a, b+sep) || strings.HasPrefix(b, a+sep)
}

type listViewBatchCtx struct {
	allByPlat  map[string][]spi.ManagedInstance
	livePIDs   map[string]uint32
	effFPs     map[string]*spi.DeviceFingerprintProfile
	effFPLabel map[string]string
	effProxies map[string]spi.ResolvedProxySpec
}

func (s *Service) List(ctx context.Context, platformID string) []spi.ManagedInstance {
	raw, _ := s.repo.ListInstances(ctx, platformID)
	if len(raw) == 0 {
		return []spi.ManagedInstance{}
	}
	batch := &listViewBatchCtx{
		allByPlat:  make(map[string][]spi.ManagedInstance, 2),
		livePIDs:   make(map[string]uint32, len(raw)),
		effFPs:     make(map[string]*spi.DeviceFingerprintProfile, len(raw)),
		effFPLabel: make(map[string]string, len(raw)),
		effProxies: make(map[string]spi.ResolvedProxySpec, len(raw)),
	}
	for _, inst := range raw {
		batch.allByPlat[inst.Platform] = append(batch.allByPlat[inst.Platform], inst)
		fp, fpLabel := s.fp.ResolveEffective(ctx, inst)
		batch.effFPs[inst.ID] = fp
		batch.effFPLabel[inst.ID] = fpLabel
		batch.effProxies[inst.ID] = s.proxy.ResolveEffectiveForInstance(ctx, inst)
	}
	// 并发解析各实例存活 PID（每实例仅查 1 次，避免 O(N^2) 系统进程快照）。
	if len(raw) == 1 {
		batch.livePIDs[raw[0].ID] = s.ResolveLivePID(raw[0])
	} else {
		pids := make([]uint32, len(raw))
		var wg sync.WaitGroup
		wg.Add(len(raw))
		for i, inst := range raw {
			go func(idx int, item spi.ManagedInstance) {
				defer wg.Done()
				pids[idx] = s.ResolveLivePID(item)
			}(i, inst)
		}
		wg.Wait()
		for i, inst := range raw {
			batch.livePIDs[inst.ID] = pids[i]
		}
	}
	out := make([]spi.ManagedInstance, 0, len(raw))
	for _, inst := range raw {
		out = append(out, s.annotateForViewWithBatch(ctx, inst, batch))
	}
	return out
}

func (s *Service) Upsert(ctx context.Context, in spi.ManagedInstanceInput) (spi.ManagedInstance, error) {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	plat := strings.ToLower(strings.TrimSpace(in.Platform))
	if _, _, err := s.instanceCapable(plat); err != nil {
		return spi.ManagedInstance{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return spi.ManagedInstance{}, errors.New(i18n.T("ai.instances.errNameEmpty"))
	}
	launchMode := "app"
	if strings.EqualFold(strings.TrimSpace(in.LaunchMode), "cli") {
		launchMode = "cli"
	}
	fpMode := fingerprint.NormalizeMode(in.FingerprintMode)
	extMode := NormalizeExtensionsMode(in.ExtensionsMode)
	targetVariant := strings.ToLower(strings.TrimSpace(in.TargetVariant))

	var (
		inst spi.ManagedInstance
		err  error
	)
	if strings.TrimSpace(in.ID) != "" {
		inst, err = s.updateExistingInstance(ctx, in, plat, name, launchMode, targetVariant, fpMode, extMode)
	} else {
		inst, err = s.createNewInstance(in, plat, name, launchMode, targetVariant, fpMode, extMode)
	}
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	if err := s.repo.SaveInstance(ctx, inst); err != nil {
		return spi.ManagedInstance{}, err
	}
	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return s.AnnotateForView(ctx, inst), nil
}

func (s *Service) updateExistingInstance(
	ctx context.Context,
	in spi.ManagedInstanceInput,
	plat, name, launchMode, targetVariant, fpMode, extMode string,
) (spi.ManagedInstance, error) {
	existing, ok, err := s.repo.GetInstance(ctx, in.ID)
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	if !ok {
		return spi.ManagedInstance{}, fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": in.ID}))
	}
	if plat != existing.Platform {
		return spi.ManagedInstance{}, errors.New(i18n.T("ai.instances.errCannotChangePlatform"))
	}
	if s.ResolveLivePID(existing) != 0 {
		return spi.ManagedInstance{}, errors.New(i18n.T("ai.instances.errStopBeforeEdit"))
	}
	if existing.BindAccountID != strings.TrimSpace(in.BindAccountID) && (existing.LastLaunchedAt > 0 || existing.ProfilePrepared) {
		return spi.ManagedInstance{}, errors.New(i18n.T("ai.instances.errResetBeforeRebind"))
	}
	inst := existing
	inst.Name = name
	inst.BindAccountID = strings.TrimSpace(in.BindAccountID)
	inst.LaunchMode, inst.TargetVariant, inst.ExtensionsMode = launchMode, targetVariant, extMode
	if in.SyncEditorPrefs != nil {
		inst.SyncEditorPrefs = *in.SyncEditorPrefs
	}
	inst.WorkDir = strings.TrimSpace(in.WorkDir)
	inst.ExtraArgs = strings.TrimSpace(in.ExtraArgs)
	if strings.TrimSpace(in.FingerprintMode) != "" {
		inst.FingerprintMode = fpMode
	}
	if inst.FingerprintMode == "" {
		inst.FingerprintMode = spi.FingerprintModeAutoIsolated
	}
	inst.FingerprintID = ""
	if inst.FingerprintMode == spi.FingerprintModeBoundProfile {
		inst.FingerprintID = strings.TrimSpace(in.FingerprintID)
	}
	if inst.FingerprintMode == spi.FingerprintModeAutoIsolated && inst.InlineFingerprint == nil {
		fp := fingerprint.NewGeneratedProfile(i18n.T("ai.instances.isolatedFpSuffix", i18n.Vars{"name": name}), plat)
		inst.InlineFingerprint = &fp
	}
	if in.DisableTelemetry != nil {
		inst.DisableTelemetry = *in.DisableTelemetry
	}
	if in.Proxy != nil {
		prev := inst.Proxy
		cleaned, pErr := s.proxy.SanitizeAndSealBinding(*in.Proxy, &prev, true)
		if pErr != nil {
			return spi.ManagedInstance{}, pErr
		}
		inst.Proxy = cleaned
	}
	return inst, nil
}

func (s *Service) createNewInstance(
	in spi.ManagedInstanceInput,
	plat, name, launchMode, targetVariant, fpMode, extMode string,
) (spi.ManagedInstance, error) {
	id := fmt.Sprintf("inst_%s_%s", plat, spi.RandomHex(5))
	syncPrefs := in.SyncEditorPrefs == nil || *in.SyncEditorPrefs
	disableTel := in.DisableTelemetry == nil || *in.DisableTelemetry
	proxyCfg := spi.ProxyBindingConfig{Mode: spi.ProxyModeAccount}
	if in.Proxy != nil {
		cleaned, pErr := s.proxy.SanitizeAndSealBinding(*in.Proxy, nil, true)
		if pErr != nil {
			return spi.ManagedInstance{}, pErr
		}
		proxyCfg = cleaned
	}
	fp := fingerprint.NewGeneratedProfile(i18n.T("ai.instances.isolatedFpSuffix", i18n.Vars{"name": name}), plat)
	fpID := ""
	if fpMode == spi.FingerprintModeBoundProfile {
		fpID = strings.TrimSpace(in.FingerprintID)
	}
	return spi.ManagedInstance{
		ID: id, Platform: plat, Name: name,
		ProfileDir: filepath.Join(s.ManagedRoot(), plat, id),
		BindAccountID: strings.TrimSpace(in.BindAccountID),
		LaunchMode: launchMode, TargetVariant: targetVariant, ExtensionsMode: extMode,
		SyncEditorPrefs: syncPrefs, WorkDir: strings.TrimSpace(in.WorkDir), ExtraArgs: strings.TrimSpace(in.ExtraArgs),
		FingerprintMode: fpMode, FingerprintID: fpID, InlineFingerprint: &fp,
		DisableTelemetry: disableTel, Proxy: proxyCfg, CreatedAt: time.Now().UnixMilli(),
	}, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	inst, ok, err := s.repo.GetInstance(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": id}))
	}
	if err = s.checkProfilePath(inst); err != nil {
		return err
	}
	if err = s.stopLocked(ctx, id, true); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.RemoveAll(inst.ProfileDir); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.instances.errCleanDirFailed", i18n.Vars{"err": err}))
	}
	if _, err = s.repo.DeleteInstance(ctx, id); err != nil {
		return err
	}

	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return nil
}

func (s *Service) Clone(ctx context.Context, sourceID, newName string) (spi.ManagedInstance, error) {
	src, ok, err := s.repo.GetInstance(ctx, sourceID)
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	if !ok {
		return spi.ManagedInstance{}, fmt.Errorf("%s", i18n.T("ai.instances.srcNotFound", i18n.Vars{"id": sourceID}))
	}
	name := strings.TrimSpace(newName)
	if name == "" {
		name = i18n.T("ai.instances.cloneSuffix", i18n.Vars{"name": src.Name})
	}
	proxyCopy := src.Proxy
	return s.Upsert(ctx, spi.ManagedInstanceInput{
		Platform:         src.Platform,
		Name:             name,
		BindAccountID:    "",
		LaunchMode:       src.LaunchMode,
		TargetVariant:    src.TargetVariant,
		ExtensionsMode:   src.ExtensionsMode,
		SyncEditorPrefs:  &src.SyncEditorPrefs,
		WorkDir:          src.WorkDir,
		ExtraArgs:        src.ExtraArgs,
		FingerprintMode:  spi.FingerprintModeAutoIsolated,
		DisableTelemetry: &src.DisableTelemetry,
		Proxy:            &proxyCopy,
	})
}

func (s *Service) ResetProfile(ctx context.Context, instanceID string, preserveEditorPrefs bool) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": instanceID}))
	}
	if s.ResolveLivePID(inst) != 0 {
		return errors.New(i18n.T("ai.instances.errStopBeforeReset"))
	}
	if err = s.checkProfilePath(inst); err != nil {
		return err
	}
	if strings.TrimSpace(inst.BindAccountID) != "" {
		if _, ic, iErr := s.instanceCapable(inst.Platform); iErr == nil {
			if acc, found, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); found {
				ic.ReconcileInstanceWriteback(ctx, inst.ProfileDir, acc)
			}
		}
	}
	if err = resetDirectory(inst.ProfileDir, preserveEditorPrefs); err != nil {
		return err
	}
	s.proxy.StopBridge(inst.ID)
	inst.LastLaunchedAt = 0
	inst.ProfilePrepared = false
	inst.LaunchIdentity = ""
	inst.Running = false
	inst.LastPID = 0
	inst.LastExitIP = ""
	inst.LastExitCountry = ""
	if err = s.repo.SaveInstance(ctx, inst); err != nil {
		return err
	}
	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return nil
}

func (s *Service) AnnotateForView(ctx context.Context, inst spi.ManagedInstance) spi.ManagedInstance {
	return s.annotateForViewWithBatch(ctx, inst, nil)
}

func (s *Service) annotateForViewWithBatch(ctx context.Context, inst spi.ManagedInstance, batch *listViewBatchCtx) spi.ManagedInstance {
	cp := inst
	cp.Proxy = cp.Proxy.PublicCopy()
	if cp.Proxy.Mode == "" {
		cp.Proxy.Mode = spi.ProxyModeAccount
	}
	if cp.FingerprintMode == "" {
		cp.FingerprintMode = spi.FingerprintModeAutoIsolated
	}
	if cp.ExtensionsMode == "" {
		cp.ExtensionsMode = spi.ExtensionsModeShared
	}
	livePID := s.resolvePIDFromBatch(inst, batch)
	cp.LastPID, cp.Running = livePID, livePID > 0
	spec := s.resolveProxyFromBatch(ctx, inst, batch)
	cp.EffectiveProxyLabel = spec.Label
	if spec.ProfileID != "" && cp.LastExitIP == "" {
		if prof, ok, _ := s.repo.GetProxyProfile(ctx, spec.ProfileID); ok && prof.LastProbe != nil && prof.LastProbe.Reachable {
			cp.LastExitIP = prof.LastProbe.ExitIP
			cp.LastExitCountry = prof.LastProbe.CountryCode
		}
	}
	cp.ActiveBridgeAddr = s.proxy.ActiveBridgeAddr(inst.ID)

	var fp *spi.DeviceFingerprintProfile
	var fpLabel string
	if batch != nil {
		fp, fpLabel = batch.effFPs[inst.ID], batch.effFPLabel[inst.ID]
	} else {
		fp, fpLabel = s.fp.ResolveEffective(ctx, inst)
	}
	cp.FingerprintLabel, cp.FingerprintShort = fpLabel, fingerprint.ShortLabel(fp)

	var ic spi.InstanceCapable
	if _, capPlug, err := s.instanceCapable(inst.Platform); err == nil {
		ic = capPlug
		cp.LocalStateReady = ic.IsInstanceLocalStateReady(inst.ProfileDir)
	}
	var warns []string
	if batch != nil {
		warns = s.detectFingerprintCollisionsWithBatch(inst, fp, batch)
	} else {
		warns = s.detectFingerprintCollisions(ctx, inst, fp)
	}
	if cp.Running && strings.TrimSpace(cp.BindAccountID) != "" {
		if w := s.detectProxyOverlapWarning(ctx, inst, spec, batch); w != "" {
			warns = append(warns, w)
		}
	}
	if !cp.LocalStateReady {
		if w := s.detectMissingLocalStateWarning(ctx, inst, ic); w != "" {
			warns = append(warns, w)
		}
	}
	cp.IsolationWarnings = warns
	return cp
}

func (s *Service) processImageNames(platformID, targetVariant string) []string {
	if s.resolver == nil {
		return nil
	}
	plug, ok := s.resolver.Plugin(platformID)
	if !ok {
		return nil
	}
	if ipc := spi.ResolveCapabilities(plug).Instances.Process; ipc != nil {
		return ipc.ProcessImageNames(targetVariant)
	}
	return nil
}

func (s *Service) collectLivePIDs(inst spi.ManagedInstance) []uint32 {
	seen := make(map[uint32]struct{})
	out := make([]uint32, 0, 4)
	add := func(pid uint32) {
		if pid == 0 {
			return
		}
		if _, ok := seen[pid]; ok {
			return
		}
		seen[pid] = struct{}{}
		out = append(out, pid)
	}
	if inst.LaunchMode == "cli" {
		for _, pid := range s.launcher().FindPIDsByImageAndCmdline(terminalImages(), terminalMarker(inst)) {
			add(pid)
		}
	} else if strings.TrimSpace(inst.ProfileDir) != "" {
		if images := s.processImageNames(inst.Platform, inst.TargetVariant); len(images) > 0 {
			for _, flag := range []string{"--user-data-dir=", "--data-dir="} {
				for _, pid := range s.launcher().FindPIDsByImageAndCmdline(images, flag+inst.ProfileDir) {
					add(pid)
				}
			}
		}
		if matchesLaunchIdentity(inst) {
			add(inst.LastPID)
		}
	}
	return out
}

func (s *Service) ResolveLivePID(inst spi.ManagedInstance) uint32 {
	if pids := s.collectLivePIDs(inst); len(pids) > 0 {
		return pids[0]
	}
	return 0
}

func (s *Service) FocusWindow(ctx context.Context, instanceID string) (bool, error) {
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": instanceID}))
	}
	pids := s.collectLivePIDs(inst)
	if len(pids) == 0 {
		return false, errors.New(i18n.T("ai.instances.errNotRunning"))
	}
	for _, pid := range pids {
		if s.launcher().FocusWindowByPID(pid) {
			return true, nil
		}
	}
	return false, errors.New(i18n.T("ai.instances.errNoVisibleWindow"))
}
