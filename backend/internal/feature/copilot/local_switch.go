package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type vscodeGitHubSession struct {
	ID          string `json:"id"`
	AccessToken string `json:"accessToken"`
	Account     struct {
		Label string `json:"label"`
		ID    string `json:"id"`
	} `json:"account"`
	Scopes []string `json:"scopes"`
}

func resolveSharedStorageDBPath(homeDir, dataRoot string, isWindows bool) string {
	if !isWindows || strings.TrimSpace(homeDir) == "" || strings.TrimSpace(dataRoot) == "" {
		return ""
	}
	folder := ".vscode-shared"
	base := path.Base(strings.TrimRight(strings.ReplaceAll(dataRoot, "\\", "/"), "/"))
	if strings.EqualFold(base, "Code - Insiders") {
		folder = ".vscode-shared-insiders"
	}
	return filepath.Join(homeDir, folder, "sharedStorage", "state.vscdb")
}

func (p *Plugin) stateDBWritePaths(dataRoot string, includeShared bool) []string {
	primary := hostenv.VSCodeStateDBPath(dataRoot)
	paths := []string{primary}
	if includeShared && p.svc.Host != nil {
		if shared := resolveSharedStorageDBPath(p.svc.Host.HomeDir(), dataRoot, runtime.GOOS == "windows"); shared != "" && !strings.EqualFold(shared, primary) {
			paths = append(paths, shared)
		}
	}
	return paths
}

func (p *Plugin) readDiskActiveLogin() string {
	paths := p.stateDBWritePaths(p.dataRoot(), true)
	for i := len(paths) - 1; i >= 0; i-- {
		val, ok, err := hostenv.ReadVSCodeItem(paths[i], vscodeCopilotCurrentKey)
		if err == nil && ok {
			if cleaned := strings.Trim(strings.TrimSpace(val), `"`); cleaned != "" {
				return cleaned
			}
		}
	}
	return ""
}

func (p *Plugin) readSessionsFromDataRoot(dataRoot string, includeShared bool) ([]vscodeGitHubSession, error) {
	secretKey := hostenv.VSCodeSecretStorageKey(vscodeGitHubAuthExtID, vscodeGitHubAuthSecretKey)
	paths := p.stateDBWritePaths(dataRoot, includeShared)
	var lastErr error
	// Windows 下优先读 .vscode-shared/sharedStorage/state.vscdb，与 VS Code / Cockpit 保持一致。
	for i := len(paths) - 1; i >= 0; i-- {
		raw, ok, err := hostenv.ReadVSCodeItem(paths[i], secretKey)
		if err != nil || !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		plain, decOK, decErr := hostenv.DecodeVSCodeSecretStorageForApp(dataRoot, copilotSafeStorageApps, raw)
		if decErr != nil {
			lastErr = decErr
			continue
		}
		if !decOK || strings.TrimSpace(plain) == "" {
			continue
		}
		var sessions []vscodeGitHubSession
		if err = json.Unmarshal([]byte(plain), &sessions); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("copilot.parseSessionFailed"), err)
		}
		return sessions, nil
	}
	return nil, lastErr
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	root := p.dataRoot()
	hasDB := false
	for _, dbPath := range p.stateDBWritePaths(root, true) {
		if hostenv.FileExistsRegular(dbPath) {
			hasDB = true
			break
		}
	}
	if !hasDB {
		return nil, fmt.Errorf("%s", i18n.T("copilot.localDBNotFound", hostenv.VSCodeStateDBPath(root)))
	}
	sessions, err := p.readSessionsFromDataRoot(root, true)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, errors.New(i18n.T("copilot.noGitHubSession"))
	}

	targetLogin := p.readDiskActiveLogin()
	seenTokens := map[string]bool{}
	var chosen []vscodeGitHubSession
	for _, s := range sessions {
		if strings.TrimSpace(s.AccessToken) == "" {
			continue
		}
		if targetLogin != "" && strings.EqualFold(strings.TrimSpace(s.Account.Label), targetLogin) {
			chosen = append([]vscodeGitHubSession{s}, chosen...)
		} else {
			chosen = append(chosen, s)
		}
	}

	var out []spi.UpsertAccountCmd
	for _, s := range chosen {
		tok := strings.TrimSpace(s.AccessToken)
		if seenTokens[tok] {
			continue
		}
		seenTokens[tok] = true
		cmd, buildErr := p.buildUpsertFromGitHubToken(ctx, tok, "bearer", strings.Join(s.Scopes, " "))
		if buildErr != nil {
			if len(out) == 0 && len(chosen) == 1 {
				return nil, buildErr
			}
			continue
		}
		if len(out) == 0 {
			cmd.SetActive = true
		}
		out = append(out, cmd)
	}
	if len(out) == 0 {
		return nil, errors.New(i18n.T("copilot.parseAccountFailed"))
	}
	return out, nil
}

func sameCopilotScopeSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ca := append([]string(nil), a...)
	cb := append([]string(nil), b...)
	sort.Strings(ca)
	sort.Strings(cb)
	for i := range ca {
		if ca[i] != cb[i] {
			return false
		}
	}
	return true
}

func isSameGitHubAccountSession(s vscodeGitHubSession, login, uid string) bool {
	if strings.EqualFold(strings.TrimSpace(s.Account.Label), strings.TrimSpace(login)) {
		return true
	}
	return uid != "" && strings.EqualFold(strings.TrimSpace(s.Account.ID), strings.TrimSpace(uid))
}

func mergeCopilotSessions(existing []vscodeGitHubSession, newSess vscodeGitHubSession, login, uid string) []vscodeGitHubSession {
	// 仅替换同一账号且同 scope 集合的会话，保留用户其它扩展（如 gist / Settings Sync）的 GitHub 会话。
	var kept []vscodeGitHubSession
	for _, s := range existing {
		if isSameGitHubAccountSession(s, login, uid) && sameCopilotScopeSet(s.Scopes, newSess.Scopes) {
			continue
		}
		kept = append(kept, s)
	}
	return append([]vscodeGitHubSession{newSess}, kept...)
}

func (p *Plugin) injectIntoDataRoot(dataRoot string, acc spi.StoredAccount, includeShared bool) error {
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.GitHubAccessToken) == "" {
		return errors.New(i18n.T("copilot.missingTokenSwitch"))
	}
	pl := decodePayload(acc)
	login := spi.NonEmptyOr(pl.GitHubLogin, acc.DisplayName)
	if login == "" {
		login = strings.SplitN(acc.Identity, "@", 2)[0]
	}
	uid := login
	if pl.GitHubID > 0 {
		uid = strconv.FormatInt(pl.GitHubID, 10)
	}

	scopes := []string{"read:user", "repo", "user:email", "workflow"}
	if strings.TrimSpace(pl.Scope) != "" {
		if parts := strings.Fields(strings.ReplaceAll(pl.Scope, ",", " ")); len(parts) > 0 {
			scopes = parts
		}
	}

	existing, _ := p.readSessionsFromDataRoot(dataRoot, includeShared)
	newSess := vscodeGitHubSession{
		ID:          "motehalo-" + spi.RandomHex(8),
		AccessToken: creds.GitHubAccessToken,
		Scopes:      scopes,
	}
	newSess.Account.Label = login
	newSess.Account.ID = uid
	updated := mergeCopilotSessions(existing, newSess, login, uid)

	encoded, err := json.Marshal(updated)
	if err != nil {
		return err
	}
	secretBuf, err := hostenv.EncodeVSCodeSecretStorageForApp(dataRoot, copilotSafeStorageApps, string(encoded))
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("copilot.encryptWriteSessionFailed"), err)
	}
	items := map[string]string{
		hostenv.VSCodeSecretStorageKey(vscodeGitHubAuthExtID, vscodeGitHubAuthSecretKey): secretBuf,
		vscodeCopilotCurrentKey: login,
	}
	for _, dbPath := range p.stateDBWritePaths(dataRoot, includeShared) {
		if err = hostenv.WriteVSCodeItems(dbPath, items); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("copilot.writeStateDBFailed", dbPath), err)
		}
	}
	return nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	label := spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
	root := p.dataRoot()

	restart := opts.ShouldRestartClient()
	cfg := p.loadSettings(ctx)
	var snapFiles []string
	if cfg.SyncOpenCodeOnSwitch && p.svc.Host != nil {
		if ocPath := hostenv.ResolveOpenCodeAuthPath(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost()); ocPath != "" && hostenv.FileExistsRegular(ocPath) {
			snapFiles = append(snapFiles, ocPath)
		}
	}
	taskID := opts.OperationID
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("copilot.stageSnapshot"))
	snapKeys := []string{
		hostenv.VSCodeSecretStorageKey(vscodeGitHubAuthExtID, vscodeGitHubAuthSecretKey),
		vscodeCopilotCurrentKey,
	}
	var sqlSpecs []spi.SQLiteKeyBackupSpec
	for _, dbPath := range p.stateDBWritePaths(root, true) {
		sqlSpecs = append(sqlSpecs, spi.SQLiteKeyBackupSpec{
			DBPath: dbPath,
			Table:  "ItemTable",
			Keys:   snapKeys,
		})
	}
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, snapFiles, nil, sqlSpecs)
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("copilot.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("copilot.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("copilot.stageWriting"))
	if err := p.injectIntoDataRoot(root, acc, true); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	writtenTarget := i18n.T("copilot.encryptedWrote")
	var warns []string
	if cfg.SyncOpenCodeOnSwitch && p.svc.Host != nil {
		creds := p.openCredentials(acc)
		if tok := strings.TrimSpace(creds.GitHubAccessToken); tok != "" {
			usedV2, v2Target, v2Err := hostenv.SyncOpenCodeV2Credential(ctx, hostenv.OpenCodeV2SyncParams{
				HomeDir:       p.svc.Host.HomeDir(),
				AppDataDir:    p.svc.Host.AppDataDir(),
				Isolated:      p.svc.Host.IsolatedHost(),
				IntegrationID: "github-copilot",
				AccountKey:    acc.ID,
				ManagedPrefix: "cred_motehalo_copilot_",
				Label:         "MoteHalo",
				RefreshToken:  tok,
				AccessToken:   tok,
			})
			if usedV2 {
				if v2Err != nil {
					warns = append(warns, i18n.T("copilot.syncOpenCodeV2FailedPrefix")+v2Err.Error())
				} else {
					writtenTarget += " + " + v2Target
				}
			} else {
				entry := map[string]any{"type": "oauth", "access": tok, "refresh": tok, "expires": int64(0)}
				if _, ocErr := hostenv.UpsertOpenCodeAuthEntry(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost(), "github-copilot", entry); ocErr != nil {
					warns = append(warns, i18n.T("copilot.syncOpenCodeFailedPrefix")+ocErr.Error())
				} else {
					writtenTarget += " + OpenCode (github-copilot)"
				}
			}
		}
	}
	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("copilot.stageStarting"))
		if err := p.LaunchClient(ctx, ""); err != nil {
			warns = append(warns, err.Error())
		} else {
			restarted = true
		}
	}
	warn := strings.Join(warns, "；")
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: writtenTarget,
		Restarted:     restarted,
		RestartWarn:   warn,
	}, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{p.dataRoot()}
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".vscode", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.IsElectronSafeStorageReady(profileDir) &&
		hostenv.FileExistsRegular(hostenv.VSCodeStateDBPath(profileDir))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "copilot_auth", Label: i18n.T("copilot.authTitle"), Status: "block", Message: i18n.T("copilot.authExpiredRelogin"),
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if err := p.injectIntoDataRoot(req.Instance.ProfileDir, *req.BoundAccount, false); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("copilot.exeNotDetected"))
	}
	_ = fingerprint.ApplyVSCodeProxySettings(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath:   exe.ExePath,
		Args:      args,
		WorkDir:   req.Instance.WorkDir,
		ExtraEnv:  req.ProxyEnv,
		RemoveEnv: req.ProxyRemoveEnv,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	sessions, err := p.readSessionsFromDataRoot(profileDir, false)
	if err != nil || len(sessions) == 0 {
		return false
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	for _, s := range sessions {
		if pl.GitHubLogin != "" && !strings.EqualFold(s.Account.Label, pl.GitHubLogin) {
			continue
		}
		tok := strings.TrimSpace(s.AccessToken)
		if tok == "" || tok == creds.GitHubAccessToken {
			return false
		}
		creds.GitHubAccessToken = tok
		sealed := p.sealCredentials(creds)
		_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
		return err == nil
	}
	return false
}

// --- TransferCapable & CockpitImportCapable ---

func (p *Plugin) ImportAliases() []string {
	return []string{"github_copilot", "github-copilot", "copilot"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"github_copilot_groups", "copilot_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	return strings.ToLower(spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(cmd.Identity, cmd.ID)))
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	ghTok := hostenv.FirstString(raw, "github_access_token", "githubAccessToken")
	ghLogin := hostenv.FirstString(raw, "github_login", "githubLogin")
	copTok := hostenv.FirstString(raw, "copilot_token", "copilotToken")
	if ghTok == "" && copTok == "" {
		if lowHint == PlatformID || lowHint == "github_copilot" || lowHint == "github-copilot" {
			ghTok = hostenv.FirstString(raw, "access_token", "accessToken", "token")
		}
	}
	if ghTok == "" && copTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if lowHint != "" && lowHint != PlatformID && lowHint != "github_copilot" && lowHint != "github-copilot" && ghLogin == "" && copTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	// 排除 Windsurf 旧结构（含 windsurf_api_key 或 windsurf_auth_token）
	if hostenv.FirstString(raw, "windsurf_api_key", "windsurf_auth_token", "devin_auth1_token") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}

	email := hostenv.FirstString(raw, "github_email", "githubEmail", "email")
	name := hostenv.FirstString(raw, "github_name", "githubName", "name")
	plan := hostenv.FirstString(raw, "copilot_plan", "copilotPlan", "plan_type")
	ghID, _ := hostenv.JSONInt64Field(raw, "github_id", "githubId")
	chatEnabled, hasChat := hostenv.ParseJSONBool(raw, "copilot_chat_enabled", "chatEnabled")
	tbb, hasTBB := hostenv.ParseJSONBool(raw, "copilot_token_based_billing", "tokenBasedBilling")

	pl := Payload{
		GitHubLogin: ghLogin,
		GitHubID:    ghID,
		GitHubName:  name,
		GitHubEmail: email,
		TokenType:   hostenv.FirstString(raw, "github_token_type", "tokenType"),
		Scope:       hostenv.FirstString(raw, "github_scope", "scope"),
		CopilotPlan: plan,
	}
	if hasChat {
		pl.ChatEnabled = &chatEnabled
	}
	if hasTBB {
		pl.TokenBasedBilling = &tbb
	}

	creds := Credentials{
		GitHubAccessToken: ghTok,
		CopilotToken:      copTok,
		QuotaResetDateRaw: hostenv.FirstString(raw, "copilot_quota_reset_date"),
	}
	if v, ok := hostenv.JSONInt64Field(raw, "copilot_expires_at"); ok {
		creds.CopilotExpiresAt = v
	}
	if v, ok := hostenv.JSONInt64Field(raw, "copilot_refresh_in"); ok {
		creds.CopilotRefreshIn = v
	}
	if v, ok := hostenv.JSONInt64Field(raw, "copilot_limited_user_reset_date"); ok {
		creds.LimitedResetDate = v
	}
	if snaps, ok := raw["copilot_quota_snapshots"].(map[string]any); ok {
		creds.QuotaSnapshotsRaw = snaps
	}
	if lim, ok := raw["copilot_limited_user_quotas"].(map[string]any); ok {
		creds.LimitedQuotasRaw = lim
	}

	nowMs := time.Now().UnixMilli()
	q := buildCopilotQuota(
		copilotTokenResp{
			Token:                copTok,
			SKU:                  plan,
			ChatEnabled:          pl.ChatEnabled,
			LimitedUserQuotas:    creds.LimitedQuotasRaw,
			LimitedUserResetDate: creds.LimitedResetDate,
		},
		copilotUserInfoResp{
			CopilotPlan:       plan,
			TokenBasedBilling: pl.TokenBasedBilling,
			QuotaSnapshots:    creds.QuotaSnapshotsRaw,
			QuotaResetDate:    creds.QuotaResetDateRaw,
		},
		nowMs,
	)

	idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), "ghcp_"+strings.ToLower(spi.NonEmptyOr(ghLogin, email)))
	cmd := spi.UpsertAccountCmd{
		ID:                idSeed,
		Platform:          PlatformID,
		Identity:          spi.NonEmptyOr(email, spi.NonEmptyOr(ghLogin, idSeed)),
		DisplayName:       spi.NonEmptyOr(ghLogin, spi.NonEmptyOr(name, email)),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             hostenv.MustMarshalJSON(q),
		ImportRefKeys:     []string{ghLogin, email, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}
	return cmd, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}
