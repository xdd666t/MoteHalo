//go:build windows

package updater

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"motehalo/backend/internal/core/i18n"
)

const (
	winErrAccessDenied      syscall.Errno = 5
	winErrSharingViolation  syscall.Errno = 32
	winSeeMaskNoCloseProc   uint32        = 0x00000040
	winSWHide               int32         = 0
	winLogonWithProfile     uint32        = 0x00000001
	winTokenDuplicate       uint32        = 0x0002
	winTokenQuery           uint32        = 0x0008
	winTokenAssignPrimary   uint32        = 0x0001
	winTokenAdjustDefault   uint32        = 0x0080
	winTokenAdjustSessionID uint32        = 0x0100
)

var (
	shell32DLL                 = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW        = shell32DLL.NewProc("ShellExecuteExW")
	user32DLL                  = windows.NewLazySystemDLL("user32.dll")
	procGetShellWindow         = user32DLL.NewProc("GetShellWindow")
	procGetWindowThreadProcID  = user32DLL.NewProc("GetWindowThreadProcessId")
	advapi32DLL                = windows.NewLazySystemDLL("advapi32.dll")
	procCreateProcessWithToken = advapi32DLL.NewProc("CreateProcessWithTokenW")
)

type winShellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HkeyClass    uintptr
	DwHotKey     uint32
	HIcon        uintptr
	HProcess     windows.Handle
}

func isWindowsLockOrPermErrno(err error) bool {
	return errors.Is(err, winErrAccessDenied) || errors.Is(err, winErrSharingViolation)
}

func isCurrentProcessElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func waitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	ms := uint32(timeout / time.Millisecond)
	if ms == 0 {
		ms = windows.INFINITE
	}
	_, _ = windows.WaitForSingleObject(h, ms)
}

func clearReadOnlyRecursive(root string) error {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return clearReadOnlySingle(root)
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		_ = clearReadOnlySingle(p)
		return nil
	})
}

func clearReadOnlySingle(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_READONLY == 0 {
		return nil
	}
	return windows.SetFileAttributes(p, attrs&^windows.FILE_ATTRIBUTE_READONLY)
}

func needsElevationForTarget(targetDir, exePath string) bool {
	if isCurrentProcessElevated() {
		return false
	}
	if !canWriteTargetDir(targetDir) {
		return true
	}
	return isExeDeleteAccessDenied(exePath)
}

func canWriteTargetDir(targetDir string) bool {
	probe, err := os.CreateTemp(targetDir, ".motehalo-perm-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	if err := os.Remove(name); err != nil {
		return false
	}
	return true
}

func isExeDeleteAccessDenied(exePath string) bool {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(trimmed)
	if err != nil {
		return false
	}
	h, openErr := windows.CreateFile(
		ptr,
		windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if openErr == nil {
		_ = windows.CloseHandle(h)
		return false
	}
	return errors.Is(openErr, windows.ERROR_ACCESS_DENIED)
}

func launchStagedHelper(helperExe, jobPath string, elevated bool) error {
	if !elevated {
		cmd := exec.Command(helperExe, "--apply-staged-update", jobPath)
		cmd.Dir = filepath.Dir(helperExe)
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf(i18n.T("desktop_updater.staged.launchHelperFailed"), err)
		}
		_ = cmd.Process.Release()
		return nil
	}

	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(helperExe)
	if err != nil {
		return err
	}
	params, err := syscall.UTF16PtrFromString(fmt.Sprintf(`--apply-staged-update "%s"`, jobPath))
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(filepath.Dir(helperExe))
	if err != nil {
		return err
	}
	sei := winShellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(winShellExecuteInfoW{})),
		FMask:        winSeeMaskNoCloseProc,
		LpVerb:       verb,
		LpFile:       filePtr,
		LpParameters: params,
		LpDirectory:  dirPtr,
		NShow:        winSWHide,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return errors.New(i18n.T("desktop_updater.staged.uacCancelled"))
		}
		return fmt.Errorf(i18n.T("desktop_updater.staged.uacFailed"), callErr)
	}
	if sei.HProcess != 0 {
		_ = windows.CloseHandle(sei.HProcess)
	}
	return nil
}

func launchRelaunchExe(exePath string, args []string, workDir string, dropElevation bool) error {
	if dropElevation && isCurrentProcessElevated() {
		if err := launchAsDesktopUser(exePath, args, workDir); err == nil {
			return nil
		}
	}
	cmd := exec.Command(exePath, args...)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func launchAsDesktopUser(exePath string, args []string, workDir string) error {
	hwnd, _, _ := procGetShellWindow.Call()
	if hwnd == 0 {
		return errors.New("no desktop shell window")
	}
	var shellPID uint32
	_, _, _ = procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&shellPID)))
	if shellPID == 0 {
		return errors.New("no explorer pid")
	}

	shellProc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, shellPID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(shellProc)

	var shellToken windows.Token
	if err := windows.OpenProcessToken(shellProc, winTokenDuplicate, &shellToken); err != nil {
		return err
	}
	defer shellToken.Close()

	var primaryToken windows.Token
	access := winTokenQuery | winTokenAssignPrimary | winTokenDuplicate | winTokenAdjustDefault | winTokenAdjustSessionID
	if err := windows.DuplicateTokenEx(shellToken, access, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primaryToken); err != nil {
		return err
	}
	defer primaryToken.Close()

	return startProcessWithToken(primaryToken, exePath, args, workDir)
}

func startProcessWithToken(token windows.Token, exePath string, args []string, workDir string) error {
	appPtr, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	cmdLineStr := buildWindowsCommandLine(exePath, args)
	cmdLineUTF16, err := syscall.UTF16FromString(cmdLineStr)
	if err != nil {
		return err
	}
	var dirPtr *uint16
	if strings.TrimSpace(workDir) != "" {
		dirPtr, err = syscall.UTF16PtrFromString(workDir)
		if err != nil {
			return err
		}
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation

	ok, _, callErr := procCreateProcessWithToken.Call(
		uintptr(token),
		uintptr(winLogonWithProfile),
		uintptr(unsafe.Pointer(appPtr)),
		uintptr(unsafe.Pointer(&cmdLineUTF16[0])),
		uintptr(windows.CREATE_NEW_PROCESS_GROUP),
		0,
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	if ok == 0 {
		return callErr
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return nil
}

func buildWindowsCommandLine(exePath string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, syscall.EscapeArg(exePath))
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return strings.Join(parts, " ")
}
