package gateway

import (
	"errors"
	"fmt"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

type Client struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Enabled             bool              `json:"enabled"`
	Sealed              string            `json:"sealed,omitempty"`
	DailyCostLimitUSD   float64           `json:"dailyCostLimitUsd,omitempty"`
	MonthlyCostLimitUSD float64           `json:"monthlyCostLimitUsd,omitempty"`
	DailyTokenLimit     int64             `json:"dailyTokenLimit,omitempty"`
	AllowedModels       []string          `json:"allowedModels,omitempty"`
	ModelAliases        map[string]string `json:"modelAliases,omitempty"`
	DefaultReasoning    string            `json:"defaultReasoning,omitempty"`
	DefaultServiceTier  string            `json:"defaultServiceTier,omitempty"`
}

type PoolPolicy struct {
	Mode                string   `json:"mode"` // manual | auto
	IncludeGroups       []string `json:"includeGroups,omitempty"`
	IncludePlans        []string `json:"includePlans,omitempty"`
	ExcludeAccountIDs   []string `json:"excludeAccountIds,omitempty"`
	AutoIsolateAbnormal bool     `json:"autoIsolateAbnormal"`
}

type Options struct {
	Affinity            bool              `json:"affinity"`
	Minutes             int               `json:"minutes"`
	Inherit             bool              `json:"inherit"`
	Retries             int               `json:"retries"`
	Wait                int               `json:"wait"`
	SSE                 int               `json:"sse"`
	KeepAlive           int               `json:"keepAlive"`
	TLS                 int               `json:"tls"`
	Weights             map[string]int    `json:"weights"`
	Priorities          map[string]int    `json:"priorities"`
	QuotaAware          bool              `json:"quotaAware"`
	LowQuotaThreshold   int               `json:"lowQuotaThreshold"`
	HardProtectLowQuota bool              `json:"hardProtectLowQuota"`
	UpstreamWebSockets  bool              `json:"upstreamWebSockets"`
	ModelAliases        map[string]string `json:"modelAliases,omitempty"`
	DefaultReasoning    string            `json:"defaultReasoning,omitempty"`
	ForceReasoning      bool              `json:"forceReasoning,omitempty"`
	DefaultServiceTier  string            `json:"defaultServiceTier,omitempty"`
	ForceServiceTier    bool              `json:"forceServiceTier,omitempty"`
}

func DefaultPoolPolicy() PoolPolicy {
	return PoolPolicy{
		Mode:                "manual",
		AutoIsolateAbnormal: true,
	}
}

func NormalizePoolPolicy(p PoolPolicy) PoolPolicy {
	if strings.ToLower(strings.TrimSpace(p.Mode)) == "auto" {
		p.Mode = "auto"
	} else {
		p.Mode = "manual"
	}
	p.IncludeGroups = dedupeCleanStrings(p.IncludeGroups)
	p.IncludePlans = dedupeUpperStrings(p.IncludePlans)
	p.ExcludeAccountIDs = dedupeCleanStrings(p.ExcludeAccountIDs)
	return p
}

func Defaults() Options {
	return Options{
		Affinity:          true,
		Minutes:           60,
		Inherit:           true,
		Retries:           3,
		Wait:              20,
		Weights:           map[string]int{},
		Priorities:        map[string]int{},
		QuotaAware:        true,
		LowQuotaThreshold: 10,
		ModelAliases:      map[string]string{},
	}
}

func ValidateReasoning(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "none", "low", "medium", "high", "xhigh":
		return true
	default:
		return false
	}
}

func ValidateServiceTier(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto", "default", "priority":
		return true
	default:
		return false
	}
}

func ValidateAliases(m map[string]string) error {
	if len(m) > 64 {
		return errors.New(i18n.T("codex.gwAliasLimit"))
	}
	for k, v := range m {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
			return errors.New(i18n.T("codex.gwAliasEmpty"))
		}
	}
	return nil
}

