package pkgbuild

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderRPMSpecContainsRequiredMetadata(t *testing.T) {
	spec := renderRPMSpec("1.2.3", "arm64")
	if strings.Contains(spec, "BuildArch:") {
		t.Fatalf("rpm spec must not hardcode BuildArch (breaks cross-arch rpmbuild --target):\n%s", spec)
	}
	for _, want := range []string{
		"Version:        1.2.3",
		"# TargetArch: aarch64",
		"%define debug_package %{nil}",
		"%define __os_install_post %{nil}",
		"/opt/motehalo/motehalo",
		"/usr/bin/motehalo-cli",
		"motehalo.desktop",
	} {
		if !strings.Contains(spec, want) {
			t.Fatalf("rpm spec missing %q:\n%s", want, spec)
		}
	}
}

func TestCreatePortableZipPacksBinariesWebDistAndReadme(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "dist", "windows")
	_ = os.MkdirAll(filepath.Join(src, "web-dist", "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "MoteHalo.exe"), []byte("exe"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "motehalo-cli.exe"), []byte("cli"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "web-dist", "index.html"), []byte("<html></html>"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "web-dist", "assets", "app.js"), []byte("console.log(1)"), 0o644)

	outZip := filepath.Join(root, "MoteHalo-1.2.3-windows-amd64-portable.zip")
	if err := createPortableZip(src, "1.2.3", outZip); err != nil {
		t.Fatalf("createPortableZip failed: %v", err)
	}
	zr, err := zip.OpenReader(outZip)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()

	got := map[string]bool{}
	for _, f := range zr.File {
		got[f.Name] = true
	}
	for _, want := range []string{
		"MoteHalo-1.2.3-portable/MoteHalo.exe",
		"MoteHalo-1.2.3-portable/motehalo-cli.exe",
		"MoteHalo-1.2.3-portable/web-dist/index.html",
		"MoteHalo-1.2.3-portable/web-dist/assets/app.js",
		"MoteHalo-1.2.3-portable/README-便携版.txt",
	} {
		if !got[want] {
			t.Fatalf("missing zip entry %q (got=%v)", want, got)
		}
	}
}
