package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestAntigravityLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("antigravity", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit antigravity locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("antigravity locale parity issues: %+v", issues)
	}
}
