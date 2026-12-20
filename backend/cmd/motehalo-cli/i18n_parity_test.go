package main

import (
	"testing"

	_ "motehalo/backend/internal/ai/spi/locales"
	_ "motehalo/backend/internal/cli/arch/locales"
	_ "motehalo/backend/internal/cli/cliutil/locales"
	_ "motehalo/backend/internal/cli/release/locales"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
	_ "motehalo/backend/internal/desktophost/locales"
	_ "motehalo/backend/internal/feature/antigravity/locales"
	_ "motehalo/backend/internal/feature/codebuddy/locales"
	_ "motehalo/backend/internal/feature/codex/locales"
	_ "motehalo/backend/internal/feature/copilot/locales"
	_ "motehalo/backend/internal/feature/cursor/locales"
	_ "motehalo/backend/internal/feature/freebies/locales"
	_ "motehalo/backend/internal/feature/grok/locales"
	_ "motehalo/backend/internal/feature/kiro/locales"
	_ "motehalo/backend/internal/feature/minimaxcode/locales"
	_ "motehalo/backend/internal/feature/qoder/locales"
	_ "motehalo/backend/internal/feature/settings/locales"
	_ "motehalo/backend/internal/feature/systools/locales"
	_ "motehalo/backend/internal/feature/t3code/locales"
	_ "motehalo/backend/internal/feature/trae/locales"
	_ "motehalo/backend/internal/feature/updater/locales"
	_ "motehalo/backend/internal/feature/webdav/locales"
	_ "motehalo/backend/internal/feature/windsurf/locales"
	_ "motehalo/backend/internal/feature/workbuddy/locales"
	_ "motehalo/backend/internal/feature/zcode/locales"
	_ "motehalo/backend/internal/feature/zed/locales"
)

func TestAllRegisteredLocalesParity(t *testing.T) {
	issues := i18n.AuditParity()
	if len(issues) > 0 {
		for _, issue := range issues {
			t.Errorf("i18n parity issue: %s", issue.String())
		}
		t.Fatalf("found %d Go i18n parity issue(s) across registered locales", len(issues))
	}
}
