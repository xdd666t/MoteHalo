package minimaxcode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func setupMinimaxTest(t *testing.T) (*airuntime.Runtime, *Plugin, string) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	plug := New()
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	t.Cleanup(func() {
		plug.ClearPendingOAuth()
		rt.Close()
	})
	return rt, plug, dir
}

func TestMiniMaxCodeDeviceFlowQuotaCheckinSwitchAndInstance(t *testing.T) {
	var claimed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth2/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":               "dev-code-1",
				"user_code":                 "MM-1234",
				"verification_uri_complete": "https://account.minimax.cn/verify?code=MM-1234",
				"expires_in":                300,
				"interval":                  1,
			})
		case "/oauth2/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "mm-at-1",
				"refresh_token": "mm-rt-1",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "/v1/api/user/info":
			if r.URL.Query().Get("device_platform") != "mcode" || r.URL.Query().Get("app_id") != "3001" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp": map[string]any{"status_code": 0},
				"data": map[string]any{
					"userInfo": map[string]any{
						"realUserID":  "mm-u-1",
						"subUserName": "MiniMax Dev",
						"email":       "dev@minimax.test",
					},
				},
			})
		case "/matrix/api/v1/user/get_user_extra_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp":  map[string]any{"status_code": 0},
				"workspaces": []any{map[string]any{"workspace_type": 0, "workspace_id": "ws-1"}},
			})
		case "/matrix/api/v1/commerce/get_membership_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp":         map[string]any{"status_code": 0},
				"subscription_type": 2,
				"op_credit_summary": map[string]any{
					"total_credit":     1000,
					"remaining_credit": 680,
					"used_credit":      320,
				},
			})
		case "/minimax-cloud/api/v1/credit/details":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp": map[string]any{"status_code": 0},
				"data": map[string]any{
					"details": []any{
						map[string]any{"credit_type_name": "月度包", "granted_amount": 1000, "remaining_amount": 680},
					},
				},
			})
		case "/minimax-cloud/api/v1/signin/status":
			st := checkinStatusClaimable
			if claimed.Load() {
				st = checkinStatusClaimed
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp": map[string]any{"status_code": 0},
				"data": map[string]any{
					"days": []any{
						map[string]any{"day_no": 1, "is_today": false, "status": checkinStatusClaimed, "points": 20},
						map[string]any{"day_no": 2, "is_today": true, "status": st, "points": 30, "bonus_points": 10},
					},
				},
			})
		case "/minimax-cloud/api/v1/signin/claim":
			claimed.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp": map[string]any{"status_code": 0},
				"data": map[string]any{
					"claim_result": 1,
					"points":       40,
					"panel": map[string]any{
						"days": []any{
							map[string]any{"day_no": 1, "is_today": false, "status": checkinStatusClaimed, "points": 20},
							map[string]any{"day_no": 2, "is_today": true, "status": checkinStatusClaimed, "points": 30},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt, plug, dir := setupMinimaxTest(t)
	plug.CNAccountOrigin = srv.URL
	plug.ENAccountOrigin = srv.URL
	plug.CNAgentOrigin = srv.URL
	plug.ENAgentOrigin = srv.URL

	ctx := context.Background()
	sess, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Extra: json.RawMessage(`{"region":"cn"}`)})
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if sess.UserCode != "MM-1234" {
		t.Fatalf("expected userCode MM-1234, got %+v", sess)
	}

	// Wait for background device poll to complete
	var accs []spi.StoredAccount
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		accs, _ = rt.Repo.ListAccounts(ctx, PlatformID)
		if len(accs) == 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(accs) != 1 {
		t.Fatalf("expected 1 account after device flow, got %d", len(accs))
	}
	q := decodeQuota(accs[0])
	if q == nil || !q.HasUsage || q.RemainingPercent != 68 || q.Plan != "PRO" {
		t.Fatalf("unexpected quota: %+v", q)
	}

	// Check-in claim & streak
	chk, err := plug.PerformCheckin(ctx, accs[0])
	if err != nil || !chk.CheckedInToday || !strings.Contains(chk.LastMessage, "+40") {
		t.Fatalf("PerformCheckin got (%+v, %v)", chk, err)
	}

	// Switch writes auth.json + auth-state.json with matching generation
	sw, err := plug.SwitchAccount(ctx, accs[0], spi.SwitchOptions{})
	if err != nil || !strings.Contains(sw.WrittenTarget, "auth.json") {
		t.Fatalf("SwitchAccount got (%+v, %v)", sw, err)
	}
	imported, err := plug.ImportLocal(ctx, "")
	if err != nil || len(imported) != 1 || imported[0].PartitionKey != PartitionCN {
		t.Fatalf("ImportLocal got (%+v, %v)", imported, err)
	}

	// PrepareInstanceLaunch isolates MINIMAX_DATA_DIR
	fakeExe := filepath.Join(dir, "MiniMax Code.exe")
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o600)
	instDir := filepath.Join(dir, "inst-mm")
	spec, err := plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{
		Instance:     spi.ManagedInstance{Name: "EN-Box", ProfileDir: instDir},
		BoundAccount: &accs[0],
		CustomPaths:  map[string]string{PlatformID: fakeExe},
	})
	if err != nil {
		t.Fatalf("PrepareInstanceLaunch: %v", err)
	}
	if !plug.IsInstanceLocalStateReady(instDir) {
		t.Fatalf("expected instance auth.json ready")
	}
	wantEnv := "MINIMAX_DATA_DIR=" + instDir
	found := false
	for _, e := range spec.ExtraEnv {
		if e == wantEnv {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing %s in ExtraEnv: %+v", wantEnv, spec.ExtraEnv)
	}

	// Cockpit export -> claim roundtrip
	exp, ok := plug.ExportCockpitItem(accs[0], json.RawMessage(`{"accessToken":"mm-at-1","refreshToken":"mm-rt-1"}`))
	if !ok {
		t.Fatalf("ExportCockpitItem failed")
	}
	claimedCmd, okClaim, err := plug.ClaimImportItem(exp, "minimax_code")
	if err != nil || !okClaim || claimedCmd.PartitionKey != PartitionCN {
		t.Fatalf("ClaimImportItem got (%+v, %v, %v)", claimedCmd, okClaim, err)
	}
}

