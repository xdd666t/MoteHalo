package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

func makeTeamMemberTokens(t *testing.T, email, userID, accountID, orgID string, expUnix int64) (accessTok, idTok string) {
	t.Helper()
	accessTok = makeCodexTestJWT(t, map[string]any{
		"sub": "auth0|" + userID,
		"exp": expUnix,
		"https://api.openai.com/profile": map[string]any{
			"email": email,
		},
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_user_id":    userID,
			"chatgpt_plan_type":  "team",
			"organization_id":    orgID,
		},
	})
	idTok = makeCodexTestJWT(t, map[string]any{
		"sub":   "auth0|" + userID,
		"email": email,
		"exp":   expUnix,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_user_id":    userID,
			"chatgpt_plan_type":  "team",
			"organization_id":    orgID,
		},
	})
	return accessTok, idTok
}

func TestCodexSharedTeamWorkspaceIsolationReconcileAndSwitch(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var tokenRefreshHits atomic.Int32
	var usageHits atomic.Int32
	plug := New()
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, cfg appserver.LaunchConfig) (appserver.Session, error) {
		rawAuth, _ := os.ReadFile(filepath.Join(cfg.CodexHome, "auth.json"))
		var af proto.AuthFile
		_ = json.Unmarshal(rawAuth, &af)
		accessTok := ""
		if af.Tokens != nil {
			accessTok = af.Tokens.AccessToken
		}
		ident := ExtractIdentity("", accessTok)
		return &fakeAppServerSession{
			readAccFn: func(_ context.Context, refreshToken bool) (appserver.AccountReadResult, error) {
				if refreshToken {
					tokenRefreshHits.Add(1)
					return appserver.AccountReadResult{}, errors.New("should_not_refresh")
				}
				return appserver.AccountReadResult{AccountType: "chatgpt", UserID: ident.UserID, PlanType: "team"}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				usageHits.Add(1)
				return appserver.RateLimitsResult{
					AccountID: "ws-team-shared", PlanType: "team",
					Primary:   &appserver.RateLimitWindow{UsedPercent: 20, WindowDurationMins: 300},
					Secondary: &appserver.RateLimitWindow{UsedPercent: 10, WindowDurationMins: 10080},
				}, nil
			},
		}, nil
	})
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	rt.Env.ProcLauncher = hostenv.NoopClientLauncher{}
	defer rt.Close()

	ctx := context.Background()
	nowSec := time.Now().Unix()
	staAT, staID := makeTeamMemberTokens(t, "sta@example.com", "user-STA", "ws-team-shared", "org-shared", nowSec+3600)
	shixAT, shixID := makeTeamMemberTokens(t, "shix@example.com", "user-SHIX", "ws-team-shared", "org-shared", nowSec+7200)
	wadAT, wadID := makeTeamMemberTokens(t, "wad@example.com", "user-WAD", "ws-team-shared", "org-shared", nowSec+7200)

	// 1. 复现历史脏数据：sta 排在第一位，且其存储的凭据已被旧版本串号为 shix 的 token（含相同 refresh_token）。
	staAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_01_sta", Platform: PlatformID, Identity: "sta@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared",
			UserID: "user-STA", PlanType: "team", TokenRevoked: true, TokenGeneration: 2, TokenUpdatedAt: nowSec - 60,
		}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: shixAT, IDToken: shixID, RefreshToken: "rt-shix"}),
	})
	if err != nil {
		t.Fatalf("upsert sta: %v", err)
	}
	shixAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_02_shix", Platform: PlatformID, Identity: "shix@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared",
			UserID: "user-SHIX", PlanType: "team", TokenGeneration: 1, TokenUpdatedAt: nowSec,
		}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: shixAT, IDToken: shixID, RefreshToken: "rt-shix"}),
	})
	if err != nil {
		t.Fatalf("upsert shix: %v", err)
	}
	wadAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_03_wad", Platform: PlatformID, Identity: "wad@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared",
			UserID: "user-WAD", PlanType: "team", TokenGeneration: 1, TokenUpdatedAt: nowSec,
		}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: wadAT, IDToken: wadID, RefreshToken: "rt-wad"}),
	})
	if err != nil {
		t.Fatalf("upsert wad: %v", err)
	}

	// 本机 auth.json 当前是 shix
	if err := os.MkdirAll(plug.codexHomeDir(), 0o700); err != nil {
		t.Fatalf("mkdir codex home: %v", err)
	}
	writeDiskAuth := func(at, idTok, rtTok string) {
		raw, _ := json.Marshal(map[string]any{
			"auth_mode": "chatgpt",
			"tokens": map[string]any{
				"access_token":  at,
				"id_token":      idTok,
				"refresh_token": rtTok,
				"account_id":    "ws-team-shared",
			},
			"last_refresh": time.Unix(nowSec+100, 0).UTC().Format(time.RFC3339),
		})
		if wErr := os.WriteFile(plug.authJSONPath(), raw, 0o600); wErr != nil {
			t.Fatalf("write auth.json: %v", wErr)
		}
	}
	writeDiskAuth(shixAT, shixID, "rt-shix")

	// 2. ReconcileClient 必须准确认出 shix，即使 sta 排在列表首位且历史 refresh_token 相同
	accs, _ := rt.Repo.ListAccounts(ctx, PlatformID)
	st, matchedID := plug.ReconcileClient(ctx, accs, staAcc.ID)
	if matchedID != shixAcc.ID || st.ActiveAccountID != shixAcc.ID {
		t.Fatalf("expected ReconcileClient to match shix (%s), got matched=%q active=%q", shixAcc.ID, matchedID, st.ActiveAccountID)
	}

	// 3. 切号到 wad 后，ReconcileClient 必须跟切到 wad，而不是卡回 sta
	if _, err := rt.SwitchAccount(ctx, PlatformID, wadAcc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true}); err != nil {
		t.Fatalf("SwitchAccount wad: %v", err)
	}
	snap, err := rt.BuildPlatformSnapshot(ctx, PlatformID)
	if err != nil {
		t.Fatalf("BuildPlatformSnapshot: %v", err)
	}
	if snap.ActiveAccountID != wadAcc.ID {
		t.Fatalf("expected ActiveAccountID to switch to wad (%s), got %q", wadAcc.ID, snap.ActiveAccountID)
	}

	// 4. 刷新已串号的 sta：严禁挪用 shix/wad 的 refresh_token 发起网络刷新，必须拦截并置 RequiresReauth=true
	mut, refErr := plug.RefreshAccount(ctx, staAcc, true)
	if !errors.Is(refErr, proto.ErrIdentityMismatch) {
		t.Fatalf("expected ErrIdentityMismatch refreshing contaminated sta, got %v", refErr)
	}
	if mut.RequiresReauth == nil || !*mut.RequiresReauth {
		t.Fatalf("expected RequiresReauth=true for contaminated sta, got %+v", mut)
	}
	if tokenRefreshHits.Load() != 0 || usageHits.Load() != 0 {
		t.Fatalf("expected zero network hits for contaminated sta, got refresh=%d usage=%d", tokenRefreshHits.Load(), usageHits.Load())
	}

	// 5. 保活已串号的 sta 同样严禁轮换他人的 refresh_token
	staExpiredAT, _ := makeTeamMemberTokens(t, "shix@example.com", "user-SHIX", "ws-team-shared", "org-shared", nowSec-600)
	staForKeepalive := staAcc
	staForKeepalive.RequiresReauth = false
	staForKeepalive.Payload = hostenv.MustMarshalJSON(Payload{
		AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared",
		UserID: "user-STA", PlanType: "team", TokenRevoked: false, TokenUpdatedAt: nowSec - 9*24*3600,
	})
	staForKeepalive.CredentialsSealed = plug.sealCredentials(Credentials{AccessToken: staExpiredAT, IDToken: shixID, RefreshToken: "rt-shix"})
	kaRes, kaErr := plug.KeepaliveToken(ctx, staForKeepalive, false, time.Now().UnixMilli())
	if !errors.Is(kaErr, proto.ErrIdentityMismatch) || !kaRes.HasMutation || kaRes.Mutation.RequiresReauth == nil || !*kaRes.Mutation.RequiresReauth {
		t.Fatalf("expected KeepaliveToken to block contaminated creds and set RequiresReauth, got res=%+v err=%v", kaRes, kaErr)
	}
	if tokenRefreshHits.Load() != 0 {
		t.Fatalf("expected KeepaliveToken not to call /oauth/token on contaminated creds, got %d", tokenRefreshHits.Load())
	}

	// 6. 切号到已串号账号（即使未标 TokenRevoked）也必须拦截，不能把别人凭据写入 auth.json
	if _, swErr := plug.SwitchAccount(ctx, staForKeepalive, spi.SwitchOptions{AutoIdleWriteOnly: true}); swErr == nil {
		t.Fatalf("expected SwitchAccount to block contaminated account")
	}

	// 7. 自愈验证：当用户本机重新登录回 sta 本人（即便 exp 早于污染 token），RefreshAccount 应自动自愈并清除异常与已撤销标记
	writeDiskAuth(staAT, staID, "rt-sta-real")
	healedMut, healErr := plug.RefreshAccount(ctx, staAcc, true)
	if healErr != nil {
		t.Fatalf("expected RefreshAccount to self-heal sta from matching local auth.json, got %v", healErr)
	}
	var healedPl Payload
	_ = json.Unmarshal(healedMut.Payload, &healedPl)
	if healedPl.TokenRevoked {
		t.Fatalf("expected TokenRevoked cleared after self-heal")
	}
	if healedMut.RequiresReauth == nil || *healedMut.RequiresReauth {
		t.Fatalf("expected RequiresReauth=false after self-heal, got %+v", healedMut.RequiresReauth)
	}
	if usageHits.Load() != 1 {
		t.Fatalf("expected 1 usage request after self-heal, got %d", usageHits.Load())
	}
}

