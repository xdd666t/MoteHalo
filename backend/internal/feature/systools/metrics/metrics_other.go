//go:build !windows && !darwin && !linux

package metrics

import (
	"time"

	"motehalo/backend/internal/core/contract"
)

type Collector struct{}

func NewCollector() *Collector { return &Collector{} }

func (c *Collector) ListAdapters() []NetworkAdapterInfo {
	return []NetworkAdapterInfo{}
}

func (c *Collector) Sample(adapterName string) contract.SystemMetricsSample {
	if adapterName == "" {
		adapterName = "自动聚合"
	}
	return contract.SystemMetricsSample{
		AdapterName: adapterName,
		TimestampMs: time.Now().UnixMilli(),
	}
}
