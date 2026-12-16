package hub

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/core/process"
)

// FindOrphanAntigravityServers 扫描仍残留在后台的主客户端孤儿 language_server 或共享 agy --hub 进程，
// 严格排除 Mote 多开隔离目录（/ai_instances/），杜绝旧账号伴生进程在后台反写凭据导致账号回弹。
func FindOrphanAntigravityServers() []uint32 {
	entries := process.SnapshotProcesses()
	if len(entries) == 0 {
		return nil
	}
	var pids []uint32
	for _, e := range entries {
		if !isOrphanMainAntigravityServer(e) {
			continue
		}
		pids = append(pids, e.PID)
	}
	return pids
}

func isOrphanMainAntigravityServer(e process.ProcessSnapshotEntry) bool {
	if e.PID == 0 {
		return false
	}
	normCmd := strings.ToLower(strings.ReplaceAll(e.Cmdline, `\`, "/"))
	if strings.Contains(normCmd, "/ai_instances/") {
		return false
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Name)), ".exe"))
	exeBase := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(e.Exe)), ".exe"))
	if strings.HasPrefix(base, "language_server") || strings.HasPrefix(exeBase, "language_server") {
		return IsMainAppDataLanguageServerArgs(e.Cmdline)
	}
	if base == "agy" || exeBase == "agy" {
		return IsAppDataHubArgs(SplitHubCmdlineArgs(e.Cmdline))
	}
	return false
}

// StopOrphanAntigravityServers 在主客户端退出后清零任何残留孤儿 language_server / agy --hub 进程树。
func StopOrphanAntigravityServers(ctx context.Context) (stopped int, warns []string) {
	pids := FindOrphanAntigravityServers()
	if len(pids) == 0 {
		return 0, nil
	}
	if err := process.StopProcessTreeByPIDs(ctx, pids, false, 6*time.Second); err != nil {
		warns = append(warns, fmt.Sprintf("清理残留 Antigravity language_server/Hub 失败: %v", err))
		return 0, warns
	}
	return len(pids), nil
}
