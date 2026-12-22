package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/sessionfix"
	"motehalo/backend/internal/feature/codex/rollout"
)

type Deps struct {
	MergeProxyUsage   func([]spi.UsageEvent, map[string]string, func(accountID, accountLabel string) string) []spi.UsageEvent
	Svc               spi.RuntimeServices
	CodexHomeDir      func() string
	LoadSettings      func(ctx context.Context) proto.Settings
	Descriptor        func() spi.PlatformDescriptor
	OpenCredentials   func(acc spi.StoredAccount) proto.Credentials
	SealCredentials   func(c proto.Credentials) string
	ResolveExecutable   func(customPaths map[string]string) spi.ExecutableTarget
	ProjectAccount      func(acc spi.StoredAccount, nowMs int64) spi.AccountProjection
	RefreshAccountToken func(ctx context.Context, acc spi.StoredAccount) (proto.RefreshedToken, string, error)
	RecordAuthError     func(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, msg string, reauth, revoked bool)
}

type Engine struct {
	deps       Deps
	Scanner    *rollout.Scanner
	Calibrator *usage.QuotaCalibrator
	LiveLog    *usage.LiveQuotaDebugLogger

	liveCache    liveQuotaCache
	keyMu          sync.RWMutex
	keyLoaded      bool
	keyByID        map[string]string
	dupEmails      map[string]bool
	legacyByScoped map[string]string
	reconcileMu  sync.RWMutex
	reconciles   map[string]usage.LiveReconcileRecord
	smartMu      sync.Mutex
	smartHistory []int64
	smartStatus  spi.SmartRefreshStatus
}

func NewEngine(deps Deps) *Engine {
	return &Engine{
		deps:       deps,
		reconciles: make(map[string]usage.LiveReconcileRecord),
	}
}

func (e *Engine) Init(deps Deps) {
	e.deps = deps
	cacheDir := ""
	if deps.Svc.Host != nil {
		if deps.Svc.Host.Paths().DataDir != "" {
			cacheDir = filepath.Join(deps.Svc.Host.Paths().DataDir, "ai_usage", proto.PlatformID)
		}
		e.LiveLog = usage.NewLiveQuotaDebugLogger(deps.Svc.Host.Paths(), deps.Svc.Host.Logger())
	}
	e.Scanner = rollout.NewScanner(cacheDir)
	e.Calibrator = usage.NewQuotaCalibrator(cacheDir)
	if e.reconciles == nil {
		e.reconciles = make(map[string]usage.LiveReconcileRecord)
	}
}

func (e *Engine) FlushUsageCalibration() {
	if e.Calibrator != nil {
		e.Calibrator.Flush()
	}
}

func (e *Engine) HostDataRoots() []string {
	roots := []string{e.deps.CodexHomeDir()}
	if e.deps.Svc.Host != nil && e.deps.Svc.Host.AppDataDir() != "" {
		roots = append(roots, filepath.Join(e.deps.Svc.Host.AppDataDir(), "Codex"))
	}
	return roots
}

func (e *Engine) HostExtensionsDirs() []string { return nil }

func (e *Engine) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, "auth.json"))
}

func (e *Engine) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	var checks []spi.InstancePreflightCheck
	if acc != nil {
		pl := proto.DecodePayload(*acc)
		if err := proto.ValidateSwitchPreconditions(*acc, pl); err != nil {
			checks = append(checks, spi.InstancePreflightCheck{Key: "codex_auth", Label: i18n.T("codex.instPreflightLabel"), Status: "block", Message: err.Error()})
		}
	}
	return checks
}

