package proto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

// UpsertAPIKey 新增或更新 Codex API Key（含中转站 Base URL、模型与可选双轨 OAuth 绑定）。
func UpsertAPIKey(ctx context.Context, store spi.PlatformStore, host spi.HostServices, in APIKeyInput) (spi.StoredAccount, error) {
	rawKey := strings.TrimSpace(in.APIKey)
	if rawKey == "" && strings.TrimSpace(in.ID) == "" {
		return spi.StoredAccount{}, errors.New("API Key 不能为空")
	}
	var existing *spi.StoredAccount
	if strings.TrimSpace(in.ID) != "" {
		if acc, found, _ := store.GetAccount(ctx, strings.TrimSpace(in.ID)); found {
			existing = &acc
		}
	}
	var pl Payload
	var creds Credentials
	if existing != nil {
		pl = DecodePayload(*existing)
		if m := hostenv.UnsealJSONMap(host, existing.CredentialsSealed); m != nil {
			creds.APIKey = hostenv.FirstString(m, "apiKey")
		}
	}
	pl.AuthMode, pl.PlanType = "apikey", "API_KEY"
	pl.APIBaseURL, pl.APIModel = strings.TrimSpace(in.BaseURL), strings.TrimSpace(in.Model)
	if in.BoundOAuthAccountID != nil {
		pl.BoundOAuthAccountID = strings.TrimSpace(*in.BoundOAuthAccountID)
	}
	if pl.APIBaseURL == "" {
		pl.BoundOAuthAccountID = ""
	}
	if rawKey != "" {
		creds.APIKey = rawKey
		pl.APIKeyMasked = spi.MaskSecret(rawKey)
	}
	sealed := hostenv.SealJSONMap(host, map[string]any{"apiKey": creds.APIKey})
	label := strings.TrimSpace(in.Name)
	if label == "" {
		if existing != nil && existing.DisplayName != "" {
			label = existing.DisplayName
		} else {
			label = "API Key (" + pl.APIKeyMasked + ")"
		}
	}
	id := spi.NonEmptyOr(strings.TrimSpace(in.ID), spi.StableID("codex_key", rawKey))
	acc, _, err := store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, Identity: label, DisplayName: label,
		Notes: strings.TrimSpace(in.Notes), CredentialsSealed: sealed,
		Payload: hostenv.MustMarshalJSON(pl), MarkUsed: true,
	})
	return acc, err
}

// NormalizeEndpoint 规范化自定义端点用于大小写与尾斜杠无关的匹配。
func NormalizeEndpoint(raw string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
}

// ResolveBoundOAuthAccount 校验并按需刷新指定绑定 OAuth 账号，返回可用于写入 auth.json 的凭据载荷。
func ResolveBoundOAuthAccount(
	ctx context.Context,
	store spi.PlatformStore,
	boundAccountID string,
	openCreds func(spi.StoredAccount) Credentials,
	refreshFn func(context.Context, spi.StoredAccount, Payload) (spi.StoredAccount, Payload, Credentials, []string, error),
) (Payload, Credentials, string, []string, error) {
	id := strings.TrimSpace(boundAccountID)
	if id == "" {
		return Payload{}, Credentials{}, "", nil, errors.New("OAuth 账号 ID 不能为空")
	}
	if store == nil {
		return Payload{}, Credentials{}, "", nil, errors.New("账号存储尚未初始化")
	}
	boundAcc, found, err := store.GetAccount(ctx, id)
	if err != nil || !found {
		return Payload{}, Credentials{}, "", nil, errors.New("绑定的 Codex OAuth 账号不存在，请重新选择")
	}
	boundPL := DecodePayload(boundAcc)
	if strings.EqualFold(boundPL.AuthMode, "apikey") {
		return Payload{}, Credentials{}, "", nil, errors.New("仅支持绑定 ChatGPT OAuth 账号，不能绑定 API Key 账号")
	}
	if err := ValidateSwitchPreconditions(boundAcc, boundPL); err != nil {
		return Payload{}, Credentials{}, "", nil, fmt.Errorf("绑定的 OAuth 账号不可用: %w", err)
	}
	if mismatchMsg := CheckCredentialIdentityMismatch(boundAcc, boundPL, openCreds(boundAcc)); mismatchMsg != "" {
		return Payload{}, Credentials{}, "", nil, errors.New(mismatchMsg)
	}
	boundAcc, boundPL, boundCreds, warns, err := refreshFn(ctx, boundAcc, boundPL)
	if err != nil {
		return Payload{}, Credentials{}, "", nil, err
	}
	if strings.TrimSpace(boundCreds.AccessToken) == "" {
		return Payload{}, Credentials{}, "", nil, errors.New("绑定的 OAuth 账号缺少有效 access_token")
	}
	return boundPL, boundCreds, spi.NonEmptyOr(boundAcc.Identity, boundAcc.DisplayName), warns, nil
}

