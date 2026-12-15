package windsurf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/fingerprint"
	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
)

func (p *Plugin) readLocalAuthStatus() (map[string]any, error) {
	for _, root := range p.dataRootCandidates() {
		dbPath := hostenv.VSCodeStateDBPath(root)
		raw, ok, err := hostenv.ReadVSCodeItem(dbPath, windsurfAuthStatusKey)
		if err != nil || !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil && len(parsed) > 0 {
			return parsed, nil
		}
	}
	return nil, nil
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	statusObj, err := p.readLocalAuthStatus()
	if err != nil {
		return nil, err
	}
	if statusObj == nil {
		return nil, errors.New("未在本机 Devin / Windsurf state.vscdb 中检测到 windsurfAuthStatus 登录态")
	}
	apiKey := hostenv.FirstString(statusObj, "apiKey")
	email := hostenv.FirstString(statusObj, "email")
	name := hostenv.FirstString(statusObj, "name")
	apiServer := hostenv.FirstString(statusObj, "apiServerUrl")
	if apiKey == "" {
		return nil, errors.New("本机 windsurfAuthStatus 缺少 apiKey 凭据")
	}
	var cmd spi.UpsertAccountCmd
	if strings.HasPrefix(apiKey, "devin-session-token$") {
		acctID := hostenv.FirstString(statusObj, "devinAccountId", "accountId")
		orgID := hostenv.FirstString(statusObj, "devinOrgId", "primaryOrgId")
		cmd, err = p.buildUpsertFromSessionToken(ctx, spi.NonEmptyOr(email, name), apiKey, acctID, orgID)
	} else {
		cmd, err = p.buildUpsertFromFirebaseKey(ctx, spi.NonEmptyOr(email, name), apiKey, apiServer)
	}
	if err != nil {
		return nil, err
	}
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) injectIntoDataRoot(ctx context.Context, dataRoot string, acc spi.StoredAccount) error {
	creds := p.openCredentials(acc)
	pl := decodePayload(acc)
	apiKey := spi.NonEmptyOr(creds.APIKey, creds.DevinSessionToken)
	if creds.DevinAuth1Token != "" {
		if ref, err := p.fullRefreshFromAuth1(ctx, creds.DevinAuth1Token); err == nil {
			apiKey = ref.IDEToken
			creds.APIKey = ref.IDEToken
			creds.DevinAuth1Token = ref.Auth1Token
			creds.DevinSessionToken = ref.SessionToken
			if ref.UserStatusProtoB64 != "" {
				creds.DevinUserStatusProto = ref.UserStatusProtoB64
			}
			pl.DevinAcctID = spi.NonEmptyOr(ref.AccountID, pl.DevinAcctID)
			pl.DevinOrgID = spi.NonEmptyOr(ref.OrgID, pl.DevinOrgID)
			if p.svc.Store != nil && acc.ID != "" {
				sealed := p.sealCredentials(creds)
				_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
					CredentialsSealed: &sealed,
					Payload:           hostenv.MustMarshalJSON(pl),
				})
			}
		}
	}
	if apiKey == "" {
		return errors.New("账号缺少有效 Windsurf 令牌，无法执行切号")
	}

	authObj := map[string]any{
		"name":         spi.NonEmptyOr(pl.Name, spi.NonEmptyOr(pl.Email, acc.Identity)),
		"email":        spi.NonEmptyOr(pl.Email, acc.Identity),
		"apiKey":       apiKey,
		"apiServerUrl": spi.NonEmptyOr(pl.APIServerURL, defaultLegacyAPIServer),
	}
	if creds.DevinUserStatusProto != "" {
		authObj["userStatusProtoBinaryBase64"] = creds.DevinUserStatusProto
	}
	if pl.DevinAcctID != "" {
		authObj["devinAccountId"] = pl.DevinAcctID
	}
	if pl.DevinOrgID != "" {
		authObj["devinOrgId"] = pl.DevinOrgID
	}
	encoded, err := json.Marshal(authObj)
	if err != nil {
		return err
	}
	dbPath := hostenv.VSCodeStateDBPath(dataRoot)
	items := map[string]string{
		windsurfAuthStatusKey: string(encoded),
		windsurfLoginHintKey:  spi.NonEmptyOr(pl.Email, acc.Identity),
	}
	if err = hostenv.WriteVSCodeItems(dbPath, items); err != nil {
		return err
	}
	// 跨平台安全存储就绪时同步写入加密 SecretStorage 会话提升兼容性（Windows 需 Local State，macOS/Linux 走系统密钥环）。
	if hostenv.IsElectronSafeStorageReady(dataRoot) {
		sessRaw, _ := json.Marshal([]map[string]any{{
			"id":          acc.ID,
			"accessToken": apiKey,
			"account": map[string]any{
				"id":    spi.NonEmptyOr(pl.DevinAcctID, acc.ID),
				"label": spi.NonEmptyOr(pl.Email, acc.Identity),
			},
			"scopes": []string{},
		}})
		_ = hostenv.WriteVSCodeSecretStorageForApp(dataRoot, windsurfSafeStorageApps, windsurfExtID, windsurfSecretKey, string(sessRaw))
	}
	return nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	label := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.Email, pl.Name))
	root := p.activeDataRoot()
	dbPath := hostenv.VSCodeStateDBPath(root)

	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, "留存 Windsurf state.vscdb 键级快照")
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, nil, nil, []spi.SQLiteKeyBackupSpec{
		{
			DBPath: dbPath,
			Table:  "ItemTable",
			Keys: []string{
				windsurfAuthStatusKey,
				windsurfLoginHintKey,
				hostenv.VSCodeSecretStorageKey(windsurfExtID, windsurfSecretKey),
			},
		},
	})
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, "正在关闭 Windsurf")
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("关闭客户端失败，已取消写入: %w", stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, "正在写入 Windsurf state.vscdb 认证状态")
	if err := p.injectIntoDataRoot(ctx, root, acc); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	var warn string
	restarted := false
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, "正在启动 Windsurf")
		if err := p.LaunchClient(ctx, ""); err != nil {
			warn = err.Error()
		} else {
			restarted = true
		}
	}
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: "已原子写入 Windsurf state.vscdb (windsurfAuthStatus)",
		Restarted:     restarted,
		RestartWarn:   warn,
	}, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	return p.dataRootCandidates()
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".windsurf", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(hostenv.VSCodeStateDBPath(profileDir))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "windsurf_auth", Label: "Windsurf 凭据", Status: "block", Message: "账号登录态已失效，请重新登录",
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if err := p.injectIntoDataRoot(ctx, req.Instance.ProfileDir, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New("未检测到 Windsurf 可执行程序")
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
	raw, ok, err := hostenv.ReadVSCodeItem(hostenv.VSCodeStateDBPath(profileDir), windsurfAuthStatusKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return false
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return false
	}
	diskKey := hostenv.FirstString(obj, "apiKey")
	if diskKey == "" {
		return false
	}
	creds := p.openCredentials(acc)
	if diskKey == creds.APIKey {
		return false
	}
	creds.APIKey = diskKey
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
	return err == nil
}

