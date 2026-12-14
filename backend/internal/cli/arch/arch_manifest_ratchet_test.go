package arch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mote/backend/internal/cli/arch/quality"
	"mote/backend/internal/cli/arch/report"
	"mote/backend/internal/cli/cliutil"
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

func TestQualityRatchetsBlockRegressionsAndAllowShrinkage(t *testing.T) {
	repoRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(repoRoot, ".arch-quality-baseline.json"), `{
  "maxGoFuncLines": 5,
  "maxWebComponentLines": 5,
  "goFuncLineAllowances": {
    "internal/demo/sample.go::LegacyLong": 7
  },
  "webComponentLineAllowances": {
    "web/packages/feature/demo-ui/src/View.tsx::LegacyComp": 7
  },
  "webAsUnknownAllowances": {
    "web/packages/feature/demo-ui/src/View.tsx": 1
  }
}`)

	// LegacyLong 7 lines (allowed), NewLong 8 lines (blocked)
	mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "demo", "sample.go"), `package demo

func LegacyLong() int {
	a := 1
	b := 2
	c := 3
	d := 4
	return a + b + c + d
}

func NewLong() int {
	a := 1
	b := 2
	c := 3
	d := 4
	e := 5
	return a + b + c + d + e
}
`)

	// LegacyComp grows to 9 lines (blocked), as unknown as grows to 2 (blocked), NewComp 7 lines (blocked)
	mustWriteFile(t, filepath.Join(repoRoot, "web", "packages", "feature", "demo-ui", "src", "View.tsx"), `export const LegacyComp = () => {
  const a = ({} as unknown as string);
  const b = ({} as unknown as number);
  const c = 1;
  const d = 2;
  const e = 3;
  const f = 4;
  return <div>{a}{b}{c}{d}{e}{f}</div>;
};

export function NewComp() {
  const x = 1;
  const y = 2;
  const z = 3;
  const w = 4;
  return <span>{x + y + z + w}</span>;
}
`)

	errs := quality.CheckQualityRatchets(repoRoot)
	joined := formatViolations(errs)
	for _, want := range []string{
		"Go 函数长度棘轮阻断 (8 > 5): internal/demo/sample.go::NewLong",
		"Web 组件长度棘轮阻断 (9 > 7): web/packages/feature/demo-ui/src/View.tsx::LegacyComp",
		"Web 组件长度棘轮阻断 (7 > 5): web/packages/feature/demo-ui/src/View.tsx::NewComp",
		"Web `as unknown as` 棘轮阻断 (2 > 1): web/packages/feature/demo-ui/src/View.tsx",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected ratchet violation containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "LegacyLong") {
		t.Fatalf("expected LegacyLong within allowance (7 <= 7) to pass, got:\n%s", joined)
	}
}

func TestPackageBudgetRatchetBlocksGrowthAndAllowsShrinkage(t *testing.T) {
	repoRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(repoRoot, ".arch-quality-baseline.json"), `{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxPkgFiles": 2,
  "maxPkgLines": 20,
  "goFuncLineAllowances": {},
  "webComponentLineAllowances": {},
  "webAsUnknownAllowances": {},
  "pkgBudgetAllowances": {
    "backend/internal/legacy": { "files": 3, "lines": 12 }
  }
}`)

	// legacy 包保持 3 文件 9 行（符合存量上限 3 文件 / 12 行 -> 放行）
	for _, f := range []string{"a.go", "b.go", "c.go"} {
		mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "legacy", f), "package legacy\n\nvar _ = 1\n")
	}
	// newpkg 包新增 3 文件（无豁免且超过 maxPkgFiles=2 -> 阻断）
	for _, f := range []string{"a.go", "b.go", "c.go"} {
		mustWriteFile(t, filepath.Join(repoRoot, "backend", "internal", "newpkg", f), "package newpkg\n\nvar _ = 1\n")
	}

	errs := quality.CheckQualityRatchets(repoRoot)
	joined := formatViolations(errs)
	if !strings.Contains(joined, "包/目录体量棘轮阻断 (3文件/9行 > 2文件/20行): backend/internal/newpkg") {
		t.Fatalf("expected newpkg budget violation, got:\n%s", joined)
	}
	if strings.Contains(joined, "backend/internal/legacy") {
		t.Fatalf("expected legacy pkg within allowance to pass, got:\n%s", joined)
	}
}

