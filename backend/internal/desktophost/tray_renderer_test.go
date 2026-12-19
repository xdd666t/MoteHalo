package desktophost

import (
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/core/contract"
)

func TestTrayRendererBuildsTooltipSubmenusAndRoutesActions(t *testing.T) {
	if got := BuildTrayTooltip(nil); got != "MoteHalo - 本地全能硬核工具箱" {
		t.Fatalf("unexpected default tooltip: %q", got)
	}

	contrib := &contract.TrayContribution{
		TooltipFragments: []string{"Codex 25%/60%", "AG 80%", "WB 1240分"},
		Items: []contract.TrayMenuItemSpec{
			{
				ID:    "tray_group_codex",
				Label: "Codex · cur@example.com",
				Submenu: []contract.TrayMenuItemSpec{
					{
						ID:       "tray_codex_rec_c2",
						Label:    "一键切到推荐号: full@example.com (100%/95%)",
						ActionID: "aihub:switch:codex:c2",
					},
					{Separator: true},
					{
						ID:       "tray_codex_c1",
						Label:    "cur@example.com",
						Checked:  true,
						ActionID: "aihub:switch:codex:c1",
					},
				},
			},
		},
	}

	tip := BuildTrayTooltip(contrib)
	if !strings.Contains(tip, "Codex 25%/60%") || !strings.Contains(tip, "AG 80%") || !strings.Contains(tip, "WB 1240分") {
		t.Fatalf("unexpected tray tooltip: %q", tip)
	}

	gotAction := make(chan string, 1)
	items := BuildTrayMenuItems(contrib, TrayCallbacks{
		OnFeatureAction: func(actionID string) {
			gotAction <- actionID
		},
	})

	foundRec := false
	for _, it := range items {
		if it.ID == "tray_group_codex" {
			for _, sub := range it.Submenu {
				if sub.ID == "tray_codex_rec_c2" && sub.Click != nil {
					foundRec = true
					sub.Click(sub, nil)
				}
			}
		}
	}
	if !foundRec {
		t.Fatal("expected rendered recommended submenu item")
	}
	select {
	case act := <-gotAction:
		if act != "aihub:switch:codex:c2" {
			t.Fatalf("unexpected routed actionID: %q", act)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnFeatureAction callback to fire")
	}
}
