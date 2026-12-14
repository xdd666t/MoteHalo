//go:build !windows

package wininspect

import "time"

// ProcessMetricsEntry 描述跨平台进程指标快照结构（Windows 原生加速路径使用）。
type ProcessMetricsEntry struct {
	PID             uint32
	PPID            uint32
	Name            string
	LowerName       string
	Threads         uint32
	Handles         uint32
	CreateTime100ns int64
	KernelTime100ns int64
	UserTime100ns   int64
	WorkingSetBytes uint64
	PrivateBytes    uint64
}

// InvalidateProcessSnapshotCache 非 Windows 平台空实现。
func InvalidateProcessSnapshotCache() {}

// SnapshotProcessMetrics 非 Windows 平台空实现。
func SnapshotProcessMetrics(_ time.Duration) []ProcessMetricsEntry {
	return nil
}
