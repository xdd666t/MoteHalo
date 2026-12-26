package webdav

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

const (
	webdavNamespace = "webdav"
	configDocKey    = "config_v1"
	syncStateDocKey = "sync_state_v1"
	secretsDocKey   = "secrets_v1"
)

type persistedConfig struct {
	Enabled       bool   `json:"enabled"`
	AutoSync      bool   `json:"autoSync"`
	URL           string `json:"url"`
	Username      string `json:"username"`
	RemoteDir     string `json:"remoteDir"`
	RetentionDays int    `json:"retentionDays"`
	IntervalHours int    `json:"intervalHours"`
}

type persistedSecrets struct {
	PasswordSealed       string `json:"passwordSealed,omitempty"`
	SyncPassphraseSealed string `json:"syncPassphraseSealed,omitempty"`
}

type persistedSyncState struct {
	LastSyncAt              int64  `json:"lastSyncAt,omitempty"`
	LastSyncStatus          string `json:"lastSyncStatus,omitempty"`
	LastSyncError           string `json:"lastSyncError,omitempty"`
	LastUploadFileName      string `json:"lastUploadFileName,omitempty"`
	LastUploadedFingerprint string `json:"lastUploadedFingerprint,omitempty"`
	LastAutoSkipAt          int64  `json:"lastAutoSkipAt,omitempty"`
	LastRestoreAt           int64  `json:"lastRestoreAt,omitempty"`
	LastRestoreFileName     string `json:"lastRestoreFileName,omitempty"`
	DismissedRemoteFileName string `json:"dismissedRemoteFileName,omitempty"`
}

// Runtime 管理 WebDAV 同步配置、SecretVault 凭据托管、并发互斥操作与定时调度。
type Runtime struct {
	mu          sync.RWMutex
	opMu        sync.Mutex
	store       *persistence.Store
	vault       *persistence.SecretVault
	paths       foundation.AppPaths
	logger      *logging.Logger
	dataPort    DataPort
	onBroadcast func(topic string, payload any)
	client      *transportClient

	deviceName   string
	config       persistedConfig
	secrets      persistedSecrets
	syncState    persistedSyncState
	operation    string
	remoteNotice *RemoteNotice

	bgCtx        context.Context
	bgCancel     context.CancelFunc
	bgWG         sync.WaitGroup
	shutdownOnce sync.Once
}

func defaultPersistedConfig() persistedConfig {
	return persistedConfig{
		Enabled:       false,
		AutoSync:      false,
		URL:           "",
		Username:      "",
		RemoteDir:     "MoteHaloBackups",
		RetentionDays: 30,
		IntervalHours: 24,
	}
}

// NewRuntime 初始化 WebDAV 运行时并启动后台启动巡检与 24h 自动备份调度。
func NewRuntime(
	paths foundation.AppPaths,
	store *persistence.Store,
	vault *persistence.SecretVault,
	logger *logging.Logger,
	dataPort DataPort,
	onBroadcast func(topic string, payload any),
) *Runtime {
	return newRuntimeWithOptions(paths, store, vault, logger, dataPort, onBroadcast, nil, true)
}

func newRuntimeWithOptions(
	paths foundation.AppPaths,
	store *persistence.Store,
	vault *persistence.SecretVault,
	logger *logging.Logger,
	dataPort DataPort,
	onBroadcast func(topic string, payload any),
	tlsCfg *tls.Config,
	startBg bool,
) *Runtime {
	hostName, _ := os.Hostname()
	if strings.TrimSpace(hostName) == "" {
		hostName = "MoteHalo-Desktop"
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	r := &Runtime{
		store:       store,
		vault:       vault,
		paths:       paths,
		logger:      logger,
		dataPort:    dataPort,
		onBroadcast: onBroadcast,
		client:      newTransportClient(tlsCfg),
		deviceName:  hostName,
		config:      defaultPersistedConfig(),
		operation:   "idle",
		bgCtx:       bgCtx,
		bgCancel:    bgCancel,
	}
	r.load()
	if startBg {
		r.startScheduler()
	}
	return r
}

func (r *Runtime) load() {
	if r.store == nil {
		return
	}
	ctx := context.Background()
	if raw, ok, err := r.store.GetDocument(ctx, webdavNamespace, configDocKey); err == nil && ok && raw != "" {
		cfg := defaultPersistedConfig()
		if json.Unmarshal([]byte(raw), &cfg) == nil {
			r.config = normalizePersistedConfig(cfg)
		}
	}
	if raw, ok, err := r.store.GetDocument(ctx, webdavNamespace, secretsDocKey); err == nil && ok && raw != "" {
		var sec persistedSecrets
		if json.Unmarshal([]byte(raw), &sec) == nil {
			r.secrets = sec
		}
	}
	if raw, ok, err := r.store.GetDocument(ctx, webdavNamespace, syncStateDocKey); err == nil && ok && raw != "" {
		var st persistedSyncState
		if json.Unmarshal([]byte(raw), &st) == nil {
			r.syncState = st
		}
	}
}

func normalizePersistedConfig(cfg persistedConfig) persistedConfig {
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.RemoteDir = strings.TrimSpace(cfg.RemoteDir)
	if cfg.RemoteDir == "" {
		cfg.RemoteDir = "MoteHaloBackups"
	}
	if cfg.RetentionDays < 0 {
		cfg.RetentionDays = 0
	} else if cfg.RetentionDays > 3650 {
		cfg.RetentionDays = 3650
	}
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = 24
	} else if cfg.IntervalHours > 168 {
		cfg.IntervalHours = 168
	}
	return cfg
}

