package arch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/cli/arch/quality"
	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/cli/cliutil"
)

func formatViolations(viols []report.Violation) string {
	lines := make([]string, 0, len(viols))
	for _, v := range viols {
		lines = append(lines, report.FormatHuman(v))
	}
	return strings.Join(lines, "\n")
}

func TestPlatformManifestAlignmentRealRepo(t *testing.T) {
	repoRoot, err := cliutil.FindRepoRoot("")
	if err != nil {
		t.Fatalf("cliutil.FindRepoRoot failed: %v", err)
	}
	if errs := checkPlatformManifestAlignment(repoRoot); len(errs) > 0 {
		t.Fatalf("real repo manifest alignment failed:\n%s", strings.Join(errs, "\n"))
	}
}

func TestPlatformManifestDetectsMissingAndRogueFeatures(t *testing.T) {
	repoRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(repoRoot, "config", "platforms.manifest.json"), `{
  "schemaVersion": 1,
  "aiPlatforms": [
    { "id": "alpha", "tier": "standard", "unambiguous": true }
  ],
  "nonAIWorkshops": ["systools"],
  "systemBackendFeatures": ["settings"],
  "systemWebFeatures": ["ai-overview-ui"]
}`)
	mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "app", "background", "feature_contracts.go"), `package background`)
	mustWriteFile(t, filepath.Join(repoRoot, "web", "packages", "desktop-app", "src", "featureRegistry.ts"), ``)
	mustWriteFile(t, filepath.Join(repoRoot, "web", "tsconfig.json"), `{"references":[]}`)
	mustWriteFile(t, filepath.Join(repoRoot, "web", "packages", "desktop-app", "package.json"), `{"dependencies":{}}`)
	if err := os.MkdirAll(filepath.Join(repoRoot, "backend", "internal", "feature", "rogueplat"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, "web", "packages", "feature", "rogueplat-ui"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	errs := checkPlatformManifestAlignment(repoRoot)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"缺少后端目录 backend/internal/feature/alpha",
		"缺少前端目录 web/packages/feature/alpha-ui",
		"未在 backend/internal/app/background/feature_contracts.go 中注册",
		"未在 web/packages/desktop-app/src/featureRegistry.ts 中注册",
		"未登记到 web/tsconfig.json references",
		"未登记到 web/packages/desktop-app/package.json dependencies",
		"未在 config/platforms.manifest.json 登记的后端功能目录: backend/internal/feature/rogueplat",
		"未在 config/platforms.manifest.json 登记的前端功能目录: web/packages/feature/rogueplat-ui",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected manifest violation containing %q, got:\n%s", want, joined)
		}
	}
}

func TestZeroExemptionQualityGatesBlockAllViolations(t *testing.T) {
	repoRoot := t.TempDir()

	// ShortFunc 4 lines (ok), LongFunc 8 lines (blocked > 5)
	mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "demo", "sample.go"), `package demo

func ShortFunc() int {
	return 1
}

func LongFunc() int {
	a := 1
	b := 2
	c := 3
	d := 4
	e := 5
	return a + b + c + d + e
}
`)

	// BadComp 9 lines (blocked > 5) + 2x as unknown as (blocked)
	mustWriteFile(t, filepath.Join(repoRoot, "web", "packages", "feature", "demo-ui", "src", "View.tsx"), `export const BadComp = () => {
  const a = ({} as unknown as string);
  const b = ({} as unknown as number);
  const c = 1;
  const d = 2;
  const e = 3;
  const f = 4;
  return <div>{a}{b}{c}{d}{e}{f}</div>;
};
`)

	errs := quality.CheckQualityGatesWithThresholds(repoRoot, quality.Thresholds{
		MaxGoFuncLines:       5,
		MaxGoNesting:         4,
		MaxWebComponentLines: 5,
		MaxWebFuncLines:      150,
		MaxWebNesting:        4,
		MaxPkgFiles:          12,
		MaxPkgLines:          3000,
	})
	joined := formatViolations(errs)
	for _, want := range []string{
		"Go 函数长度超硬上限 (8 > 5): internal/demo/sample.go::LongFunc",
		"Web 组件长度超硬上限 (9 > 5): web/packages/feature/demo-ui/src/View.tsx::BadComp",
		"Web 生产代码禁止 `as unknown as` 类型逃逸 (2 处): web/packages/feature/demo-ui/src/View.tsx",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected quality gate violation containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "ShortFunc") {
		t.Fatalf("expected ShortFunc within hard limit to pass, got:\n%s", joined)
	}
}

func TestZeroExemptionPackageBudgetBlocksOverBudgetDir(t *testing.T) {
	repoRoot := t.TempDir()

	for _, f := range []string{"a.go", "b.go"} {
		mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "okpkg", f), "package okpkg\n\nvar _ = 1\n")
	}
	for _, f := range []string{"a.go", "b.go", "c.go"} {
		mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "overpkg", f), "package overpkg\n\nvar _ = 1\n")
	}

	errs := quality.CheckQualityGatesWithThresholds(repoRoot, quality.Thresholds{
		MaxGoFuncLines:       100,
		MaxGoNesting:         4,
		MaxWebComponentLines: 400,
		MaxWebFuncLines:      150,
		MaxWebNesting:        4,
		MaxPkgFiles:          2,
		MaxPkgLines:          20,
	})
	joined := formatViolations(errs)
	if !strings.Contains(joined, "包/目录体量超硬上限 (3文件/9行 > 2文件/20行): backend/internal/overpkg") {
		t.Fatalf("expected overpkg budget violation, got:\n%s", joined)
	}
	if strings.Contains(joined, "backend/internal/okpkg") {
		t.Fatalf("expected okpkg within hard limit to pass, got:\n%s", joined)
	}
}
