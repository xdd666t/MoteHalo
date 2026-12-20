package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestGrokLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("grok", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit grok locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("grok locales parity issues: %+v", issues)
	}
}
