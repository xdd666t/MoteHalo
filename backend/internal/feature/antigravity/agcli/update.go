package agcli

import (
	"context"
	"errors"
	"time"

	"motehalo/backend/internal/feature/antigravity/proto"
)

const agyLatestCacheTTL = 5 * time.Minute

// CompareVersionTriplets 比较两个 [major, minor, patch] 版本三元组（a > b 返回 1）。
func CompareVersionTriplets(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

// IsVersionNewer 判断 candidate 版本号是否严格高于 current 版本号。
func IsVersionNewer(current, candidate string) bool {
	_, candParsed, candOK := ParseVersion([]byte(candidate))
	if !candOK {
		return false
	}
	_, curParsed, curOK := ParseVersion([]byte(current))
	if !curOK {
		return true
	}
	return CompareVersionTriplets(candParsed, curParsed) > 0
}

func (m *Manager) recordLatestVersion(ver string) {
	if ver == "" {
		return
	}
	m.latestMu.Lock()
	m.latestVerCache = ver
	m.latestCheckedAt = time.Now()
	m.latestMu.Unlock()
}

// LatestInfo 返回已缓存的官方最新 agy 版本号与检查时间戳（毫秒）。
func (m *Manager) LatestInfo() (string, int64) {
	m.latestMu.Lock()
	defer m.latestMu.Unlock()
	if m.latestCheckedAt.IsZero() {
		return m.latestVerCache, 0
	}
	return m.latestVerCache, m.latestCheckedAt.UnixMilli()
}

// CheckLatestUpdate 查询官方最新 agy CLI 清单版本，非强制模式复用 5 分钟 TTL 缓存。
func (m *Manager) CheckLatestUpdate(ctx context.Context, force bool) (string, int64, error) {
	if !force {
		m.latestMu.Lock()
		fresh := m.latestVerCache != "" && !m.latestCheckedAt.IsZero() && time.Since(m.latestCheckedAt) < agyLatestCacheTTL
		ver, checkedAt := m.latestVerCache, m.latestCheckedAt.UnixMilli()
		m.latestMu.Unlock()
		if fresh {
			return ver, checkedAt, nil
		}
	}
	slug := platformManifestSlug()
	if slug == "" {
		return "", 0, errors.New("ANTIGRAVITY_CLI_UNSUPPORTED_PLATFORM")
	}
	client := m.buildInstallHTTPClient()
	manifest, _, detail := m.fetchReleaseManifest(ctx, client, slug)
	if detail != "" {
		return "", 0, errors.New(detail)
	}
	m.recordLatestVersion(manifest.Version)
	ver, checkedAt := m.LatestInfo()
	return ver, checkedAt, nil
}

// StartCLIUpgradeToLatest 启动官方 agy CLI 升级至最新版本（即使本机已满足最低兼容版本也会检查并原子更新）。
func (m *Manager) StartCLIUpgradeToLatest() (proto.AgyCLIInstallStatus, error) {
	return m.startInstallJob(true)
}
