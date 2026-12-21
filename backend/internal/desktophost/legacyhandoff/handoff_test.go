package legacyhandoff

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatchesSiblingLegacyExeName(t *testing.T) {
	exeDir := filepath.Join(t.TempDir(), "Mote")
	otherDir := filepath.Join(t.TempDir(), "Other")

	cases := []struct {
		name string
		img  string
		want bool
	}{
		{"exact sibling Mote.exe", filepath.Join(exeDir, "Mote.exe"), true},
		{"lowercase sibling mote.exe", filepath.Join(exeDir, "mote.exe"), true},
		{"renamed old exe", filepath.Join(exeDir, ".Mote.exe.old-1234"), true},
		{"current MoteHalo.exe", filepath.Join(exeDir, "MoteHalo.exe"), false},
		{"cli exe", filepath.Join(exeDir, "mote-cli.exe"), false},
		{"different dir Mote.exe", filepath.Join(otherDir, "Mote.exe"), false},
		{"empty path", "", false},
	}
	for _, tc := range cases {
		if got := matchesSiblingLegacyExeName(tc.img, exeDir, "Mote.exe", ".Mote.exe.old-"); got != tc.want {
			t.Errorf("%s: got %v, want %v (img=%q)", tc.name, got, tc.want, tc.img)
		}
	}
}

func TestReadLegacyEndpointPID(t *testing.T) {
	dir := t.TempDir()
	if got := readLegacyEndpointPID(dir); got != 0 {
		t.Fatalf("expected 0 when missing, got %d", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "mote-ipc.endpoint.json"), []byte(`{"pid":4321}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readLegacyEndpointPID(dir); got != 4321 {
		t.Fatalf("expected 4321, got %d", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "mote-ipc.endpoint.json"), []byte(`{"pid":-1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readLegacyEndpointPID(dir); got != 0 {
		t.Fatalf("expected 0 for negative pid, got %d", got)
	}
}