func (e *Engine) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	e.syncSharedAssets(req.Instance.ProfileDir)
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if err := e.writeInstanceBoundAuth(ctx, req.Instance.ProfileDir, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}

	env := append([]string{"CODEX_HOME=" + req.Instance.ProfileDir}, req.ProxyEnv...)
	if req.Instance.LaunchMode == "cli" {
		return spi.InstanceLaunchSpec{
			UseTerminal: true, ExePath: "codex", Args: req.ExtraArgs,
			WorkDir: req.Instance.WorkDir, ExtraEnv: env,
			RemoveEnv: req.ProxyRemoveEnv, SkipEditorPrefSync: true,
		}, nil
	}

	target := e.deps.ResolveExecutable(req.CustomPaths)
	if target.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("codex.instNoDesktopExe", hostenv.ClientPathSettingsHint()))
	}
	appDataDir := filepath.Join(req.Instance.ProfileDir, "codex-app-data")
	if err := os.MkdirAll(appDataDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, fmt.Errorf("%s: %w", i18n.T("codex.instCreateDataDirFailed"), err)
	}
	env = append(env, "CODEX_ELECTRON_USER_DATA_PATH="+appDataDir)
	args := append([]string{"--user-data-dir=" + appDataDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	_ = fingerprint.ApplyInstanceEnvProxyFile(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.BypassList, req.EffectiveProxy.Mode)
	return spi.InstanceLaunchSpec{
		ExePath: target.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: env, RemoveEnv: req.ProxyRemoveEnv,
		FingerprintTargetDir: appDataDir, SkipEditorPrefSync: true,
	}, nil
}

func (e *Engine) writeInstanceBoundAuth(ctx context.Context, profileDir string, acc spi.StoredAccount) error {
	pl := proto.DecodePayload(acc)
	creds := e.deps.OpenCredentials(acc)
	authPL, authCreds, bearerToken := pl, creds, ""
	if strings.EqualFold(pl.AuthMode, "apikey") && strings.TrimSpace(pl.APIBaseURL) != "" && strings.TrimSpace(pl.BoundOAuthAccountID) != "" && e.deps.Svc.Store != nil {
		boundAcc, found, err := e.deps.Svc.Store.GetAccount(ctx, strings.TrimSpace(pl.BoundOAuthAccountID))
		if err != nil || !found {
			return errors.New(i18n.T("codex.instBoundOAuthMissing"))
		}
		boundPL := proto.DecodePayload(boundAcc)
		if strings.EqualFold(boundPL.AuthMode, "apikey") {
			return errors.New(i18n.T("codex.instBoundNotOAuth"))
		}
		authPL, authCreds, bearerToken = boundPL, e.deps.OpenCredentials(boundAcc), strings.TrimSpace(creds.APIKey)
	}
	payload, err := proto.BuildAuthPayload(authPL, authCreds)
	if err != nil {
		return err
	}
	authPath := filepath.Join(profileDir, "auth.json")
	merged := proto.MergeAuthJSON(authPath, payload)
	enc, _ := json.MarshalIndent(merged, "", "  ")
	if err = persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600); err != nil {
		return err
	}
	instLabel := spi.NonEmptyOr(acc.DisplayName, acc.Identity)
	if _, cfgErr := proto.SyncConfigTOMLForSwitchWithBearer(filepath.Join(profileDir, "config.toml"), pl, instLabel, bearerToken); cfgErr != nil {
		return fmt.Errorf("%s: %w", i18n.T("codex.instSyncConfigFailed"), cfgErr)
	}
	backupRoot := ""
	if e.deps.Svc.Host != nil {
		backupRoot = sessionfix.BackupDir(e.deps.Svc.Host.Paths().DataDir)
	}
	_, _ = sessionfix.Repair(ctx, profileDir, sessionfix.Options{BackupRoot: backupRoot})
	return nil
}

func (e *Engine) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(profileDir, "auth.json"))
	if err != nil || len(raw) == 0 {
		return false
	}
	var af proto.AuthFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil || strings.TrimSpace(af.Tokens.AccessToken) == "" {
		return false
	}
	creds := e.deps.OpenCredentials(acc)
	if !proto.RawMatchesAccount(raw, acc, pl, creds) {
		return false
	}
	localAcc := strings.TrimSpace(af.Tokens.AccessToken)
	localRef := strings.TrimSpace(af.Tokens.RefreshToken)
	localID := strings.TrimSpace(af.Tokens.IDToken)
	storedMismatched := proto.CheckCredentialIdentityMismatch(acc, pl, creds) != ""
	if !storedMismatched && !proto.ShouldAdoptLocalSnapshot(localAcc, localRef, hostenv.ParseTimestampMs(af.LastRefresh)/1000, creds.AccessToken, creds.RefreshToken, pl.TokenUpdatedAt) {
		return false
	}
	creds.AccessToken = localAcc
	if localRef != "" {
		creds.RefreshToken = localRef
	}
	if localID != "" {
		creds.IDToken = localID
	}
	proto.SyncAdoptedTokenIdentity(&pl, creds, af.Tokens.AccountID)
	pl.TokenRevoked = false
	pl.TokenGeneration++
	pl.TokenUpdatedAt = time.Now().Unix()
	sealed := e.deps.SealCredentials(creds)
	mut := spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	}
	if storedMismatched {
		mut.RequiresReauth = hostenv.BoolPtr(false)
		mut.ReauthReason = hostenv.StrPtr("")
		mut.QuotaError = hostenv.StrPtr("")
	}
	_, err = e.deps.Svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
	return err == nil
}

