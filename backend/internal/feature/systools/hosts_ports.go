package systools

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/systools/metrics"
)

type HostsProfile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Content   string `json:"content"`
	Enabled   bool   `json:"enabled"`
	UpdatedAt int64  `json:"updatedAt"`
}

type HostsSnapshot struct {
	SystemPath    string         `json:"systemPath"`
	SystemContent string         `json:"systemContent"`
	Profiles      []HostsProfile `json:"profiles"`
}

var systemHostsPathFunc = defaultSystemHostsPath

func SystemHostsPath() string {
	return systemHostsPathFunc()
}

func defaultSystemHostsPath() string {
	if runtime.GOOS == "windows" {
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		return filepath.Join(sysRoot, "System32", "drivers", "etc", "hosts")
	}
	return "/etc/hosts"
}

func ReadSystemHosts() (string, string, error) {
	p := SystemHostsPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		return p, "", err
	}
	return p, string(raw), nil
}

// ApplyHostsContent 写入系统 Hosts 前先自动备份，遇权限不足时按需唤起 Windows UAC 提权写入。
func (r *Runtime) ApplyHostsContent(ctx context.Context, content string) (string, error) {
	hostsPath := SystemHostsPath()
	backupDir := filepath.Join(r.paths.BackupsDir, "hosts")
	if existing, err := os.ReadFile(hostsPath); err == nil {
		bakPath := filepath.Join(backupDir, fmt.Sprintf("hosts-%s.bak", time.Now().Format("20060102-150405")))
		if bErr := persistence.AtomicWriteFile(bakPath, existing, 0o600); bErr != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("systools.hostsBackupFailed"), bErr)
		}
	}

	if err := os.WriteFile(hostsPath, []byte(content), 0o644); err == nil {
		return i18n.T("systools.hostsWrittenDirect"), nil
	} else if !errors.Is(err, os.ErrPermission) && runtime.GOOS != "windows" {
		return "", fmt.Errorf("%s: %w", i18n.T("systools.hostsWriteFailed"), err)
	}

	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("%s", i18n.T("systools.hostsNeedRoot", hostsPath))
	}

	stagedPath := filepath.Join(r.paths.TempDir, fmt.Sprintf("motehalo-hosts-%d.txt", time.Now().UnixNano()))
	if err := persistence.AtomicWriteFile(stagedPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(stagedPath) }()

	escapedStaged := strings.ReplaceAll(stagedPath, "'", "''")
	escapedHosts := strings.ReplaceAll(hostsPath, "'", "''")
	psScript := fmt.Sprintf(
		`$p = Start-Process -FilePath "cmd.exe" -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ArgumentList '/c copy /Y "%s" "%s"'; if ($p.ExitCode -ne 0) { exit $p.ExitCode }`,
		escapedStaged, escapedHosts,
	)
	out, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "uac-hosts-write",
		Executable: "powershell.exe",
		Args:       []string{"-NoProfile", "-NonInteractive", "-Command", psScript},
	})
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("systools.hostsUACFailed", strings.TrimSpace(out)), err)
	}
	return i18n.T("systools.hostsWrittenUAC"), nil
}

// markProtectedPorts 复用性能浮窗的 IsProtectedSystemProcess 统一标记系统关键进程与 MoteHalo 自身。
func markProtectedPorts(entries []PortEntry) []PortEntry {
	for i := range entries {
		entries[i].Protected = IsProtectedSystemProcess(entries[i].PID, entries[i].ProcessName)
	}
	return entries
}

// ListListeningPorts 实时采集本机监听中的 TCP/UDP 端口、PID 与对应进程名。
func (r *Runtime) ListListeningPorts(ctx context.Context) ([]PortEntry, error) {
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var (
		entries []PortEntry
		err     error
	)
	if runtime.GOOS == "windows" {
		entries, err = listWindowsPorts(c)
	} else {
		entries, err = listUnixPorts(c)
	}
	if err != nil {
		return nil, err
	}
	return markProtectedPorts(entries), nil
}

func listWindowsPorts(ctx context.Context) ([]PortEntry, error) {
	if entries, ok := listWindowsPortsNative(); ok {
		return entries, nil
	}
	return listWindowsPortsLegacy(ctx)
}

func listWindowsPortsLegacy(ctx context.Context) ([]PortEntry, error) {
	netOut, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "netstat",
		Executable: "netstat.exe",
		Args:       []string{"-ano"},
	})
	if err != nil && strings.TrimSpace(netOut) == "" {
		return nil, fmt.Errorf("%s: %w", i18n.T("systools.listPortsFailed"), err)
	}

	pidNames, pidMem := queryWindowsPIDMeta(ctx)
	entries := make([]PortEntry, 0, 64)
	seen := make(map[string]struct{})

	for _, line := range strings.Split(netOut, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "UDP" {
			continue
		}
		localAddr := fields[1]
		var state string
		var pidStr string
		if proto == "TCP" && len(fields) >= 5 {
			state = strings.ToUpper(fields[3])
			pidStr = fields[4]
			if state != "LISTENING" {
				continue
			}
		} else if proto == "UDP" {
			state = "BOUND"
			pidStr = fields[len(fields)-1]
		} else {
			continue
		}

		port := parsePortFromAddr(localAddr)
		pid, pErr := strconv.Atoi(pidStr)
		if port <= 0 || pErr != nil || pid <= 0 {
			continue
		}
		dedupKey := fmt.Sprintf("%s:%d:%d", proto, port, pid)
		if _, dup := seen[dedupKey]; dup {
			continue
		}
		seen[dedupKey] = struct{}{}

		name := pidNames[pid]
		if name == "" {
			name = "System/Unknown"
		}
		entries = append(entries, PortEntry{
			Protocol:    proto,
			LocalAddr:   localAddr,
			Port:        port,
			State:       state,
			PID:         pid,
			ProcessName: name,
			MemoryKB:    pidMem[pid],
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Port < entries[j].Port
	})
	return entries, nil
}

