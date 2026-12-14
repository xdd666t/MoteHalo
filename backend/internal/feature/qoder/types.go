package qoder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

const (
	PlatformID    = "qoder"
	ChannelCN     = "qoder_cn"
	ChannelGlobal = "qoder"

	qoderCNWebsite           = "https://qoder.cn"
	qoderGlobalWebsite       = "https://qoder.com"
	qoderCNOpenAPI           = "https://openapi.qoder.com.cn"
	qoderGlobalOpenAPI       = "https://openapi.qoder.sh"
	qoderCNClientID          = "732aef47-9cf2-46a2-95fe-4cebb5d0d1fa"
	qoderIDERedirectURI      = "qoder-ide://aicoding.aicoding-agent/login-success"
	qoderDesktopRedirectURI  = "qoder://aicoding.aicoding-agent/login-success"
	qoderPlatformMismatchErr = "QODER_PLATFORM_MISMATCH"

	qoderBrandSVGLayer1 = "M23.376 14.458v-4.056c0-2.304-1.003-4.154-2.748-5.075L11.612.574l-.046.086-.045.086c1.68.886 2.644 2.673 2.644 4.902v4.056a7.928 7.928 0 01-.014.454l-.005.061c-.005.081-.01.164-.018.245a4.897 4.897 0 01-.011.1l-.01.076c-.008.068-.015.135-.025.203l-.018.113-.01.058a9.99 9.99 0 01-.098.513l-.007.03a7.209 7.209 0 01-.074.294l-.024.086c-.027.099-.056.197-.087.296l-.027.085a9.592 9.592 0 01-.111.323l-.033.085-.018.046c-.032.082-.064.166-.098.248-.019.048-.04.096-.061.145l-.007.017a6 6 0 01-.084.187c-.024.056-.05.11-.077.165-.03.061-.058.122-.089.182a9.423 9.423 0 01-.176.332c-.03.056-.062.111-.094.167-.031.053-.062.108-.095.16-.033.055-.066.11-.101.164-.033.053-.065.104-.1.155-.034.055-.07.107-.111.169l-.099.144a15.193 15.193 0 01-.34.457c-.04.05-.08.102-.121.151l-.107.128-.007.008a6.987 6.987 0 01-.262.298l-.149.16-.116.12a9.562 9.562 0 01-.204.198l-.03.03-.072.069a9.05 9.05 0 01-.263.235l-.025.022-.029.026-.042.035a11.7 11.7 0 01-.22.18l-.07.055-.018.013a8.904 8.904 0 01-.194.146c-.029.02-.057.042-.086.063a7.7 7.7 0 01-.22.152l-.057.04a8.865 8.865 0 01-.293.185l-.062.037a10.424 10.424 0 01-.307.173l-.037.02-.196.103-.108.052-.012.006a6.196 6.196 0 01-.315.143c-.065.028-.13.054-.196.08l-.035.014-.086.034c-.07.026-.143.05-.215.075l-.039.014-.064.023a8.056 8.056 0 01-.323.097l-.63.173a7.285 7.285 0 01-.33.08l-.07.015c-.053.012-.104.023-.157.032l-.065.011-.085.015a2.332 2.332 0 01-.194.027l-.085.01a4.715 4.715 0 01-.16.018l-.034.003a4.861 4.861 0 01-.246.016h-.033a2.714 2.714 0 01-.155.005h-.106a3.384 3.384 0 01-.225-.007H4.86l-.15-.012-.066-.006a5.586 5.586 0 01-.187-.02l-.04-.005a5.14 5.14 0 01-.219-.035l-.054-.01a6.943 6.943 0 01-.347-.082l-.03-.008-.038-.01a5.034 5.034 0 01-.269-.086l-.063-.023a4.216 4.216 0 01-.188-.073l-.071-.031-.016-.007a4.959 4.959 0 01-.16-.074l-.026-.013a.164.164 0 00-.014-.007l-.671-.351.486.486h.016l8.995 4.742.093.048.03.014.02.01c.056.026.111.052.169.076l.016.008.073.032.195.076.022.008a.718.718 0 01.03.012l.014.004a4.693 4.693 0 00.323.1l.027.007c.073.02.147.038.22.055l.018.004.027.006.066.013.088.016c.075.014.15.026.226.038l.042.004c.064.009.128.016.193.022l.126.012.06.003.05.002.098.005c.046.002.094.002.14.003h.12c.05 0 .1-.002.161-.005h.033l.07-.004a6.17 6.17 0 00.184-.014l.033-.003a.753.753 0 00.058-.005l.108-.012.081-.01.08-.01.129-.021.082-.014.071-.012c.054-.01.107-.021.16-.033l.066-.013.059-.013c.096-.022.192-.046.287-.073l.63-.172a7.354 7.354 0 00.397-.122l.04-.015c.075-.025.149-.051.222-.078.032-.011.062-.024.093-.037l.03-.012c.067-.027.135-.054.2-.082l.128-.056.195-.09.021-.01.102-.05c.068-.034.135-.069.202-.105l.037-.02.073-.038c.08-.044.16-.092.24-.139l.026-.015a8.086 8.086 0 00.322-.2l.065-.045 1.98.902a1.748 1.748 0 002.472-1.59v-7.33l.004.004z"
	qoderBrandSVGLayer2 = "M11.617.576a3.904 3.904 0 00-.093-.047c-.016-.009-.033-.016-.05-.024a5.854 5.854 0 00-.166-.077l-.09-.04a4.094 4.094 0 00-.194-.074c-.017-.006-.035-.015-.053-.02l-.013-.005a5.18 5.18 0 00-.277-.088l-.07-.019a4.034 4.034 0 00-.219-.053c-.015-.003-.03-.008-.044-.012L10.253.1l-.057-.011a5.177 5.177 0 00-.225-.036L9.928.047a5.972 5.972 0 00-.191-.022L9.669.02a1.33 1.33 0 00-.058-.005L9.515.009a4.058 4.058 0 00-.111-.005C9.354 0 9.304 0 9.254 0h-.109c-.052 0-.106.004-.16.004L8.884.01A5.32 5.32 0 008.7.022l-.083.006h-.008c-.05.005-.1.013-.15.019l-.12.014c-.056.008-.112.018-.169.028-.037.006-.074.011-.11.018a7.054 7.054 0 00-.572.133l-.63.172c-.111.031-.22.064-.33.1-.037.011-.072.025-.108.037a12.91 12.91 0 00-.345.126c-.067.027-.133.054-.2.083l-.128.055a11.916 11.916 0 00-.318.15 7.376 7.376 0 00-.311.163c-.082.045-.16.092-.24.14a9.424 9.424 0 00-.35.218l-.016.01-.06.04a9.242 9.242 0 00-.51.37 12.54 12.54 0 00-.315.254l-.043.034-.01.007-.045.041c-.09.078-.18.158-.268.24l-.106.101c-.07.067-.139.135-.207.204l-.056.054-.063.067-.153.164-.12.133-.148.17c-.024.03-.049.057-.073.086l-.043.053a5.96 5.96 0 00-.123.155l-.118.151c-.04.053-.08.106-.118.16l-.075.101-.038.056-.107.155-.11.164a9.91 9.91 0 00-.168.265c-.012.02-.023.043-.037.063a12.43 12.43 0 00-.192.335l-.09.168c-.019.034-.04.07-.057.105-.011.022-.02.043-.032.065l-.092.188-.08.167a19.15 19.15 0 00-.083.192c-.017.038-.035.076-.05.115-.008.016-.014.034-.021.051-.035.083-.067.167-.1.253l-.051.134c-.04.11-.077.22-.113.33l-.02.057c0 .002 0 .005-.002.007l-.008.026c-.032.1-.06.2-.09.301l-.023.089c-.027.1-.052.2-.075.301l-.007.03a7.63 7.63 0 00-.057.267l-.008.048c-.015.074-.026.148-.038.223L.082 8.4c-.011.078-.02.156-.029.234-.006.051-.013.103-.017.154a6.57 6.57 0 00-.02.26c-.003.044-.007.086-.009.13-.004.128-.007.257-.007.386v4.056c0 1.478.42 2.741 1.138 3.692A4.75 4.75 0 002.73 18.67l9.015 4.753c-1.656-.874-2.728-2.685-2.73-5.051v-4.056c0-.13.004-.26.01-.39.002-.043.006-.085.01-.128.005-.088.01-.174.019-.261l.017-.155c.01-.077.018-.155.029-.234l.026-.164c.013-.074.025-.15.039-.223.02-.105.04-.21.064-.313l.008-.031c.023-.1.048-.201.075-.301l.023-.088c.028-.1.058-.202.09-.302l.008-.025.021-.063c.036-.11.073-.22.113-.33l.052-.134c.031-.085.065-.169.1-.253.022-.056.047-.111.07-.166a13.856 13.856 0 01.164-.358c.03-.063.06-.126.092-.188l.088-.172a9.22 9.22 0 01.187-.338l.096-.164c.034-.057.069-.112.104-.168l.1-.159a10.49 10.49 0 01.567-.786l.123-.155.116-.139c.05-.057.098-.115.148-.171a14.092 14.092 0 01.272-.297 9.706 9.706 0 01.432-.425c.088-.083.177-.163.268-.241l.054-.048a10.08 10.08 0 01.553-.435l.092-.068c.075-.053.15-.105.226-.156.019-.013.038-.028.06-.04a9.18 9.18 0 01.362-.227c.08-.047.16-.094.241-.139l.11-.058a7.643 7.643 0 01.521-.256l.126-.056a7.509 7.509 0 01.546-.208l.107-.037c.11-.036.22-.069.33-.1l.63-.172c.095-.026.191-.05.287-.072l.097-.02c.062-.014.125-.029.187-.04l.114-.018c.055-.01.11-.02.166-.028.04-.006.08-.01.12-.014.053-.007.105-.014.157-.019l.083-.006c.061-.005.123-.01.184-.013.034-.003.067-.003.101-.004l.16-.006h.11a3.187 3.187 0 01.261.008l.153.01.067.007c.064.006.128.013.192.022l.043.005a5.232 5.232 0 01.281.047l.141.03c.073.016.146.035.218.053l.07.019c.094.026.187.055.278.087l.067.025a4.326 4.326 0 01.449.19l.143.072L11.617.576z"
)

