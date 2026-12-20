package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCLILocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("cli", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit cli locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("cli locale parity issues found: %+v", issues)
	}
	if got := i18n.TF(i18n.LocaleEnUS, "cli.common.repoRootNotFound", "/tmp"); got == "cli.common.repoRootNotFound" {
		t.Fatalf("expected localized en-US string, got key")
	}
}
