//go:build windows

package desktophost

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestBringWindowToFrontAppliesTopmostAndRestoresMinimized(t *testing.T) {
	user32Test := syscall.NewLazyDLL("user32.dll")
	procCreateWindowExW := user32Test.NewProc("CreateWindowExW")
	procDestroyWindow := user32Test.NewProc("DestroyWindow")
	procGetWindowLongPtrW := user32Test.NewProc("GetWindowLongPtrW")
	procIsWindowVisible := user32Test.NewProc("IsWindowVisible")

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, err := syscall.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	title, err := syscall.UTF16PtrFromString("MoteHaloTopmostVerifyWindow")
	if err != nil {
		t.Fatal(err)
	}

	const (
		wsPopup     = 0x80000000
		swMinimize  = 6
		gwlExStyle  = ^uintptr(19) // -20
		wsExTopmost = 0x00000008
	)

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, 120, 80,
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", createErr)
	}
	defer func() {
		_, _, _ = procDestroyWindow.Call(hwnd)
	}()

	exBefore, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if exBefore&wsExTopmost != 0 {
		t.Fatalf("expected fresh test window to start without WS_EX_TOPMOST, got 0x%x", exBefore)
	}

	bringWindowToFront(hwnd, true)

	exAfter, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if exAfter&wsExTopmost == 0 {
		t.Fatalf("expected bringWindowToFront to set WS_EX_TOPMOST, got exStyle=0x%x", exAfter)
	}
	if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
		t.Fatalf("expected window to be visible after bringWindowToFront")
	}

	// 最小化后再次唤起，应自动恢复并继续保持 WS_EX_TOPMOST。
	_, _, _ = procFgShowWindow.Call(hwnd, swMinimize)
	bringWindowToFront(hwnd, true)

	if iconic, _, _ := procFgIsIconic.Call(hwnd); iconic != 0 {
		t.Fatalf("expected minimized window to be restored by bringWindowToFront")
	}
	exAfterRestore, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if exAfterRestore&wsExTopmost == 0 {
		t.Fatalf("expected WS_EX_TOPMOST preserved after restore, got exStyle=0x%x", exAfterRestore)
	}
}