func queryWindowsPIDMeta(ctx context.Context) (map[int]string, map[int]int64) {
	out, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "tasklist",
		Executable: "tasklist.exe",
		Args:       []string{"/FO", "CSV", "/NH"},
	})
	res := map[int]string{
		0: "System Idle Process",
		4: "System",
	}
	mem := map[int]int64{}
	if err != nil && strings.TrimSpace(out) == "" {
		return res, mem
	}
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		reader := csv.NewReader(strings.NewReader(line))
		reader.LazyQuotes = true
		reader.FieldsPerRecord = -1
		row, parseErr := reader.Read()
		if parseErr != nil || len(row) < 2 {
			continue
		}
		if pid, convErr := strconv.Atoi(strings.TrimSpace(row[1])); convErr == nil {
			name := strings.TrimSpace(row[0])
			if name != "" {
				res[pid] = name
			}
			if len(row) >= 5 {
				digits := strings.Map(func(r rune) rune {
					if r >= '0' && r <= '9' {
						return r
					}
					return -1
				}, row[4])
				if kb, kErr := strconv.ParseInt(digits, 10, 64); kErr == nil {
					mem[pid] = kb
				}
			}
		}
	}
	return res, mem
}

func listUnixPorts(ctx context.Context) ([]PortEntry, error) {
	out, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "lsof",
		Executable: "lsof",
		Args:       []string{"-nP", "-iTCP", "-sTCP:LISTEN"},
	})
	if err == nil && strings.TrimSpace(out) != "" {
		entries := make([]PortEntry, 0)
		for i, line := range strings.Split(out, "\n") {
			if i == 0 {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 9 {
				continue
			}
			pid, _ := strconv.Atoi(fields[1])
			addr := fields[8]
			port := parsePortFromAddr(addr)
			if port > 0 && pid > 0 {
				entries = append(entries, PortEntry{
					Protocol:    "TCP",
					LocalAddr:   addr,
					Port:        port,
					State:       "LISTENING",
					PID:         pid,
					ProcessName: fields[0],
				})
			}
		}
		if len(entries) > 0 {
			return entries, nil
		}
	}
	// Linux 精简镜像常不预装 lsof，自动回退 ss -tulpn
	if runtime.GOOS == "linux" {
		if ssOut, ssErr := process.RunOneShot(ctx, process.StartOptions{
			Name:       "ss",
			Executable: "ss",
			Args:       []string{"-tulpn"},
		}); ssErr == nil && strings.TrimSpace(ssOut) != "" {
			return metrics.ParseLinuxSSListeningPorts(ssOut), nil
		}
	}
	return []PortEntry{}, nil
}

func parsePortFromAddr(addr string) int {
	idx := strings.LastIndex(addr, ":")
	if idx < 0 || idx+1 >= len(addr) {
		return 0
	}
	p, _ := strconv.Atoi(addr[idx+1:])
	return p
}

// KillProcessByPID 安全终止指定非系统关键进程（严禁终止 PID <= 4 或 MoteHalo 自身）。
func (r *Runtime) KillProcessByPID(ctx context.Context, pid int) error {
	if pid <= 4 || pid == os.Getpid() {
		return fmt.Errorf("%s", i18n.T("systools.forbidKillCoreOrSelf", pid))
	}
	if runtime.GOOS == "windows" {
		out, err := process.RunOneShot(ctx, process.StartOptions{
			Name:       "taskkill",
			Executable: "taskkill.exe",
			Args:       []string{"/PID", strconv.Itoa(pid), "/T", "/F"},
		})
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("systools.killPidFailed", pid, strings.TrimSpace(out)), err)
		}
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

// FlushDNS 刷新系统 DNS 缓存，使 Hosts 切换立即生效。
func (r *Runtime) FlushDNS(ctx context.Context) (string, error) {
	switch runtime.GOOS {
	case "windows":
		out, err := process.RunOneShot(ctx, process.StartOptions{
			Name:       "ipconfig-flushdns",
			Executable: "ipconfig.exe",
			Args:       []string{"/flushdns"},
		})
		if err != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("systools.flushDNSFailed"), err)
		}
		return strings.TrimSpace(out), nil
	case "darwin":
		_, _ = process.RunOneShot(ctx, process.StartOptions{
			Name:       "dscacheutil-flush",
			Executable: "/usr/bin/dscacheutil",
			Args:       []string{"-flushcache"},
		})
		return i18n.T("systools.flushDNSMac"), nil
	case "linux":
		if _, err := process.RunOneShot(ctx, process.StartOptions{
			Name:       "resolvectl-flush",
			Executable: "resolvectl",
			Args:       []string{"flush-caches"},
		}); err == nil {
			return i18n.T("systools.flushDNSLinux"), nil
		}
		return i18n.T("systools.flushDNSLinuxNone"), nil
	default:
		return i18n.T("systools.flushDNSNone"), nil
	}
}
