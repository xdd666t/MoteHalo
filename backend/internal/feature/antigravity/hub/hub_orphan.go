package hub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/antigravity/locales"
)

// ExternalSharedProcess 描述共享全局 Antigravity 凭据的后台进程（孤儿语言服务、Hub 或第三方 IDE 的 ACP/CLI 进程）。
type ExternalSharedProcess struct {
	PID        uint32
	PPID       uint32
	Name       string
	ParentName string
	Kind       string // language_server | hub | acp | cli
}

// FindOrphanAntigravityServers 扫描仍残留在后台的主客户端孤儿 language_server、共享 agy --hub 与外部 ACP/CLI 进程，
// 严格排除 MoteHalo 自身子进程树与多开/查额隔离目录（/ai_instances/、/agy_profiles/）。
func FindOrphanAntigravityServers() []uint32 {
	procs := FindExternalSharedProcesses(process.SnapshotProcesses(), uint32(os.Getpid()), true)
	if len(procs) == 0 {
		return nil
	}
	pids := make([]uint32, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	return pids
}

// FindRunningExternalACPProcesses 扫描当前正在运行的外部 Antigravity ACP/CLI 共享凭据进程（如 Android Studio ACP）。
func FindRunningExternalACPProcesses() []ExternalSharedProcess {
	all := FindExternalSharedProcesses(process.SnapshotProcesses(), uint32(os.Getpid()), true)
	var out []ExternalSharedProcess
	for _, p := range all {
		if p.Kind == "acp" || p.Kind == "cli" {
			out = append(out, p)
		}
	}
	return out
}

// FindExternalSharedProcesses 从进程快照中筛选所有共享全局凭据的非隔离 Antigravity 后台进程。
func FindExternalSharedProcesses(entries []process.ProcessSnapshotEntry, selfPID uint32, includeExternalACP bool) []ExternalSharedProcess {
	if len(entries) == 0 {
		return nil
	}
	byPID := make(map[uint32]process.ProcessSnapshotEntry, len(entries))
	for _, e := range entries {
		if e.PID != 0 {
			byPID[e.PID] = e
		}
	}
	matchedKind := make(map[uint32]string)
	for _, e := range entries {
		if e.PID == 0 || isDescendantOfPID(e.PID, selfPID, byPID) {
			continue
		}
		if kind, ok := classifyExternalSharedProcess(e, includeExternalACP); ok {
			matchedKind[e.PID] = kind
		}
	}
	var out []ExternalSharedProcess
	for _, e := range entries {
		kind, ok := matchedKind[e.PID]
		if !ok {
			continue
		}
		out = append(out, ExternalSharedProcess{
			PID:        e.PID,
			PPID:       e.PPID,
			Name:       strings.TrimSpace(e.Name),
			ParentName: resolveExternalParentName(e.PPID, byPID, matchedKind),
			Kind:       kind,
		})
	}
	return out
}

func isDescendantOfPID(pid, ancestorPID uint32, byPID map[uint32]process.ProcessSnapshotEntry) bool {
	if pid == 0 || ancestorPID == 0 {
		return false
	}
	cur := pid
	for depth := 0; depth < 16 && cur != 0; depth++ {
		if cur == ancestorPID {
			return true
		}
		ent, ok := byPID[cur]
		if !ok || ent.PPID == cur {
			return false
		}
		cur = ent.PPID
	}
	return false
}

func resolveExternalParentName(ppid uint32, byPID map[uint32]process.ProcessSnapshotEntry, matched map[uint32]string) string {
	cur := ppid
	for depth := 0; depth < 8 && cur != 0; depth++ {
		ent, ok := byPID[cur]
		if !ok {
			return ""
		}
		if _, sameGroup := matched[cur]; !sameGroup {
			return strings.TrimSpace(ent.Name)
		}
		if ent.PPID == cur {
			break
		}
		cur = ent.PPID
	}
	if ent, ok := byPID[ppid]; ok {
		return strings.TrimSpace(ent.Name)
	}
	return ""
}

func classifyExternalSharedProcess(e process.ProcessSnapshotEntry, includeExternalACP bool) (string, bool) {
	normCmd := strings.ToLower(strings.ReplaceAll(e.Cmdline, `\`, "/"))
	normExe := strings.ToLower(strings.ReplaceAll(e.Exe, `\`, "/"))
	if isIsolatedAntigravityProcess(normCmd, normExe) {
		return "", false
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Name)), ".exe"))
	exeBase := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Exe)), ".exe"))
	if strings.HasPrefix(base, "language_server") || strings.HasPrefix(exeBase, "language_server") {
		return "language_server", IsMainAppDataLanguageServerArgs(e.Cmdline)
	}
	args := SplitHubCmdlineArgs(e.Cmdline)
	if base == "agy" || exeBase == "agy" {
		if IsAppDataHubArgs(args) {
			return "hub", true
		}
		if !includeExternalACP || isReadOnlyCLIProbeArgs(args) {
			return "", false
		}
		if IsACPSubcommandArgs(args) {
			return "acp", true
		}
		if HasAppDataDirArg(args, "antigravity-cli", "antigravity") || strings.Contains(normExe, "antigravity") || strings.Contains(normExe, "/.gemini/") {
			return "cli", true
		}
		return "", false
	}
	if !includeExternalACP {
		return "", false
	}
	if strings.Contains(normExe, "antigravity-acp") || strings.Contains(normCmd, "antigravity-acp") {
		return "acp", true
	}
	if IsACPSubcommandArgs(args) && (HasAppDataDirArg(args, "antigravity-cli", "antigravity") || strings.Contains(normCmd, "antigravity")) {
		return "acp", true
	}
	return "", false
}

func isIsolatedAntigravityProcess(normCmd, normExe string) bool {
	return strings.Contains(normCmd, "/ai_instances/") ||
		strings.Contains(normExe, "/ai_instances/") ||
		strings.Contains(normCmd, "/agy_profiles/") ||
		strings.Contains(normExe, "/agy_profiles/")
}

func isReadOnlyCLIProbeArgs(args []string) bool {
	for _, raw := range args {
		a := strings.ToLower(strings.TrimSpace(raw))
		if a == "--version" || a == "-v" || a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}

// FormatExternalSharedSummary 将外部共享凭据进程列表汇总为简明展示文案（含宿主父进程名）。
func FormatExternalSharedSummary(procs []ExternalSharedProcess) string {
	if len(procs) == 0 {
		return ""
	}
	groups := make(map[string]int)
	var order []string
	for _, p := range procs {
		label := p.Name
		if label == "" {
			label = p.Kind
		}
		if p.ParentName != "" && !strings.EqualFold(p.ParentName, label) {
			label = p.ParentName + " → " + label
		}
		if _, seen := groups[label]; !seen {
			order = append(order, label)
		}
		groups[label]++
	}
	parts := make([]string, 0, len(order))
	for _, label := range order {
		if n := groups[label]; n > 1 {
			parts = append(parts, i18n.T("antigravity.processCountItem", label, n))
		} else {
			parts = append(parts, label)
		}
	}
	return strings.Join(parts, "、")
}

// StopOrphanAntigravityServers 在主客户端退出后清零任何残留孤儿 language_server / agy --hub 及外部 ACP/CLI 进程树。
func StopOrphanAntigravityServers(ctx context.Context, includeExternalACP bool) (stopped int, summary string, warns []string) {
	procs := FindExternalSharedProcesses(process.SnapshotProcesses(), uint32(os.Getpid()), includeExternalACP)
	if len(procs) == 0 {
		return 0, "", nil
	}
	pids := make([]uint32, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	summary = FormatExternalSharedSummary(procs)
	if err := process.StopProcessTreeByPIDs(ctx, pids, false, 6*time.Second); err != nil {
		warns = append(warns, i18n.T("antigravity.cleanupOrphansFailed", summary, err))
		return 0, summary, warns
	}
	return len(pids), summary, nil
}
