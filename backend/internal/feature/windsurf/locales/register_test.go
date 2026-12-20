package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestWindsurfLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("windsurf", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit windsurf locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("windsurf locales parity issues: %+v", issues)
	}
}
