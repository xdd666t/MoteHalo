package revproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/revproxy/policy"
)

type cliProxyCodexAuthFile struct {
	Weight       int    `json:"weight,omitempty"`
	Priority     int    `json:"priority,omitempty"`
	WebSockets   bool   `json:"websockets,omitempty"`
	Type         string `json:"type"`
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
	Email        string `json:"email"`
	Expired      string `json:"expired"`
	LastRefresh  string `json:"last_refresh"`
	PlanType     string `json:"plan_type,omitempty"`
	ProxyURL     string `json:"proxy_url,omitempty"`
}

type syncedAuthRef struct {
	AccountID    string
	AccountLabel string
	FileName     string
}

func authDirForRoot(rootDir string) string {
	return filepath.Join(rootDir, "auth")
}

func sanitizeAuthFileToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '@' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._-")
	if out == "" {
		return "account"
	}
	if len(out) > 48 {
		return out[:48]
	}
	return out
}

func authFileNameForAccount(acc spi.StoredAccount, pl proto.Payload) string {
	sum := sha256.Sum256([]byte(acc.ID))
	shortHash := hex.EncodeToString(sum[:4])
	email := sanitizeAuthFileToken(spi.NonEmptyOr(acc.Identity, acc.DisplayName))
	plan := sanitizeAuthFileToken(pl.PlanType)
	if plan != "" && plan != "account" {
		return fmt.Sprintf("codex-%s-%s-%s.json", shortHash, email, plan)
	}
	return fmt.Sprintf("codex-%s-%s.json", shortHash, email)
}

func isEligibleForProxy(acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials) (bool, string) {
	if strings.EqualFold(pl.AuthMode, "apikey") {
		return false, "API Key 账号不支持 OAuth 反代池"
	}
	if acc.RequiresReauth || pl.TokenRevoked {
		return false, spi.NonEmptyOr(acc.ReauthReason, "授权已失效，需重新授权")
	}
	if pl.DeviceRestricted {
		return false, spi.NonEmptyOr(pl.DeviceRestrictedReason, "触发设备限制")
	}
	if strings.TrimSpace(creds.AccessToken) == "" && strings.TrimSpace(creds.RefreshToken) == "" {
		return false, "缺少有效 OAuth 凭据"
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
	root := m.store.RootDir()
	if root == "" {
		return nil, 0, fmt.Errorf("未配置反代数据目录")
	}
	authDir := authDirForRoot(root)
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		return nil, 0, err
	}
	// 先回采 CLIProxyAPI 可能已轮转的最新 Token，防止覆盖掉更新的 refresh_token。
	m.syncBackRotatedTokens(ctx)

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
		pl := proto.DecodePayload(acc)
		creds := m.deps.OpenCredentials(acc)
		ok, _ := isEligibleForProxy(acc, pl, creds)
		if !ok {
			continue
		}
		fileName := authFileNameForAccount(acc, pl)
		expUnix := hostenv.JWTExpUnix(creds.AccessToken)
		expStr := ""
		if expUnix > 0 {
			expStr = time.Unix(expUnix, 0).UTC().Format(time.RFC3339)
		}
		lastRef := time.Now().UTC().Format(time.RFC3339)
		if pl.TokenUpdatedAt > 0 {
			lastRef = time.Unix(pl.TokenUpdatedAt, 0).UTC().Format(time.RFC3339)
		}
		payload := cliProxyCodexAuthFile{
			Weight:       dec.EffectiveWeight,
			Priority:     dec.EffectivePriority,
			WebSockets:   cfg.Options.UpstreamWebSockets,
			Type:         "codex",
			IDToken:      strings.TrimSpace(creds.IDToken),
			AccessToken:  strings.TrimSpace(creds.AccessToken),
			RefreshToken: strings.TrimSpace(creds.RefreshToken),
			AccountID:    strings.TrimSpace(pl.AccountID),
			Email:        strings.TrimSpace(acc.Identity),
			Expired:      expStr,
			LastRefresh:  lastRef,
			PlanType:     strings.ToLower(strings.TrimSpace(pl.PlanType)),
			ProxyURL:     m.resolveEffectiveProxyURL(acc.ID),
		}
		raw, mErr := json.MarshalIndent(payload, "", "  ")
		if mErr != nil {
			continue
		}
		targetPath := filepath.Join(authDir, fileName)
		if prevRaw, rErr := os.ReadFile(targetPath); rErr != nil || !bytes.Equal(prevRaw, raw) {
			if wErr := persistence.AtomicWriteFile(targetPath, raw, 0o600); wErr != nil {
				return nil, 0, wErr
			}
		}
		keptFiles[fileName] = true
		refs[fileName] = syncedAuthRef{
			AccountID:    acc.ID,
			AccountLabel: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
			FileName:     fileName,
		}
	}

	entries, err := os.ReadDir(authDir)
	if err != nil {
		return nil, 0, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		if !keptFiles[entry.Name()] {
			if err := os.Remove(filepath.Join(authDir, entry.Name())); err != nil {
				return nil, 0, err
			}
		}
	}

	m.mu.Lock()
	m.syncedAuthRefs = refs
	m.mu.Unlock()
	return refs, len(refs), nil
}

