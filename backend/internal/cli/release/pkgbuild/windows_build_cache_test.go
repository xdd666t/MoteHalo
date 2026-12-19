package pkgbuild

import (
	"motehalo/backend/internal/cli/cliutil"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
}

func TestWebBuildCacheHitInvalidationAndDistTamper(t *testing.T) {
	webDir := t.TempDir()
	mustWriteFile(t, filepath.Join(webDir, "package.json"), `{"name":"motehalo-web"}`)
	mustWriteFile(t, filepath.Join(webDir, "vite.config.ts"), `export default {}`)
	mustWriteFile(t, filepath.Join(webDir, "src", "main.tsx"), `console.log("v1")`)
	mustWriteFile(t, filepath.Join(webDir, "packages", "demo", "src", "index.ts"), `export const v = 1;`)
	mustWriteFile(t, filepath.Join(webDir, "packages", "demo", "src", "__tests__", "index.test.ts"), `test("v1", () => {})`)
	mustWriteFile(t, filepath.Join(webDir, "dist", "index.html"), `<html>v1</html>`)
	mustWriteFile(t, filepath.Join(webDir, "dist", "assets", "app.js"), `console.log(1)`)

	hash1, hit, err := CheckWebBuildCache(webDir)
	if err != nil {
		t.Fatalf("CheckWebBuildCache initial error: %v", err)
	}
	if hit || hash1 == "" {
		t.Fatalf("expected initial cache miss with non-empty hash, got hit=%v hash=%q", hit, hash1)
	}

	if err := WriteWebBuildStamp(webDir, hash1); err != nil {
		t.Fatalf("WriteWebBuildStamp error: %v", err)
	}

	hash2, hit, err := CheckWebBuildCache(webDir)
	if err != nil {
		t.Fatalf("CheckWebBuildCache second error: %v", err)
	}
	if !hit || hash2 != hash1 {
		t.Fatalf("expected cache hit with matching hash, got hit=%v hash1=%q hash2=%q", hit, hash1, hash2)
	}

	// 测试文件变动不应使生产前端构建缓存失效
	mustWriteFile(t, filepath.Join(webDir, "packages", "demo", "src", "__tests__", "index.test.ts"), `test("v2", () => {})`)
	if _, hit, err := CheckWebBuildCache(webDir); err != nil || !hit {
		t.Fatalf("expected test-only change to keep cache hit, got hit=%v err=%v", hit, err)
	}

	// 业务源码变动必须立即失效
	mustWriteFile(t, filepath.Join(webDir, "src", "main.tsx"), `console.log("v2")`)
	hash3, hit, err := CheckWebBuildCache(webDir)
	if err != nil {
		t.Fatalf("CheckWebBuildCache after source edit error: %v", err)
	}
	if hit || hash3 == hash1 {
		t.Fatalf("expected cache miss after source change, got hit=%v hash3=%q", hit, hash3)
	}

	// 重新写入缓存戳后篡改 dist 产物必须失效
	if err := WriteWebBuildStamp(webDir, hash3); err != nil {
		t.Fatalf("WriteWebBuildStamp v2 error: %v", err)
	}
	if err := os.Remove(filepath.Join(webDir, "dist", "assets", "app.js")); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := CheckWebBuildCache(webDir); err != nil || hit {
		t.Fatalf("expected cache miss after dist file deletion, got hit=%v err=%v", hit, err)
	}
}

func TestSyncDirIncrementalCopiesSkipsAndCleansStale(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dst := filepath.Join(root, "dst")

	mustWriteFile(t, filepath.Join(src, "index.html"), "<html>1</html>")
	mustWriteFile(t, filepath.Join(src, "assets", "a.js"), "console.log('a')")
	mustWriteFile(t, filepath.Join(src, "assets", "b.js"), "console.log('b')")

	st1, err := SyncDirIncremental(src, dst)
	if err != nil {
		t.Fatalf("SyncDirIncremental #1 failed: %v", err)
	}
	if st1.Copied != 3 || st1.Skipped != 0 || st1.Removed != 0 {
		t.Fatalf("unexpected stats #1: %+v", st1)
	}

	st2, err := SyncDirIncremental(src, dst)
	if err != nil {
		t.Fatalf("SyncDirIncremental #2 failed: %v", err)
	}
	if st2.Copied != 0 || st2.Skipped != 3 || st2.Removed != 0 {
		t.Fatalf("unexpected stats #2 (should skip all): %+v", st2)
	}

	// 修改 a.js（并推进 mtime）、删除 b.js、新增 stale 目录测试清理
	aPath := filepath.Join(src, "assets", "a.js")
	mustWriteFile(t, aPath, "console.log('a-updated')")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(aPath, future, future)
	if err := os.Remove(filepath.Join(src, "assets", "b.js")); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dst, "stale-dir", "old.txt"), "stale")

	st3, err := SyncDirIncremental(src, dst)
	if err != nil {
		t.Fatalf("SyncDirIncremental #3 failed: %v", err)
	}
	if st3.Copied != 1 || st3.Skipped != 1 || st3.Removed != 2 {
		t.Fatalf("unexpected stats #3: %+v", st3)
	}
	if cliutil.FileExists(filepath.Join(dst, "assets", "b.js")) {
		t.Fatal("stale file b.js should be removed")
	}
	if cliutil.DirExists(filepath.Join(dst, "stale-dir")) {
		t.Fatal("stale directory should be removed")
	}
}

func TestWriteFileIfChangedSkipsIdenticalContent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "icon.bin")
	changed, err := WriteFileIfChanged(p, []byte("abc"), 0o644)
	if err != nil || !changed {
		t.Fatalf("expected initial write changed=true, got changed=%v err=%v", changed, err)
	}
	changed, err = WriteFileIfChanged(p, []byte("abc"), 0o644)
	if err != nil || changed {
		t.Fatalf("expected identical write changed=false, got changed=%v err=%v", changed, err)
	}
	changed, err = WriteFileIfChanged(p, []byte("abcd"), 0o644)
	if err != nil || !changed {
		t.Fatalf("expected updated write changed=true, got changed=%v err=%v", changed, err)
	}
}

func TestResolveInnoCompressionAndThreads(t *testing.T) {
	cases := map[string]string{
		"":       "lzma2/normal",
		"normal": "lzma2/normal",
		"fast":   "lzma2/fast",
		"max":    "lzma2",
		"ultra":  "lzma2",
		"zip/1":  "zip/1",
	}
	for in, want := range cases {
		if got := resolveInnoCompression(in); got != want {
			t.Fatalf("resolveInnoCompression(%q) = %q, want %q", in, got, want)
		}
	}
	threads := resolveInnoThreads()
	if threads < 2 || threads > 8 {
		t.Fatalf("resolveInnoThreads() = %d, want in [2, 8]", threads)
	}
}
