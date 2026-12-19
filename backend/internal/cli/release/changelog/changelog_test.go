package changelog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/cli/cliutil"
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
	if err := os.WriteFile(filepath.Join(root, "web", "package.json"), []byte("{\n  \"name\": \"motehalo-web\",\n  \"version\": \"0.1.0\",\n  \"dependencies\": { \"foo\": \"1.0.0\" }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs", "changelog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ActiveChangelogPath(root), []byte("# Changelog\n\n## v0.1.0 (2026-12-05)\n- 初始版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}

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

	pendingNotes := ExtractChangelogNotesForVersion(root, "0.1.1")
	wantLines := []string{
		"- 新增：本地额度自动回溯与一键校准",
		"- 优化：按账号独立记住统计窗口筛选",
		"- 修复：重装后历史时间线丢失",
	}
	if pendingNotes != strings.Join(wantLines, "\n") {
		t.Fatalf("unexpected pending notes:\ngot:\n%s\nwant:\n%s", pendingNotes, strings.Join(wantLines, "\n"))
	}

	bumpedVer, code := BumpReleaseVersion(root, "优化：补齐热更新说明排版")
	if code != 0 || bumpedVer != "0.1.1" {
		t.Fatalf("BumpReleaseVersion failed: ver=%q code=%d", bumpedVer, code)
	}
	wantAfterBump := append(append([]string(nil), wantLines...), "- 优化：补齐热更新说明排版")
	if got := ExtractChangelogNotesForVersion(root, "0.1.1"); got != strings.Join(wantAfterBump, "\n") {
		t.Fatalf("BumpReleaseVersion altered accumulated notes:\ngot:\n%s\nwant:\n%s", got, strings.Join(wantAfterBump, "\n"))
	}
	if code := ValidateChangelogConsistency(root); code != 0 {
		t.Fatalf("ValidateChangelogConsistency failed after bump")
	}

	noPendingVer, code := BumpReleaseVersion(root, "")
	if code != 0 || noPendingVer != "0.1.2" {
		t.Fatalf("BumpReleaseVersion without pending failed: ver=%q code=%d", noPendingVer, code)
	}
	if got := ExtractChangelogNotesForVersion(root, "0.1.2"); got != "- 常规体验优化与问题修复" {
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

	mygoRaw, _ := os.ReadFile(filepath.Join(root, "mygo.config.ts"))
	if !strings.Contains(string(mygoRaw), fmt.Sprintf(`version: "%s"`, ver)) {
		t.Fatalf("mygo.config.ts not synced to %s: %s", ver, string(mygoRaw))
	}
	pkgRaw, _ := os.ReadFile(filepath.Join(root, "web", "package.json"))
	if !strings.Contains(string(pkgRaw), fmt.Sprintf(`"version": "%s"`, ver)) {
		t.Fatalf("web/package.json not synced to %s: %s", ver, string(pkgRaw))
	}

	rootRaw, _ := os.ReadFile(ActiveChangelogPath(root))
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
		if err := os.WriteFile(filepath.Join(root, "web", "package.json"), []byte(fmt.Sprintf("{\n  \"name\": \"motehalo-web\",\n  \"version\": \"%s\"\n}\n", webVer)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "docs", "changelog"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ActiveChangelogPath(root), []byte(changelog), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}

	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- a\n\n## v0.1.2 (2026-12-06)\n- b\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected duplicate version header to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- a\n\n## v0.1.0 (2026-12-05)\n- b\n\n## v0.1.1 (2026-12-06)\n- c\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected non-descending versions to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n\n## v0.1.1 (2026-12-06)\n- ok\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected empty section body to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n", "0.1.1", "0.1.2")); code == 0 {
		t.Fatalf("expected mygo.config.ts version drift to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n", "0.1.2", "0.1.1")); code == 0 {
		t.Fatalf("expected web/package.json version drift to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.5 (2026-12-06)\n- jumped\n\n## v0.1.2 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code == 0 {
		t.Fatalf("expected jumped top version v0.1.5 to fail")
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.3 (2026-12-06)\n- 新增：待发特性\n\n## v0.1.2 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code != 0 {
		t.Fatalf("expected valid pending changelog to pass, got %d", code)
	}
	if code := ValidateChangelogConsistency(setup("# CHANGELOG\n\n## v0.1.2 (2026-12-06)\n- ok\n\n## v0.1.1 (2026-12-06)\n- prev\n", "0.1.2", "0.1.2")); code != 0 {
		t.Fatalf("expected valid changelog to pass, got %d", code)
	}
}
