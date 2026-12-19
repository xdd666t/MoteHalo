package foundation

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

type fakeDesktopBridge struct {
	ready       bool
	clipboard   string
	openAtLogin bool
	openedPaths []string
	shownPaths  []string
	openedURLs  []string
	pickedDirs  []string
	pickedFiles []string
	pickedPath  string
	savePath    string
}

func (f *fakeDesktopBridge) IsReady() bool { return f.ready }
func (f *fakeDesktopBridge) PickDirectories(_, _ string, _ bool) ([]string, error) {
	return f.pickedDirs, nil
}
func (f *fakeDesktopBridge) PickFiles(_, _ string, _ bool, _ []FileFilter) ([]string, error) {
	return f.pickedFiles, nil
}
func (f *fakeDesktopBridge) PickFileOrDirectory(_, _ string) (string, error) {
	return f.pickedPath, nil
}
func (f *fakeDesktopBridge) SaveFileDialog(_, _ string, _ []FileFilter) (string, error) {
	return f.savePath, nil
}
func (f *fakeDesktopBridge) OpenPath(p string) error {
	f.openedPaths = append(f.openedPaths, p)
	return nil
}
func (f *fakeDesktopBridge) ShowItemInFolder(p string) {
	f.shownPaths = append(f.shownPaths, p)
}
func (f *fakeDesktopBridge) OpenExternal(rawURL string) error {
	f.openedURLs = append(f.openedURLs, rawURL)
	return nil
}
func (f *fakeDesktopBridge) WriteClipboardText(text string) { f.clipboard = text }
func (f *fakeDesktopBridge) ReadClipboardText() string      { return f.clipboard }
func (f *fakeDesktopBridge) OpenAtLogin() bool              { return f.openAtLogin }
func (f *fakeDesktopBridge) SetOpenAtLogin(enabled bool) error {
	f.openAtLogin = enabled
	return nil
}
func (f *fakeDesktopBridge) InspectOpenAtLogin() StartupStatus {
	state := StartupStateDisabled
	if f.openAtLogin {
		state = StartupStateEnabled
	}
	return StartupStatus{State: state, Enabled: f.openAtLogin}
}

func TestResolveAppPathsCreatesAllSubdirs(t *testing.T) {
	customRoot := filepath.Join(t.TempDir(), "motehalo-data")
	paths, err := ResolveAppPaths(customRoot)
	if err != nil {
		t.Fatalf("ResolveAppPaths failed: %v", err)
	}
	for _, dir := range []string{
		paths.DataDir,
		paths.RuntimeDir,
		paths.EnginesDir,
		paths.LogsDir,
		paths.BackupsDir,
		paths.TempDir,
	} {
		info, statErr := os.Stat(dir)
		if statErr != nil || !info.IsDir() {
			t.Fatalf("expected directory %s to exist, statErr=%v", dir, statErr)
		}
	}
	if filepath.Base(paths.DBPath) != "motehalo.db" || filepath.Dir(paths.DBPath) != paths.DataDir {
		t.Fatalf("unexpected DBPath: %s", paths.DBPath)
	}
}

func TestSetBuildVersionAndAppVersion(t *testing.T) {
	defer SetBuildVersion("")
	SetBuildVersion("  9.8.7  ")
	if got := AppVersion(); got != "9.8.7" {
		t.Fatalf("expected overridden version 9.8.7, got %q", got)
	}
	SetBuildVersion("")
	if got := AppVersion(); got == "" {
		t.Fatalf("expected non-empty fallback AppVersion")
	}
}

