package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestT3CodeLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("t3code", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit t3code locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("t3code locales parity issues: %+v", issues)
	}
}
