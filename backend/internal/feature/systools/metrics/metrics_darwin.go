//go:build darwin

package metrics

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/systools/locales"
)

type Collector struct {
	mu           sync.Mutex
	totalMemByte uint64
	prevRx       uint64
	prevTx       uint64
	prevSampleAt time.Time
	hasPrevNet   bool
	sessionRx    uint64
	sessionTx    uint64
}

func NewCollector() *Collector { return &Collector{} }

func (c *Collector) ensureTotalMem(ctx context.Context) uint64 {
	if c.totalMemByte > 0 {
		return c.totalMemByte
	}
	if out, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "sysctl-memsize",
		Executable: "/usr/sbin/sysctl",
		Args:       []string{"-n", "hw.memsize"},
	}); err == nil {
		if n, pErr := strconv.ParseUint(strings.TrimSpace(out), 10, 64); pErr == nil && n > 0 {
			c.totalMemByte = n
		}
	}
	return c.totalMemByte
}

func (c *Collector) ListAdapters() []NetworkAdapterInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "netstat-ibn",
		Executable: "/usr/sbin/netstat",
		Args:       []string{"-ibn"},
	})
	if err != nil {
		return []NetworkAdapterInfo{}
	}
	nics := parseDarwinNetstatIBN(out)
	res := make([]NetworkAdapterInfo, 0, len(nics))
	for _, n := range nics {
		res = append(res, NetworkAdapterInfo{
			Name:        n.name,
			Description: n.name,
			Up:          true,
			Physical:    !isUnixVirtualInterface(n.name),
		})
	}
	return res
}

func (c *Collector) Sample(adapterName string) contract.SystemMetricsSample {
	now := time.Now()
	sample := contract.SystemMetricsSample{
		AdapterName: adapterName,
		TimestampMs: now.UnixMilli(),
	}
	if sample.AdapterName == "" {
		sample.AdapterName = i18n.T("systools.autoAggregate")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	c.mu.Lock()
	defer c.mu.Unlock()

	if totalMem := c.ensureTotalMem(ctx); totalMem > 0 {
		if vmOut, err := process.RunOneShot(ctx, process.StartOptions{
			Name:       "vm-stat",
			Executable: "/usr/bin/vm_stat",
		}); err == nil {
			sample.MemUsedMB, sample.MemTotalMB, sample.MemPercent = parseDarwinVMStat(vmOut, totalMem)
		}
	}

	if psOut, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "ps-cpu",
		Executable: "/bin/ps",
		Args:       []string{"-A", "-o", "%cpu="},
	}); err == nil {
		var sum float64
		for _, line := range strings.Split(psOut, "\n") {
			if v, pErr := strconv.ParseFloat(strings.TrimSpace(line), 64); pErr == nil && v > 0 {
				sum += v
			}
		}
		cpus := float64(runtime.NumCPU())
		if cpus < 1 {
			cpus = 1
		}
		pct := sum / cpus
		if pct > 100 {
			pct = 100
		}
		sample.CPUPercent = pct
	}

	if netOut, err := process.RunOneShot(ctx, process.StartOptions{
		Name:       "netstat-ibn",
		Executable: "/usr/sbin/netstat",
		Args:       []string{"-ibn"},
	}); err == nil {
		nics := parseDarwinNetstatIBN(netOut)
		var rxSum, txSum uint64
		for _, n := range nics {
			// @i18n-ignore: legacy config sentinel
			if adapterName != "" && adapterName != "自动聚合" && adapterName != i18n.T("systools.autoAggregate") {
				if n.name != adapterName {
					continue
				}
			} else if isUnixVirtualInterface(n.name) {
				continue
			}
			rxSum += n.rx
			txSum += n.tx
		}
		if c.hasPrevNet {
			dt := now.Sub(c.prevSampleAt).Seconds()
			if dt > 0.05 {
				if rxSum >= c.prevRx {
					dRx := rxSum - c.prevRx
					sample.DownloadBps = float64(dRx) / dt
					c.sessionRx += dRx
				}
				if txSum >= c.prevTx {
					dTx := txSum - c.prevTx
					sample.UploadBps = float64(dTx) / dt
					c.sessionTx += dTx
				}
			}
		}
		c.prevRx = rxSum
		c.prevTx = txSum
		c.prevSampleAt = now
		c.hasPrevNet = true
		sample.SessionRxBytes = c.sessionRx
		sample.SessionTxBytes = c.sessionTx
	}

	return sample
}
