package instances

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/spi"
)

func (s *Service) Preflight(ctx context.Context, instanceID string, probeNetwork bool) (spi.InstancePreflightReport, error) {
	inst, ok, err := s.repo.GetInstance(ctx, instanceID)
	if err != nil {
		return spi.InstancePreflightReport{}, err
	}
	if !ok {
		return spi.InstancePreflightReport{}, fmt.Errorf("未找到多开实例: %s", instanceID)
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
		addCheck(spi.InstancePreflightCheck{Key: "directory", Label: "隔离目录安全", Status: "block", Message: err.Error()})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "directory", Label: "隔离目录安全", Status: "pass", Message: "已与宿主默认目录物理隔离"})
	}

	// 2. 绑定账号健康度与并发防重
	var boundAcc *spi.StoredAccount
	if strings.TrimSpace(inst.BindAccountID) != "" {
		if acc, ok, _ := s.repo.GetAccount(ctx, inst.Platform, inst.BindAccountID); !ok {
			addCheck(spi.InstancePreflightCheck{Key: "account", Label: "绑定账号状态", Status: "block", Message: "绑定的账号不存在或已移入回收站"})
		} else {
			boundAcc = &acc
			if acc.RequiresReauth {
				addCheck(spi.InstancePreflightCheck{Key: "account", Label: "绑定账号状态", Status: "block", Message: "绑定账号需要重新授权后方可启动"})
			} else {
				addCheck(spi.InstancePreflightCheck{Key: "account", Label: "绑定账号状态", Status: "pass", Message: "账号凭据状态正常"})
			}
		}
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "account", Label: "绑定账号状态", Status: "warn", Message: "未绑定账号（将在实例内手动登录）"})
	}
	if err := s.CheckAccountConcurrency(ctx, inst); err != nil {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: "同号防并发冲突", Status: "block", Message: err.Error()})
	} else if warn := s.checkHostClientAccountWarning(ctx, inst); warn != "" {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: "同号防并发冲突", Status: "warn", Message: warn})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "concurrency", Label: "同号防并发冲突", Status: "pass", Message: "无同账号并发冲突"})
	}

	// 3. 设备指纹防撞检查
	fp, fpLabel := s.fp.ResolveEffective(ctx, inst)
	fpWarns := s.detectFingerprintCollisions(ctx, inst, fp)
	if fingerprint.NormalizeMode(inst.FingerprintMode) == spi.FingerprintModeSystemDefault {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: "设备指纹", Status: "warn", Message: "当前使用客户端默认初始化，未锁定粘性指纹"})
	} else if len(fpWarns) > 0 {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: "设备指纹", Status: "warn", Message: strings.Join(fpWarns, "；")})
	} else {
		addCheck(spi.InstancePreflightCheck{Key: "fingerprint", Label: "设备指纹", Status: "pass", Message: "已绑定固定独立指纹：" + fpLabel})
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
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理出口", Status: failStatus(), Message: "引用的代理池节点不存在或已被删除"})
		return
	}
	if probeNetwork && (effProxy.Mode == spi.ProxyModeCustom || effProxy.FailClosed) {
		probe := s.proxy.ProbeResolved(ctx, effProxy)
		report.ProxyProbe = &probe
		if !probe.Reachable {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理连通与国家门禁", Status: failStatus(), Message: spi.NonEmptyOr(probe.Error, "代理节点不可达")})
		} else if effProxy.ExpectedCountry != "" && !probe.CountryMatched {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理连通与国家门禁", Status: failStatus(), Message: fmt.Sprintf("实际出口国家 %s 与预期 %s 不符", probe.CountryCode, effProxy.ExpectedCountry)})
		} else {
			addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理连通与国家门禁", Status: "pass", Message: fmt.Sprintf("出口 %s (%s) · %dms", probe.ExitIP, probe.CountryCode, probe.LatencyMs)})
		}
		return
	}
	switch effProxy.Mode {
	case spi.ProxyModeCustom:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理出口", Status: "pass", Message: fmt.Sprintf("已绑定代理 %s (%s)", effProxy.Label, effProxy.RedactedEndpoint())})
	case spi.ProxyModeDirect:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理出口", Status: "warn", Message: "强制直连模式（共享本机公网出口 IP）"})
	default:
		addCheck(spi.InstancePreflightCheck{Key: "proxy", Label: "代理出口", Status: "warn", Message: "继承系统代理（多实例可能共享同一出口 IP）"})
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
			return fmt.Sprintf("与运行中实例「%s」共享同一网络出口", other.Name)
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
			return "缺少独立 Local State，请先一键初始化"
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
			warns = append(warns, fmt.Sprintf("与实例「%s」共享同一设备指纹", other.Name))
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
			warns = append(warns, fmt.Sprintf("与实例「%s」共享同一设备指纹", other.Name))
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
	return "本机主客户端当前活跃账号与该实例相同，同时在线可能造成会话互踢，建议在主端切换其他账号"
}
