package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCursorLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("cursor", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit cursor locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("cursor locales parity issues: %+v", issues)
	}
}
