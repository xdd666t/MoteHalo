package cursor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestCursorTokenNormalizeDPoPQuotaWalletAndSwitch(t *testing.T) {
	// 1. Cookie / uid::jwt normalization
	tok, uid := normalizeAccessToken("WorkosCursorSessionToken=user_42%3A%3Ajwt.payload.sig; Path=/")
	if tok != "jwt.payload.sig" || uid != "user_42" {
		t.Fatalf("unexpected normalize result: tok=%q uid=%q", tok, uid)
	}

	// 2. DPoP session block
	if _, err := parsePollResponse([]byte(`{"accessToken":"a","refreshToken":"session_rt_xyz","tokenType":"DPoP"}`)); err == nil {
		t.Fatalf("expected DPoP device-bound response rejected")
	}

	// 3. gRPC-Web wallet protobuf decoder (field 2 -> field 1 varint = -2500 cents -> +2500 cents)
	// Let's encode field 1 varint = uint64(-2500) -> Wait: in two's complement int64(-2500) encoded as uvarint:
	inner := make([]byte, 0, 16)
	inner = append(inner, 0x08) // field 1, wire 0
	var vbuf [10]byte
	negVal := int64(-2500)
	vn := binary.PutUvarint(vbuf[:], uint64(negVal))
	inner = append(inner, vbuf[:vn]...)
	msg := append([]byte{0x12, byte(len(inner))}, inner...) // field 2, wire 2
	trailer := []byte("grpc-status: 0\r\n")
	frame := make([]byte, 0, 5+len(msg)+5+len(trailer))
	frame = append(frame, 0x00, 0, 0, 0, byte(len(msg)))
	frame = append(frame, msg...)
	frame = append(frame, 0x80, 0, 0, 0, byte(len(trailer)))
	frame = append(frame, trailer...)
	cents, ok, err := decodeWalletBalanceGRPCWeb(frame)
	if err != nil || !ok || cents != 2500 {
		t.Fatalf("unexpected wallet balance: cents=%d ok=%v err=%v", cents, ok, err)
	}

	// 4. Unified & Legacy quota parser
	q := parseCursorQuota("pro", false, map[string]any{
		"individualUsage": map[string]any{
			"plan": map[string]any{"includedSpend": 500.0, "limit": 2000.0},
		},
	}, nil)
	if q.PlanBadge != "PRO" || !q.HasUsage || q.UsedPercent != 25 || q.RemainingPercent != 75 {
		t.Fatalf("unexpected legacy quota: %+v", q)
	}

	// 5. CSV & API usage parser: stable index-independent ID across sync shifts & API/CSV fallback + errored event status
	csvData := "Date,Kind,Model,Input (w/o Cache Write),Cache Read,Output Tokens,Cost\n2026-04-01T10:00:00Z,Included,claude-3-7-sonnet,1000,500,300,$0.12\n2026-04-01T10:05:00Z,\"Errored, No Charge\",claude-3-7-sonnet,0,0,0,$0\n"
	evs, ok := parseUsageCSVBytes([]byte(csvData), "cur_1", "dev@cursor.sh")
	if !ok || len(evs) != 2 || evs[0].InputTokens != 1000 || evs[0].CacheReadTokens != 500 || evs[1].Status != "error" {
		t.Fatalf("unexpected CSV parse result: ok=%v evs=%+v", ok, evs)
	}
	apiEvs := parseEventObjects([]map[string]any{
		{"timestamp": "2026-04-01T10:10:00Z", "model": "claude-3-7-sonnet", "kind": "Included", "tokenUsage": map[string]any{"inputTokens": 200, "outputTokens": 50}},
		{"timestamp": "2026-04-01T10:00:00Z", "model": "claude-3-7-sonnet", "kind": "Included", "tokenUsage": map[string]any{"inputTokens": 1000, "cacheReadTokens": 500, "outputTokens": 300}},
	}, "cur_1", "dev@cursor.sh", 0)
	if len(apiEvs) != 2 || apiEvs[1].ID != evs[0].ID {
		t.Fatalf("expected identical stable ID across API shift & CSV fallback: api=%q csv=%q", apiEvs[1].ID, evs[0].ID)
	}

	// 6. Single-transaction state.vscdb switch + stale key deletion + reconcile
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	// Seed stale team key that switch must delete
	staleTeam := "old-team"
	_ = hostenv.WriteSQLiteItemTable(plug.stateDBPath(), map[string]*string{cursorKeyCachedTeam: &staleTeam})

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "dev@cursor.sh", AuthID: "auth0|u_1", Name: "CursorDev",
		MembershipType: "pro", AccessToken: "at_cursor_1", RefreshToken: "rt_cursor_1",
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	res, err := rt.SwitchAccount(ctx, PlatformID, acc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err == nil && !res.CredentialsVerified {
		t.Fatal("missing credential verification")
	}
	if err != nil || res.AccountID != acc.ID || res.AccountLabel != "dev@cursor.sh" {
		t.Fatalf("SwitchAccount failed: res=%+v err=%v", res, err)
	}
	kv, err := hostenv.ReadSQLiteItemTable(plug.stateDBPath(), []string{cursorKeyAccessToken, cursorKeyCachedEmail, cursorKeyCachedTeam})
	if err != nil || kv[cursorKeyAccessToken] != "at_cursor_1" || kv[cursorKeyCachedTeam] != "" {
		t.Fatalf("state.vscdb mismatch after switch: %+v err=%v", kv, err)
	}
	st, matched := plug.ReconcileClient(ctx, []spi.StoredAccount{acc}, acc.ID)
	if !st.Detected || matched != acc.ID || st.ActiveLabel != "dev@cursor.sh" {
		t.Fatalf("ReconcileClient mismatch: st=%+v matched=%s", st, matched)
	}
	proj := plug.ProjectAccount(acc, time.Now().UnixMilli())
	if proj.Platform != PlatformID || proj.Title != "dev@cursor.sh" || proj.Subtitle != "CursorDev" {
		t.Fatalf("unexpected projection: %+v", proj)
	}

	san := plug.SanitizeExportAccount(spi.PortableAccount{
		Credentials: json.RawMessage(`{"accessToken":"at","refreshToken":"rt","authRaw":{"accessToken":"at"},"usageRaw":{"big":1}}`),
	}, "encrypted")
	var got map[string]any
	if err := json.Unmarshal(san.Credentials, &got); err != nil {
		t.Fatalf("unmarshal sanitized creds: %v", err)
	}
	for _, stripped := range []string{"authRaw", "usageRaw"} {
		if _, leaked := got[stripped]; leaked {
			t.Fatalf("expected %s stripped on Cursor export", stripped)
		}
	}
	if got["accessToken"] != "at" || got["refreshToken"] != "rt" {
		t.Fatalf("expected essential Cursor creds preserved, got %+v", got)
	}
}

func makeCursorTestJWT(sub string, exp int64) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256"}`))
	pay, _ := json.Marshal(map[string]any{"sub": sub, "exp": exp})
	return hdr + "." + base64.RawURLEncoding.EncodeToString(pay) + ".sig"
}

