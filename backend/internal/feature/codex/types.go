package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/degrade"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/reset"
	"motehalo/backend/internal/feature/codex/rollout"
	"motehalo/backend/internal/feature/codex/telemetry"
	"motehalo/backend/internal/feature/codex/wakeup"
)

const (
	PlatformID                      = proto.PlatformID
	codexBrandSVGPath               = "M8.086.457a6.105 6.105 0 013.046-.415c1.333.153 2.521.72 3.564 1.7a.117.117 0 00.107.029c1.408-.346 2.762-.224 4.061.366l.063.03.154.076c1.357.703 2.33 1.77 2.918 3.198.278.679.418 1.388.421 2.126a5.655 5.655 0 01-.18 1.631.167.167 0 00.04.155 5.982 5.982 0 011.578 2.891c.385 1.901-.01 3.615-1.183 5.14l-.182.22a6.063 6.063 0 01-2.934 1.851.162.162 0 00-.108.102c-.255.736-.511 1.364-.987 1.992-1.199 1.582-2.962 2.462-4.948 2.451-1.583-.008-2.986-.587-4.21-1.736a.145.145 0 00-.14-.032c-.518.167-1.04.191-1.604.185a5.924 5.924 0 01-2.595-.622 6.058 6.058 0 01-2.146-1.781c-.203-.269-.404-.522-.551-.821a7.74 7.74 0 01-.495-1.283 6.11 6.11 0 01-.017-3.064.166.166 0 00.008-.074.115.115 0 00-.037-.064 5.958 5.958 0 01-1.38-2.202 5.196 5.196 0 01-.333-1.589 6.915 6.915 0 01.188-2.132c.45-1.484 1.309-2.648 2.577-3.493.282-.188.55-.334.802-.438.286-.12.573-.22.861-.304a.129.129 0 00.087-.087A6.016 6.016 0 015.635 2.31C6.315 1.464 7.132.846 8.086.457zm-.804 7.85a.848.848 0 00-1.473.842l1.694 2.965-1.688 2.848a.849.849 0 001.46.864l1.94-3.272a.849.849 0 00.007-.854l-1.94-3.393zm5.446 6.24a.849.849 0 000 1.695h4.848a.849.849 0 000-1.696h-4.848z"
	codexDeviceLimitMsg             = proto.DeviceLimitMsg
	codexAccountCheckTTL            = proto.AccountCheckTTL
	MinCodexSmartRefreshCooldownSec = proto.MinCodexSmartRefreshCooldownSec
	WakeupEngineCLI                 = proto.WakeupEngineCLI
	DefaultWakeupPrompt             = proto.DefaultWakeupPrompt
	DefaultWakeupModel              = proto.DefaultWakeupModel
	DefaultWakeupReasoningEffort    = proto.DefaultWakeupReasoningEffort
	DegradeTransportCLI             = degrade.DegradeTransportCLI
	DefaultDegradeBenchmarkID       = degrade.DefaultDegradeBenchmarkID
	DefaultDegradeModel             = degrade.DefaultDegradeModel
	DefaultDegradeEffort            = degrade.DefaultDegradeEffort
	DegradeStatusRunning            = degrade.DegradeStatusRunning
	DegradeStatusCancelling         = degrade.DegradeStatusCancelling
	DegradeStatusCompleted          = degrade.DegradeStatusCompleted
	DegradeStatusCancelled          = degrade.DegradeStatusCancelled
	DegradeStatusInterrupted        = degrade.DegradeStatusInterrupted
	DegradeItemQueued               = degrade.DegradeItemQueued
	DegradeItemRunning              = degrade.DegradeItemRunning
	DegradeItemCompleted            = degrade.DegradeItemCompleted
	DegradeItemFailed               = degrade.DegradeItemFailed
	DegradeItemCancelled            = degrade.DegradeItemCancelled
	DegradeItemInterrupted          = degrade.DegradeItemInterrupted
)

