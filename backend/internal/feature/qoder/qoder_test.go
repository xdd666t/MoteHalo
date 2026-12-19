package qoder

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestQoderV10AndCLICryptoRoundtrip(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"token":"tok_abc","user":{"id":"u1","email":"dev@qoder.cn"}}`)
	enc, err := encryptV10WithKey(key, plain)
	if err != nil {
		t.Fatalf("encryptV10WithKey failed: %v", err)
	}
	dec, err := decryptV10WithKey(key, enc)
	if err != nil || string(dec) != string(plain) {
		t.Fatalf("v10 roundtrip mismatch: got %q err=%v", string(dec), err)
	}

	cliDir := filepath.Join(t.TempDir(), ".qoder-cn", ".auth")
	encCLI, err := encryptCLIBytes(cliDir, plain)
	if err != nil {
		t.Fatalf("encryptCLIBytes failed: %v", err)
	}
	decCLI, err := decryptCLIBytes(cliDir, encCLI)
	if err != nil || string(decCLI) != string(plain) {
		t.Fatalf("cli roundtrip mismatch: got %q err=%v", string(decCLI), err)
	}
}

func TestQoderChannelMarkerIsolation(t *testing.T) {
	for _, marker := range []string{"qoder_cn", "qodercn", "dedicated_qodercn"} {
		cnInfo := map[string]any{"login_source": marker}
		if err := validateChannelMarker(cnInfo, nil, ChannelCN); err != nil {
			t.Fatalf("expected CN marker %q valid on CN, got %v", marker, err)
		}
		if err := validateChannelMarker(cnInfo, nil, ChannelGlobal); err == nil {
			t.Fatalf("expected CN marker %q rejected on Global channel", marker)
		}
		if got := detectChannelFromMaps(ChannelGlobal, cnInfo, nil); got != ChannelCN {
			t.Fatalf("expected detectChannelFromMaps(%q) = ChannelCN, got %q", marker, got)
		}
	}
	globalInfo := map[string]any{"login_source": "qoder"}
	if err := validateChannelMarker(globalInfo, nil, ChannelCN); err == nil {
		t.Fatalf("expected Global marker rejected on CN channel")
	}
	if err := validateChannelMarker(map[string]any{"login_source": "qodercn"}, map[string]any{"login_source": "qoder"}, ChannelCN); err == nil {
		t.Fatalf("expected conflicting info/plan markers rejected")
	}

	// Verify CN IDE secret payloads write login_source=qodercn, login_version=2.0, and split personal vs enterprise usage
	infoDoc, planDoc, persUsage, entUsage := buildIDESecretPayloads(
		ChannelCN,
		map[string]any{"email": "cn@qoder.cn"},
		map[string]any{"plan": "PRO"},
		map[string]any{
			"displayMode":     "hybrid",
			"qoderUsage":      map[string]any{"userQuota": map[string]any{"used": 10.0, "total": 100.0}},
			"enterpriseUsage": map[string]any{"userQuota": map[string]any{"used": 50.0, "total": 500.0}},
		},
		"at_cn", "rt_cn",
	)
	if infoDoc["login_source"] != "qodercn" || planDoc["login_source"] != "qodercn" || planDoc["login_version"] != "2.0" {
		t.Fatalf("expected CN IDE login_source=qodercn & login_version=2.0, got info=%+v plan=%+v", infoDoc, planDoc)
	}
	if persUsage == nil || entUsage == nil {
		t.Fatalf("expected hybrid usage split into both personal & enterprise keys, got pers=%v ent=%v", persUsage, entUsage)
	}
}

func TestQoderParseQuotaEnvelope(t *testing.T) {
	raw := map[string]any{
		"displayMode": "personal",
		"qoderUsage": map[string]any{
			"plan_tier_name":       "PRO",
			"totalUsagePercentage": 50.0, // stale server ratio must yield to derived 30%
			"userQuota":            map[string]any{"used": 300.0, "total": 1000.0},
			"addOnQuota":           map[string]any{"used": 50.0, "total": 200.0},
		},
	}
	q := parseQoderQuota(nil, nil, raw, "FREE")
	if q.PlanTag != "PRO" || !q.HasUsage || q.TotalUsagePercent != 30 || q.RemainingPercent != 70 {
		t.Fatalf("unexpected parsed quota: %+v", q)
	}
	if !q.AddOnQuota.Present || q.AddOnQuota.Remaining != 150 {
		t.Fatalf("unexpected addon quota: %+v", q.AddOnQuota)
	}

	// Zero usage with total>0 must produce 0% used / 100% remaining even if totalUsagePercentage is non-zero
	qZero := parseQoderQuota(nil, nil, map[string]any{
		"displayMode": "personal",
		"qoderUsage": map[string]any{
			"totalUsagePercentage": 45.0,
			"userQuota":            map[string]any{"used": 0.0, "total": 1000.0},
		},
	}, "FREE")
	if !qZero.HasUsage || qZero.TotalUsagePercent != 0 || qZero.RemainingPercent != 100 {
		t.Fatalf("expected derived 0%% to win over stale totalUsagePercentage, got %+v", qZero)
	}

	// Hybrid displayMode retains personal primary quota and flags enterprise managed
	qHybrid := parseQoderQuota(nil, nil, map[string]any{
		"displayMode": "hybrid",
		"qoderUsage": map[string]any{
			"plan_tier_name": "PRO",
			"userQuota":      map[string]any{"used": 200.0, "total": 1000.0},
		},
		"enterpriseUsage": map[string]any{
			"userQuota": map[string]any{"used": 900.0, "total": 1000.0},
		},
	}, "FREE")
	if !qHybrid.IsEnterpriseManaged || qHybrid.TotalUsagePercent != 20 || qHybrid.RemainingPercent != 80 {
		t.Fatalf("unexpected hybrid quota: %+v", qHybrid)
	}
}

func TestQoderSwitchReconcileAndUsageScanner(t *testing.T) {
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
	cmd, err := plug.buildUpsertCmd(upsertInput{
		Email: "alice@qoder.cn", UserID: "u_cn_1", DisplayName: "Alice CN",
		Channel: ChannelCN, AccessToken: "at_cn_123", RefreshToken: "rt_cn_456",
		PlanType: "PRO",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	acc, _, err := plug.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	res, err := plug.SwitchAccount(ctx, acc, spi.SwitchOptions{})
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if res.AccountID != acc.ID {
		t.Fatalf("unexpected switch result: %+v", res)
	}
	st, matched := plug.ReconcileClient(ctx, []spi.StoredAccount{acc}, acc.ID)
	if !st.Detected || matched != acc.ID {
		t.Fatalf("expected local CLI credential matched, got st=%+v matched=%s", st, matched)
	}

	// Verify local.db metadata-only scanner & CLI JSONL scanner
	dbPath := filepath.Join(dir, "local.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE chat_session (id TEXT, title TEXT);
		CREATE TABLE chat_message (id TEXT, session_id TEXT, gmt_create INTEGER, model_info TEXT, token_info TEXT, content TEXT);
		INSERT INTO chat_session VALUES ('s1', 'MoteHalo Refactor');
		INSERT INTO chat_message VALUES ('m1', 's1', ?, '{"model":"claude-3-7-sonnet"}', '{"prompt_tokens":1000,"cached_tokens":400,"completion_tokens":200}', 'SECRET_BODY');
	`, time.Now().UnixMilli())
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	cliProj := filepath.Join(dir, ".qoder-cn", "projects", "demo")
	if err := os.MkdirAll(cliProj, 0o700); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]any{
		"timestamp": time.Now().UnixMilli(),
		"model":     "qwen-coder",
		"usage":     map[string]any{"input_tokens": 500, "output_tokens": 120},
	})
	if err := os.WriteFile(filepath.Join(cliProj, "sess1.jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	evs := plug.scanner.Scan([]qoderLocalSource{{Channel: ChannelCN, DBPath: dbPath, CLIDir: filepath.Join(dir, ".qoder-cn", "projects")}}, true)
	if len(evs) != 2 {
		t.Fatalf("expected 2 scanned events (1 db + 1 jsonl), got %d: %+v", len(evs), evs)
	}
	desc := plug.Descriptor()
	if desc.ID != PlatformID || len(desc.GlyphLayers) != 2 || len(desc.Partitions) != 2 {
		t.Fatalf("unexpected descriptor: %+v", desc)
	}

	san := plug.SanitizeExportAccount(spi.PortableAccount{
		Credentials: json.RawMessage(`{"accessToken":"at","refreshToken":"rt","userInfoRaw":{"id":"u1"},"userPlanRaw":{"plan":"pro"},"creditUsageRaw":{"used":10}}`),
	}, "encrypted")
	var got map[string]any
	if err := json.Unmarshal(san.Credentials, &got); err != nil {
		t.Fatalf("unmarshal sanitized creds: %v", err)
	}
	for _, stripped := range []string{"userPlanRaw", "creditUsageRaw"} {
		if _, leaked := got[stripped]; leaked {
			t.Fatalf("expected %s stripped on Qoder export", stripped)
		}
	}
	if got["accessToken"] != "at" || got["userInfoRaw"] == nil {
		t.Fatalf("expected essential Qoder creds preserved, got %+v", got)
	}
}

func TestQoderRefreshPreservesQuotaOnUsageErrorAndTransientRenew(t *testing.T) {
	failRenew5xx := false
	failUsage500 := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case qoderUserStatusPath:
			if failRenew5xx {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "u_q1", "email": "dev@qoder.cn", "login_source": "qoder_cn"})
		case qoderDeviceRefreshPath:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream 502"))
		case qoderUserPlanPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"plan": "PRO", "login_source": "qoder_cn"})
		case qoderCreditUsagePath:
			if failUsage500 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("temporary usage failure"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"displayMode": "personal",
				"qoderUsage":  map[string]any{"plan_tier_name": "PRO", "userQuota": map[string]any{"used": 100.0, "total": 1000.0}},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.CNAPIBase = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "qd_test_1", Platform: PlatformID, PartitionKey: ChannelCN, Identity: "dev@qoder.cn",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "at_1", RefreshToken: "rt_1"}),
		Payload:           json.RawMessage(`{"channel":"cn","userId":"u_q1","expiresAt":` + jsonNumber(time.Now().Add(10*24*time.Hour).UnixMilli()) + `}`),
		Quota:             json.RawMessage(`{"planTag":"PRO","hasUsage":true,"remainingPercent":90}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. creditUsage 失败时 mut.Quota 必须为 nil，避免把旧配额覆盖清零
	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil {
		t.Fatalf("expected creditUsage error")
	}
	if len(mut.Quota) != 0 {
		t.Fatalf("expected nil Quota on creditUsage failure, got %s", string(mut.Quota))
	}

	// 2. 401 触发续期遇到 502 临时故障时不得误标 RequiresReauth=true
	failRenew5xx = true
	mut, err = plug.RefreshAccount(ctx, acc, true)
	if err == nil {
		t.Fatalf("expected 502 renew error")
	}
	if mut.RequiresReauth != nil && *mut.RequiresReauth {
		t.Fatalf("expected transient 502 renew error NOT to mark RequiresReauth=true")
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
