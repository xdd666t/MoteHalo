//go:build windows

package appdiscover

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const winDiscoveryCacheTTL = 10 * time.Second

type winDiscoveryIndex struct {
	builtAt     time.Time
	uninstallBy map[string][]string // lower exe basename -> candidate exe paths
	installDirs []uninstallDirEntry
	shortcutBy  map[string][]string // lower exe basename -> .lnk resolved exe paths
	muiCacheBy  map[string][]string // lower exe basename -> MuiCache historical exe paths
	fixedDrives []string
}

type uninstallDirEntry struct {
	dir         string
	displayName string
}

var (
	winIdxMu sync.Mutex
	winIdx   *winDiscoveryIndex
)

func invalidateCachePlatform() {
	winIdxMu.Lock()
	winIdx = nil
	winIdxMu.Unlock()
}

func findInstalledPlatform(homeDir string, isolated bool, q Query) string {
	if isolated || len(q.ExeNames) == 0 {
		return ""
	}
	// 1. 精确注册表查询：App Paths / URL Protocol / Classes\Applications
	if hit := findViaDirectRegistry(q); hit != "" {
		return hit
	}
	// 2. 索引化多源发现（10s TTL 缓存，跨平台复用免重复扫注册表/快捷方式）：
	//    Uninstall 注册表 -> 桌面/开始菜单/任务栏 .lnk -> MuiCache 历史运行记录
	idx := getWinDiscoveryIndex(homeDir)
	if hit := findInIndexMap(idx.uninstallBy, q); hit != "" {
		return hit
	}
	if hit := findInUninstallDirs(idx.installDirs, q); hit != "" {
		return hit
	}
	if hit := findInIndexMap(idx.shortcutBy, q); hit != "" {
		return hit
	}
	if hit := findInIndexMap(idx.muiCacheBy, q); hit != "" {
		return hit
	}
	// 3. PATH 环境变量及 bin / resources\app\bin 父目录反推
	pathEntries := filepath.SplitList(os.Getenv("PATH"))
	if hit := FindInPathEntries(pathEntries, q.ExeNames, q.CLIBinNames, func(cand string) bool {
		return matchesQuery(cand, q)
	}); hit != "" {
		return hit
	}
	// 4. ProgramFiles、用户已有软件父目录（如 D:\MySoftware\AI）与本机固定磁盘常见目录 O(1) 定向检查
	return findInCommonWindowsRoots(idx.fixedDrives, idx.installDirs, q)
}

func getWinDiscoveryIndex(homeDir string) *winDiscoveryIndex {
	winIdxMu.Lock()
	defer winIdxMu.Unlock()
	if winIdx != nil && time.Since(winIdx.builtAt) < winDiscoveryCacheTTL {
		return winIdx
	}
	idx := &winDiscoveryIndex{
		builtAt:     time.Now(),
		uninstallBy: make(map[string][]string),
		shortcutBy:  make(map[string][]string),
		muiCacheBy:  make(map[string][]string),
		fixedDrives: listFixedWindowsDrives(),
	}
	populateUninstallIndex(idx)
	populateShortcutIndex(idx, homeDir)
	populateMuiCacheIndex(idx)
	winIdx = idx
	return idx
}

