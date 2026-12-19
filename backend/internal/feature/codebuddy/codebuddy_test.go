package codebuddy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

func newTestRuntime(t *testing.T, cnURL, glURL string) (*Plugin, *airuntime.Runtime) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.CNBaseURL = cnURL
	plug.GlobalBaseURL = glURL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		plug.ClearPendingOAuth()
		rt.Close()
	})
	return plug, rt
}

func TestCodeBuddyDualPartitionIsolationCheckinAndSwitch(t *testing.T) {
	cnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/plugin/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"accounts": []any{map[string]any{"uid": "uid_cn_1", "email": "cn@tencent.com", "nickname": "CN Dev", "lastLogin": true}}},
			})
		case "/v2/billing/meter/get-user-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"resources": []any{map[string]any{
					"PackageCode": "TCACA_code_002", "PackageName": "CodeBuddy Pro",
					"CycleCapacitySize": 1000, "CycleCapacityUsed": 200, "CycleCapacityRemain": 800,
				}}},
			})
		case "/v2/billing/meter/checkin-activity-status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"today_checked_in": false, "active": true, "streak_days": 3, "daily_credit": 50},
			})
		case "/v2/billing/meter/daily-checkin":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"success": true, "credit": 50, "streak_days": 4, "message": "签到成功"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cnSrv.Close()

	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/plugin/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"accounts": []any{map[string]any{"uid": "uid_gl_1", "email": "gl@global.dev", "nickname": "GL Dev", "lastLogin": true}}},
			})
		case "/v2/billing/meter/get-user-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"resources": []any{map[string]any{
					"PackageCode": "TCACA_code_001", "PackageName": "Free",
					"CycleCapacitySize": 500, "CycleCapacityUsed": 250, "CycleCapacityRemain": 250,
				}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer glSrv.Close()

	plug, rt := newTestRuntime(t, cnSrv.URL, glSrv.URL)
	ctx := context.Background()

	// 1. 分别导入 CN 与 Global 账号并验证分区隔离
	if added, _, err := plug.ImportTokens(ctx, "cn_tok_abc", PartitionCN); err != nil || added != 1 {
		t.Fatalf("import CN failed: added=%d err=%v", added, err)
	}
	if added, _, err := plug.ImportTokens(ctx, "gl_tok_xyz", PartitionGlobal); err != nil || added != 1 {
		t.Fatalf("import Global failed: added=%d err=%v", added, err)
	}
	accs, _ := rt.Repo.ListAccounts(ctx, PlatformID)
	if len(accs) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(accs))
	}
	var cnAcc, glAcc spi.StoredAccount
	for _, a := range accs {
		if a.PartitionKey == PartitionCN {
			cnAcc = a
		} else if a.PartitionKey == PartitionGlobal {
			glAcc = a
		}
	}
	cnProj := plug.ProjectAccount(cnAcc, time.Now().UnixMilli())
	glProj := plug.ProjectAccount(glAcc, time.Now().UnixMilli())
	if !cnProj.CanCheckin || cnProj.RemainingPct == nil || *cnProj.RemainingPct != 80 {
		t.Fatalf("unexpected CN projection: %+v", cnProj)
	}
	if glProj.CanCheckin || glProj.RemainingPct == nil || *glProj.RemainingPct != 50 {
		t.Fatalf("unexpected GL projection: %+v", glProj)
	}

	// 2. CN 每日签到成功，Global 拒绝签到
	st, err := plug.PerformCheckin(ctx, cnAcc)
	if err != nil || !st.CheckedInToday {
		t.Fatalf("CN checkin failed: st=%+v err=%v", st, err)
	}
	if _, err = plug.PerformCheckin(ctx, glAcc); err == nil {
		t.Fatal("expected Global checkin to fail")
	}

	// 3. 切号加密写入 state.vscdb 并回读（CN 目录隔离）
	if platform.SupportsDPAPI() {
		cnRoot := plug.dataRootForPartition(PartitionCN)
		if err = os.MkdirAll(filepath.Dir(hostenv.VSCodeStateDBPath(cnRoot)), 0o755); err != nil {
			t.Fatal(err)
		}
		dpapiBlob, dpErr := platform.DPAPIProtect([]byte("0123456789abcdef0123456789abcdef"))
		if dpErr != nil {
			t.Fatal(dpErr)
		}
		lsRaw, _ := json.Marshal(map[string]any{
			"os_crypt": map[string]any{"encrypted_key": base64.StdEncoding.EncodeToString(append([]byte("DPAPI"), dpapiBlob...))},
		})
		if err = os.WriteFile(filepath.Join(cnRoot, "Local State"), lsRaw, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = plug.SwitchAccount(ctx, cnAcc, spi.SwitchOptions{}); err != nil {
			t.Fatalf("SwitchAccount CN: %v", err)
		}
		imported, impErr := plug.ImportLocal(ctx, PartitionCN)
		if impErr != nil || len(imported) != 1 || imported[0].Identity != "cn@tencent.com" {
			t.Fatalf("ImportLocal CN failed: err=%v imported=%+v", impErr, imported)
		}
	}

	// 4. 多开实例防跨区混写门禁
	if _, err = plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{
		Instance:     spi.ManagedInstance{ProfileDir: t.TempDir(), TargetVariant: PartitionGlobal},
		BoundAccount: &cnAcc,
	}); err == nil {
		t.Fatal("expected cross-partition instance launch to fail")
	}
}