var allQoderChannels = []string{ChannelCN, ChannelGlobal}

func NormalizeChannel(ch string) string {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case ChannelGlobal, "global", "intl", "international":
		return ChannelGlobal
	default:
		return ChannelCN
	}
}

type channelSpec struct {
	Channel        string
	DisplayName    string
	Website        string
	OpenAPIBase    string
	DesktopDir     string
	IDEDataDir     string
	CLIDir         string
	Marker         string
	IDELoginSource string
	SupportsIDE      bool
	WindowsExes      []string
	MacAppFilters    []string
	SafeStorageHints []string
	IsCN             bool
}

func specForChannel(ch string) channelSpec {
	if NormalizeChannel(ch) == ChannelCN {
		return channelSpec{
			Channel: ChannelCN, DisplayName: "Qoder CN", Website: qoderCNWebsite,
			OpenAPIBase: qoderCNOpenAPI, DesktopDir: "com.qodercn.app.stable",
			IDEDataDir: "QoderCN", CLIDir: ".qoder-cn", Marker: "qoder_cn", IDELoginSource: "qodercn", SupportsIDE: true,
			WindowsExes:      []string{"Qoder CN.exe", "QoderCN.exe", "Qoder CN IDE.exe"},
			MacAppFilters:    []string{"Qoder CN.app/", "QoderCN.app/", "Qoder CN IDE.app/"},
			SafeStorageHints: []string{"QoderCN", "Qoder CN"},
			IsCN:             true,
		}
	}
	return channelSpec{
		Channel: ChannelGlobal, DisplayName: "Qoder", Website: qoderGlobalWebsite,
		OpenAPIBase: qoderGlobalOpenAPI, DesktopDir: "com.qoder.app.stable",
		IDEDataDir: "Qoder", CLIDir: ".qoder", Marker: "qoder", IDELoginSource: "qoder", SupportsIDE: true,
		WindowsExes:      []string{"Qoder.exe", "Qoder Work.exe"},
		MacAppFilters:    []string{"Qoder.app/", "Qoder Work.app/"},
		SafeStorageHints: []string{"Qoder", "Qoder Work"},
		IsCN:             false,
	}
}

