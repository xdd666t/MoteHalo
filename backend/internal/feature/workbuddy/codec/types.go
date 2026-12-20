package codec

import (
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	PlatformID      = "workbuddy"
	PartitionCN     = "cn"
	PartitionGlobal = "workbuddy_ai"
	AuthFile        = "workbuddy-desktop.info"
	AIAuthFile      = "workbuddy-desktop-ai.info"
	AIBaseURL       = "https://www.workbuddy.ai"
	AIDomain        = "www.workbuddy.ai"
	DefaultDomain   = "copilot.tencent.com"
	PlatformParam   = "workbuddy"
)

type PartitionSpec struct {
	Key           string
	DisplayName   string
	DefaultDomain string
	OAuthPlatform string
	AuthFile      string
	AcceptLang    string
	PathKey       string
	ExeNames      []string
	InstallDirs   []string
	IsCN          bool
}

func NormalizePartition(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PartitionGlobal, "global", "intl", "international", "ai", "en":
		return PartitionGlobal
	default:
		return PartitionCN
	}
}

func SpecForPartition(raw string) PartitionSpec {
	if NormalizePartition(raw) == PartitionGlobal {
		return PartitionSpec{
			Key: PartitionGlobal, DisplayName: "WorkBuddy AI", DefaultDomain: AIDomain,
			OAuthPlatform: "workbuddy-ai", AuthFile: AIAuthFile, AcceptLang: "en",
			PathKey: PartitionGlobal, ExeNames: []string{"WorkBuddyAI.exe", "WorkBuddyAI-app.exe"},
			InstallDirs: []string{"WorkBuddy AI", "workbuddy-ai"}, IsCN: false,
		}
	}
	return PartitionSpec{
		Key: PartitionCN, DisplayName: "WorkBuddy", DefaultDomain: DefaultDomain,
		OAuthPlatform: PlatformParam, AuthFile: AuthFile, AcceptLang: "zh",
		PathKey: PlatformID, ExeNames: []string{"WorkBuddy.exe", "WorkBuddy-app.exe"},
		InstallDirs: []string{"WorkBuddy"}, IsCN: true,
	}
}

type CheckinInfo struct {
	CheckedInToday    bool   `json:"checkedInToday"`
	Active            bool   `json:"active"`
	StreakDays        int    `json:"streakDays"`
	DailyCredit       int64  `json:"dailyCredit,omitempty"`
	TodayCredit       int64  `json:"todayCredit,omitempty"`
	NextStreakDay     int    `json:"nextStreakDay,omitempty"`
	StreakBonusCredit int64  `json:"streakBonusCredit,omitempty"`
	LastCheckinAt     int64  `json:"lastCheckinAt,omitempty"`
	LastMessage       string `json:"lastMessage,omitempty"`
}

type Payload struct {
	Partition      string       `json:"partition,omitempty"`
	UID            string       `json:"uid,omitempty"`
	Nickname       string       `json:"nickname,omitempty"`
	EnterpriseID   string       `json:"enterpriseId,omitempty"`
	EnterpriseName string       `json:"enterpriseName,omitempty"`
	Domain         string       `json:"domain,omitempty"`
	TokenType      string       `json:"tokenType,omitempty"`
	ExpiresAt      int64        `json:"expiresAt,omitempty"`
	PaymentType    string       `json:"paymentType,omitempty"`
	Checkin        *CheckinInfo `json:"checkin,omitempty"`
}

type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	AuthRaw      string `json:"authRaw,omitempty"`
	ProfileRaw   string `json:"profileRaw,omitempty"`
	QuotaRaw     string `json:"quotaRaw,omitempty"`
}

type CreditPackage struct {
	ID          string  `json:"id"`
	PackageCode string  `json:"packageCode"`
	GroupKind   string  `json:"groupKind"`
	Name        string  `json:"name"`
	Total       float64 `json:"total"`
	Used        float64 `json:"used"`
	Left        float64 `json:"left"`
	ExpireAt    int64   `json:"expireAt,omitempty"`
	RefreshAt   int64   `json:"refreshAt,omitempty"`
	Unlimited   bool    `json:"unlimited,omitempty"`
}

type CreditGroup struct {
	Kind       string  `json:"kind"`
	Label      string  `json:"label"`
	Total      float64 `json:"total"`
	Used       float64 `json:"used"`
	Left       float64 `json:"left"`
	RemainPct  int     `json:"remainPct"`
	UsedPct    int     `json:"usedPct"`
	TimeMs     int64   `json:"timeMs,omitempty"`
	UsesExpiry bool    `json:"usesExpiry,omitempty"`
	Expiring   bool    `json:"expiring,omitempty"`
	Unlimited  bool    `json:"unlimited,omitempty"`
}

type Quota struct {
	PlanBadge     string          `json:"planBadge"`
	PlanLabel     string          `json:"planLabel"`
	PaymentType   string          `json:"paymentType,omitempty"`
	TotalLeft     float64         `json:"totalLeft"`
	HasTotalLeft  bool            `json:"hasTotalLeft,omitempty"`
	Unlimited     bool            `json:"unlimited,omitempty"`
	Expiring24h   float64         `json:"expiring24h,omitempty"`
	NextExpiryAt  int64           `json:"nextExpiryAt,omitempty"`
	DosageNormal  bool            `json:"dosageNormal"`
	DosageCode    string          `json:"dosageCode,omitempty"`
	DosageMessage string          `json:"dosageMessage,omitempty"`
	Groups        []CreditGroup   `json:"groups,omitempty"`
	Packages      []CreditPackage `json:"packages,omitempty"`
	UpdatedAt     int64           `json:"updatedAt"`
}

