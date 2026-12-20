package arch

import (
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/cli/arch/quality"
)

func TestInspectGoFileHardcodedChineseAndRules(t *testing.T) {
	src := `package demo
// 这是中文注释，应被忽略
func f() string {
	// @i18n-ignore: protocol literal
	ok := "忽略"
	// @i18n-ignore
	bareIgnore := "缺少原因"
	sep := "；"
	_ = ok + bareIgnore + sep
	return "未抽离提示"
}
`
	errs := inspectGoFileHardcodedChinese(token.NewFileSet(), "feature/demo/x.go", []byte(src))
	if len(errs) != 3 {
		t.Fatalf("expected 3 violations (bare ignore, CJK punct, unextracted Han), got %d: %v", len(errs), errs)
	}
	joined := strings.Join(errs, "\n")
	for _, want := range []string{"缺少原因", "；", "未抽离提示"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected violation containing %q, got:\n%s", want, joined)
		}
	}
}

func TestWebASTBlocksMultilineJSXAndCJKPunctAndBareIgnore(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "web", "packages", "feature", "demo", "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tsx := `export const Demo = (a: string, b: string) => {
  // @i18n-ignore
  const bare = "没有原因";
  const wrapped = a + "（" + b + "）";
  const tpl = ` + "`ok\n${a}；${b}`" + `;
  // @i18n-ignore: legitimate protocol token
  const allowed = "协议字面量";
  return (
    <div>
      多行文本漏网检查
      {bare}{wrapped}{tpl}{allowed}
    </div>
  );
};
`
	if err := os.WriteFile(filepath.Join(srcDir, "Demo.tsx"), []byte(tsx), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := quality.ScanWebQuality(root, 400, 150, 4)
	if err != nil {
		t.Fatalf("ScanWebQuality failed: %v", err)
	}
	var texts []string
	for _, h := range rep.I18nHardcoded {
		texts = append(texts, h.Text)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"没有原因", "（", "；", "多行文本漏网检查"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected AST hit containing %q, got: %v", want, texts)
		}
	}
	if strings.Contains(joined, "协议字面量") {
		t.Fatalf("expected valid @i18n-ignore with reason to be exempt, got: %v", texts)
	}
}

func TestCheckLocalePairsAndParity(t *testing.T) {
	root := t.TempDir()
	goLoc := filepath.Join(root, "backend", "internal", "feature", "demo", "locales")
	if err := os.MkdirAll(goLoc, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(goLoc, "zh-CN.json"), []byte(`{"a":"你好 {name}","b":"测试"}`), 0o644)
	_ = os.WriteFile(filepath.Join(goLoc, "en-US.json"), []byte(`{"a":"Hello"}`), 0o644)

	webLoc := filepath.Join(root, "web", "packages", "feature", "demo", "src", "locales")
	if err := os.MkdirAll(webLoc, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(webLoc, "zh-CN.ts"), []byte("export default {};\n"), 0o644)

	goErrs := checkGoLocaleJSONParity(filepath.Join(root, "backend"))
	if len(goErrs) != 2 {
		t.Fatalf("expected 2 Go locale parity errors (missing b + placeholder mismatch), got %d: %v", len(goErrs), goErrs)
	}
	webErrs := checkWebLocalePairPresence(filepath.Join(root, "web", "packages"))
	if len(webErrs) != 1 || !strings.Contains(webErrs[0], "en-US.ts") {
		t.Fatalf("expected 1 missing Web en-US.ts error, got %v", webErrs)
	}
}

func TestValidateWebSpecifierBlocksDirectI18next(t *testing.T) {
	if errs := validateWebSpecifier("/repo/web/packages/feature/demo/src/a.ts", "/repo/web/packages/feature/demo", "feature/demo/src/a.ts", "feature", "demo", "i18next"); len(errs) == 0 {
		t.Fatal("expected direct i18next import outside core/i18n to be rejected")
	}
	if errs := validateWebSpecifier("/repo/web/packages/app/shell/src/a.tsx", "/repo/web/packages/app/shell", "app/shell/src/a.tsx", "app", "shell", "react-i18next"); len(errs) == 0 {
		t.Fatal("expected direct react-i18next import outside core/i18n to be rejected")
	}
	if errs := validateWebSpecifier("/repo/web/packages/core/i18n/src/runtime.ts", "/repo/web/packages/core/i18n", "core/i18n/src/runtime.ts", "core", "i18n", "i18next"); len(errs) != 0 {
		t.Fatalf("expected core/i18n to allow i18next, got %v", errs)
	}
}
