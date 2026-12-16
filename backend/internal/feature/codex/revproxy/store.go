package revproxy

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/revproxy/gateway"
	"mote/backend/internal/feature/codex/revproxy/meter"
)

type revproxyStore struct {
	mu          sync.Mutex
	rootDir     string
	initialized bool
	cfg         Config
	log         *meter.Log
}

func newStore(dataDir string) *revproxyStore {
	root := ""
	if strings.TrimSpace(dataDir) != "" {
		root = filepath.Join(dataDir, "codex_revproxy")
	}
	return &revproxyStore{
		rootDir: root,
		log:     meter.NewLog(root),
		cfg:     defaultConfig(),
	}
}

func defaultConfig() Config {
	return Config{
		Port:            DefaultPort,
		RoutingStrategy: StrategyRoundRobin, Options: gateway.Options{Affinity: true, Minutes: 60, Inherit: true, Retries: 3, Wait: 20, Weights: map[string]int{}, Priorities: map[string]int{}},
		WhitelistAccountIDs: []string{},
		AutoRestartCodex:    true,
		SyncWSL:             false,
		ActiveMode:          false,
	}
}

func normalizeConfig(c Config) Config {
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
		c.Options = gateway.Defaults()
	}
	seen := make(map[string]bool, len(c.WhitelistAccountIDs))
	cleanIDs := make([]string, 0, len(c.WhitelistAccountIDs))
	for _, id := range c.WhitelistAccountIDs {
		t := strings.TrimSpace(id)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		cleanIDs = append(cleanIDs, t)
	}
	c.WhitelistAccountIDs = cleanIDs
	c.BoundOAuthAccountID = strings.TrimSpace(c.BoundOAuthAccountID)
	c.CustomBinaryPath = strings.TrimSpace(c.CustomBinaryPath)
	c.LastNormalAccountID = strings.TrimSpace(c.LastNormalAccountID)
	c.PreSwitchSnapshotID = strings.TrimSpace(c.PreSwitchSnapshotID)
	return c
}

func generateRandomSecret(prefix string, byteLen int) string {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return prefix + hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return prefix + hex.EncodeToString(buf)
}

func (s *revproxyStore) RootDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rootDir
}

func (s *revproxyStore) ensureInitLocked(host spi.HostServices) {
	if s.initialized {
		return
	}
	s.initialized = true
	if s.rootDir != "" {
		_ = os.MkdirAll(s.rootDir, 0o700)
		s.loadConfigLocked()
	}
	s.cfg = normalizeConfig(s.cfg)
	if s.ensureSecretsLocked(host) {
		_ = s.saveConfigLocked()
	}
}

func (s *revproxyStore) ensureSecretsLocked(host spi.HostServices) bool {
	changed := false
	if strings.TrimSpace(s.cfg.APIKeySealed) == "" {
		plain := generateRandomSecret("sk-mote-codex-", 20)
		s.cfg.APIKeySealed = sealWithHost(host, plain)
		changed = true
	}
	if strings.TrimSpace(s.cfg.MgmtKeySealed) == "" {
		plain := generateRandomSecret("mote-mgmt-", 20)
		s.cfg.MgmtKeySealed = sealWithHost(host, plain)
		changed = true
	}
	return changed
}

func sealWithHost(host spi.HostServices, plain string) string {
	if host != nil {
		if sealed, err := host.SealSecret(plain); err == nil && sealed != "" {
			return sealed
		}
	}
	return plain
}

func openWithHost(host spi.HostServices, sealed string) string {
	if strings.TrimSpace(sealed) == "" {
		return ""
	}
	if host != nil {
		if plain := host.OpenSecret(sealed); plain != "" {
			return plain
		}
	}
	return sealed
}

func (s *revproxyStore) loadConfigLocked() {
	raw, err := os.ReadFile(filepath.Join(s.rootDir, "config.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var c Config
	if json.Unmarshal(raw, &c) == nil {
		s.cfg = normalizeConfig(c)
	}
}

func (s *revproxyStore) saveConfigLocked() error {
	if s.rootDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.rootDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(filepath.Join(s.rootDir, "config.json"), raw, 0o600)
}

func cloneStringSlice(src []string) []string {
	out := make([]string, len(src))
	copy(out, src)
	return out
}

func (s *revproxyStore) GetConfig(host spi.HostServices) Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	cp := s.cfg
	cp.Clients = slices.Clone(s.cfg.Clients)
	cp.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	return cp
}

func (s *revproxyStore) MutateConfig(host spi.HostServices, fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	next := s.cfg
	next.Clients = slices.Clone(s.cfg.Clients)
	next.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	if err := fn(&next); err != nil {
		return s.cfg, err
	}
	next = normalizeConfig(next)
	prev := s.cfg
	s.cfg = next
	s.ensureSecretsLocked(host)
	if err := s.saveConfigLocked(); err != nil {
		s.cfg = prev
		return s.cfg, err
	}
	out := s.cfg
	out.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	return out, nil
}

type accountAgg struct {
	requests      int64
	errors        int64
	totalTokens   int64
	inputTokens   int64
	outputTokens  int64
	cachedTokens  int64
	costUSD       float64
	lastRequestAt int64
}

func breakdown(r meter.Report) (UsageSummary, map[string]*accountAgg, []ModelStatItem) {
	t := r.Total
	sum := UsageSummary{TotalRequests: t.N, SuccessRequests: t.N - t.Canceled - t.Errors, ErrorRequests: t.Errors, CanceledRequests: t.Canceled, TotalTokens: t.Tokens, InputTokens: t.Input, OutputTokens: t.Output, CachedTokens: t.Cached, EstimatedCostUSD: t.Cost, AvgLatencyMs: t.Latency / max(1, t.N), TodayRequests: r.Today.N, TodayTokens: r.Today.Tokens, TodayCostUSD: r.Today.Cost}
	sum.SuccessRatePct = 100 * float64(sum.SuccessRequests) / float64(max(1, t.N-t.Canceled))
	sum.CacheHitRatePct = 100 * float64(t.Cached) / float64(max(1, t.Input))
	acc := map[string]*accountAgg{}
	for id, v := range r.Accounts {
		acc[id] = &accountAgg{v.N, v.Errors, v.Tokens, v.Input, v.Output, v.Cached, v.Cost, v.Last}
	}
	models := []ModelStatItem{}
	for id, v := range r.Models {
		models = append(models, ModelStatItem{Model: id, Requests: v.N, Errors: v.Errors, TotalTokens: v.Tokens, InputTokens: v.Input, OutputTokens: v.Output, CachedTokens: v.Cached, EstimatedCostUSD: v.Cost, AvgLatencyMs: v.Latency / max(1, v.N)})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].TotalTokens > models[j].TotalTokens })
	return sum, acc, models
}