func normalizeQoderLoginMarker(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "qoder_cn", "qodercn", "dedicated_qodercn":
		return ChannelCN
	case "qoder":
		return ChannelGlobal
	default:
		return ""
	}
}

func validateChannelMarker(info, plan map[string]any, expectedChannel string) error {
	expected := NormalizeChannel(expectedChannel)
	mInfo := normalizeQoderLoginMarker(hostenv.FirstString(info, "login_source"))
	mPlan := normalizeQoderLoginMarker(hostenv.FirstString(plan, "login_source"))
	if mInfo != "" && mPlan != "" && mInfo != mPlan {
		return errors.New(qoderPlatformMismatchErr)
	}
	marker := spi.NonEmptyOr(mInfo, mPlan)
	if marker == "" {
		return nil
	}
	if marker != expected {
		return errors.New(qoderPlatformMismatchErr)
	}
	return nil
}

func detectChannelFromMaps(hint string, info, plan map[string]any) string {
	mInfo := normalizeQoderLoginMarker(hostenv.FirstString(info, "login_source"))
	mPlan := normalizeQoderLoginMarker(hostenv.FirstString(plan, "login_source"))
	if marker := spi.NonEmptyOr(mInfo, mPlan); marker != "" {
		return marker
	}
	return NormalizeChannel(hint)
}

