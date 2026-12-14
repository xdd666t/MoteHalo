package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

const (
	PlatformID           = "antigravity"
	agBrandSVGPath       = "M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"
	agRequiredScope      = "https://www.googleapis.com/auth/aicode"
	agWinCredTarget      = "gemini:antigravity"
	agWinCredUser        = "antigravity"
	agFallbackFileName   = "jetski-standalone-oauth-token"
	agCLISessionFileName = "antigravity-oauth-token"
	agAuthSyncSecretKey  = `secret://{"extensionId":"google.google-antigravity","key":"antigravity.authSync"}`
	agDesktopForceEnv    = "AGY_CLI_FORCE_FILE_TOKEN_STORAGE"
	agCLIForceProfileEnv = "AGY_FORCE_PROFILE_TOKEN"
)

// Payload 是 Antigravity 账号私有公开元数据（存 ai_accounts.payload_json，零凭据）。
type Payload struct {
	ProjectID      string `json:"projectId,omitempty"`
	IsGCPTos       bool   `json:"isGcpTos,omitempty"`
	TokenExpirySec int64  `json:"tokenExpirySec,omitempty"`
	OAuthScope     string `json:"oauthScope,omitempty"`
	PendingOAuth   bool   `json:"pendingOAuth,omitempty"`
	QuotaErrorCode int    `json:"quotaErrorCode,omitempty"`
	ErrorReason    string `json:"errorReason,omitempty"`
	ValidationURL  string `json:"validationUrl,omitempty"`
	AgyError       string `json:"agyError,omitempty"`
}

// Credentials 是 Antigravity 加密凭据载荷。
type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	IDToken      string `json:"idToken,omitempty"`
}

type QuotaBucket struct {
	Key               string                   `json:"key"`
	Group             string                   `json:"group"`
	Period            string                   `json:"period"` // 5h | weekly
	Label             string                   `json:"label"`
	Percentage        int                      `json:"percentage"`
	RemainingFraction *float64                 `json:"remainingFraction,omitempty"`
	RemotePercentage  *int                     `json:"remotePercentage,omitempty"`
	RemoteFraction    *float64                 `json:"remoteFraction,omitempty"`
	ResetAt           int64                    `json:"resetAt,omitempty"`
	ResetRaw          string                   `json:"resetRaw,omitempty"`
	Exhausted         bool                     `json:"exhausted,omitempty"`
	Live              *spi.LiveQuotaWindowMeta `json:"live,omitempty"`
}

type ModelQuota struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Percentage  int    `json:"percentage"`
	ResetAt     int64  `json:"resetAt,omitempty"`
	ResetRaw    string `json:"resetRaw,omitempty"`
}

type Credit struct {
	CreditType string `json:"creditType"`
	Amount     string `json:"amount"`
	MinUsage   string `json:"minUsage,omitempty"`
}

type Quota struct {
	SubscriptionTier string        `json:"subscriptionTier,omitempty"`
	TierID           string        `json:"tierId,omitempty"`
	ProjectID        string        `json:"projectId,omitempty"`
	IsGCPTos         bool          `json:"isGcpTos,omitempty"`
	IsForbidden      bool          `json:"isForbidden,omitempty"`
	Stale            bool          `json:"stale,omitempty"`
	Buckets          []QuotaBucket `json:"buckets,omitempty"`
	Models           []ModelQuota  `json:"models,omitempty"`
	Credits          []Credit      `json:"credits,omitempty"`
	UpdatedAt        int64         `json:"updatedAt"`
}

const MinSmartRefreshCooldownSec = 180

