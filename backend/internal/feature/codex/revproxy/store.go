package revproxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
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
	return &revproxyStore{rootDir: root, log: meter.NewLog(root), cfg: gateway.DefaultConfig()}
}

func generateRandomSecret(prefix string, byteLen int) string {
	return gateway.GenerateRandomSecret(prefix, byteLen)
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
	s.cfg = gateway.NormalizeConfig(s.cfg)
	if s.ensureSecretsLocked(host) {
		_ = s.saveConfigLocked()
	}
}

func (s *revproxyStore) ensureSecretsLocked(host spi.HostServices) bool {
	changed := false
	if strings.TrimSpace(s.cfg.APIKeySealed) == "" {
		s.cfg.APIKeySealed = sealWithHost(host, generateRandomSecret("sk-motehalo-codex-", 20))
		changed = true
	}
	if strings.TrimSpace(s.cfg.MgmtKeySealed) == "" {
		s.cfg.MgmtKeySealed = sealWithHost(host, generateRandomSecret("motehalo-mgmt-", 20))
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
		s.cfg = gateway.NormalizeConfig(c)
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

func (s *revproxyStore) GetConfig(host spi.HostServices) Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	return gateway.CloneConfig(s.cfg)
}

func (s *revproxyStore) MutateConfig(host spi.HostServices, fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	next := gateway.CloneConfig(s.cfg)
	if err := fn(&next); err != nil {
		return gateway.CloneConfig(s.cfg), err
	}
	next = gateway.NormalizeConfig(next)
	prev := s.cfg
	s.cfg = next
	s.ensureSecretsLocked(host)
	if err := s.saveConfigLocked(); err != nil {
		s.cfg = prev
		return gateway.CloneConfig(s.cfg), err
	}
	return gateway.CloneConfig(s.cfg), nil
}

type accountAgg struct {
	requests, errors, totalTokens, inputTokens, outputTokens, cachedTokens, lastRequestAt int64
	costUSD                                                                               float64
}

func breakdown(r meter.Report) (UsageSummary, map[string]*accountAgg, []ModelStatItem) {
	t := r.Total
	sum := UsageSummary{
		TotalRequests: t.N, SuccessRequests: t.N - t.Canceled - t.Errors, ErrorRequests: t.Errors,
		CanceledRequests: t.Canceled, TotalTokens: t.Tokens, InputTokens: t.Input, OutputTokens: t.Output,
		CachedTokens: t.Cached, EstimatedCostUSD: t.Cost, AvgLatencyMs: t.Latency / max(1, t.N),
		TodayRequests: r.Today.N, TodayTokens: r.Today.Tokens, TodayCostUSD: r.Today.Cost,
	}
	sum.SuccessRatePct = 100 * float64(sum.SuccessRequests) / float64(max(1, t.N-t.Canceled))
	sum.CacheHitRatePct = 100 * float64(t.Cached) / float64(max(1, t.Input))
	acc := map[string]*accountAgg{}
	for id, v := range r.Accounts {
		acc[id] = &accountAgg{v.N, v.Errors, v.Tokens, v.Input, v.Output, v.Cached, v.Last, v.Cost}
	}
	models := make([]ModelStatItem, 0, len(r.Models))
	for id, v := range r.Models {
		models = append(models, ModelStatItem{Model: id, Requests: v.N, Errors: v.Errors, TotalTokens: v.Tokens, InputTokens: v.Input, OutputTokens: v.Output, CachedTokens: v.Cached, EstimatedCostUSD: v.Cost, AvgLatencyMs: v.Latency / max(1, v.N)})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].TotalTokens > models[j].TotalTokens })
	return sum, acc, models
}