func (e *Engine) syncSharedAssets(profileDir string) {
	defHome := e.deps.CodexHomeDir()
	if strings.EqualFold(filepath.Clean(defHome), filepath.Clean(profileDir)) {
		return
	}
	for _, sub := range []string{"skills", "rules"} {
		src := filepath.Join(defHome, sub)
		if st, err := os.Stat(src); err == nil && st.IsDir() {
			_ = hostenv.CopyDirIfMissing(src, filepath.Join(profileDir, sub))
		}
	}
	agentsSrc := filepath.Join(defHome, "AGENTS.md")
	agentsDst := filepath.Join(profileDir, "AGENTS.md")
	if hostenv.FileExistsRegular(agentsSrc) && !hostenv.FileExistsRegular(agentsDst) {
		_ = hostenv.CopyFileSimple(agentsSrc, agentsDst)
	}
}

func (e *Engine) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: proto.PlatformID, Mode: "token_full", SourceKind: "local",
		SourceLabel: i18n.T("codex.usageSourceLabel"),
		HasCacheMetrics: true, HasLatencyMetrics: true, HasErrorEvents: true,
		HasBucketPrediction: true, HasPricingTable: true, HasSmartRefresh: true, CanManualSync: true,
		DataSourceHint: i18n.T("codex.usageDataSourceHint"),
	}
}

