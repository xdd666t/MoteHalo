package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestSettingsLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("settings", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit settings locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("settings locale parity issues: %+v", issues)
	}
}
