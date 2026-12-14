package quality

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mote/backend/internal/cli/arch/report"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func formatAll(viols []report.Violation) string {
	out := make([]string, 0, len(viols))
	for _, v := range viols {
		out = append(out, report.FormatHuman(v))
	}
	return strings.Join(out, "\n")
}

func TestNestingEscapesCyclesAndRemediationLoop(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, ".arch-quality-baseline.json"), `{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxWebFuncLines": 150,
  "maxGoNesting": 4,
  "maxWebNesting": 4,
  "maxPkgFiles": 12,
  "maxPkgLines": 3000,
  "goFuncLineAllowances": {},
  "goNestingAllowances": {
    "internal/demo/nest.go::LegacyNested": 5
  },
  "webComponentLineAllowances": {},
  "webFuncLineAllowances": {},
  "webNestingAllowances": {},
  "webAsUnknownAllowances": {},
  "pkgBudgetAllowances": {}
}`)

	// Go: LegacyNested=5 (allowed), TooDeep=5 (blocked), ElseIfChain=2 (allowed)
	writeFile(t, filepath.Join(repo, "backend", "internal", "demo", "nest.go"), `package demo

func LegacyNested(a, b, c, d, e bool) int {
	if a {
		if b {
			if c {
				if d {
					if e {
						return 1
					}
				}
			}
		}
	}
	return 0
}

func TooDeep(xs []int) int {
	for _, x := range xs {
		if x > 0 {
			switch x {
			case 1:
				for i := 0; i < x; i++ {
					if i == 0 {
						return i
					}
				}
			}
		}
	}
	return 0
}

func ElseIfChain(x int) int {
	if x == 1 {
		return 1
	} else if x == 2 {
		return 2
	} else if x == 3 {
		return 3
	} else if x == 4 {
		return 4
	} else if x == 5 {
		return 5
	} else {
		return 0
	}
}
`)

	// Web: runtime cycle a.ts <-> b.ts (blocked), type-only cycle ta.ts <-> tb.ts (allowed),
	// deep nesting (5 layers, blocked), as any (blocked), @ts-ignore (blocked)
	writeFile(t, filepath.Join(repo, "web", "packages", "feature", "demo-ui", "src", "a.ts"), `import { bVal } from "./b";
export const aVal = () => bVal + 1;
`)
	writeFile(t, filepath.Join(repo, "web", "packages", "feature", "demo-ui", "src", "b.ts"), `import { aVal } from "./a";
export const bVal = 1;
export const callA = () => aVal();
`)
	writeFile(t, filepath.Join(repo, "web", "packages", "feature", "demo-ui", "src", "ta.ts"), `import type { TB } from "./tb";
export interface TA { b?: TB }
export const ta = 1;
`)
	writeFile(t, filepath.Join(repo, "web", "packages", "feature", "demo-ui", "src", "tb.ts"), `import type { TA } from "./ta";
export interface TB { a?: TA }
export const tb = 2;
`)
	writeFile(t, filepath.Join(repo, "web", "packages", "feature", "demo-ui", "src", "bad.ts"), `// @ts-ignore suppress test
export function deepBad(x: number) {
  const v = x as any;
  if (v > 0) {
    for (let i = 0; i < v; i++) {
      try {
        if (i % 2 === 0) {
          if (i > 1) {
            return i;
          }
        }
      } catch {
        return -1;
      }
    }
  }
  return 0;
}
`)

	viols := CheckQualityRatchets(repo)
	joined := formatAll(viols)
	for _, want := range []string{
		"[go-nesting-depth]",
		"Go 控制流深嵌套棘轮阻断 (5层 > 4层): internal/demo/nest.go::TooDeep",
		"[web-nesting-depth]",
		"Web 控制流深嵌套棘轮阻断 (5层 > 4层): web/packages/feature/demo-ui/src/bad.ts::deepBad",
		"[web-no-as-any]",
		"Web 生产代码禁止 `as any` 类型逃逸",
		"[web-no-ts-suppress]",
		"Web 生产代码禁止 TypeScript 抑制注释 (@ts-ignore)",
		"[web-import-cycle]",
		"检测到 Web 文件级运行时循环依赖",
		"↳ 整改指引:",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected violation containing %q, got:\n%s", want, joined)
		}
	}
	for _, okSym := range []string{"LegacyNested", "ElseIfChain", "ta.ts", "tb.ts"} {
		if strings.Contains(joined, okSym) {
			t.Fatalf("allowed symbol/file %q should not trigger violation, got:\n%s", okSym, joined)
		}
	}
}

func TestTightenPkgBudgetNeverAddsNewExemption(t *testing.T) {
	existing := map[string]PkgBudget{
		"backend/internal/old": {Files: 15, Lines: 3500},
	}
	current := map[string]PkgBudget{
		"backend/internal/old": {Files: 14, Lines: 3200},
		"backend/internal/new": {Files: 13, Lines: 3100},
	}
	next := TightenPkgBudgetMap(existing, current)
	if _, leaked := next["backend/internal/new"]; leaked {
		t.Fatalf("TightenPkgBudgetMap must NOT add newly exceeded dir to allowances: %+v", next)
	}
	if got := next["backend/internal/old"]; got.Files != 14 || got.Lines != 3200 {
		t.Fatalf("expected old dir to tighten to 14/3200, got %+v", got)
	}
}

func TestMonotonicChecksCatchNestingRelaxation(t *testing.T) {
	base := []byte(`{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxGoNesting": 4,
  "maxWebNesting": 4,
  "goFuncLineAllowances": {},
  "goNestingAllowances": {"a.go::F": 5},
  "webComponentLineAllowances": {},
  "webNestingAllowances": {},
  "webAsUnknownAllowances": {}
}`)
	relaxed := []byte(`{
  "maxGoFuncLines": 100,
  "maxWebComponentLines": 400,
  "maxGoNesting": 5,
  "maxWebNesting": 5,
  "goFuncLineAllowances": {},
  "goNestingAllowances": {"a.go::F": 6, "b.go::G": 5},
  "webComponentLineAllowances": {},
  "webNestingAllowances": {"x.ts::H": 5},
  "webAsUnknownAllowances": {}
}`)
	errs, err := CompareQualityBaselineMonotonic(base, relaxed)
	if err != nil {
		t.Fatalf("CompareQualityBaselineMonotonic error: %v", err)
	}
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"禁止放宽 maxGoNesting (4 -> 5)",
		"禁止放宽 maxWebNesting (4 -> 5)",
		"禁止调大存量额度 (5 -> 6): a.go::F",
		"禁止新增存量豁免项: b.go::G (5)",
		"禁止新增存量豁免项: x.ts::H (5)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected monotonic violation %q, got:\n%s", want, joined)
		}
	}
}

func TestExpandedTestQualityCoversCoreAndDomain(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "backend", "internal", "core", "untested", "x.go"), "package untested\nfunc F() {}\n")
	writeFile(t, filepath.Join(repo, "web", "packages", "domain", "src", "x.ts"), "export const x = 1;\n")
	viols := CheckTestQualityGuardrails(repo)
	joined := formatAll(viols)
	for _, want := range []string{
		"core/untested 缺少 *_test.go",
		"domain 缺少 __tests__/*.test.tsx",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected expanded test guardrail violation %q, got:\n%s", want, joined)
		}
	}
}