func TestCodeBuddyCLIAuthMergeAndLogoutCleanup(t *testing.T) {
	plug, rt := newTestRuntime(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	ctx := context.Background()

	// 构造含 exp 的 refresh JWT (exp=1999999999)
	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1999999999}`))
	refreshJWT := "hdr." + jwtPayload + ".sig"

	acc := spi.StoredAccount{
		ID:           "cb_cli_1",
		Platform:     PlatformID,
		PartitionKey: PartitionGlobal,
		Identity:     "dev@global.ai",
		DisplayName:  "Global Dev",
		CredentialsSealed: plug.sealCredentials(Credentials{
			AccessToken:  "gl_access_token_123",
			RefreshToken: refreshJWT,
		}),
		Payload: hostenv.MustMarshalJSON(Payload{
			Partition: PartitionGlobal,
			UID:       "u_gl_42",
			Email:     "dev@global.ai",
			Nickname:  "Global Dev",
			ExpiresAt: time.Now().Add(2 * time.Hour).UnixMilli(),
		}),
	}
	if _, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: acc.ID, Platform: PlatformID, PartitionKey: PartitionGlobal, Identity: acc.Identity,
		DisplayName: acc.DisplayName, CredentialsSealed: acc.CredentialsSealed, Payload: acc.Payload,
	}); err != nil {
		t.Fatal(err)
	}

	// 预置包含私有字段的既有 cbc .info 与 .logged-out 标记
	authPath := plug.cliAuthFilePath()
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := `{"cbcPrivateKey":"keep-me","auth":{"notBeforePolicy":7,"accessToken":"old"},"accounts":[{"uid":"ghost"}]}`
	if err := os.WriteFile(authPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := cliLogoutMarkerPath(authPath)
	if err := os.WriteFile(marker, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := plug.SwitchAccount(ctx, acc, spi.SwitchOptions{Target: "cli"})
	if err != nil {
		t.Fatalf("SwitchAccount cli failed: %v", err)
	}
	if !strings.Contains(res.WrittenTarget, "CodeBuddy CLI") {
		t.Fatalf("unexpected writtenTarget: %q", res.WrittenTarget)
	}
	if hostenv.FileExistsRegular(marker) {
		t.Fatal("expected .logged-out marker to be removed after CLI switch")
	}

	raw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["cbcPrivateKey"] != "keep-me" {
		t.Fatalf("private top-level key lost: %+v", doc)
	}
	authObj, _ := doc["auth"].(map[string]any)
	if authObj["notBeforePolicy"] != float64(7) {
		t.Fatalf("private auth key lost: %+v", authObj)
	}
	if authObj["domain"] != codebuddyCLIDefaultDomainGL {
		t.Fatalf("expected global fallback domain %q, got %v", codebuddyCLIDefaultDomainGL, authObj["domain"])
	}
	if int64(authObj["refreshExpiresAt"].(float64)) != 1999999999000 {
		t.Fatalf("expected refreshExpiresAt from JWT exp, got %v", authObj["refreshExpiresAt"])
	}
	accountsArr, _ := doc["accounts"].([]any)
	if len(accountsArr) != 1 {
		t.Fatalf("expected accounts[] replace semantics (len=1), got %d", len(accountsArr))
	}

	// 验证 CLI 本机回读
	tok, uid, part, err := plug.readLocalCLIToken()
	if err != nil || tok != "gl_access_token_123" || uid != "u_gl_42" || part != PartitionGlobal {
		t.Fatalf("readLocalCLIToken mismatch: tok=%q uid=%q part=%q err=%v", tok, uid, part, err)
	}
}

func TestCodeBuddyJetBrainsXMLInjectionAndFailClosed(t *testing.T) {
	plug, _ := newTestRuntime(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	cfgRoot, _ := plug.jetbrainsRoots()
	ideaDir := filepath.Join(cfgRoot, "IntelliJIdea2026.2")
	if err := os.MkdirAll(filepath.Join(ideaDir, "plugins", "coding-copilot-1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 放一个包含 XML 特殊字符的其他插件 Entry，验证原样保留
	otherVal := `{"k":"a&b<c>\"d'e\nf"}`
	seedXML := serializeJetBrainsSecretEntries([]xmlSecretEntry{
		{Key: "other.plugin.token", Value: otherVal},
	})
	secretPath := filepath.Join(ideaDir, "options", "secret-storage.xml")
	if err := persistence.AtomicWriteFile(secretPath, []byte(seedXML), 0o600); err != nil {
		t.Fatal(err)
	}

	acc := spi.StoredAccount{ID: "cb_jb_1", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "jb@tencent.com", DisplayName: "JB Dev"}
	pl := Payload{Partition: PartitionCN, UID: "u_jb_7", Email: "jb@tencent.com", Nickname: "JB Dev"}
	creds := Credentials{AccessToken: "jb_tok_999", RefreshToken: "jb_rt_888"}

	written, err := plug.injectJetBrainsPlugins(acc, pl, creds)
	if err != nil || len(written) != 1 {
		t.Fatalf("injectJetBrainsPlugins failed: written=%v err=%v", written, err)
	}

	// 校验两个 Entry 均完整保留且可无损反转义
	rawXML, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatal(err)
	}
	entries := parseJetBrainsSecretEntries(string(rawXML))
	if len(entries) != 2 {
		t.Fatalf("expected 2 XML entries, got %d", len(entries))
	}
	if entries[0].Key != "other.plugin.token" || entries[0].Value != otherVal {
		t.Fatalf("other plugin entry corrupted: %+v", entries[0])
	}
	if entries[1].Key != codebuddyExtSecretKey || !strings.Contains(entries[1].Value, "jb_tok_999") {
		t.Fatalf("injected entry invalid: %+v", entries[1])
	}

	// 验证 fail-closed：若存在非自闭合畸形 Entry，必须拒绝写入以免丢掉其他插件凭据
	malformed := `<application><component name="SecretStorage"><Scores><Entry key="a" value="1"></Entry><Entry key="b" value="2" /></Scores></component></application>`
	if err := os.WriteFile(secretPath, []byte(malformed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeJetBrainsSecret(ideaDir, "new-val"); err == nil {
		t.Fatal("expected fail-closed error on malformed secret-storage.xml")
	}
}

func TestWxideQRAppIDResolutionWithoutHardcodedSecret(t *testing.T) {
	plug, _ := newTestRuntime(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	t.Setenv(envWxideQRAppID, "")

	// 1. 无环境变量、无本地配置、无微信开发者工具时返回可操作提示
	if _, err := plug.resolveWxideQRAppID(context.Background()); err == nil || !strings.Contains(err.Error(), envWxideQRAppID) {
		t.Fatalf("expected actionable error referencing %s, got %v", envWxideQRAppID, err)
	}

	// 2. 本地数据目录配置文件生效（动态拼装避免源码出现静态模式字面量）
	cfgAppID := "wx" + strings.Repeat("b2", 8)
	cfgPath := filepath.Join(plug.svc.Host.Paths().DataDir, "wxide_oauth.json")
	if err := os.WriteFile(cfgPath, []byte(`{"qrAppId":"`+cfgAppID+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := plug.resolveWxideQRAppID(context.Background())
	if err != nil || got != cfgAppID {
		t.Fatalf("expected config appID %q, got %q err=%v", cfgAppID, got, err)
	}

	// 3. 环境变量优先级高于配置文件
	envAppID := "wx" + strings.Repeat("a1", 8)
	t.Setenv(envWxideQRAppID, envAppID)
	got, err = plug.resolveWxideQRAppID(context.Background())
	if err != nil || got != envAppID {
		t.Fatalf("expected env appID %q, got %q err=%v", envAppID, got, err)
	}
}

func TestCodeBuddyBuildClientSessionExpiresInRelativeSeconds(t *testing.T) {
	acc := spi.StoredAccount{ID: "cb_exp_1", DisplayName: "Dev"}
	pl := Payload{Partition: PartitionCN, UID: "u1", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()}
	creds := Credentials{AccessToken: "at_1", RefreshToken: "rt_1"}
	raw := buildClientSessionJSON(acc, pl, creds)
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("unmarshal session json: %v", err)
	}
	authObj, _ := doc["auth"].(map[string]any)
	expIn, _ := authObj["expiresIn"].(float64)
	if expIn <= 3500 || expIn > 3660 {
		t.Fatalf("expected expiresIn in relative seconds (~3600), got %v", expIn)
	}
}

