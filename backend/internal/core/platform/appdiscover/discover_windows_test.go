//go:build windows

package appdiscover

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractMuiCacheExePath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`D:\MyIDE\Trae CN\Trae CN.exe.FriendlyAppName`, `D:\MyIDE\Trae CN\Trae CN.exe`},
		{`E:\Apps\Cursor\Cursor.exe.ApplicationCompany`, `E:\Apps\Cursor\Cursor.exe`},
		{`F:\Portable\Kiro\Kiro.exe`, `F:\Portable\Kiro\Kiro.exe`},
		{`relative\Trae.exe.FriendlyAppName`, ``},
		{`D:\Apps\readme.txt.FriendlyAppName`, ``},
	}
	for _, tc := range cases {
		if got := extractMuiCacheExePath(tc.in); !strings.EqualFold(got, tc.want) {
			t.Errorf("extractMuiCacheExePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseShortcutTargetAndIndexLookup(t *testing.T) {
	dir := t.TempDir()
	customDir := filepath.Join(dir, "MyCustomApps", "Trae CN")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(customDir, "Trae CN.exe")
	if err := os.WriteFile(exePath, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}

	lnkPath := filepath.Join(dir, "Trae CN.lnk")
	if err := os.WriteFile(lnkPath, buildTestLocalLnk(exePath), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ParseShortcutTarget(lnkPath); !strings.EqualFold(got, exePath) {
		t.Fatalf("ParseShortcutTarget = %q, want %q", got, exePath)
	}

	idx := map[string][]string{}
	collectShortcutsIntoIndex(idx, dir, false)
	hit := findInIndexMap(idx, Query{ExeNames: []string{"Trae CN.exe"}})
	if !strings.EqualFold(hit, exePath) {
		t.Fatalf("shortcut index lookup = %q, want %q", hit, exePath)
	}
}

func TestFindInCommonWindowsRootsLearnsUninstallParentDir(t *testing.T) {
	base := t.TempDir()
	customRoot := filepath.Join(base, "MySoftware", "AI")
	otherApp := filepath.Join(customRoot, "WorkBuddy")
	traeDir := filepath.Join(customRoot, "Trae CN")
	if err := os.MkdirAll(otherApp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(traeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	traeExe := filepath.Join(traeDir, "Trae CN.exe")
	if err := os.WriteFile(traeExe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	hit := findInCommonWindowsRoots(nil, []uninstallDirEntry{{dir: otherApp, displayName: "workbuddy"}}, Query{
		ExeNames:    []string{"Trae CN.exe"},
		FolderNames: []string{"Trae CN"},
	})
	if !strings.EqualFold(hit, traeExe) {
		t.Fatalf("expected learned parent dir discovery to find %q, got %q", traeExe, hit)
	}
}

func buildTestLocalLnk(localPath string) []byte {
	hdr := make([]byte, lnkHeaderSize)
	binary.LittleEndian.PutUint32(hdr[0:4], lnkHeaderSize)
	copy(hdr[4:20], lnkCLSID[:])
	binary.LittleEndian.PutUint32(hdr[20:24], lnkFlagLinkInfo)

	infoHdrSize := 28
	localBytes := append([]byte(localPath), 0)
	suffixBytes := []byte{0}
	infoSize := infoHdrSize + len(localBytes) + len(suffixBytes)
	info := make([]byte, infoSize)
	binary.LittleEndian.PutUint32(info[0:4], uint32(infoSize))
	binary.LittleEndian.PutUint32(info[4:8], uint32(infoHdrSize))
	binary.LittleEndian.PutUint32(info[8:12], lnkInfoVolAndLocal)
	binary.LittleEndian.PutUint32(info[16:20], uint32(infoHdrSize))
	binary.LittleEndian.PutUint32(info[24:28], uint32(infoHdrSize+len(localBytes)))
	copy(info[infoHdrSize:], localBytes)
	copy(info[infoHdrSize+len(localBytes):], suffixBytes)
	return append(hdr, info...)
}
