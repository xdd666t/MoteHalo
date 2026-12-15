//go:build windows

package filedialog

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsFileOrFolderDialogCOMPrepareAndCleanup(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOle1DDE)
		if !comFailed(hr) {
			defer procCoUninitialize.Call()
		}

		pd, err := prepareFileOrFolderDialog("测试文件或文件夹选择", t.TempDir())
		if err != nil {
			done <- err
			return
		}
		defer pd.close()

		// 验证 QueryInterface 可同时路由 IFileDialogEvents 与 IFileDialogControlEvents
		var ctrlPtr uintptr
		if qiHR := sinkQueryInterface(
			pd.sess.eventsObjAddr,
			uintptr(unsafe.Pointer(&iidIFileDialogControlEvts)),
			uintptr(unsafe.Pointer(&ctrlPtr)),
		); comFailed(qiHR) || ctrlPtr != pd.sess.ctrlObjAddr {
			done <- windows.Errno(qiHR)
			return
		}
		sinkRelease(ctrlPtr)

		// 验证在未调用 Show 时触发非目标按钮 ID 不会崩溃或误选
		if hrBtn := sinkOnButtonClicked(pd.sess.ctrlObjAddr, 0, 9999); comFailed(hrBtn) {
			done <- windows.Errno(hrBtn)
			return
		}
		done <- nil
	}()
	if err := <-done; err != nil {
		t.Fatalf("Windows COM FileOpenDialog prepare failed: %v", err)
	}
}
