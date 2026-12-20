package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
)

// ManagedAccountHome 返回单账号唯一持久化隔离 CODEX_HOME（平滑继承既有 codex_wakeup_homes 的 installation_id 与模型缓存）。
func (m *Manager) ManagedAccountHome(accountID string) (string, bool, error) {
	safeID := proto.SafeAccountDirKey(accountID)
	if m.deps.Svc.Host != nil && strings.TrimSpace(m.deps.Svc.Host.Paths().DataDir) != "" {
		dataDir := m.deps.Svc.Host.Paths().DataDir
		dir := filepath.Join(dataDir, "codex_cli_homes", safeID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, fmt.Errorf("%s: %w", i18n.T("codex.homeCreateIsolatedFailed"), err)
		}
		migrateLegacyHomeSeed(filepath.Join(dataDir, "codex_wakeup_homes", safeID), dir)
		return dir, false, nil
	}
	tmp, err := os.MkdirTemp("", "motehalo-codex-cli-"+safeID+"-*")
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", i18n.T("codex.homeCreateTempFailed"), err)
	}
	return tmp, true, nil
}

func migrateLegacyHomeSeed(legacyDir, targetDir string) {
	for _, name := range []string{"installation_id", "models_cache.json"} {
		dst := filepath.Join(targetDir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := filepath.Join(legacyDir, name)
		raw, err := os.ReadFile(src)
		if err != nil || len(raw) == 0 {
			continue
		}
		_ = persistence.AtomicWriteFile(dst, raw, 0o600)
	}
}

// AccountSessionOptions 描述为单个 Codex OAuth 账号打开隔离 app-server 会话的选项。
type AccountSessionOptions struct {
	AllowExpiredWhenOfficialUsing bool
	SkipAccountLock               bool
	SkipWriteback                 bool
}

// OpenedAccountSession 封装已鉴权初始化完成的单账号隔离 app-server 会话及其收尾清理回调。
type OpenedAccountSession struct {
	Session       Session
	Account       spi.StoredAccount
	Payload       proto.Payload
	Creds         proto.Credentials
	OfficialUsing bool
	ManagedHome   string
	WorkspaceDir  string
	CLI           proto.CodexCLIStatus

	cleanupOnce func(reconcileCtx context.Context) bool
}

// Close 优雅关闭隔离 app-server，并在非官方客户端占用时回采可能轮换的新 Token。
func (o *OpenedAccountSession) Close(reconcileCtx context.Context) bool {
	if o == nil || o.cleanupOnce == nil {
		return false
	}
	fn := o.cleanupOnce
	o.cleanupOnce = nil
	return fn(reconcileCtx)
}

// OpenAccountSession 统一执行「账号锁 -> 同步本机权威态 -> 校验凭据与运行态防撞车 -> 写隔离目录与代理 -> 启动初始化 app-server」。
func (m *Manager) OpenAccountSession(ctx context.Context, acc spi.StoredAccount, opts AccountSessionOptions) (*OpenedAccountSession, error) {
	cli, err := m.RequireCompatibleCLI(ctx)
	if err != nil {
		return nil, err
	}
	var unlockAccount func()
	if !opts.SkipAccountLock && m.deps.Svc.Host != nil {
		lk := m.deps.Svc.Host.LockForAccount(proto.PlatformID, acc.ID)
		lk.Lock()
		unlockAccount = lk.Unlock
	}
	releaseLock := func() {
		if unlockAccount != nil {
			unlockAccount()
			unlockAccount = nil
		}
	}

	acc, pl, creds, officialUsing, err := m.prepareAccountCreds(ctx, acc, opts)
	if err != nil {
		releaseLock()
		return nil, err
	}
	managedHome, workspaceDir, cleanupHome, err := m.prepareIsolatedHome(acc.ID, pl, creds, officialUsing)
	if err != nil {
		releaseLock()
		return nil, err
	}
	extraEnv, removeEnv, closeBridge, err := m.buildSessionEnv(acc.ID, managedHome)
	if err != nil {
		cleanupHome()
		releaseLock()
		return nil, err
	}

	sessCtx, sessCancel := context.WithCancel(ctx)
	seq := m.registerActiveSession(sessCancel)
	factory := m.sessionFactory()
	sess, err := factory(sessCtx, LaunchConfig{
		BinaryPath: cli.BinaryPath, Version: cli.Version,
		CodexHome: managedHome, WorkDir: workspaceDir,
		ExtraEnv: extraEnv, RemoveEnv: removeEnv,
	})
	if err != nil {
		m.unregisterActiveSession(seq)
		sessCancel()
		closeBridge()
		cleanupHome()
		releaseLock()
		return nil, err
	}
	if err := sess.Initialize(sessCtx); err != nil {
		_ = sess.Close()
		m.MarkIncompatibleIfMethodNotFound(cli.BinaryPath, err)
		m.unregisterActiveSession(seq)
		sessCancel()
		closeBridge()
		cleanupHome()
		releaseLock()
		return nil, err
	}

	origCreds := creds
	return &OpenedAccountSession{
		Session: sess, Account: acc, Payload: pl, Creds: creds,
		OfficialUsing: officialUsing, ManagedHome: managedHome, WorkspaceDir: workspaceDir, CLI: cli,
		cleanupOnce: func(reconcileCtx context.Context) bool {
			defer releaseLock()
			defer cleanupHome()
			defer closeBridge()
			defer func() {
				m.unregisterActiveSession(seq)
				sessCancel()
			}()
			_ = sess.Close()
			if opts.SkipWriteback || officialUsing || m.deps.ReconcileWriteback == nil {
				return false
			}
			rCtx := reconcileCtx
			if rCtx == nil || rCtx.Err() != nil {
				var cancel context.CancelFunc
				rCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
			}
			rotated := m.deps.ReconcileWriteback(rCtx, managedHome, acc)
			if rotated && m.deps.WriteBackLocalIdle != nil && m.deps.Svc.Store != nil {
				if latest, found, gErr := m.deps.Svc.Store.GetAccount(rCtx, acc.ID); gErr == nil && found {
					m.deps.WriteBackLocalIdle(rCtx, latest, origCreds, proto.DecodePayload(latest), m.openCreds(latest))
				}
			}
			return rotated
		},
	}, nil
}

func (m *Manager) openCreds(acc spi.StoredAccount) proto.Credentials {
	if m.deps.OpenCredentials != nil {
		return m.deps.OpenCredentials(acc)
	}
	return proto.Credentials{}
}

func (m *Manager) prepareAccountCreds(ctx context.Context, acc spi.StoredAccount, opts AccountSessionOptions) (spi.StoredAccount, proto.Payload, proto.Credentials, bool, error) {
	if m.deps.SyncFromLocal != nil {
		if synced, changed := m.deps.SyncFromLocal(ctx, acc); changed {
			acc = synced
		}
	}
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return acc, pl, proto.Credentials{}, false, errors.New(i18n.T("codex.homeOAuthOnly"))
	}
	if acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned" || pl.DeviceRestricted || pl.TokenRevoked {
		return acc, pl, proto.Credentials{}, false, errors.New(i18n.T("codex.homeAccountUnusable"))
	}
	creds := m.openCreds(acc)
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		return acc, pl, creds, false, proto.IdentityMismatchError{Message: mismatchMsg}
	}
	if strings.TrimSpace(creds.AccessToken) == "" && strings.TrimSpace(creds.RefreshToken) == "" {
		return acc, pl, creds, false, errors.New(i18n.T("codex.homeMissingOAuthCreds"))
	}
	officialUsing := m.deps.IsUsedByClient != nil && m.deps.IsUsedByClient(acc, pl)
	if officialUsing && !opts.AllowExpiredWhenOfficialUsing && (strings.TrimSpace(creds.AccessToken) == "" || proto.IsJWTExpired(creds.AccessToken)) {
		return acc, pl, creds, true, errors.New(i18n.T("codex.homeOfficialClientUsing"))
	}
	return acc, pl, creds, officialUsing, nil
}

