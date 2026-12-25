package systools

import (
	"context"
	"os"
	"runtime"
	"testing"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
)

func TestRadarHelpersAndProcessGrouping(t *testing.T) {
	if got := DetectTunAdapterName([]NetworkAdapterInfo{
		{Name: "WLAN", Description: "Intel Wi-Fi 6", Up: true, Physical: true},
		{Name: "Mihomo", Description: "Wintun Userspace Tunnel", Up: true, Physical: false},
	}); got != "Mihomo" {
		t.Fatalf("expected Mihomo tun adapter, got %q", got)
	}

	if n := CountHostsRules("# comment\n\n127.0.0.1 a.local\n127.0.0.1 b.local # inline\n"); n != 2 {
		t.Fatalf("expected 2 hosts rules, got %d", n)
	}

	up, down := ComputePeakSpeeds([]contract.SystemMetricsSample{
		{UploadBps: 1200, DownloadBps: 5000},
		{UploadBps: 9800, DownloadBps: 3200},
	})
	if up != 9800 || down != 5000 {
		t.Fatalf("unexpected peaks: up=%v down=%v", up, down)
	}

	if !IsProtectedSystemProcess(4, "System") {
		t.Fatalf("PID 4 must be protected")
	}
	if !IsProtectedSystemProcess(os.Getpid(), "test.exe") {
		t.Fatalf("current process PID must be protected")
	}
	if !IsProtectedSystemProcess(1234, "explorer.exe") {
		t.Fatalf("explorer.exe must be protected")
	}
	if !IsProtectedSystemProcess(888, "svchost.exe") {
		t.Fatalf("svchost.exe must be protected")
	}
	if IsProtectedSystemProcess(99999, "node.exe") {
		t.Fatalf("node.exe should not be protected")
	}

	ports := markProtectedPorts([]PortEntry{
		{Protocol: "TCP", Port: 135, PID: 888, ProcessName: "svchost.exe"},
		{Protocol: "TCP", Port: 445, PID: 4, ProcessName: "System"},
		{Protocol: "TCP", Port: 5173, PID: 23456, ProcessName: "node.exe"},
		{Protocol: "TCP", Port: 9999, PID: os.Getpid(), ProcessName: "custom.exe"},
	})
	if !ports[0].Protected || !ports[1].Protected || !ports[3].Protected {
		t.Fatalf("expected svchost/System/self port entries to be marked protected: %+v", ports)
	}
	if ports[2].Protected {
		t.Fatalf("expected node.exe port entry not to be protected: %+v", ports[2])
	}

	items := []RawProcessSample{
		{PID: 1001, Name: "chrome.exe", CPUPercent: 4.5, MemoryMB: 420},
		{PID: 1002, Name: "chrome.exe", CPUPercent: 2.0, MemoryMB: 680},
		{PID: 2001, Name: "node.exe", CPUPercent: 18.0, MemoryMB: 180},
		{PID: 3001, Name: "explorer.exe", CPUPercent: 1.0, MemoryMB: 110},
	}

	byMem := GroupAndSortProcesses(items, "mem", 10)
	if len(byMem) != 3 || byMem[0].Name != "chrome.exe" || byMem[0].Count != 2 || byMem[0].MemoryMB != 1100 || byMem[0].PrimaryPID != 1002 {
		t.Fatalf("unexpected mem grouping: %+v", byMem)
	}
	byCPU := GroupAndSortProcesses(items, "cpu", 10)
	if len(byCPU) != 3 || byCPU[0].Name != "node.exe" || byCPU[0].CPUPercent != 18.0 {
		t.Fatalf("unexpected cpu grouping: %+v", byCPU)
	}
	if !byCPU[2].Protected {
		t.Fatalf("expected explorer.exe group to be marked protected: %+v", byCPU[2])
	}
}

func TestRuntimeRadarSnapshots(t *testing.T) {
	paths, err := foundation.ResolveAppPaths(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveAppPaths failed: %v", err)
	}
	rt := NewRuntime(paths, nil, logging.NewLogger(64), nil)
	defer func() { _ = rt.Shutdown(context.Background()) }()

	netSnap := rt.NetworkRadarSnapshot()
	if netSnap.UpdatedAtMs <= 0 {
		t.Fatalf("expected populated network radar timestamp")
	}

	perfSnap := rt.PerfRadarSnapshot("cpu")
	if perfSnap.LogicalCores != runtime.NumCPU() || perfSnap.SortBy != "cpu" {
		t.Fatalf("unexpected perf radar snapshot: %+v", perfSnap)
	}
	if runtime.GOOS == "windows" {
		if len(perfSnap.PerCoreCPU) == 0 || perfSnap.TotalProcesses == 0 || len(perfSnap.Disks) == 0 {
			t.Fatalf("expected live windows perf telemetry, got cores=%d procs=%d disks=%d", len(perfSnap.PerCoreCPU), perfSnap.TotalProcesses, len(perfSnap.Disks))
		}
	}
}
