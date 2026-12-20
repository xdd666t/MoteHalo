package minimaxcode

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

type authScope struct {
	BuildEnv string
	Region   string
}

func (s authScope) servicePrefix() string {
	return fmt.Sprintf("%s.%s.%s", oauthServiceBase, s.BuildEnv, s.Region)
}

func namespaceHome(dataDir string, scope authScope) string {
	return filepath.Join(dataDir, "auth", scope.BuildEnv, scope.Region, oauthClientID)
}

func recordKeyForAuthHome(authHome, servicePrefix string) string {
	sum := sha256.Sum256([]byte(authHome + "\x00" + oauthClientID))
	accountComp := base64.RawURLEncoding.EncodeToString(sum[:])
	return servicePrefix + "\x00" + accountComp
}

func findAuthFiles(dataDir string) []string {
	authRoot := filepath.Join(dataDir, "auth")
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 4 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			full := filepath.Join(dir, e.Name())
			if e.IsDir() {
				walk(full, depth+1)
			} else if e.Name() == "auth.json" {
				out = append(out, full)
			}
		}
	}
	walk(authRoot, 0)
	return out
}

type localAuthRecord struct {
	RecordID     string
	Region       string
	BuildEnv     string
	AccessToken  string
	RefreshToken string
	TokenType    string
	ExpiresAtMs  int64
	AuthFile     string
}

func readAuthFileRecord(path string) (*localAuthRecord, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, false
	}
	records, _ := parsed["records"].(map[string]any)
	for key, v := range records {
		rec, _ := v.(map[string]any)
		access := hostenv.FirstString(rec, "accessToken", "access_token")
		if access == "" {
			continue
		}
		prefix := key
		recID := key
		if idx := strings.IndexByte(key, 0); idx >= 0 {
			prefix = key[:idx]
			recID = key[idx+1:]
		}
		buildEnv := defaultBuildEnv
		region := PartitionCN
		parts := strings.Split(prefix, ".")
		if len(parts) >= 2 {
			r := parts[len(parts)-1]
			if r == PartitionCN || r == PartitionEN {
				region = r
			}
			be := parts[len(parts)-2]
			if be == "dev" || be == "test" || be == "staging" || be == "prod" {
				buildEnv = be
			}
		}
		expMs, _ := hostenv.JSONInt64Field(rec, "expiresAtMs", "expires_at")
		return &localAuthRecord{
			RecordID:     recID,
			Region:       region,
			BuildEnv:     buildEnv,
			AccessToken:  access,
			RefreshToken: hostenv.FirstString(rec, "refreshToken", "refresh_token"),
			TokenType:    spi.NonEmptyOr(hostenv.FirstString(rec, "tokenType", "token_type"), "Bearer"),
			ExpiresAtMs:  expMs,
			AuthFile:     path,
		}, true
	}
	return nil, false
}

