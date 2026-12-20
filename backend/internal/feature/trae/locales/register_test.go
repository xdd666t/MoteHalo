package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestTraeLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("trae", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit trae locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("trae locale parity issues: %+v", issues)
	}
}
