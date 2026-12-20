//go:build !windows

package radar

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/core/process"
)

type PerfCollector struct{}

func NewPerfCollector() *PerfCollector { return &PerfCollector{} }

func (c *PerfCollector) Sample(sortBy string) ([]float64, int, []ProcessGroupEntry, []DiskSpaceEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var groups []ProcessGroupEntry
	totalProcs := 0
	if psOut, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "ps-top",
		Executable: "ps",
		Args:       []string{"-axo", "pid=,pcpu=,rss=,comm="},
	}); err == nil && strings.TrimSpace(psOut) != "" {
		groups, totalProcs = parseUnixPSProcessGroups(psOut, sortBy)
	}

	var disks []DiskSpaceEntry
	if dfOut, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "df-kp",
		Executable: "df",
		Args:       []string{"-kP"},
	}); err == nil && strings.TrimSpace(dfOut) != "" {
		disks = parseUnixDFDisks(dfOut)
	}

	return []float64{}, totalProcs, groups, disks
}

func TrimUserWorkingSets() MemoryTrimResult {
	return MemoryTrimResult{}
}

func OpenDriveInExplorer(mountPath string) error {
	target := strings.TrimSpace(mountPath)
	if target == "" {
		target = "/"
	}
	if runtime.GOOS == "darwin" {
		_, err := process.LaunchDetached("/usr/bin/open", []string{target})
		return err
	}
	if xdg := platform.FindExecutable([]string{"xdg-open"}, nil); xdg != "" {
		_, err := process.LaunchDetached(xdg, []string{target})
		return err
	}
	return fmt.Errorf("%s", i18n.T("systools.fileManagerMissing", target))
}

func LaunchTaskManager() error {
	if runtime.GOOS == "darwin" {
		_, err := process.LaunchDetached("/usr/bin/open", []string{"-a", "Activity Monitor"})
		return err
	}
	if bin := platform.FindExecutable([]string{"gnome-system-monitor", "plasma-systemmonitor", "ksysguard", "xfce4-taskmanager"}, nil); bin != "" {
		_, err := process.LaunchDetached(bin, nil)
		return err
	}
	return fmt.Errorf("%s", i18n.T("systools.sysMonitorMissing"))
}

func parseUnixPSProcessGroups(raw string, sortBy string) ([]ProcessGroupEntry, int) {
	byName := make(map[string]*ProcessGroupEntry)
	totalProcs := 0
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		cpuVal, _ := strconv.ParseFloat(fields[1], 64)
		rssKB, _ := strconv.ParseFloat(fields[2], 64)
		comm := strings.Join(fields[3:], " ")
		base := strings.TrimSpace(filepath.Base(comm))
		if base == "" {
			continue
		}
		totalProcs++
		memMB := rssKB / 1024.0
		key := strings.ToLower(base)
		grp, ok := byName[key]
		if !ok {
			grp = &ProcessGroupEntry{
				Name:        base,
				DisplayName: base,
				PrimaryPID:  pid,
				Protected:   pid <= 4,
			}
			byName[key] = grp
		}
		grp.Count++
		grp.CPUPercent += cpuVal
		grp.MemoryMB += memMB
		grp.PIDs = append(grp.PIDs, ProcessPIDDetail{PID: pid, CPUPercent: cpuVal, MemoryMB: memMB})
	}
	groups := make([]ProcessGroupEntry, 0, len(byName))
	for _, g := range byName {
		groups = append(groups, *g)
	}
	if strings.EqualFold(sortBy, "cpu") {
		sort.Slice(groups, func(i, j int) bool { return groups[i].CPUPercent > groups[j].CPUPercent })
	} else {
		sort.Slice(groups, func(i, j int) bool { return groups[i].MemoryMB > groups[j].MemoryMB })
	}
	if len(groups) > 15 {
		groups = groups[:15]
	}
	return groups, totalProcs
}

func parseUnixDFDisks(raw string) []DiskSpaceEntry {
	var disks []DiskSpaceEntry
	seen := make(map[string]struct{})
	for i, line := range strings.Split(raw, "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		fsName := fields[0]
		if !strings.HasPrefix(fsName, "/") {
			continue
		}
		mount := strings.Join(fields[5:], " ")
		if mount == "" || strings.HasPrefix(mount, "/System/Volumes/") && mount != "/System/Volumes/Data" {
			continue
		}
		if _, dup := seen[mount]; dup {
			continue
		}
		seen[mount] = struct{}{}
		totalKB, err1 := strconv.ParseFloat(fields[1], 64)
		usedKB, err2 := strconv.ParseFloat(fields[2], 64)
		availKB, err3 := strconv.ParseFloat(fields[3], 64)
		if err1 != nil || err2 != nil || err3 != nil || totalKB <= 0 {
			continue
		}
		const kbPerGB = 1024.0 * 1024.0
		disks = append(disks, DiskSpaceEntry{
			Drive:       mount,
			Label:       filepath.Base(fsName),
			TotalGB:     totalKB / kbPerGB,
			UsedGB:      usedKB / kbPerGB,
			FreeGB:      availKB / kbPerGB,
			UsedPercent: (usedKB * 100.0) / totalKB,
		})
	}
	return disks
}