func TestCodexSharedTeamWorkspaceLocalSyncDoesNotCrossContaminate(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	plug := New()
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, cfg appserver.LaunchConfig) (appserver.Session, error) {
		rawAuth, _ := os.ReadFile(filepath.Join(cfg.CodexHome, "auth.json"))
		var af proto.AuthFile
		_ = json.Unmarshal(rawAuth, &af)
		accessTok := ""
		if af.Tokens != nil {
			accessTok = af.Tokens.AccessToken
		}
		ident := ExtractIdentity("", accessTok)
		return &fakeAppServerSession{
			readAccFn: func(_ context.Context, _ bool) (appserver.AccountReadResult, error) {
				return appserver.AccountReadResult{AccountType: "chatgpt", UserID: ident.UserID, PlanType: "team"}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				return appserver.RateLimitsResult{
					AccountID: "ws-team-shared", PlanType: "team",
					Primary:   &appserver.RateLimitWindow{UsedPercent: 15, WindowDurationMins: 300},
					Secondary: &appserver.RateLimitWindow{UsedPercent: 5, WindowDurationMins: 10080},
				}, nil
			},
		}, nil
	})
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	nowSec := time.Now().Unix()
	aliceAT, aliceID := makeTeamMemberTokens(t, "alice@example.com", "user-ALICE", "ws-team-shared", "org-shared", nowSec+1800)
	bobAT, bobID := makeTeamMemberTokens(t, "bob@example.com", "user-BOB", "ws-team-shared", "org-shared", nowSec+7200)

	aliceAcc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_alice", Platform: PlatformID, Identity: "alice@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared", UserID: "user-ALICE", PlanType: "team", TokenUpdatedAt: nowSec - 100}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: aliceAT, IDToken: aliceID, RefreshToken: "rt-alice"}),
	})
	_, _, _ = rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_bob", Platform: PlatformID, Identity: "bob@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-team-shared", OrganizationID: "org-shared", UserID: "user-BOB", PlanType: "team", TokenUpdatedAt: nowSec}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: bobAT, IDToken: bobID, RefreshToken: "rt-bob"}),
	})

	// 本机 auth.json 为 bob（拥有更新的 exp 和 last_refresh）
	_ = os.MkdirAll(plug.codexHomeDir(), 0o700)
	bobDiskRaw, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"access_token":  bobAT,
			"id_token":      bobID,
			"refresh_token": "rt-bob-rotated",
			"account_id":    "ws-team-shared",
		},
		"last_refresh": time.Unix(nowSec+300, 0).UTC().Format(time.RFC3339),
	})
	_ = os.WriteFile(plug.authJSONPath(), bobDiskRaw, 0o600)

	// 刷新 alice 绝不能把 bob 的本机 token 覆盖写入 alice
	if _, err := plug.RefreshAccount(ctx, aliceAcc, true); err != nil {
		t.Fatalf("RefreshAccount alice failed: %v", err)
	}
	latestAlice, _, _ := rt.Repo.GetAccount(ctx, PlatformID, aliceAcc.ID)
	gotAliceCreds := plug.openCredentials(latestAlice)
	if gotAliceCreds.RefreshToken != "rt-alice" || gotAliceCreds.AccessToken != aliceAT {
		t.Fatalf("alice credentials were contaminated by bob! got refresh=%q", gotAliceCreds.RefreshToken)
	}

	// 空闲回写 alice 绝不能覆写本机 bob 的 auth.json
	plug.writeBackLocalAuthIfMatchingAndIdle(ctx, latestAlice, gotAliceCreds, proto.DecodePayload(latestAlice), gotAliceCreds)
	diskAfter, _ := os.ReadFile(plug.authJSONPath())
	if !strings.Contains(string(diskAfter), "rt-bob-rotated") {
		t.Fatalf("alice idle writeback overwrote bob auth.json!")
	}
}

