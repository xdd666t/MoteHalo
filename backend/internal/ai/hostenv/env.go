package hostenv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

// Env 统一封装 AI 微内核对宿主机目录、凭据库、进程控制、密钥库、HTTP、风控与细粒度并发锁的可注入依赖。
type Env struct {
	AppPaths     foundation.AppPaths
	Home         string
	AppData      string
	LocalApp     string
	Isolated     bool
	CredStore    spi.CredentialStore
	ProcLauncher spi.ClientLauncher
	SecretVault  *persistence.SecretVault
	Log          *logging.Logger
	Client       *http.Client
	OnBroadcast  func(topic string, payload any)

	oauthWebViewMu   sync.RWMutex
	oauthWebViewHost contract.OAuthWebViewHost

	RefreshFlight *AccountRefreshFlight
	RiskGuard     *RiskGuardState

	accountLocks        sync.Map // string(platform:id) -> *sync.Mutex
	platformSwitchLocks sync.Map // string(switch:platform) -> *sync.Mutex
}

var _ spi.HostServices = (*Env)(nil)

func (e *Env) Paths() foundation.AppPaths     { return e.AppPaths }
func (e *Env) HomeDir() string                { return e.Home }
func (e *Env) AppDataDir() string             { return e.AppData }
func (e *Env) LocalAppDir() string            { return e.LocalApp }
func (e *Env) IsolatedHost() bool             { return e.Isolated }
func (e *Env) Vault() *persistence.SecretVault { return e.SecretVault }
func (e *Env) Logger() *logging.Logger        { return e.Log }
func (e *Env) HTTPClient() *http.Client       { return e.Client }
func (e *Env) Creds() spi.CredentialStore     { return e.CredStore }
func (e *Env) Launcher() spi.ClientLauncher   { return e.ProcLauncher }
func (e *Env) OAuthWebView() contract.OAuthWebViewHost {
	if e == nil {
		return nil
	}
	e.oauthWebViewMu.RLock()
	defer e.oauthWebViewMu.RUnlock()
	return e.oauthWebViewHost
}

func (e *Env) SetOAuthWebViewHost(host contract.OAuthWebViewHost) {
	if e == nil {
		return
	}
	e.oauthWebViewMu.Lock()
	e.oauthWebViewHost = host
	e.oauthWebViewMu.Unlock()
}

func (e *Env) LockForAccount(platformID, accountID string) *sync.Mutex {
	key := strings.ToLower(strings.TrimSpace(platformID)) + ":" + strings.TrimSpace(accountID)
	val, _ := e.accountLocks.LoadOrStore(key, &sync.Mutex{})
	return val.(*sync.Mutex)
}

func (e *Env) LockForPlatformSwitch(platformID string) *sync.Mutex {
	key := "switch:" + strings.ToLower(strings.TrimSpace(platformID))
	val, _ := e.platformSwitchLocks.LoadOrStore(key, &sync.Mutex{})
	return val.(*sync.Mutex)
}

func (e *Env) SealSecret(plain string) (string, error) {
	if plain == "" || e == nil || e.SecretVault == nil {
		return plain, nil
	}
	return e.SecretVault.Seal(plain)
}

func (e *Env) OpenSecret(sealed string) string {
	if sealed == "" || e == nil || e.SecretVault == nil {
		return sealed
	}
	plain, err := e.SecretVault.Open(sealed)
	if err != nil {
		return ""
	}
	return plain
}

func (e *Env) SleepWithJitter(ctx context.Context, minMs, maxMs int) bool {
	isolated := true
	if e != nil {
		isolated = e.Isolated
	}
	return SleepWithJitter(ctx, isolated, minMs, maxMs)
}

func (e *Env) RecordRateLimit(platformID, accountID string, retryAfter time.Duration, reason string, platformWide bool) time.Duration {
	if e == nil || e.RiskGuard == nil {
		return 0
	}
	return e.RiskGuard.RecordRateLimitOrRisk(platformID, accountID, retryAfter, reason, platformWide)
}

func (e *Env) ClearAccountBackoff(platformID, accountID string) {
	if e == nil || e.RiskGuard == nil {
		return
	}
	e.RiskGuard.ClearAccountBackoff(platformID, accountID)
}

func (e *Env) DoSingleFlight(ctx context.Context, key string, fn func() error) error {
	if e == nil || e.RefreshFlight == nil {
		return fn()
	}
	return e.RefreshFlight.Do(ctx, key, fn)
}

func (e *Env) Broadcast(topic string, payload any) {
	if e != nil && e.OnBroadcast != nil {
		e.OnBroadcast(topic, payload)
	}
}

func FileExistsRegular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func CopyFileSimple(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func CopyDirIfMissing(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	for _, entry := range entries {
		sPath := filepath.Join(src, entry.Name())
		dPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err = CopyDirIfMissing(sPath, dPath); err != nil {
				return err
			}
			continue
		}
		if !FileExistsRegular(dPath) {
			if err = CopyFileSimple(sPath, dPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// StripJSONKeys 从 JSON 对象中剔除指定的冗余字段并返回紧凑编码；若输入非法或未命中任何键则原样返回。
func StripJSONKeys(raw json.RawMessage, keys ...string) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" || len(keys) == 0 {
		return raw
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || len(m) == 0 {
		return raw
	}
	removed := false
	for _, k := range keys {
		if _, ok := m[k]; ok {
			delete(m, k)
			removed = true
		}
	}
	if !removed {
		return raw
	}
	if len(m) == 0 {
		return nil
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}