func (e *Engine) PricingRates() []spi.PricingRate {
	return []spi.PricingRate{
		{Model: "gpt-6.3-astra", Input: 8, Cache: 0.40, Output: 40, CacheWrite: 10, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.2-astra", Input: 8, Cache: 0.40, Output: 40, CacheWrite: 10, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.2-sol", Input: 2, Cache: 0.10, Output: 10, CacheWrite: 2.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.1-terra", Input: 1, Cache: 0.05, Output: 5, CacheWrite: 1.25, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.1-sol", Input: 2, Cache: 0.10, Output: 10, CacheWrite: 2.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-19"},
		{Model: "gpt-6-sol", Input: 2, Cache: 0.20, Output: 10, CacheWrite: 2.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-19"},
		{Model: "gpt-6-luna", Input: 0.10, Cache: 0.01, Output: 0.50, CacheWrite: 0.125, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6-astra", Input: 10, Cache: 1, Output: 50, CacheWrite: 12.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-5.6-luna", Input: 0.20, Cache: 0.02, Output: 1.20, Source: "openai", VerifiedAt: "2026-12-19"},
		{Model: "gpt-5.3-codex", Input: 2.00, Cache: 0.20, Output: 12.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5.2-codex", Input: 1.75, Cache: 0.175, Output: 14.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5.1-codex", Input: 1.50, Cache: 0.15, Output: 10.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5-codex", Input: 1.25, Cache: 0.125, Output: 10.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "codex-mini-latest", Input: 1.50, Cache: 0.375, Output: 6.00, Source: "openai", VerifiedAt: "2026-12-01"},
	}
}

func (e *Engine) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	e.refreshAccountKeyCache(ctx)
	roots := []string{e.deps.CodexHomeDir()}
	if cfg := e.deps.LoadSettings(ctx); cfg.SyncWSL && cfg.WSLConfigDir != "" {
		roots = append(roots, cfg.WSLConfigDir)
	}
	if e.Scanner == nil {
		e.Scanner = rollout.NewScanner("")
	}
	events := e.Scanner.ScanWithBoundRoots(ctx, roots, e.BoundInstanceRoots(ctx), req.ForceReparseAll)
	singleFallback := e.singleAccountFallbackKey(ctx)
	var manualMap map[string]string
	var lookupTimeline func(int64) string
	if e.deps.Svc.Events != nil {
		manualMap = e.deps.Svc.Events.ListManualAttributions(proto.PlatformID)
		lookupTimeline = e.deps.Svc.Events.LookupUsageTimelineBatch(proto.PlatformID)
	}
	if e.deps.MergeProxyUsage != nil {
		events = e.deps.MergeProxyUsage(events, manualMap, e.ResolveRevProxyAccountKey)
	}
	e.enrichScannedEvents(events, req.PricingMode, manualMap, lookupTimeline, singleFallback)
	return spi.UsageScanResult{Events: events, FoundLocal: len(events) > 0, SyncStatus: "ok"}, nil
}

func (e *Engine) singleAccountFallbackKey(ctx context.Context) string {
	if e.deps.Svc.Store == nil {
		return ""
	}
	if accs, err := e.deps.Svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
		return e.UsageAccountKey(accs[0])
	}
	return ""
}

func (e *Engine) enrichScannedEvents(
	events []spi.UsageEvent,
	pricingMode string,
	manualMap map[string]string,
	lookupTimeline func(int64) string,
	singleFallback string,
) {
	var matcher *usage.RateMatcher
	for i := range events {
		ev := &events[i]
		if ev.CostUsd == nil && isLongContext(*ev) {
			if matcher == nil {
				matcher = usage.NewRateMatcher(usage.MergePricingRates(e.PricingRates(), usage.DefaultStandardLLMRates()))
			}
			applyLongContextCost(ev, matcher, pricingMode)
		}
		if ev.AccountEmail == "" {
			ev.AccountEmail = resolveEventAccountEmail(ev, manualMap, lookupTimeline, singleFallback)
		}
	}
}

func applyLongContextCost(ev *spi.UsageEvent, matcher *usage.RateMatcher, pricingMode string) {
	if rate, ok := matcher.Resolve(*ev, "", pricingMode); ok {
		cost := (2*(float64(ev.InputTokens)*rate.Input+float64(ev.CacheReadTokens)*rate.Cache) + 1.5*float64(ev.OutputTokens)*rate.Output) / 1e6
		ev.CostUsd = &cost
	}
}

// ProxyCostEstimator 复用本机计价表与长上下文规则，缓存输入只计一次。
func (e *Engine) ProxyCostEstimator() func(string, int64, int64, int64) float64 {
	matcher := usage.NewRateMatcher(usage.MergePricingRates(e.PricingRates(), usage.DefaultStandardLLMRates()))
	return func(model string, input, cached, output int64) float64 {
		ev := spi.UsageEvent{Model: model, TimestampMs: time.Now().UnixMilli(),
			InputTokens: max(0, input-cached), CacheReadTokens: cached, OutputTokens: output}
		if isLongContext(ev) {
			applyLongContextCost(&ev, matcher, "standard")
		}
		cost, _ := usage.EstimateEventCostWithMatcher(ev, "", matcher, "standard")
		return cost
	}
}

func isLongContext(ev spi.UsageEvent) bool {
	return ev.InputTokens+ev.CacheReadTokens > 272_000 && strings.HasPrefix(usage.NormalizeModelID(ev.Model), "gpt-6")
}

func resolveEventAccountEmail(
	ev *spi.UsageEvent,
	manualMap map[string]string,
	lookupTimeline func(int64) string,
	singleFallback string,
) string {
	if len(manualMap) > 0 {
		if manual := manualMap[ev.ConversationID]; manual != "" {
			return manual
		}
	}
	if lookupTimeline != nil {
		if email := lookupTimeline(ev.TimestampMs); email != "" {
			return email
		}
	}
	return singleFallback
}

func (e *Engine) BuildAccountUsageSummary(ctx context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	e.refreshAccountKeyCache(ctx)
	key := e.UsageAccountKey(acc)
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" {
		return buildAPIKeyUsageSummary(acc, key, events, rates, pricingMode, nowMs)
	}
	winSpan, resetAt, isFull := resolveWeeklyWindowParams(q)
	win := usage.ResolveResetWindow(resetAt, winSpan, nowMs, isFull, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: acc.Identity,
		Tier: strings.ToUpper(strings.TrimSpace(spi.NonEmptyOr(pl.PlanType, "FREE"))),
		WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd, MetricMode: "usd_budget", PeriodLabel: i18n.T("codex.usagePeriodWeekly"), SyncStatus: "ready",
	}
	if q != nil && e.Calibrator != nil {
		e.attachCalibratedBuckets(&sum, acc, pl, q, key, win, winSpan, st, events, rates, pricingMode, nowMs)
	}
	if sum.PredictionSource == "prior" || sum.PredictedWeeklyUsd <= 0 {
		sum.MetricMode, sum.PeriodLabel = "usd_spent_only", i18n.T("codex.usagePeriodThisWeek")
	}
	return sum
}

