package zcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

type Plugin struct {
	svc             spi.RuntimeServices
	ZCodeBaseURL    string
	ZaiChatBaseURL  string
	ZaiAPIBaseURL   string
	BigModelBaseURL string
	BigModelOpenURL string

	oauthMu sync.Mutex
	pending *pendingOAuth
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.OAuthCapable           = (*Plugin)(nil)
	_ spi.InstanceCapable        = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TransferCapable        = (*Plugin)(nil)
	_ spi.CockpitImportCapable   = (*Plugin)(nil)
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.SettingsCapable        = (*Plugin)(nil)
	_ spi.CustomRPCCapable       = (*Plugin)(nil)
	_ spi.RefreshFilterCapable   = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		ZCodeBaseURL:    defaultZCodeBaseURL,
		ZaiChatBaseURL:  defaultZaiChatBaseURL,
		ZaiAPIBaseURL:   defaultZaiAPIBaseURL,
		BigModelBaseURL: defaultBigModelBaseURL,
		BigModelOpenURL: defaultBigModelOpenBaseURL,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"zcode."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "zcode.importTokens", ReqTS: "{ text: string; partitionKey?: string }", RespTS: "{ added: number; updated: number }"},
			{Method: "zcode.addApiKey", ReqTS: "{ apiKey: string; provider?: string; label?: string }", RespTS: "{ accountId: string }"},
		},
		FrontendPkg:      "feature/zcode-ui",
		TraceConstPrefix: "ZCODE",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("zcode.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text         string `json:"text"`
			PartitionKey string `json:"partitionKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text, in.PartitionKey)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
	reg.Register("zcode.addApiKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			APIKey   string `json:"apiKey"`
			Provider string `json:"provider"`
			Label    string `json:"label"`
		}](raw)
		if err != nil {
			return nil, err
		}
		accID, err := p.AddAPIKey(ctx, in.APIKey, in.Provider, in.Label)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]string{"accountId": accID}, nil
	})
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:              PlatformID,
		DisplayName:     "ZCode",
		ShortName:       "ZCode",
		MicroCode:       "ZC",
		BrandColorLight: "#4F46E5",
		BrandColorDark:  "#818CF8",
		BrandSoftBg:     "rgba(79, 70, 229, 0.12)",
		GlyphKind:       "zcode",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: zcodeBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        "智谱 ZCode (BigModel 国内 / Z.ai 国际) AES-256-GCM 凭据加密、OAuth/API Key 双模与隔离多开",
		Order:           105,
		DefaultPinned:   false,
		SupportsOAuth:   true,
		SupportsMulti:   true,
		DefaultCurrency: "CNY",
		Partitions: []spi.PathKeySpec{
			{Key: PartitionBigModel, Label: "BigModel（智谱国内）"},
			{Key: PartitionZai, Label: "Z.ai（国际版）"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: PlatformID, Label: "ZCode 客户端路径"},
		},
	}
}

func (p *Plugin) zcodeBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.ZCodeBaseURL), defaultZCodeBaseURL), "/")
}

func (p *Plugin) zaiChatBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.ZaiChatBaseURL), defaultZaiChatBaseURL), "/")
}

func (p *Plugin) zaiAPIBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.ZaiAPIBaseURL), defaultZaiAPIBaseURL), "/")
}

func (p *Plugin) bigModelBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.BigModelBaseURL), defaultBigModelBaseURL), "/")
}

func (p *Plugin) bigModelOpenBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.BigModelOpenURL), defaultBigModelOpenBaseURL), "/")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:   hostenv.FirstString(m, "accessToken", "access_token"),
		RefreshToken:  hostenv.FirstString(m, "refreshToken", "refresh_token"),
		ZCodeJWTToken: hostenv.FirstString(m, "zcodeJwtToken", "zcode_jwt_token"),
		APIKey:        hostenv.FirstString(m, "apiKey", "api_key"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.ZCodeJWTToken != "" {
		m["zcodeJwtToken"] = c.ZCodeJWTToken
	}
	if c.APIKey != "" {
		m["apiKey"] = c.APIKey
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier, label := derivePlanTier(pl, q)
	title := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(acc.DisplayName, acc.Identity)))
	subtitle := pl.Email
	if subtitle == title {
		subtitle = providerDisplayName(pl.Provider)
	}
	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		PartitionKey:    pl.Provider,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       label,
		TierKey:         spi.NormalizeTierKey(tier),
		Health:          "healthy",
		Score:           50,
		PrimaryMetric:   "--",
		CanRefresh:      pl.AuthMode != AuthModeAPIKey,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		EligibleForAuto: pl.AuthMode != AuthModeAPIKey && !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.ID, acc.Identity, acc.DisplayName, pl.Email, pl.DisplayName, pl.UserID,
			pl.Provider, providerDisplayName(pl.Provider), pl.AuthMode, pl.PlanType, label, strings.Join(acc.Tags, " "), acc.Notes,
		}, " ")),
	}
	if pl.AuthMode == AuthModeAPIKey {
		proj.PrimaryMetric = "API Key"
		proj.Score = 60
		return proj
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "ZCode 登录态已过期，请重新授权")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q == nil || !q.HasUsage {
		return proj
	}
	rem := hostenv.ClampQuotaInt(q.RemainingPercent)
	proj.RemainingPct = hostenv.IntPtr(rem)
	proj.Score = float64(rem)
	proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
	var resetHint string
	if q.ResetAt > 0 && q.ResetAt*1000 > nowMs {
		proj.ResetAtMs = q.ResetAt * 1000
		resetHint = hostenv.FormatShortResetDuration(proj.ResetAtMs - nowMs)
		proj.ResetHint = resetHint
	}
	tone := "success"
	if rem < 15 {
		tone = "danger"
	} else if rem < 35 {
		tone = "warning"
	}
	proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
		Key: "balance", Label: providerDisplayName(pl.Provider), Percentage: rem, ValueText: fmt.Sprintf("%d%%", rem),
		ResetAtMs: proj.ResetAtMs, ResetHint: resetHint, Tone: tone,
	})
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func (p *Plugin) DefaultPlatformSettings() json.RawMessage {
	return hostenv.MustMarshalJSON(DefaultSettingsVal())
}

func (p *Plugin) NormalizePlatformSettings(raw json.RawMessage) json.RawMessage {
	return hostenv.MustMarshalJSON(decodeSettings(raw))
}

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey {
		return false
	}
	if !force && acc.RequiresReauth {
		return false
	}
	return true
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host == nil {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	if runtime.GOOS != "windows" {
		if found := hostenv.FindDesktopApp(
			p.svc.Host.HomeDir(),
			p.svc.Host.IsolatedHost(),
			[]string{"ZCode.app"},
			[]string{"zcode"},
			[]string{"/usr/bin/zcode", "/usr/local/bin/zcode", "/opt/ZCode/zcode"},
		); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	var cands []string
	{
		local := p.svc.Host.LocalAppDir()
		cands = append(cands,
			filepath.Join(local, "Programs", "ZCode", "ZCode.exe"),
			filepath.Join(local, "ZCode", "ZCode.exe"),
		)
		if !p.svc.Host.IsolatedHost() {
			for _, envKey := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)"} {
				if pf := os.Getenv(envKey); pf != "" {
					cands = append(cands, filepath.Join(pf, "ZCode", "ZCode.exe"))
				}
			}
		}
	}
	for _, c := range cands {
		if hostenv.FileExistsRegular(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, zcodeProcessNames(), []string{"ZCode.app/"}, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath == "" {
		return errors.New("未检测到本机 ZCode 可执行程序，请在设置中指定路径")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}
