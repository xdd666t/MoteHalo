package pkgbuild

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnixPackagingTemplates(t *testing.T) {
	plist := renderMacOSInfoPlist("0.1.77")
	if !strings.Contains(plist, "<string>io.github.xdd666t.motehalo</string>") ||
		!strings.Contains(plist, "<string>0.1.77</string>") ||
		!strings.Contains(plist, "<string>MoteHalo.icns</string>") ||
		!strings.Contains(plist, "<string>zcode</string>") {
		t.Fatalf("unexpected Info.plist:\n%s", plist)
	}
	desk := renderLinuxDesktopEntry("/usr/bin/motehalo")
	if !strings.Contains(desk, "Exec=/usr/bin/motehalo %u") || !strings.Contains(desk, "Icon=motehalo") || !strings.Contains(desk, "MimeType=x-scheme-handler/motehalo;x-scheme-handler/zcode;") {
		t.Fatalf("unexpected .desktop:\n%s", desk)
	}
	portableDesk := renderLinuxDesktopEntry("motehalo")
	if !strings.Contains(portableDesk, "Exec=motehalo %u") {
		t.Fatalf("expected bare Exec=motehalo %%u for portable tarball, got:\n%s", portableDesk)
	}
	if !shouldMarkTarEntryExecutable("MoteHalo.app/Contents/MacOS/MoteHalo") || !shouldMarkTarEntryExecutable("motehalo") || shouldMarkTarEntryExecutable("web-dist/index.html") {
		t.Fatalf("unexpected shouldMarkTarEntryExecutable results")
	}
	ctrl := renderDebianControl("0.1.77", "amd64")
	if !strings.Contains(ctrl, "Package: motehalo") || !strings.Contains(ctrl, "Architecture: amd64") || !strings.Contains(ctrl, "libwebkit2gtk") {
		t.Fatalf("unexpected DEBIAN/control:\n%s", ctrl)
	}
	cask := RenderHomebrewCask("0.1.77", "aaa", "bbb")
	if !strings.Contains(cask, `version "0.1.77"`) || !strings.Contains(cask, `binary "#{appdir}/MoteHalo.app/Contents/MacOS/motehalo-cli"`) {
		t.Fatalf("unexpected Homebrew Cask:\n%s", cask)
	}
}

func TestEncodeICNSFromPNGAndFinalizeManifests(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 37, G: 99, B: 235, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	icns, err := EncodeICNSFromPNG(pngBuf.Bytes())
	if err != nil {
		t.Fatalf("EncodeICNSFromPNG: %v", err)
	}
	if len(icns) < 16 || string(icns[:4]) != "icns" {
		t.Fatalf("invalid icns header: len=%d", len(icns))
	}
	if gotLen := binary.BigEndian.Uint32(icns[4:8]); int(gotLen) != len(icns) {
		t.Fatalf("icns length mismatch: header=%d actual=%d", gotLen, len(icns))
	}
	if !bytes.Contains(icns, []byte("ic08")) || !bytes.Contains(icns, []byte("ic09")) {
		t.Fatalf("missing expected ic08/ic09 chunks")
	}

	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "MoteHalo-0.1.77-darwin-arm64.dmg"), []byte("arm64-dmg"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "MoteHalo-0.1.77-darwin-amd64.dmg"), []byte("amd64-dmg"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "MoteHalo-Setup-0.1.77.exe"), []byte("win-exe"), 0o644)
	if code := FinalizeReleaseManifests(tmp, tmp, "0.1.77"); code != 0 {
		t.Fatalf("FinalizeReleaseManifests failed: code=%d", code)
	}
	sums, err := os.ReadFile(filepath.Join(tmp, "SHA256SUMS.txt"))
	if err != nil || !strings.Contains(string(sums), "MoteHalo-0.1.77-darwin-arm64.dmg") || !strings.Contains(string(sums), "MoteHalo-Setup-0.1.77.exe") {
		t.Fatalf("unexpected SHA256SUMS.txt: %s err=%v", string(sums), err)
	}
	cask, err := os.ReadFile(filepath.Join(tmp, "motehalo.rb"))
	if err != nil || strings.Contains(string(cask), "REPLACE_WITH_") {
		t.Fatalf("unexpected motehalo.rb with placeholder: %s err=%v", string(cask), err)
	}
}