func TestMiniMaxBuildEnvPreservationAndLocalTimezone(t *testing.T) {
	dir := t.TempDir()
	pl := Payload{Region: PartitionEN, BuildEnv: "staging", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()}
	creds := Credentials{AccessToken: "at_stg", RefreshToken: "rt_stg"}
	written, err := writeAuthToDataDir(dir, pl, creds)
	if err != nil {
		t.Fatalf("writeAuthToDataDir: %v", err)
	}
	rec, ok := readAuthFileRecord(written)
	if !ok || rec.BuildEnv != "staging" || rec.Region != PartitionEN || rec.AccessToken != "at_stg" {
		t.Fatalf("expected staging/en preserved, got ok=%v rec=%+v", ok, rec)
	}
	tz := localIANATimezone()
	if tz == "" {
		t.Fatalf("expected non-empty IANA timezone")
	}
}

func TestMiniMaxCheckinRejectsInvalidStatusAndRefreshesExpiringToken(t *testing.T) {
	var tokenRefreshed atomic.Bool
	badStatus := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth2/token":
			tokenRefreshed.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "mm-at-fresh", "refresh_token": "mm-rt-fresh", "expires_in": 3600})
		case "/minimax-cloud/api/v1/signin/status":
			if badStatus {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"base_resp": map[string]any{"status_code": 0},
					"data":      map[string]any{"days": []any{map[string]any{"day_no": 1, "is_today": true, "status": 99, "points": -5}}},
				})
				return
			}
		case "/minimax-cloud/api/v1/signin/claim":
			if r.Header.Get("Authorization") != "Bearer mm-at-fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"base_resp": map[string]any{"status_code": 0},
				"data":      map[string]any{"claim_result": 1, "points": 30, "panel": map[string]any{"days": []any{}}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt, plug, _ := setupMinimaxTest(t)
	plug.CNAccountOrigin = srv.URL
	plug.CNAgentOrigin = srv.URL
	ctx := context.Background()

	// 1. Out-of-range status=99 / negative points must fail and NOT mark Active=true
	info, err := plug.fetchCheckinStatus(ctx, "mm-at-old", PartitionCN)
	if err == nil || info.Active {
		t.Fatalf("expected invalid checkin status/points rejected with Active=false, got info=%+v err=%v", info, err)
	}

	// 2. Near-expiry token triggers proactive refresh BEFORE signin/claim
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "mm_exp_1", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "exp@minimax.test",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "mm-at-old", RefreshToken: "mm-rt-old"}),
		Payload:           json.RawMessage(`{"region":"cn","expiresAt":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := plug.PerformCheckin(ctx, acc)
	if err != nil || !st.CheckedInToday || !tokenRefreshed.Load() {
		t.Fatalf("expected proactive token refresh before claim, refreshed=%v st=%+v err=%v", tokenRefreshed.Load(), st, err)
	}
}

func TestMiniMaxCodeSwitchPreservesRotatedSingleUseRefreshToken(t *testing.T) {
	rt, plug, _ := setupMinimaxTest(t)
	ctx := context.Background()

	accA, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "mm_acc_a", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "a@minimax.test",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "mm-at-a1", RefreshToken: "mm-rt-a1"}),
		Payload:           json.RawMessage(`{"region":"cn","buildEnv":"prod","expiresAt":1000}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	accB, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "mm_acc_b", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "b@minimax.test",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "mm-at-b1", RefreshToken: "mm-rt-b1"}),
		Payload:           json.RawMessage(`{"region":"cn","buildEnv":"prod","expiresAt":2000}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 切到账号 A，落盘初始令牌
	if _, err := plug.SwitchAccount(ctx, accA, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount A failed: %v", err)
	}
	// 2. 模拟运行中的 MiniMax Code 轮换了单次 refreshToken（保持 accessToken 或 AuthFile 关联）
	authPath, err := writeAuthToDataDir(plug.defaultDataDir(), Payload{Region: PartitionCN, BuildEnv: "prod", ExpiresAt: 9000}, Credentials{
		AccessToken: "mm-at-a1", RefreshToken: "mm-rt-a2-rotated",
	})
	if err != nil {
		t.Fatalf("simulate rotation failed: %v", err)
	}

	// 3. 切到账号 B：覆写磁盘前必须把账号 A 轮换后的 mm-rt-a2-rotated 回收到账号库
	if _, err := plug.SwitchAccount(ctx, accB, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount B failed: %v", err)
	}
	latestA, ok, err := rt.Repo.GetAccount(ctx, PlatformID, accA.ID)
	if err != nil || !ok {
		t.Fatalf("GetAccount A failed: ok=%v err=%v", ok, err)
	}
	credsA := plug.openCredentials(latestA)
	if credsA.RefreshToken != "mm-rt-a2-rotated" {
		t.Fatalf("expected rotated refreshToken preserved before switch to B, got %q", credsA.RefreshToken)
	}

	// 4. 切回账号 A（即便传入旧 accA 结构体，也应从库读取最新轮换令牌落盘）
	if _, err := plug.SwitchAccount(ctx, accA, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount back to A failed: %v", err)
	}
	rec, ok := readAuthFileRecord(authPath)
	if !ok || rec.RefreshToken != "mm-rt-a2-rotated" {
		t.Fatalf("expected rotated refreshToken written on switch-back, got ok=%v rec=%+v", ok, rec)
	}
}
