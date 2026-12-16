package appdiscover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractCommandExecutable(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`"D:\Custom Apps\Trae CN\Trae CN.exe" "%1"`, `D:\Custom Apps\Trae CN\Trae CN.exe`},
		{`"E:\Tools\Cursor\Cursor.exe",0`, `E:\Tools\Cursor\Cursor.exe`},
		{`C:\MyIDE\Trae CN\Trae CN.exe,0`, `C:\MyIDE\Trae CN\Trae CN.exe`},
		{`D:\Portable\Trae.exe --open-url %1`, `D:\Portable\Trae.exe`},
		{`/opt/custom/trae-cn %U`, `/opt/custom/trae-cn`},
		{`""`, ``},
	}
	for _, tc := range cases {
		if got := ExtractCommandExecutable(tc.in); got != tc.want {
			t.Errorf("ExtractCommandExecutable(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFindInPathEntriesCustomInstallDir(t *testing.T) {
	root := t.TempDir()
	// 场景 1: <CustomInstall>\bin 加入 PATH，主程序在上一级目录
	installDir := filepath.Join(root, "CustomTools", "Trae CN")
	binDir := filepath.Join(installDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(installDir, "Trae CN.exe")
	if err := os.WriteFile(exePath, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := FindInPathEntries([]string{binDir}, []string{"Trae CN.exe"}, []string{"trae-cn.cmd"}, func(cand string) bool {
		info, err := os.Stat(cand)
		return err == nil && !info.IsDir()
	})
	if !strings.EqualFold(got, exePath) {
		t.Fatalf("expected parent exe %q from bin PATH, got %q", exePath, got)
	}

	// 场景 2: <CustomInstall>\resources\app\bin 加入 PATH（VS Code / Cursor / Trae 常见结构）
	deepRoot := filepath.Join(root, "IDE", "TraeGlobal")
	deepBin := filepath.Join(deepRoot, "resources", "app", "bin")
	if err := os.MkdirAll(deepBin, 0o755); err != nil {
		t.Fatal(err)
	}
	deepExe := filepath.Join(deepRoot, "Trae.exe")
	if err := os.WriteFile(deepExe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	gotDeep := FindInPathEntries([]string{deepBin}, []string{"Trae.exe"}, []string{"trae.cmd"}, func(cand string) bool {
		info, err := os.Stat(cand)
		return err == nil && !info.IsDir()
	})
	if !strings.EqualFold(gotDeep, deepExe) {
		t.Fatalf("expected 3-level parent exe %q from resources/app/bin PATH, got %q", deepExe, gotDeep)
	}
}

func TestFindInstalledRespectsIsolation(t *testing.T) {
	got := FindInstalled(t.TempDir(), true, Query{
		ExeNames:    []string{"cmd.exe", "notepad.exe"},
		FolderNames: []string{"NonExistentAppXYZ"},
		MacAppNames: []string{"NonExistentAppXYZ.app"},
		LinuxBins:   []string{"non-existent-bin-xyz"},
	})
	if got != "" {
		t.Fatalf("isolated discovery must not leak host executable, got %q", got)
	}
}
