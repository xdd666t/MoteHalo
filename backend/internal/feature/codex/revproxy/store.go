package revproxy

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
)

type revproxyStore struct {
	mu          sync.Mutex
	rootDir     string
	initialized bool
	cfg         Config
	logs        []RequestLogRecord
}

func newStore(dataDir string) *revproxyStore {
	root := ""
	if strings.TrimSpace(dataDir) != "" {
		root = filepath.Join(dataDir, "codex_revproxy")
	}
	return &revproxyStore{
		rootDir: root,
		cfg:     defaultConfig(),
	}
}

func defaultConfig() Config {
	return Config{
		Port:                DefaultPort,
		RoutingStrategy:     StrategyFillFirst,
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
	case StrategyRoundRobin:
		c.RoutingStrategy = StrategyRoundRobin
	default:
		c.RoutingStrategy = StrategyFillFirst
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
	c.CustomBinaryPath = strings.TrimSpace(c.CustomBinaryPath)
	c.LastNormalAccountID = strings.TrimSpace(c.LastNormalAccountID)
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
		s.loadLogsLocked()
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

func (s *revproxyStore) loadLogsLocked() {
	raw, err := os.ReadFile(filepath.Join(s.rootDir, "request_logs.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var list []RequestLogRecord
	if json.Unmarshal(raw, &list) == nil {
		if len(list) > MaxLogRecords {
			list = list[len(list)-MaxLogRecords:]
		}
		s.logs = list
	}
}

func (s *revproxyStore) saveLogsLocked() error {
	if s.rootDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.rootDir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(s.logs)
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(filepath.Join(s.rootDir, "request_logs.json"), raw, 0o600)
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
	cp.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	return cp
}

func (s *revproxyStore) MutateConfig(host spi.HostServices, fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	next := s.cfg
	next.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	if err := fn(&next); err != nil {
		return s.cfg, err
	}
	next = normalizeConfig(next)
	s.cfg = next
	s.ensureSecretsLocked(host)
	if err := s.saveConfigLocked(); err != nil {
		return s.cfg, err
	}
	out := s.cfg
	out.WhitelistAccountIDs = cloneStringSlice(s.cfg.WhitelistAccountIDs)
	return out, nil
}

func (s *revproxyStore) AppendLog(host spi.HostServices, rec RequestLogRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	if rec.ID == "" {
		rec.ID = generateRandomSecret("req_", 8)
	}
	if rec.TimestampMs <= 0 {
		rec.TimestampMs = time.Now().UnixMilli()
	}
	s.logs = append(s.logs, rec)
	if len(s.logs) > MaxLogRecords {
		s.logs = append([]RequestLogRecord(nil), s.logs[len(s.logs)-MaxLogRecords:]...)
	}
	_ = s.saveLogsLocked()
}

func (s *revproxyStore) ListLogs(host spi.HostServices) []RequestLogRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	out := make([]RequestLogRecord, len(s.logs))
	copy(out, s.logs)
	return out
}

func (s *revproxyStore) ClearLogs(host spi.HostServices) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitLocked(host)
	s.logs = []RequestLogRecord{}
	if err := s.saveLogsLocked(); err != nil {
		return errors.New("清空反代请求日志失败: " + err.Error())
	}
	return nil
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

type modelAggEntry struct {
	item       ModelStatItem
	latencySum int64
}

func accumulateLogBreakdown(rec RequestLogRecord, accMap map[string]*accountAgg, modMap map[string]*modelAggEntry) {
	isErr := rec.Outcome != "ok" && rec.Outcome != "canceled"
	if rec.AccountID != "" {
		ag := accMap[rec.AccountID]
		if ag == nil {
			ag = &accountAgg{}
			accMap[rec.AccountID] = ag
		}
		ag.requests++
		if isErr {
			ag.errors++
		}
		ag.inputTokens += rec.InputTokens
		ag.outputTokens += rec.OutputTokens
		ag.cachedTokens += rec.CachedTokens
		ag.totalTokens += rec.TotalTokens
		ag.costUSD += rec.EstimatedCostUSD
		if rec.TimestampMs > ag.lastRequestAt {
			ag.lastRequestAt = rec.TimestampMs
		}
	}
	modelKey := spi.NonEmptyOr(strings.TrimSpace(rec.Model), "unknown")
	ma := modMap[modelKey]
	if ma == nil {
		ma = &modelAggEntry{item: ModelStatItem{Model: modelKey}}
		modMap[modelKey] = ma
	}
	ma.item.Requests++
	if isErr {
		ma.item.Errors++
	}
	ma.item.InputTokens += rec.InputTokens
	ma.item.OutputTokens += rec.OutputTokens
	ma.item.CachedTokens += rec.CachedTokens
	ma.item.TotalTokens += rec.TotalTokens
	ma.item.EstimatedCostUSD += rec.EstimatedCostUSD
	ma.latencySum += rec.LatencyMs
}

func computeStatsAndBreakdowns(logs []RequestLogRecord, nowMs int64) (UsageSummary, map[string]*accountAgg, []ModelStatItem) {
	var sum UsageSummary
	accMap := make(map[string]*accountAgg)
	modMap := make(map[string]*modelAggEntry)

	now := time.UnixMilli(nowMs)
	todayStartMs := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	var totalLatency int64

	for _, rec := range logs {
		sum.TotalRequests++
		totalLatency += rec.LatencyMs
		sum.InputTokens += rec.InputTokens
		sum.OutputTokens += rec.OutputTokens
		sum.CachedTokens += rec.CachedTokens
		sum.TotalTokens += rec.TotalTokens
		sum.EstimatedCostUSD += rec.EstimatedCostUSD
		switch rec.Outcome {
		case "ok":
			sum.SuccessRequests++
		case "canceled":
			sum.CanceledRequests++
		default:
			sum.ErrorRequests++
		}
		if rec.TimestampMs >= todayStartMs {
			sum.TodayRequests++
			sum.TodayTokens += rec.TotalTokens
			sum.TodayCostUSD += rec.EstimatedCostUSD
		}
		accumulateLogBreakdown(rec, accMap, modMap)
	}

	if sum.TotalRequests > 0 {
		sum.AvgLatencyMs = totalLatency / sum.TotalRequests
		if effective := sum.TotalRequests - sum.CanceledRequests; effective > 0 {
			sum.SuccessRatePct = float64(sum.SuccessRequests) * 100 / float64(effective)
		} else {
			sum.SuccessRatePct = 100
		}
	}
	if sum.InputTokens > 0 {
		sum.CacheHitRatePct = min(100, float64(sum.CachedTokens)*100/float64(sum.InputTokens))
	}

	models := make([]ModelStatItem, 0, len(modMap))
	for _, ma := range modMap {
		if ma.item.Requests > 0 {
			ma.item.AvgLatencyMs = ma.latencySum / ma.item.Requests
		}
		models = append(models, ma.item)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].TotalTokens != models[j].TotalTokens {
			return models[i].TotalTokens > models[j].TotalTokens
		}
		return models[i].Requests > models[j].Requests
	})
	return sum, accMap, models
}
