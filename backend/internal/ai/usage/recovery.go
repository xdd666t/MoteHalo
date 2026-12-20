package usage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store/usageprefs"
	"motehalo/backend/internal/core/i18n"
)

// GetAccountUsagePref 读取单个账号独立的用量展示配置。
func (e *Engine) GetAccountUsagePref(ctx context.Context, platformID, accountKey string) spi.AccountUsagePref {
	if e == nil || e.repo == nil {
		return usageprefs.DefaultAccountUsagePref(platformID, accountKey)
	}
	pref, _ := e.repo.GetAccountUsagePref(ctx, platformID, accountKey)
	return pref
}

// ListAccountUsagePrefs 返回单平台所有账号的独立用量配置。
func (e *Engine) ListAccountUsagePrefs(ctx context.Context, platformID string) map[string]spi.AccountUsagePref {
	if e == nil || e.repo == nil {
		return map[string]spi.AccountUsagePref{}
	}
	return e.repo.ListAccountUsagePrefs(ctx, platformID)
}

// SetAccountUsagePref 持久化更新单个账号独立用量配置，并跨窗口广播联动刷新卡片。
func (e *Engine) SetAccountUsagePref(ctx context.Context, patch spi.AccountUsagePrefPatch) (spi.AccountUsagePref, error) {
	if e == nil || e.repo == nil {
		return spi.AccountUsagePref{}, errors.New(i18n.T("ai.usage.engineNotInit"))
	}
	plat := strings.ToLower(strings.TrimSpace(patch.Platform))
	if plat == "" {
		return spi.AccountUsagePref{}, errors.New(i18n.T("ai.usage.platformRequired"))
	}
	patch.Platform = plat
	saved, err := e.repo.PatchAccountUsagePref(ctx, patch)
	if err != nil {
		return spi.AccountUsagePref{}, err
	}
	if e.host != nil {
		e.host.BroadcastUsagePrefsUpdated(saved)
		if patch.Preset != nil {
			e.host.BroadcastUsageUpdated(plat)
		}
	}
	return saved, nil
}

// GetRecoveryStatus 执行零重 I/O 的本机历史数据源探针，判定重装或新机后是否应弹出扫描确认弹窗。
func (e *Engine) GetRecoveryStatus(ctx context.Context, scope string) (spi.UsageRecoveryStatus, error) {
	if e == nil || e.host == nil || e.repo == nil {
		return spi.UsageRecoveryStatus{}, errors.New(i18n.T("ai.usage.engineNotInit"))
	}
	sc := strings.ToLower(strings.TrimSpace(scope))
	nowMs := time.Now().UnixMilli()
	gs := e.repo.GetGlobalSettings(ctx)

	var summaries []spi.PlatformRecoverySummary
	var fpParts []string
	totalFiles, totalGapAccs, totalUnattr := 0, 0, 0
	anyNeedsBootstrap := false
	anyGapPrompt := false

	for _, plug := range e.host.AllPlugins() {
		sum, gapPrompt, ok := e.probePlatformRecoverySummary(ctx, plug, sc, gs, nowMs)
		if !ok {
			continue
		}
		summaries = append(summaries, sum)
		totalFiles += sum.CandidateFiles
		totalGapAccs += sum.GapAccountCount
		totalUnattr += sum.UnattributedCount
		if sum.NeedsBootstrap {
			anyNeedsBootstrap = true
			fpParts = append(fpParts, fmt.Sprintf("%s:f=%d:a=%d:g=%d", sum.Platform, sum.CandidateFiles, sum.AccountCount, sum.GapAccountCount))
		}
		if gapPrompt {
			anyGapPrompt = true
		}
	}

	sort.Strings(fpParts)
	fpHash := ""
	if len(fpParts) > 0 {
		sum := sha256.Sum256([]byte(strings.Join(fpParts, "|")))
		fpHash = hex.EncodeToString(sum[:8])
	}

	globalState, _ := e.repo.GetUsageRecoveryState(ctx, "_global")
	shouldPrompt := anyNeedsBootstrap && fpHash != "" && globalState.DismissedHash != fpHash
	reason := ""
	if shouldPrompt {
		if anyGapPrompt {
			reason = "reinstall_or_gap_detected"
		} else {
			reason = "fresh_local_history"
		}
	}
	return spi.UsageRecoveryStatus{
		ShouldPrompt:      shouldPrompt,
		PromptReason:      reason,
		PromptFingerprint: fpHash,
		TotalFiles:        totalFiles,
		TotalGapAccounts:  totalGapAccs,
		TotalUnattributed: totalUnattr,
		Platforms:         summaries,
	}, nil
}

