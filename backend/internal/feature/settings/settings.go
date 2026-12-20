package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	settingsNamespace = "settings"
	settingsDocKey    = "app_settings"
)

// AppearanceSettings 定义统一外观四件套（单套冷浅灰/冷夜骨架 + 360° WCAG 色轮 + 字号 + rem 缩放）。
type AppearanceSettings struct {
	ThemeMode   string `json:"themeMode"`   // "system" | "light" | "dark"
	AccentColor string `json:"accentColor"` // "#2563EB" 等任意 HEX
	FontSize    int    `json:"fontSize"`    // 14 | 16 | 18
	UIScale     int    `json:"uiScale"`     // 90..125 (通过 rem 缩放，严禁 :root zoom)
}

// BehaviorSettings 定义窗口关闭、开机自启与下载源加速策略。
type BehaviorSettings struct {
	CloseToTray          bool   `json:"closeToTray"`
	OpenAtLogin          bool   `json:"openAtLogin"`
	StartMinimizedToTray bool   `json:"startMinimizedToTray"`
	HideDockIcon         bool   `json:"hideDockIcon"`
	DownloadMirrorPrefix string `json:"downloadMirrorPrefix"`
}

// UnmarshalJSON 确保旧版本配置或备份快照缺省新增布尔字段时平滑继承安全默认值。
func (b *BehaviorSettings) UnmarshalJSON(data []byte) error {
	type rawBehavior struct {
		CloseToTray          *bool  `json:"closeToTray"`
		OpenAtLogin          *bool  `json:"openAtLogin"`
		StartMinimizedToTray *bool  `json:"startMinimizedToTray"`
		HideDockIcon         *bool  `json:"hideDockIcon"`
		DownloadMirrorPrefix string `json:"downloadMirrorPrefix"`
	}
	var raw rawBehavior
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	b.CloseToTray = true
	if raw.CloseToTray != nil {
		b.CloseToTray = *raw.CloseToTray
	}
	b.OpenAtLogin = false
	if raw.OpenAtLogin != nil {
		b.OpenAtLogin = *raw.OpenAtLogin
	}
	b.StartMinimizedToTray = true
	if raw.StartMinimizedToTray != nil {
		b.StartMinimizedToTray = *raw.StartMinimizedToTray
	}
	b.HideDockIcon = false
	if raw.HideDockIcon != nil {
		b.HideDockIcon = *raw.HideDockIcon
	}
	b.DownloadMirrorPrefix = raw.DownloadMirrorPrefix
	return nil
}

// AppSettings 是 MoteHalo 全局设置根结构。
type AppSettings struct {
	Locale     string             `json:"locale"`
	Appearance AppearanceSettings `json:"appearance"`
	Behavior   BehaviorSettings   `json:"behavior"`
}

// UnmarshalJSON 确保旧版本配置缺少 locale 时默认回退简体中文。
func (a *AppSettings) UnmarshalJSON(data []byte) error {
	type rawAppSettings struct {
		Locale     string             `json:"locale"`
		Appearance AppearanceSettings `json:"appearance"`
		Behavior   BehaviorSettings   `json:"behavior"`
	}
	var raw rawAppSettings
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Locale = string(i18n.NormalizeLocale(raw.Locale))
	a.Appearance = raw.Appearance
	a.Behavior = raw.Behavior
	return nil
}

// Snapshot 返回给前端的设置与运行路径状态。
type Snapshot struct {
	Settings    AppSettings              `json:"settings"`
	Startup     foundation.StartupStatus `json:"startup"`
	DataDir     string                   `json:"dataDir"`
	EnginesDir  string                   `json:"enginesDir"`
	BackupsDir  string                   `json:"backupsDir"`
	AppVersion  string                   `json:"appVersion"`
	HostOS      string                   `json:"hostOs"`
	NativeReady bool                     `json:"nativeReady"`
}