func buildSignInURL(ch, nonce, challenge string) string {
	spec := specForChannel(ch)
	if spec.IsCN {
		cb, _ := url.Parse(spec.Website + "/device/selectAccounts")
		q := cb.Query()
		q.Set("nonce", nonce)
		q.Set("challenge", challenge)
		q.Set("challenge_method", "S256")
		q.Set("client_id", qoderCNClientID)
		cb.RawQuery = q.Encode()

		u, _ := url.Parse(spec.Website + "/users/sign-in")
		sq := u.Query()
		sq.Set("biz_variant", "qoder")
		sq.Set("oauth_callback", cb.String())
		u.RawQuery = sq.Encode()
		return u.String()
	}
	u, _ := url.Parse(spec.Website + "/device/selectAccounts")
	q := u.Query()
	q.Set("nonce", nonce)
	q.Set("challenge", challenge)
	q.Set("challenge_method", "S256")
	q.Set("redirect_uri", qoderIDERedirectURI)
	u.RawQuery = q.Encode()
	return u.String()
}

type QuotaBucket struct {
	Used       float64 `json:"used"`
	Total      float64 `json:"total"`
	Remaining  float64 `json:"remaining"`
	Percentage int     `json:"percentage"`
	Present    bool    `json:"present"`
}

type Quota struct {
	PlanTag                 string      `json:"planTag"`
	UserType                string      `json:"userType,omitempty"`
	IsPersonalVersion       bool        `json:"isPersonalVersion,omitempty"`
	IsEnterpriseManaged     bool        `json:"isEnterpriseManaged,omitempty"`
	UserQuota               QuotaBucket `json:"userQuota"`
	AddOnQuota              QuotaBucket `json:"addOnQuota"`
	SharedCreditPackageUsed float64     `json:"sharedCreditPackageUsed,omitempty"`
	TotalUsagePercent       int         `json:"totalUsagePercent"`
	RemainingPercent        int         `json:"remainingPercent"`
	HasUsage                bool        `json:"hasUsage"`
	ExpiresAt               int64       `json:"expiresAt,omitempty"`
	DetailURL               string      `json:"detailUrl,omitempty"`
	UpgradeURL              string      `json:"upgradeUrl,omitempty"`
	AddCreditsURL           string      `json:"addCreditsUrl,omitempty"`
	UpdatedAt               int64       `json:"updatedAt"`
}

