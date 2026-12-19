//go:build windows

package wininspect

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func buildTestLnkWithLocalPath(target string) []byte {
	hdr := make([]byte, shllinkHeaderSize)
	binary.LittleEndian.PutUint32(hdr[0:4], shllinkHeaderSize)
	copy(hdr[4:20], shllinkCLSID[:])
	binary.LittleEndian.PutUint32(hdr[20:24], shllinkFlagLinkInfo|shllinkFlagIsUnicode)

	u16 := utf16.Encode([]rune(target))
	u16Bytes := make([]byte, (len(u16)+1)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(u16Bytes[i*2:i*2+2], v)
	}
	const infoHdrSize = 0x24
	infoSize := infoHdrSize + len(u16Bytes) + 2
	info := make([]byte, infoSize)
	binary.LittleEndian.PutUint32(info[0:4], uint32(infoSize))
	binary.LittleEndian.PutUint32(info[4:8], infoHdrSize)
	binary.LittleEndian.PutUint32(info[8:12], shllinkInfoVolAndLocal)
	binary.LittleEndian.PutUint32(info[28:32], infoHdrSize)
	binary.LittleEndian.PutUint32(info[32:36], uint32(infoHdrSize+len(u16Bytes)))
	copy(info[infoHdrSize:], u16Bytes)

	return append(hdr, info...)
}

func buildTestLnkWithEnvBlock(envTarget string) []byte {
	hdr := make([]byte, shllinkHeaderSize)
	binary.LittleEndian.PutUint32(hdr[0:4], shllinkHeaderSize)
	copy(hdr[4:20], shllinkCLSID[:])

	blk := make([]byte, 788)
	binary.LittleEndian.PutUint32(blk[0:4], 788)
	binary.LittleEndian.PutUint32(blk[4:8], shllinkExtraEnvBlockSig)
	u16 := utf16.Encode([]rune(envTarget))
	for i, v := range u16 {
		if 268+i*2+1 >= 786 {
			break
		}
		binary.LittleEndian.PutUint16(blk[268+i*2:268+i*2+2], v)
	}
	return append(hdr, blk...)
}

func TestParseShortcutTargetBytesAndTaskbarPriority(t *testing.T) {
	want := `C:\Users\demo\AppData\Local\Programs\Antigravity\Antigravity.exe`
	rawLocal := buildTestLnkWithLocalPath(want)
	if got := parseShortcutTargetBytes(rawLocal, `C:\tmp`); !strings.EqualFold(got, want) {
		t.Fatalf("parseShortcutTargetBytes local mismatch: got=%q want=%q", got, want)
	}

	t.Setenv("MOTEHALO_TEST_LOCALAPP", `C:\Users\demo\AppData\Local`)
	rawEnv := buildTestLnkWithEnvBlock(`%MOTEHALO_TEST_LOCALAPP%\Programs\Antigravity\Antigravity.exe`)
	if got := parseShortcutTargetBytes(rawEnv, `C:\tmp`); !strings.EqualFold(got, want) {
		t.Fatalf("parseShortcutTargetBytes env mismatch: got=%q want=%q", got, want)
	}

	// Verify TaskBar pinned directory has priority over Start Menu
	tmpAppData := t.TempDir()
	tmpProgData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("ProgramData", tmpProgData)

	targetExe := filepath.Join(t.TempDir(), "Antigravity.exe")
	taskbarDir := filepath.Join(tmpAppData, "Microsoft", "Internet Explorer", "Quick Launch", "User Pinned", "TaskBar")
	startDir := filepath.Join(tmpAppData, "Microsoft", "Windows", "Start Menu", "Programs", "Antigravity")
	if err := os.MkdirAll(taskbarDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(startDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pinnedLnk := filepath.Join(taskbarDir, "Antigravity.lnk")
	startLnk := filepath.Join(startDir, "Antigravity.lnk")
	lnkBytes := buildTestLnkWithLocalPath(targetExe)
	if err := os.WriteFile(pinnedLnk, lnkBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(startLnk, lnkBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	if hit := findDesktopShortcutForExe(targetExe); !strings.EqualFold(hit, pinnedLnk) {
		t.Fatalf("expected pinned taskbar lnk %q, got %q", pinnedLnk, hit)
	}
	if !hasUserDataDirArg([]string{"--user-data-dir=C:\\iso"}) {
		t.Fatalf("expected --user-data-dir arg to be detected")
	}
	if hasUserDataDirArg([]string{"--remote-debugging-port=0"}) {
		t.Fatalf("unexpected --user-data-dir detection on debug flag")
	}
}
