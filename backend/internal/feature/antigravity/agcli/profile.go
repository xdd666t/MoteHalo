package agcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/proto"
)

type CLIRunner func(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error)

type Deps struct {
	Svc          spi.RuntimeServices
	InstallRoots func(ctx context.Context) []string
}

type Manager struct {
	deps Deps

	AgyBinaryOverride    string
	AgyManifestBaseURL   string
	AgyAllowLoopbackTest bool
	AgyRunner            CLIRunner

	verMu      sync.Mutex
	verBin     string
	verSize    int64
	verModNano int64
	verChecked bool
	verErr     *QuotaError

	probeMu    sync.Mutex
	probeCache *probeCache

	installMu  sync.Mutex
	installJob *installJob

	latestMu        sync.Mutex
	latestVerCache  string
	latestCheckedAt time.Time

	profileMu    sync.Mutex
	profileLocks map[string]*sync.Mutex
}

func NewManager(deps Deps) *Manager {
	return &Manager{deps: deps}
}

func (m *Manager) installRoots(ctx context.Context) []string {
	if m.deps.InstallRoots != nil {
		return m.deps.InstallRoots(ctx)
	}
	return nil
}

func safeProfileDirKey(acc spi.StoredAccount) string {
	seed := strings.TrimSpace(spi.NonEmptyOr(acc.ID, acc.Identity))
	if seed == "" {
		return "default"
	}
	sum := sha256.Sum256([]byte(strings.ToLower(seed)))
	return hex.EncodeToString(sum[:16])
}

func (m *Manager) lockCLIProfile(key string) func() {
	m.profileMu.Lock()
	if m.profileLocks == nil {
		m.profileLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := m.profileLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		m.profileLocks[key] = mu
	}
	m.profileMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// prepareCLIHome 为指定账号分配持久化隔离 HOME 目录（<DataDir>/agy_profiles/<hash>），
// 保留 agy 本地状态避免每次请求伪装成“全新设备”；若无 DataDir 则回落为临时目录。
func (m *Manager) prepareCLIHome(acc spi.StoredAccount) (string, func(), error) {
	if m.deps.Svc.Host != nil && strings.TrimSpace(m.deps.Svc.Host.Paths().DataDir) != "" {
		key := safeProfileDirKey(acc)
		unlock := m.lockCLIProfile(key)
		home := filepath.Join(m.deps.Svc.Host.Paths().DataDir, "agy_profiles", key)
		if err := os.MkdirAll(home, 0o700); err != nil {
			unlock()
			return "", nil, err
		}
		_ = os.Chmod(home, 0o700)
		return home, unlock, nil
	}
	tmpHome, err := os.MkdirTemp("", "motehalo-agy-*")
	if err != nil {
		return "", nil, err
	}
	_ = os.Chmod(tmpHome, 0o700)
	return tmpHome, func() { _ = os.RemoveAll(tmpHome) }, nil
}

func resetRunCLILog(profileDir string) {
	if strings.TrimSpace(profileDir) == "" {
		return
	}
	_ = os.Remove(filepath.Join(profileDir, "cli.log"))
}

// HasMissingAICodeScopeLog 检查本次 agy CLI 日志是否报告 OAuth Token 缺少 aicode scope。
func HasMissingAICodeScopeLog(profileDir string) bool {
	buf, err := readTailBytes(filepath.Join(profileDir, "cli.log"), 512*1024)
	if err != nil || len(buf) == 0 {
		return false
	}
	low := strings.ToLower(string(buf))
	return strings.Contains(low, "oauth token lacks "+strings.ToLower(proto.AICodeScopeMarker)) ||
		strings.Contains(low, "access_token_scope_insufficient")
}

// ShouldSkipCreditsProbe 根据已缓存的 OAuth scope 状态判断是否跳过注定回退的 /credits 探测。
func ShouldSkipCreditsProbe(pl proto.Payload, missingFromUsage bool) bool {
	if missingFromUsage || strings.TrimSpace(pl.ScopeWarning) != "" {
		return true
	}
	scope := strings.TrimSpace(pl.OAuthScope)
	return scope != "" && !strings.Contains(scope, proto.AICodeScopeMarker)
}
