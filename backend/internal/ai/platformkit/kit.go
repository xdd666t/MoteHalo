package platformkit

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

// PercentTaskbarSpec 描述单主指标百分比型平台的任务栏配额胶囊格式化参数（零平台硬编码）。
type PercentTaskbarSpec struct {
	ShortName      string
	PrimaryLabel   string
	RemainingPct   float64
	HasUsage       bool
	Unlimited      bool
	AlertThreshold int
}

// FormatPercentTaskbarQuota 统一渲染标准单指标百分比型平台的任务栏配额胶囊，消除各平台 exports_ext 重复样板。
func FormatPercentTaskbarQuota(base contract.TaskbarAIPlatformQuota, spec PercentTaskbarSpec) contract.TaskbarAIPlatformQuota {
	item := base
	item.ShortName = spec.ShortName
	item.PrimaryLabel = spec.PrimaryLabel
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	threshold := spec.AlertThreshold
	if threshold <= 0 {
		threshold = 20
	}
	if spec.Unlimited {
		item.Unlimited = true
		item.PrimaryPct = 100
		item.PrimaryText = "MAX"
		return item
	}
	if spec.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(int(math.Round(spec.RemainingPct)))
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < threshold
	}
	return item
}

// BaseCockpitExportItem 构建第三方 Cockpit 兼容导出条目的公共基础字段，避免 14 个平台重复拼接。
func BaseCockpitExportItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, map[string]any) {
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":         acc.ID,
		"email":      acc.Identity,
		"created_at": acc.CreatedAt / 1000,
		"last_used":  acc.LastUsedAt / 1000,
	}
	if at := hostenv.FirstString(cm, "accessToken", "access_token"); at != "" {
		item["access_token"] = at
	}
	if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
		item["refresh_token"] = rt
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	return item, cm
}

// IsTokenExpiringSoon 判断毫秒时间戳令牌是否已进入保活续期窗口（leadMs 内或已过期）。
func IsTokenExpiringSoon(expiresAtMs, nowMs, leadMs int64) bool {
	if expiresAtMs <= 0 {
		return false
	}
	return expiresAtMs-nowMs <= leadMs
}

// UnsealCredentialsMap 解密账号凭据 JSON 为通用键值表（空凭据或解密失败返回 nil）。
func UnsealCredentialsMap(host spi.HostServices, sealed string) map[string]any {
	if host == nil || strings.TrimSpace(sealed) == "" {
		return nil
	}
	return hostenv.UnsealJSONMap(host, sealed)
}

// NormalizeJSONSettings 通用 JSON 平台配置归一化：解码用户覆盖值并与默认值合并回写。
func NormalizeJSONSettings[T any](raw json.RawMessage, defaults func() T, sanitize func(*T)) json.RawMessage {
	cfg := defaults()
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	if sanitize != nil {
		sanitize(&cfg)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return out
}
