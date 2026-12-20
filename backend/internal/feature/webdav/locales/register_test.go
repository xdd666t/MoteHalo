package locales

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
)

func TestWebDAVLocalesParity(t *testing.T) {
	issues, err := i18n.AuditNamespaceJSON("webdav", zhCNJSON, enUSJSON)
	if err != nil {
		t.Fatalf("audit webdav locales: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("webdav locale parity issues: %+v", issues)
	}
}