func buildAPIKeyUsageSummary(acc spi.StoredAccount, key string, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	winStart := nowMs - proto.SevenDaysMs
	st := usage.AggregateEventsForAccount(events, key, winStart, nowMs, rates, pricingMode, nil)
	return spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: acc.Identity, Tier: "API_KEY",
		WindowStatus: "fallback", WindowStartMs: winStart,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode: "usd_spent_only", PeriodLabel: i18n.T("codex.usagePeriodLast7d"), PredictionSource: "prior", PredictionConfidence: "prior", SyncStatus: "ready",
	}
}

func resolveWeeklyWindowParams(q *proto.Quota) (int64, int64, bool) {
	winSpan := int64(proto.SevenDaysMs)
	if q == nil {
		return winSpan, 0, false
	}
	if q.WeeklyWindowMinutes > 0 {
		winSpan = q.WeeklyWindowMinutes * 60 * 1000
	}
	if !q.WeeklyPresent {
		return winSpan, 0, false
	}
	return winSpan, q.WeeklyResetAt, q.WeeklyUsed() == 0 && q.WeeklyPercentage >= 100
}

func (e *Engine) attachCalibratedBuckets(
	sum *spi.AccountUsageSummary,
	acc spi.StoredAccount,
	pl proto.Payload,
	q *proto.Quota,
	key string,
	win usage.DateWindow,
	winSpan int64,
	st usage.WindowAggregateStats,
	events []spi.UsageEvent,
	rates []spi.PricingRate,
	pricingMode string,
	nowMs int64,
) {
	anchorAt := resolveSummaryAnchor(q.UpdatedAt, acc.LastRefreshedAt, nowMs)
	matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }
	if q.HourlyPresent {
		b := e.estimateHourlySummaryBucket(q, pl, key, events, matchAcc, rates, pricingMode, anchorAt, nowMs)
		sum.Buckets = append(sum.Buckets, b)
		sum.Predicted5hUsd = b.PredictedTotalUsd
	}
	if q.WeeklyPresent && win.Status != "expired" {
		e.applyWeeklySummaryBucket(sum, q, pl, key, winSpan, st, events, matchAcc, rates, pricingMode, anchorAt, nowMs)
	}
}

func resolveSummaryAnchor(updatedAt, refreshedAt, nowMs int64) int64 {
	anchorAt := updatedAt
	if anchorAt <= 0 || anchorAt > nowMs {
		anchorAt = refreshedAt
	}
	if anchorAt <= 0 || anchorAt > nowMs {
		return nowMs
	}
	return anchorAt
}

func (e *Engine) estimateHourlySummaryBucket(
	q *proto.Quota,
	pl proto.Payload,
	key string,
	events []spi.UsageEvent,
	matchAcc func(spi.UsageEvent) bool,
	rates []spi.PricingRate,
	pricingMode string,
	anchorAt, nowMs int64,
) spi.BucketEstimate {
	winMs := int64(proto.FiveHoursMs)
	if q.HourlyWindowMinutes > 0 {
		winMs = q.HourlyWindowMinutes * 60 * 1000
	}
	cycStart := anchorAt - winMs
	if q.HourlyResetAt > anchorAt {
		cycStart = q.HourlyResetAt - winMs
	}
	cCost, cTok, cReqs, cUnp := usage.SumEventsWindow(events, matchAcc, nil, cycStart, anchorAt, rates, pricingMode)
	histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, anchorAt)
	rPct := proto.RemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
	first5h := codexFirstEventInWindow(events, key, cycStart, anchorAt)
	b := e.Calibrator.EstimateOnly(e.buildCodexBucketInput(
		q, key, pl.PlanType, pricingMode, "5h", "5h", i18n.T("codex.usageLabel5h"),
		float64(rPct)/100.0, q.HourlyResetAt, winMs, histTrunc, first5h, nil,
	), cCost, cTok, cReqs, cUnp, anchorAt)
	if anchorAt < nowMs {
		nowStart := nowMs - winMs
		if q.HourlyResetAt > nowMs {
			nowStart = q.HourlyResetAt - winMs
		}
		nCost, nTok, nReqs, _ := usage.SumEventsWindow(events, matchAcc, nil, nowStart, nowMs, rates, pricingMode)
		usage.ApplyPostAnchorSpend(&b, nCost, nTok, nReqs, cCost)
	}
	b.Live = q.HourlyLive
	if q.HourlyLive != nil && q.HourlyLive.Projected {
		b.RemainingFraction = float64(hostenv.ClampQuotaInt(q.HourlyPercentage)) / 100.0
		b.RemainingUsd = math.Round(b.PredictedTotalUsd*b.RemainingFraction*100) / 100
	}
	return b
}