func (m *Manager) prepareIsolatedHome(accID string, pl proto.Payload, creds proto.Credentials, officialUsing bool) (managedHome, workspaceDir string, cleanup func(), err error) {
	effectiveCreds := creds
	if officialUsing && strings.TrimSpace(creds.AccessToken) != "" && !proto.IsJWTExpired(creds.AccessToken) {
		// 运行中的官方客户端持有同一 refresh_token：隔离会话只携带未过期的 access_token，杜绝并发轮换触发 refresh_token_reused。
		effectiveCreds.RefreshToken = ""
	}
	authPayload, err := proto.BuildAuthPayload(pl, effectiveCreds)
	if err != nil {
		return "", "", func() {}, fmt.Errorf("%s: %w", i18n.T("codex.homeBuildAuthFailed"), err)
	}
	managedHome, shouldRemove, err := m.ManagedAccountHome(accID)
	if err != nil {
		return "", "", func() {}, err
	}
	workspaceDir = filepath.Join(managedHome, "workspace")
	if err := os.MkdirAll(workspaceDir, 0o700); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", func() {}, fmt.Errorf("%s: %w", i18n.T("codex.homeCreateWorkspaceFailed"), err)
	}
	minimalCfg := "cli_auth_credentials_store = \"file\"\n"
	if err := persistence.AtomicWriteFile(filepath.Join(managedHome, "config.toml"), []byte(minimalCfg), 0o600); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", func() {}, fmt.Errorf("%s: %w", i18n.T("codex.homeWriteConfigFailed"), err)
	}
	authPath := filepath.Join(managedHome, "auth.json")
	merged := proto.MergeAuthJSON(authPath, authPayload)
	enc, _ := json.MarshalIndent(merged, "", "  ")
	if err := persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", func() {}, fmt.Errorf("%s: %w", i18n.T("codex.homeWriteAuthFailed"), err)
	}
	cleanup = func() {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
	}
	return managedHome, workspaceDir, cleanup, nil
}

