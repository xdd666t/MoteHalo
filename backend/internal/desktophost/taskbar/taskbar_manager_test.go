package taskbar

import (
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestTaskbarOverlayManagerHeadlessLifecycle(t *testing.T) {
	mgr := NewTaskbarOverlayManager(true)
	cfg := contract.DefaultTaskbarMonitorConfig()
	cfg.Enabled = true

	st, err := mgr.ApplyConfig(cfg)
	if err != nil {
		t.Fatalf("ApplyConfig failed: %v", err)
	}
	if !st.Visible {
		t.Fatalf("expected headless overlay visible when enabled, got %+v", st)
	}
	mgr.SelectPlatform("alpha")
	mgr.Close()
	if after := mgr.State(); after.Visible {
		t.Fatalf("expected overlay hidden after Close, got %+v", after)
	}
}
