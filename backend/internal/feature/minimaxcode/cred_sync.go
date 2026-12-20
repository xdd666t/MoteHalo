package minimaxcode

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func minimaxProcessNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"MiniMax Code.exe"}
	}
	return []string{"MiniMax Code", "minimax-code"}
}

func (p *Plugin) lockAccount(accountID string) func() {
	key := strings.TrimSpace(accountID)
	if key == "" {
		return func() {}
	}
	p.accMu.Lock()
	if p.accLocks == nil {
		p.accLocks = make(map[string]*sync.Mutex)
	}
	mu := p.accLocks[key]
	if mu == nil {
		mu = &sync.Mutex{}
		p.accLocks[key] = mu
	}
	p.accMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func normalizeBuildEnv(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dev", "test", "staging", "prod":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return defaultBuildEnv
	}
}

func (p *Plugin) findMatchingDiskAuth(pl Payload, creds Credentials) (*localAuthRecord, bool) {
	dataDir := p.defaultDataDir()
	if dataDir == "" {
		return nil, false
	}
	wantRegion := NormalizeRegion(pl.Region)
	if strings.TrimSpace(pl.AuthFile) != "" {
		if rec, ok := readAuthFileRecord(pl.AuthFile); ok && NormalizeRegion(rec.Region) == wantRegion {
			return rec, true
		}
	}
	scope := authScope{BuildEnv: normalizeBuildEnv(pl.BuildEnv), Region: wantRegion}
	preferred := filepath.Join(namespaceHome(dataDir, scope), "auth.json")
	if rec, ok := readAuthFileRecord(preferred); ok {
		if rec.AccessToken == creds.AccessToken || (creds.RefreshToken != "" && rec.RefreshToken == creds.RefreshToken) {
			return rec, true
		}
	}
	for _, f := range findAuthFiles(dataDir) {
		rec, ok := readAuthFileRecord(f)
		if !ok || NormalizeRegion(rec.Region) != wantRegion {
			continue
		}
		if rec.AccessToken == creds.AccessToken || (creds.RefreshToken != "" && rec.RefreshToken == creds.RefreshToken) {
			return rec, true
		}
	}
	return nil, false
}

// syncAccountFromDiskAuth 若磁盘 auth.json 已有同一账号更新后的新令牌，优先吸纳避免重复消费单次 refresh_token。
func (p *Plugin) syncAccountFromDiskAuth(pl *Payload, creds *Credentials) bool {
	if pl == nil || creds == nil {
		return false
	}
	dataDir := p.defaultDataDir()
	if dataDir == "" {
		return false
	}
	scope := authScope{BuildEnv: normalizeBuildEnv(pl.BuildEnv), Region: NormalizeRegion(pl.Region)}
	candPath := pl.AuthFile
	if strings.TrimSpace(candPath) == "" {
		candPath = filepath.Join(namespaceHome(dataDir, scope), "auth.json")
	}
	rec, ok := readAuthFileRecord(candPath)
	if !ok || NormalizeRegion(rec.Region) != NormalizeRegion(pl.Region) || rec.AccessToken == "" {
		return false
	}
	// 仅当同一账号（相同 AuthFile 且更高过期时间，或任一令牌仍匹配）时才采信磁盘令牌
	sameAccount := (creds.AccessToken != "" && rec.AccessToken == creds.AccessToken) ||
		(creds.RefreshToken != "" && rec.RefreshToken == creds.RefreshToken) ||
		(pl.AuthFile != "" && pl.AuthFile == rec.AuthFile && rec.ExpiresAtMs > pl.ExpiresAt)
	if !sameAccount {
		return false
	}
	if rec.AccessToken == creds.AccessToken && (rec.RefreshToken == "" || rec.RefreshToken == creds.RefreshToken) && rec.ExpiresAtMs <= pl.ExpiresAt {
		return false
	}
	creds.AccessToken = rec.AccessToken
	if rec.RefreshToken != "" {
		creds.RefreshToken = rec.RefreshToken
	}
	if rec.ExpiresAtMs > 0 {
		pl.ExpiresAt = rec.ExpiresAtMs
	}
	if rec.BuildEnv != "" {
		pl.BuildEnv = rec.BuildEnv
	}
	return true
}

func (p *Plugin) isOwnedByRunningClient(pl Payload, creds Credentials) bool {
	if p.svc.Host == nil || p.svc.Host.Launcher() == nil {
		return false
	}
	if !p.svc.Host.Launcher().IsAnyMatchingRunning(minimaxProcessNames(), []string{"MiniMax Code.app/"}) {
		return false
	}
	_, matched := p.findMatchingDiskAuth(pl, creds)
	return matched
}

// refreshOrSyncCredential 执行单次 refresh_token 所有权保护：
// 1. 先检查磁盘是否有更新的令牌；
// 2. 若运行中的 MiniMax Code 正在持有该账号会话，绝不主动消费其单次 refresh_token（401 时等待 2s 后回读磁盘）；
// 3. 否则安全刷新并立即落盘 SQLite，若磁盘正持有该账号旧令牌则同步写回磁盘避免过期。
func (p *Plugin) refreshOrSyncCredential(ctx context.Context, accID string, pl *Payload, creds *Credentials, on401 bool) (bool, error) {
	if p.syncAccountFromDiskAuth(pl, creds) {
		p.persistCredsNow(ctx, accID, *pl, *creds)
		return true, nil
	}
	if p.isOwnedByRunningClient(*pl, *creds) {
		if !on401 {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		if p.syncAccountFromDiskAuth(pl, creds) {
			p.persistCredsNow(ctx, accID, *pl, *creds)
			return true, nil
		}
		return false, errors.New(i18n.T("minimaxcode.clientHoldingSessionSkipRefresh"))
	}
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return false, errors.New(i18n.T("minimaxcode.missingRefreshToken"))
	}
	hadDiskMatch := false
	if _, ok := p.findMatchingDiskAuth(*pl, *creds); ok {
		hadDiskMatch = true
	}
	at, rt, exp, err := p.refreshAccessToken(ctx, creds.RefreshToken, pl.Region)
	if err != nil {
		return false, err
	}
	creds.AccessToken = at
	if rt != "" {
		creds.RefreshToken = rt
	}
	if exp > 0 {
		pl.ExpiresAt = exp
	}
	p.persistCredsNow(ctx, accID, *pl, *creds)
	if hadDiskMatch && p.defaultDataDir() != "" {
		_, _ = writeAuthToDataDir(p.defaultDataDir(), *pl, *creds)
	}
	return true, nil
}

func (p *Plugin) persistCredsNow(ctx context.Context, accID string, pl Payload, creds Credentials) {
	if p.svc.Store == nil || strings.TrimSpace(accID) == "" {
		return
	}
	sealed := p.sealCredentials(creds)
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
	})
}
