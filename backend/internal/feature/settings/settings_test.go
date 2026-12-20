package settings

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type fakeDesktopBridge struct {
	mu      sync.Mutex
	ready   bool
	status  foundation.StartupStatus
	setErr  error
	setFn   func(enabled bool) error
	setLog  []bool
}

func (b *fakeDesktopBridge) IsReady() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready
}
func (b *fakeDesktopBridge) PickDirectories(string, string, bool) ([]string, error) { return nil, nil }
func (b *fakeDesktopBridge) PickFiles(string, string, bool, []foundation.FileFilter) ([]string, error) {
	return nil, nil
}
func (b *fakeDesktopBridge) PickFileOrDirectory(string, string) (string, error) {
	return "", nil
}
func (b *fakeDesktopBridge) SaveFileDialog(string, string, []foundation.FileFilter) (string, error) {
	return "", nil
}
func (b *fakeDesktopBridge) OpenPath(string) error         { return nil }
func (b *fakeDesktopBridge) ShowItemInFolder(string)       {}
func (b *fakeDesktopBridge) OpenExternal(string) error     { return nil }
func (b *fakeDesktopBridge) WriteClipboardText(string)     {}
func (b *fakeDesktopBridge) ReadClipboardText() string     { return "" }
func (b *fakeDesktopBridge) OpenAtLogin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status.Enabled
}
func (b *fakeDesktopBridge) InspectOpenAtLogin() foundation.StartupStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}
func (b *fakeDesktopBridge) SetOpenAtLogin(enabled bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.setLog = append(b.setLog, enabled)
	if b.setErr != nil {
		return b.setErr
	}
	if b.setFn != nil {
		return b.setFn(enabled)
	}
	if enabled {
		b.status = foundation.StartupStatus{
			State:          foundation.StartupStateEnabled,
			Enabled:        true,
			RegisteredPath: `D:\MoteHalo\MoteHalo.exe`,
			CurrentExePath: `D:\MoteHalo\MoteHalo.exe`,
			Detail:         "已生效",
		}
	} else {
		b.status = foundation.StartupStatus{
			State:          foundation.StartupStateDisabled,
			Enabled:        false,
			CurrentExePath: `D:\MoteHalo\MoteHalo.exe`,
			Detail:         "未启用",
		}
	}
	return nil
}

func withFakeBridge(t *testing.T, b foundation.NativeDesktopBridge) {
	t.Helper()
	foundation.RegisterNativeDesktopBridge(b)
	t.Cleanup(func() {
		foundation.RegisterNativeDesktopBridge(nil)
	})
}

func newTestSettingsRuntime(t *testing.T) (*Runtime, *persistence.Store) {
	t.Helper()
	dir := t.TempDir()
	paths, err := foundation.ResolveAppPaths(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewRuntime(store, paths, nil), store
}

func TestBehaviorSettingsLegacyUnmarshalDefaults(t *testing.T) {
	var legacy AppSettings
	raw := `{"appearance":{"themeMode":"dark","accentColor":"#2563EB","fontSize":16,"uiScale":105},"behavior":{"openAtLogin":true,"downloadMirrorPrefix":"https://ghfast.top"}}`
	if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
		t.Fatalf("unmarshal legacy settings failed: %v", err)
	}
	if !legacy.Behavior.CloseToTray {
		t.Fatal("expected legacy behavior without closeToTray to default true")
	}
	if !legacy.Behavior.StartMinimizedToTray {
		t.Fatal("expected legacy behavior without startMinimizedToTray to default true")
	}
	if !legacy.Behavior.OpenAtLogin {
		t.Fatal("expected openAtLogin true preserved")
	}

	var explicitFalse AppSettings
	rawFalse := `{"behavior":{"closeToTray":false,"openAtLogin":true,"startMinimizedToTray":false}}`
	if err := json.Unmarshal([]byte(rawFalse), &explicitFalse); err != nil {
		t.Fatalf("unmarshal explicit false failed: %v", err)
	}
	if explicitFalse.Behavior.CloseToTray || explicitFalse.Behavior.StartMinimizedToTray {
		t.Fatalf("expected explicit false preserved, got %+v", explicitFalse.Behavior)
	}
}

func TestSettingsOpenAtLoginUnsupportedRejectsInteractiveToggleButAllowsBackup(t *testing.T) {
	withFakeBridge(t, nil)
	rt, _ := newTestSettingsRuntime(t)

	next := DefaultSettings()
	next.Behavior.OpenAtLogin = true
	if _, err := rt.Update(context.Background(), next); err == nil || !strings.Contains(err.Error(), "开发或无头模式") {
		t.Fatalf("expected unsupported error on interactive openAtLogin toggle, got %v", err)
	}

	next.Appearance.ThemeMode = "dark"
	next.Behavior.StartMinimizedToTray = false
	snap, err := rt.UpdateFromBackup(context.Background(), next)
	if err != nil {
		t.Fatalf("UpdateFromBackup should succeed when bridge not ready: %v", err)
	}
	if snap.Settings.Appearance.ThemeMode != "dark" || snap.Settings.Behavior.StartMinimizedToTray {
		t.Fatalf("unexpected backup-restored settings: %+v", snap.Settings)
	}
	if snap.Settings.Behavior.OpenAtLogin {
		t.Fatal("expected openAtLogin to stay false in non-native mode")
	}
	if snap.Startup.State != foundation.StartupStateUnsupported {
		t.Fatalf("expected startup state unsupported, got %+v", snap.Startup)
	}
}

