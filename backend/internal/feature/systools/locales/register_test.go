package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestSysToolsLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("systools", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit systools locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("systools locale parity issues: %+v", issues)
	}
}
