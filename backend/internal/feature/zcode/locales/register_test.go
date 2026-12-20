package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestZCodeLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("zcode", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit zcode locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("zcode locales parity issues: %+v", issues)
	}
}