func findViaDirectRegistry(q Query) string {
	roots := []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE}
	for _, exe := range q.ExeNames {
		name := strings.TrimSpace(exe)
		if name == "" {
			continue
		}
		for _, root := range roots {
			if hit := queryAppPathKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+name, name, q); hit != "" {
				return hit
			}
			if hit := queryCommandKey(root, `Software\Classes\Applications\`+name+`\shell\open\command`, q); hit != "" {
				return hit
			}
		}
	}
	for _, scheme := range q.URLSchemes {
		sc := strings.TrimSpace(scheme)
		if sc == "" {
			continue
		}
		for _, root := range roots {
			if hit := queryCommandKey(root, `Software\Classes\`+sc+`\shell\open\command`, q); hit != "" {
				return hit
			}
		}
	}
	return ""
}

func queryAppPathKey(root registry.Key, subKey, exeName string, q Query) string {
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	if val, _, err := k.GetStringValue(""); err == nil {
		cand := ExtractCommandExecutable(expandWinEnvVars(val))
		if matchesExeAndQuery(cand, q) {
			return cand
		}
	}
	if dir, _, err := k.GetStringValue("Path"); err == nil && strings.TrimSpace(dir) != "" {
		cand := filepath.Join(strings.TrimSpace(expandWinEnvVars(dir)), exeName)
		if matchesQuery(cand, q) {
			return cand
		}
	}
	return ""
}

func queryCommandKey(root registry.Key, subKey string, q Query) string {
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue("")
	if err != nil {
		return ""
	}
	cand := ExtractCommandExecutable(expandWinEnvVars(val))
	if matchesExeAndQuery(cand, q) {
		return cand
	}
	return ""
}

func matchesExeAndQuery(cand string, q Query) bool {
	if cand == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(cand))
	matchedName := false
	for _, exe := range q.ExeNames {
		if strings.EqualFold(base, strings.TrimSpace(exe)) {
			matchedName = true
			break
		}
	}
	if !matchedName {
		return false
	}
	return matchesQuery(cand, q)
}

func populateUninstallIndex(idx *winDiscoveryIndex) {
	type regLoc struct {
		root registry.Key
		path string
	}
	locs := []regLoc{
		{registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	seenDir := make(map[string]struct{})
	for _, loc := range locs {
		scanUninstallHive(idx, loc.root, loc.path, seenDir)
	}
}

func scanUninstallHive(idx *winDiscoveryIndex, root registry.Key, path string, seenDir map[string]struct{}) {
	parent, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer parent.Close()
	names, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		return
	}
	for _, name := range names {
		sub, sErr := registry.OpenKey(parent, name, registry.QUERY_VALUE)
		if sErr != nil {
			continue
		}
		recordUninstallEntry(idx, sub, seenDir)
		_ = sub.Close()
	}
}

func recordUninstallEntry(idx *winDiscoveryIndex, sub registry.Key, seenDir map[string]struct{}) {
	displayName, _, _ := sub.GetStringValue("DisplayName")
	if icon, _, err := sub.GetStringValue("DisplayIcon"); err == nil && icon != "" {
		exe := ExtractCommandExecutable(expandWinEnvVars(icon))
		if strings.EqualFold(filepath.Ext(exe), ".exe") {
			appendUniqueByBase(idx.uninstallBy, exe)
			addInstallDir(idx, filepath.Dir(exe), displayName, seenDir)
		}
	}
	if loc, _, err := sub.GetStringValue("InstallLocation"); err == nil && strings.TrimSpace(loc) != "" {
		addInstallDir(idx, strings.Trim(expandWinEnvVars(loc), `"`), displayName, seenDir)
	}
	for _, valName := range []string{"UninstallString", "QuietUninstallString"} {
		raw, _, err := sub.GetStringValue(valName)
		if err != nil || raw == "" {
			continue
		}
		unins := ExtractCommandExecutable(expandWinEnvVars(raw))
		if strings.EqualFold(filepath.Ext(unins), ".exe") {
			addInstallDir(idx, filepath.Dir(unins), displayName, seenDir)
		}
	}
}

func addInstallDir(idx *winDiscoveryIndex, dir, displayName string, seenDir map[string]struct{}) {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" || clean == "." || len(clean) <= 3 {
		return
	}
	key := strings.ToLower(clean)
	if _, dup := seenDir[key]; dup {
		return
	}
	seenDir[key] = struct{}{}
	idx.installDirs = append(idx.installDirs, uninstallDirEntry{
		dir:         clean,
		displayName: strings.ToLower(strings.TrimSpace(displayName)),
	})
}

func populateShortcutIndex(idx *winDiscoveryIndex, homeDir string) {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	progData := strings.TrimSpace(os.Getenv("ProgramData"))
	pubDir := strings.TrimSpace(os.Getenv("PUBLIC"))
	if strings.TrimSpace(homeDir) == "" {
		homeDir = strings.TrimSpace(os.Getenv("USERPROFILE"))
	}
	type scanDir struct {
		path      string
		recursive bool
	}
	var dirs []scanDir
	if appData != "" {
		dirs = append(dirs,
			scanDir{filepath.Join(appData, "Microsoft", "Internet Explorer", "Quick Launch", "User Pinned", "TaskBar"), false},
			scanDir{filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"), true},
		)
	}
	if progData != "" {
		dirs = append(dirs, scanDir{filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs"), true})
	}
	if homeDir != "" {
		dirs = append(dirs,
			scanDir{filepath.Join(homeDir, "Desktop"), false},
			scanDir{filepath.Join(homeDir, "OneDrive", "Desktop"), false},
		)
	}
	if pubDir != "" {
		dirs = append(dirs, scanDir{filepath.Join(pubDir, "Desktop"), false})
	}
	for _, d := range dirs {
		collectShortcutsIntoIndex(idx.shortcutBy, d.path, d.recursive)
	}
}

func collectShortcutsIntoIndex(dst map[string][]string, root string, recursive bool) {
	if root == "" {
		return
	}
	if !recursive {
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
				continue
			}
			if target := ParseShortcutTarget(filepath.Join(root, e.Name())); strings.EqualFold(filepath.Ext(target), ".exe") {
				appendUniqueByBase(dst, target)
			}
		}
		return
	}
	rootDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Count(filepath.Clean(p), string(os.PathSeparator))-rootDepth > 4 {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".lnk") {
			return nil
		}
		if target := ParseShortcutTarget(p); strings.EqualFold(filepath.Ext(target), ".exe") {
			appendUniqueByBase(dst, target)
		}
		return nil
	})
}

