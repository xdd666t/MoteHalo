package tasks

import (
	"context"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// ResetDueGraceMs 为重置到期窗口的触发核验宽限期（与 live_quota 对齐）。
const ResetDueGraceMs = 20_000

// HostPort 约束 tasks 子包访问外层运行时所需的最小平台无关能力集。
type HostPort interface {
	AllPlugins() []spi.PlatformPlugin
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	RefreshAccount(ctx context.Context, platformID, accountID string, force bool) error
	NotifyPlatformChanged(platformID string)
	BroadcastProgress(ev spi.ProgressEvent)
}

// RefreshTarget 描述一次刷新任务的目标平台、账号 ID 与展示名称。
type RefreshTarget struct {
	Platform  string `json:"platform"`
	AccountID string `json:"accountId"`
	Label     string `json:"label,omitempty"`
}

// Key 返回平台与账号组成的唯一刷新标识键（小写平台 + ":" + 账号 ID）。
func (t RefreshTarget) Key() string {
	return strings.ToLower(strings.TrimSpace(t.Platform)) + ":" + strings.TrimSpace(t.AccountID)
}

// PartitionTargetsByVisibleOrder 按前端当前筛选可见顺序，将全部可刷新目标切分为「当前筛选可见」与「已筛选隐藏」两段。
func PartitionTargetsByVisibleOrder(allTargets []RefreshTarget, visibleKeys []string) (visible, hidden []RefreshTarget) {
	byKey := make(map[string]RefreshTarget, len(allTargets))
	for _, t := range allTargets {
		byKey[t.Key()] = t
	}
	seenVisible := make(map[string]struct{}, len(visibleKeys))
	for _, rawKey := range visibleKeys {
		k := strings.ToLower(strings.TrimSpace(rawKey))
		if k == "" {
			continue
		}
		if _, dup := seenVisible[k]; dup {
			continue
		}
		if t, ok := byKey[k]; ok {
			seenVisible[k] = struct{}{}
			visible = append(visible, t)
		}
	}
	for _, t := range allTargets {
		if _, ok := seenVisible[t.Key()]; !ok {
			hidden = append(hidden, t)
		}
	}
	return visible, hidden
}

func wakeChan(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}
