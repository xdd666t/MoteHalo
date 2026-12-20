package revproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
)

type cliProxyCodexAuthFile = gateway.CodexAuthFile

type syncedAuthRef struct {
	AccountID        string
	AccountLabel     string
	FileName         string
	LocalAuthManaged bool
	AccessTokenHash  string
}

func (m *Manager) shouldStripProxyRefreshToken(cfg Config, acc spi.StoredAccount, creds proto.Credentials, activatingBound bool) bool {
	boundID := strings.TrimSpace(cfg.BoundOAuthAccountID)
	if (cfg.ActiveMode || activatingBound) && boundID != "" && acc.ID == boundID {
		return true
	}
	if m.deps.IsRefreshTokenOwnedByLocal != nil && strings.TrimSpace(creds.RefreshToken) != "" {
		return m.deps.IsRefreshTokenOwnedByLocal(creds.RefreshToken)
	}
	return false
}

func authDirForRoot(rootDir string) string {
	return filepath.Join(rootDir, "auth")
}

func isEligibleForProxy(acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials) (bool, string) {
	if strings.EqualFold(pl.AuthMode, "apikey") {
		return false, i18n.T("codex.proxyAPIKeyUnsupported")
	}
	if reauth, revoked, reason := proto.EffectiveAuthIssue(acc, pl); reauth || revoked {
		return false, spi.NonEmptyOr(reason, i18n.T("codex.proxyAuthExpired"))
	}
	if pl.DeviceRestricted {
		return false, spi.NonEmptyOr(pl.DeviceRestrictedReason, i18n.T("codex.proxyDeviceLimited"))
	}
	if strings.TrimSpace(creds.AccessToken) == "" && strings.TrimSpace(creds.RefreshToken) == "" {
		return false, i18n.T("codex.proxyMissingOAuthCreds")
	}
	return true, ""
}

func (m *Manager) buildPoolCandidates(accs []spi.StoredAccount, nowMs int64) []policy.PoolCandidate {
	out := make([]policy.PoolCandidate, 0, len(accs))
	for _, acc := range accs {
		pl := proto.DecodePayload(acc)
		creds := proto.Credentials{}
		if m.deps.OpenCredentials != nil {
			creds = m.deps.OpenCredentials(acc)
		}
		ok, _ := isEligibleForProxy(acc, pl, creds)
		q := proto.DecodeQuota(acc)
		if q == nil {
			q = &proto.Quota{}
		}
		hasH, hPct, hasW, wPct := proto.EffectiveQuota(q, nowMs)
		out = append(out, policy.PoolCandidate{
			AccountID: acc.ID,
			GroupID:   acc.GroupID,
			PlanType:  pl.PlanType,
			Eligible:  ok,
			HasHourly: hasH,
			HourlyPct: hPct,
			HasWeekly: hasW,
			WeeklyPct: wPct,
		})
	}
	return out
}

// syncWhitelistAuthFiles 按手动白名单或智能自动号池规则及实时配额动态权重，
// 将有效健康的 Codex OAuth 账号热同步到 CLIProxyAPI auth-dir，仅重写变更文件以减少无谓重载。
func (m *Manager) syncWhitelistAuthFiles(ctx context.Context, cfg Config) (map[string]syncedAuthRef, int, error) {
	return m.syncWhitelistAuthFilesWithOptions(ctx, cfg, false)
}

func (m *Manager) syncWhitelistAuthFilesWithOptions(ctx context.Context, cfg Config, activatingBound bool) (map[string]syncedAuthRef, int, error) {
	root := m.store.RootDir()
	if root == "" {
		return nil, 0, errors.New(i18n.T("codex.proxyDataDirNotConfigured"))
	}
	authDir := authDirForRoot(root)
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		return nil, 0, err
	}
	// 先回采 CLIProxyAPI 已轮转的最新 Token 与本机官方 auth.json，防止覆盖掉更新的凭据。
	m.syncBackRotatedTokens(ctx)
	if m.deps.SyncLocalAuthority != nil {
		m.deps.SyncLocalAuthority(ctx)
	}

	accs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, 0, err
	}
	decisions := policy.EvaluatePool(m.buildPoolCandidates(accs, time.Now().UnixMilli()), cfg.WhitelistAccountIDs, cfg.PoolPolicy, cfg.Options)

	refs := make(map[string]syncedAuthRef)
	keptFiles := make(map[string]bool)
	for _, acc := range accs {
		dec := decisions[acc.ID]
		if !dec.InPool || dec.HardProtected {
			continue
		}
		fileName, ref, raw, ok := m.buildSyncedAuthEntry(cfg, acc, dec, activatingBound)
		if !ok {
			continue
		}
		targetPath := filepath.Join(authDir, fileName)
		if prevRaw, rErr := os.ReadFile(targetPath); rErr != nil || !bytes.Equal(prevRaw, raw) {
			if wErr := persistence.AtomicWriteFile(targetPath, raw, 0o600); wErr != nil {
				return nil, 0, wErr
			}
		}
		keptFiles[fileName] = true
		refs[fileName] = ref
	}
	if err := gateway.PruneRemovedAuthFiles(authDir, keptFiles); err != nil {
		return nil, 0, err
	}

	m.mu.Lock()
	m.syncedAuthRefs = refs
	m.mu.Unlock()
	return refs, len(refs), nil
}