type CheckinInfo struct {
	CheckedInToday bool    `json:"checkedInToday"`
	Active         bool    `json:"active"`
	Amount         float64 `json:"amount,omitempty"`
	ValidityDays   int64   `json:"validityDays,omitempty"`
	CampaignKey    string  `json:"campaignKey,omitempty"`
	NextRefreshAt  int64   `json:"nextRefreshAt,omitempty"`
	LastCheckinAt  int64   `json:"lastCheckinAt,omitempty"`
	LastMessage    string  `json:"lastMessage,omitempty"`
}

type Payload struct {
	UserID              string       `json:"userId,omitempty"`
	DisplayName         string       `json:"displayName,omitempty"`
	Channel             string       `json:"channel"`
	PlanType            string       `json:"planType,omitempty"`
	VerifiedOpenAPIHost string       `json:"verifiedOpenApiHost,omitempty"`
	ExpiresAt           int64        `json:"expiresAt,omitempty"`
	StatusReason        string       `json:"statusReason,omitempty"`
	Checkin             *CheckinInfo `json:"checkin,omitempty"`
}

func classifyQoderUserStatus(userStatus map[string]any) (banned bool, reason string) {
	if userStatus == nil {
		return false, ""
	}
	if authSt, ok := hostenv.JSONInt64Field(userStatus, "authStatus", "auth_status"); ok {
		switch authSt {
		case 3:
			return true, "Qoder 账号已被封禁或停用 (authStatus=3)"
		case 6:
			return true, "Qoder 账号处于风控受限状态 (authStatus=6)"
		case 7:
			return true, "Qoder 账号已被注销或冻结 (authStatus=7)"
		}
	}
	if wlSt, ok := hostenv.JSONInt64Field(userStatus, "whitelistStatus", "whitelist_status"); ok {
		switch wlSt {
		case 5:
			return true, "Qoder 账号未在白名单或权限被撤销 (whitelistStatus=5)"
		case 6:
			return true, "Qoder 账号白名单权限受限 (whitelistStatus=6)"
		case 7:
			return true, "Qoder 账号白名单已失效 (whitelistStatus=7)"
		}
	}
	return false, ""
}

type Credentials struct {
	AccessToken    string         `json:"accessToken,omitempty"`
	RefreshToken   string         `json:"refreshToken,omitempty"`
	UserInfoRaw    map[string]any `json:"userInfoRaw,omitempty"`
	UserPlanRaw    map[string]any `json:"userPlanRaw,omitempty"`
	CreditUsageRaw map[string]any `json:"creditUsageRaw,omitempty"`
}