func TestNativeDesktopBridgeUnreadyAndReadyDispatch(t *testing.T) {
	defer RegisterNativeDesktopBridge(nil)

	RegisterNativeDesktopBridge(nil)
	if IsDesktopNativeReady() {
		t.Fatalf("expected bridge unready when nil")
	}
	if _, err := PickDirectories("t", "", false); err == nil {
		t.Fatalf("expected PickDirectories error when unready")
	}
	if _, err := PickFiles("t", "", false, nil); err == nil {
		t.Fatalf("expected PickFiles error when unready")
	}
	if _, err := PickFileOrDirectory("t", ""); err == nil {
		t.Fatalf("expected PickFileOrDirectory error when unready")
	}
	if _, err := SaveFileDialog("t", "", nil); err == nil {
		t.Fatalf("expected SaveFileDialog error when unready")
	}
	if err := OpenPath("/tmp"); err == nil {
		t.Fatalf("expected OpenPath error when unready")
	}
	if err := ShowItemInFolder("/tmp"); err == nil {
		t.Fatalf("expected ShowItemInFolder error when unready")
	}
	if err := OpenExternalURL("https://example.com"); err == nil {
		t.Fatalf("expected OpenExternalURL error when unready")
	}
	if err := WriteClipboardText("x"); err == nil {
		t.Fatalf("expected WriteClipboardText error when unready")
	}
	if ReadClipboardText() != "" || OpenAtLogin() {
		t.Fatalf("expected empty clipboard and false OpenAtLogin when unready")
	}
	if st := InspectOpenAtLogin(); st.State != StartupStateUnsupported || st.Enabled {
		t.Fatalf("unexpected unready InspectOpenAtLogin: %+v", st)
	}
	if err := SetOpenAtLogin(true); err == nil {
		t.Fatalf("expected SetOpenAtLogin error when unready")
	}

	fake := &fakeDesktopBridge{
		ready:       true,
		pickedDirs:  []string{"/dir/a"},
		pickedFiles: []string{"/file/b"},
		pickedPath:  "/dir/or-file",
		savePath:    "/file/out.json",
	}
	RegisterNativeDesktopBridge(fake)
	if !IsDesktopNativeReady() {
		t.Fatalf("expected bridge ready")
	}
	dirs, err := PickDirectories("pick", "", false)
	if err != nil || len(dirs) != 1 || dirs[0] != "/dir/a" {
		t.Fatalf("PickDirectories mismatch: %v err=%v", dirs, err)
	}
	files, err := PickFiles("pick", "", true, nil)
	if err != nil || len(files) != 1 || files[0] != "/file/b" {
		t.Fatalf("PickFiles mismatch: %v err=%v", files, err)
	}
	pickedPath, err := PickFileOrDirectory("pick", "")
	if err != nil || pickedPath != "/dir/or-file" {
		t.Fatalf("PickFileOrDirectory mismatch: %q err=%v", pickedPath, err)
	}
	out, err := SaveFileDialog("save", "", nil)
	if err != nil || out != "/file/out.json" {
		t.Fatalf("SaveFileDialog mismatch: %q err=%v", out, err)
	}
	if err := OpenPath("/x"); err != nil || len(fake.openedPaths) != 1 {
		t.Fatalf("OpenPath mismatch: err=%v paths=%v", err, fake.openedPaths)
	}
	if err := ShowItemInFolder("/y"); err != nil || len(fake.shownPaths) != 1 {
		t.Fatalf("ShowItemInFolder mismatch: err=%v paths=%v", err, fake.shownPaths)
	}
	if err := OpenExternalURL("https://motehalo.test"); err != nil || len(fake.openedURLs) != 1 {
		t.Fatalf("OpenExternalURL mismatch: err=%v urls=%v", err, fake.openedURLs)
	}
	if err := WriteClipboardText("secret-token"); err != nil || ReadClipboardText() != "secret-token" {
		t.Fatalf("clipboard roundtrip mismatch: err=%v got=%q", err, ReadClipboardText())
	}
	if err := SetOpenAtLogin(true); err != nil || !OpenAtLogin() {
		t.Fatalf("SetOpenAtLogin mismatch: err=%v open=%v", err, OpenAtLogin())
	}
	if st := InspectOpenAtLogin(); st.State != StartupStateEnabled || !st.Enabled {
		t.Fatalf("InspectOpenAtLogin mismatch: %+v", st)
	}
}

func TestRenderAppIconImageAndPNG(t *testing.T) {
	imgFallback := RenderAppIconImage(4)
	if imgFallback.Bounds().Dx() != 64 || imgFallback.Bounds().Dy() != 64 {
		t.Fatalf("expected size < 16 fallback to 64x64, got %v", imgFallback.Bounds())
	}
	// Corners must be transparent (rounded superellipse mask)
	if corner := imgFallback.NRGBAAt(0, 0); corner.A != 0 {
		t.Fatalf("expected transparent corner pixel, got %+v", corner)
	}
	// Center must be opaque
	if center := imgFallback.NRGBAAt(32, 32); center.A == 0 {
		t.Fatalf("expected non-transparent center pixel, got %+v", center)
	}

	png64 := BuildAppIconPNG(64)
	decoded, err := png.Decode(bytes.NewReader(png64))
	if err != nil {
		t.Fatalf("BuildAppIconPNG(64) produced invalid PNG: %v", err)
	}
	if decoded.Bounds().Dx() != 64 || decoded.Bounds().Dy() != 64 {
		t.Fatalf("unexpected decoded PNG bounds: %v", decoded.Bounds())
	}
}

