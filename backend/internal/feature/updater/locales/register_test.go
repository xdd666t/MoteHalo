package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestUpdaterLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("updater", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit updater locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("updater locale parity issues: %+v", issues)
	}
}