func (r *Runtime) saveConfigLocked(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(r.config)
	if err != nil {
		return err
	}
	return r.store.PutDocument(ctx, webdavNamespace, configDocKey, string(raw), time.Now().UnixMilli())
}

func (r *Runtime) saveSecretsLocked(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(r.secrets)
	if err != nil {
		return err
	}
	return r.store.PutDocument(ctx, webdavNamespace, secretsDocKey, string(raw), time.Now().UnixMilli())
}

func (r *Runtime) saveSyncStateLocked(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(r.syncState)
	if err != nil {
		return err
	}
	return r.store.PutDocument(ctx, webdavNamespace, syncStateDocKey, string(raw), time.Now().UnixMilli())
}

func (r *Runtime) openVaultSecret(sealed string) string {
	if sealed == "" || r.vault == nil {
		return ""
	}
	plain, err := r.vault.Open(sealed)
	if err != nil {
		return ""
	}
	return plain
}

func (r *Runtime) sealVaultSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if r.vault == nil {
		return "", errors.New(i18n.T("webdav.vaultNotReady"))
	}
	return r.vault.Seal(plain)
}

// Snapshot 返回脱敏后的 WebDAV 状态视图。
func (r *Runtime) Snapshot() StatusSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var noticeCopy *RemoteNotice
	if r.remoteNotice != nil {
		cp := *r.remoteNotice
		noticeCopy = &cp
	}
	return StatusSnapshot{
		Config: ConfigView{
			Enabled:           r.config.Enabled,
			AutoSync:          r.config.AutoSync,
			URL:               r.config.URL,
			Username:          r.config.Username,
			RemoteDir:         r.config.RemoteDir,
			RetentionDays:     r.config.RetentionDays,
			IntervalHours:     r.config.IntervalHours,
			HasPassword:       strings.TrimSpace(r.secrets.PasswordSealed) != "",
			HasSyncPassphrase: strings.TrimSpace(r.secrets.SyncPassphraseSealed) != "",
		},
		Operation:           r.operation,
		DeviceName:          r.deviceName,
		LastSyncAt:          r.syncState.LastSyncAt,
		LastSyncStatus:      r.syncState.LastSyncStatus,
		LastSyncError:       r.syncState.LastSyncError,
		LastUploadFileName:  r.syncState.LastUploadFileName,
		LastAutoSkipAt:      r.syncState.LastAutoSkipAt,
		LastRestoreAt:       r.syncState.LastRestoreAt,
		LastRestoreFileName: r.syncState.LastRestoreFileName,
		RemoteNotice:        noticeCopy,
	}
}

func (r *Runtime) broadcast() {
	if r.onBroadcast != nil {
		r.onBroadcast("webdav.updated", r.Snapshot())
	}
}

func (r *Runtime) beginOperation(op string) bool {
	if !r.opMu.TryLock() {
		return false
	}
	r.mu.Lock()
	r.operation = op
	r.mu.Unlock()
	r.broadcast()
	return true
}

func (r *Runtime) endOperation() {
	r.mu.Lock()
	r.operation = "idle"
	r.mu.Unlock()
	r.opMu.Unlock()
	r.broadcast()
}

func (r *Runtime) recordSyncError(ctx context.Context, err error) {
	msg := FormatWebdavError(err)
	r.mu.Lock()
	r.syncState.LastSyncStatus = "error"
	r.syncState.LastSyncError = msg
	_ = r.saveSyncStateLocked(ctx)
	r.mu.Unlock()
	if r.logger != nil {
		r.logger.Warn("webdav", "%s", i18n.T("webdav.syncFailed", msg))
	}
}

