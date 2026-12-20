package arch

import (
	"go/token"
	"strings"
	"testing"
)

func TestInspectGoFileHardcodedChinese(t *testing.T) {
	src := `package demo
// 这是中文注释，应被忽略
func f() string {
	// @i18n-ignore: protocol literal
	ok := "忽略"
	_ = ok
	return "未抽离提示"
}
`
	errs := inspectGoFileHardcodedChinese(token.NewFileSet(), "feature/demo/x.go", []byte(src))
	if len(errs) != 1 || !strings.Contains(errs[0], "未抽离提示") {
		t.Fatalf("expected exactly 1 violation for unextracted Chinese, got %v", errs)
	}
}

func TestInspectWebFileHardcodedChinese(t *testing.T) {
	src := `// 中文注释
export const Demo = () => {
  // @i18n-ignore: keyword alias
  const kw = "工具";
  const a = "你好世界";
  return <div>{kw}{a}<span>提交按钮</span></div>;
};
`
	errs := inspectWebFileHardcodedChinese("feature/demo/Demo.tsx", src)
	if len(errs) != 2 {
		t.Fatalf("expected 2 violations, got %d: %v", len(errs), errs)
	}
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "你好世界") || !strings.Contains(joined, "提交按钮") {
		t.Fatalf("unexpected violations: %v", errs)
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