// Public Facade 类型别名：保持 codex 对外 API 与子包单一真相源零漂移。
type (
	Payload                   = proto.Payload
	Credentials               = proto.Credentials
	Quota                     = proto.Quota
	AutoSwitchConfig          = proto.AutoSwitchConfig
	CodexSmartRefreshSettings = proto.CodexSmartRefreshSettings
	Settings                  = proto.Settings
	APIKeyInput               = proto.APIKeyInput
	Identity                  = proto.Identity
	ResetCreditTime           = proto.ResetCreditTime
	CodexCLIStatus            = proto.CodexCLIStatus
	CodexModelOption          = proto.CodexModelOption
	CodexModelCatalog         = proto.CodexModelCatalog
	AppServerSession          = appserver.Session
	AppServerSessionFactory   = appserver.SessionFactory
	AppServerLaunchConfig     = appserver.LaunchConfig
	AppServerCommandRunner    = appserver.CommandRunnerFunc
	WakeupAccountsInput       = wakeup.WakeupAccountsInput
	WakeupAccountResult       = wakeup.WakeupAccountResult
	WakeupAccountsResult      = wakeup.WakeupAccountsResult
	DegradeStartInput         = degrade.DegradeStartInput
	DegradeTokenUsage         = degrade.DegradeTokenUsage
	DegradeQuotaSnapshot      = degrade.DegradeQuotaSnapshot
	DegradeItem               = degrade.DegradeItem
	DegradeBatch              = degrade.DegradeBatch
	DegradeArtifact           = degrade.DegradeArtifact
	DegradeBatchSummary       = degrade.DegradeBatchSummary
	DegradeHistoryPage        = degrade.DegradeHistoryPage
	DegradeRetentionSettings  = degrade.DegradeRetentionSettings
	TaskResumeRunnerFunc      = rollout.TaskResumeRunnerFunc
	ResetCreditResult         = reset.ResetCreditResult
)

var (
	DefaultSettings   = proto.DefaultSettings
	NormalizeSettings = proto.NormalizeSettings
	ExtractIdentity   = proto.ExtractIdentity
)

// 避免 *degrade.Engine / *telemetry.Engine / *reset.Engine 在 Plugin 中同名冲突：通过嵌入包装结构体精确提升方法。
type embeddedTelemetry struct{ *telemetry.Engine }
type embeddedReset struct{ *reset.Engine }

func (p *Plugin) telemetryEngine() *telemetry.Engine { return p.embeddedTelemetry.Engine }
func (p *Plugin) telemetrySet(e *telemetry.Engine)   { p.embeddedTelemetry.Engine = e }
func (p *Plugin) resetEngine() *reset.Engine         { return p.embeddedReset.Engine }
func (p *Plugin) resetSet(e *reset.Engine)           { p.embeddedReset.Engine = e }

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:                       PlatformID,
		DisplayName:              "Codex",
		ShortName:                "Codex",
		MicroCode:                "CX",
		BrandColorLight:          "#10A37F",
		BrandColorDark:           "#34D399",
		BrandSoftBg:              "rgba(16, 163, 127, 0.12)",
		GlyphKind:                "codex",
		GlyphLayers:              []contract.GlyphLayerSpec{{Path: codexBrandSVGPath, Opacity: 1.0}},
		GlyphScale:               2.15,
		Subtitle:                 "OpenAI Codex CLI & Desktop 账号、配额、WSL 同步与多开隔离",
		Order:                    10,
		DefaultPinned:            true,
		SupportsOAuth:            true,
		SupportsUsage:            true,
		SupportsLive:             true,
		SupportsWakeup:           true,
		SupportsMulti:            true,
		SupportsTaskResume:       true,
		SupportsTokenKeepalive:   true,
		QuotaStrategySettingKeys: []string{"refreshPlanFilter", "smartRefresh"},
		PathKeys: []spi.PathKeySpec{
			{Key: "codex", Label: "Codex Desktop / CLI 路径"},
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

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := proto.DecodePayload(acc)
	proj := buildBaseProjection(acc, pl)
	if pl.AuthMode == "apikey" {
		proj.PrimaryMetric = "API Key"
		proj.SecondaryMetric = spi.NonEmptyOr(pl.APIModel, pl.APIKeyMasked)
		proj.Score, proj.SecondaryScore = 75, 75
		proj.RecommendReason = "API Key 备用直连"
		proj.QuotaChips = []spi.QuotaChip{{Key: "api", Label: "API", Percentage: -1, ValueText: "Key", Tone: "neutral"}}
		return proj
	}
	applyHealthToProjection(&proj, acc, pl)
	applyQuotaToProjection(&proj, proto.DecodeQuota(acc), nowMs)
	if expMs := proto.ParseSubscriptionUntilMs(pl.SubscriptionActiveUntil); expMs > 0 {
		proj.ExpiresAtMs = expMs
		if expMs > nowMs && expMs-nowMs <= 3*24*3600*1000 {
			proj.ExpiringSoon = true
		}
	}
	return proj
}

