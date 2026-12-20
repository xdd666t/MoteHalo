package instances

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

func SplitArgsLoose(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	inQuote := rune(0)
	for _, ch := range raw {
		switch {
		case inQuote != 0:
			if ch == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(ch)
			}
		case ch == '"' || ch == '\'':
			inQuote = ch
		case ch == ' ' || ch == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func (s *Service) ValidateManagedDir(platformID, profileDir string) error {
	_, ic, err := s.instanceCapable(platformID)
	if err != nil {
		return err
	}
	cleanProfile, err := CanonicalizePathForOverlap(profileDir)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("ai.instances.errResolveDir", i18n.Vars{"err": err}))
	}
	for _, root := range ic.HostDataRoots() {
		cleanRoot, rErr := CanonicalizePathForOverlap(root)
		if rErr != nil || cleanRoot == "" {
			continue
		}
		if PathsOverlap(cleanProfile, cleanRoot) {
			return fmt.Errorf("%s", i18n.T("ai.instances.errDirOverlap", i18n.Vars{"profileDir": profileDir, "root": root}))
		}
	}
	return nil
}

func (s *Service) CheckAccountConcurrency(ctx context.Context, inst spi.ManagedInstance) error {
	bindID := strings.TrimSpace(inst.BindAccountID)
	if bindID == "" {
		return nil
	}
	others, err := s.repo.ListInstances(ctx, inst.Platform)
	if err != nil {
		return err
	}
	for _, other := range others {
		if other.ID == inst.ID || strings.TrimSpace(other.BindAccountID) != bindID {
			continue
		}
		if s.ResolveLivePID(other) != 0 {
			return fmt.Errorf("%s", i18n.T("ai.instances.errAccountConcurrent", i18n.Vars{"name": other.Name}))
		}
	}
	return nil
}

func (s *Service) Start(ctx context.Context, instanceID string) (spi.ManagedInstance, error) {
	return s.StartWithOptions(ctx, instanceID, false)
}

// StartWithOptions 执行完整启动流（unboundBootstrap=true 时以空壳模式初始化独立目录）。
func (s *Service) StartWithOptions(ctx context.Context, instanceID string, unboundBootstrap bool) (spi.ManagedInstance, error) {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	inst, ic, err := s.loadStartableInstance(ctx, instanceID)
	if err != nil {
		return inst, err
	}
	extraArgs := SplitArgsLoose(inst.ExtraArgs)
	if hasArgPrefix(extraArgs, "--user-data-dir") || hasArgPrefix(extraArgs, "--data-dir") {
		return inst, errors.New(i18n.T("ai.instances.errOverrideDirArg"))
	}
	launchInst := inst
	if unboundBootstrap {
		launchInst.BindAccountID = ""
	}
	effProxy := s.proxy.ResolveEffectiveForInstance(ctx, launchInst)
	preflight := s.RunPreflight(ctx, launchInst, effProxy.FailClosed)
	if !preflight.CanStart {
		return s.AnnotateForView(ctx, inst), errors.New(spi.NonEmptyOr(preflight.BlockingError, i18n.T("ai.instances.errPreflightFailed")))
	}
	if err = os.MkdirAll(launchInst.ProfileDir, 0o700); err != nil {
		return spi.ManagedInstance{}, fmt.Errorf("%s", i18n.T("ai.instances.errPrepDir", i18n.Vars{"err": err}))
	}
	boundAcc, err := s.resolveBoundLaunchAccount(ctx, ic, launchInst, unboundBootstrap)
	if err != nil {
		return inst, err
	}
	bridgeURL, startedBridge, err := s.setupInstanceProxyBridge(launchInst.ID, effProxy)
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	launchSucceeded := false
	defer func() {
		if startedBridge && !launchSucceeded {
			s.proxy.StopBridge(launchInst.ID)
		}
	}()
	spec, err := s.prepareInstanceLaunchSpec(ctx, &inst, launchInst, ic, boundAcc, effProxy, bridgeURL, extraArgs, unboundBootstrap)
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	if err = ctx.Err(); err != nil {
		return inst, err
	}
	if effProxy != s.proxy.ResolveEffectiveForInstance(ctx, launchInst) {
		return inst, errors.New(i18n.T("ai.instances.errProxyChanged"))
	}
	if err = s.spawnAndFinalizeInstance(ctx, &inst, spec, preflight.ProxyProbe); err != nil {
		return inst, err
	}
	launchSucceeded = true
	return s.AnnotateForView(ctx, inst), nil
}

func (s *Service) loadStartableInstance(ctx context.Context, instanceID string) (spi.ManagedInstance, spi.InstanceCapable, error) {
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return spi.ManagedInstance{}, nil, err
	}
	if !ok {
		return spi.ManagedInstance{}, nil, fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": instanceID}))
	}
	_, ic, err := s.instanceCapable(inst.Platform)
	if err != nil {
		return spi.ManagedInstance{}, nil, err
	}
	if err = s.checkProfilePath(inst); err != nil {
		return inst, nil, err
	}
	if s.ResolveLivePID(inst) != 0 {
		return s.AnnotateForView(ctx, inst), nil, errors.New(i18n.T("ai.instances.errAlreadyRunning"))
	}
	if fingerprint.NormalizeMode(inst.FingerprintMode) == spi.FingerprintModeAutoIsolated && inst.InlineFingerprint == nil {
		fp := fingerprint.NewGeneratedProfile(i18n.T("ai.instances.isolatedFpSuffix", i18n.Vars{"name": inst.Name}), inst.Platform)
		inst.InlineFingerprint = &fp
		if err = s.repo.SaveInstance(ctx, inst); err != nil {
			return inst, nil, err
		}
	}
	return inst, ic, nil
}

