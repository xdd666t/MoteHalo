//go:build windows

package legacyhandoff

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/desktophost/locales"
)

const (
	legacyRunKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	legacyApprovedKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	legacyAppID           = "io.github.xdd666t.mote"
	newAppID              = "io.github.xdd666t.motehalo"
	loginArg              = "--mygo-opened-at-login"
	legacyUnlockerFile    = `Software\Classes\*\shell\MoteFileUnlocker`
	legacyUnlockerDir     = `Software\Classes\Directory\shell\MoteFileUnlocker`
	newUnlockerFile       = `Software\Classes\*\shell\MoteHaloFileUnlocker`
	newUnlockerDir        = `Software\Classes\Directory\shell\MoteHaloFileUnlocker`
)

func prepareLegacyMoteExit(exeDir, legacyDataDir string, fromForwarder bool) {
	legacyExe := filepath.Join(exeDir, "Mote.exe")
	endpointFile := filepath.Join(legacyDataDir, "mote-ipc.endpoint.json")
	if !fromForwarder && !pathExists(legacyExe) && !pathExists(endpointFile) {
		return
	}
	pids := findSiblingLegacyMotePIDs(exeDir, readLegacyEndpointPID(legacyDataDir))
	if len(pids) == 0 {
		return
	}
	if fromForwarder {
		pids = waitForPIDsExit(pids, 2500*time.Millisecond)
	}
	for _, pid := range pids {
		terminatePID(pid)
	}
	if len(pids) > 0 {
		_ = waitForPIDsExit(pids, 3*time.Second)
		time.Sleep(120 * time.Millisecond)
	}
}

func findSiblingLegacyMotePIDs(exeDir string, endpointPID int) []uint32 {
	selfPID := uint32(os.Getpid())
	seen := make(map[uint32]bool)
	var out []uint32
	addIfMatch := func(pid uint32) {
		if pid == 0 || pid == selfPID || seen[pid] {
			return
		}
		imgPath := queryProcessImagePath(pid)
		if !matchesSiblingLegacyExeName(imgPath, exeDir, "Mote.exe", ".Mote.exe.old-") {
			return
		}
		seen[pid] = true
		out = append(out, pid)
	}
	if endpointPID > 0 {
		addIfMatch(uint32(endpointPID))
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		if name == "mote.exe" || strings.HasPrefix(name, ".mote.exe.old-") {
			addIfMatch(entry.ProcessID)
		}
	}
	return out
}

func queryProcessImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err = windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func waitForPIDsExit(pids []uint32, timeout time.Duration) []uint32 {
	deadline := time.Now().Add(timeout)
	remaining := append([]uint32(nil), pids...)
	for len(remaining) > 0 && time.Now().Before(deadline) {
		next := remaining[:0]
		for _, pid := range remaining {
			if isPIDAlive(pid) {
				next = append(next, pid)
			}
		}
		remaining = next
		if len(remaining) > 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return remaining
}

func isPIDAlive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	event, _ := windows.WaitForSingleObject(h, 0)
	return event == uint32(windows.WAIT_TIMEOUT)
}

func terminatePID(pid uint32) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_ = windows.TerminateProcess(h, 0)
}

func finalizeLegacyMoteCleanup(exeDir, newExe string) {
	legacyExe := filepath.Join(exeDir, "Mote.exe")
	legacyCLI := filepath.Join(exeDir, "mote-cli.exe")
	legacyICO := filepath.Join(exeDir, "Mote.ico")
	desktopLnk, startMenuLnk := resolveLegacyShortcutPaths()
	hasFiles := pathExists(legacyExe) || pathExists(legacyCLI) || pathExists(legacyICO)
	hasReg := hasLegacyAutoStartReg() || hasLegacyContextMenuReg()
	hasShortcuts := pathExists(desktopLnk) || pathExists(startMenuLnk)
	if !hasFiles && !hasReg && !hasShortcuts {
		return
	}

	migrateLegacyAutoStartRegistry(newExe)
	migrateLegacyContextMenuRegistry(newExe)
	_ = os.Remove(legacyCLI)
	_ = os.Remove(legacyICO)

	if pathExists(legacyExe) || hasShortcuts {
		referenced := migrateShortcutsAndCheckLegacyRef(exeDir, legacyExe, newExe, migrateWindowsShortcutsPS)
		if !referenced {
			removeFileWithRetry(legacyExe, 10)
		}
	}
}

func hasLegacyAutoStartReg() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, legacyRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(legacyAppID)
	return err == nil && strings.TrimSpace(val) != ""
}

func migrateLegacyAutoStartRegistry(newExe string) {
	if !hasLegacyAutoStartReg() {
		return
	}
	disabled := isLegacyStartupDisabled()
	if !disabled {
		if k, _, err := registry.CreateKey(registry.CURRENT_USER, legacyRunKeyPath, registry.SET_VALUE|registry.QUERY_VALUE); err == nil {
			_ = k.SetStringValue(newAppID, `"`+newExe+`" `+loginArg)
			_ = k.DeleteValue(legacyAppID)
			_ = k.Close()
		}
	} else if k, err := registry.OpenKey(registry.CURRENT_USER, legacyRunKeyPath, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(legacyAppID)
		_ = k.Close()
	}
	if ak, err := registry.OpenKey(registry.CURRENT_USER, legacyApprovedKeyPath, registry.SET_VALUE); err == nil {
		_ = ak.DeleteValue(legacyAppID)
		_ = ak.Close()
	}
}

func isLegacyStartupDisabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, legacyApprovedKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	raw, _, err := k.GetBinaryValue(legacyAppID)
	return err == nil && len(raw) > 0 && raw[0]&1 == 1
}