func DefaultSettings() AppSettings {
	return AppSettings{
		Locale: string(i18n.DefaultLocale),
		Appearance: AppearanceSettings{
			ThemeMode:   "system",
			AccentColor: "#2563EB",
			FontSize:    14,
			UIScale:     100,
		},
		Behavior: BehaviorSettings{
			CloseToTray:          true,
			OpenAtLogin:          false,
			StartMinimizedToTray: true,
			DownloadMirrorPrefix: "",
		},
	}
}

type Runtime struct {
	mu               sync.RWMutex
	store            *persistence.Store
	paths            foundation.AppPaths
	current          AppSettings
	onBroadcast      func(topic string, payload any)
	onHideDockChange func(bool)
}

// SetOnHideDockIconChanged 注册 macOS Dock 图标显隐偏好变更时的宿主原生回调。
func (r *Runtime) SetOnHideDockIconChanged(fn func(bool)) {
	r.mu.Lock()
	r.onHideDockChange = fn
	r.mu.Unlock()
}

func NewRuntime(store *persistence.Store, paths foundation.AppPaths, onBroadcast func(topic string, payload any)) *Runtime {
	r := &Runtime{
		store:       store,
		paths:       paths,
		current:     DefaultSettings(),
		onBroadcast: onBroadcast,
	}
	r.load()
	return r
}

func (r *Runtime) load() {
	if r.store == nil {
		return
	}
	raw, ok, err := r.store.GetDocument(context.Background(), settingsNamespace, settingsDocKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return
	}
	loaded := DefaultSettings()
	if json.Unmarshal([]byte(raw), &loaded) == nil {
		r.current = normalizeSettings(loaded)
	}
	i18n.SetLocale(i18n.NormalizeLocale(r.current.Locale))
}

func normalizeSettings(s AppSettings) AppSettings {
	s.Locale = string(i18n.NormalizeLocale(s.Locale))
	mode := strings.ToLower(strings.TrimSpace(s.Appearance.ThemeMode))
	if mode != "light" && mode != "dark" && mode != "system" {
		mode = "system"
	}
	s.Appearance.ThemeMode = mode
	accent := strings.TrimSpace(s.Appearance.AccentColor)
	if !strings.HasPrefix(accent, "#") || (len(accent) != 7 && len(accent) != 4) {
		accent = "#2563EB"
	}
	s.Appearance.AccentColor = strings.ToUpper(accent)
	if s.Appearance.FontSize != 14 && s.Appearance.FontSize != 16 && s.Appearance.FontSize != 18 {
		s.Appearance.FontSize = 14
	}
	if s.Appearance.UIScale < 85 || s.Appearance.UIScale > 130 {
		s.Appearance.UIScale = 100
	}
	s.Behavior.DownloadMirrorPrefix = strings.TrimRight(strings.TrimSpace(s.Behavior.DownloadMirrorPrefix), "/")
	return s
}

func (r *Runtime) Snapshot() Snapshot {
	nativeReady := foundation.IsDesktopNativeReady()
	startup := foundation.InspectOpenAtLogin()

	r.mu.Lock()
	if nativeReady {
		r.current.Behavior.OpenAtLogin = startup.Enabled
	}
	cur := r.current
	r.mu.Unlock()

	return Snapshot{
		Settings:    cur,
		Startup:     startup,
		DataDir:     r.paths.DataDir,
		EnginesDir:  r.paths.EnginesDir,
		BackupsDir:  r.paths.BackupsDir,
		AppVersion:  foundation.AppVersion(),
		HostOS:      runtime.GOOS,
		NativeReady: nativeReady,
	}
}

// ReconcileStartupOnLaunch 在桌面宿主就绪后核验系统开机自启状态；
// 若历史持久化配置已开启自启但注册表指向旧路径（如换目录安装），自动自愈更新为当前程序路径。
func (r *Runtime) ReconcileStartupOnLaunch(ctx context.Context) Snapshot {
	if !foundation.IsDesktopNativeReady() {
		return r.Snapshot()
	}
	r.mu.RLock()
	persistedOpenAtLogin := r.current.Behavior.OpenAtLogin
	r.mu.RUnlock()

	status := foundation.InspectOpenAtLogin()
	if persistedOpenAtLogin && status.State == foundation.StartupStateStalePath {
		if err := foundation.SetOpenAtLogin(true); err == nil {
			status = foundation.InspectOpenAtLogin()
		}
	}

	r.mu.Lock()
	changed := r.current.Behavior.OpenAtLogin != status.Enabled
	r.current.Behavior.OpenAtLogin = status.Enabled
	cur := r.current
	r.mu.Unlock()

	if changed && status.State != foundation.StartupStateBlockedBySystem {
		_ = r.persistDocument(ctx, cur)
	}
	return r.Snapshot()
}