func TestCursorUnifiedDetectionRefresh401RetryAndStrictJWTAuthID(t *testing.T) {
	// 1. isUnifiedUsage edge cases (super, numeric period 2 vs 1, snake_case plan_info, unified_included_usage)
	if !isUnifiedUsage(map[string]any{}, "super") {
		t.Fatalf("expected membership=super to be unified")
	}
	if !isUnifiedUsage(map[string]any{"plan_info": map[string]any{"included_usage_period": float64(2)}}, "pro") {
		t.Fatalf("expected numeric included_usage_period=2 to be unified")
	}
	if isUnifiedUsage(map[string]any{"planInfo": map[string]any{"includedUsagePeriod": float64(1)}}, "super") {
		t.Fatalf("expected explicit monthly period=1 to override super -> false")
	}
	if !isUnifiedUsage(map[string]any{"unified_included_usage": true}, "pro") {
		t.Fatalf("expected unified_included_usage=true -> unified")
	}
	if !isUnifiedUsage(map[string]any{"plan_info": map[string]any{"included_usage_resets_at": "2026-05-01T00:00:00Z"}}, "pro") {
		t.Fatalf("expected included_usage_resets_at presence -> unified")
	}

	// 2. Full httptest RefreshAccount: 401 -> OAuth refresh retry -> stripe_profile & GetUserMeta -> legacySummary "free" must NOT overwrite "pro"
	refreshedJWT := makeCursorTestJWT("auth0|jwt_real_sub", time.Now().Add(2*time.Hour).Unix())
	staleJWT := makeCursorTestJWT("auth0|old_sub", time.Now().Add(2*time.Hour).Unix())
	var didOAuthRefresh bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			didOAuthRefresh = true
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": refreshedJWT, "refresh_token": "rt_new"})
		case "/aiserver.v1.DashboardService/GetPlanInfo":
			if r.Header.Get("Authorization") != "Bearer "+refreshedJWT {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"planInfo": map[string]any{"includedUsagePeriod": float64(1)}})
		case "/aiserver.v1.DashboardService/GetCurrentPeriodUsage":
			if r.Header.Get("Authorization") != "Bearer "+refreshedJWT {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"billingCycleEnd": "2026-06-01T00:00:00Z",
				"planUsage":       map[string]any{"totalPercentUsed": 42.0},
			})
		case "/aiserver.v1.AuthService/GetUserMeta":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"email": "pro@cursor.sh", "name": "Pro Dev", "signUpType": "Auth_0", "workosId": "workos_99",
			})
		case "/auth/full_stripe_profile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"individualMembershipType": "pro",
				"subscriptionStatus":       "active",
			})
		case "/api/usage-summary":
			// Legacy summary reports "free", which must NOT clobber "pro" from stripe_profile
			_ = json.NewEncoder(w).Encode(map[string]any{
				"membershipType": "free",
				"individualUsage": map[string]any{
					"plan": map[string]any{"totalPercentUsed": 42.0},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	plug.APIBaseURL = srv.URL
	plug.WebBaseURL = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, plug.buildUpsertCmd(upsertInput{
		Email: "pro@cursor.sh", AuthID: "auth0|stale_payload_id", MembershipType: "free",
		AccessToken: staleJWT, RefreshToken: "rt_old",
	}, ""))
	if err != nil {
		t.Fatal(err)
	}

	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount failed: %v", err)
	}
	if !didOAuthRefresh {
		t.Fatalf("expected 401 on GetCurrentPeriodUsage to trigger /oauth/token refresh")
	}
	var pl Payload
	_ = json.Unmarshal(mut.Payload, &pl)
	if pl.MembershipType != "pro" || pl.SignUpType != "Auth_0" || pl.AuthID != "workos_99" {
		t.Fatalf("expected MembershipType=pro (not clobbered by free), SignUpType=Auth_0, AuthID=workos_99; got %+v", pl)
	}
	var q Quota
	_ = json.Unmarshal(mut.Quota, &q)
	if !q.HasUsage || q.UsedPercent != 42 || q.RemainingPercent != 58 {
		t.Fatalf("unexpected refreshed quota: %+v", q)
	}

	// 3. injectStateDB derives cursorAuth/stripeMembershipAuthId strictly from JWT sub (NOT stale pl.AuthID)
	updatedAcc, err := rt.Repo.ApplyAccountMutation(ctx, PlatformID, acc.ID, mut)
	if err != nil {
		t.Fatal(err)
	}
	if err := plug.injectStateDB(plug.stateDBPath(), updatedAcc); err != nil {
		t.Fatalf("injectStateDB failed: %v", err)
	}
	kv, err := hostenv.ReadSQLiteItemTable(plug.stateDBPath(), []string{cursorKeyMembershipAuthID, cursorKeyMembershipType, cursorKeySignUpType})
	if err != nil {
		t.Fatal(err)
	}
	if kv[cursorKeyMembershipAuthID] != "auth0|jwt_real_sub" || kv[cursorKeyMembershipType] != "pro" || kv[cursorKeySignUpType] != "Auth_0" {
		t.Fatalf("expected stripeMembershipAuthId from JWT sub, got %+v", kv)
	}
}