func (e *Engine) probePlatformRecoverySummary(
	ctx context.Context,
	plug spi.PlatformPlugin,
	scope string,
	gs spi.GlobalAISettings,
	nowMs int64,
) (spi.PlatformRecoverySummary, bool, bool) {
	plugCaps := spi.ResolveCapabilities(plug).Usage
	uc := plugCaps.Core
	if uc == nil {
		return spi.PlatformRecoverySummary{}, false, false
	}
	d := plug.Descriptor()
	plat := strings.ToLower(strings.TrimSpace(d.ID))
	if scope != "" && scope != "all" && scope != plat {
		return spi.PlatformRecoverySummary{}, false, false
	}
	caps := uc.UsageCapabilities()
	rc := plugCaps.Recovery
	if rc == nil && (caps.SourceKind == "cloud" || caps.Mode == "credits_snapshot") {
		return spi.PlatformRecoverySummary{}, false, false
	}
	var probe spi.UsageSourceProbe
	if rc != nil {
		probe = rc.ProbeLocalUsageSources(ctx)
	}
	accs, _ := e.repo.ListAccounts(ctx, plat)
	recState, _ := e.repo.GetUsageRecoveryState(ctx, plat)
	rates := e.effectiveRates(uc)

	e.cacheMu.Lock()
	cached := e.caches[plat]
	e.cacheMu.Unlock()
	var cachedEvents []spi.UsageEvent
	if cached != nil {
		cachedEvents = cached.events
	}

	unattrCount := 0
	for _, ev := range cachedEvents {
		if strings.TrimSpace(ev.AccountEmail) == "" {
			unattrCount++
		}
	}
	gapAccCount, availKeys := collectRecoveryAccountStats(ctx, uc, plat, accs, cachedEvents, rates, gs, nowMs)
	needsBootstrap := recState.BootstrappedAt == 0 && (probe.CandidateFiles > 0 || probe.HasLocalData) && len(accs) > 0
	gapPrompt := recState.BootstrappedAt == 0 && gapAccCount > 0 && (probe.CandidateFiles > 0 || probe.HasLocalData)

	return spi.PlatformRecoverySummary{
		Platform: plat, DisplayName: spi.NonEmptyOr(d.DisplayName, plat),
		SourceLabel: spi.NonEmptyOr(probe.SourceLabel, caps.SourceLabel), SupportsLocalScan: true,
		CandidateFiles: probe.CandidateFiles, InstanceDirs: probe.InstanceDirs,
		TotalBytes: probe.TotalBytes, NewestFileMs: probe.NewestFileMs,
		BootstrappedAt: recState.BootstrappedAt, LastScanAt: recState.LastScanAt,
		AccountCount: len(accs), GapAccountCount: gapAccCount, UnattributedCount: unattrCount,
		TotalParsedEvents: len(cachedEvents), AvailableAccountKeys: availKeys, NeedsBootstrap: needsBootstrap,
	}, gapPrompt, true
}