func (r *Runtime) persistDocument(ctx context.Context, s AppSettings) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	if err = r.store.PutDocument(ctx, settingsNamespace, settingsDocKey, string(raw), now); err != nil {
		return err
	}
	_, _ = r.store.WriteTraceBatch(ctx, map[string]string{
		"settings.locale":        s.Locale,
		"settings.theme_mode":    s.Appearance.ThemeMode,
		"settings.accent_color":  s.Appearance.AccentColor,
		"settings.font_size":     fmt.Sprintf("%d", s.Appearance.FontSize),
		"settings.ui_scale":      fmt.Sprintf("%d", s.Appearance.UIScale),
		"settings.close_to_tray": fmt.Sprintf("%t", s.Behavior.CloseToTray),
	}, now)
	return nil
}

func (r *Runtime) Update(ctx context.Context, next AppSettings) (Snapshot, error) {
	return r.applySettings(ctx, next, false)
}

// UpdateFromBackup 供本地备份恢复与 WebDAV 云端同步使用：恢复全部偏好并在桌面原生态下尽力同步开机自启，不因跨机环境阻断恢复。
func (r *Runtime) UpdateFromBackup(ctx context.Context, next AppSettings) (Snapshot, error) {
	return r.applySettings(ctx, next, true)
}

func syncOpenAtLoginSetting(desired, prev, tolerantStartup bool) (bool, error) {
	if !foundation.IsDesktopNativeReady() {
		if desired == prev {
			return desired, nil
		}
		if tolerantStartup {
			return prev, nil
		}
		return prev, fmt.Errorf("%s", i18n.T("settings.startupHeadless"))
	}
	live := foundation.InspectOpenAtLogin()
	needSync := desired != prev ||
		(desired && live.State != foundation.StartupStateEnabled) ||
		(!desired && live.State == foundation.StartupStateEnabled)
	if !needSync {
		return desired, nil
	}
	if err := foundation.SetOpenAtLogin(desired); err != nil {
		if tolerantStartup {
			return live.Enabled, nil
		}
		return prev, fmt.Errorf("%s: %w", i18n.T("settings.syncStartupFailed"), err)
	}
	verified := foundation.InspectOpenAtLogin()
	if verified.Enabled == desired {
		return desired, nil
	}
	if tolerantStartup {
		return verified.Enabled, nil
	}
	reason := strings.TrimSpace(verified.Detail)
	if reason == "" {
		reason = i18n.T("settings.startupCheckPerm")
	}
	return prev, fmt.Errorf("%s", i18n.T("settings.startupVerifyFailed", reason))
}

func (r *Runtime) applySettings(ctx context.Context, next AppSettings, tolerantStartup bool) (Snapshot, error) {
	normalized := normalizeSettings(next)
	r.mu.RLock()
	prevOpenAtLogin := r.current.Behavior.OpenAtLogin
	r.mu.RUnlock()

	syncedOpenAtLogin, err := syncOpenAtLoginSetting(normalized.Behavior.OpenAtLogin, prevOpenAtLogin, tolerantStartup)
	if err != nil {
		return r.Snapshot(), err
	}
	normalized.Behavior.OpenAtLogin = syncedOpenAtLogin

	if err := r.persistDocument(ctx, normalized); err != nil {
		return r.Snapshot(), err
	}

	r.mu.Lock()
	prevLocale := r.current.Locale
	r.current = normalized
	dockCb := r.onHideDockChange
	r.mu.Unlock()

	i18n.SetLocale(i18n.NormalizeLocale(normalized.Locale))
	if dockCb != nil {
		dockCb(normalized.Behavior.HideDockIcon)
	}
	snap := r.Snapshot()
	if r.onBroadcast != nil {
		if prevLocale != normalized.Locale {
			r.onBroadcast("trace.updated", map[string]any{"updates": map[string]string{"settings.locale": normalized.Locale}})
		}
		r.onBroadcast("settings.updated", snap)
	}
	return snap, nil
}

