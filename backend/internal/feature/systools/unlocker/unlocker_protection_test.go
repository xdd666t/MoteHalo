package unlocker

import (
	"os"
	"strings"
	"testing"
)

func TestCanTerminateProcessProtectsExplorerAndSystemShells(t *testing.T) {
	blocked := []struct {
		pid  int
		name string
	}{
		{4, "System"},
		{os.Getpid(), "go.test.exe"},
		{13208, "explorer.exe"},
		{13208, "EXPLORER.EXE"},
		{900, "dwm.exe"},
		{901, "sihost.exe"},
		{902, "csrss.exe"},
		{903, "lsass.exe"},
		{904, "svchost.exe"},
		{905, "motehalo-desktop.exe"},
	}
	for _, tc := range blocked {
		allowed, reason := CanTerminateProcess(tc.pid, tc.name)
		if allowed || strings.TrimSpace(reason) == "" {
			t.Fatalf("expected process %s (PID %d) to be blocked from termination, got allowed=%v reason=%q", tc.name, tc.pid, allowed, reason)
		}
	}

	if !IsExplorerProcessName("Explorer.EXE") || IsCriticalSystemProcess(13208, "explorer.exe") {
		t.Fatalf("expected explorer.exe to be flagged as explorer (allow handle unlock) rather than critical-system")
	}

	allowed, reason := CanTerminateProcess(43210, "git.exe")
	if !allowed || reason != "" {
		t.Fatalf("expected regular process git.exe to be terminable, got allowed=%v reason=%q", allowed, reason)
	}
}
