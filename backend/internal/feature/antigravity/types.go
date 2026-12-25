package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/agcli"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	PlatformID                 = proto.PlatformID
	MinSmartRefreshCooldownSec = proto.MinSmartRefreshCooldownSec
	agBrandSVGPath             = "M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"
	agRequiredScope            = "https://www.googleapis.com/auth/aicode"
	agWinCredTarget            = "gemini:antigravity"
	agWinCredUser              = "antigravity"
	agFallbackFileName         = proto.FallbackFileName
	agCLISessionFileName       = proto.CLISessionFileName
	agAuthSyncSecretKey        = `secret://{"extensionId":"google.google-antigravity","key":"antigravity.authSync"}`
	agDesktopForceEnv          = proto.DesktopForceEnv
	agCLIForceProfileEnv       = proto.CLIForceProfileEnv
)

// Public Facade type aliases re-exported from proto/agcli.
type (
	Payload              = proto.Payload
	Credentials          = proto.Credentials
	QuotaBucket          = proto.QuotaBucket
	ModelQuota           = proto.ModelQuota
	Credit               = proto.Credit
	Quota                = proto.Quota
	SmartRefreshSettings = proto.SmartRefreshSettings
	Settings             = proto.Settings
	AgyCLIInstallStatus  = proto.AgyCLIInstallStatus
	effectiveAGBucket    = proto.EffectiveBucket
)

var (
	PresetSmartRefreshSettings            = proto.PresetSmartRefreshSettings
	TierSmartRefreshThresholds            = proto.TierSmartRefreshThresholds
	DefaultSettings                       = proto.DefaultSettings
	NormalizeSettings                     = proto.NormalizeSettings
	decodePayload                         = proto.DecodePayload
	decodeQuota                           = proto.DecodeQuota
	normalizeSubscriptionTier             = proto.NormalizeSubscriptionTier
	computeEffectiveAntigravityBuckets    = proto.ComputeEffectiveBuckets
	formatGoogleValidationURL             = proto.FormatGoogleValidationURL
	agExtractRefreshTokenFromUnifiedOAuth = proto.ExtractRefreshTokenFromUnifiedOAuth
	agExtractUserStatusEmail              = proto.ExtractUserStatusEmail
	agCreateOAuthInfo                     = proto.CreateOAuthInfo
	agCreateUnifiedTopicEntry             = proto.CreateUnifiedTopicEntry
	agCreateMinimalUserStatusPayload      = proto.CreateMinimalUserStatusPayload
	agCreateStringValuePayload            = proto.CreateStringValuePayload
	agRemoveUnifiedTopicEntry             = proto.RemoveUnifiedTopicEntry
	installRootsForOS                     = proto.InstallRootsForOS
	extractSafeLoopbackDebugArgs          = proto.ExtractSafeLoopbackDebugArgs
	splitCmdlineArgs                      = proto.SplitCmdlineArgs
	extractJWTEmailClaim                  = proto.ExtractJWTEmailClaim
	isAntigravityPermanentAuthError       = proto.IsPermanentAuthError
	parseAgyCLIUsageOutput                = agcli.ParseUsageOutput
	parseAGACPSessionNewOutput            = agcli.ParseACPSessionNewOutput
	verifyAgyCLIProfileIdentity           = agcli.VerifyProfileIdentity
	sanitizeAgyDiagnosticText             = agcli.SanitizeDiagnosticText
)

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:                        PlatformID,
		DisplayName:               "Antigravity",
		ShortName:                 "AG",
		MicroCode:                 "AG",
		BrandColorLight:           "#2563EB",
		BrandColorDark:            "#60A5FA",
		BrandSoftBg:               "rgba(37, 99, 235, 0.12)",
		GlyphKind:                 "antigravity",
		GlyphLayers:               []contract.GlyphLayerSpec{{Path: agBrandSVGPath, Opacity: 1.0}},
		GlyphScale:                2.15,
		Subtitle:                  i18n.T("antigravity.manifestDescription"),
		Order:                     20,
		DefaultPinned:             true,
		SupportsOAuth:             true,
		SupportsUsage:             true,
		SupportsLive:              true,
		SupportsMulti:             true,
		SupportsWakeup:            false,
		SupportsTaskResume:        false,
		AutoSwitchUnsupported:     true,
		DefaultPollingOffInHybrid: true,
		DefaultStrategyMode:       "local_first",
		LegacyPollingOptInKey:     "backgroundPoolRefresh",
		QuotaStrategySettingKeys:  []string{"smartRefresh"},
		PathKeys: []spi.PathKeySpec{
			{Key: "antigravity", Label: i18n.T("antigravity.pathDesktop")},
			{Key: "antigravity_ide", Label: i18n.T("antigravity.pathIDE")},
			{Key: "antigravity_cli", Label: i18n.T("antigravity.pathCLI")},
		},
	}
}

