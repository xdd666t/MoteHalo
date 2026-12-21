package pkgbuild

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeygenAndMyGoUpdateBundleSignature(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"MoteHalo\",\n  version: \"0.1.0\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}

	pub, gh, err := MygoUpdateConfig(root)
	if err != nil {
		t.Fatalf("MygoUpdateConfig failed: %v", err)
	}
	if gh != defaultGitHubSlug || pub == "" {
		t.Fatalf("unexpected mygo config: pub=%q gh=%q", pub, gh)
	}

	appDir := filepath.Join(root, "dist", "windows")
	if err := os.MkdirAll(filepath.Join(appDir, "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "MoteHalo.exe"), []byte("fake-motehalo-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "web-dist", "index.html"), []byte("<html>motehalo</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := BuildMygoUpdateBundle(root, "0.1.1", "- 测试签名更新", true)
	if err != nil {
		t.Fatalf("BuildMygoUpdateBundle failed: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected [archive, manifest], got %v", files)
	}
	archivePath, manifestPath := files[0], files[1]
	if !strings.HasSuffix(archivePath, ".tar.gz") || filepath.Base(manifestPath) != "update-windows-amd64.json" {
		t.Fatalf("unexpected bundle output order/names: %v", files)
	}

	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version     string `json:"version"`
		Notes       string `json:"notes"`
		URL         string `json:"url"`
		Size        int64  `json:"size"`
		Signature   string `json:"signature"`
		ForceUpdate bool   `json:"forceUpdate"`
	}
	if err := json.Unmarshal(rawManifest, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.1.1" || !m.ForceUpdate || !strings.Contains(m.URL, "/releases/download/v0.1.1/MoteHalo-0.1.1-windows-amd64.tar.gz") {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	archiveBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(archiveBytes)) != m.Size {
		t.Fatalf("manifest size %d != actual %d", m.Size, len(archiveBytes))
	}
	digest := sha256.Sum256(archiveBytes)
	pubBytes, _ := base64.StdEncoding.DecodeString(pub)
	sigBytes, _ := base64.StdEncoding.DecodeString(m.Signature)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), digest[:], sigBytes) {
		t.Fatal("Ed25519 signature verification failed")
	}
}

func TestBuildStopProcessesInRootScriptScopesToTargetDir(t *testing.T) {
	targetDir := filepath.Join(t.TempDir(), "dist", "windows")
	script := buildStopProcessesInRootScript(targetDir)
	if strings.Contains(script, "MoteHalo.exe") && strings.Contains(script, "-or") {
		t.Fatalf("script must not unconditionally kill all MoteHalo.exe processes: %s", script)
	}
	if !strings.Contains(script, `.TrimEnd('\', '/') + '\'`) {
		t.Fatalf("script must enforce trailing directory separator to avoid sibling-dir prefix match: %s", script)
	}
	if !strings.Contains(script, "$_.ExecutablePath.StartsWith($root, [System.StringComparison]::OrdinalIgnoreCase)") {
		t.Fatalf("script must filter strictly by ExecutablePath prefix: %s", script)
	}

	quotedDir := filepath.Join(t.TempDir(), "user's build", "windows")
	quotedScript := buildStopProcessesInRootScript(quotedDir)
	if !strings.Contains(quotedScript, "user''s build") {
		t.Fatalf("script must escape single quotes in target path: %s", quotedScript)
	}

	if code := StopMoteHaloProcesses(t.TempDir()); code != 0 {
		t.Fatalf("StopMoteHaloProcesses on empty temp dir returned %d, want 0", code)
	}
}

