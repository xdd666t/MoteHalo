package systools

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type linuxCPUStat struct {
	idle  uint64
	total uint64
}

func parseLinuxProcStatCPU(raw string) (linuxCPUStat, bool) {
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return linuxCPUStat{}, false
		}
		var vals []uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				v = 0
			}
			vals = append(vals, v)
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait
		}
		return linuxCPUStat{idle: idle, total: total}, true
	}
	return linuxCPUStat{}, false
}

func parseLinuxMemInfo(raw string) (usedMB, totalMB uint64, pct float64) {
	var totalKB, availKB, freeKB, buffersKB, cachedKB uint64
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) == 0 {
			continue
		}
		val, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(parts[0]) {
		case "MemTotal":
			totalKB = val
		case "MemAvailable":
			availKB = val
		case "MemFree":
			freeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}
	if totalKB == 0 {
		return 0, 0, 0
	}
	if availKB == 0 {
		availKB = freeKB + buffersKB + cachedKB
	}
	if availKB > totalKB {
		availKB = totalKB
	}
	usedKB := totalKB - availKB
	usedMB = usedKB / 1024
	totalMB = totalKB / 1024
	pct = float64(usedKB) * 100.0 / float64(totalKB)
	return usedMB, totalMB, pct
}

type netByteCounters struct {
	name string
	rx   uint64
	tx   uint64
}

//nolint:unused // invoked from metrics_darwin.go and metrics_linux.go on Unix builds
func isUnixVirtualInterface(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" || low == "lo" || low == "lo0" {
		return true
	}
	for _, pref := range []string{"docker", "br-", "veth", "virbr", "vmnet", "awdl", "llw", "anpi", "bridge", "gif", "stf", "ap"} {
		if strings.HasPrefix(low, pref) {
			return true
		}
	}
	return false
}

func parseLinuxProcNetDev(raw string) []netByteCounters {
	var out []netByteCounters
	for _, line := range strings.Split(raw, "\n") {
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 10 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, netByteCounters{name: iface, rx: rx, tx: tx})
	}
	return out
}

func parseDarwinVMStat(vmStatOut string, totalBytes uint64) (usedMB, totalMB uint64, pct float64) {
	if totalBytes == 0 {
		return 0, 0, 0
	}
	var pageSize uint64 = 4096
	var active, wired, compressed uint64
	for _, line := range strings.Split(vmStatOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "page size of") {
			for _, tok := range strings.Fields(trimmed) {
				if n, err := strconv.ParseUint(tok, 10, 64); err == nil && n >= 4096 {
					pageSize = n
					break
				}
			}
			continue
		}
		parts := strings.SplitN(trimmed, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		valStr := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".")
		val, err := strconv.ParseUint(valStr, 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "pages active":
			active = val
		case "pages wired down":
			wired = val
		case "pages occupied by compressor":
			compressed = val
		}
	}
	usedBytes := (active + wired + compressed) * pageSize
	if usedBytes > totalBytes {
		usedBytes = totalBytes
	}
	usedMB = usedBytes / (1024 * 1024)
	totalMB = totalBytes / (1024 * 1024)
	pct = float64(usedBytes) * 100.0 / float64(totalBytes)
	return usedMB, totalMB, pct
}

func parseDarwinNetstatIBN(raw string) []netByteCounters {
	seen := make(map[string]netByteCounters)
	for i, line := range strings.Split(raw, "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		iface := strings.TrimSuffix(fields[0], "*")
		if iface == "" || iface == "lo0" {
			continue
		}
		// 仅采纳链路层 <Link#N> 汇总行避免同一网卡重复计数
		if !strings.HasPrefix(fields[2], "<Link#") {
			continue
		}
		// 字段末尾常见列布局: ... Ipkts Ierrs Ibytes Opkts Oerrs Obytes [Coll]
		ibIdx := len(fields) - 4
		obIdx := len(fields) - 1
		if len(fields) >= 11 {
			// 有 Address 列时（11 列）：Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll
			if _, err := strconv.ParseUint(fields[6], 10, 64); err == nil {
				ibIdx = 6
				obIdx = 9
			}
		} else if len(fields) == 10 {
			// 无 Address 列时（10 列）：Name Mtu Network Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll
			if _, err := strconv.ParseUint(fields[5], 10, 64); err == nil {
				ibIdx = 5
				obIdx = 8
			}
		}
		rx, err1 := strconv.ParseUint(fields[ibIdx], 10, 64)
		tx, err2 := strconv.ParseUint(fields[obIdx], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if cur, ok := seen[iface]; !ok || rx+tx > cur.rx+cur.tx {
			seen[iface] = netByteCounters{name: iface, rx: rx, tx: tx}
		}
	}
	out := make([]netByteCounters, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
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

func parseLinuxSSListeningPorts(raw string) []PortEntry {
	var entries []PortEntry
	seen := make(map[string]struct{})
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "UDP" {
			continue
		}
		state := fields[1]
		if proto == "TCP" && state != "LISTEN" {
			continue
		}
		addr := fields[4]
		port := parsePortFromAddr(addr)
		if port <= 0 {
			continue
		}
		procName := ""
		pid := 0
		if len(fields) >= 7 {
			meta := strings.Join(fields[6:], " ")
			if q1 := strings.IndexByte(meta, '"'); q1 >= 0 {
				if q2 := strings.IndexByte(meta[q1+1:], '"'); q2 > 0 {
					procName = meta[q1+1 : q1+1+q2]
				}
			}
			if idx := strings.Index(meta, "pid="); idx >= 0 {
				rest := meta[idx+4:]
				end := strings.IndexAny(rest, ",) ")
				if end > 0 {
					rest = rest[:end]
				}
				pid, _ = strconv.Atoi(rest)
			}
		}
		dedup := proto + ":" + strconv.Itoa(port) + ":" + strconv.Itoa(pid)
		if _, dup := seen[dedup]; dup {
			continue
		}
		seen[dedup] = struct{}{}
		entries = append(entries, PortEntry{
			Protocol:    proto,
			LocalAddr:   addr,
			Port:        port,
			State:       "LISTENING",
			PID:         pid,
			ProcessName: procName,
		})
	}
	return entries
}
