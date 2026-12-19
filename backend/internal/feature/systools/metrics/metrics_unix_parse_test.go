package metrics

import "testing"

func TestUnixMetricsAndPortsParsers(t *testing.T) {
	s1, ok1 := parseLinuxProcStatCPU("cpu  100 0 50 850 0 0 0 0 0 0\ncpu0 50 0 25 425 0 0 0 0 0 0\n")
	if !ok1 || s1.total != 1000 || s1.idle != 850 {
		t.Fatalf("parseLinuxProcStatCPU failed: %+v ok=%v", s1, ok1)
	}

	usedMB, totalMB, pct := parseLinuxMemInfo("MemTotal:       16384000 kB\nMemFree:         2048000 kB\nMemAvailable:    8192000 kB\n")
	if totalMB != 16000 || usedMB != 8000 || pct < 49.9 || pct > 50.1 {
		t.Fatalf("parseLinuxMemInfo mismatch: used=%d total=%d pct=%.2f", usedMB, totalMB, pct)
	}

	nics := parseLinuxProcNetDev("Inter-|   Receive\n face |bytes\n    lo: 100 1 0 0 0 0 0 0 100 1\n  eth0: 1048576 10 0 0 0 0 0 0 524288 5\n")
	if len(nics) != 1 || nics[0].name != "eth0" || nics[0].rx != 1048576 || nics[0].tx != 524288 {
		t.Fatalf("parseLinuxProcNetDev mismatch: %+v", nics)
	}

	mUsed, mTotal, mPct := parseDarwinVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages active: 262144.\nPages wired down: 131072.\nPages occupied by compressor: 131072.\n", 16*1024*1024*1024)
	if mTotal != 16384 || mUsed != 8192 || mPct < 49.9 || mPct > 50.1 {
		t.Fatalf("parseDarwinVMStat mismatch: used=%d total=%d pct=%.2f", mUsed, mTotal, mPct)
	}

	macNics := parseDarwinNetstatIBN("Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll\n" +
		"en0   1500  <Link#6>      aa:bb:cc:dd:ee:ff    100     0    2097152       50     0    1048576     0\n" +
		"lo0   16384 <Link#1>                            10     0       1000       10     0       1000     0\n")
	if len(macNics) != 1 || macNics[0].name != "en0" || macNics[0].rx != 2097152 || macNics[0].tx != 1048576 {
		t.Fatalf("parseDarwinNetstatIBN mismatch: %+v", macNics)
	}

	ports := ParseLinuxSSListeningPorts(`tcp   LISTEN 0 128 127.0.0.1:18180 0.0.0.0:* users:(("motehalo-desktop",pid=4321,fd=9))`)
	if len(ports) != 1 || ports[0].Port != 18180 || ports[0].PID != 4321 || ports[0].ProcessName != "motehalo-desktop" {
		t.Fatalf("ParseLinuxSSListeningPorts mismatch: %+v", ports)
	}
}
