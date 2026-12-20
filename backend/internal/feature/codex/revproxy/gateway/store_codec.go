package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const (
	DefaultPort        = 8317
	StrategyFillFirst  = "fill-first"
	StrategyRoundRobin = "round-robin"
	MaxMgmtKeyBytes    = 72 // CLIProxyAPI 使用 bcrypt 哈希 management.secret-key，上限 72 字节。
	VaultCipherPrefix  = "enc:v1:"
)

// SecretCodec 抽象密钥库加解密能力，避免 gateway 子包反向依赖宿主实现。
type SecretCodec interface {
	SealSecret(plain string) (string, error)
	OpenSecret(sealed string) string
}

type Config struct {
	Independent         bool       `json:"independent"`
	Resume              bool       `json:"resume"`
	Clients             []Client   `json:"clients,omitempty"`
	Options             Options    `json:"options"`
	PoolPolicy          PoolPolicy `json:"poolPolicy"`
	Port                int        `json:"port"`
	RoutingStrategy     string     `json:"routingStrategy"`
	WhitelistAccountIDs []string   `json:"whitelistAccountIds"`
	BoundOAuthAccountID string     `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    bool       `json:"autoRestartCodex"`
	SyncWSL             bool       `json:"syncWsl"`
	CustomBinaryPath    string     `json:"customBinaryPath,omitempty"`
	ActiveMode          bool       `json:"activeMode"`
	APIKeySealed        string     `json:"apiKeySealed,omitempty"`
	MgmtKeySealed       string     `json:"mgmtKeySealed,omitempty"`
	LastNormalAccountID string     `json:"lastNormalAccountId,omitempty"`
	PreSwitchSnapshotID string     `json:"preSwitchSnapshotId,omitempty"`
}

func DefaultConfig() Config {
	return Config{
		Port:                DefaultPort,
		RoutingStrategy:     StrategyRoundRobin,
		Options:             Defaults(),
		PoolPolicy:          DefaultPoolPolicy(),
		WhitelistAccountIDs: []string{},
		AutoRestartCodex:    true,
	}
}

func NormalizeConfig(c Config) Config {
	if c.Port < 1024 || c.Port > 65535 {
		c.Port = DefaultPort
	}
	switch strings.ToLower(strings.TrimSpace(c.RoutingStrategy)) {
	case "weighted-round-robin":
		c.RoutingStrategy = "weighted-round-robin"
	case StrategyRoundRobin:
		c.RoutingStrategy = StrategyRoundRobin
	default:
		c.RoutingStrategy = StrategyFillFirst
	}
	if c.Options.Minutes == 0 {
		c.Options = Defaults()
	}
	if c.Options.Weights == nil {
		c.Options.Weights = map[string]int{}
	}
	if c.Options.Priorities == nil {
		c.Options.Priorities = map[string]int{}
	}
	if c.Options.ModelAliases == nil {
		c.Options.ModelAliases = map[string]string{}
	}
	c.PoolPolicy = NormalizePoolPolicy(c.PoolPolicy)
	c.WhitelistAccountIDs = dedupeCleanStrings(c.WhitelistAccountIDs)
	c.BoundOAuthAccountID = strings.TrimSpace(c.BoundOAuthAccountID)
	c.CustomBinaryPath = strings.TrimSpace(c.CustomBinaryPath)
	c.LastNormalAccountID = strings.TrimSpace(c.LastNormalAccountID)
	c.PreSwitchSnapshotID = strings.TrimSpace(c.PreSwitchSnapshotID)
	return c
}

func CloneConfig(src Config) Config {
	cp := src
	cp.Clients = slices.Clone(src.Clients)
	for i := range cp.Clients {
		cp.Clients[i].AllowedModels = slices.Clone(cp.Clients[i].AllowedModels)
		cp.Clients[i].ModelAliases = maps.Clone(cp.Clients[i].ModelAliases)
	}
	cp.WhitelistAccountIDs = slices.Clone(src.WhitelistAccountIDs)
	cp.Options.Weights = maps.Clone(src.Options.Weights)
	cp.Options.Priorities = maps.Clone(src.Options.Priorities)
	cp.Options.ModelAliases = maps.Clone(src.Options.ModelAliases)
	cp.PoolPolicy.IncludeGroups = slices.Clone(src.PoolPolicy.IncludeGroups)
	cp.PoolPolicy.IncludePlans = slices.Clone(src.PoolPolicy.IncludePlans)
	cp.PoolPolicy.ExcludeAccountIDs = slices.Clone(src.PoolPolicy.ExcludeAccountIDs)
	return cp
}

func GenerateRandomSecret(prefix string, byteLen int) string {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return prefix + hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return prefix + hex.EncodeToString(buf)
}

func IsSealedCiphertext(v string) bool {
	return strings.HasPrefix(strings.TrimSpace(v), VaultCipherPrefix)
}

func SealSecret(codec SecretCodec, plain string) string {
	if codec != nil {
		if sealed, err := codec.SealSecret(plain); err == nil && sealed != "" {
			return sealed
		}
	}
	return plain
}

func OpenSecret(codec SecretCodec, sealed string) string {
	trimmed := strings.TrimSpace(sealed)
	if trimmed == "" {
		return ""
	}
	if codec != nil {
		plain := strings.TrimSpace(codec.OpenSecret(trimmed))
		if plain == "" || IsSealedCiphertext(plain) {
			return ""
		}
		return plain
	}
	if IsSealedCiphertext(trimmed) {
		return ""
	}
	return trimmed
}

func needRegenerateSecret(codec SecretCodec, sealed string, maxBytes int) bool {
	trimmed := strings.TrimSpace(sealed)
	if trimmed == "" {
		return true
	}
	if codec == nil && IsSealedCiphertext(trimmed) {
		return false
	}
	plain := OpenSecret(codec, trimmed)
	if plain == "" {
		return true
	}
	return maxBytes > 0 && len(plain) > maxBytes
}

// EnsureSecrets 补齐或自愈无法解密及超长的本地反代密钥，防止密文泄露进引擎配置导致启动失败。
func EnsureSecrets(cfg *Config, codec SecretCodec) bool {
	changed := false
	if needRegenerateSecret(codec, cfg.APIKeySealed, 0) {
		cfg.APIKeySealed = SealSecret(codec, GenerateRandomSecret("sk-motehalo-codex-", 20))
		changed = true
	}
	if needRegenerateSecret(codec, cfg.MgmtKeySealed, MaxMgmtKeyBytes) {
		cfg.MgmtKeySealed = SealSecret(codec, GenerateRandomSecret("motehalo-mgmt-", 20))
		changed = true
	}
	return changed
}

// ValidateEngineKeys 校验写入 CLIProxyAPI 配置前的明文密钥，拒绝密文或超出 bcrypt 72 字节上限的管理密钥。
func ValidateEngineKeys(apiKey, mgmtKey string) (string, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	mgmtKey = strings.TrimSpace(mgmtKey)
	if apiKey == "" || IsSealedCiphertext(apiKey) {
		return "", "", errors.New(i18n.T("codex.gwInvalidAPIKey"))
	}
	if mgmtKey == "" || IsSealedCiphertext(mgmtKey) || len(mgmtKey) > MaxMgmtKeyBytes {
		return "", "", errors.New(i18n.T("codex.gwInvalidMgmtKey"))
	}
	return apiKey, mgmtKey, nil
}
