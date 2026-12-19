package unixparse

import (
	"path/filepath"
	"strconv"
	"strings"
)

type Entry struct {
	PID     uint32
	PPID    uint32
	Comm    string
	Exe     string
	Cmdline string
}

func NormalizeImageWantSet(imageNames []string) map[string]struct{} {
	want := make(map[string]struct{}, len(imageNames))
	for _, raw := range imageNames {
		norm := strings.ToLower(strings.TrimSpace(raw))
		norm = strings.TrimSuffix(norm, ".exe")
		if norm != "" {
			want[norm] = struct{}{}
		}
	}
	return want
}

func NormalizePathFilters(pathSubstrings []string) []string {
	out := make([]string, 0, len(pathSubstrings))
	for _, s := range pathSubstrings {
		norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/"))
		if norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func firstCmdTokenBase(cmdline string) string {
	trimmed := strings.TrimSpace(cmdline)
	if trimmed == "" {
		return ""
	}
	// 处理 macOS /Applications/Visual Studio Code.app/Contents/MacOS/Electron 这类带空格路径
	if idx := strings.Index(trimmed, ".app/Contents/MacOS/"); idx >= 0 {
		rest := trimmed[idx+len(".app/Contents/MacOS/"):]
		if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
			rest = rest[:sp]
		}
		return strings.ToLower(strings.TrimSpace(rest))
	}
	tok := trimmed
	if sp := strings.IndexAny(trimmed, " \t"); sp >= 0 {
		tok = trimmed[:sp]
	}
	base := strings.ToLower(filepath.Base(strings.Trim(tok, `"'`)))
	return strings.TrimSuffix(base, ".exe")
}

func MatchEntry(e Entry, want map[string]struct{}, pathFilters []string) bool {
	if len(want) > 0 {
		commBase := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Comm)), ".exe"))
		if _, ok := want[commBase]; ok {
			return true
		}
		if e.Exe != "" {
			exeBase := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Exe)), ".exe"))
			if _, ok := want[exeBase]; ok {
				return true
			}
		}
		if cmdBase := firstCmdTokenBase(e.Cmdline); cmdBase != "" {
			if _, ok := want[cmdBase]; ok {
				return true
			}
		}
	}
	if len(pathFilters) > 0 {
		lowExe := strings.ToLower(strings.ReplaceAll(e.Exe, `\`, "/"))
		lowCmd := strings.ToLower(strings.ReplaceAll(e.Cmdline, `\`, "/"))
		for _, sub := range pathFilters {
			if (lowExe != "" && strings.Contains(lowExe, sub)) || (lowCmd != "" && strings.Contains(lowCmd, sub)) {
				return true
			}
		}
	}
	return false
}

func isUnixElectronProcess(e Entry) bool {
	commBase := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Comm)), ".exe"))
	if commBase == "electron" {
		return true
	}
	if e.Exe != "" && strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Exe)), ".exe")) == "electron" {
		return true
	}
	return firstCmdTokenBase(e.Cmdline) == "electron"
}

func isUnixIsolatedInstanceCmdline(cmdline string) bool {
	if cmdline == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(cmdline, `\`, "/"))
	return strings.Contains(norm, "/ai_instances/")
}

// matchUnixPIDsByImageAndCmdline 按进程名与唯一命令行子串（如多开 ProfileDir）查找进程，
// 在 macOS/Linux 上同时兼容 Electron 主进程名（如 Visual Studio Code.app/Contents/MacOS/Electron）。
func MatchPIDsByImageAndCmdline(entries []Entry, want map[string]struct{}, lowerSub string) []uint32 {
	if lowerSub == "" {
		return nil
	}
	matched := make(map[uint32]Entry)
	for _, e := range entries {
		if !strings.Contains(strings.ToLower(strings.ReplaceAll(e.Cmdline, `\`, "/")), strings.ReplaceAll(lowerSub, `\`, "/")) {
			continue
		}
		if len(want) > 0 && !MatchEntry(e, want, nil) && !isUnixElectronProcess(e) {
			continue
		}
		matched[e.PID] = e
	}
	if len(matched) == 0 {
		return nil
	}
	var roots, children []uint32
	for pid, e := range matched {
		if _, parentMatched := matched[e.PPID]; !parentMatched {
			roots = append(roots, pid)
		} else {
			children = append(children, pid)
		}
	}
	return append(roots, children...)
}

// CollectStopTreeTargets 收集 Unix 待停启主客户端进程树，自动排除 MoteHalo 多开 `/ai_instances/` 隔离进程及其后代。
func CollectStopTreeTargets(entries []Entry, want map[string]struct{}, pathFilters []string) []uint32 {
	_, all := CollectStopTreeRootsAndAll(entries, want, pathFilters)
	return all
}

// CollectStopTreeRootsAndAll 同时返回根进程 PID 列表与按 BFS 展开的完整进程树 PID 列表（根在前、最深叶子在后）。
func CollectStopTreeRootsAndAll(entries []Entry, want map[string]struct{}, pathFilters []string) (roots []uint32, all []uint32) {
	var rawMatched []Entry
	for _, e := range entries {
		if MatchEntry(e, want, pathFilters) {
			rawMatched = append(rawMatched, e)
		}
	}
	if len(rawMatched) == 0 {
		return nil, nil
	}
	var isolatedRoots []uint32
	for _, e := range rawMatched {
		if isUnixIsolatedInstanceCmdline(e.Cmdline) {
			isolatedRoots = append(isolatedRoots, e.PID)
		}
	}
	excluded := make(map[uint32]struct{})
	if len(isolatedRoots) > 0 {
		for _, pid := range CollectProcessTreePIDs(entries, isolatedRoots) {
			excluded[pid] = struct{}{}
		}
	}
	matchedSet := make(map[uint32]Entry, len(rawMatched))
	seedPIDs := make([]uint32, 0, len(rawMatched))
	for _, e := range rawMatched {
		if _, skip := excluded[e.PID]; skip {
			continue
		}
		if _, dup := matchedSet[e.PID]; dup {
			continue
		}
		matchedSet[e.PID] = e
		seedPIDs = append(seedPIDs, e.PID)
	}
	if len(seedPIDs) == 0 {
		return nil, nil
	}
	tree := CollectProcessTreePIDs(entries, seedPIDs)
	treeSet := make(map[uint32]struct{}, len(tree))
	for _, pid := range tree {
		if _, skip := excluded[pid]; !skip {
			treeSet[pid] = struct{}{}
			all = append(all, pid)
		}
	}
	for _, pid := range seedPIDs {
		e := matchedSet[pid]
		if _, inTree := treeSet[pid]; !inTree {
			continue
		}
		if _, parentInTree := treeSet[e.PPID]; !parentInTree {
			roots = append(roots, pid)
		}
	}
	if len(roots) == 0 {
		roots = all
	}
	return roots, all
}

// parseLinuxProcStat 解析 /proc/<pid>/stat 的 comm（括号包裹，可含空格/括号）与 ppid。
func ParseLinuxProcStat(raw string) (comm string, ppid uint32, ok bool) {
	openIdx := strings.IndexByte(raw, '(')
	closeIdx := strings.LastIndexByte(raw, ')')
	if openIdx < 0 || closeIdx <= openIdx || closeIdx+2 >= len(raw) {
		return "", 0, false
	}
	comm = raw[openIdx+1 : closeIdx]
	fields := strings.Fields(raw[closeIdx+1:])
	if len(fields) < 2 {
		return comm, 0, false
	}
	// fields[0] = state, fields[1] = ppid
	v, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil {
		return comm, 0, false
	}
	return comm, uint32(v), true
}

// parseDarwinPSOutput 合并 `ps -axo pid=,ppid=,comm=` 与 `ps -axo pid=,args=` 的结果，支持路径含空格的 macOS .app。
func ParseDarwinPSOutput(pidPpidComm, pidArgs string) []Entry {
	argsByPID := make(map[uint32]string)
	for _, line := range strings.Split(pidArgs, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		sp := strings.IndexAny(trimmed, " \t")
		if sp <= 0 {
			continue
		}
		pidVal, err := strconv.ParseUint(trimmed[:sp], 10, 32)
		if err != nil || pidVal == 0 {
			continue
		}
		argsByPID[uint32(pidVal)] = strings.TrimSpace(trimmed[sp+1:])
	}

	var entries []Entry
	for _, line := range strings.Split(pidPpidComm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		sp1 := strings.IndexAny(trimmed, " \t")
		if sp1 <= 0 {
			continue
		}
		pidVal, err := strconv.ParseUint(trimmed[:sp1], 10, 32)
		if err != nil || pidVal == 0 {
			continue
		}
		rest := strings.TrimSpace(trimmed[sp1+1:])
		sp2 := strings.IndexAny(rest, " \t")
		if sp2 <= 0 {
			continue
		}
		ppidVal, err := strconv.ParseUint(rest[:sp2], 10, 32)
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(rest[sp2+1:])
		pid := uint32(pidVal)
		cmdline := argsByPID[pid]
		entries = append(entries, Entry{
			PID:     pid,
			PPID:    uint32(ppidVal),
			Comm:    comm,
			Exe:     comm,
			Cmdline: cmdline,
		})
	}
	return entries
}

// collectUnixProcessTreePIDs 返回 rootPIDs 及其所有后代进程 PID（去重且保持根进程在前）。
func CollectProcessTreePIDs(entries []Entry, rootPIDs []uint32) []uint32 {
	children := make(map[uint32][]uint32, len(entries))
	for _, e := range entries {
		if e.PID != 0 && e.PPID != 0 {
			children[e.PPID] = append(children[e.PPID], e.PID)
		}
	}
	seen := make(map[uint32]struct{}, len(rootPIDs))
	queue := make([]uint32, 0, len(rootPIDs))
	for _, r := range rootPIDs {
		if r == 0 {
			continue
		}
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		queue = append(queue, r)
	}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		for _, ch := range children[cur] {
			if _, dup := seen[ch]; dup {
				continue
			}
			seen[ch] = struct{}{}
			queue = append(queue, ch)
		}
	}
	return queue
}

func ShellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func BuildTerminalShellScript(workDir, command string, extraEnv, removeEnv []string) string {
	var parts []string
	for _, k := range removeEnv {
		clean := strings.TrimSpace(k)
		if clean != "" {
			parts = append(parts, "unset "+clean)
		}
	}
	for _, kv := range extraEnv {
		if eq := strings.IndexByte(kv, '='); eq > 0 {
			k := strings.TrimSpace(kv[:eq])
			v := kv[eq+1:]
			if k != "" {
				parts = append(parts, "export "+k+"="+ShellSingleQuote(v))
			}
		}
	}
	if strings.TrimSpace(workDir) != "" {
		parts = append(parts, "cd "+ShellSingleQuote(strings.TrimSpace(workDir)))
	}
	parts = append(parts, strings.TrimSpace(command))
	return strings.Join(parts, "; ")
}
