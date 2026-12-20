package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCoreLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("core", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit core locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("core locale parity issues found: %+v", issues)
	}
	if got := i18n.TF(i18n.LocaleZhCN, "core.contract.invalidParams"); got == "core.contract.invalidParams" || got == "" {
		t.Fatalf("expected localized zh-CN string, got %q", got)
	}
	if got := i18n.TF(i18n.LocaleEnUS, "core.contract.invalidParams"); got == "core.contract.invalidParams" || got == "" {
		t.Fatalf("expected localized en-US string, got %q", got)
	}
}