func populateMuiCacheIndex(idx *winDiscoveryIndex) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return
	}
	for _, rawName := range names {
		exe := extractMuiCacheExePath(rawName)
		if exe != "" {
			appendUniqueByBase(idx.muiCacheBy, exe)
		}
	}
}

func extractMuiCacheExePath(valName string) string {
	s := strings.TrimSpace(valName)
	for _, suffix := range []string{".FriendlyAppName", ".ApplicationCompany"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	if !strings.EqualFold(filepath.Ext(s), ".exe") || !filepath.IsAbs(s) {
		return ""
	}
	return filepath.Clean(s)
}

func appendUniqueByBase(dst map[string][]string, exePath string) {
	clean := filepath.Clean(strings.TrimSpace(exePath))
	if clean == "" || !filepath.IsAbs(clean) {
		return
	}
	base := strings.ToLower(filepath.Base(clean))
	for _, existing := range dst[base] {
		if strings.EqualFold(existing, clean) {
			return
		}
	}
	dst[base] = append(dst[base], clean)
}

func findInIndexMap(m map[string][]string, q Query) string {
	for _, exe := range q.ExeNames {
		base := strings.ToLower(strings.TrimSpace(exe))
		if base == "" {
			continue
		}
		for _, cand := range m[base] {
			if matchesQuery(cand, q) {
				return cand
			}
		}
	}
	return ""
}

func findInUninstallDirs(dirs []uninstallDirEntry, q Query) string {
	if len(dirs) == 0 {
		return ""
	}
	// 先优先检查 DisplayName 命中的目录，避免无关目录无谓 Stat
	hints := make([]string, 0, len(q.DisplayNames)+len(q.FolderNames))
	for _, s := range q.DisplayNames {
		if low := strings.ToLower(strings.TrimSpace(s)); low != "" {
			hints = append(hints, low)
		}
	}
	for _, s := range q.FolderNames {
		if low := strings.ToLower(strings.TrimSpace(s)); low != "" {
			hints = append(hints, low)
		}
	}
	for _, entry := range dirs {
		if !dirEntryMatchesHints(entry, hints) {
			continue
		}
		if hit := probeExesInDir(entry.dir, q); hit != "" {
			return hit
		}
	}
	return ""
}

func dirEntryMatchesHints(entry uninstallDirEntry, hints []string) bool {
	if len(hints) == 0 {
		return true
	}
	lowDir := strings.ToLower(entry.dir)
	for _, h := range hints {
		if strings.Contains(entry.displayName, h) || strings.Contains(lowDir, h) {
			return true
		}
	}
	return false
}

func probeExesInDir(dir string, q Query) string {
	for _, exe := range q.ExeNames {
		name := strings.TrimSpace(exe)
		if name == "" {
			continue
		}
		cand := filepath.Join(dir, name)
		if matchesQuery(cand, q) {
			return cand
		}
	}
	return ""
}

func findInCommonWindowsRoots(fixedDrives []string, installDirs []uninstallDirEntry, q Query) string {
	if len(q.FolderNames) == 0 {
		return ""
	}
	seen := make(map[string]struct{})
	var roots []string
	addRoot := func(r string) {
		clean := filepath.Clean(strings.TrimSpace(r))
		if clean == "" || clean == "." {
			return
		}
		key := strings.ToLower(clean)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, clean)
	}
	for _, envKey := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)"} {
		if pf := os.Getenv(envKey); pf != "" {
			addRoot(pf)
		}
	}
	sysTemp := strings.ToLower(filepath.Clean(os.TempDir()))
	for _, entry := range installDirs {
		parent := filepath.Clean(filepath.Dir(entry.dir))
		low := strings.ToLower(parent)
		if len(parent) <= 3 || strings.Contains(low, `\windows\`) || low == sysTemp {
			continue
		}
		addRoot(parent)
	}
	subRoots := []string{
		"", "Program Files", "Program Files (x86)",
		"Programs", "Software", "Soft", "Apps", "App", "Tools", "IDE", "Dev", "Develop",
	}
	for _, drive := range fixedDrives {
		for _, sub := range subRoots {
			if sub == "" {
				addRoot(drive)
			} else {
				addRoot(filepath.Join(drive, sub))
			}
		}
	}
	for _, root := range roots {
		for _, folder := range q.FolderNames {
			fn := strings.TrimSpace(folder)
			if fn == "" {
				continue
			}
			if hit := probeExesInDir(filepath.Join(root, fn), q); hit != "" {
				return hit
			}
		}
	}
	return ""
}

func listFixedWindowsDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil || mask == 0 {
		return nil
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		ptr, pErr := windows.UTF16PtrFromString(root)
		if pErr != nil {
			continue
		}
		if windows.GetDriveType(ptr) == windows.DRIVE_FIXED {
			out = append(out, root)
		}
	}
	return out
}
