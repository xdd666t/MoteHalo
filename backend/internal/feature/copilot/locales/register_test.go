package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCopilotLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("copilot", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit copilot locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("copilot locales parity issues: %+v", issues)
	}
}
