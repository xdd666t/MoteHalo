package radar

import (
	"os"
	"sort"
	"strings"

	"motehalo/backend/internal/core/contract"
)

// ProcessPIDDetail 描述聚合应用组内的单个子进程明细。
type ProcessPIDDetail struct {
	PID        int     `json:"pid"`
	CPUPercent float64 `json:"cpuPercent"`
	MemoryMB   float64 `json:"memoryMb"`
}

// ProcessGroupEntry 描述按应用名智能聚合后的进程榜单行。
type ProcessGroupEntry struct {
	Name        string             `json:"name"`
	DisplayName string             `json:"displayName"`
	Count       int                `json:"count"`
	CPUPercent  float64            `json:"cpuPercent"`
	MemoryMB    float64            `json:"memoryMb"`
	ExePath     string             `json:"exePath,omitempty"`
	Protected   bool               `json:"protected"`
	PrimaryPID  int                `json:"primaryPid"`
	PIDs        []ProcessPIDDetail `json:"pids"`
}

// DiskSpaceEntry 描述本机单个固定磁盘分区的容量与占用率。
type DiskSpaceEntry struct {
	Drive       string  `json:"drive"`
	Label       string  `json:"label"`
	UsedGB      float64 `json:"usedGb"`
	FreeGB      float64 `json:"freeGb"`
	TotalGB     float64 `json:"totalGb"`
	UsedPercent float64 `json:"usedPercent"`
}

// PerfRadarSnapshot 描述点击任务栏 CPU/RAM 区弹出的性能透视与进程快控快照。
type PerfRadarSnapshot struct {
	Latest         contract.SystemMetricsSample   `json:"latest"`
	History        []contract.SystemMetricsSample `json:"history"`
	LogicalCores   int                            `json:"logicalCores"`
	TotalProcesses int                            `json:"totalProcesses"`
	UptimeSec      uint64                         `json:"uptimeSec"`
	PerCoreCPU     []float64                      `json:"perCoreCpu"`
	SortBy         string                         `json:"sortBy"`
	ProcessGroups  []ProcessGroupEntry            `json:"processGroups"`
	Disks          []DiskSpaceEntry               `json:"disks"`
	UpdatedAtMs    int64                          `json:"updatedAtMs"`
}

// MemoryTrimResult 描述一键内存瘦身（工作集整理）的结果摘要。
type MemoryTrimResult struct {
	TrimmedCount  int    `json:"trimmedCount"`
	FreedMB       uint64 `json:"freedMb"`
	BeforeAvailMB uint64 `json:"beforeAvailMb"`
	AfterAvailMB  uint64 `json:"afterAvailMb"`
}

type RawProcessSample struct {
	PID        int
	Name       string
	CPUPercent float64
	MemoryMB   float64
	ExePath    string
}

var protectedSystemProcessNames = map[string]bool{
	"system":             true,
	"system idle process": true,
	"registry":           true,
	"smss.exe":           true,
	"csrss.exe":          true,
	"wininit.exe":        true,
	"winlogon.exe":       true,
	"services.exe":       true,
	"lsass.exe":          true,
	"svchost.exe":        true,
	"dwm.exe":            true,
	"explorer.exe":       true,
	"memory compression": true,
	"fontdrvhost.exe":    true,
	"sihost.exe":         true,
	"ctfmon.exe":         true,
	"taskmgr.exe":        true,
	"audiodg.exe":        true,
}

// IsProtectedSystemProcess 判断进程是否属于系统核心关键进程或 MoteHalo 自身，禁止在快捷浮窗误杀或强行整理。
func IsProtectedSystemProcess(pid int, name string) bool {
	if pid <= 4 || pid == os.Getpid() {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" || protectedSystemProcessNames[low] {
		return true
	}
	if strings.HasPrefix(low, "motehalo") && strings.HasSuffix(low, ".exe") {
		return true
	}
	return false
}

// GroupAndSortProcesses 将原始进程列表按规范化名称聚合为应用组，并按 CPU 或内存降序取 Top N。
func GroupAndSortProcesses(items []RawProcessSample, sortBy string, limit int) []ProcessGroupEntry {
	if sortBy != "cpu" {
		sortBy = "mem"
	}
	type agg struct {
		entry ProcessGroupEntry
	}
	groups := make(map[string]*agg, len(items))
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		g := groups[key]
		if g == nil {
			disp := strings.TrimSuffix(name, ".exe")
			disp = strings.TrimSuffix(disp, ".EXE")
			if disp == "" {
				disp = name
			}
			g = &agg{
				entry: ProcessGroupEntry{
					Name:        name,
					DisplayName: disp,
					Protected:   IsProtectedSystemProcess(it.PID, name),
					PIDs:        make([]ProcessPIDDetail, 0, 2),
				},
			}
			groups[key] = g
		}
		g.entry.Count++
		g.entry.CPUPercent += it.CPUPercent
		g.entry.MemoryMB += it.MemoryMB
		if g.entry.ExePath == "" && it.ExePath != "" {
			g.entry.ExePath = it.ExePath
		}
		if IsProtectedSystemProcess(it.PID, name) {
			g.entry.Protected = true
		}
		g.entry.PIDs = append(g.entry.PIDs, ProcessPIDDetail{
			PID:        it.PID,
			CPUPercent: it.CPUPercent,
			MemoryMB:   it.MemoryMB,
		})
	}

	out := make([]ProcessGroupEntry, 0, len(groups))
	for _, g := range groups {
		sort.Slice(g.entry.PIDs, func(i, j int) bool {
			if sortBy == "cpu" && g.entry.PIDs[i].CPUPercent != g.entry.PIDs[j].CPUPercent {
				return g.entry.PIDs[i].CPUPercent > g.entry.PIDs[j].CPUPercent
			}
			if g.entry.PIDs[i].MemoryMB != g.entry.PIDs[j].MemoryMB {
				return g.entry.PIDs[i].MemoryMB > g.entry.PIDs[j].MemoryMB
			}
			return g.entry.PIDs[i].PID < g.entry.PIDs[j].PID
		})
		if len(g.entry.PIDs) > 0 {
			g.entry.PrimaryPID = g.entry.PIDs[0].PID
		}
		if len(g.entry.PIDs) > 8 {
			g.entry.PIDs = g.entry.PIDs[:8]
		}
		out = append(out, g.entry)
	}

	sort.Slice(out, func(i, j int) bool {
		if sortBy == "cpu" {
			if out[i].CPUPercent != out[j].CPUPercent {
				return out[i].CPUPercent > out[j].CPUPercent
			}
			if out[i].MemoryMB != out[j].MemoryMB {
				return out[i].MemoryMB > out[j].MemoryMB
			}
		} else {
			if out[i].MemoryMB != out[j].MemoryMB {
				return out[i].MemoryMB > out[j].MemoryMB
			}
			if out[i].CPUPercent != out[j].CPUPercent {
				return out[i].CPUPercent > out[j].CPUPercent
			}
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	if limit > 0 && len(out) > limit {
		return out[:limit]
	}
	return out
}
