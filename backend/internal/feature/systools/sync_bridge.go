package systools

import (
	"context"
	"reflect"
	"sort"
	"strings"

	"motehalo/backend/internal/core/contract"
)

// ExportTaskbarConfig 返回规范化后的任务栏监控配置副本（剥离本机网卡名与屏幕坐标），用于跨机 WebDAV 同步与本地备份。
func (r *Runtime) ExportTaskbarConfig() contract.TaskbarMonitorConfig {
	r.mu.RLock()
	cfg := r.taskbarCfg
	r.mu.RUnlock()
	cfg.AiPlatforms = append([]string(nil), cfg.AiPlatforms...)
	norm := contract.NormalizeTaskbarMonitorConfig(cfg)
	// 本机硬件网卡名与显示器悬浮坐标仅限本机生效，严禁跨机同步
	norm.AdapterName = ""
	norm.FloatX = 0
	norm.FloatY = 0
	return norm
}

// DiffTaskbarConfig 预测任务栏监控配置的同步差异（忽略本机网卡名与悬浮坐标）。
func (r *Runtime) DiffTaskbarConfig(incoming contract.TaskbarMonitorConfig) (updated, keptLocal int) {
	local := r.ExportTaskbarConfig()
	normIn := contract.NormalizeTaskbarMonitorConfig(incoming)
	normIn.AdapterName = ""
	normIn.FloatX = 0
	normIn.FloatY = 0
	if reflect.DeepEqual(local, normIn) {
		return 0, 1
	}
	return 1, 0
}

// ApplyTaskbarConfig 应用同步或备份还原的任务栏监控配置并持久化与实时刷新（始终保留目标机本机网卡与悬浮坐标）。
func (r *Runtime) ApplyTaskbarConfig(ctx context.Context, incoming contract.TaskbarMonitorConfig, _ string) error {
	normIn := contract.NormalizeTaskbarMonitorConfig(incoming)
	r.mu.RLock()
	localRaw := r.taskbarCfg
	r.mu.RUnlock()
	normIn.AdapterName = localRaw.AdapterName
	normIn.FloatX = localRaw.FloatX
	normIn.FloatY = localRaw.FloatY
	_, err := r.SetTaskbarConfig(ctx, normIn)
	return err
}

// ExportHostsProfiles 返回按稳定 ID 排序后的 Hosts 方案库副本，用于跨机 WebDAV 同步。
func (r *Runtime) ExportHostsProfiles() []HostsProfile {
	r.mu.RLock()
	out := make([]HostsProfile, len(r.hostsProfiles))
	copy(out, r.hostsProfiles)
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func hostsProfileMatchKey(p HostsProfile) string {
	if strings.TrimSpace(p.ID) != "" {
		return "id:" + strings.TrimSpace(p.ID)
	}
	return "name:" + strings.ToLower(strings.TrimSpace(p.Name))
}

// DiffHostsProfiles 预测合并或完整覆盖模式下的 Hosts 方案变更计数。
func (r *Runtime) DiffHostsProfiles(incoming []HostsProfile, mode string) (added, updated, keptLocal, removed int) {
	r.mu.RLock()
	local := make([]HostsProfile, len(r.hostsProfiles))
	copy(local, r.hostsProfiles)
	r.mu.RUnlock()

	isReplace := strings.EqualFold(strings.TrimSpace(mode), "replace")
	localMap := make(map[string]HostsProfile, len(local))
	for _, p := range local {
		localMap[hostsProfileMatchKey(p)] = p
	}
	seenRemote := make(map[string]struct{}, len(incoming))
	for _, p := range incoming {
		k := hostsProfileMatchKey(p)
		seenRemote[k] = struct{}{}
		cur, exists := localMap[k]
		if !exists {
			added++
		} else if isReplace || p.UpdatedAt > cur.UpdatedAt {
			updated++
		} else {
			keptLocal++
		}
	}
	if isReplace {
		for k := range localMap {
			if _, ok := seenRemote[k]; !ok {
				removed++
			}
		}
	} else {
		for k := range localMap {
			if _, ok := seenRemote[k]; !ok {
				keptLocal++
			}
		}
	}
	return added, updated, keptLocal, removed
}

// ApplyHostsProfiles 执行合并或完整覆盖同步，并持久化方案库（不静默改动系统 hosts 文件）。
func (r *Runtime) ApplyHostsProfiles(ctx context.Context, incoming []HostsProfile, mode string) (added, updated, keptLocal, removed int, err error) {
	added, updated, keptLocal, removed = r.DiffHostsProfiles(incoming, mode)
	isReplace := strings.EqualFold(strings.TrimSpace(mode), "replace")

	r.mu.Lock()
	if isReplace {
		r.hostsProfiles = append([]HostsProfile(nil), incoming...)
	} else {
		idxByKey := make(map[string]int, len(r.hostsProfiles))
		for i, p := range r.hostsProfiles {
			idxByKey[hostsProfileMatchKey(p)] = i
		}
		for _, p := range incoming {
			k := hostsProfileMatchKey(p)
			if idx, ok := idxByKey[k]; ok {
				if p.UpdatedAt > r.hostsProfiles[idx].UpdatedAt {
					r.hostsProfiles[idx] = p
				}
			} else {
				idxByKey[k] = len(r.hostsProfiles)
				r.hostsProfiles = append(r.hostsProfiles, p)
			}
		}
	}
	err = r.saveHostsProfilesLocked(ctx)
	r.mu.Unlock()
	return added, updated, keptLocal, removed, err
}