func TestCodexExtractIdentityPrefersChatGPTUserIDAndHandlesLegacySub(t *testing.T) {
	nowSec := time.Now().Unix()
	// accessToken 只有 auth0 sub，idToken 才有 chatgpt_user_id
	accessOnlySub := makeCodexTestJWT(t, map[string]any{
		"sub": "auth0|65f001",
		"exp": nowSec + 3600,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "ws-legacy-1",
			"chatgpt_plan_type":  "team",
		},
	})
	idWithUserID := makeCodexTestJWT(t, map[string]any{
		"sub":   "auth0|65f001",
		"email": "legacy@example.com",
		"exp":   nowSec + 3600,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "ws-legacy-1",
			"chatgpt_user_id":    "user-canonical-99",
		},
	})
	ident := ExtractIdentity(idWithUserID, accessOnlySub)
	if ident.UserID != "user-canonical-99" {
		t.Fatalf("expected chatgpt_user_id from idToken to win over accessToken sub, got %q", ident.UserID)
	}

	// 历史账号 payload 存了 auth0|65f001，app-server 返回 user-canonical-99 时应兼容并自动升级为 canonical user_id
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readAccFn: func(_ context.Context, _ bool) (appserver.AccountReadResult, error) {
				return appserver.AccountReadResult{AccountType: "chatgpt", UserID: "user-canonical-99", PlanType: "team"}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				return appserver.RateLimitsResult{
					AccountID: "ws-legacy-1", PlanType: "team",
					Primary: &appserver.RateLimitWindow{UsedPercent: 10, WindowDurationMins: 300},
				}, nil
			},
		}, nil
	})
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	legacyAcc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_legacy", Platform: PlatformID, Identity: "legacy@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-legacy-1", UserID: "auth0|65f001", PlanType: "team"}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: accessOnlySub, IDToken: idWithUserID}),
	})
	mut, err := plug.RefreshAccount(ctx, legacyAcc, true)
	if err != nil {
		t.Fatalf("expected legacy auth0 sub to succeed and upgrade, got %v", err)
	}
	var outPl Payload
	_ = json.Unmarshal(mut.Payload, &outPl)
	if outPl.UserID != "user-canonical-99" {
		t.Fatalf("expected legacy UserID upgraded to user-canonical-99, got %q", outPl.UserID)
	}

	// 若 payload 与响应均为 canonical user_id 但归属不同人，必须报错并置 RequiresReauth=true
	mismatchAcc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_mismatch", Platform: PlatformID, Identity: "other@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-legacy-1", UserID: "user-other-11", PlanType: "team"}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: accessOnlySub}),
	})
	mmMut, mmErr := plug.RefreshAccount(ctx, mismatchAcc, true)
	if !errors.Is(mmErr, proto.ErrIdentityMismatch) {
		t.Fatalf("expected ErrIdentityMismatch on response user_id mismatch, got %v", mmErr)
	}
	if mmMut.RequiresReauth == nil || !*mmMut.RequiresReauth {
		t.Fatalf("expected RequiresReauth=true on response user_id mismatch, got %+v", mmMut)
	}
}