func (s *Service) resolveBoundLaunchAccount(ctx context.Context, ic spi.InstanceCapable, launchInst spi.ManagedInstance, unboundBootstrap bool) (*spi.StoredAccount, error) {
	if unboundBootstrap || strings.TrimSpace(launchInst.BindAccountID) == "" {
		return nil, nil
	}
	acc, found, loadErr := s.repo.GetAccount(ctx, launchInst.Platform, launchInst.BindAccountID)
	if loadErr != nil {
		return nil, loadErr
	}
	if !found {
		return nil, errors.New(i18n.T("ai.instances.errBoundAccountGone"))
	}
	if ic.ReconcileInstanceWriteback(ctx, launchInst.ProfileDir, acc) {
		acc, found, loadErr = s.repo.GetAccount(ctx, launchInst.Platform, launchInst.BindAccountID)
		if loadErr != nil {
			return nil, loadErr
		}
		if !found {
			return nil, errors.New(i18n.T("ai.instances.errBoundAccountGoneAfterSync"))
		}
	}
	return &acc, nil
}

func (s *Service) setupInstanceProxyBridge(instanceID string, effProxy spi.ResolvedProxySpec) (string, bool, error) {
	if !effProxy.NeedsLocalBridge() {
		s.proxy.StopBridge(instanceID)
		return "", false, nil
	}
	bridgeURL, err := s.proxy.EnsureBridge(instanceID, effProxy)
	if err != nil {
		return "", false, fmt.Errorf("%s", i18n.T("ai.instances.errStartBridge", i18n.Vars{"err": err}))
	}
	return bridgeURL, true, nil
}

