package instances

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func (s *Service) Preflight(ctx context.Context, instanceID string, probeNetwork bool) (spi.InstancePreflightReport, error) {
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return spi.InstancePreflightReport{}, err
	}
	if !ok {
		return spi.InstancePreflightReport{}, fmt.Errorf("%s", i18n.T("ai.instances.notFound", i18n.Vars{"id": instanceID}))
	}
	return s.RunPreflight(ctx, inst, probeNetwork), nil
}

func (s *Service) RunPreflight(ctx context.Context, inst spi.ManagedInstance, probeNetwork bool) spi.InstancePreflightReport {
	report := spi.InstancePreflightReport{
		InstanceID: inst.ID,
		CanStart:   true,
		Checks:     make([]spi.InstancePreflightCheck, 0, 6),
		CheckedAt:  time.Now().UnixMilli(),
	}
	addCheck := func(c spi.InstancePreflightCheck) {
		report.Checks = append(report.Checks, c)
		if c.Status == "block" {
			report.CanStart = false
			if report.BlockingError == "" {
				report.BlockingError = c.Message
			}
		}
	}

	// 1. 隔离目录校验
	if err := s.ValidateManagedDir(inst.Platform, inst.ProfileDir); err != nil {
		addCheck(spi.InstancePreflightCheck{Key: "directory", Label: i18n.T("ai.instances.checkDirLabel"), Status: "block", Message: err.Error()})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "directory", Label: i18n.T("ai.instances.checkDirLabel"), Status: "pass", Message: i18n.T("ai.instances.checkDirPass")})
	}

	// 2. 绑定账号健康度与并发防重
	var boundAcc *spi.StoredAccount
	if strings.TrimSpace(inst.BindAccountID) != "" {
		if acc, ok, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); !ok {
			addCheck(spi.InstancePreflightCheck{Key: "account", Label: i18n.T("ai.instances.checkAccountLabel"), Status: "block", Message: i18n.T("ai.instances.checkAccountMissing")})
		} else {
			boundAcc = &acc
			if acc.RequiresReauth {
				addCheck(spi.InstancePreflightCheck{Key: "account", Label: i18n.T("ai.instances.checkAccountLabel"), Status: "block", Message: i18n.T("ai.instances.checkAccountReauth")})
			} else {
				addCheck(spi.InstancePreflightCheck{Key: "account", Label: i18n.T("ai.instances.checkAccountLabel"), Status: "pass", Message: i18n.T("ai.instances.checkAccountPass")})
			}
		}
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "account", Label: i18n.T("ai.instances.checkAccountLabel"), Status: "warn", Message: i18n.T("ai.instances.checkAccountUnbound")})
	}
	if err := s.CheckAccountConcurrency(ctx, inst); err != nil {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: i18n.T("ai.instances.checkConcurrencyLabel"), Status: "block", Message: err.Error()})
	} else if warn := s.checkHostClientAccountWarning(ctx, inst); warn != "" {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: i18n.T("ai.instances.checkConcurrencyLabel"), Status: "warn", Message: warn})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: i18n.T("ai.instances.checkConcurrencyLabel"), Status: "pass", Message: i18n.T("ai.instances.checkConcurrencyPass")})
	}

	// 3. 设备指纹防撞检查
	fp, fpLabel := s.fp.ResolveEffective(ctx, inst)
	fpWarns := s.detectFingerprintCollisions(ctx, inst, fp)
	if fingerprint.NormalizeMode(inst.FingerprintMode) == spi.FingerprintModeSystemDefault {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: i18n.T("ai.instances.checkFingerprintLabel"), Status: "warn", Message: i18n.T("ai.instances.checkFingerprintDefault")})
	} else if len(fpWarns) > 0 {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: i18n.T("ai.instances.checkFingerprintLabel"), Status: "warn", Message: strings.Join(fpWarns, i18n.T("ai.common.listSep"))})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: i18n.T("ai.instances.checkFingerprintLabel"), Status: "pass", Message: i18n.T("ai.instances.checkFingerprintBound", i18n.Vars{"label": fpLabel})})
	}

	// 4. 代理策略与可选 Fail-Closed 出口探测
	effProxy := s.proxy.ResolveEffectiveForInstance(ctx, inst)
	report.EffectiveProxyLabel = effProxy.Label
	s.evaluatePreflightProxy(ctx, effProxy, probeNetwork, &report, addCheck)

	// 5. 平台专属预检（委托给 InstanceCapable，零硬编码）
	if _, ic, err := s.instanceCapable(inst.Platform); err == nil {
		for _, c := range ic.PreflightInstance(ctx, inst, boundAcc) {
			addCheck(c)
		}
	}
	return report
}

