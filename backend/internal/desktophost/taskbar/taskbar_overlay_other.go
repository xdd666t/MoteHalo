//go:build !windows && !darwin && !linux

package taskbar

import (
	"sync"

	"motehalo/backend/internal/core/contract"
)

// TaskbarOverlayManager 在非 Windows 平台提供安全的无头占位实现。
type TaskbarOverlayManager struct {
	mu     sync.Mutex
	cfg    contract.TaskbarMonitorConfig
	sample contract.SystemMetricsSample
	quota  contract.TaskbarAIQuotaSnapshot
}

func NewTaskbarOverlayManager(_ bool) *TaskbarOverlayManager {
	return &TaskbarOverlayManager{
		cfg: contract.DefaultTaskbarMonitorConfig(),
	}
}

func (m *TaskbarOverlayManager) State() contract.TaskbarMonitorState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return contract.TaskbarMonitorState{
		Config:    m.cfg,
		Visible:   false,
		Supported: false,
	}
}

func (m *TaskbarOverlayManager) ApplyConfig(cfg contract.TaskbarMonitorConfig) (contract.TaskbarMonitorState, error) {
	m.mu.Lock()
	m.cfg = contract.NormalizeTaskbarMonitorConfig(cfg)
	m.mu.Unlock()
	return m.State(), nil
}

func (m *TaskbarOverlayManager) NotifyNativeReady() {}

func (m *TaskbarOverlayManager) PushSample(sample contract.SystemMetricsSample) {
	m.mu.Lock()
	m.sample = sample
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) PushAIQuota(snap contract.TaskbarAIQuotaSnapshot) {
	m.mu.Lock()
	m.quota = snap
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SelectPlatform(_ string)                                  {}
func (m *TaskbarOverlayManager) SetPlatformSelectedCallback(_ func(platform string))       {}

func (m *TaskbarOverlayManager) SetConfigChangedCallback(_ func(contract.TaskbarMonitorConfig))         {}
func (m *TaskbarOverlayManager) SetOpenSettingsCallback(_ func())                                       {}
func (m *TaskbarOverlayManager) AttachSharedTrayController(_ SharedTrayHost)                           {}
func (m *TaskbarOverlayManager) SetQuotaMenuProvider(_ func() contract.TrayContribution)                {}
func (m *TaskbarOverlayManager) SetTrayActionHandler(_ func(actionID string))                           {}
func (m *TaskbarOverlayManager) SetOpenPopoverCallback(_ func(contract.TaskbarAnchorRect, contract.TaskbarPopoverTarget)) {}
func (m *TaskbarOverlayManager) Close()                                                                 {}
