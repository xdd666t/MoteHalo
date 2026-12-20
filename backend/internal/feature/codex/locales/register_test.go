package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestCodexLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("codex", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("locale parity issues: %+v", issues)
	}
}