func TestSettingsReconcileAutoHealsStalePath(t *testing.T) {
	fb := &fakeDesktopBridge{
		ready: true,
		status: foundation.StartupStatus{
			State:          foundation.StartupStateStalePath,
			Enabled:        false,
			RegisteredPath: `C:\OldDir\MoteHalo.exe`,
			CurrentExePath: `D:\MoteHalo\MoteHalo.exe`,
			Detail:         "旧路径",
		},
	}
	withFakeBridge(t, fb)

	dir := t.TempDir()
	paths, err := foundation.ResolveAppPaths(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 模拟数据库持久化记录用户曾启用开机自启
	persisted := DefaultSettings()
	persisted.Behavior.OpenAtLogin = true
	raw, _ := json.Marshal(persisted)
	if err := store.PutDocument(context.Background(), settingsNamespace, settingsDocKey, string(raw), 1); err != nil {
		t.Fatal(err)
	}

	rt := NewRuntime(store, paths, nil)
	snap := rt.ReconcileStartupOnLaunch(context.Background())
	if !snap.Settings.Behavior.OpenAtLogin || snap.Startup.State != foundation.StartupStateEnabled {
		t.Fatalf("expected stale path auto-healed to enabled, got settings=%+v startup=%+v", snap.Settings.Behavior, snap.Startup)
	}
	if len(fb.setLog) != 1 || !fb.setLog[0] {
		t.Fatalf("expected SetOpenAtLogin(true) called once, got %v", fb.setLog)
	}
}

func TestSettingsSnapshotLiveReflectsSystemBlockedAndRepairWorks(t *testing.T) {
	fb := &fakeDesktopBridge{
		ready: true,
		status: foundation.StartupStatus{
			State:          foundation.StartupStateBlockedBySystem,
			Enabled:        false,
			RegisteredPath: `D:\MoteHalo\MoteHalo.exe`,
			CurrentExePath: `D:\MoteHalo\MoteHalo.exe`,
			Detail:         "已被任务管理器禁用",
		},
	}
	withFakeBridge(t, fb)

	rt, _ := newTestSettingsRuntime(t)
	snap := rt.Snapshot()
	if snap.Startup.State != foundation.StartupStateBlockedBySystem || snap.Settings.Behavior.OpenAtLogin {
		t.Fatalf("expected live blocked_by_system state, got %+v", snap)
	}

	// 修改外观不应误删任务管理器禁用记录
	next := snap.Settings
	next.Appearance.FontSize = 16
	snap2, err := rt.Update(context.Background(), next)
	if err != nil {
		t.Fatalf("appearance update failed: %v", err)
	}
	if len(fb.setLog) != 0 || snap2.Startup.State != foundation.StartupStateBlockedBySystem {
		t.Fatalf("appearance update should not touch startup registry, setLog=%v startup=%+v", fb.setLog, snap2.Startup)
	}

	// 用户点击重新启用应同步并恢复为 enabled
	next.Behavior.OpenAtLogin = true
	snap3, err := rt.Update(context.Background(), next)
	if err != nil {
		t.Fatalf("re-enable openAtLogin failed: %v", err)
	}
	if !snap3.Settings.Behavior.OpenAtLogin || snap3.Startup.State != foundation.StartupStateEnabled {
		t.Fatalf("expected re-enabled startup, got %+v", snap3)
	}
}

func TestSettingsUpdateReadAfterWriteVerificationFailure(t *testing.T) {
	fb := &fakeDesktopBridge{
		ready: true,
		status: foundation.StartupStatus{
			State:   foundation.StartupStateDisabled,
			Enabled: false,
			Detail:  "未启用",
		},
		setFn: func(bool) error {
			// 模拟写入接口未报错但被安全软件拦截，回读依然为 disabled
			return nil
		},
	}
	withFakeBridge(t, fb)

	rt, _ := newTestSettingsRuntime(t)
	next := DefaultSettings()
	next.Behavior.OpenAtLogin = true
	if _, err := rt.Update(context.Background(), next); err == nil || !strings.Contains(err.Error(), "校验未生效") {
		t.Fatalf("expected verification error when registry write did not stick, got %v", err)
	}
}

func TestSettingsLocalePersistenceAndTraceSync(t *testing.T) {
	rt, store := newTestSettingsRuntime(t)
	if got := rt.Snapshot().Settings.Locale; got != "zh-CN" {
		t.Fatalf("default locale = %q, want zh-CN", got)
	}
	next := rt.Snapshot().Settings
	next.Locale = "en-US"
	snap, err := rt.Update(context.Background(), next)
	if err != nil {
		t.Fatalf("Update locale failed: %v", err)
	}
	if snap.Settings.Locale != "en-US" {
		t.Fatalf("updated locale = %q, want en-US", snap.Settings.Locale)
	}
	if tr := store.ReadTrace("settings.locale"); tr != "en-US" {
		t.Fatalf("trace settings.locale = %q, want en-US", tr)
	}
	if _, changed := rt.SyncLocaleFromTrace(context.Background(), "zh-CN"); !changed {
		t.Fatal("expected SyncLocaleFromTrace to report change back to zh-CN")
	}
	if got := rt.Snapshot().Settings.Locale; got != "zh-CN" {
		t.Fatalf("synced locale = %q, want zh-CN", got)
	}
}
