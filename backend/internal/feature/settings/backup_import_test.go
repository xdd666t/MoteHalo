package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/core/foundation"
)

func TestEncryptedBackupExportPreviewAndDecrypt(t *testing.T) {
	dir := t.TempDir()
	paths, err := foundation.ResolveAppPaths(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(nil, paths, nil)

	encPath, htmlPath, err := rt.ExportBackup("master-secret-2026", map[string]any{
		"aiBundle": map[string]any{"schema": "motehalo.ai.bundle.v2", "accounts": []map[string]any{{"id": "a1", "platform": "alpha"}, {"id": "a2", "platform": "beta"}}},
	})
	if err != nil || encPath == "" || htmlPath == "" {
		t.Fatalf("ExportBackup failed: enc=%s html=%s err=%v", encPath, htmlPath, err)
	}

	// 1. 不提供密码时应准确提示需要密码
	prevNoPw, bundleNoPw, err := PreviewBackup(encPath, "")
	if err != nil || !prevNoPw.Encrypted || !prevNoPw.NeedsPassword || bundleNoPw != nil {
		t.Fatalf("expected NeedsPassword preview, got %+v err=%v", prevNoPw, err)
	}

	// 2. 错误密码应返回明确错误
	if _, _, err = PreviewBackup(encPath, "wrong-pass"); err == nil {
		t.Fatal("expected error for wrong passphrase")
	}

	// 3. 正确密码应完整解密并统计条目数
	prevOK, bundleOK, err := PreviewBackup(encPath, "master-secret-2026")
	if err != nil || bundleOK == nil || prevOK.AccountCount != 2 || !prevOK.HasSettings {
		t.Fatalf("unexpected decrypted preview: %+v err=%v", prevOK, err)
	}
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil || !strings.Contains(string(htmlBytes), `"compression":"gzip"`) || !strings.Contains(string(htmlBytes), "DecompressionStream") {
		t.Fatalf("expected gzip-capable offline decryptor html, err=%v", err)
	}
}