type SmartRefreshSettings struct {
	Enabled                bool    `json:"enabled"`
	Profile                string  `json:"profile"` // balanced | sensitive | conservative | custom
	MinCooldownSeconds     int     `json:"minCooldownSeconds"`
	MaxHourlyRefreshes     int     `json:"maxHourlyRefreshes"`
	UltraLite5hDropPct     float64 `json:"ultraLite5hDropPct"`
	UltraLiteWeeklyDropPct float64 `json:"ultraLiteWeeklyDropPct"`
	Ultra5hDropPct         float64 `json:"ultra5hDropPct"`
	UltraWeeklyDropPct     float64 `json:"ultraWeeklyDropPct"`
	Pro5hDropPct           float64 `json:"pro5hDropPct"`
	ProWeeklyDropPct       float64 `json:"proWeeklyDropPct"`
	Free5hDropPct          float64 `json:"free5hDropPct"`
	FreeWeeklyDropPct      float64 `json:"freeWeeklyDropPct"`
	LowQuotaAccelerate     bool    `json:"lowQuotaAccelerate"`
}

func PresetSmartRefreshSettings(profile string) SmartRefreshSettings {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "sensitive":
		return SmartRefreshSettings{
			Enabled: true, Profile: "sensitive", MinCooldownSeconds: 180, MaxHourlyRefreshes: 10,
			UltraLite5hDropPct: 10, UltraLiteWeeklyDropPct: 3, Ultra5hDropPct: 6, UltraWeeklyDropPct: 2,
			Pro5hDropPct: 15, ProWeeklyDropPct: 5, Free5hDropPct: 20, FreeWeeklyDropPct: 8,
			LowQuotaAccelerate: true,
		}
	case "conservative":
		return SmartRefreshSettings{
			Enabled: true, Profile: "conservative", MinCooldownSeconds: 600, MaxHourlyRefreshes: 4,
			UltraLite5hDropPct: 25, UltraLiteWeeklyDropPct: 8, Ultra5hDropPct: 15, UltraWeeklyDropPct: 5,
			Pro5hDropPct: 30, ProWeeklyDropPct: 12, Free5hDropPct: 35, FreeWeeklyDropPct: 15,
			LowQuotaAccelerate: false,
		}
	default:
		return SmartRefreshSettings{
			Enabled: true, Profile: "balanced", MinCooldownSeconds: 300, MaxHourlyRefreshes: 6,
			UltraLite5hDropPct: 15, UltraLiteWeeklyDropPct: 5, Ultra5hDropPct: 10, UltraWeeklyDropPct: 3,
			Pro5hDropPct: 20, ProWeeklyDropPct: 8, Free5hDropPct: 25, FreeWeeklyDropPct: 10,
			LowQuotaAccelerate: true,
		}
	}
}

func TierSmartRefreshThresholds(cfg SmartRefreshSettings, tier string) (float64, float64) {
	switch normalizeSubscriptionTier(tier) {
	case "ULTRA LITE":
		return cfg.UltraLite5hDropPct, cfg.UltraLiteWeeklyDropPct
	case "ULTRA":
		return cfg.Ultra5hDropPct, cfg.UltraWeeklyDropPct
	case "PRO":
		return cfg.Pro5hDropPct, cfg.ProWeeklyDropPct
	default:
		return cfg.Free5hDropPct, cfg.FreeWeeklyDropPct
	}
}

type Settings struct {
	SmartRefresh          SmartRefreshSettings `json:"smartRefresh"`
	BackgroundPoolRefresh bool                 `json:"backgroundPoolRefresh"`
	SyncIDE               bool                 `json:"syncIde"`
	SyncCLI               bool                 `json:"syncCli"`
}

// AgyCLIInstallStatus 描述本机官方 agy CLI 探测与一键安装进度。
type AgyCLIInstallStatus struct {
	Supported          bool   `json:"supported"`
	MinimumVersion     string `json:"minimumVersion"`
	Ready              bool   `json:"ready"`
	State              string `json:"state"` // ready | missing | outdated | probe_failed
	ResolvedPath       string `json:"resolvedPath,omitempty"`
	ConfiguredPath     string `json:"configuredPath,omitempty"`
	UsesConfiguredPath bool   `json:"usesConfiguredPath"`
	DefaultInstallPath string `json:"defaultInstallPath,omitempty"`
	InstallCommand     string `json:"installCommand"`
	GuideURL           string `json:"guideUrl"`
	InstalledVersion   string `json:"installedVersion,omitempty"`
	TargetVersion      string `json:"targetVersion,omitempty"`
	JobID              string `json:"jobId,omitempty"`
	Phase              string `json:"phase"`
	ReceivedBytes      int64  `json:"receivedBytes"`
	TotalBytes         int64  `json:"totalBytes,omitempty"`
	Error              string `json:"error,omitempty"`
	ErrorDetail        string `json:"errorDetail,omitempty"`
}

