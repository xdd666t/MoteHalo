//go:build windows

package systools

import (
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestContextMenuHKCUSandboxLifecycle(t *testing.T) {
	base := fmt.Sprintf(`Software\MoteHaloUnitTest_%d`, time.Now().UnixNano())
	fileKey := base + `\star\shell\MoteHaloFileUnlocker`
	dirKey := base + `\Directory\shell\MoteHaloFileUnlocker`
	defer func() {
		_ = uninstallContextMenuAt(registry.CURRENT_USER, fileKey, dirKey)
		_ = registry.DeleteKey(registry.CURRENT_USER, base+`\star\shell`)
		_ = registry.DeleteKey(registry.CURRENT_USER, base+`\star`)
		_ = registry.DeleteKey(registry.CURRENT_USER, base+`\Directory\shell`)
		_ = registry.DeleteKey(registry.CURRENT_USER, base+`\Directory`)
		_ = registry.DeleteKey(registry.CURRENT_USER, base)
	}()

	exeA := `C:\Tools\MoteHalo\MoteHalo.exe`
	exeB := `D:\Moved\MoteHalo\MoteHalo.exe`

	if err := installContextMenuAt(registry.CURRENT_USER, fileKey, dirKey, exeA); err != nil {
		t.Fatalf("installContextMenuAt failed: %v", err)
	}
	st := inspectContextMenuAt(registry.CURRENT_USER, fileKey, dirKey, exeA)
	if !st.Registered || !st.PathMatches {
		t.Fatalf("expected registered & matching path, got %+v", st)
	}

	stMoved := inspectContextMenuAt(registry.CURRENT_USER, fileKey, dirKey, exeB)
	if !stMoved.Registered || stMoved.PathMatches {
		t.Fatalf("expected registered but path mismatch after move, got %+v", stMoved)
	}

	if err := uninstallContextMenuAt(registry.CURRENT_USER, fileKey, dirKey); err != nil {
		t.Fatalf("uninstallContextMenuAt failed: %v", err)
	}
	stAfter := inspectContextMenuAt(registry.CURRENT_USER, fileKey, dirKey, exeA)
	if stAfter.Registered {
		t.Fatalf("expected unregistered after uninstall, got %+v", stAfter)
	}
}
