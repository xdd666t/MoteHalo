package staticfs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo"

	corehttp "motehalo/backend/internal/core/http"
)

func TestPinnedStaticFSFreezeSurvivesInPlaceReplacement(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldHTML := "<html><script src=\"/assets/CodexPage-8ZXLML3I.js\"></script></html>"
	oldChunk := "export const CodexPage = () => 'v0.1.80';"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(oldHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "CodexPage-8ZXLML3I.js"), []byte(oldChunk), 0o644); err != nil {
		t.Fatal(err)
	}

	pinned := NewPinnedStaticFS(dir)
	handler := corehttp.WrapStaticFrontendCacheControl(mygo.FileServer(pinned))

	if pinned.IsFrozen() {
		t.Fatalf("expected PinnedStaticFS to start unfrozen")
	}

	// 热更新前冻结当前运行版本的前端静态产物
	if err := pinned.Freeze(); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	if !pinned.IsFrozen() {
		t.Fatalf("expected PinnedStaticFS to be frozen after Freeze()")
	}

	// 验证冻结后的内存文件系统完整满足标准库 io/fs 契约
	if err := fstest.TestFS(pinned, "index.html", "assets/CodexPage-8ZXLML3I.js"); err != nil {
		t.Fatalf("fstest.TestFS failed on frozen PinnedStaticFS: %v", err)
	}

	// 模拟 MyGo swapFiles 原地替换 web-dist 目录（删除旧 chunk，写入新版本 chunk）
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>v0.1.81</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "CodexPage-NEWHASH9.js"), []byte("export const CodexPage = () => 'v0.1.81';"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 二次调用 Freeze 必须幂等，绝不覆盖已冻结的旧版本快照
	if err := pinned.Freeze(); err != nil {
		t.Fatalf("second Freeze failed: %v", err)
	}

	// 正在运行的旧版本 WebView2 懒加载旧 chunk 时必须继续返回 200 OK + 旧版本内容
	chunkRec := httptest.NewRecorder()
	handler.ServeHTTP(chunkRec, httptest.NewRequest(http.MethodGet, "/assets/CodexPage-8ZXLML3I.js", nil))
	if chunkRec.Code != http.StatusOK {
		t.Fatalf("expected frozen old chunk 200 OK, got %d", chunkRec.Code)
	}
	if chunkRec.Body.String() != oldChunk {
		t.Fatalf("expected old chunk body %q, got %q", oldChunk, chunkRec.Body.String())
	}
	if got := chunkRec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("unexpected chunk Cache-Control %q", got)
	}

	// 入口 HTML 仍返回旧版本并禁用缓存，避免跨版本缓存陈旧 index.html
	idxRec := httptest.NewRecorder()
	handler.ServeHTTP(idxRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if idxRec.Code != http.StatusOK {
		t.Fatalf("expected frozen index 200 OK, got %d", idxRec.Code)
	}
	if idxRec.Body.String() != oldHTML {
		t.Fatalf("expected old HTML %q, got %q", oldHTML, idxRec.Body.String())
	}
	if got := idxRec.Header().Get("Cache-Control"); got != "no-store, no-cache, must-revalidate" {
		t.Fatalf("unexpected index Cache-Control %q", got)
	}
}
