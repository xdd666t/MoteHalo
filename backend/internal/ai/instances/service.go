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

	"mote/backend/internal/ai/fingerprint"
	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/proxy"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store"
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
		base = filepath.Join(home, ".mote")
	}
	return filepath.Join(base, "ai_instances")
}

func (s *Service) instanceCapable(platformID string) (spi.PlatformPlugin, spi.InstanceCapable, error) {
	if s.resolver == nil {
		return nil, nil, errors.New("未初始化平台注册表")
	}
	plug, ok := s.resolver.Plugin(platformID)
	if !ok {
		return nil, nil, fmt.Errorf("不支持的多开平台: %s", platformID)
	}
	ic := spi.ResolveCapabilities(plug).Instances.Lifecycle
	if ic == nil {
		return plug, nil, fmt.Errorf("平台 %s 未启用多开隔离能力", plug.Descriptor().DisplayName)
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
		return spi.ManagedInstance{}, errors.New("实例名称不能为空")
	}
	launchMode := strings.ToLower(strings.TrimSpace(in.LaunchMode))
	if launchMode != "cli" {
		launchMode = "app"
	}
	fpMode := fingerprint.NormalizeMode(in.FingerprintMode)
	extMode := NormalizeExtensionsMode(in.ExtensionsMode)
	targetVariant := strings.ToLower(strings.TrimSpace(in.TargetVariant))
	now := time.Now().UnixMilli()

	var inst spi.ManagedInstance
	if strings.TrimSpace(in.ID) != "" {
		existing, ok, err := s.repo.GetInstance(ctx, in.ID)
		if err != nil {
			return spi.ManagedInstance{}, err
		}
		if !ok {
			return spi.ManagedInstance{}, fmt.Errorf("未找到多开实例: %s", in.ID)
		}
		if plat != existing.Platform {
			return spi.ManagedInstance{}, errors.New("不能更改实例所属平台")
		}
		if s.ResolveLivePID(existing) != 0 {
			return spi.ManagedInstance{}, errors.New("请先停止实例再修改配置")
		}
		if existing.BindAccountID != strings.TrimSpace(in.BindAccountID) && (existing.LastLaunchedAt > 0 || existing.ProfilePrepared) {
			return spi.ManagedInstance{}, errors.New("为避免沿用旧账号会话，请先重置隔离目录或新建实例，再更换或解除绑定")
		}
		inst = existing
		inst.Name = name
		inst.BindAccountID = strings.TrimSpace(in.BindAccountID)
		inst.LaunchMode = launchMode
		inst.TargetVariant = targetVariant
		inst.ExtensionsMode = extMode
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
		if inst.FingerprintMode == spi.FingerprintModeBoundProfile {
			inst.FingerprintID = strings.TrimSpace(in.FingerprintID)
		} else {
			inst.FingerprintID = ""
		}
		if inst.FingerprintMode == spi.FingerprintModeAutoIsolated && inst.InlineFingerprint == nil {
			fp := fingerprint.NewGeneratedProfile(name+" 独立指纹", plat)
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
	} else {
		id := fmt.Sprintf("inst_%s_%s", plat, spi.RandomHex(5))
		profileDir := filepath.Join(s.ManagedRoot(), plat, id)
		syncPrefs := true
		if in.SyncEditorPrefs != nil {
			syncPrefs = *in.SyncEditorPrefs
		}
		disableTel := true
		if in.DisableTelemetry != nil {
			disableTel = *in.DisableTelemetry
		}
		proxyCfg := spi.ProxyBindingConfig{Mode: spi.ProxyModeAccount}
		if in.Proxy != nil {
			cleaned, pErr := s.proxy.SanitizeAndSealBinding(*in.Proxy, nil, true)
			if pErr != nil {
				return spi.ManagedInstance{}, pErr
			}
			proxyCfg = cleaned
		}
		fp := fingerprint.NewGeneratedProfile(name+" 独立指纹", plat)
		inst = spi.ManagedInstance{
			ID:                id,
			Platform:          plat,
			Name:              name,
			ProfileDir:        profileDir,
			BindAccountID:     strings.TrimSpace(in.BindAccountID),
			LaunchMode:        launchMode,
			TargetVariant:     targetVariant,
			ExtensionsMode:    extMode,
			SyncEditorPrefs:   syncPrefs,
			WorkDir:           strings.TrimSpace(in.WorkDir),
			ExtraArgs:         strings.TrimSpace(in.ExtraArgs),
			FingerprintMode:   fpMode,
			FingerprintID:     strings.TrimSpace(in.FingerprintID),
			InlineFingerprint: &fp,
			DisableTelemetry:  disableTel,
			Proxy:             proxyCfg,
			CreatedAt:         now,
		}
		if inst.FingerprintMode != spi.FingerprintModeBoundProfile {
			inst.FingerprintID = ""
		}
	}
	if err := s.repo.SaveInstance(ctx, inst); err != nil {
		return spi.ManagedInstance{}, err
	}
	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return s.AnnotateForView(ctx, inst), nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	inst, ok, err := s.repo.GetInstance(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("未找到多开实例: %s", id)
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
		return fmt.Errorf("清理实例目录失败，已保留实例记录: %w", err)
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
		return spi.ManagedInstance{}, fmt.Errorf("未找到源实例: %s", sourceID)
	}
	name := strings.TrimSpace(newName)
	if name == "" {
		name = src.Name + " (副本)"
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
		return fmt.Errorf("未找到多开实例: %s", instanceID)
	}
	if s.ResolveLivePID(inst) != 0 {
		return errors.New("请先停止运行中的多开实例再重置隔离目录")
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
	var livePID uint32
	if batch != nil {
		livePID = batch.livePIDs[inst.ID]
	} else {
		livePID = s.ResolveLivePID(inst)
	}
	if livePID > 0 {
		cp.LastPID = livePID
		cp.Running = true
	} else {
		cp.Running = false
		cp.LastPID = 0
	}
	var spec spi.ResolvedProxySpec
	if batch != nil {
		spec = batch.effProxies[inst.ID]
	} else {
		spec = s.proxy.ResolveEffectiveForInstance(ctx, inst)
	}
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
		fp = batch.effFPs[inst.ID]
		fpLabel = batch.effFPLabel[inst.ID]
	} else {
		fp, fpLabel = s.fp.ResolveEffective(ctx, inst)
	}
	cp.FingerprintLabel = fpLabel
	cp.FingerprintShort = fingerprint.ShortLabel(fp)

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
		var others []spi.ManagedInstance
		if batch != nil {
			others = batch.allByPlat[inst.Platform]
		} else {
			others, _ = s.repo.ListInstances(ctx, inst.Platform)
		}
		for _, other := range others {
			if other.ID == inst.ID || strings.TrimSpace(other.BindAccountID) == "" || other.BindAccountID == inst.BindAccountID {
				continue
			}
			var otherPID uint32
			if batch != nil {
				otherPID = batch.livePIDs[other.ID]
			} else {
				otherPID = s.ResolveLivePID(other)
			}
			if otherPID == 0 {
				continue
			}
			var otherSpec spi.ResolvedProxySpec
			if batch != nil {
				otherSpec = batch.effProxies[other.ID]
			} else {
				otherSpec = s.proxy.ResolveEffectiveForInstance(ctx, other)
			}
			if spec.Mode == otherSpec.Mode && spec.RedactedEndpoint() == otherSpec.RedactedEndpoint() {
				warns = append(warns, fmt.Sprintf("与运行中实例「%s」共享同一网络出口", other.Name))
				break
			}
		}
	}
	if ic != nil && !cp.LocalStateReady && strings.TrimSpace(inst.BindAccountID) != "" {
		var boundAcc *spi.StoredAccount
		if acc, ok, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); ok {
			boundAcc = &acc
		}
		for _, chk := range ic.PreflightInstance(ctx, inst, boundAcc) {
			if chk.Status == "block" && strings.Contains(strings.ToLower(chk.Key), "local_state") {
				warns = append(warns, "缺少独立 Local State，请先一键初始化")
				break
			}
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
		return false, fmt.Errorf("未找到多开实例: %s", instanceID)
	}
	pids := s.collectLivePIDs(inst)
	if len(pids) == 0 {
		return false, errors.New("该多开实例当前未在运行")
	}
	for _, pid := range pids {
		if s.launcher().FocusWindowByPID(pid) {
			return true, nil
		}
	}
	return false, errors.New("未找到该实例的可见桌面窗口")
}
