//go:build linux

package metrics

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/systools/locales"
)

type Collector struct {
	mu           sync.Mutex
	prevCPU      linuxCPUStat
	hasPrevCPU   bool
	prevRx       uint64
	prevTx       uint64
	prevSampleAt time.Time
	hasPrevNet   bool
	sessionRx    uint64
	sessionTx    uint64
}

func NewCollector() *Collector { return &Collector{} }

func (c *Collector) ListAdapters() []NetworkAdapterInfo {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return []NetworkAdapterInfo{}
	}
	nics := parseLinuxProcNetDev(string(raw))
	out := make([]NetworkAdapterInfo, 0, len(nics))
	for _, n := range nics {
		out = append(out, NetworkAdapterInfo{
			Name:        n.name,
			Description: n.name,
			Up:          true,
			Physical:    !isUnixVirtualInterface(n.name),
		})
	}
	return out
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

	c.mu.Lock()
	defer c.mu.Unlock()

	if rawCPU, err := os.ReadFile("/proc/stat"); err == nil {
		if cur, ok := parseLinuxProcStatCPU(string(rawCPU)); ok {
			if c.hasPrevCPU && cur.total > c.prevCPU.total {
				dTotal := float64(cur.total - c.prevCPU.total)
				dIdle := float64(cur.idle - c.prevCPU.idle)
				sample.CPUPercent = (1.0 - dIdle/dTotal) * 100.0
				if sample.CPUPercent < 0 {
					sample.CPUPercent = 0
				} else if sample.CPUPercent > 100 {
					sample.CPUPercent = 100
				}
			}
			c.prevCPU = cur
			c.hasPrevCPU = true
		}
	}

	if rawMem, err := os.ReadFile("/proc/meminfo"); err == nil {
		sample.MemUsedMB, sample.MemTotalMB, sample.MemPercent = parseLinuxMemInfo(string(rawMem))
	}

	if rawUp, err := os.ReadFile("/proc/uptime"); err == nil {
		if fields := strings.Fields(string(rawUp)); len(fields) > 0 {
			if f, fErr := strconv.ParseFloat(fields[0], 64); fErr == nil && f > 0 {
				sample.UptimeSec = uint64(f)
			}
		}
	}

	if rawNet, err := os.ReadFile("/proc/net/dev"); err == nil {
		nics := parseLinuxProcNetDev(string(rawNet))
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
