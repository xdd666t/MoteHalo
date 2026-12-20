package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCLIArchLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("cliArch", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit cliArch locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("cliArch locale parity issues found: %+v", issues)
	}
	if got := i18n.TF(i18n.LocaleEnUS, "cliArch.tasks.allPassed"); got == "cliArch.tasks.allPassed" {
		t.Fatalf("expected localized en-US string, got key")
	}
}