func collectRecoveryAccountStats(
	ctx context.Context,
	uc spi.UsageCapable,
	plat string,
	accs []spi.StoredAccount,
	cachedEvents []spi.UsageEvent,
	rates []spi.PricingRate,
	gs spi.GlobalAISettings,
	nowMs int64,
) (int, []string) {
	gapAccCount := 0
	availKeys := make([]string, 0, len(accs))
	pricingMode := spi.ResolvePlatformPricingMode(gs, plat)
	for _, a := range accs {
		if k := strings.ToLower(strings.TrimSpace(uc.UsageAccountKey(a))); k != "" {
			availKeys = append(availKeys, k)
		}
		sum := uc.BuildAccountUsageSummary(ctx, a, cachedEvents, rates, pricingMode, nowMs)
		if sum.HasRemoteGap || sum.EstimatedGapCostUsd > 0 || hasConsumedBucketWithoutLocal(sum) {
			gapAccCount++
		}
	}
	sort.Strings(availKeys)
	return gapAccCount, availKeys
}

func hasConsumedBucketWithoutLocal(sum spi.AccountUsageSummary) bool {
	if sum.RequestCount > 0 {
		return false
	}
	for _, b := range sum.Buckets {
		if b.RemainingFraction < 0.99 {
			return true
		}
	}
	return false
}

// DismissRecoveryPrompt 持久化记住用户对当前探针指纹的「暂不扫描」选择，避免重启后反复弹窗。
func (e *Engine) DismissRecoveryPrompt(ctx context.Context, fingerprint string) error {
	if e == nil || e.repo == nil {
		return nil
	}
	st, _ := e.repo.GetUsageRecoveryState(ctx, "_global")
	st.Platform = "_global"
	st.DismissedHash = strings.TrimSpace(fingerprint)
	return e.repo.SaveUsageRecoveryState(ctx, st)
}

// IsPlatformBootstrapped 返回内存快速路径下该平台是否已完成过本地记录冷启动扫描。
func (e *Engine) IsPlatformBootstrapped(platformID string) bool {
	if e == nil {
		return true
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" || plat == "all" {
		return false
	}
	e.recoveryMu.Lock()
	done := e.bootstrappedPlatforms[plat]
	e.recoveryMu.Unlock()
	return done
}

func (e *Engine) markPlatformBootstrapped(platformID string) {
	if e == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" {
		return
	}
	e.recoveryMu.Lock()
	if e.bootstrappedPlatforms == nil {
		e.bootstrappedPlatforms = make(map[string]bool)
	}
	e.bootstrappedPlatforms[plat] = true
	e.recoveryMu.Unlock()
}

