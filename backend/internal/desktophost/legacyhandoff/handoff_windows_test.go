//go:build windows

package legacyhandoff

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestMigrateShortcutsAndCheckLegacyRefFailSafe(t *testing.T) {
	exeDir := filepath.Join(t.TempDir(), "Mote")
	legacyExe := filepath.Join(exeDir, "Mote.exe")
	newExe := filepath.Join(exeDir, "MoteHalo.exe")

	if !migrateShortcutsAndCheckLegacyRef(exeDir, legacyExe, newExe, func(string, string, string) (bool, error) {
		return false, errors.New("ps blocked")
	}) {
		t.Fatal("expected fail-safe true when shortcut inspection fails")
	}
	if !migrateShortcutsAndCheckLegacyRef(exeDir, legacyExe, newExe, func(string, string, string) (bool, error) {
		return true, nil
	}) {
		t.Fatal("expected true when taskbar shortcut still references Mote.exe")
	}
	if migrateShortcutsAndCheckLegacyRef(exeDir, legacyExe, newExe, func(string, string, string) (bool, error) {
		return false, nil
	}) {
		t.Fatal("expected false when no shortcut references Mote.exe")
	}
}
