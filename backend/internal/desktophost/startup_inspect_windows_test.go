//go:build windows

package desktophost

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractExePathFromRunCommand(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   `"D:\MySoftware\Tool\MoteHalo\MoteHalo.exe" --mygo-opened-at-login`,
			want: filepath.Clean(`D:\MySoftware\Tool\MoteHalo\MoteHalo.exe`),
		},
		{
			in:   `"C:\Program Files\MoteHalo App\MoteHalo.exe" --mygo-opened-at-login`,
			want: filepath.Clean(`C:\Program Files\MoteHalo App\MoteHalo.exe`),
		},
		{
			in:   `D:\MoteHalo\MoteHalo.exe --silent`,
			want: filepath.Clean(`D:\MoteHalo\MoteHalo.exe`),
		},
		{
			in:   ``,
			want: ``,
		},
	}

	for _, tc := range cases {
		got := extractExePathFromRunCommand(tc.in)
		if !strings.EqualFold(got, tc.want) {
			t.Fatalf("extractExePathFromRunCommand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