// SyncLocaleFromTrace 在 OperationTrace 批量写入或 WebDAV replace 变更 settings.locale 时同步全局语言与设置文档。
func (r *Runtime) SyncLocaleFromTrace(ctx context.Context, raw string) (Snapshot, bool) {
	nextLocale := string(i18n.NormalizeLocale(raw))
	r.mu.Lock()
	if r.current.Locale == nextLocale {
		r.mu.Unlock()
		i18n.SetLocale(i18n.NormalizeLocale(nextLocale))
		return r.Snapshot(), false
	}
	r.current.Locale = nextLocale
	cur := r.current
	r.mu.Unlock()

	_ = r.persistDocument(ctx, cur)
	i18n.SetLocale(i18n.NormalizeLocale(nextLocale))
	snap := r.Snapshot()
	if r.onBroadcast != nil {
		r.onBroadcast("settings.updated", snap)
	}
	return snap, true
}

// ExportBackup 导出设置与配置快照；若提供 passphrase 则使用 PBKDF2+AES-256-GCM 加密并附带单文件离线 HTML 解密器。
func (r *Runtime) ExportBackup(passphrase string, extraPayload map[string]any) (string, string, error) {
	bundle := map[string]any{
		"format":     "motehalo-backup-v1",
		"version":    foundation.AppVersion(),
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"settings":   r.Snapshot().Settings,
	}
	for k, v := range extraPayload {
		bundle[k] = v
	}
	ts := time.Now().Format("20060102-150405")
	if strings.TrimSpace(passphrase) == "" {
		plainJSON, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			return "", "", err
		}
		outPath := filepath.Join(r.paths.BackupsDir, fmt.Sprintf("motehalo-backup-%s.json", ts))
		if writeErr := persistence.AtomicWriteFile(outPath, plainJSON, 0o600); writeErr != nil {
			return "", "", writeErr
		}
		return outPath, "", nil
	}

	compactJSON, err := json.Marshal(bundle)
	if err != nil {
		return "", "", err
	}
	compressed, err := persistence.GzipCompress(compactJSON)
	if err != nil {
		return "", "", err
	}
	salt, nonce, ct, iters, encErr := persistence.EncryptWithPassphrase(passphrase, compressed)
	if encErr != nil {
		return "", "", encErr
	}
	envelope := map[string]any{
		"format":      "motehalo-encrypted-backup-v1",
		"kdf":         "PBKDF2-SHA256",
		"cipher":      "AES-256-GCM",
		"compression": "gzip",
		"iterations":  iters,
		"salt":        salt,
		"nonce":       nonce,
		"ciphertext":  ct,
		"exportedAt":  time.Now().UTC().Format(time.RFC3339),
	}
	encBytes, err := json.Marshal(envelope)
	if err != nil {
		return "", "", err
	}

	encPath := filepath.Join(r.paths.BackupsDir, fmt.Sprintf("motehalo-backup-%s.motehalo.enc.json", ts))
	if err = persistence.AtomicWriteFile(encPath, encBytes, 0o600); err != nil {
		return "", "", err
	}
	htmlPath := filepath.Join(r.paths.BackupsDir, fmt.Sprintf("motehalo-decryptor-%s.html", ts))
	htmlDoc := BuildOfflineDecryptorHTML(string(encBytes))
	if err = persistence.AtomicWriteFile(htmlPath, []byte(htmlDoc), 0o644); err != nil {
		return encPath, "", err
	}
	return encPath, htmlPath, nil
}

// ComputeDirectoryBytes 计算目录真实磁盘占用字节数。
func ComputeDirectoryBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