// RunSilentBootstrapIfNeeded 在后台静默检测尚未完成冷启动扫描且已有账号与本地记录的平台，
// 自动完成增量扫描、历史归属回溯与周额校准（不广播 ai.progress，不打扰前台界面）。
func (e *Engine) RunSilentBootstrapIfNeeded(ctx context.Context, scope string) (spi.UsageRecoveryRunResult, bool) {
	if e == nil || e.host == nil || e.repo == nil {
		return spi.UsageRecoveryRunResult{}, false
	}
	if ctx != nil && ctx.Err() != nil {
		return spi.UsageRecoveryRunResult{}, false
	}
	e.recoveryMu.Lock()
	if e.silentRecoveryRunning {
		e.recoveryMu.Unlock()
		return spi.UsageRecoveryRunResult{}, false
	}
	e.silentRecoveryRunning = true
	e.recoveryMu.Unlock()
	defer func() {
		e.recoveryMu.Lock()
		e.silentRecoveryRunning = false
		e.recoveryMu.Unlock()
	}()

	sc := strings.ToLower(strings.TrimSpace(scope))
	if sc == "" {
		sc = "all"
	}

	var targets []spi.PlatformPlugin
	for _, plug := range e.host.AllPlugins() {
		if ctx != nil && ctx.Err() != nil {
			return spi.UsageRecoveryRunResult{}, false
		}
		uc := spi.ResolveCapabilities(plug).Usage.Core
		okU := uc != nil
		if !okU {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
		if sc != "all" && sc != plat {
			continue
		}
		caps := uc.UsageCapabilities()
		rc := spi.ResolveCapabilities(plug).Usage.Recovery
		hasRec := rc != nil
		if !hasRec && (caps.SourceKind == "cloud" || caps.Mode == "credits_snapshot") {
			continue
		}
		recState, _ := e.repo.GetUsageRecoveryState(ctx, plat)
		if recState.BootstrappedAt > 0 {
			e.markPlatformBootstrapped(plat)
			continue
		}
		accs, _ := e.repo.ListAccounts(ctx, plat)
		if len(accs) == 0 {
			continue
		}
		if hasRec {
			probe := rc.ProbeLocalUsageSources(ctx)
			if probe.CandidateFiles == 0 && !probe.HasLocalData {
				continue
			}
		}
		targets = append(targets, plug)
	}
	if len(targets) == 0 {
		return spi.UsageRecoveryRunResult{}, false
	}

	gs := e.repo.GetGlobalSettings(ctx)
	nowMs := time.Now().UnixMilli()
	out := spi.UsageRecoveryRunResult{
		Scope:         sc,
		CompletedAtMs: nowMs,
		Platforms:     make([]spi.PlatformRecoveryRunResult, 0, len(targets)),
	}
	for _, plug := range targets {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		uc := spi.ResolveCapabilities(plug).Usage.Core
		resItem := e.runPlatformRecovery(ctx, plug, uc, spi.ResolvePlatformPricingMode(gs, plug.Descriptor().ID), false, nowMs)
		out.Platforms = append(out.Platforms, resItem)
		out.TotalEvents += resItem.ParsedEvents
		out.TotalAttributed += resItem.AttributedEvents
		out.TotalUnattributed += resItem.UnattributedEvents
		out.TotalCalibrated += resItem.CalibratedAccounts
	}
	out.CompletedAtMs = time.Now().UnixMilli()
	if e.env != nil && e.env.Log != nil {
		e.env.Log.Info(
			"ai.usage",
			"%s",
			i18n.T("ai.usage.silentBootstrapLog", i18n.Vars{"scope": sc, "platforms": len(out.Platforms), "events": out.TotalEvents, "attributed": out.TotalAttributed, "calibrated": out.TotalCalibrated}),
		)
	}
	return out, len(out.Platforms) > 0
}

// RecoveryTaskID 是本地记录扫描与额度校准的固定可终止任务标识（ai.cancelTask 传入）。
const RecoveryTaskID = "usage_recovery"

// CancelTask 终止正在运行的扫描任务，返回此前是否有在跑的任务。
func (e *Engine) CancelTask(taskID string) bool {
	return e != nil && e.tasks.Cancel(taskID)
}

// RunRecoveryScan 执行历史记录扫描、四级归属回溯与周额校准重建，完成后自动切入增量模式。
func (e *Engine) RunRecoveryScan(parent context.Context, req spi.UsageRecoveryRunReq) (spi.UsageRecoveryRunResult, error) {
	if e == nil || e.host == nil || e.repo == nil {
		return spi.UsageRecoveryRunResult{}, errors.New(i18n.T("ai.usage.engineNotInit"))
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, finish := e.tasks.Register(parent, RecoveryTaskID)
	defer finish()
	sc := strings.ToLower(strings.TrimSpace(req.Scope))
	if sc == "" {
		sc = "all"
	}
	gs := e.repo.GetGlobalSettings(ctx)
	nowMs := time.Now().UnixMilli()
	taskID := "usage_rec_" + spi.RandomHex(4)

	var targets []spi.PlatformPlugin
	for _, plug := range e.host.AllPlugins() {
		uc := spi.ResolveCapabilities(plug).Usage.Core
		ok := uc != nil
		if !ok {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
		if sc != "all" && sc != plat {
			continue
		}
		if sc == "all" {
			caps := uc.UsageCapabilities()
			hasRec := spi.ResolveCapabilities(plug).Usage.Recovery != nil
			if !hasRec && (caps.SourceKind == "cloud" || caps.Mode == "credits_snapshot") {
				continue
			}
		}
		targets = append(targets, plug)
	}

	out := spi.UsageRecoveryRunResult{
		Scope:         sc,
		ForceReparse:  req.ForceReparse,
		CompletedAtMs: nowMs,
		Platforms:     make([]spi.PlatformRecoveryRunResult, 0, len(targets)),
	}

	for idx, plug := range targets {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		d := plug.Descriptor()
		plat := strings.ToLower(strings.TrimSpace(d.ID))
		uc := spi.ResolveCapabilities(plug).Usage.Core
		label := spi.NonEmptyOr(d.DisplayName, plat)

		if !req.Silent {
			e.host.BroadcastProgress(spi.ProgressEvent{
				TaskID: taskID, Kind: "usage_recovery", Platform: plat,
				CurrentLabel: label, Label: label,
				Done: idx, Completed: idx, Total: len(targets),
				Status: "running", Message: i18n.T("ai.usage.scanProgress", i18n.Vars{"label": label, "cur": idx + 1, "total": len(targets)}),
			})
		}

		resItem := e.runPlatformRecovery(ctx, plug, uc, spi.ResolvePlatformPricingMode(gs, plat), req.ForceReparse, nowMs)
		if ctx.Err() != nil {
			break
		}
		out.Platforms = append(out.Platforms, resItem)
		out.TotalEvents += resItem.ParsedEvents
		out.TotalAttributed += resItem.AttributedEvents
		out.TotalUnattributed += resItem.UnattributedEvents
		out.TotalCalibrated += resItem.CalibratedAccounts
	}

	out.CompletedAtMs = time.Now().UnixMilli()
	if ctx.Err() != nil && parent.Err() == nil {
		out.Cancelled = true
		if !req.Silent {
			e.host.BroadcastProgress(spi.ProgressEvent{
				TaskID: taskID, Kind: "usage_recovery", Label: i18n.T("ai.usage.scanCancelledLabel"),
				Done: len(out.Platforms), Completed: len(out.Platforms), Total: len(targets),
				Succeeded: len(out.Platforms), Status: "cancelled", Message: i18n.T("ai.usage.scanCancelledMsg"),
			})
		}
		return out, nil
	}
	if !req.Silent {
		e.host.BroadcastProgress(spi.ProgressEvent{
			TaskID: taskID, Kind: "usage_recovery", Label: i18n.T("ai.usage.scanDoneLabel"),
			Done: len(targets), Completed: len(targets), Total: len(targets),
			Succeeded: len(targets), Status: "completed",
			Message: i18n.T("ai.usage.scanDoneMsg", i18n.Vars{"events": out.TotalEvents, "attributed": out.TotalAttributed, "calibrated": out.TotalCalibrated}),
		})
	}
	return out, nil
}

func (e *Engine) runPlatformRecovery(
	ctx context.Context,
	plug spi.PlatformPlugin,
	uc spi.UsageCapable,
	pricingMode string,
	forceReparse bool,
	nowMs int64,
) spi.PlatformRecoveryRunResult {
	d := plug.Descriptor()
	plat := strings.ToLower(strings.TrimSpace(d.ID))
	item := spi.PlatformRecoveryRunResult{
		Platform:    plat,
		DisplayName: spi.NonEmptyOr(d.DisplayName, plat),
	}

	accs, _ := e.repo.ListAccounts(ctx, plat)
	activeID := e.repo.GetActiveAccountID(ctx, plat)
	rates := e.effectiveRates(uc)
	for _, a := range accs {
		if k := strings.ToLower(strings.TrimSpace(uc.UsageAccountKey(a))); k != "" {
			item.AvailableAccountKeys = append(item.AvailableAccountKeys, k)
		}
	}
	sort.Strings(item.AvailableAccountKeys)

	rc := spi.ResolveCapabilities(plug).Usage.Recovery

	hasRec := rc != nil
	if hasRec {
		probe := rc.ProbeLocalUsageSources(ctx)
		item.ScannedFiles = probe.CandidateFiles
	}

	// 第一遍扫描获取本地原始事件（首次扫描或强制重建时 forceReparse=true，之后自动走 stamp 增量缓存）
	scan, err := e.scanEvents(ctx, plat, uc, true, forceReparse, pricingMode)
	if err != nil {
		item.Error = err.Error()
		return item
	}

	// 若支持多证据历史归属恢复（客户端日志 / 5h&7d 窗口起点指纹 / 凭据 mtime），注入历史时间线并重新归属
	if hasRec {
		item.Attribution = rc.ReconstructHistoricalAttribution(ctx, accs, activeID, scan.events)
		if item.Attribution.LogAnchors > 0 || item.Attribution.WindowAnchors > 0 || item.Attribution.CredMtimeAnchors > 0 {
			// 时间线更新后只需重新走内存/缓存归属，无需再次强制重解析 SQLite 文件
			if rescan, rErr := e.scanEvents(ctx, plat, uc, true, false, pricingMode); rErr == nil {
				scan = rescan
			}
		}
		item.CalibratedAccounts = rc.RebuildUsageCalibration(ctx, accs, scan.events, rates, pricingMode, nowMs)
	}

	for _, ev := range scan.events {
		item.ParsedEvents++
		if strings.TrimSpace(ev.AccountEmail) != "" {
			item.AttributedEvents++
		} else {
			item.UnattributedEvents++
		}
	}
	for _, a := range accs {
		sum := uc.BuildAccountUsageSummary(ctx, a, scan.events, rates, pricingMode, nowMs)
		if sum.HasRemoteGap || sum.EstimatedGapCostUsd > 0 {
			item.GapAccounts++
		}
	}

	recState, _ := e.repo.GetUsageRecoveryState(ctx, plat)
	if recState.BootstrappedAt == 0 {
		recState.BootstrappedAt = nowMs
	}
	recState.LastScanAt = nowMs
	recState.LastParsedEvents = item.ParsedEvents
	recState.LastAttributedCount = item.AttributedEvents
	_ = e.repo.SaveUsageRecoveryState(ctx, recState)
	e.markPlatformBootstrapped(plat)

	if e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	return item
}

// AssignUnattributedEvents 将指定平台当前全部未归属历史会话一键归并至用户指定账号并立即重算周额校准。
func (e *Engine) AssignUnattributedEvents(ctx context.Context, platformID, targetAccountKey string) (spi.UsageRecoveryRunResult, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	target := strings.ToLower(strings.TrimSpace(targetAccountKey))
	if plat == "" || target == "" {
		return spi.UsageRecoveryRunResult{}, errors.New(i18n.T("ai.usage.assignRequired"))
	}
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageRecoveryRunResult{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	scan, err := e.scanEvents(ctx, plat, uc, false, false, spi.ResolvePlatformPricingMode(gs, plat))
	if err != nil {
		return spi.UsageRecoveryRunResult{}, err
	}
	var convIDs []string
	for _, ev := range scan.events {
		if strings.TrimSpace(ev.AccountEmail) == "" {
			cid := strings.TrimSpace(ev.ConversationID)
			if cid == "" {
				cid = strings.TrimSpace(ev.ID)
			}
			if cid != "" {
				convIDs = append(convIDs, cid)
			}
		}
	}
	if len(convIDs) > 0 {
		if _, err = e.repo.UpsertManualAttributions(ctx, plat, convIDs, target); err != nil {
			return spi.UsageRecoveryRunResult{}, err
		}
	}
	nowMs := time.Now().UnixMilli()
	resItem := e.runPlatformRecovery(ctx, plug, uc, spi.ResolvePlatformPricingMode(gs, plug.Descriptor().ID), false, nowMs)
	return spi.UsageRecoveryRunResult{
		Scope:             plat,
		CompletedAtMs:     nowMs,
		TotalEvents:       resItem.ParsedEvents,
		TotalAttributed:   resItem.AttributedEvents,
		TotalUnattributed: resItem.UnattributedEvents,
		TotalCalibrated:   resItem.CalibratedAccounts,
		Platforms:         []spi.PlatformRecoveryRunResult{resItem},
	}, nil
}