func TestBuildUpdateBundleCommandFallsBackToChangelogNotes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "version.properties"), []byte("version=0.1.79\nforceUpdate=false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"MoteHalo\",\n  version: \"0.1.79\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs", "changelog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "changelog", "CHANGELOG.md"), []byte("# CHANGELOG\n\n## v0.1.80 (2026-12-09)\n- 新增：待发条目\n\n## v0.1.79 (2026-12-08)\n- 优化：三端热更新说明同步\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}
	linuxDir := filepath.Join(root, "dist", "linux-amd64")
	if err := os.MkdirAll(linuxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linuxDir, "motehalo"), []byte("fake-linux-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code := BuildUpdateBundleCommand(root, "linux-amd64", "0.1.79", "", false); code != 0 {
		t.Fatalf("BuildUpdateBundleCommand failed: %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(root, "dist", "update", "update-linux-amd64.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version string `json:"version"`
		Notes   string `json:"notes"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.1.79" || m.Notes != "- 优化：三端热更新说明同步" {
		t.Fatalf("unexpected manifest notes fallback: %+v", m)
	}
}

func TestFinalizeReleaseManifestsResolvesRepoRelativeDir(t *testing.T) {
	root := t.TempDir()
	assetsDir := filepath.Join(root, "dist", "final-manifests")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "MoteHalo-0.1.79-darwin-arm64.dmg"), []byte("arm64-dmg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "MoteHalo-0.1.79-darwin-amd64.dmg"), []byte("amd64-dmg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := FinalizeReleaseManifests(root, "dist/final-manifests", "0.1.79"); code != 0 {
		t.Fatalf("FinalizeReleaseManifests failed: %d", code)
	}
	sumsRaw, err := os.ReadFile(filepath.Join(assetsDir, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sumsRaw), "MoteHalo-0.1.79-darwin-arm64.dmg") || !strings.Contains(string(sumsRaw), "MoteHalo-0.1.79-darwin-amd64.dmg") {
		t.Fatalf("unexpected SHA256SUMS.txt:\n%s", string(sumsRaw))
	}
	caskRaw, err := os.ReadFile(filepath.Join(assetsDir, "motehalo.rb"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(caskRaw), "REPLACE_WITH_") {
		t.Fatalf("motehalo.rb still contains placeholder SHA:\n%s", string(caskRaw))
	}
}

func TestDarwinUpdateBundlePreservesAppBundleRootForMyGo(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"MoteHalo\",\n  version: \"0.1.86\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}

	appDir := filepath.Join(root, "dist", "macos-arm64", "MoteHalo.app")
	if err := os.MkdirAll(filepath.Join(appDir, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appDir, "Contents", "Resources", "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "MacOS", "MoteHalo"), []byte("fake-darwin-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Resources", "web-dist", "index.html"), []byte("<html>motehalo</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := BuildMygoUpdateBundleForTarget(root, "darwin-arm64", "", "0.1.86", "- 修复 macOS 热更新", false)
	if err != nil {
		t.Fatalf("BuildMygoUpdateBundleForTarget darwin-arm64 failed: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected [archive, manifest], got %v", files)
	}

	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	topEntries := map[string]struct{}{}
	seenFiles := map[string]bool{}
	for {
		hdr, rErr := tr.Next()
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			t.Fatalf("read tar: %v", rErr)
		}
		clean := path.Clean(hdr.Name)
		if clean == "." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") {
			t.Fatalf("invalid archive path: %q", hdr.Name)
		}
		top := strings.SplitN(clean, "/", 2)[0]
		topEntries[top] = struct{}{}
		seenFiles[clean] = true
	}
	if len(topEntries) != 1 {
		t.Fatalf("expected single top-level .app entry for mygo stageBundle, got %v", topEntries)
	}
	if _, ok := topEntries["MoteHalo.app"]; !ok {
		t.Fatalf("expected top-level entry MoteHalo.app, got %v", topEntries)
	}
	for _, want := range []string{
		"MoteHalo.app/Contents/Info.plist",
		"MoteHalo.app/Contents/MacOS/MoteHalo",
		"MoteHalo.app/Contents/Resources/web-dist/index.html",
	} {
		if !seenFiles[want] {
			t.Fatalf("missing %q in darwin update archive (seen=%v)", want, seenFiles)
		}
	}
}

func TestUpdateBundlesIncludeLegacyForwardersWithoutPollutingDist(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"MoteHalo\",\n  version: \"0.2.59\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}

	winDist := filepath.Join(root, "dist", "windows")
	legacyWinDir := filepath.Join(root, "dist", "cross", "legacy-windows-amd64")
	if err := os.MkdirAll(filepath.Join(winDist, "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacyWinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(winDist, "MoteHalo.exe"), []byte("new-motehalo"), 0o755)
	_ = os.WriteFile(filepath.Join(winDist, "web-dist", "index.html"), []byte("<html>new</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(legacyWinDir, "Mote.exe"), []byte("forwarder-stub"), 0o755)

	winFiles, err := BuildMygoUpdateBundle(root, "0.2.59", "- fix", false)
	if err != nil {
		t.Fatalf("BuildMygoUpdateBundle failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(winDist, "Mote.exe")); !os.IsNotExist(statErr) {
		t.Fatalf("fresh dist/windows must not contain Mote.exe")
	}
	winEntries := readTarGzEntries(t, winFiles[0])
	if string(winEntries["Mote.exe"]) != "forwarder-stub" {
		t.Fatalf("expected Mote.exe forwarder inside windows update archive, got keys=%v", len(winEntries))
	}

	linuxDist := filepath.Join(root, "dist", "linux-amd64")
	if err := os.MkdirAll(linuxDist, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(linuxDist, "motehalo"), []byte("linux-bin"), 0o755)
	linuxFiles, err := BuildMygoUpdateBundleForTarget(root, "linux-amd64", "", "0.2.59", "- fix", false)
	if err != nil {
		t.Fatalf("BuildMygoUpdateBundleForTarget linux-amd64 failed: %v", err)
	}
	linuxEntries := readTarGzEntries(t, linuxFiles[0])
	if !strings.Contains(string(linuxEntries["mote"]), "MOTEHALO_LEGACY_FORWARDER_V1") {
		t.Fatalf("expected linux mote forwarder script in update archive, got %q", string(linuxEntries["mote"]))
	}
}

func readTarGzEntries(t *testing.T, archivePath string) map[string][]byte {
	t.Helper()
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		hdr, rErr := tr.Next()
		if rErr == io.EOF {
			return out
		}
		if rErr != nil {
			t.Fatal(rErr)
		}
		if hdr.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			out[path.Clean(hdr.Name)] = data
		}
	}
}
