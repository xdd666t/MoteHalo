package workbuddy

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/workbuddy/codec"
	"motehalo/backend/internal/feature/workbuddy/session"
)

const (
	PlatformID      = codec.PlatformID
	PartitionCN     = codec.PartitionCN
	PartitionGlobal = codec.PartitionGlobal
	wbBrandSVG      = "M18.821 0H5.179A5.18 5.18 0 0 0 0 5.179v13.642A5.18 5.18 0 0 0 5.179 24h13.642A5.18 5.18 0 0 0 24 18.821V5.179A5.18 5.18 0 0 0 18.821 0zM18.777 1.647c.28-.02.536.114.972.51 1.018.926 2.437 2.828 3.318 4.452l.34.631.482.24.11.06v3.638a5.206 5.206 0 00-5.32-1.23c-.491.166-1.021.471-2.08 1.082l-6.09 3.516c-1.057.61-1.586.916-1.975 1.259a5.208 5.208 0 00-1.493 5.572c.165.49.471 1.02 1.082 2.08l.315.543h-3.26c-.685 0-1.34-.135-1.939-.377-.169-.956-.009-1.789.469-2.335.158-.18.164-.189.13-.493a11.846 11.846 0 01-.057-1.711l.02-.444-.667-1.18C2.1 15.622 1.445 14.078 1.192 12.9c-.133-.647-.125-.934.04-1.146.1-.128.427-.261.822-.334.994-.175 3.162-.017 5.575.41l.25.043.551-.487c.915-.81 1.522-1.264 2.641-1.962 1.167-.73 2.484-1.331 3.967-1.807l.476-.152.261-.688c.937-2.471 1.896-4.293 2.58-4.9.235-.21.25-.22.422-.23zM12.139 18.2a1.203 1.203 0 011.642.44l1.296 2.243a1.204 1.204 0 01-2.083 1.203l-1.296-2.243a1.203 1.203 0 01.44-1.644zM18.629 14.452a1.203 1.203 0 011.642.44l1.295 2.244a1.203 1.203 0 11-2.083 1.203l-1.295-2.243a1.203 1.203 0 01.44-1.644z"
	wbAuthFile      = codec.AuthFile
	wbAIAuthFile    = codec.AIAuthFile
	wbAIBaseURL     = codec.AIBaseURL
	wbAIDomain      = codec.AIDomain
	maxLogDays      = 30

	wbPkgProMon          = codec.PkgProMon
	wbPkgActivity        = codec.PkgActivity
	wbKeyTimeout         = codec.KeyTimeout
	wbKeyTTL             = codec.KeyTTL
	wbKeyRetryCooldown   = codec.KeyRetryCooldown
	wbBindingMissingExit = codec.BindingMissingExit
	wbOfficialKeyScript  = codec.OfficialKeyScript
)

type (
	CheckinInfo           = codec.CheckinInfo
	Payload               = codec.Payload
	Credentials           = codec.Credentials
	CreditPackage         = codec.CreditPackage
	CreditGroup           = codec.CreditGroup
	Quota                 = codec.Quota
	wbOfficialKey         = codec.OfficialKey
	wbKeyState            = codec.KeyState
	SessionTransferReport = session.SessionTransferReport
	wbUsageScanner        = session.UsageScanner
	AlertConfig           = codec.AlertConfig
	AutoCheckinConfig     = codec.AutoCheckinConfig
	Settings              = codec.Settings
)