func hasLegacyContextMenuReg() bool {
	for _, keyPath := range []string{legacyUnlockerFile, legacyUnlockerDir} {
		k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
		if err == nil {
			_ = k.Close()
			return true
		}
	}
	return false
}

func migrateLegacyContextMenuRegistry(newExe string) {
	if !hasLegacyContextMenuReg() {
		return
	}
	label := i18n.T("desktophost.legacyHandoff.unlockerMenuLabel")
	for _, oldKey := range []string{legacyUnlockerFile, legacyUnlockerDir} {
		_ = registry.DeleteKey(registry.CURRENT_USER, oldKey+`\command`)
		_ = registry.DeleteKey(registry.CURRENT_USER, oldKey)
	}
	for _, targetKey := range []string{newUnlockerFile, newUnlockerDir} {
		if k, _, err := registry.CreateKey(registry.CURRENT_USER, targetKey, registry.SET_VALUE); err == nil {
			_ = k.SetStringValue("", label)
			_ = k.SetStringValue("Icon", `"`+newExe+`",0`)
			_ = k.Close()
		}
		if ck, _, err := registry.CreateKey(registry.CURRENT_USER, targetKey+`\command`, registry.SET_VALUE); err == nil {
			_ = ck.SetStringValue("", `"`+newExe+`" --unlocker-target="%1"`)
			_ = ck.Close()
		}
	}
}

func resolveLegacyShortcutPaths() (desktopLnk, startMenuLnk string) {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		desktopLnk = filepath.Join(home, "Desktop", "Mote.lnk")
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		startMenuLnk = filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Mote.lnk")
	}
	return desktopLnk, startMenuLnk
}

func migrateShortcutsAndCheckLegacyRef(
	exeDir, legacyExe, newExe string,
	migrator func(exeDir, legacyExe, newExe string) (referenced bool, err error),
) bool {
	if migrator == nil {
		return true
	}
	referenced, err := migrator(exeDir, legacyExe, newExe)
	if err != nil {
		// Fail-safe: keep legacy forwarder if we could not inspect taskbar/desktop shortcuts.
		return true
	}
	return referenced
}

func migrateWindowsShortcutsPS(exeDir, legacyExe, newExe string) (bool, error) {
	home, _ := os.UserHomeDir()
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	desktopDir := ""
	if home != "" {
		desktopDir = filepath.Join(home, "Desktop")
	}
	menuDir := ""
	taskbarDir := ""
	if appData != "" {
		menuDir = filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
		taskbarDir = filepath.Join(appData, "Microsoft", "Internet Explorer", "Quick Launch", "User Pinned", "TaskBar")
	}
	icoPath := filepath.Join(exeDir, "MoteHalo.ico")
	iconLoc := newExe + ",0"
	if pathExists(icoPath) {
		iconLoc = icoPath + ",0"
	}
	const psScript = `
$ErrorActionPreference = 'SilentlyContinue'
$sh = New-Object -ComObject WScript.Shell
$exeDir = $env:MH_EXE_DIR
$legacyExe = $env:MH_LEGACY_EXE
$newExe = $env:MH_NEW_EXE
$iconLoc = $env:MH_ICON_LOC

foreach ($dir in @($env:MH_DESKTOP_DIR, $env:MH_MENU_DIR)) {
  if ([string]::IsNullOrWhiteSpace($dir) -or -not (Test-Path -LiteralPath $dir)) { continue }
  $oldLnk = Join-Path $dir 'Mote.lnk'
  if (-not (Test-Path -LiteralPath $oldLnk)) { continue }
  $sc = $sh.CreateShortcut($oldLnk)
  if ([string]::Equals($sc.TargetPath, $legacyExe, [System.StringComparison]::OrdinalIgnoreCase)) {
    $newLnk = Join-Path $dir 'MoteHalo.lnk'
    if (-not (Test-Path -LiteralPath $newLnk)) {
      $ns = $sh.CreateShortcut($newLnk)
      $ns.TargetPath = $newExe
      $ns.WorkingDirectory = $exeDir
      $ns.IconLocation = $iconLoc
      $ns.Save()
    }
    Remove-Item -LiteralPath $oldLnk -Force
  }
}

$referenced = $false
foreach ($dir in @($env:MH_DESKTOP_DIR, $env:MH_MENU_DIR, $env:MH_TASKBAR_DIR)) {
  if ([string]::IsNullOrWhiteSpace($dir) -or -not (Test-Path -LiteralPath $dir)) { continue }
  foreach ($f in Get-ChildItem -LiteralPath $dir -Filter '*.lnk' -File) {
    $sc = $sh.CreateShortcut($f.FullName)
    if ([string]::Equals($sc.TargetPath, $legacyExe, [System.StringComparison]::OrdinalIgnoreCase)) {
      $referenced = $true
      break
    }
  }
  if ($referenced) { break }
}
if ($referenced) { Write-Output 'REFERENCED' } else { Write-Output 'UNREFERENCED' }
`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(),
		"MH_EXE_DIR="+exeDir,
		"MH_LEGACY_EXE="+legacyExe,
		"MH_NEW_EXE="+newExe,
		"MH_ICON_LOC="+iconLoc,
		"MH_DESKTOP_DIR="+desktopDir,
		"MH_MENU_DIR="+menuDir,
		"MH_TASKBAR_DIR="+taskbarDir,
	)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return true, err
	}
	return strings.Contains(stdout.String(), "REFERENCED"), nil
}

func pathExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func removeFileWithRetry(path string, attempts int) {
	for i := 0; i < attempts; i++ {
		if err := os.Remove(path); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
