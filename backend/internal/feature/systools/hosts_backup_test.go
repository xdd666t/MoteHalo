package systools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/core/foundation"
)

func TestApplyHostsContentAbortsWhenBackupWriteFails(t *testing.T) {
	dir := t.TempDir()
	hostsFile := filepath.Join(dir, "hosts")
	orig := "127.0.0.1 original.local\n"
	if err := os.WriteFile(hostsFile, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	prevFn := systemHostsPathFunc
	systemHostsPathFunc = func() string { return hostsFile }
	defer func() { systemHostsPathFunc = prevFn }()

	// 用普通文件占据 BackupsDir，强制备份原子写入失败
	blockedBackups := filepath.Join(dir, "backups-file")
	if err := os.WriteFile(blockedBackups, []byte("not-a-dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{
		paths: foundation.AppPaths{
			BackupsDir: blockedBackups,
			TempDir:    filepath.Join(dir, "tmp"),
		},
	}

	if _, err := rt.ApplyHostsContent(context.Background(), "127.0.0.1 overwritten.local\n"); err == nil {
		t.Fatal("expected ApplyHostsContent to abort when backup fails")
	}
	got, err := os.ReadFile(hostsFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf("hosts file must remain untouched after backup failure: got %q want %q", string(got), orig)
	}
}