func (s *Service) prepareInstanceLaunchSpec(
	ctx context.Context,
	inst *spi.ManagedInstance,
	launchInst spi.ManagedInstance,
	ic spi.InstanceCapable,
	boundAcc *spi.StoredAccount,
	effProxy spi.ResolvedProxySpec,
	bridgeURL string,
	extraArgs []string,
	unboundBootstrap bool,
) (spi.InstanceLaunchSpec, error) {
	fp, _ := s.fp.ResolveEffective(ctx, launchInst)
	effectiveProxyURL := bridgeURL
	if effectiveProxyURL == "" && effProxy.Mode == spi.ProxyModeCustom {
		effectiveProxyURL = effProxy.RawURL()
	}
	proxyFlags, proxyEnv, proxyRemoveEnv := proxy.BuildLaunchArtifacts(effProxy, bridgeURL)
	globalSettings := s.repo.GetGlobalSettings(ctx)

	prepCtx := ctx
	if boundAcc != nil && s.proxy != nil {
		prepCtx = s.proxy.WithAccountProxy(ctx, launchInst.Platform, boundAcc.ID)
	}
	if !inst.ProfilePrepared {
		inst.ProfilePrepared = true
		if err := s.repo.SaveInstance(ctx, *inst); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	spec, err := ic.PrepareInstanceLaunch(prepCtx, spi.InstanceLaunchPrepReq{
		Instance:          launchInst,
		BoundAccount:      boundAcc,
		Fingerprint:       fp,
		CustomPaths:       globalSettings.CustomClientPaths,
		EffectiveProxy:    effProxy,
		EffectiveProxyURL: effectiveProxyURL,
		ProxyFlags:        proxyFlags,
		ProxyEnv:          proxyEnv,
		ProxyRemoveEnv:    proxyRemoveEnv,
		ExtraArgs:         extraArgs,
		UnboundBootstrap:  unboundBootstrap,
	})
	if err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	applyInstanceExtensionsArg(ic, launchInst, &spec)
	if !spec.SkipEditorPrefSync && launchInst.SyncEditorPrefs && launchInst.LaunchMode != "cli" {
		s.fp.SyncSafeUserEditorAssets(s.env.Isolated, launchInst.Platform, launchInst.ProfileDir)
	}
	if fp != nil {
		fpTargetDir := spi.NonEmptyOr(spec.FingerprintTargetDir, launchInst.ProfileDir)
		if err = fingerprint.ApplyVSCodeFingerprint(fpTargetDir, *fp, launchInst.DisableTelemetry); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	return spec, nil
}

func applyInstanceExtensionsArg(ic spi.InstanceCapable, launchInst spi.ManagedInstance, spec *spi.InstanceLaunchSpec) {
	if launchInst.LaunchMode == "cli" || spec.UseTerminal || hasArgPrefix(spec.Args, "--extensions-dir") {
		return
	}
	hostExts := ic.HostExtensionsDirs()
	if len(hostExts) == 0 {
		return
	}
	if NormalizeExtensionsMode(launchInst.ExtensionsMode) == spi.ExtensionsModeIsolated {
		extDir := filepath.Join(launchInst.ProfileDir, "extensions")
		_ = os.MkdirAll(extDir, 0o700)
		spec.Args = append(spec.Args, "--extensions-dir="+extDir)
	} else if hostExt := pickHostExtensionsDir(hostExts); hostExt != "" {
		spec.Args = append(spec.Args, "--extensions-dir="+hostExt)
	}
}

func (s *Service) spawnAndFinalizeInstance(ctx context.Context, inst *spi.ManagedInstance, spec spi.InstanceLaunchSpec, probe *spi.ProxyProbeResult) error {
	var (
		pid int
		err error
	)
	if spec.UseTerminal {
		inst.LaunchMode = "cli"
		command := process.ManagedTerminalCommand(terminalMarker(*inst), spec.ExePath, spec.Args)
		err = s.launcher().LaunchInTerminalWithRemoveEnv(spec.WorkDir, command, spec.ExtraEnv, spec.RemoveEnv)
	} else {
		inst.LaunchMode = "app"
		pid, err = s.launcher().LaunchDetachedWithOptions(process.LaunchDetachedOptions{
			Executable:    spec.ExePath,
			Args:          spec.Args,
			ExtraEnv:      spec.ExtraEnv,
			RemoveEnvKeys: spec.RemoveEnv,
			WorkDir:       spec.WorkDir,
		})
	}
	if err != nil {
		return fmt.Errorf("%s", i18n.T("ai.instances.errLaunchFailed", i18n.Vars{"err": err}))
	}
	inst.LastPID = uint32(pid)
	if err = s.confirmLaunch(inst, spec); err != nil {
		return err
	}
	inst.LastLaunchedAt = time.Now().UnixMilli()
	if probe != nil && probe.Reachable {
		inst.LastExitIP = probe.ExitIP
		inst.LastExitCountry = probe.CountryCode
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = s.repo.SaveInstance(saveCtx, *inst); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.instances.errSaveStateAfterLaunch", i18n.Vars{"err": err}))
	}
	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return nil
}

func (s *Service) Stop(ctx context.Context, instanceID string, force bool) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	return s.stopLocked(ctx, instanceID, force)
}
func (s *Service) stopLocked(ctx context.Context, instanceID string, force bool) error {
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": instanceID}))
	}
	var stopErr error
	if pids := s.collectLivePIDs(inst); len(pids) > 0 {
		stopErr = s.launcher().StopPIDs(ctx, pids, force, 8*time.Second)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if rem := s.collectLivePIDs(inst); len(rem) > 0 {
		if fErr := s.launcher().StopPIDs(ctx, rem, true, 4*time.Second); fErr != nil && stopErr == nil {
			stopErr = fErr
		}
		if still := s.collectLivePIDs(inst); len(still) > 0 {
			inst.LastPID = still[0]
			inst.Running = true
			if err = s.repo.SaveInstance(ctx, inst); err != nil {
				return errors.Join(err, stopErr)
			}
			if s.resolver != nil {
				s.resolver.NotifyChanged(inst.Platform)
			}
			if stopErr != nil {
				return fmt.Errorf("%s", i18n.T("ai.instances.errStopFailed", i18n.Vars{"pids": fmt.Sprint(still), "err": stopErr}))
			}
			return fmt.Errorf("%s", i18n.T("ai.instances.errStillRunning", i18n.Vars{"pids": fmt.Sprint(still)}))
		}
	}
	if stopErr != nil {
		return stopErr
	}
	s.proxy.StopBridge(inst.ID)
	if strings.TrimSpace(inst.BindAccountID) != "" {
		if _, ic, iErr := s.instanceCapable(inst.Platform); iErr == nil {
			if acc, found, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); found {
				ic.ReconcileInstanceWriteback(ctx, inst.ProfileDir, acc)
			}
		}
	}
	inst.LaunchIdentity = ""
	inst.LastPID = 0
	inst.Running = false
	if err = s.repo.SaveInstance(ctx, inst); err != nil {
		return errors.Join(err, stopErr)
	}
	if s.resolver != nil {
		s.resolver.NotifyChanged(inst.Platform)
	}
	return nil
}

func (s *Service) StopAll(ctx context.Context, platformID string, force bool) int {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	list, _ := s.repo.ListInstances(ctx, platformID)
	stopped := 0
	for _, inst := range list {
		if len(s.collectLivePIDs(inst)) > 0 {
			if s.stopLocked(ctx, inst.ID, force) == nil {
				stopped++
			}
		} else {
			s.proxy.StopBridge(inst.ID)
		}
	}
	return stopped
}

func hasArgPrefix(args []string, prefix string) bool {
	low := strings.ToLower(prefix)
	for _, a := range args {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a)), low) {
			return true
		}
	}
	return false
}

func pickHostExtensionsDir(candidates []string) string {
	for _, d := range candidates {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	if len(candidates) > 0 {
		return strings.TrimSpace(candidates[0])
	}
	return ""
}
