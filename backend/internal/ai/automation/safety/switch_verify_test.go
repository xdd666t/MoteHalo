package safety

import (
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestClientRunningMultiTargetAntigravityAndChannels(t *testing.T) {
	agStatus := spi.ClientStatus{
		Platform: "antigravity",
		Running:  true,
		Targets: []spi.ClientTargetStatus{
			{ID: "desktop", ActiveAccountID: "acc-b", Running: false},
			{ID: "ide", ActiveAccountID: "acc-b", Running: true},
			{ID: "cli", ActiveAccountID: "acc-b", Running: false},
		},
	}
	if !ClientRunning(agStatus, "acc-b") {
		t.Fatal("expected ClientRunning=true when secondary GUI target (ide) is running for shared account")
	}
	if !clientRunningForTarget(agStatus, "ide", "acc-b") {
		t.Fatal("expected ide target to be reported running")
	}
	if clientRunningForTarget(agStatus, "desktop", "acc-b") {
		t.Fatal("expected explicit desktop target to be reported not running")
	}

	agCliOnlyMatch := spi.ClientStatus{
		Platform: "antigravity",
		Running:  true,
		Targets: []spi.ClientTargetStatus{
			{ID: "desktop", ActiveAccountID: "acc-a", Running: true},
			{ID: "ide", ActiveAccountID: "acc-a", Running: false},
			{ID: "cli", ActiveAccountID: "acc-b", Running: false},
		},
	}
	if !ClientRunning(agCliOnlyMatch, "acc-b") {
		t.Fatal("expected CLI-only target match not to mask running desktop status")
	}

	traeStatus := spi.ClientStatus{
		Platform: "trae",
		Running:  true,
		Targets: []spi.ClientTargetStatus{
			{ID: "trae", ActiveAccountID: "acc-global", Running: true},
			{ID: "trae_cn", ActiveAccountID: "acc-cn", Running: false},
		},
	}
	if !ClientRunning(traeStatus, "acc-global") {
		t.Fatal("expected running trae global channel to report true")
	}
	if ClientRunning(traeStatus, "acc-cn") {
		t.Fatal("expected stopped trae_cn channel to report false")
	}
}
