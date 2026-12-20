package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestFreebiesLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("freebies", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit freebies locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("freebies locale parity issues: %+v", issues)
	}
}