func (c Client) ValidatePolicy() error {
	if c.DailyCostLimitUSD < 0 || c.MonthlyCostLimitUSD < 0 || c.DailyTokenLimit < 0 {
		return errors.New(i18n.T("codex.gwClientBudgetNegative"))
	}
	if !ValidateReasoning(c.DefaultReasoning) {
		return errors.New(i18n.T("codex.gwUnknownReasoning"))
	}
	if !ValidateServiceTier(c.DefaultServiceTier) {
		return errors.New(i18n.T("codex.gwUnknownServiceTier"))
	}
	return ValidateAliases(c.ModelAliases)
}

func (o Options) Validate() error {
	if o.Minutes < 1 || o.Minutes > 1440 || o.Retries < 0 || o.Retries > 5 || o.Wait < 0 || o.Wait > 120 ||
		o.SSE < 0 || o.SSE > 120 || o.KeepAlive < 0 || o.KeepAlive > 120 || o.TLS < 0 || o.TLS > 120 {
		return errors.New(i18n.T("codex.gwOptionsRangeInvalid"))
	}
	if o.LowQuotaThreshold < 0 || o.LowQuotaThreshold > 50 {
		return errors.New(i18n.T("codex.gwLowQuotaThresholdRange"))
	}
	if !ValidateReasoning(o.DefaultReasoning) {
		return errors.New(i18n.T("codex.gwUnknownGlobalReasoning"))
	}
	if !ValidateServiceTier(o.DefaultServiceTier) {
		return errors.New(i18n.T("codex.gwUnknownGlobalServiceTier"))
	}
	if err := ValidateAliases(o.ModelAliases); err != nil {
		return err
	}
	for _, v := range o.Weights {
		if v < 1 || v > 1000 {
			return errors.New(i18n.T("codex.gwWeightRange"))
		}
	}
	for _, v := range o.Priorities {
		if v < 0 || v > 100 {
			return errors.New(i18n.T("codex.gwPriorityRange"))
		}
	}
	return nil
}

func Advanced(version string) bool {
	var major, minor, patch int
	_, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d.%d", &major, &minor, &patch)
	return err == nil && major == 8 && (minor > 1 || minor == 1 && patch >= 29)
}

func YAML(port int, keys []string, mgmt, strategy, proxy, dir string, o Options, advanced bool) string {
	var access strings.Builder
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			continue
		}
		fmt.Fprintf(&access, "    - %q\n", key)
	}
	affinity := ""
	if advanced {
		affinity = fmt.Sprintf("  session-affinity: %t\n  session-affinity-ttl: %dm\n  session-affinity-subagents: %t\n", o.Affinity, o.Minutes, o.Inherit)
	}
	return fmt.Sprintf(`config-version: 8
server:
  host: "127.0.0.1"
  port: %d
  commercial-mode: false
observability:
  usage:
    usage-statistics-enabled: true
management:
  allow-remote: false
  secret-key: %q
  disable-control-panel: true
access:
  api-keys:
%srequests:
  proxy-url: %q
  tls-handshake-timeout-seconds: %d
  nonstream-keepalive-interval: %d
  streaming:
    keepalive-seconds: %d
routing:
  strategy: %q
%s  retry:
    request-retry: %d
    max-retry-interval: %d
oauth:
  auth-dir: %q
`, port, mgmt, access.String(), proxy, o.TLS, o.KeepAlive, o.SSE, strategy, affinity, o.Retries, o.Wait, dir)
}

func dedupeCleanStrings(src []string) []string {
	seen := make(map[string]bool, len(src))
	out := make([]string, 0, len(src))
	for _, s := range src {
		v := strings.TrimSpace(s)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func dedupeUpperStrings(src []string) []string {
	seen := make(map[string]bool, len(src))
	out := make([]string, 0, len(src))
	for _, s := range src {
		v := strings.ToUpper(strings.TrimSpace(s))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