func TestCodeBuddyV59BillingDedupeAnd403NonReauth(t *testing.T) {
	return403 := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if return403 {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "message": "forbidden"})
			return
		}
		switch r.URL.Path {
		case "/billing/meter/get-user-resource-summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"total": 1000}})
		case "/billing/meter/get-user-resource-paid-packages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"TotalCount": 2,
					"Accounts": []any{
						map[string]any{"ResourceId": "r1", "PackageCode": "TCACA_code_002_AkiJS3ZHF5", "PackageName": "Pro", "CycleCapacitySize": 1000, "CycleCapacityUsed": 200, "CycleCapacityRemain": 800},
						map[string]any{"ResourceId": "r_addon", "PackageCode": "TCACA_code_009_0XmEQc2xOf", "PackageName": "加量包", "CycleCapacitySize": 200, "CycleCapacityUsed": 50, "CycleCapacityRemain": 150},
					},
				},
			})
		case "/billing/meter/get-user-resource-free-packages":
			// 重复 ResourceId r1 必须被去重，不得双倍累加
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"TotalCount": 1,
					"Accounts": []any{
						map[string]any{"ResourceId": "r1", "PackageCode": "TCACA_code_002_AkiJS3ZHF5", "PackageName": "Pro", "CycleCapacitySize": 1000, "CycleCapacityUsed": 200, "CycleCapacityRemain": 800},
					},
				},
			})
		case "/v2/billing/meter/get-dosage-notify":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"dosageNotifyCode": "LOW_CREDITS", "dosageNotifyZh": "积分余量偏低"}})
		case "/v2/billing/meter/get-payment-type":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"paymentType": "PREPAID"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL, srv.URL)
	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "cb_v59_1", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "v59@tencent.com",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "at_v59"}),
		Payload:           hostenv.MustMarshalJSON(Payload{Partition: PartitionCN, UID: "u_v59"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("v59 RefreshAccount failed: %v", err)
	}
	var q Quota
	if err := json.Unmarshal(mut.Quota, &q); err != nil {
		t.Fatal(err)
	}
	if q.TotalCredits != 1200 || q.RemainingCredits != 950 || len(q.Groups) != 2 || q.PaymentType != "PREPAID" || q.DosageNormal || q.DosageMessage != "积分余量偏低" {
		t.Fatalf("unexpected v59 quota: %+v", q)
	}

	// HTTP 403 不得误标 RequiresReauth=true
	return403 = true
	mut403, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil {
		t.Fatalf("expected 403 error")
	}
	if mut403.RequiresReauth != nil && *mut403.RequiresReauth {
		t.Fatalf("expected HTTP 403 NOT to set RequiresReauth=true")
	}
}