func (m *Manager) buildSyncedAuthEntry(
	cfg Config,
	acc spi.StoredAccount,
	dec policy.PoolDecision,
	activatingBound bool,
) (string, syncedAuthRef, []byte, bool) {
	pl, creds := proto.DecodePayload(acc), m.deps.OpenCredentials(acc)
	if ok, _ := isEligibleForProxy(acc, pl, creds); !ok {
		return "", syncedAuthRef{}, nil, false
	}
	fileName := gateway.AuthFileNameForAccount(acc.ID, spi.NonEmptyOr(acc.Identity, acc.DisplayName), pl.PlanType)
	stripRT := m.shouldStripProxyRefreshToken(cfg, acc, creds, activatingBound)
	refreshToken := strings.TrimSpace(creds.RefreshToken)
	if stripRT {
		// 本机官方 Codex 客户端正持有该账号，由官方客户端作为唯一刷新源，反代侧仅消费 access_token。
		refreshToken = ""
	}
	raw, err := gateway.MarshalCodexAuthFile(gateway.CodexAuthFileInput{
		Weight: dec.EffectiveWeight, Priority: dec.EffectivePriority, WebSockets: cfg.Options.UpstreamWebSockets,
		IDToken: creds.IDToken, AccessToken: creds.AccessToken, RefreshToken: refreshToken,
		AccountID: pl.AccountID, Email: acc.Identity, ExpUnix: hostenv.JWTExpUnix(creds.AccessToken),
		TokenUpdatedAt: pl.TokenUpdatedAt, PlanType: pl.PlanType, ProxyURL: m.resolveEffectiveProxyURL(acc.ID),
	})
	if err != nil {
		return "", syncedAuthRef{}, nil, false
	}
	return fileName, syncedAuthRef{
		AccountID: acc.ID, AccountLabel: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		FileName: fileName, LocalAuthManaged: stripRT, AccessTokenHash: gateway.HashAccessToken(creds.AccessToken),
	}, raw, true
}

// syncLocalAuthorityToPool 将本机官方 auth.json 更新后的 access_token 单向热推给已剥离 refresh_token 的号池副本。
func (m *Manager) syncLocalAuthorityToPool(ctx context.Context) {
	if !m.IsRunning() || m.deps.Svc.Store == nil {
		return
	}
	localUpdated := false
	if m.deps.SyncLocalAuthority != nil {
		localUpdated = m.deps.SyncLocalAuthority(ctx)
	}
	if !localUpdated && !m.hasStaleLocalManagedAuth(ctx) {
		return
	}
	_, _, _ = m.syncWhitelistAuthFiles(ctx, m.store.GetConfig(m.deps.Svc.Host))
}

func (m *Manager) hasStaleLocalManagedAuth(ctx context.Context) bool {
	if m.deps.Svc.Store == nil || m.deps.OpenCredentials == nil {
		return false
	}
	m.mu.Lock()
	refs := maps.Clone(m.syncedAuthRefs)
	m.mu.Unlock()
	for _, ref := range refs {
		if !ref.LocalAuthManaged {
			continue
		}
		acc, found, err := m.deps.Svc.Store.GetAccount(ctx, ref.AccountID)
		if err != nil || !found {
			continue
		}
		if gateway.HashAccessToken(m.deps.OpenCredentials(acc).AccessToken) != ref.AccessTokenHash {
			return true
		}
	}
	return false
}

// syncBackRotatedTokens 将 CLIProxyAPI 运行期间自动刷新的 OpenAI Token 回写到 MoteHalo 加密账号库。
func (m *Manager) syncBackRotatedTokens(ctx context.Context) int {
	root := m.store.RootDir()
	if m.deps.Svc.Store == nil || m.deps.OpenCredentials == nil || m.deps.SealCredentials == nil || root == "" {
		return 0
	}
	m.mu.Lock()
	refs := maps.Clone(m.syncedAuthRefs)
	m.mu.Unlock()
	if len(refs) == 0 {
		return 0
	}
	authDir, updatedCount := authDirForRoot(root), 0
	for fileName, ref := range refs {
		if ref.LocalAuthManaged {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(authDir, fileName))
		var disk cliProxyCodexAuthFile
		if err != nil || len(raw) == 0 || json.Unmarshal(raw, &disk) != nil || strings.TrimSpace(disk.AccessToken) == "" {
			continue
		}
		acc, found, gErr := m.deps.Svc.Store.GetAccount(ctx, ref.AccountID)
		if gErr != nil || !found {
			continue
		}
		pl, cur := proto.DecodePayload(acc), m.deps.OpenCredentials(acc)
		diskRefTs := hostenv.ParseTimestampMs(disk.LastRefresh) / 1000
		if !proto.ShouldAdoptLocalSnapshot(disk.AccessToken, disk.RefreshToken, diskRefTs, cur.AccessToken, cur.RefreshToken, pl.TokenUpdatedAt) {
			continue
		}
		cur.AccessToken = strings.TrimSpace(disk.AccessToken)
		cur.RefreshToken = spi.NonEmptyOr(strings.TrimSpace(disk.RefreshToken), cur.RefreshToken)
		cur.IDToken = spi.NonEmptyOr(strings.TrimSpace(disk.IDToken), cur.IDToken)
		proto.SyncAdoptedTokenIdentity(&pl, cur, disk.AccountID)
		pl.TokenRevoked = false
		pl.TokenGeneration++
		pl.TokenUpdatedAt = max(diskRefTs, time.Now().Unix())
		sealed := m.deps.SealCredentials(cur)
		mut := spi.AccountMutation{
			CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
			RequiresReauth: hostenv.BoolPtr(false), ReauthReason: hostenv.StrPtr(""),
		}
		if _, aErr := m.deps.Svc.Store.ApplyAccountMutation(ctx, acc.ID, mut); aErr == nil {
			updatedCount++
		}
	}
	return updatedCount
}
