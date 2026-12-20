package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestWorkBuddyLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("workbuddy", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit workbuddy locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("workbuddy locale parity issues: %+v", issues)
	}
}