func buildBaseProjection(acc spi.StoredAccount, pl Payload) spi.AccountProjection {
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, acc.ID))
	subtitle := strings.TrimSpace(pl.AccountName)
	if subtitle == "" && acc.DisplayName != "" && !strings.EqualFold(acc.DisplayName, title) {
		subtitle = acc.DisplayName
	}
	plan := strings.ToUpper(spi.NonEmptyOr(pl.PlanType, "FREE"))
	if pl.AuthMode == "apikey" {
		plan = "API_KEY"
	}
	effReauth, effRevoked, _ := proto.EffectiveAuthIssue(acc, pl)
	authBlocked := effReauth || effRevoked
	return spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title, Subtitle: subtitle,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan), Health: "healthy", Score: 50, PrimaryMetric: "--",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, acc.DisplayName, pl.AccountName, pl.PlanType, pl.APIModel, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
		CanRefresh:      pl.AuthMode != "apikey" && !pl.DeviceRestricted,
		CanSwitch:       !pl.DeviceRestricted && !authBlocked,
		EligibleForAuto: pl.AuthMode != "apikey" && !pl.DeviceRestricted && !authBlocked && acc.Status != "disabled" && acc.Status != "banned",
	}
}

func applyHealthToProjection(proj *spi.AccountProjection, acc spi.StoredAccount, pl Payload) {
	if pl.DeviceRestricted {
		proj.Health = "abnormal"
		proj.StatusWarning = spi.NonEmptyOr(pl.DeviceRestrictedReason, codexDeviceLimitMsg)
		proj.Score = -100
		return
	}
	if reauth, revoked, reason := proto.EffectiveAuthIssue(acc, pl); reauth || revoked {
		proj.Health = "abnormal"
		proj.StatusWarning = reason
		proj.Score = -100
		return
	}
	if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
}

func applyQuotaToProjection(proj *spi.AccountProjection, q *Quota, nowMs int64) {
	hasH, hPct, hasW, wPct := proto.EffectiveQuota(q, nowMs)
	if !hasH && !hasW {
		return
	}
	hLabel := proto.HourlyWindowShortLabel(q)
	wLabel := proto.WeeklyWindowShortLabel(q)
	minPct := 100
	if hasH {
		minPct = hPct
		hint := ""
		if q.HourlyResetAt > nowMs {
			hint = hostenv.FormatShortResetDuration(q.HourlyResetAt - nowMs)
			proj.ResetAtMs, proj.ResetHint = q.HourlyResetAt, hint
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: hLabel, Label: hLabel, Percentage: hPct, ValueText: fmt.Sprintf("%d%%", hPct),
			ResetAtMs: q.HourlyResetAt, ResetHint: hint, Tone: toneForPct(hPct), Live: q.HourlyLive,
		})
	}
	if hasW {
		if !hasH || wPct < minPct {
			minPct = wPct
		}
		hint := ""
		if q.WeeklyResetAt > nowMs {
			hint = hostenv.FormatShortResetDuration(q.WeeklyResetAt - nowMs)
			if proj.ResetAtMs == 0 {
				proj.ResetAtMs, proj.ResetHint = q.WeeklyResetAt, hint
			}
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: wLabel, Label: wLabel, Percentage: wPct, ValueText: fmt.Sprintf("%d%%", wPct),
			ResetAtMs: q.WeeklyResetAt, ResetHint: hint, Tone: toneForPct(wPct), Live: q.WeeklyLive,
		})
	}
	proj.RemainingPct = hostenv.IntPtr(minPct)
	switch {
	case hasH && hasW:
		proj.PrimaryMetric = fmt.Sprintf("%d%%/%d%%", hPct, wPct)
		proj.Score = float64(hPct)*0.65 + float64(wPct)*0.35
		proj.SecondaryScore = float64(wPct)
		proj.RecommendReason = fmt.Sprintf("%s %d%% · %s %d%%", hLabel, hPct, wLabel, wPct)
	case hasH:
		proj.PrimaryMetric = fmt.Sprintf("%s %d%%", hLabel, hPct)
		proj.Score, proj.SecondaryScore = float64(hPct), float64(hPct)
		proj.RecommendReason = fmt.Sprintf("%s %d%%", hLabel, hPct)
	case hasW:
		proj.PrimaryMetric = fmt.Sprintf("%s %d%%", wLabel, wPct)
		proj.Score, proj.SecondaryScore = float64(wPct), float64(wPct)
		proj.RecommendReason = fmt.Sprintf("%s %d%%", wLabel, wPct)
	}
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
	if p.revProxy != nil {
		if poolProj, ok := p.revProxy.ProjectActivePoolSummary(accs, nowMs); ok {
			sum.ActiveAccount = &poolProj
		}
	}
	return sum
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