func TestMigrateLegacyMoteDataDirAndDB(t *testing.T) {
	cfgDir := t.TempDir()
	legacyRoot := filepath.Join(cfgDir, "Mote")
	newRoot := filepath.Join(cfgDir, "MoteHalo")
	if err := os.MkdirAll(legacyRoot, 0o755); err != nil {
		t.Fatalf("mkdir legacy root failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "mote.db"), []byte("sqlite-legacy"), 0o600); err != nil {
		t.Fatalf("write legacy db failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "vault.key"), []byte("dpapi:v1:stub\n"), 0o600); err != nil {
		t.Fatalf("write legacy key failed: %v", err)
	}

	migrateLegacyDataDir(cfgDir, newRoot)
	migrateLegacyDBFiles(newRoot)

	if _, err := os.Stat(legacyRoot); !os.IsNotExist(err) {
		t.Fatalf("expected legacy root to be moved, stat err=%v", err)
	}
	gotDB, err := os.ReadFile(filepath.Join(newRoot, "motehalo.db"))
	if err != nil || string(gotDB) != "sqlite-legacy" {
		t.Fatalf("expected migrated motehalo.db, got %q err=%v", string(gotDB), err)
	}
	if _, err := os.Stat(filepath.Join(newRoot, "vault.key")); err != nil {
		t.Fatalf("expected vault.key preserved, err=%v", err)
	}
}

func TestMigrateLegacyMoteDataDirMergesWhenTargetHasStagedUpdateDir(t *testing.T) {
	cfgDir := t.TempDir()
	legacyRoot := filepath.Join(cfgDir, "Mote")
	newRoot := filepath.Join(cfgDir, "MoteHalo")
	if err := os.MkdirAll(filepath.Join(legacyRoot, "backups"), 0o755); err != nil {
		t.Fatalf("mkdir legacy backups failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(legacyRoot, "ai_usage"), 0o755); err != nil {
		t.Fatalf("mkdir legacy ai_usage failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(legacyRoot, "WebView2"), 0o755); err != nil {
		t.Fatalf("mkdir legacy WebView2 failed: %v", err)
	}
	// 模拟目标目录已预先存在 staged-update / WebView2 运行期子目录（阻止整目录 Rename）
	if err := os.MkdirAll(filepath.Join(newRoot, "staged-update"), 0o755); err != nil {
		t.Fatalf("mkdir new staged-update failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "mote.db"), []byte("sqlite-main"), 0o600); err != nil {
		t.Fatalf("write legacy db failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "mote.db-wal"), []byte("sqlite-wal"), 0o600); err != nil {
		t.Fatalf("write legacy wal failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "vault.key"), []byte("dpapi:v1:legacy\n"), 0o600); err != nil {
		t.Fatalf("write legacy key failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "backups", "snap1.json"), []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("write legacy backup failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyRoot, "WebView2", "cache.bin"), []byte("volatile"), 0o600); err != nil {
		t.Fatalf("write legacy cache failed: %v", err)
	}

	migrateLegacyDataDir(cfgDir, newRoot)
	migrateLegacyDBFiles(newRoot)

	if got, err := os.ReadFile(filepath.Join(newRoot, "motehalo.db")); err != nil || string(got) != "sqlite-main" {
		t.Fatalf("expected merged motehalo.db, got %q err=%v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(newRoot, "motehalo.db-wal")); err != nil || string(got) != "sqlite-wal" {
		t.Fatalf("expected merged motehalo.db-wal, got %q err=%v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(newRoot, "vault.key")); err != nil || string(got) != "dpapi:v1:legacy\n" {
		t.Fatalf("expected merged vault.key, got %q err=%v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(newRoot, "backups", "snap1.json")); err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("expected merged backup file, got %q err=%v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(newRoot, "WebView2", "cache.bin")); !os.IsNotExist(err) {
		t.Fatalf("volatile WebView2 cache should be skipped during merge")
	}
}