func TestCompareBaselineMonotonicDetectsRelaxationAndAllowsTightening(t *testing.T) {
	baseLine := []byte(`{"maxWebLines":800,"legacyAllowances":{"web/a.ts":820}}`)
	relaxedLine := []byte(`{"maxWebLines":850,"legacyAllowances":{"web/a.ts":830,"web/b.ts":810}}`)
	errs, err := quality.CompareLineBaselineMonotonic(baseLine, relaxedLine)
	if err != nil {
		t.Fatalf("compareLineBaselineMonotonic failed: %v", err)
	}
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"禁止放宽 maxWebLines (800 -> 850)",
		"禁止调大存量额度 (820 -> 830): web/a.ts",
		"禁止新增存量豁免项: web/b.ts (810)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected line monotonic violation %q, got:\n%s", want, joined)
		}
	}

	baseQual := []byte(`{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxWebFuncLines": 150,
  "maxPkgFiles": 12,
  "maxPkgLines": 3000,
  "goFuncLineAllowances": {"a.go::F": 120},
  "webComponentLineAllowances": {},
  "webFuncLineAllowances": {"a.ts::useX": 200},
  "webAsUnknownAllowances": {},
  "pkgBudgetAllowances": {"backend/internal/x": {"files": 15, "lines": 3500}}
}`)
	tightenedQual := []byte(`{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxWebFuncLines": 150,
  "maxPkgFiles": 12,
  "maxPkgLines": 3000,
  "goFuncLineAllowances": {"a.go::F": 110},
  "webComponentLineAllowances": {},
  "webFuncLineAllowances": {},
  "webAsUnknownAllowances": {},
  "pkgBudgetAllowances": {"backend/internal/x": {"files": 14, "lines": 3400}}
}`)
	if qErrs, err := quality.CompareQualityBaselineMonotonic(baseQual, tightenedQual); err != nil || len(qErrs) > 0 {
		t.Fatalf("expected tightened quality baseline to pass, err=%v errs=%v", err, qErrs)
	}

	relaxedQual := []byte(`{
  "maxGoFuncLines": 120,
  "maxWebComponentLines": 400,
  "maxWebFuncLines": 150,
  "maxPkgFiles": 12,
  "maxPkgLines": 3000,
  "goFuncLineAllowances": {"a.go::F": 125},
  "webComponentLineAllowances": {},
  "webFuncLineAllowances": {"a.ts::useX": 200, "b.ts::useNew": 180},
  "webAsUnknownAllowances": {},
  "pkgBudgetAllowances": {"backend/internal/x": {"files": 16, "lines": 3500}, "backend/internal/y": {"files": 13, "lines": 1000}}
}`)
	qErrs, err := quality.CompareQualityBaselineMonotonic(baseQual, relaxedQual)
	if err != nil {
		t.Fatalf("compareQualityBaselineMonotonic failed: %v", err)
	}
	qJoined := strings.Join(qErrs, "\n")
	for _, want := range []string{
		"禁止放宽 maxGoFuncLines (100 -> 120)",
		"禁止调大存量额度 (120 -> 125): a.go::F",
		"禁止新增存量豁免项: b.ts::useNew (180)",
		"禁止调大目录文件数额度 (15 -> 16): backend/internal/x",
		"禁止新增存量豁免目录: backend/internal/y",
	} {
		if !strings.Contains(qJoined, want) {
			t.Fatalf("expected quality monotonic violation %q, got:\n%s", want, qJoined)
		}
	}
}
