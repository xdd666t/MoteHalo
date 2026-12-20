package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestMiniMaxCodeLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("minimaxcode", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit minimaxcode locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("minimaxcode locales parity issues: %+v", issues)
	}
}