func DefaultSettings() Settings {
	return Settings{
		SmartRefresh:          PresetSmartRefreshSettings("conservative"),
		BackgroundPoolRefresh: false,
		SyncIDE:               true,
		SyncCLI:               true,
	}
}

func NormalizeSettings(in Settings) Settings {
	sr := &in.SmartRefresh
	prof := strings.ToLower(strings.TrimSpace(sr.Profile))
	if prof != "balanced" && prof != "sensitive" && prof != "conservative" && prof != "custom" {
		prof = "conservative"
	}
	sr.Profile = prof
	if prof != "custom" {
		enabled := sr.Enabled
		*sr = PresetSmartRefreshSettings(prof)
		sr.Enabled = enabled
	} else {
		if sr.MinCooldownSeconds < MinSmartRefreshCooldownSec {
			sr.MinCooldownSeconds = MinSmartRefreshCooldownSec
		} else if sr.MinCooldownSeconds > 3600 {
			sr.MinCooldownSeconds = 3600
		}
		if sr.MaxHourlyRefreshes < 1 {
			sr.MaxHourlyRefreshes = 6
		} else if sr.MaxHourlyRefreshes > 20 {
			sr.MaxHourlyRefreshes = 20
		}
		clampPct := func(v *float64, fallback, minV, maxV float64) {
			if *v <= 0 {
				*v = fallback
			}
			if *v < minV {
				*v = minV
			} else if *v > maxV {
				*v = maxV
			}
		}
		clampPct(&sr.UltraLite5hDropPct, 15, 1, 60)
		clampPct(&sr.UltraLiteWeeklyDropPct, 5, 0.5, 30)
		clampPct(&sr.Ultra5hDropPct, 10, 1, 60)
		clampPct(&sr.UltraWeeklyDropPct, 3, 0.5, 30)
		clampPct(&sr.Pro5hDropPct, 20, 2, 60)
		clampPct(&sr.ProWeeklyDropPct, 8, 1, 40)
		clampPct(&sr.Free5hDropPct, 25, 3, 80)
		clampPct(&sr.FreeWeeklyDropPct, 10, 1, 50)
	}
	return in
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:              PlatformID,
		DisplayName:     "Antigravity",
		ShortName:       "AG",
		MicroCode:       "AG",
		BrandColorLight: "#2563EB",
		BrandColorDark:  "#60A5FA",
		BrandSoftBg:     "rgba(37, 99, 235, 0.12)",
		GlyphKind:       "antigravity",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: agBrandSVGPath, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        "Google Antigravity 三端同步、官方 agy CLI 查额、智能刷新与用量分析",
		Order:           20,
		DefaultPinned:   true,
		SupportsOAuth:         true,
		SupportsUsage:         true,
		SupportsLive:          true,
		SupportsMulti:         true,
		SupportsWakeup:        false,
		SupportsTaskResume:    false,
		AutoSwitchUnsupported:     true,
		DefaultPollingOffInHybrid: true,
		DefaultStrategyMode:       "local_first",
		LegacyPollingOptInKey:     "backgroundPoolRefresh",
		QuotaStrategySettingKeys: []string{"smartRefresh"},
		PathKeys: []spi.PathKeySpec{
			{Key: "antigravity", Label: "Antigravity Desktop 路径"},
			{Key: "antigravity_ide", Label: "Antigravity IDE 路径"},
			{Key: "antigravity_cli", Label: "Antigravity CLI (agy) 路径"},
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

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	return pl
}

func decodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func isClaudeAGBucket(b QuotaBucket) bool {
	if bucketPoolKey(b.Group, b.Key) == "claude" {
		return true
	}
	return strings.Contains(strings.ToLower(b.Label), "claude")
}

// primaryEffectiveBuckets 过滤出用于状态栏、账号摘要与推荐评分的主额度桶：
// 只要存在非 Claude 桶（如 Gemini），即忽略 Claude 池，避免极小的 Claude 配额拉低整体显示与推荐；
// 仅当账号不存在任何非 Claude 桶时才回退至全量桶。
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
			if pct < min5h {
				min5h = pct
			}
		} else if eb.Period == "weekly" {
			hasWk = true
			if pct < minWk {
				minWk = pct
			}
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
	rawTier := "FREE"
	if q != nil {
		if norm := normalizeSubscriptionTier(spi.NonEmptyOr(q.SubscriptionTier, q.TierID)); norm != "" {
			rawTier = norm
		}
	}
	planLabel := formatAntigravityDisplayTier(rawTier)

	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       planLabel,
		TierKey:         spi.NormalizeTierKey(rawTier),
		Health:          "healthy",
		Score:           50,
		PrimaryMetric:   "--",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, acc.DisplayName, rawTier, planLabel, pl.ProjectID, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
		CanRefresh:      !pl.PendingOAuth,
		CanSwitch:       !pl.PendingOAuth && !strings.EqualFold(pl.ErrorReason, "INVALID_GRANT") && !strings.EqualFold(pl.ErrorReason, "ACCOUNT_DISABLED"),
		EligibleForAuto: !pl.PendingOAuth && !acc.RequiresReauth && acc.QuotaError == "" && (q == nil || !q.IsForbidden) && acc.Status != "disabled" && acc.Status != "banned",
	}

	if pl.ErrorReason == "ACCOUNT_DISABLED" || acc.Status == "disabled" || acc.Status == "banned" {
		proj.Health = "abnormal"
		proj.StatusWarning = spi.NonEmptyOr(acc.QuotaError, "账号已被停用")
		proj.Score = -100
	} else if acc.RequiresReauth || pl.PendingOAuth || (q != nil && q.IsForbidden) {
		proj.Health = "abnormal"
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, spi.NonEmptyOr(acc.QuotaError, "需要重新授权或验证"))
		proj.Score = -100
	} else if acc.QuotaError != "" {
		proj.Health = "abnormal"
		proj.StatusWarning = acc.QuotaError
		proj.Score = -100
	}

	if q != nil && len(q.Buckets) > 0 {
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
					Key: eb.Bucket.Key, Label: eb.Bucket.Label, Percentage: eb.Percentage, ValueText: fmt.Sprintf("%d%%", eb.Percentage), ResetAtMs: eb.Bucket.ResetAt, Tone: toneForPct(eb.Percentage), Live: eb.Bucket.Live,
				})
			}
		}
		if minAll >= 0 {
			proj.RemainingPct = hostenv.IntPtr(minAll)
			if has5h && hasWk {
				proj.PrimaryMetric = fmt.Sprintf("%d%%/%d%%", min5h, minWk)
				proj.Score = float64(min5h)*0.6 + float64(minWk)*0.4
				proj.RecommendReason = fmt.Sprintf("5h %d%% · 7d %d%%", min5h, minWk)
				proj.SecondaryScore = float64(minWk)
			} else {
				proj.PrimaryMetric = fmt.Sprintf("%d%%", minAll)
				proj.Score = float64(minAll)
				proj.RecommendReason = fmt.Sprintf("剩余 %d%%", minAll)
				proj.SecondaryScore = float64(minAll)
			}
		}
		for _, eb := range effList {
			b := eb.Bucket
			if b.ResetAt > nowMs && (proj.ResetAtMs == 0 || b.ResetAt < proj.ResetAtMs) {
				proj.ResetAtMs = b.ResetAt
				proj.ResetHint = hostenv.FormatShortResetDuration(b.ResetAt - nowMs)
			}
		}
		if proj.ResetAtMs == 0 {
			for _, b := range q.Buckets {
				if b.ResetAt > nowMs && (proj.ResetAtMs == 0 || b.ResetAt < proj.ResetAtMs) {
					proj.ResetAtMs = b.ResetAt
					proj.ResetHint = hostenv.FormatShortResetDuration(b.ResetAt - nowMs)
				}
			}
		}
	}
	return proj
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