func (m *Manager) buildSessionEnv(accID, managedHome string) (extraEnv, removeEnv []string, closeBridge func(), err error) {
	extraEnv = []string{"CODEX_HOME=" + managedHome, "NO_COLOR=1"}
	removeEnv = []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID"}
	closeBridge = func() {}
	if m.deps.Svc.Proxy == nil {
		return extraEnv, removeEnv, closeBridge, nil
	}
	proxySpec := m.deps.Svc.Proxy.ResolveEffectiveForAccount(proto.PlatformID, accID)
	if proxySpec.FailClosed && proxySpec.Mode == spi.ProxyModeProfile && proxySpec.Host == "" {
		return nil, nil, closeBridge, errors.New(i18n.T("codex.homeFailClosedNoProxy"))
	}
	bridgeURL := ""
	if proxySpec.NeedsLocalBridge() {
		br, brErr := proxy.StartLocalProxyBridge(proxySpec)
		if brErr != nil {
			return nil, nil, closeBridge, fmt.Errorf("%s: %w", i18n.T("codex.homeStartProxyBridgeFailed"), brErr)
		}
		closeBridge = br.Close
		bridgeURL = br.ProxyURL()
	}
	_, proxyEnv, proxyRemoveEnv := proxy.BuildLaunchArtifacts(proxySpec, bridgeURL)
	return append(extraEnv, proxyEnv...), append(removeEnv, proxyRemoveEnv...), closeBridge, nil
}

func (m *Manager) sessionFactory() SessionFactory {
	if m.SessionFactory != nil {
		return m.SessionFactory
	}
	return StartStdioSession
}

func (m *Manager) registerActiveSession(cancel context.CancelFunc) uint64 {
	m.activeSessionsMu.Lock()
	defer m.activeSessionsMu.Unlock()
	if m.activeSessions == nil {
		m.activeSessions = make(map[uint64]context.CancelFunc)
	}
	m.nextSessionSeq++
	seq := m.nextSessionSeq
	m.activeSessions[seq] = cancel
	m.activeWG.Add(1)
	return seq
}

func (m *Manager) unregisterActiveSession(seq uint64) {
	m.activeSessionsMu.Lock()
	_, ok := m.activeSessions[seq]
	delete(m.activeSessions, seq)
	m.activeSessionsMu.Unlock()
	if ok {
		m.activeWG.Done()
	}
}

// DrainActiveSessions 在原子升级 Codex CLI 前优雅中止并等待在途 app-server 子进程退出，防止 Windows 文件锁占用。
func (m *Manager) DrainActiveSessions(timeout time.Duration) {
	if m.deps.OnDrainBeforeUpdate != nil {
		m.deps.OnDrainBeforeUpdate()
	}
	m.activeSessionsMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.activeSessions))
	for _, fn := range m.activeSessions {
		if fn != nil {
			cancels = append(cancels, fn)
		}
	}
	m.activeSessionsMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	done := make(chan struct{})
	go func() {
		m.activeWG.Wait()
		close(done)
	}()
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// RedactError 脱敏任何可能混入的 OAuth 凭据并截断长度。
func RedactError(creds proto.Credentials, raw string) string {
	safe := logging.RedactSecrets(raw)
	for _, secret := range []string{creds.AccessToken, creds.IDToken, creds.RefreshToken, creds.APIKey} {
		if s := strings.TrimSpace(secret); len(s) >= 8 {
			safe = strings.ReplaceAll(safe, s, "[REDACTED]")
		}
	}
	return proto.TruncateRunes(safe, 800)
}