func (p *Plugin) DefaultPlatformSettings() json.RawMessage {
	return hostenv.MustMarshalJSON(DefaultSettings())
}

func (p *Plugin) NormalizePlatformSettings(raw json.RawMessage) json.RawMessage {
	cfg := DefaultSettings()
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	return hostenv.MustMarshalJSON(NormalizeSettings(cfg))
}

func (p *Plugin) loadSettings(ctx context.Context) Settings {
	cfg := DefaultSettings()
	if p.svc.Store != nil {
		if raw := p.svc.Store.GetPlatformSettings(ctx); len(raw) > 0 {
			_ = json.Unmarshal(raw, &cfg)
		}
		if entry, ok := p.svc.Store.GetGlobalSettings(ctx).PlatformStrategies[PlatformID]; ok && len(entry.PluginSettings) > 0 {
			_ = json.Unmarshal(entry.PluginSettings, &cfg)
		}
	}
	return NormalizeSettings(cfg)
}

func isClaudeAGBucket(b QuotaBucket) bool {
	if proto.BucketPoolKey(b.Group, b.Key) == "claude" {
		return true
	}
	return strings.Contains(strings.ToLower(b.Label), "claude")
}

func primaryEffectiveBuckets(eff []effectiveAGBucket) []effectiveAGBucket {
	nonClaude := make([]effectiveAGBucket, 0, len(eff))
	for _, eb := range eff {
		if !isClaudeAGBucket(eb.Bucket) {
			nonClaude = append(nonClaude, eb)
		}
	}
	if len(nonClaude) > 0 {
		return nonClaude
	}
	return eff
}

func effectiveBuckets(q *Quota, nowMs int64) (min5h int, has5h bool, minWk int, hasWk bool, minAll int, eff []effectiveAGBucket) {
	min5h, minWk, minAll = 100, 100, -1
	eff = primaryEffectiveBuckets(computeEffectiveAntigravityBuckets(q, nowMs, false))
	for _, eb := range eff {
		pct := eb.Percentage
		if minAll < 0 || pct < minAll {
			minAll = pct
		}
		if eb.Period == "5h" {
			has5h = true
			min5h = min(min5h, pct)
		} else if eb.Period == "weekly" {
			hasWk = true
			minWk = min(minWk, pct)
		}
	}
	return
}

func formatAntigravityDisplayTier(raw string) string {
	switch normalizeSubscriptionTier(raw) {
	case "ULTRA LITE":
		return "ULTRA 5X"
	case "ULTRA":
		return "ULTRA 20X"
	case "":
		return "FREE"
	default:
		return normalizeSubscriptionTier(raw)
	}
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, acc.ID))
	subtitle := ""
	if acc.DisplayName != "" && !strings.EqualFold(acc.DisplayName, title) {
		subtitle = acc.DisplayName
	}
	rawTier := resolveAccountRawTier(q)
	planLabel := formatAntigravityDisplayTier(rawTier)

	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title, Subtitle: subtitle,
		PlanLabel: planLabel, TierKey: spi.NormalizeTierKey(rawTier), Health: "healthy", Score: 50, PrimaryMetric: "--",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, acc.DisplayName, rawTier, planLabel, pl.ProjectID, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
		CanRefresh:      !pl.PendingOAuth,
		CanSwitch:       !pl.PendingOAuth && !strings.EqualFold(pl.ErrorReason, "INVALID_GRANT") && !strings.EqualFold(pl.ErrorReason, "ACCOUNT_DISABLED"),
		EligibleForAuto: !pl.PendingOAuth && !acc.RequiresReauth && acc.QuotaError == "" && (q == nil || !q.IsForbidden) && acc.Status != "disabled" && acc.Status != "banned",
	}
	applyAccountHealthWarning(&proj, acc, pl, q)
	if q != nil && len(q.Buckets) > 0 {
		applyAccountBucketProjection(&proj, q, nowMs)
	}
	return proj
}

