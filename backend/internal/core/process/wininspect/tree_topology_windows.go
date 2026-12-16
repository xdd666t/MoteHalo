//go:build windows

package wininspect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProcTreeNode 描述 Windows 进程树拓扑计算所需的最小节点投影。
type ProcTreeNode struct {
	PID        uint32
	PPID       uint32
	Name       string
	CreateTime int64
}

// ExpandPIDSubtree 从 seeds 出发沿 PPID -> PID 子树做 BFS 展开，自动跳过 excluded 集合。
func ExpandPIDSubtree(childrenByPPID map[uint32][]uint32, seeds []uint32, excluded map[uint32]struct{}) map[uint32]struct{} {
	visited := make(map[uint32]struct{}, len(seeds)*2)
	queue := make([]uint32, 0, len(seeds))
	for _, pid := range seeds {
		if _, isExcl := excluded[pid]; isExcl {
			continue
		}
		if _, seen := visited[pid]; seen {
			continue
		}
		visited[pid] = struct{}{}
		queue = append(queue, pid)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range childrenByPPID[cur] {
			if _, isExcl := excluded[ch]; isExcl {
				continue
			}
			if _, seen := visited[ch]; seen {
				continue
			}
			visited[ch] = struct{}{}
			queue = append(queue, ch)
		}
	}
	return visited
}

// OrderTreeLayersBottomUp 按进程树深度自底向上分层（最深叶子 MCP 孙进程 -> language_server -> 根进程），
// 确保兜底终止时不会先杀父进程导致子进程失去句柄变为孤儿。
func OrderTreeLayersBottomUp(entries []ProcTreeNode, all, roots []uint32) [][]uint32 {
	if len(all) == 0 {
		return nil
	}
	inAll := make(map[uint32]struct{}, len(all))
	for _, p := range all {
		inAll[p] = struct{}{}
	}
	children := make(map[uint32][]uint32, len(all))
	for _, e := range entries {
		if _, ok := inAll[e.PID]; !ok {
			continue
		}
		if _, pOK := inAll[e.PPID]; pOK && e.PPID != e.PID {
			children[e.PPID] = append(children[e.PPID], e.PID)
		}
	}
	depth := make(map[uint32]int, len(all))
	queue := make([]uint32, 0, len(all))
	for _, r := range roots {
		if _, ok := inAll[r]; !ok {
			continue
		}
		if _, seen := depth[r]; seen {
			continue
		}
		depth[r] = 0
		queue = append(queue, r)
	}
	maxDepth := 0
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		nextDepth := depth[cur] + 1
		for _, ch := range children[cur] {
			if _, seen := depth[ch]; seen {
				continue
			}
			depth[ch] = nextDepth
			if nextDepth > maxDepth {
				maxDepth = nextDepth
			}
			queue = append(queue, ch)
		}
	}
	orphanDepth := maxDepth + 1
	hasOrphan := false
	for _, p := range all {
		if _, seen := depth[p]; !seen {
			depth[p] = orphanDepth
			hasOrphan = true
		}
	}
	if hasOrphan {
		maxDepth = orphanDepth
	}
	layers := make([][]uint32, 0, maxDepth+1)
	for d := maxDepth; d >= 0; d-- {
		var layer []uint32
		for _, p := range all {
			if depth[p] == d {
				layer = append(layer, p)
			}
		}
		if len(layer) > 0 {
			layers = append(layers, layer)
		}
	}
	return layers
}

// MergeTrackedTargets 将当前匹配进程树与初始追踪后代（按 CreateTime 防 PID 复用）合并，防止父进程先退导致子进程漏等。
func MergeTrackedTargets(entries []ProcTreeNode, liveRoots, liveAll []uint32, tracked map[uint32]int64) (roots []uint32, all []uint32) {
	byPID := make(map[uint32]ProcTreeNode, len(entries))
	for _, e := range entries {
		byPID[e.PID] = e
	}
	allSet := make(map[uint32]struct{}, len(liveAll)+len(tracked))
	for _, p := range liveAll {
		allSet[p] = struct{}{}
		if e, ok := byPID[p]; ok {
			if _, existed := tracked[p]; !existed {
				tracked[p] = e.CreateTime
			}
		}
	}
	for pid, ctime := range tracked {
		e, alive := byPID[pid]
		if !alive || (ctime != 0 && e.CreateTime != 0 && e.CreateTime != ctime) {
			delete(tracked, pid)
			continue
		}
		allSet[pid] = struct{}{}
	}
	all = make([]uint32, 0, len(allSet))
	for p := range allSet {
		all = append(all, p)
	}
	return liveRoots, all
}

// ResolveWindowsPowerShell 返回 Windows PowerShell 5.1 绝对路径。
func ResolveWindowsPowerShell() string {
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	cand := filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return "powershell.exe"
}

// PSSingleQuote 使用 PowerShell 单引号安全转义字面量。
func PSSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// BuildPowerShellTerminalEnvLines 生成交互终端环境变量初始化与工作目录切换脚本行。
func BuildPowerShellTerminalEnvLines(workDir, command string, extraEnv, removeEnv []string) []string {
	envLines := make([]string, 0, len(removeEnv)+len(extraEnv)+2)
	for _, rk := range removeEnv {
		cleanKey := strings.TrimSpace(rk)
		if cleanKey == "" || strings.ContainsAny(cleanKey, " ;'\"`$\r\n") {
			continue
		}
		envLines = append(envLines, fmt.Sprintf("Remove-Item Env:%s -ErrorAction SilentlyContinue", cleanKey))
	}
	for _, kv := range extraEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			continue
		}
		envLines = append(envLines, fmt.Sprintf("$env:%s=%s", strings.TrimSpace(k), PSSingleQuote(v)))
	}
	if workDir != "" {
		envLines = append(envLines, fmt.Sprintf("Set-Location -LiteralPath %s", PSSingleQuote(workDir)))
	}
	return append(envLines, command)
}
