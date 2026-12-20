//go:build !windows && !darwin && !linux

package metrics

import (
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/systools/locales"
)

type Collector struct{}

func NewCollector() *Collector { return &Collector{} }

func (c *Collector) ListAdapters() []NetworkAdapterInfo {
	return []NetworkAdapterInfo{}
}

func (c *Collector) Sample(adapterName string) contract.SystemMetricsSample {
	if adapterName == "" {
		adapterName = i18n.T("systools.autoAggregate")
	}
	return contract.SystemMetricsSample{
		AdapterName: adapterName,
		TimestampMs: time.Now().UnixMilli(),
	}
}