// syncBackRotatedTokens 将 CLIProxyAPI 运行期间自动刷新的 OpenAI Token 回写到 Mote 加密账号库，
// 从根源避免 OpenAI 单次消费 Refresh Token 撞车（refresh_token_reused）。
func (m *Manager) syncBackRotatedTokens(ctx context.Context) int {
	if m.deps.Svc.Store == nil || m.deps.OpenCredentials == nil || m.deps.SealCredentials == nil {
		return 0
	}
	root := m.store.RootDir()
	if root == "" {
		return 0
	}
	m.mu.Lock()
	refs := make(map[string]syncedAuthRef, len(m.syncedAuthRefs))
	for k, v := range m.syncedAuthRefs {
		refs[k] = v
	}
	m.mu.Unlock()
	if len(refs) == 0 {
		return 0
	}
	authDir := authDirForRoot(root)
	updatedCount := 0
	for fileName, ref := range refs {
		raw, err := os.ReadFile(filepath.Join(authDir, fileName))
		if err != nil || len(raw) == 0 {
			continue
		}
		var disk cliProxyCodexAuthFile
		if json.Unmarshal(raw, &disk) != nil || strings.TrimSpace(disk.AccessToken) == "" {
			continue
		}
		acc, found, gErr := m.deps.Svc.Store.GetAccount(ctx, ref.AccountID)
		if gErr != nil || !found {
			continue
		}
		pl := proto.DecodePayload(acc)
		cur := m.deps.OpenCredentials(acc)
		diskRefTs := hostenv.ParseTimestampMs(disk.LastRefresh) / 1000
		if !proto.ShouldAdoptLocalSnapshot(disk.AccessToken, disk.RefreshToken, diskRefTs, cur.AccessToken, cur.RefreshToken, pl.TokenUpdatedAt) {
			continue
		}
		cur.AccessToken = strings.TrimSpace(disk.AccessToken)
		if r := strings.TrimSpace(disk.RefreshToken); r != "" {
			cur.RefreshToken = r
		}
		if id := strings.TrimSpace(disk.IDToken); id != "" {
			cur.IDToken = id
		}
		pl.TokenRevoked = false
		pl.TokenGeneration++
		if diskRefTs > pl.TokenUpdatedAt {
			pl.TokenUpdatedAt = diskRefTs
		} else {
			pl.TokenUpdatedAt = time.Now().Unix()
		}
		sealed := m.deps.SealCredentials(cur)
		mut := spi.AccountMutation{
			CredentialsSealed: &sealed,
			Payload:           hostenv.MustMarshalJSON(pl),
			RequiresReauth:    hostenv.BoolPtr(false),
			ReauthReason:      hostenv.StrPtr(""),
		}
		if _, aErr := m.deps.Svc.Store.ApplyAccountMutation(ctx, acc.ID, mut); aErr == nil {
			updatedCount++
		}
	}
	return updatedCount
}