type AutoCheckinConfig struct {
	Enabled   bool   `json:"enabled"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type Settings struct {
	AutoSwitch  spi.PercentAutoSwitchConfig `json:"autoSwitch"`
	AutoCheckin AutoCheckinConfig           `json:"autoCheckin"`
}

func DefaultSettings() Settings {
	return Settings{
		AutoSwitch:  spi.DefaultPercentAutoSwitchConfig(),
		AutoCheckin: AutoCheckinConfig{Enabled: false, StartTime: "08:30", EndTime: "10:30"},
	}
}

func NormalizeSettings(in Settings) Settings {
	if in.AutoSwitch.Threshold <= 0 || in.AutoSwitch.Threshold > 100 {
		in.AutoSwitch.Threshold = 15
	}
	switch strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode)) {
	case "group", "selected":
		in.AutoSwitch.ScopeMode = strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode))
	default:
		in.AutoSwitch.ScopeMode = "all"
	}
	if strings.TrimSpace(in.AutoCheckin.StartTime) == "" {
		in.AutoCheckin.StartTime = "08:30"
	}
	if strings.TrimSpace(in.AutoCheckin.EndTime) == "" {
		in.AutoCheckin.EndTime = "10:30"
	}
	return in
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID: PlatformID, DisplayName: "Qoder", ShortName: "Qoder", MicroCode: "QD",
		BrandColorLight: "#EA580C", BrandColorDark: "#FB923C",
		BrandSoftBg: "rgba(234, 88, 12, 0.12)",
		GlyphKind: "qoder",
		GlyphLayers: []contract.GlyphLayerSpec{
			{Path: qoderBrandSVGLayer1, Opacity: 0.5},
			{Path: qoderBrandSVGLayer2, Opacity: 1.0},
		},
		GlyphScale:    2.15,
		Subtitle:      "Qoder CN / Global 严格区隔、Desktop/CLI/IDE 凭据同步、CN 活动签到与双源用量扫描",
		Order:         50,
		DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: true, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		Partitions: []spi.PathKeySpec{
			{Key: ChannelCN, Label: "Qoder CN"},
			{Key: ChannelGlobal, Label: "Qoder Global"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: ChannelCN, Label: "Qoder CN 客户端路径"},
			{Key: "qoder_cn_ide", Label: "Qoder CN IDE 路径"},
			{Key: "qoder_cn_cli", Label: "Qoder CN CLI (qoderclicn)"},
			{Key: ChannelGlobal, Label: "Qoder 国际版路径"},
			{Key: "qoder_cli", Label: "Qoder CLI (qodercli)"},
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

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	pl.Channel = NormalizeChannel(spi.NonEmptyOr(pl.Channel, acc.PartitionKey))
	return pl
}

func decodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	spec := specForChannel(pl.Channel)
	title := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UserID)))
	plan := spi.NonEmptyOr(pl.PlanType, "FREE")
	if q != nil && q.PlanTag != "" && q.PlanTag != "UNKNOWN" {
		plan = q.PlanTag
	}
	canCheckin := spec.IsCN
	isBanned := hostenv.IsAccountStatusBanned(acc.Status, pl.StatusReason)
	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title, Subtitle: acc.Identity,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan),
		PartitionKey: pl.Channel, PartitionLabel: spec.DisplayName,
		Health: "healthy", Score: 50, PrimaryMetric: "--",
		CanRefresh: true, CanSwitch: !acc.RequiresReauth && !isBanned, CanCheckin: canCheckin,
		EligibleForAuto: !acc.RequiresReauth && !isBanned && acc.Status != "disabled",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, pl.DisplayName, pl.UserID, spec.DisplayName, plan, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
	}
	if canCheckin && pl.Checkin != nil {
		proj.CheckedInToday = pl.Checkin.CheckedInToday
	}
	if isBanned {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(pl.StatusReason, "Qoder 账号状态受限")
	} else if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "登录态失效，请重新登录")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil && q.IsEnterpriseManaged && !q.HasUsage {
		proj.PrimaryMetric = "企业托管"
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "ent", Label: "配额", Percentage: 100, ValueText: "企业托管", Tone: "accent"})
		return proj
	}
	if q != nil && q.HasUsage {
		rem := hostenv.ClampQuotaInt(q.RemainingPercent)
		proj.RemainingPct = hostenv.IntPtr(rem)
		proj.Score = float64(rem)
		tone := "success"
		if rem < 15 {
			tone = "danger"
		} else if rem < 35 {
			tone = "warning"
		}
		if q.UserQuota.Present && q.UserQuota.Total > 0 {
			proj.PrimaryMetric = fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.UserQuota.Remaining), hostenv.FormatCompactCredits(q.UserQuota.Total))
		} else {
			proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "quota", Label: "积分", Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone})
		if q.AddOnQuota.Present && q.AddOnQuota.Total > 0 {
			addRem := hostenv.ClampQuotaInt(100 - q.AddOnQuota.Percentage)
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "addon", Label: "加量包", Percentage: addRem,
				ValueText: fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.AddOnQuota.Remaining), hostenv.FormatCompactCredits(q.AddOnQuota.Total)),
				Tone:      "accent",
			})
		}
		if q.ExpiresAt > nowMs {
			proj.ResetAtMs = q.ExpiresAt
			proj.ResetHint = hostenv.FormatShortResetDuration(q.ExpiresAt - nowMs)
		}
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
	today := time.UnixMilli(nowMs).Format("2006-01-02")
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.Checkin != nil && (pl.Checkin.CheckedInToday || (pl.Checkin.LastCheckinAt > 0 && time.UnixMilli(pl.Checkin.LastCheckinAt).Format("2006-01-02") == today)) {
			sum.CheckedIn++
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
