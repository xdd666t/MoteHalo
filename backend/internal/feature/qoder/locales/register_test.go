package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestQoderLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("qoder", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit qoder locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("qoder locale parity issues: %+v", issues)
	}
}