func (s *Service) evaluatePreflightProxy(
	ctx context.Context,
	effProxy spi.ResolvedProxySpec,
	probeNetwork bool,
	report *spi.InstancePreflightReport,
	addCheck func(spi.InstancePreflightCheck),
) {
	failStatus := func() string {
		if effProxy.FailClosed {
			return "block"
		}
		return "warn"
	}
	if effProxy.Mode == spi.ProxyModeProfile && effProxy.Host == "" {
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyLabel"), Status: failStatus(), Message: i18n.T("ai.instances.checkProxyMissing")})
		return
	}
	if probeNetwork && (effProxy.Mode == spi.ProxyModeCustom || effProxy.FailClosed) {
		probe := s.proxy.ProbeResolved(ctx, effProxy)
		report.ProxyProbe = &probe
		if !probe.Reachable {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyProbeLabel"), Status: failStatus(), Message: spi.NonEmptyOr(probe.Error, i18n.T("ai.instances.checkProxyUnreachable"))})
		} else if effProxy.ExpectedCountry != "" && !probe.CountryMatched {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyProbeLabel"), Status: failStatus(), Message: i18n.T("ai.instances.checkProxyCountryMismatch", i18n.Vars{"got": probe.CountryCode, "want": effProxy.ExpectedCountry})})
		} else {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyProbeLabel"), Status: "pass", Message: i18n.T("ai.instances.checkProxyProbeOK", i18n.Vars{"ip": probe.ExitIP, "country": probe.CountryCode, "latency": probe.LatencyMs})})
		}
		return
	}
	switch effProxy.Mode {
	case spi.ProxyModeCustom:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyLabel"), Status: "pass", Message: i18n.T("ai.instances.checkProxyCustomOK", i18n.Vars{"label": effProxy.Label, "endpoint": effProxy.RedactedEndpoint()})})
	case spi.ProxyModeDirect:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyLabel"), Status: "warn", Message: i18n.T("ai.instances.checkProxyDirectWarn")})
	default:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: i18n.T("ai.instances.checkProxyLabel"), Status: "warn", Message: i18n.T("ai.instances.checkProxySystemWarn")})
	}
}

func (s *Service) detectProxyOverlapWarning(ctx context.Context, inst spi.ManagedInstance, spec spi.ResolvedProxySpec, batch *listViewBatchCtx) string {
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
		otherPID := s.resolvePIDFromBatch(other, batch)
		if otherPID == 0 {
			continue
		}
		otherSpec := s.resolveProxyFromBatch(ctx, other, batch)
		if spec.Mode == otherSpec.Mode && spec.RedactedEndpoint() == otherSpec.RedactedEndpoint() {
			return i18n.T("ai.instances.warnProxyOverlap", i18n.Vars{"name": other.Name})
		}
	}
	return ""
}

func (s *Service) resolvePIDFromBatch(inst spi.ManagedInstance, batch *listViewBatchCtx) uint32 {
	if batch != nil {
		return batch.livePIDs[inst.ID]
	}
	return s.ResolveLivePID(inst)
}

func (s *Service) resolveProxyFromBatch(ctx context.Context, inst spi.ManagedInstance, batch *listViewBatchCtx) spi.ResolvedProxySpec {
	if batch != nil {
		return batch.effProxies[inst.ID]
	}
	return s.proxy.ResolveEffectiveForInstance(ctx, inst)
}

func (s *Service) detectMissingLocalStateWarning(ctx context.Context, inst spi.ManagedInstance, ic spi.InstanceCapable) string {
	if ic == nil || strings.TrimSpace(inst.BindAccountID) == "" {
		return ""
	}
	var boundAcc *spi.StoredAccount
	if acc, ok, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); ok {
		boundAcc = &acc
	}
	for _, chk := range ic.PreflightInstance(ctx, inst, boundAcc) {
		if chk.Status == "block" && strings.Contains(strings.ToLower(chk.Key), "local_state") {
			return i18n.T("ai.instances.warnMissingLocalState")
		}
	}
	return ""
}

func (s *Service) detectFingerprintCollisions(ctx context.Context, inst spi.ManagedInstance, fp *spi.DeviceFingerprintProfile) []string {
	if fp == nil {
		return nil
	}
	others, err := s.repo.ListInstances(ctx, inst.Platform)
	if err != nil {
		return nil
	}
	var warns []string
	for _, other := range others {
		if other.ID == inst.ID {
			continue
		}
		if inst.BindAccountID != "" && other.BindAccountID != "" && inst.BindAccountID == other.BindAccountID {
			continue
		}
		otherFP, _ := s.fp.ResolveEffective(ctx, other)
		if otherFP != nil && (strings.EqualFold(otherFP.MachineID, fp.MachineID) || strings.EqualFold(otherFP.DevDeviceID, fp.DevDeviceID)) {
			warns = append(warns, i18n.T("ai.instances.warnFingerprintCollision", i18n.Vars{"name": other.Name}))
			break
		}
	}
	return warns
}

func (s *Service) detectFingerprintCollisionsWithBatch(inst spi.ManagedInstance, fp *spi.DeviceFingerprintProfile, batch *listViewBatchCtx) []string {
	if fp == nil || batch == nil {
		return nil
	}
	var warns []string
	for _, other := range batch.allByPlat[inst.Platform] {
		if other.ID == inst.ID {
			continue
		}
		if inst.BindAccountID != "" && other.BindAccountID != "" && inst.BindAccountID == other.BindAccountID {
			continue
		}
		otherFP := batch.effFPs[other.ID]
		if otherFP != nil && (strings.EqualFold(otherFP.MachineID, fp.MachineID) || strings.EqualFold(otherFP.DevDeviceID, fp.DevDeviceID)) {
			warns = append(warns, i18n.T("ai.instances.warnFingerprintCollision", i18n.Vars{"name": other.Name}))
			break
		}
	}
	return warns
}

func (s *Service) checkHostClientAccountWarning(ctx context.Context, inst spi.ManagedInstance) string {
	bindID := strings.TrimSpace(inst.BindAccountID)
	if bindID == "" {
		return ""
	}
	if s.repo.GetActiveAccountID(ctx, inst.Platform) != bindID {
		return ""
	}
	images := s.processImageNames(inst.Platform, inst.TargetVariant)
	if len(images) == 0 || !s.launcher().IsAnyImageRunning(images) {
		return ""
	}
	if len(s.launcher().FindPIDsByImageAndCmdline(images, inst.ProfileDir)) > 0 {
		return ""
	}
	return i18n.T("ai.instances.warnHostClientSameAccount")
}