var (
	decodePayload                      = codec.DecodePayload
	wbKeyMismatchMsg                   = codec.KeyMismatchMsg
	wbCryptoInvalidMsg                 = codec.CryptoInvalidMsg
	decodeQuota                        = codec.DecodeQuota
	DefaultSettings                    = codec.DefaultSettings
	NormalizeSettings                  = codec.NormalizeSettings
	NormalizePartition                 = codec.NormalizePartition
	specForPartition                   = codec.SpecForPartition
	parseWBTokenExpiryMs               = codec.ParseTokenExpiryMs
	wbPaidPackageCodes                 = codec.PaidPackageCodes
	wbFreePackageCodes                 = codec.FreePackageCodes
	mergeWBResourceV59                 = codec.MergeResourceV59
	wrapWBEnterpriseUsage              = codec.WrapEnterpriseUsage
	buildWorkBuddyQuota                = codec.BuildWorkBuddyQuota
	newWBOfficialKey                   = codec.NewOfficialKey
	decodeStrictBase64                 = codec.DecodeStrictBase64
	containsWBEncryptedWrapper         = codec.ContainsEncryptedWrapper
	decodeWBSessionWithKey             = codec.DecodeSessionWithKey
	encodeWBSessionWithKey             = codec.EncodeSessionWithKey
	officialWorkBuddyNodeExecutableFor = codec.OfficialNodeExecutableFor
	readLegacyStateDB                  = codec.ReadLegacyStateDB
	extractWBJSONAccessToken           = codec.ExtractJSONAccessToken
	extractWBTokenParts                = codec.ExtractTokenParts
	buildWBClientSession               = codec.BuildClientSession
	classifyQuotaRefreshError          = codec.ClassifyQuotaRefreshError
	isWBQuotaUnauthorizedError         = codec.IsQuotaUnauthorizedError
	isWBQuotaRateLimitedError          = codec.IsQuotaRateLimitedError
	isWBTransientBillingError          = codec.IsTransientBillingError
	findWorkBuddyMacApp                = session.FindMacApp
	TransferLocalSessions              = session.TransferLocalSessions
	relocateUIDScopedWorkspacePath     = session.RelocateUIDScopedWorkspacePath
	newWBUsageScanner                  = session.NewUsageScanner
	instanceAuthFilePathFor            = codec.InstanceAuthFilePathFor
	logoutMarkerPath                   = codec.LogoutMarkerPath
)

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID: PlatformID, DisplayName: "WorkBuddy", ShortName: "WB", MicroCode: "WB",
		BrandColorLight: "#D97706", BrandColorDark: "#FBBF24",
		BrandSoftBg: "rgba(217, 119, 6, 0.12)",
		GlyphKind:   "workbuddy",
		GlyphLayers: []contract.GlyphLayerSpec{{Path: wbBrandSVG, Opacity: 1.0}},
		GlyphScale:  1.98,
		Subtitle:    i18n.T("workbuddy.manifestDescription"),
		Order:       30, DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: true, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		DefaultCurrency: "CNY",
		Partitions: []spi.PathKeySpec{
			{Key: PartitionCN, Label: i18n.T("workbuddy.partitionCN")},
			{Key: PartitionGlobal, Label: i18n.T("workbuddy.partitionGlobal")},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: "workbuddy", Label: i18n.T("workbuddy.pathCN")},
			{Key: "workbuddy_ai", Label: i18n.T("workbuddy.pathGlobal")},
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
	}
	return NormalizeSettings(cfg)
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UID)))
	subtitle := acc.Identity
	if pl.EnterpriseName != "" {
		subtitle = pl.EnterpriseName + " · " + subtitle
	}
	plan := "FREE"
	if q != nil && q.PlanBadge != "" && q.PlanBadge != "UNKNOWN" {
		plan = q.PlanBadge
	} else if q != nil && q.PlanLabel != "" {
		plan = q.PlanLabel
	}

	isCN := specForPartition(pl.Partition).IsCN
	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, PartitionKey: pl.Partition, Title: title, Subtitle: subtitle,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan), Health: "healthy", Score: 50,
		PrimaryMetric: "--", CanRefresh: true, CanSwitch: !acc.RequiresReauth, CanCheckin: isCN,
		EligibleForAuto: !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, pl.Nickname, pl.UID, pl.EnterpriseName, pl.Partition, plan, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
	}
	if isCN && pl.Checkin != nil {
		proj.CheckedInToday = pl.Checkin.CheckedInToday
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("workbuddy.reloginHint"))
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}

	if q != nil {
		if q.Unlimited {
			proj.PrimaryMetric = i18n.T("workbuddy.unlimited")
			proj.RemainingPct = hostenv.IntPtr(100)
			proj.Score = 100
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "credits", Label: i18n.T("workbuddy.labelCredits"), Percentage: 100, ValueText: i18n.T("workbuddy.unlimited"), Tone: "success"})
		} else if q.HasTotalLeft || len(q.Groups) > 0 {
			proj.PrimaryMetric = hostenv.FormatCompactCredits(q.TotalLeft)
			var totCap float64
			for _, g := range q.Groups {
				totCap += g.Total
			}
			pct := 100
			if totCap > 0 {
				pct = hostenv.ClampQuotaInt(int(math.Round(q.TotalLeft / totCap * 100)))
			} else if q.TotalLeft <= 0 {
				pct = 0
			}
			proj.RemainingPct = hostenv.IntPtr(pct)
			proj.Score = math.Min(100, q.TotalLeft/10.0)
			tone := "success"
			if q.TotalLeft < 50 {
				tone = "danger"
			} else if q.TotalLeft < 200 {
				tone = "warning"
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "credits", Label: i18n.T("workbuddy.labelCredits"), Percentage: pct, ValueText: proj.PrimaryMetric, Tone: tone,
			})
			if q.Expiring24h > 0 {
				proj.ExpiringSoon = true
				proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
					Key: "expiring", Label: i18n.T("workbuddy.labelExpiring24h"), Percentage: 20, ValueText: hostenv.FormatCompactCredits(q.Expiring24h), Tone: "warning",
				})
			}
		}
		if q.NextExpiryAt > nowMs {
			proj.ResetAtMs = q.NextExpiryAt
			proj.ExpiresAtMs = q.NextExpiryAt
			proj.ResetHint = i18n.T("workbuddy.expiresPrefix") + hostenv.FormatShortResetDuration(q.NextExpiryAt-nowMs)
		}
		if !q.DosageNormal && q.DosageMessage != "" && proj.StatusWarning == "" {
			proj.StatusWarning = q.DosageMessage
		}
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
	var totalLeft, expiring float64
	checkedIn := 0
	for _, a := range accs {
		if pl := decodePayload(a); pl.Checkin != nil && pl.Checkin.CheckedInToday {
			checkedIn++
		}
		if q := decodeQuota(a); q != nil {
			totalLeft += q.TotalLeft
			expiring += q.Expiring24h
		}
	}
	sum.CheckedIn = checkedIn
	if totalLeft > 0 {
		sum.ExtraBadge = i18n.T("workbuddy.totalLeftBadge", hostenv.FormatCompactCredits(totalLeft))
		if expiring > 0 {
			sum.ExtraBadgeHint = i18n.T("workbuddy.expiring24hHint", hostenv.FormatCompactCredits(expiring))
			sum.ExtraBadgeTone = "warning"
		}
	}
	return sum
}

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	if force {
		return true
	}
	return !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned"
}
