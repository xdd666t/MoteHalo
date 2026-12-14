package release

import (
	"mote/backend/internal/cli/cliutil"
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncrementReleaseVersionSkipsFourAndCarries(t *testing.T) {
	cases := [][2]string{
		{"0.1.0", "0.1.1"},
		{"0.1.3", "0.1.5"},
		{"0.1.13", "0.1.15"},
		{"0.1.39", "0.1.50"},
		{"0.3.100", "0.5.0"},
		{"0.10.100", "1.0.0"},
	}
	for _, tc := range cases {
		got, err := IncrementReleaseVersion(tc[0])
		if err != nil {
			t.Fatalf("IncrementReleaseVersion(%q) error: %v", tc[0], err)
		}
		if got != tc[1] {
			t.Fatalf("IncrementReleaseVersion(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestChangelogRecordAccumulatesPendingAndBumpArchives(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "version.properties"), []byte("version=0.1.0\nforceUpdate=false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("export default defineConfig({\n  version: \"0.1.0\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "web", "package.json"), []byte("{\n  \"name\": \"mote-web\",\n  \"version\": \"0.1.0\",\n  \"dependencies\": { \"foo\": \"1.0.0\" }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("# Changelog\n\n## v0.1.0 (2026-12-05)\n- 初始版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 同一待发版本内连续多次追加（含单次多条、多行与重复去重），版本号保持 0.1.0 不提前递增
	if code := RecordChangelogEntries(root, []string{
		"新增：本地额度自动回溯与一键校准",
		"- 优化：按账号独立记住统计窗口筛选",
	}); code != 0 {
		t.Fatalf("RecordChangelogEntries batch 1 failed with code %d", code)
	}
	if code := RecordChangelogEntry(root, "修复：重装后历史时间线丢失\n- 优化：按账号独立记住统计窗口筛选"); code != 0 {
		t.Fatalf("RecordChangelogEntry batch 2 failed with code %d", code)
	}
	if ver, err := ReadVersionName(root); err != nil || ver != "0.1.0" {
		t.Fatalf("RecordChangelogEntries must not bump version.properties, got %q (err=%v)", ver, err)
	}
	if code := ValidateChangelogConsistency(root); code != 0 {
		t.Fatalf("ValidateChangelogConsistency should pass when pending section v0.1.1 exists")
	}

	pendingNotes := extractChangelogNotesForVersion(root, "0.1.1")
	wantLines := []string{
		"- 新增：本地额度自动回溯与一键校准",
		"- 优化：按账号独立记住统计窗口筛选",
		"- 修复：重装后历史时间线丢失",
	}
	if pendingNotes != strings.Join(wantLines, "\n") {
		t.Fatalf("unexpected pending notes:\ngot:\n%s\nwant:\n%s", pendingNotes, strings.Join(wantLines, "\n"))
	}

	// 2. 封版推进至 0.1.1：保留已有待发多条说明，并在显式提供 extraNotes 时一并追加
	bumpedVer, code := BumpReleaseVersion(root, "优化：补齐热更新说明排版")
	if code != 0 || bumpedVer != "0.1.1" {
		t.Fatalf("BumpReleaseVersion failed: ver=%q code=%d", bumpedVer, code)
	}
	wantAfterBump := append(append([]string(nil), wantLines...), "- 优化：补齐热更新说明排版")
	if got := extractChangelogNotesForVersion(root, "0.1.1"); got != strings.Join(wantAfterBump, "\n") {
		t.Fatalf("BumpReleaseVersion altered accumulated notes:\ngot:\n%s\nwant:\n%s", got, strings.Join(wantAfterBump, "\n"))
	}
	if code := ValidateChangelogConsistency(root); code != 0 {
		t.Fatalf("ValidateChangelogConsistency failed after bump")
	}

	// 3. 无待发章节直接封版时，自动回退默认文案；再连续推进 10 个版本触发跳过 4 与超 10 节自动归档
	noPendingVer, code := BumpReleaseVersion(root, "")
	if code != 0 || noPendingVer != "0.1.2" {
		t.Fatalf("BumpReleaseVersion without pending failed: ver=%q code=%d", noPendingVer, code)
	}
	if got := extractChangelogNotesForVersion(root, "0.1.2"); got != "- 常规体验优化与问题修复" {
		t.Fatalf("expected fallback note for v0.1.2, got %q", got)
	}

	for i := 0; i < 10; i++ {
		if code := RecordChangelogEntry(root, fmt.Sprintf("迭代变更 #%d", i+1)); code != 0 {
			t.Fatalf("RecordChangelogEntry #%d failed with code %d", i+1, code)
		}
		if _, code := BumpReleaseVersion(root, ""); code != 0 {
			t.Fatalf("BumpReleaseVersion #%d failed with code %d", i+1, code)
		}
	}
	if code := ValidateChangelogConsistency(root); code != 0 {
		t.Fatalf("ValidateChangelogConsistency failed")
	}

	ver, err := ReadVersionName(root)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ver, "4") {
		t.Fatalf("version must not contain 4, got %s", ver)
	}

	// 验证 mygo.config.ts 与 web/package.json 已同步且依赖版本未被误改
	mygoRaw, _ := os.ReadFile(filepath.Join(root, "mygo.config.ts"))
	if !strings.Contains(string(mygoRaw), fmt.Sprintf(`version: "%s"`, ver)) {
		t.Fatalf("mygo.config.ts not synced to %s: %s", ver, string(mygoRaw))
	}
	pkgRaw, _ := os.ReadFile(filepath.Join(root, "web", "package.json"))
	if !strings.Contains(string(pkgRaw), fmt.Sprintf(`"version": "%s"`, ver)) {
		t.Fatalf("web/package.json not synced to %s: %s", ver, string(pkgRaw))
	}

	// 验证归档文件已生成且根 CHANGELOG 保持 10 节
	rootRaw, _ := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	_, rootSecs := SplitChangelogSections(string(rootRaw))
	if len(rootSecs) != rootChangelogMaxSections {
		t.Fatalf("expected %d root changelog sections, got %d", rootChangelogMaxSections, len(rootSecs))
	}
	archPath := filepath.Join(root, "docs", "changelog", "CHANGELOG-v0.1.md")
	if !cliutil.FileExists(archPath) {
		t.Fatalf("expected archive file at %s", archPath)
	}
}

func TestValidateChangelogConsistencyRejectsBrokenStructureAndDrift(t *testing.T) {
	setup := func(changelog string, mygoVer string, webVer string) string {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "version.properties"), []byte("version=0.1.2\nforceUpdate=false\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte(fmt.Sprintf("export default defineConfig({\n  version: \"%s\",\n});\n", mygoVer)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "web", "package.json"), []byte(fmt.Sprintf("{\n  \"name\": \"mote-web\",\n  \"version\": \"%s\"\n}\n", webVer)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte(changelog), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}

	// 重复版本章节
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- a\n\n## v0.1.2 (2026-12-06)\n- b\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected duplicate version header to fail")
	}
	// 非降序排列
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- a\n\n## v0.1.0 (2026-12-05)\n- b\n\n## v0.1.1 (2026-12-06)\n- c\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected non-descending versions to fail")
	}
	// 空章节
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n\n## v0.1.1 (2026-12-06)\n- ok\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected empty section body to fail")
	}
	// mygo.config.ts 版本漂移
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n", "0.1.1", "0.1.2")); code == 0 {
		t.Fatalf("expected mygo.config.ts version drift to fail")
	}
	// web/package.json 版本漂移
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n", "0.1.2", "0.1.1")); code == 0 {
		t.Fatalf("expected web/package.json version drift to fail")
	}
	// 跳过超过一个版本的顶部章节（当前 0.1.2，下一版本应为 0.1.3，出现 0.1.5 必须拒绝）
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.5 (2026-12-06)\n- jumped\n\n## v0.1.2 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected jumped top version v0.1.5 to fail")
	}
	// 待发版本累积态合法（当前 0.1.2，顶部为待发 v0.1.3）
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.3 (2026-12-06)\n- 新增：待发特性\n\n## v0.1.2 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code != 0 {
		t.Fatalf("expected valid pending changelog to pass, got %d", code)
	}
	// 已发版本干净态合法
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n\n## v0.1.1 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code != 0 {
		t.Fatalf("expected valid changelog to pass, got %d", code)
	}
}

