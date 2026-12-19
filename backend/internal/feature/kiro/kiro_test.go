package kiro

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestKiroHashQuotaSwitchWritebackAndLedger(t *testing.T) {
	hash := computeClientIDHash("https://view.awsapps.com/start")
	if !isValidClientIDHash(hash) {
		t.Fatalf("expected 40-char lowercase hex hash, got %q", hash)
	}

	// Quota parser (credits + free trial bonus)
	q := parseKiroQuota(map[string]any{
		"subscriptionInfo": map[string]any{"subscriptionTitle": "Kiro Pro", "type": "PRO"},
		"usageBreakdownList": []any{
			map[string]any{
				"usageLimitWithPrecision":   500.0,
				"currentUsageWithPrecision": 125.0,
				"freeTrialInfo": map[string]any{
					"usageLimitWithPrecision":   100.0,
					"currentUsageWithPrecision": 20.0,
					"daysRemaining":             12.0,
				},
			},
		},
	})
	if q.PlanName != "Kiro Pro" || !q.HasCredits || q.RemainingPercent != 75 || !q.HasBonus || q.BonusRemaining != 80 {
		t.Fatalf("unexpected parsed quota: %+v", q)
	}

	// Heterogeneous usageBreakdownList: must pick CREDIT as primary (not sum with non-credit buckets) while preserving all items in Breakdowns
	qMulti := parseKiroQuota(map[string]any{
		"subscriptionInfo": map[string]any{"subscriptionTitle": "Kiro Power", "type": "POWER"},
		"usageBreakdownList": []any{
			map[string]any{"resourceType": "INLINE_COMPLETIONS", "displayName": "Completions", "usageLimitWithPrecision": 9000.0, "currentUsageWithPrecision": 0.0},
			map[string]any{"type": "CREDIT", "resourceType": "CREDIT", "displayName": "Credits", "usageLimitWithPrecision": 1000.0, "currentUsageWithPrecision": 250.0},
		},
	})
	if !qMulti.HasCredits || qMulti.CreditsTotal != 1000 || qMulti.CreditsUsed != 250 || qMulti.RemainingPercent != 75 || len(qMulti.Breakdowns) != 2 {
		t.Fatalf("expected primary CREDIT bucket only (not summed with 9000 completions), got %+v", qMulti)
	}

	// profileArn region must override idcRegion in mgmtURL
	plugRegion := New()
	gotURL := plugRegion.mgmtURL("us-east-1", "arn:aws:codewhisperer:eu-west-1:123456789012:profile/abc")
	if gotURL == "" || gotURL[:36] != "https://management.eu-west-1.kiro.de" {
		t.Fatalf("expected eu-west-1 from profileArn, got %q", gotURL)
	}

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "builder@kiro.dev", UserID: "u_kr_1", LoginProvider: "BuilderId",
		AuthMethod: "IdC", IDCRegion: "us-east-1", IssuerURL: "https://view.awsapps.com/start",
		ClientID: "cid_123", ClientSecret: "csec_secret", AccessToken: "at_1", RefreshToken: "rt_1",
		ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	res, err := rt.SwitchAccount(ctx, PlatformID, acc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err == nil && !res.CredentialsVerified {
		t.Fatal("missing credential verification")
	}
	if err != nil || res.AccountID != acc.ID {
		t.Fatalf("SwitchAccount failed: res=%+v err=%v", res, err)
	}
	// Verify IdC secret stripped from kiro-auth-token.json and written to <hash>.json
	rawMain, err := os.ReadFile(plug.authTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	var mainDoc map[string]any
	if err := json.Unmarshal(rawMain, &mainDoc); err != nil {
		t.Fatal(err)
	}
	if _, leaked := mainDoc["clientSecret"]; leaked {
		t.Fatalf("expected clientSecret stripped from kiro-auth-token.json")
	}
	if _, err := os.Stat(filepath.Join(plug.ssoCacheDir(), hash+".json")); err != nil {
		t.Fatalf("expected IdC registration file <hash>.json: %v", err)
	}

	st, matched := plug.ReconcileClient(ctx, []spi.StoredAccount{acc}, acc.ID)
	if !st.Detected || matched != acc.ID || st.ActiveLabel != "builder@kiro.dev" {
		t.Fatalf("ReconcileClient mismatch: st=%+v matched=%s", st, matched)
	}
	namedAcc := acc
	namedAcc.DisplayName = "Builder Nick"
	proj := plug.ProjectAccount(namedAcc, time.Now().UnixMilli())
	if proj.Title != "builder@kiro.dev" {
		t.Fatalf("expected email-first Title=builder@kiro.dev, got %q", proj.Title)
	}
	namedRes, err := plug.SwitchAccount(ctx, namedAcc, spi.SwitchOptions{})
	if err != nil || namedRes.AccountLabel != "builder@kiro.dev" {
		t.Fatalf("expected email-first AccountLabel=builder@kiro.dev, got res=%+v err=%v", namedRes, err)
	}
	stNamed, _ := plug.ReconcileClient(ctx, []spi.StoredAccount{namedAcc}, namedAcc.ID)
	if stNamed.ActiveLabel != "builder@kiro.dev" {
		t.Fatalf("expected email-first ActiveLabel=builder@kiro.dev, got %q", stNamed.ActiveLabel)
	}

	// Verify credits ledger delta tracking
	now := time.Now().UnixMilli()
	plug.ledger.Observe(acc.ID, acc.Identity, &Quota{HasCredits: true, CreditsTotal: 500, CreditsUsed: 100, CreditsRemaining: 400, RemainingPercent: 80}, now-24*3600*1000)
	plug.ledger.Observe(acc.ID, acc.Identity, &Quota{HasCredits: true, CreditsTotal: 500, CreditsUsed: 140, CreditsRemaining: 360, RemainingPercent: 72}, now)
	entries := plug.CreditsLedger(ctx, acc.ID)
	if len(entries) != 2 || entries[0].DeltaCredits != 40 || entries[1].DeltaCredits != 0 {
		t.Fatalf("unexpected ledger entries (baseline must be Delta=0, next=40): %+v", entries)
	}
	burn, days, ok := plug.ledger.BurnStats(acc.ID, &Quota{HasCredits: true, CreditsTotal: 500, CreditsUsed: 140, CreditsRemaining: 360}, now)
	if !ok || burn != 40 || days != 9 {
		t.Fatalf("expected exact burn=40 days=9 (without inflating baseline 100), got burn=%v days=%v ok=%v", burn, days, ok)
	}

	san := plug.SanitizeExportAccount(spi.PortableAccount{
		Credentials: json.RawMessage(`{"accessToken":"at","refreshToken":"rt","clientSecret":"cs","authRaw":{"a":1},"profileRaw":{"arn":"a"},"usageRaw":{"big":1}}`),
	}, "encrypted")
	var got map[string]any
	if err := json.Unmarshal(san.Credentials, &got); err != nil {
		t.Fatalf("unmarshal sanitized creds: %v", err)
	}
	if _, leaked := got["usageRaw"]; leaked {
		t.Fatalf("expected usageRaw stripped on Kiro export")
	}
	if got["accessToken"] != "at" || got["clientSecret"] != "cs" || got["profileRaw"] == nil {
		t.Fatalf("expected essential Kiro creds preserved, got %+v", got)
	}
}

func TestKiroRefresh401RetryTransientNonReauthAndActiveStatus(t *testing.T) {
	var tokenStatus int
	var usageCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refreshToken":
			if tokenStatus != 0 && tokenStatus != http.StatusOK {
				w.WriteHeader(tokenStatus)
				_, _ = w.Write([]byte("upstream temporary error"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accessToken":  "at_refreshed",
				"refreshToken": "rt_refreshed",
				"expiresIn":    3600,
			})
		case "/Get-Usage-Limits":
			usageCalls++
			if r.Header.Get("Authorization") != "Bearer at_refreshed" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"userInfo":         map[string]any{"email": "dev@kiro.dev", "userId": "u1"},
				"subscriptionInfo": map[string]any{"subscriptionTitle": "Kiro Pro", "type": "PRO"},
				"usageBreakdownList": []any{map[string]any{
					"usageLimitWithPrecision": 500.0, "currentUsageWithPrecision": 100.0,
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	plug.AuthBaseURL = srv.URL
	plug.MgmtBaseURL = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	// 1. 临期续期遇到 503 临时错误：不得误标 RequiresReauth
	tokenStatus = http.StatusServiceUnavailable
	expiredAcc, _, _ := rt.Repo.UpsertAccount(ctx, plug.buildUpsertCmd(upsertInput{
		Email: "dev@kiro.dev", UserID: "u1", AuthMethod: "social",
		AccessToken: "at_old", RefreshToken: "rt_old", ExpiresAt: time.Now().Add(-time.Minute).UnixMilli(),
	}, ""))
	mut503, err := plug.RefreshAccount(ctx, expiredAcc, true)
	if err == nil {
		t.Fatalf("expected 503 refresh error")
	}
	if mut503.RequiresReauth != nil && *mut503.RequiresReauth {
		t.Fatalf("expected transient 503 NOT to set RequiresReauth")
	}

	// 1b. IdC 账号缺少 clientSecret 时绝不能回落到 Social /refreshToken
	idcBroken, _, _ := rt.Repo.UpsertAccount(ctx, plug.buildUpsertCmd(upsertInput{
		Email: "idc@kiro.dev", AuthMethod: "IdC", ClientID: "cid_only", ClientIDHash: computeClientIDHash("https://view.awsapps.com/start"),
		AccessToken: "at_old", RefreshToken: "rt_idc", ExpiresAt: time.Now().Add(-time.Minute).UnixMilli(),
	}, ""))
	mutIDC, err := plug.RefreshAccount(ctx, idcBroken, true)
	if err == nil || mutIDC.RequiresReauth == nil || !*mutIDC.RequiresReauth {
		t.Fatalf("expected IdC missing clientSecret to fail permanently with RequiresReauth, mut=%+v err=%v", mutIDC, err)
	}

	// 1c. Enterprise Start URL 必须校验 https://*.awsapps.com
	prodPlug := New()
	if _, err := prodPlug.startIDCOAuth(ctx, "enterprise", "https://evil.example.com/start", "us-east-1", ""); err == nil {
		t.Fatalf("expected non-awsapps.com enterprise start URL to be rejected")
	}

	// 1d. external_idp 刷新路径 & 403 TEMPORARILY_SUSPENDED 封禁识别
	var extRefreshed bool
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/v2.0/token":
			extRefreshed = true
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ext_at_new", "refresh_token": "ext_rt_new", "expires_in": 3600})
		case "/Get-Usage-Limits":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"reason":"TEMPORARILY_SUSPENDED"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer extSrv.Close()
	plug.AuthBaseURL = extSrv.URL
	plug.MgmtBaseURL = extSrv.URL
	extAcc, _, _ := rt.Repo.UpsertAccount(ctx, plug.buildUpsertCmd(upsertInput{
		Email: "ext@corp.dev", AuthMethod: "external_idp", ClientID: "entra-cid",
		AccessToken: "ext_at_old", RefreshToken: "ext_rt_old", ExpiresAt: time.Now().Add(-time.Minute).UnixMilli(),
		AuthRaw: map[string]any{"tokenEndpoint": extSrv.URL + "/oauth2/v2.0/token"},
	}, ""))
	mutBan, err := plug.RefreshAccount(ctx, extAcc, true)
	if err == nil || !extRefreshed || mutBan.Status == nil || *mutBan.Status != "banned" {
		t.Fatalf("expected external_idp refresh + 403 TEMPORARILY_SUSPENDED -> banned, extRefreshed=%v mut=%+v err=%v", extRefreshed, mutBan, err)
	}
	plug.AuthBaseURL = srv.URL
	plug.MgmtBaseURL = srv.URL

	// 2. Get-Usage-Limits 首次 401 -> 自动刷新 token + 重试一次 -> 成功且 Status="active"
	tokenStatus = http.StatusOK
	freshAcc, _, _ := rt.Repo.UpsertAccount(ctx, plug.buildUpsertCmd(upsertInput{
		Email: "dev@kiro.dev", UserID: "u1", AuthMethod: "social",
		AccessToken: "at_stale", RefreshToken: "rt_old", ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
	}, ""))
	mutOK, err := plug.RefreshAccount(ctx, freshAcc, true)
	if err != nil {
		t.Fatalf("expected 401 refresh+retry to succeed, got %v", err)
	}
	if usageCalls != 2 {
		t.Fatalf("expected 2 usage calls (401 then 200), got %d", usageCalls)
	}
	if mutOK.Status == nil || *mutOK.Status != "active" {
		t.Fatalf("expected Status=active, got %v", mutOK.Status)
	}
}

func TestKiroSwitchWritesProfileAndUsageWithoutProfileRaw(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	// 预建 state.vscdb 验证切号同步写入 kiro.kiroAgent usage 快照
	if err := hostenv.WriteVSCodeItems(plug.stateDBPath(), map[string]string{"seed": "1"}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "oauth@kiro.dev", UserID: "u_oauth_9", LoginProvider: "BuilderId",
		AuthMethod: "IdC", IDCRegion: "us-east-1", IssuerURL: "https://view.awsapps.com/start",
		ClientID: "cid_9", ClientSecret: "csec_9", AccessToken: "at_9", RefreshToken: "rt_9",
		TokenType: "Bearer", Scopes: "codewhisperer:completions",
		ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
		UsageRaw:  map[string]any{"userInfo": map[string]any{"email": "oauth@kiro.dev", "userId": "u_oauth_9"}},
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := plug.SwitchAccount(ctx, acc, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}

	// 1. 即使 ProfileRaw 为空也必须生成 profile.json
	profRaw, err := os.ReadFile(plug.profilePath())
	if err != nil {
		t.Fatalf("expected profile.json written even without ProfileRaw: %v", err)
	}
	var prof map[string]any
	if err := json.Unmarshal(profRaw, &prof); err != nil {
		t.Fatal(err)
	}
	if prof["arn"] != "u_oauth_9" || prof["name"] != "BuilderId" || prof["email"] != "oauth@kiro.dev" || prof["userId"] != "u_oauth_9" || prof["loginProvider"] != "BuilderId" {
		t.Fatalf("unexpected profile.json: %+v", prof)
	}

	// 2. kiro-auth-token.json 包含双命名兼容字段
	tokRaw, err := os.ReadFile(plug.authTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	var tokDoc map[string]any
	if err := json.Unmarshal(tokRaw, &tokDoc); err != nil {
		t.Fatal(err)
	}
	if tokDoc["loginProvider"] != "BuilderId" || tokDoc["idcRegion"] != "us-east-1" || tokDoc["idc_region"] != "us-east-1" ||
		tokDoc["issuerUrl"] != "https://view.awsapps.com/start" || tokDoc["clientId"] != "cid_9" || tokDoc["tokenType"] != "Bearer" ||
		tokDoc["email"] != "oauth@kiro.dev" || tokDoc["userId"] != "u_oauth_9" || tokDoc["user_id"] != "u_oauth_9" {
		t.Fatalf("missing expected kiro-auth-token.json fields: %+v", tokDoc)
	}

	// 3. state.vscdb 写入 kiro.kiroAgent usage 快照
	usageVal, ok, err := hostenv.ReadVSCodeItem(plug.stateDBPath(), kiroLocalUsageDBKey)
	if err != nil || !ok || usageVal == "" {
		t.Fatalf("expected kiro.kiroAgent usage snapshot written to state.vscdb: ok=%v err=%v", ok, err)
	}
}
