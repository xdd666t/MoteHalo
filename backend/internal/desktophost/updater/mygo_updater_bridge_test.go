package updater

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestIsSelfUpdateBlockedForOS(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		exe      string
		appImage string
		want     bool
	}{
		{"macos normal", "darwin", "/Applications/MoteHalo.app/Contents/MacOS/MoteHalo", "", false},
		{"macos translocation", "darwin", "/private/var/folders/xx/AppTranslocation/ABC/d/MoteHalo.app/Contents/MacOS/MoteHalo", "", true},
		{"linux deb /opt/motehalo", "linux", "/opt/motehalo/motehalo", "", true},
		{"linux rpm /usr/bin", "linux", "/usr/bin/motehalo", "", true},
		{"linux snap", "linux", "/snap/motehalo/current/motehalo", "", true},
		{"linux appimage blocked", "linux", "/tmp/.mount_MoteHalo123/usr/bin/motehalo", "/home/user/Apps/MoteHalo.AppImage", true},
		{"linux portable home allowed", "linux", "/home/user/.local/motehalo/motehalo", "", false},
		{"windows normal", "windows", `C:\Users\u\AppData\Local\Programs\MoteHalo\MoteHalo.exe`, "", false},
	}
	for _, tc := range cases {
		if got := isSelfUpdateBlockedForOS(tc.goos, tc.exe, tc.appImage); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMyGoUpdateProviderPreservesMacOSStagedDir(t *testing.T) {
	var cleanups atomic.Int32
	p := &mygoUpdateProvider{
		goos: "darwin",
		cleanupFn: func() int {
			cleanups.Add(1)
			return 1
		},
	}

	// 未 stage 前允许清理历史残留，失败也不应阻止清理
	p.handleInstallResult(errors.New("download failed"))
	if cleanups.Load() != 1 {
		t.Fatalf("expected 1 cleanup on failed darwin install before stage, got %d", cleanups.Load())
	}

	// 成功 stage 后，staged 目录必须保留至 Relaunch 退出后由 helper 替换，期间绝不能被清理
	p.handleInstallResult(nil)
	p.CleanupLeftovers()
	p.handleInstallResult(errors.New("subsequent check failed"))
	p.CleanupLeftovers()
	if cleanups.Load() != 1 {
		t.Fatalf("expected macOS staged dir preserved across CleanupLeftovers, got cleanups=%d", cleanups.Load())
	}

	// 非 macOS 平台仍应在安装后与显式 CleanupLeftovers 时清理
	winCleanups := atomic.Int32{}
	winP := &mygoUpdateProvider{
		goos: "windows",
		cleanupFn: func() int {
			winCleanups.Add(1)
			return 1
		},
	}
	winP.handleInstallResult(nil)
	winP.CleanupLeftovers()
	if winCleanups.Load() != 2 {
		t.Fatalf("expected 2 cleanups on windows, got %d", winCleanups.Load())
	}
}
