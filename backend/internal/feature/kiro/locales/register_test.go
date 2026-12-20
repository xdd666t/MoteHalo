package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestKiroLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("kiro", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit kiro locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("kiro locales parity issues: %+v", issues)
	}
}