// --- TransferCapable & CockpitImportCapable ---

func (p *Plugin) ImportAliases() []string {
	return []string{"windsurf"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"windsurf_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	return strings.ToLower(spi.NonEmptyOr(pl.DevinAcctID, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(cmd.Identity, cmd.ID))))
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	apiKey := hostenv.FirstString(raw, "windsurf_api_key", "apiKey")
	authTok := hostenv.FirstString(raw, "windsurf_auth_token", "authToken")
	auth1 := hostenv.FirstString(raw, "devin_auth1_token", "devinAuth1Token")
	sessTok := hostenv.FirstString(raw, "devin_session_token", "devinSessionToken")
	tokType := hostenv.FirstString(raw, "windsurf_token_type", "tokenType")

	hasWSField := apiKey != "" || authTok != "" || auth1 != "" || sessTok != "" || tokType != ""
	if !hasWSField && lowHint != PlatformID {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if !hasWSField {
		apiKey = hostenv.FirstString(raw, "access_token", "token")
		if apiKey == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}

	email := hostenv.FirstString(raw, "github_email", "email")
	name := hostenv.FirstString(raw, "github_name", "name", "github_login")
	plan := hostenv.FirstString(raw, "copilot_plan", "plan_name", "planName")
	acctID := hostenv.FirstString(raw, "devin_account_id", "devinAccountId")
	orgID := hostenv.FirstString(raw, "devin_org_id", "devinOrgId")
	if tokType == "" {
		if auth1 != "" || strings.HasPrefix(apiKey, "devin-session-token$") || sessTok != "" {
			tokType = "devin-session"
		} else {
			tokType = "firebase"
		}
	}

	pl := Payload{
		Email:        email,
		Name:         name,
		TokenType:    tokType,
		APIServerURL: hostenv.FirstString(raw, "windsurf_api_server_url", "apiServerUrl"),
		PlanName:     plan,
		DevinAcctID:  acctID,
		DevinOrgID:   orgID,
	}
	creds := Credentials{
		APIKey:               apiKey,
		AuthToken:            authTok,
		DevinAuth1Token:      auth1,
		DevinSessionToken:    sessTok,
		DevinUserStatusProto: hostenv.FirstString(raw, "devin_user_status_proto_b64"),
	}
	nowMs := time.Now().UnixMilli()
	var q Quota
	if us, ok := raw["windsurf_user_status"].(map[string]any); ok {
		q, _, _ = extractWindsurfQuota(map[string]any{"userStatus": us}, nowMs)
	} else if ps, ok := raw["windsurf_plan_status"].(map[string]any); ok {
		q, _, _ = extractWindsurfQuota(map[string]any{"planStatus": ps}, nowMs)
	} else {
		q = Quota{PlanName: plan, UpdatedAt: nowMs}
	}

	ident := spi.NonEmptyOr(email, spi.NonEmptyOr(name, hostenv.FirstString(raw, "id")))
	id := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), makeAccountID(spi.NonEmptyOr(acctID, ident)))
	cmd := spi.UpsertAccountCmd{
		ID:                id,
		Platform:          PlatformID,
		Identity:          spi.NonEmptyOr(ident, id),
		DisplayName:       spi.NonEmptyOr(name, ident),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             hostenv.MustMarshalJSON(q),
		ImportRefKeys:     []string{email, name, acctID, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}
	return cmd, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}
