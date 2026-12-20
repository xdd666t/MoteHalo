package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestZedLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("zed", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit zed locales failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("zed locales parity issues: %+v", issues)
	}
}
