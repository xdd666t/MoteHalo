package arch

import (
	"mote/backend/internal/cli/cliutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

	errs := checkQualityRatchets(repoRoot)
	joined := strings.Join(errs, "\n")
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