func resolveAccountRawTier(q *Quota) string {
	if q != nil {
		if norm := normalizeSubscriptionTier(spi.NonEmptyOr(q.SubscriptionTier, q.TierID)); norm != "" {
			return norm
		}
	}
	return "FREE"
}

func applyAccountHealthWarning(proj *spi.AccountProjection, acc spi.StoredAccount, pl Payload, q *Quota) {
	switch {
	case pl.ErrorReason == "ACCOUNT_DISABLED" || acc.Status == "disabled" || acc.Status == "banned":
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.QuotaError, i18n.T("antigravity.statusDisabled"))
	case acc.RequiresReauth || pl.PendingOAuth || (q != nil && q.IsForbidden):
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, spi.NonEmptyOr(acc.QuotaError, i18n.T("antigravity.statusNeedsReauth")))
	case acc.QuotaError != "":
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = acc.QuotaError
	}
}

func applyAccountBucketProjection(proj *spi.AccountProjection, q *Quota, nowMs int64) {
	min5h, has5h, minWk, hasWk, minAll, effList := effectiveBuckets(q, nowMs)
	if has5h {
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "5h", Label: "5h", Percentage: min5h, ValueText: fmt.Sprintf("%d%%", min5h), Tone: toneForPct(min5h),
		})
	}
	if hasWk {
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "7d", Label: "7d", Percentage: minWk, ValueText: fmt.Sprintf("%d%%", minWk), Tone: toneForPct(minWk),
		})
	}
	if !has5h && !hasWk {
		for i := 0; i < len(effList) && i < 2; i++ {
			eb := effList[i]
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: eb.Bucket.Key, Label: eb.Bucket.Label, Percentage: eb.Percentage,
				ValueText: fmt.Sprintf("%d%%", eb.Percentage), ResetAtMs: effectiveBucketResetAt(eb.Bucket, nowMs), Tone: toneForPct(eb.Percentage), Live: eb.Bucket.Live,
			})
		}
	}
	if minAll >= 0 {
		proj.RemainingPct = hostenv.IntPtr(minAll)
		if has5h && hasWk {
			proj.PrimaryMetric = fmt.Sprintf("%d%%/%d%%", min5h, minWk)
			if minWk <= 0 {
				proj.Score = 0
			} else {
				proj.Score = float64(min5h)*0.6 + float64(minWk)*0.4
			}
			proj.RecommendReason = fmt.Sprintf("5h %d%% · 7d %d%%", min5h, minWk)
			proj.SecondaryScore = float64(minWk)
		} else {
			proj.PrimaryMetric = fmt.Sprintf("%d%%", minAll)
			proj.Score = float64(minAll)
			proj.RecommendReason = i18n.T("antigravity.remainingPct", minAll)
			proj.SecondaryScore = float64(minAll)
		}
	}
	applyEarliestResetHint(proj, effList, q.Buckets, nowMs)
}

func effectiveBucketResetAt(b QuotaBucket, nowMs int64) int64 {
	if b.Live != nil {
		if b.Live.EstimatedResetAtMs > nowMs {
			return b.Live.EstimatedResetAtMs
		}
		if b.Live.ResetUnstarted {
			return 0
		}
	}
	return b.ResetAt
}

func applyEarliestResetHint(proj *spi.AccountProjection, effList []effectiveAGBucket, allBuckets []QuotaBucket, nowMs int64) {
	for _, eb := range effList {
		rst := effectiveBucketResetAt(eb.Bucket, nowMs)
		if rst > nowMs && (proj.ResetAtMs == 0 || rst < proj.ResetAtMs) {
			proj.ResetAtMs = rst
			proj.ResetHint = hostenv.FormatShortResetDuration(rst - nowMs)
		}
	}
	if proj.ResetAtMs != 0 {
		return
	}
	for _, b := range allBuckets {
		rst := effectiveBucketResetAt(b, nowMs)
		if rst > nowMs && (proj.ResetAtMs == 0 || rst < proj.ResetAtMs) {
			proj.ResetAtMs = rst
			proj.ResetHint = hostenv.FormatShortResetDuration(rst - nowMs)
		}
	}
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func toneForPct(pct int) string {
	switch {
	case pct < 15:
		return "danger"
	case pct < 35:
		return "warning"
	default:
		return "success"
	}
}