// BuildSwitchAuthAndBearer 按目标账号是否配置双轨 OAuth 绑定，生成 auth.json 载荷与 config.toml 内联 Bearer Token。
func BuildSwitchAuthAndBearer(
	ctx context.Context,
	store spi.PlatformStore,
	pl Payload,
	creds Credentials,
	openCreds func(spi.StoredAccount) Credentials,
	refreshFn func(context.Context, spi.StoredAccount, Payload) (spi.StoredAccount, Payload, Credentials, []string, error),
) (map[string]any, string, []string, error) {
	if strings.EqualFold(pl.AuthMode, "apikey") && strings.TrimSpace(pl.APIBaseURL) != "" && strings.TrimSpace(pl.BoundOAuthAccountID) != "" {
		if strings.TrimSpace(creds.APIKey) == "" {
			return nil, "", nil, errors.New("API Key 账号缺少有效密钥")
		}
		boundPL, boundCreds, _, warns, err := ResolveBoundOAuthAccount(ctx, store, pl.BoundOAuthAccountID, openCreds, refreshFn)
		if err != nil {
			return nil, "", nil, err
		}
		nextPayload, err := BuildAuthPayload(boundPL, boundCreds)
		if err != nil {
			return nil, "", nil, err
		}
		return nextPayload, strings.TrimSpace(creds.APIKey), warns, nil
	}
	nextPayload, err := BuildAuthPayload(pl, creds)
	if err != nil {
		return nil, "", nil, err
	}
	return nextPayload, "", nil, nil
}

// VerifyWrittenAuthReadback 校验写盘后的 auth.json 是否与目标账号（或双轨 OAuth 绑定态）一致。
func VerifyWrittenAuthReadback(raw []byte, acc spi.StoredAccount, pl Payload, creds Credentials, bearerToken string) bool {
	if strings.TrimSpace(bearerToken) != "" {
		var af AuthFile
		if json.Unmarshal(raw, &af) != nil {
			return false
		}
		return af.Tokens != nil && strings.TrimSpace(af.Tokens.AccessToken) != ""
	}
	return ScoreRawAccountMatch(raw, acc, pl, creds) >= 2
}

// MatchDualTrackAPIKeyAccount 按 config.toml 自定义端点与内联 Bearer Token 识别当前激活的双轨中转站 API Key 账号。
func MatchDualTrackAPIKeyAccount(cfgPath string, accs []spi.StoredAccount, openCreds func(spi.StoredAccount) Credentials) (spi.StoredAccount, bool) {
	baseURL, _, bearerToken := ParseConfigTOMLProvider(cfgPath)
	normURL := NormalizeEndpoint(baseURL)
	tok := strings.TrimSpace(bearerToken)
	if normURL == "" || tok == "" {
		return spi.StoredAccount{}, false
	}
	for _, a := range accs {
		pl := DecodePayload(a)
		if !strings.EqualFold(pl.AuthMode, "apikey") || NormalizeEndpoint(pl.APIBaseURL) != normURL {
			continue
		}
		if strings.TrimSpace(openCreds(a).APIKey) == tok {
			return a, true
		}
	}
	return spi.StoredAccount{}, false
}

// BindAPIKeyOAuthParams 封装中转站 API Key 绑定 OAuth 账号所需的最小依赖端口。
type BindAPIKeyOAuthParams struct {
	Svc             spi.RuntimeServices
	ConfigTOMLPath  string
	RestartOnSwitch bool
	IsProxyActive   func() bool
	ReadLocalAuth   func() ([]byte, error)
	OpenCreds       func(spi.StoredAccount) Credentials
	RefreshFn       func(context.Context, spi.StoredAccount, Payload) (spi.StoredAccount, Payload, Credentials, []string, error)
	SwitchFn        func(context.Context, spi.StoredAccount, spi.SwitchOptions) (spi.SwitchResult, error)
}