// UpdateConfig 更新并持久化 WebDAV 配置；非空密码与主密码经 SecretVault 密封存储。
func (r *Runtime) UpdateConfig(ctx context.Context, in ConfigInput) (StatusSnapshot, error) {
	if strings.TrimSpace(in.URL) != "" {
		cleanURL, err := NormalizeBaseURL(in.URL)
		if err != nil {
			return r.Snapshot(), err
		}
		in.URL = cleanURL
	}
	cleanDir, dirErr := NormalizeRemoteDir(in.RemoteDir)
	if dirErr != nil {
		return r.Snapshot(), dirErr
	}

	r.mu.Lock()
	next := normalizePersistedConfig(persistedConfig{
		Enabled:       in.Enabled,
		AutoSync:      in.AutoSync,
		URL:           in.URL,
		Username:      in.Username,
		RemoteDir:     cleanDir,
		RetentionDays: in.RetentionDays,
		IntervalHours: in.IntervalHours,
	})
	if strings.TrimSpace(in.Password) != "" {
		sealed, err := r.sealVaultSecret(in.Password)
		if err != nil {
			r.mu.Unlock()
			return r.Snapshot(), err
		}
		r.secrets.PasswordSealed = sealed
		if err = r.saveSecretsLocked(ctx); err != nil {
			r.mu.Unlock()
			return r.Snapshot(), err
		}
	}
	if strings.TrimSpace(in.SyncPassphrase) != "" {
		sealed, err := r.sealVaultSecret(strings.TrimSpace(in.SyncPassphrase))
		if err != nil {
			r.mu.Unlock()
			return r.Snapshot(), err
		}
		r.secrets.SyncPassphraseSealed = sealed
		if err = r.saveSecretsLocked(ctx); err != nil {
			r.mu.Unlock()
			return r.Snapshot(), err
		}
	}
	prev := r.config
	targetChanged := prev.URL != next.URL || prev.Username != next.Username || prev.RemoteDir != next.RemoteDir
	r.config = next
	if targetChanged {
		r.syncState.LastUploadedFingerprint = ""
		r.syncState.LastUploadFileName = ""
		r.syncState.LastAutoSkipAt = 0
		r.syncState.DismissedRemoteFileName = ""
		r.syncState.LastRestoreFileName = ""
		r.remoteNotice = nil
		if stErr := r.saveSyncStateLocked(ctx); stErr != nil {
			r.mu.Unlock()
			return r.Snapshot(), stErr
		}
	}
	err := r.saveConfigLocked(ctx)
	r.mu.Unlock()
	if err != nil {
		return r.Snapshot(), err
	}
	r.broadcast()
	return r.Snapshot(), nil
}

func (r *Runtime) resolveCredentials(override *ConfigInput) (cfg persistedConfig, webdavPass, syncPass string, err error) {
	r.mu.RLock()
	cfg = r.config
	webdavPass = r.openVaultSecret(r.secrets.PasswordSealed)
	syncPass = r.openVaultSecret(r.secrets.SyncPassphraseSealed)
	r.mu.RUnlock()

	if override != nil {
		if strings.TrimSpace(override.URL) != "" {
			cfg.URL = strings.TrimSpace(override.URL)
		}
		if strings.TrimSpace(override.Username) != "" {
			cfg.Username = strings.TrimSpace(override.Username)
		}
		if strings.TrimSpace(override.RemoteDir) != "" {
			cfg.RemoteDir = strings.TrimSpace(override.RemoteDir)
		}
		if strings.TrimSpace(override.Password) != "" {
			webdavPass = override.Password
		}
		if strings.TrimSpace(override.SyncPassphrase) != "" {
			syncPass = strings.TrimSpace(override.SyncPassphrase)
		}
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return cfg, "", "", errors.New(i18n.T("webdav.enterServerURL"))
	}
	if strings.TrimSpace(cfg.Username) == "" {
		return cfg, "", "", errors.New(i18n.T("webdav.enterUsername"))
	}
	if strings.TrimSpace(webdavPass) == "" {
		return cfg, "", "", errors.New(i18n.T("webdav.enterAppPassword"))
	}
	return cfg, webdavPass, syncPass, nil
}

// DismissRemoteNotice 忽略本次远端较新快照提醒（持久化文件名防重复打扰）。
func (r *Runtime) DismissRemoteNotice(ctx context.Context) (StatusSnapshot, error) {
	r.mu.Lock()
	if r.remoteNotice != nil && r.remoteNotice.FileName != "" {
		r.syncState.DismissedRemoteFileName = r.remoteNotice.FileName
		_ = r.saveSyncStateLocked(ctx)
	}
	r.remoteNotice = nil
	r.mu.Unlock()
	r.broadcast()
	return r.Snapshot(), nil
}