func TestKeygenAndMyGoUpdateBundleSignature(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"Mote\",\n  version: \"0.1.0\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}

	pub, gh, err := mygoUpdateConfig(root)
	if err != nil {
		t.Fatalf("mygoUpdateConfig failed: %v", err)
	}
	if gh != defaultGitHubSlug || pub == "" {
		t.Fatalf("unexpected mygo config: pub=%q gh=%q", pub, gh)
	}

	appDir := filepath.Join(root, "dist", "windows")
	if err := os.MkdirAll(filepath.Join(appDir, "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Mote.exe"), []byte("fake-mote-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "web-dist", "index.html"), []byte("<html>mote</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := buildMygoUpdateBundle(root, "0.1.1", "- 测试签名更新", true)
	if err != nil {
		t.Fatalf("buildMygoUpdateBundle failed: %v", err)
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
	if m.Version != "0.1.1" || !m.ForceUpdate || !strings.Contains(m.URL, "/releases/download/v0.1.1/Mote-0.1.1-windows-amd64.tar.gz") {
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

func TestBuildReleaseBodyMinimalAndCIProvenance(t *testing.T) {
	body := buildReleaseBodyWithCI("- 新增自动更新", ciProvenanceInfo{})
	if !strings.Contains(body, "### 更新内容\n- 新增自动更新") {
		t.Fatalf("release body missing notes:\n%s", body)
	}
	for _, forbidden := range []string{"### 更新策略", "### 校验信息", "<!-- mote_release:"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("release body should not contain %q:\n%s", forbidden, body)
		}
	}

	ciBody := buildReleaseBodyWithCI("- 接入 DPAPI 与公开 CI", ciProvenanceInfo{
		Enabled:    true,
		ServerURL:  "https://github.com",
		Repository: "xdd666t/mote",
		CommitSHA:  "0123456789abcdef0123456789abcdef01234567",
		RunID:      "987654321",
	})
	for _, want := range []string{
		"### 公开构建与溯源验证",
		"Windows / macOS / Linux",
		"SHA256SUMS.txt",
		"https://github.com/xdd666t/mote/commit/0123456789abcdef0123456789abcdef01234567",
		"https://github.com/xdd666t/mote/actions/runs/987654321",
		"gh attestation verify <安装包文件> --repo xdd666t/mote",
	} {
		if !strings.Contains(ciBody, want) {
			t.Fatalf("CI release body missing %q:\n%s", want, ciBody)
		}
	}
	for _, forbidden := range []string{"### 更新策略", "### 校验信息", "<!-- mote_release:"} {
		if strings.Contains(ciBody, forbidden) {
			t.Fatalf("CI release body should not contain %q:\n%s", forbidden, ciBody)
		}
	}

	sumsPath := filepath.Join(t.TempDir(), "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, []ReleaseAssetMeta{
		{Name: "Mote-Setup-0.1.27.exe", SHA256: strings.Repeat("A", 64)},
		{Name: "SHA256SUMS.txt", SHA256: strings.Repeat("f", 64)},
	}); err != nil {
		t.Fatalf("writeSHA256SumsFile failed: %v", err)
	}
	sumsRaw, err := os.ReadFile(sumsPath)
	if err != nil {
		t.Fatalf("read SHA256SUMS.txt failed: %v", err)
	}
	wantLine := strings.Repeat("a", 64) + "  Mote-Setup-0.1.27.exe\n"
	if string(sumsRaw) != wantLine {
		t.Fatalf("unexpected SHA256SUMS.txt:\ngot:  %q\nwant: %q", string(sumsRaw), wantLine)
	}
}

func TestBuildStopProcessesInRootScriptScopesToTargetDir(t *testing.T) {
	targetDir := filepath.Join(t.TempDir(), "dist", "windows")
	script := buildStopProcessesInRootScript(targetDir)
	if strings.Contains(script, "Mote.exe") && strings.Contains(script, "-or") {
		t.Fatalf("script must not unconditionally kill all Mote.exe processes: %s", script)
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

	if code := StopMoteProcesses(t.TempDir()); code != 0 {
		t.Fatalf("StopMoteProcesses on empty temp dir returned %d, want 0", code)
	}
}

func TestBuildUpdateBundleCommandFallsBackToChangelogNotes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "version.properties"), []byte("version=0.1.79\nforceUpdate=false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"Mote\",\n  version: \"0.1.79\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("# CHANGELOG\n\n## v0.1.80 (2026-12-09)\n- 新增：待发条目\n\n## v0.1.79 (2026-12-08)\n- 优化：三端热更新说明同步\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}
	linuxDir := filepath.Join(root, "dist", "linux-amd64")
	if err := os.MkdirAll(linuxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linuxDir, "mote"), []byte("fake-linux-bin"), 0o755); err != nil {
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
	if err := os.WriteFile(filepath.Join(assetsDir, "Mote-0.1.79-darwin-arm64.dmg"), []byte("arm64-dmg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "Mote-0.1.79-darwin-amd64.dmg"), []byte("amd64-dmg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := FinalizeReleaseManifests(root, "dist/final-manifests", "0.1.79"); code != 0 {
		t.Fatalf("FinalizeReleaseManifests failed: %d", code)
	}
	sumsRaw, err := os.ReadFile(filepath.Join(assetsDir, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sumsRaw), "Mote-0.1.79-darwin-arm64.dmg") || !strings.Contains(string(sumsRaw), "Mote-0.1.79-darwin-amd64.dmg") {
		t.Fatalf("unexpected SHA256SUMS.txt:\n%s", string(sumsRaw))
	}
	caskRaw, err := os.ReadFile(filepath.Join(assetsDir, "mote.rb"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(caskRaw), "REPLACE_WITH_") {
		t.Fatalf("mote.rb still contains placeholder SHA:\n%s", string(caskRaw))
	}
}

func TestDarwinUpdateBundlePreservesAppBundleRootForMyGo(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.config.ts"), []byte("import { defineConfig } from \"mygo-cli\";\n\nexport default defineConfig({\n  name: \"Mote\",\n  version: \"0.1.86\",\n});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := GenerateMygoUpdateKeypair(root, false); code != 0 {
		t.Fatalf("GenerateMygoUpdateKeypair failed: %d", code)
	}

	appDir := filepath.Join(root, "dist", "macos-arm64", "Mote.app")
	if err := os.MkdirAll(filepath.Join(appDir, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appDir, "Contents", "Resources", "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "MacOS", "Mote"), []byte("fake-darwin-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Resources", "web-dist", "index.html"), []byte("<html>mote</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := buildMygoUpdateBundleForTarget(root, "darwin-arm64", "", "0.1.86", "- 修复 macOS 热更新", false)
	if err != nil {
		t.Fatalf("buildMygoUpdateBundleForTarget darwin-arm64 failed: %v", err)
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
	if _, ok := topEntries["Mote.app"]; !ok {
		t.Fatalf("expected top-level entry Mote.app, got %v", topEntries)
	}
	for _, want := range []string{
		"Mote.app/Contents/Info.plist",
		"Mote.app/Contents/MacOS/Mote",
		"Mote.app/Contents/Resources/web-dist/index.html",
	} {
		if !seenFiles[want] {
			t.Fatalf("missing %q in darwin update archive (seen=%v)", want, seenFiles)
		}
	}
}