func writeAuthToDataDir(dataDir string, pl Payload, creds Credentials) (string, error) {
	if strings.TrimSpace(creds.AccessToken) == "" {
		return "", errors.New(i18n.T("minimaxcode.accountMissingAccessToken"))
	}
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return "", errors.New(i18n.T("minimaxcode.missingRefreshTokenSwitch"))
	}
	scope := authScope{BuildEnv: normalizeBuildEnv(pl.BuildEnv), Region: NormalizeRegion(pl.Region)}
	nsHome := namespaceHome(dataDir, scope)
	authPath := filepath.Join(nsHome, "auth.json")
	statePath := filepath.Join(nsHome, "auth-state.json")

	var existing map[string]any
	if raw, err := os.ReadFile(authPath); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	authHome := filepath.Join(dataDir, "auth")
	targetKey := recordKeyForAuthHome(authHome, scope.servicePrefix())

	var gen int64 = 1
	if existing != nil {
		if recs, ok := existing["records"].(map[string]any); ok {
			if prev, ok := recs[targetKey].(map[string]any); ok {
				if prevGen, ok := hostenv.JSONInt64Field(prev, "generation"); ok && prevGen > 0 {
					gen = prevGen + 1
				}
			}
		}
	}
	expMs := pl.ExpiresAt
	if expMs < 0 {
		expMs = 0
	}
	authDoc := map[string]any{
		"schemaVersion": 1,
		"records": map[string]any{
			targetKey: map[string]any{
				"schemaVersion": 1,
				"tokenType":     "Bearer",
				"clientId":      oauthClientID,
				"scopes":        []string{oauthScope},
				"audience":      oauthAudience,
				"accessToken":   creds.AccessToken,
				"refreshToken":  creds.RefreshToken,
				"expiresAtMs":   expMs,
				"generation":    gen,
			},
		},
	}
	authBytes, err := json.MarshalIndent(authDoc, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(authPath, append(authBytes, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("minimaxcode.writeAuthFailed"), err)
	}

	stateDoc := map[string]any{
		"schemaVersion": 2,
		"status":        "authenticated",
		"storeKind":     "file",
		"clientId":      oauthClientID,
		"scopes":        []string{oauthScope},
		"audience":      oauthAudience,
		"buildEnv":      scope.BuildEnv,
		"region":        scope.Region,
		"generation":    gen,
		"expiresAtMs":   expMs,
	}
	stateBytes, err := json.MarshalIndent(stateDoc, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(statePath, append(stateBytes, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("minimaxcode.writeAuthStateFailed"), err)
	}
	return authPath, nil
}

// syncAllDiskAuthBackToStore 在覆写磁盘 auth.json 前，将客户端运行期间轮换的新单次 refreshToken 写回账号库，防止切回旧号后失效登出。
func (p *Plugin) syncAllDiskAuthBackToStore(ctx context.Context, dataDir string) {
	if p.svc.Store == nil || strings.TrimSpace(dataDir) == "" {
		return
	}
	files := findAuthFiles(dataDir)
	if len(files) == 0 {
		return
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil || len(accs) == 0 {
		return
	}
	for _, f := range files {
		rec, ok := readAuthFileRecord(f)
		if !ok || rec.AccessToken == "" {
			continue
		}
		p.adoptDiskAuthIntoStore(ctx, rec, accs)
	}
}

func (p *Plugin) adoptDiskAuthIntoStore(ctx context.Context, rec *localAuthRecord, accs []spi.StoredAccount) {
	for _, a := range accs {
		pl := decodePayload(a)
		if NormalizeRegion(pl.Region) != NormalizeRegion(rec.Region) {
			continue
		}
		creds := p.openCredentials(a)
		same := (creds.AccessToken != "" && rec.AccessToken == creds.AccessToken) ||
			(creds.RefreshToken != "" && rec.RefreshToken == creds.RefreshToken) ||
			(pl.AuthFile != "" && pl.AuthFile == rec.AuthFile && rec.ExpiresAtMs > pl.ExpiresAt)
		if !same {
			continue
		}
		if rec.AccessToken == creds.AccessToken && (rec.RefreshToken == "" || rec.RefreshToken == creds.RefreshToken) && rec.ExpiresAtMs <= pl.ExpiresAt {
			return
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
		p.persistCredsNow(ctx, a.ID, pl, creds)
		return
	}
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	unlock := p.lockAccount(acc.ID)
	defer unlock()

	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	label := spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Email, acc.Identity))
	taskID := opts.OperationID
	dataDir := p.defaultDataDir()
	normRegion := NormalizeRegion(pl.Region)
	nsHome := namespaceHome(dataDir, authScope{BuildEnv: normalizeBuildEnv(pl.BuildEnv), Region: normRegion})
	authPath := filepath.Join(nsHome, "auth.json")
	statePath := filepath.Join(nsHome, "auth-state.json")

	p.svc.SwitchSafety.EmitStage(taskID, 1, 3, label, i18n.T("minimaxcode.stageSnapshot"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{authPath, statePath}, nil)

	shouldRestart := opts.ShouldRestartClient()
	if shouldRestart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 3, label, i18n.T("minimaxcode.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("minimaxcode.closeClientFailed"), stopErr)
		}
	}
	// 停机后先回收磁盘最新轮换令牌（涵盖切出账号与目标账号本身），再原子写入目标凭据。
	p.syncAllDiskAuthBackToStore(ctx, dataDir)
	if p.svc.Store != nil && acc.ID != "" {
		if latest, found, gErr := p.svc.Store.GetAccount(ctx, acc.ID); gErr == nil && found {
			pl = decodePayload(latest)
			creds = p.openCredentials(latest)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 3, label, i18n.T("minimaxcode.stageWriting"))
	written, err := writeAuthToDataDir(dataDir, pl, creds)
	if err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	var restarted bool
	var restartWarn string
	if shouldRestart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitPhase(taskID, "launch_client", label, i18n.T("minimaxcode.stageStarting"))
		if lErr := p.LaunchClient(ctx, ""); lErr != nil {
			restartWarn = lErr.Error()
		} else {
			restarted = true
		}
	}
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: i18n.T("minimaxcode.atomicWrotePrefix") + filepath.Base(written) + " (" + regionDisplayName(pl.Region) + ")",
		Restarted:     restarted,
		RestartWarn:   restartWarn,
	}, nil
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	dataDir := p.defaultDataDir()
	files := findAuthFiles(dataDir)
	var out []spi.UpsertAccountCmd
	for _, f := range files {
		rec, ok := readAuthFileRecord(f)
		if !ok {
			continue
		}
		uid, nick, email, _ := p.fetchUserInfo(ctx, rec.AccessToken, rec.Region)
		shortID := rec.RecordID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		identity := spi.NonEmptyOr(email, spi.NonEmptyOr(nick, spi.NonEmptyOr(uid, i18n.T("minimaxcode.localAccountPrefix")+shortID+")")))
		pl := Payload{
			Region:    rec.Region,
			Email:     email,
			UID:       uid,
			Nickname:  nick,
			TokenType: rec.TokenType,
			ExpiresAt: rec.ExpiresAtMs,
			BuildEnv:  rec.BuildEnv,
			AuthFile:  rec.AuthFile,
		}
		var quotaRaw json.RawMessage
		if q, err := p.fetchQuota(ctx, rec.AccessToken, rec.Region); err == nil {
			pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
		if chk, err := p.fetchCheckinStatus(ctx, rec.AccessToken, rec.Region); err == nil {
			pl.Checkin = &chk
		}
		out = append(out, spi.UpsertAccountCmd{
			ID:                accountIDFromSeed(rec.Region + ":" + spi.NonEmptyOr(uid, rec.RecordID)),
			Platform:          PlatformID,
			PartitionKey:      rec.Region,
			Identity:          identity,
			DisplayName:       spi.NonEmptyOr(nick, identity),
			CredentialsSealed: p.sealCredentials(Credentials{AccessToken: rec.AccessToken, RefreshToken: rec.RefreshToken}),
			Payload:           hostenv.MustMarshalJSON(pl),
			Quota:             quotaRaw,
			LastRefreshedAt:   time.Now().UnixMilli(),
			SetActive:         len(out) == 0,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s", i18n.T("minimaxcode.localAuthNotFound", filepath.Join(dataDir, "auth")))
	}
	return out, nil
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	dataDir := p.defaultDataDir()
	files := findAuthFiles(dataDir)
	credPath := ""
	if len(files) > 0 {
		credPath = files[0]
	}
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(minimaxProcessNames(), []string{"MiniMax Code.app/"})
	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "MiniMax Code",
		Detected:        exe.ExePath != "" || len(files) > 0,
		Running:         running,
		CredentialPath:  credPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
	}
	for _, f := range files {
		rec, ok := readAuthFileRecord(f)
		if !ok {
			continue
		}
		for _, a := range accs {
			pl := decodePayload(a)
			if pl.Region != rec.Region {
				continue
			}
			ac := p.openCredentials(a)
			if ac.AccessToken == rec.AccessToken || (rec.RefreshToken != "" && ac.RefreshToken == rec.RefreshToken) {
				st.ActiveAccountID = a.ID
				st.ActiveLabel = spi.NonEmptyOr(a.DisplayName, a.Identity)
				st.DiskMatched = true
				return st, a.ID
			}
		}
	}
	return st, activeID
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	d := p.defaultDataDir()
	if d == "" {
		return nil
	}
	return []string{d}
}

func (p *Plugin) HostExtensionsDirs() []string { return nil }

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return len(findAuthFiles(profileDir)) > 0
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "minimax_auth", Label: i18n.T("minimaxcode.authTitle"), Status: "block", Message: i18n.T("minimaxcode.sessionExpiredReauth"),
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	if err := os.MkdirAll(req.Instance.ProfileDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		unlock := p.lockAccount(req.BoundAccount.ID)
		p.syncAllDiskAuthBackToStore(ctx, req.Instance.ProfileDir)
		acc := *req.BoundAccount
		if p.svc.Store != nil && acc.ID != "" {
			if latest, found, gErr := p.svc.Store.GetAccount(ctx, acc.ID); gErr == nil && found {
				acc = latest
			}
		}
		pl := decodePayload(acc)
		creds := p.openCredentials(acc)
		_, err := writeAuthToDataDir(req.Instance.ProfileDir, pl, creds)
		unlock()
		if err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(i18n.T("minimaxcode.clientLabel"))
	}
	env := append([]string{}, req.ProxyEnv...)
	env = append(env, "MINIMAX_DATA_DIR="+req.Instance.ProfileDir)
	args := append([]string{"--data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath:            exe.ExePath,
		Args:               args,
		WorkDir:            req.Instance.WorkDir,
		ExtraEnv:           env,
		RemoveEnv:          req.ProxyRemoveEnv,
		ImageNames:         minimaxProcessNames(),
		SkipEditorPrefSync: true,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	files := findAuthFiles(profileDir)
	if len(files) == 0 {
		return false
	}
	rec, ok := readAuthFileRecord(files[0])
	if !ok || rec.AccessToken == "" {
		return false
	}
	cur := p.openCredentials(acc)
	if cur.AccessToken == rec.AccessToken && cur.RefreshToken == rec.RefreshToken {
		return false
	}
	cur.AccessToken = rec.AccessToken
	if rec.RefreshToken != "" {
		cur.RefreshToken = rec.RefreshToken
	}
	sealed := p.sealCredentials(cur)
	_, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
	return err == nil
}