type AlertConfig struct {
	AlertEnabled          bool     `json:"alertEnabled"`
	AutoSwitchEnabled     bool     `json:"autoSwitchEnabled"`
	CreditLeftThreshold   float64  `json:"creditLeftThreshold"`
	ExpiryWarningHours    int      `json:"expiryWarningHours"`
	ScopeMode             string   `json:"scopeMode"`
	CandidateGroupID      string   `json:"candidateGroupId,omitempty"`
	CandidateAccountIDs   []string `json:"candidateAccountIds,omitempty"`
	SelectionStrategy     string   `json:"selectionStrategy,omitempty"`
	ExecutionMode         string   `json:"executionMode,omitempty"`
	CooldownSeconds       int      `json:"cooldownSeconds,omitempty"`
	UrgentBypassCooldown  *bool    `json:"urgentBypassCooldown,omitempty"`
	MinCandidateRemaining int      `json:"minCandidateRemaining,omitempty"`
	FailQuarantineMinutes int      `json:"failQuarantineMinutes,omitempty"`
	DebugLogEnabled       bool     `json:"debugLogEnabled,omitempty"`
}

type AutoCheckinConfig struct {
	Enabled   bool   `json:"enabled"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type Settings struct {
	Alert                 AlertConfig       `json:"alert"`
	AutoCheckin           AutoCheckinConfig `json:"autoCheckin"`
	ShareSessionsOnSwitch bool              `json:"shareSessionsOnSwitch"`
}

func DefaultSettings() Settings {
	return Settings{
		Alert: AlertConfig{
			AlertEnabled: true, CreditLeftThreshold: 50, ExpiryWarningHours: 24,
			ScopeMode: "all", SelectionStrategy: spi.AutoSwitchStrategyFEFO,
			ExecutionMode: spi.AutoSwitchExecTurnBoundary,
		},
		AutoCheckin: AutoCheckinConfig{Enabled: false, StartTime: "08:30", EndTime: "10:30"},
	}
}

func NormalizeSettings(in Settings) Settings {
	if in.Alert.CreditLeftThreshold < 0 {
		in.Alert.CreditLeftThreshold = 50
	}
	if in.Alert.ExpiryWarningHours <= 0 {
		in.Alert.ExpiryWarningHours = 24
	}
	switch strings.ToLower(strings.TrimSpace(in.Alert.ScopeMode)) {
	case "group", "selected":
		in.Alert.ScopeMode = strings.ToLower(strings.TrimSpace(in.Alert.ScopeMode))
	default:
		in.Alert.ScopeMode = "all"
	}
	in.Alert.SelectionStrategy = spi.NormalizeAutoSwitchSelectionStrategy(in.Alert.SelectionStrategy)
	in.Alert.ExecutionMode = spi.NormalizeAutoSwitchExecutionMode(in.Alert.ExecutionMode)
	if strings.TrimSpace(in.AutoCheckin.StartTime) == "" {
		in.AutoCheckin.StartTime = "08:30"
	}
	if strings.TrimSpace(in.AutoCheckin.EndTime) == "" {
		in.AutoCheckin.EndTime = "10:30"
	}
	return in
}

func ParseTokenExpiryMs(data map[string]any) int64 {
	if v, ok := hostenv.JSONInt64Field(data, "expiresAt", "expires_at"); ok && v > 0 {
		if v < 100_000_000_000 {
			return v * 1000
		}
		return v
	}
	if sec, ok := hostenv.JSONInt64Field(data, "expiresIn", "expires_in"); ok && sec > 0 {
		return time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
	}
	return 0
}

func ClassifyQuotaRefreshError(tokenRefreshErr, quotaErr error, hasRefreshToken bool) (bool, string) {
	if quotaErr == nil {
		return false, ""
	}
	qText := quotaErr.Error()
	if !IsQuotaUnauthorizedError(qText) {
		return false, qText
	}
	if !hasRefreshToken {
		return true, i18n.T("workbuddy.reauthExpiredNoRefresh")
	}
	if tokenRefreshErr != nil {
		low := strings.ToLower(tokenRefreshErr.Error())
		if strings.Contains(low, "invalid_grant") || strings.Contains(low, "refresh token revoked") || strings.Contains(low, "code=12153") {
			return true, i18n.T("workbuddy.reauthRefreshRevoked")
		}
	}
	return false, qText
}

func IsQuotaUnauthorizedError(errText string) bool {
	return (strings.HasPrefix(errText, "BUDDY_RESOURCE_HTTP: ") && strings.HasSuffix(strings.TrimSpace(errText), " 401")) ||
		strings.Contains(strings.ToLower(errText), "http=401")
}

func IsQuotaRateLimitedError(errText string) bool {
	return (strings.HasPrefix(errText, "BUDDY_RESOURCE_HTTP: ") && strings.HasSuffix(strings.TrimSpace(errText), " 429")) ||
		strings.Contains(strings.ToLower(errText), "http=429")
}

func IsTransientBillingError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if IsQuotaUnauthorizedError(msg) {
		return false
	}
	low := strings.ToLower(msg)
	for _, kw := range []string{
		"buddy_resource_network", "buddy_resource_timeout", " 408", " 429", " 500", " 502", " 503", " 504",
		"http=408", "http=429", "http=500", "http=502", "http=503", "http=504",
		"timeout", "connection reset", "eof", "temporarily unavailable",
	} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func DecodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	if strings.TrimSpace(pl.Partition) != "" {
		pl.Partition = NormalizePartition(pl.Partition)
	} else if strings.TrimSpace(acc.PartitionKey) != "" {
		pl.Partition = NormalizePartition(acc.PartitionKey)
	} else if strings.Contains(strings.ToLower(pl.Domain), "workbuddy.ai") {
		pl.Partition = PartitionGlobal
	} else {
		pl.Partition = PartitionCN
	}
	return pl
}

func DecodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}
