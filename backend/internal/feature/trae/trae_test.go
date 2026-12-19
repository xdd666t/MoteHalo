package trae

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestTraeByteCryptoDeviceProofQuotaAndSwitch(t *testing.T) {
	// 1. ByteCrypto AES-128-CBC + SHA-512 roundtrip
	plain := []byte(`{"token":"tr-secret-123","userId":"u1"}`)
	enc, err := traeByteCryptoEncryptV1(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	dec, ok := traeByteCryptoDecrypt(enc)
	if !ok || string(dec) != string(plain) {
		t.Fatalf("decrypt mismatch: ok=%v got=%q", ok, string(dec))
	}

	// 2. Device P-256 KeyPair + Proof signature
	kp, err := generateDeviceKeyPair()
	if err != nil || kp.PrivateKeyPEM == "" || kp.PublicKeyPEM == "" {
		t.Fatalf("generateDeviceKeyPair: %v", err)
	}
	proof, err := signDeviceProof("ref-tok", kp.PrivateKeyPEM, traeIDEClientID)
	if err != nil || proof["Signature"] == "" {
		t.Fatalf("signDeviceProof: %v", err)
	}

	// 3. Credits & USD Quota parsing
	qCred := parseTraeQuota(VariantCN, map[string]any{
		"is_credits_billing": true,
		"user_entitlement_pack_list": []any{
			map[string]any{
				"display_desc": "Pro CN",
				"entitlement_base_info": map[string]any{
					"product_type": float64(1),
					"quota":        map[string]any{"credits_limit": float64(1000)},
				},
				"usage": map[string]any{"credits_amount": float64(250)},
			},
		},
	}, nil, nil, "", 0)
	if qCred.UsageModel != "credits" || qCred.RemainingPercent != 75 || qCred.PlanLabel != "Pro CN" {
		t.Fatalf("unexpected credits quota: %+v", qCred)
	}

	// 4. SwitchAccount atomic storage.json injection + readback
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "dev@trae.cn", UserID: "u99", Nickname: "TraeDev", Variant: VariantCN,
		AccessToken: "at-trae-cn", RefreshToken: "rt-trae-cn", DeviceKeyPair: &kp,
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	res, err := rt.SwitchAccount(ctx, PlatformID, acc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err == nil && !res.CredentialsVerified {
		t.Fatal("missing credential verification")
	}
	if err != nil || res.WrittenTarget == "" {
		t.Fatalf("SwitchAccount: res=%+v err=%v", res, err)
	}
	local, err := readTraeLocalAuth(res.WrittenTarget, VariantCN)
	if err != nil || local.AccessToken != "at-trae-cn" || local.UserID != "u99" {
		t.Fatalf("readTraeLocalAuth mismatch: %+v err=%v", local, err)
	}
	proj := plug.ProjectAccount(acc, time.Now().UnixMilli())
	if proj.PartitionKey != VariantCN || !proj.CanCheckin {
		t.Fatalf("unexpected projection: %+v", proj)
	}

	san := plug.SanitizeExportAccount(spi.PortableAccount{
		Credentials: json.RawMessage(`{"accessToken":"at","refreshToken":"rt","authRaw":"{}","deviceKeyPair":"{}","profileRaw":"{}","entitlementRaw":"{}","usageRaw":"{}","serverRaw":"{}"}`),
	}, "encrypted")
	var got map[string]any
	if err := json.Unmarshal(san.Credentials, &got); err != nil {
		t.Fatalf("unmarshal sanitized creds: %v", err)
	}
	for _, stripped := range []string{"profileRaw", "entitlementRaw", "usageRaw", "serverRaw"} {
		if _, leaked := got[stripped]; leaked {
			t.Fatalf("expected %s stripped on Trae export", stripped)
		}
	}
	if got["accessToken"] != "at" || got["authRaw"] != "{}" || got["deviceKeyPair"] != "{}" {
		t.Fatalf("expected essential Trae creds preserved, got %+v", got)
	}
}

func TestTraeCreditsSkipsHiddenAndSetsResetTimestamps(t *testing.T) {
	endSec := int64(1798000000)
	nextBillSec := int64(1798086400)
	q := parseTraeQuota(VariantCN, map[string]any{
		"is_credits_billing": true,
		"user_entitlement_pack_list": []any{
			map[string]any{
				"is_hide":      true,
				"display_desc": "Hidden Old Pack",
				"entitlement_base_info": map[string]any{
					"product_type": float64(1),
					"quota":        map[string]any{"credits_limit": float64(9999)},
				},
				"usage": map[string]any{"credits_amount": float64(9999)},
			},
			map[string]any{
				"display_desc":      "Pro CN",
				"next_billing_time": float64(nextBillSec),
				"entitlement_base_info": map[string]any{
					"product_type": float64(1),
					"end_time":     float64(endSec),
					"quota":        map[string]any{"credits_limit": float64(1000)},
				},
				"usage": map[string]any{"credits_amount": float64(200)},
			},
		},
	}, nil, nil, "", 0)
	if q.CreditsLimit != 1000 || q.CreditsUsed != 200 || q.RemainingPercent != 80 {
		t.Fatalf("hidden pack leaked into credits total: %+v", q)
	}
	if q.ResetAt != endSec*1000 || q.NextBillingAt != nextBillSec*1000 {
		t.Fatalf("expected ResetAt=%d NextBillingAt=%d, got %d/%d", endSec*1000, nextBillSec*1000, q.ResetAt, q.NextBillingAt)
	}
}

func TestTraeRegionNormalizeCookieRefreshAndScopeNormalize(t *testing.T) {
	if normalizeTraeRegion("china-north") != "cn" || normalizeTraeRegion("singapore-central") != "sg" || normalizeTraeRegion("us-east-1") != "us" {
		t.Fatalf("unexpected normalizeTraeRegion results")
	}
	plugOrigin := New()
	if got := plugOrigin.apiOrigin(specForVariant(VariantGlobal), "", "singapore-central"); got != traeAPIOriginSG {
		t.Fatalf("expected SG origin for singapore-central, got %q", got)
	}
	if got := plugOrigin.apiOrigin(specForVariant(VariantGlobal), "", "us-east-1"); got != traeAPIOriginSG {
		t.Fatalf("expected SG origin for us-east-1, got %q", got)
	}

	var sawCookie string
	var invalidLogin bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case traeCheckLoginPath:
			if invalidLogin {
				_ = json.NewEncoder(w).Encode(map[string]any{"ResponseMetadata": map[string]any{"Error": map[string]any{"Code": "20324"}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Result": map[string]any{"Status": "ok"}})
		case traeGetUserInfoPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"Result": map[string]any{"UserID": "u_r1", "Email": "r@trae.cn", "ScreenName": "RegDev", "StoreRegion": "china-north"}})
		case traePayStatusV2Path:
			sawCookie = r.Header.Get("Cookie")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"user_pay_identity_str": "Pro"}})
		case traeEntUsageV2Path:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"is_credits_billing": true,
				"user_entitlement_pack_list": []any{map[string]any{
					"display_desc":          "Pro CN",
					"entitlement_base_info": map[string]any{"product_type": float64(1), "quota": map[string]any{"credits_limit": float64(500)}},
					"usage":                 map[string]any{"credits_amount": float64(100)},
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
	plug.CNAPIBase = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "r@trae.cn", UserID: "u_r1", Variant: VariantCN,
		AccessToken: "at_live", ExpiresAt: time.Now().Add(48 * time.Hour).UnixMilli(),
		AuthRaw: map[string]any{"cookie": "sid_tt=abc123", "account": map[string]any{"scope": "trae", "extraKeep": "yes"}},
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount failed: %v", err)
	}
	if sawCookie != "sid_tt=abc123" {
		t.Fatalf("expected Cookie header forwarded, got %q", sawCookie)
	}
	var q Quota
	_ = json.Unmarshal(mut.Quota, &q)
	if q.RemainingPercent != 80 {
		t.Fatalf("expected 80%% remaining, got %+v", q)
	}

	// Switch preserves unknown storage.json keys and normalizes scope "trae" -> "marscode"
	storagePath := plug.storagePathForVariant(VariantCN)
	_ = os.MkdirAll(filepath.Dir(storagePath), 0o700)
	_ = os.WriteFile(storagePath, []byte(`{"unrelatedSetting":"keepMe"}`), 0o600)
	if _, err := plug.SwitchAccount(ctx, acc, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	rawStorage, _ := os.ReadFile(storagePath)
	var storageDoc map[string]any
	_ = json.Unmarshal(rawStorage, &storageDoc)
	if storageDoc["unrelatedSetting"] != "keepMe" {
		t.Fatalf("lost unrelated storage.json key")
	}
	local, err := readTraeLocalAuth(storagePath, VariantCN)
	if err != nil {
		t.Fatalf("readTraeLocalAuth: %v", err)
	}
	if accMap, _ := local.AuthRaw["account"].(map[string]any); accMap["scope"] != "marscode" || accMap["loginScope"] != "trae" || accMap["storeRegion"] != "CN" {
		t.Fatalf("expected full official account fields after switch, got %+v", accMap)
	}
	if local.AuthRaw["refreshExpiredAt"] == nil || local.AuthRaw["tokenReleaseAt"] == nil || local.AuthRaw["userRegion"] == nil {
		t.Fatalf("expected official timestamp/region fields injected, got %+v", local.AuthRaw)
	}

	// CheckLogin error code 20324 marks RequiresReauth=true
	invalidLogin = true
	mutReauth, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || mutReauth.RequiresReauth == nil || !*mutReauth.RequiresReauth {
		t.Fatalf("expected RequiresReauth on code 20324, mut=%+v err=%v", mutReauth, err)
	}
}

func TestTraeSwitchPreRefreshesExpiringTokenBeforeInject(t *testing.T) {
	exchanged := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == traeLegacyExchangePath {
			exchanged = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Result": map[string]any{
					"Token":           "at_rotated_fresh",
					"RefreshToken":    "rt_rotated_fresh",
					"TokenExpireAt":   time.Now().Add(72 * time.Hour).Unix(),
					"RefreshExpireAt": time.Now().Add(14 * 24 * time.Hour).Unix(),
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	plug.CNAPIBase = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(upsertInput{
		Email: "exp@trae.cn", UserID: "u_exp", Nickname: "ExpCN", Variant: VariantCN,
		AccessToken: "at_old_expiring", RefreshToken: "rt_old",
		ExpiresAt: time.Now().Add(30 * time.Minute).UnixMilli(),
	}, "")
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	res, err := rt.SwitchAccount(ctx, PlatformID, acc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if !exchanged {
		t.Fatal("expected pre-switch ExchangeToken refresh for expiring account")
	}
	local, err := readTraeLocalAuth(res.WrittenTarget, VariantCN)
	if err != nil {
		t.Fatalf("readTraeLocalAuth: %v", err)
	}
	if local.AccessToken != "at_rotated_fresh" || local.RefreshToken != "rt_rotated_fresh" {
		t.Fatalf("expected rotated fresh tokens injected into storage.json, got at=%q rt=%q", local.AccessToken, local.RefreshToken)
	}
}

func TestTraeVariantPathSeparationAndLegacyFallback(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(tmp, "vault.key"))
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(tmp, foundation.AppPaths{DataDir: tmp}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	// 构造自定义目录中的 Trae CN 与 Trae Global 假可执行文件
	cnDir := filepath.Join(tmp, "CustomD", "Trae CN")
	glDir := filepath.Join(tmp, "CustomE", "Trae")
	soloCNDir := filepath.Join(tmp, "CustomF", "TRAE SOLO CN")
	for _, d := range []string{cnDir, glDir, soloCNDir} {
		if err := os.MkdirAll(filepath.Join(d, "resources", "app"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cnExe := filepath.Join(cnDir, "Trae CN.exe")
	glExe := filepath.Join(glDir, "Trae.exe")
	soloCNExe := filepath.Join(soloCNDir, "TRAE SOLO CN.exe")
	_ = os.WriteFile(cnExe, []byte("cn"), 0o755)
	_ = os.WriteFile(glExe, []byte("gl"), 0o755)
	_ = os.WriteFile(soloCNExe, []byte("solocn"), 0o755)
	_ = os.WriteFile(filepath.Join(cnDir, "resources", "app", "product.json"), []byte(`{"nameShort":"Trae CN","urlProtocol":"trae-cn"}`), 0o600)
	_ = os.WriteFile(filepath.Join(glDir, "resources", "app", "product.json"), []byte(`{"nameShort":"Trae","urlProtocol":"trae"}`), 0o600)
	_ = os.WriteFile(filepath.Join(soloCNDir, "resources", "app", "product.json"), []byte(`{"nameShort":"TRAE SOLO CN","urlProtocol":"trae-solo-cn"}`), 0o600)

	// 1. 各自独立配置时严格按变体返回，互不串用
	both := map[string]string{VariantCN: cnExe, VariantGlobal: glExe, VariantSoloCN: soloCNExe}
	if got := plug.resolveVariantExecutable(VariantCN, both); got.ExePath != cnExe {
		t.Fatalf("VariantCN resolved %q, want %q", got.ExePath, cnExe)
	}
	if got := plug.resolveVariantExecutable(VariantGlobal, both); got.ExePath != glExe {
		t.Fatalf("VariantGlobal resolved %q, want %q", got.ExePath, glExe)
	}
	if got := plug.resolveVariantExecutable(VariantSoloCN, both); got.ExePath != soloCNExe {
		t.Fatalf("VariantSoloCN resolved %q, want %q", got.ExePath, soloCNExe)
	}

	// 2. 兼容旧版本把 Trae CN.exe 误填在 "trae" 键下：国内版可平滑复用
	legacyCN := map[string]string{PlatformID: cnExe}
	if got := plug.resolveVariantExecutable(VariantCN, legacyCN); got.ExePath != cnExe {
		t.Fatalf("legacy CN fallback under 'trae' key failed: got %q, want %q", got.ExePath, cnExe)
	}

	// 3. 国际版路径填在 "trae" 键下时，国内版绝不误用国际版
	onlyGlobal := map[string]string{PlatformID: glExe}
	if got := plug.resolveVariantExecutable(VariantCN, onlyGlobal); got.ExePath != "" {
		t.Fatalf("VariantCN must NOT reuse Global exe from 'trae' key, got %q", got.ExePath)
	}

	// 4. 缺失路径报错必须精确指出变体名与「AI 中心设置 → 常规与路径」位置
	launchErr := plug.LaunchClient(ctx, VariantCN)
	if launchErr == nil {
		t.Fatal("expected missing path error for VariantCN")
	}
	if !strings.Contains(launchErr.Error(), "Trae CN") || !strings.Contains(launchErr.Error(), "AI 中心设置") {
		t.Fatalf("error message should specify Trae CN and AI 中心设置 location, got: %v", launchErr)
	}
}
