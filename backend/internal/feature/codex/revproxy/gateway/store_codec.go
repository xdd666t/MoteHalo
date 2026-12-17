package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	DefaultPort        = 8317
	StrategyFillFirst  = "fill-first"
	StrategyRoundRobin = "round-robin"
)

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