func (e *Engine) applyWeeklySummaryBucket(
	sum *spi.AccountUsageSummary,
	q *proto.Quota,
	pl proto.Payload,
	key string,
	winSpan int64,
	st usage.WindowAggregateStats,
	events []spi.UsageEvent,
	matchAcc func(spi.UsageEvent) bool,
	rates []spi.PricingRate,
	pricingMode string,
	anchorAt, nowMs int64,
) {
	at, used := e.weeklyReading(q, key, events, anchorAt, nowMs)
	cycStart := at - winSpan
	if q.WeeklyResetAt > at {
		cycStart = q.WeeklyResetAt - winSpan
	}
	cCost, cTok, cReqs, cUnp := usage.SumEventsWindow(events, matchAcc, nil, cycStart, at, rates, pricingMode)
	histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, at)
	extraCPs, firstWk := e.codexWeeklyStreamCheckpoints(q, key, events, cycStart, at, rates, pricingMode)
	b := e.Calibrator.EstimateOnly(e.buildCodexBucketInput(
		q, key, pl.PlanType, pricingMode, "7d", "weekly", i18n.T("codex.usageLabel7d"),
		1-used/100, q.WeeklyResetAt, winSpan, histTrunc, firstWk, extraCPs,
	), cCost, cTok, cReqs, cUnp, at)
	if q.WeeklyResetAt > nowMs && (st.CostUsd > 0 || st.RequestCount > 0) {
		e.Calibrator.RecordLocalCycleSummary(proto.PlatformID, key, "7d", pricingMode, q.WeeklyResetAt, st.CostUsd, st.TotalTokens, st.RequestCount, firstWk, nowMs, nowMs)
	}
	usage.ApplyPostAnchorSpend(&b, st.CostUsd, st.TotalTokens, st.RequestCount, cCost)
	b.Live = q.WeeklyLive
	sum.Buckets = append(sum.Buckets, b)
	sum.PredictedWeeklyUsd = b.PredictedTotalUsd
	sum.RemainingWeeklyUsd = b.RemainingUsd
	sum.PredictionSource = b.Source
	sum.PredictionConfidence = b.Confidence
	sum.TotalCleanDeltaFrac = b.TotalCleanDeltaFrac
	sum.CalibratedCycleCount = b.CalibratedCycleCount
	sum.BudgetScopeLabel = i18n.T("codex.usageBudgetScope7d")
	sum.CalibrationNote = usage.FormatBucketCalibrationNote(b)
	if b.Source == "calibrated" && (histTrunc || cUnp > 0) {
		sum.SyncHint = i18n.T("codex.usageUnattributedHint")
	}
	sum.SyncedOtherCostUsd = b.SyncedOtherCostUsd
	sum.SyncedDeviceCount = b.SyncedDeviceCount
	sum.EstimatedGapCostUsd = b.EstimatedGapCostUsd
	sum.EstimatedTotalCostUsd = b.EstimatedTotalCostUsd
	if sum.EstimatedTotalCostUsd > 0 && b.EstimatedGapCostUsd > 0 {
		sum.GapRatioPct = math.Round((b.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
	}
	sum.HasRemoteGap = b.HasRemoteGap || b.EstimatedGapCostUsd > 0
}

func (e *Engine) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
