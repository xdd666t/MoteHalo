package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCLIReleaseLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("cliRelease", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit cliRelease locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("cliRelease locale parity issues found: %+v", issues)
	}
	if got := i18n.TF(i18n.LocaleEnUS, "cliRelease.changelog.emptyNotes"); got == "cliRelease.changelog.emptyNotes" {
		t.Fatalf("expected localized en-US string, got key")
	}
}