// BindAPIKeyOAuth 为自定义中转站 API Key 账号绑定或解绑 OAuth 身份，若该账号当前激活则立即热写入。
func BindAPIKeyOAuth(ctx context.Context, p BindAPIKeyOAuthParams, accountID, oauthAccountID, taskID string) (bool, string, error) {
	accID, oauthID := strings.TrimSpace(accountID), strings.TrimSpace(oauthAccountID)
	if accID == "" {
		return false, "", errors.New("目标 API Key 账号 ID 不能为空")
	}
	acc, found, err := p.Svc.Store.GetAccount(ctx, accID)
	if err != nil || !found {
		return false, "", errors.New("目标 API Key 账号不存在")
	}
	pl := DecodePayload(acc)
	if !strings.EqualFold(pl.AuthMode, "apikey") {
		return false, "", errors.New("仅 API Key 账号支持绑定 OAuth 登录身份")
	}
	if oauthID != "" && strings.TrimSpace(pl.APIBaseURL) == "" {
		return false, "", errors.New("请先为该 API Key 账号填写自定义 Base URL（中转站地址）后再绑定 OAuth")
	}
	if oauthID != "" {
		if _, _, _, _, err = ResolveBoundOAuthAccount(ctx, p.Svc.Store, oauthID, p.OpenCreds, p.RefreshFn); err != nil {
			return false, "", err
		}
	}

	wasActive := isAPIKeyActiveLocally(ctx, p, acc.ID)
	pl.BoundOAuthAccountID = oauthID
	updated, err := p.Svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	if err != nil {
		return false, "", err
	}

	hotApplied, warning := false, ""
	if wasActive {
		warning, err = hotApplyAPIKeyOAuth(ctx, p, updated, taskID)
		if err != nil {
			return false, "", err
		}
		hotApplied = true
	}
	if p.Svc.Events != nil {
		p.Svc.Events.InvalidateReconcileCache()
		p.Svc.Events.NotifyPlatformChanged(PlatformID)
	}
	return hotApplied, warning, nil
}

func isAPIKeyActiveLocally(ctx context.Context, p BindAPIKeyOAuthParams, targetID string) bool {
	if p.IsProxyActive != nil && p.IsProxyActive() {
		return false
	}
	accs, err := p.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return false
	}
	if matched, ok := MatchDualTrackAPIKeyAccount(p.ConfigTOMLPath, accs, p.OpenCreds); ok {
		return matched.ID == targetID
	}
	if raw, rErr := p.ReadLocalAuth(); rErr == nil && len(raw) > 0 {
		if matched, ok := MatchBestAccount(raw, accs, p.OpenCreds); ok {
			return matched.ID == targetID
		}
	}
	return false
}

func hotApplyAPIKeyOAuth(ctx context.Context, p BindAPIKeyOAuthParams, updated spi.StoredAccount, taskID string) (string, error) {
	label := spi.NonEmptyOr(updated.DisplayName, updated.Identity)
	opID := strings.TrimSpace(taskID)
	rest := "skipped"
	if p.RestartOnSwitch {
		rest = "pending"
	}
	if p.Svc.SwitchSafety != nil && opID != "" {
		p.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, PlatformID, updated.ID, label, "manual", []spi.SwitchProgressStep{
			{Key: "prepare", Title: "校验 OAuth 绑定配置", Status: "running", Detail: "正在校验目标账号并留存切前快照"},
			{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
			{Key: "write_creds", Title: "热写入双轨登录凭据", Status: "pending"},
			{Key: "cooldown", Title: "自然冷却等待", Status: rest},
			{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
			{Key: "verify", Title: "核验状态就绪", Status: "pending"},
		})
	}
	res, sErr := p.SwitchFn(ctx, updated, spi.SwitchOptions{
		Platform: PlatformID, AccountID: updated.ID, OperationID: opID, Trigger: "manual", AutoIdleWriteOnly: !p.RestartOnSwitch,
	})
	if p.Svc.SwitchSafety != nil && opID != "" {
		msg := "已热更新 OAuth 绑定"
		if sErr != nil {
			msg = sErr.Error()
		}
		p.Svc.SwitchSafety.FinishCustomSwitchProgress(opID, PlatformID, updated.ID, label, "manual", msg, res.RestartWarn, sErr)
	}
	return res.RestartWarn, sErr
}
