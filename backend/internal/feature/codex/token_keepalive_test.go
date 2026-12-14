package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/runtime"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/proto"
)

func newCodexKeepaliveTestPlugin(t *testing.T) (*Plugin, spi.PlatformStore, string) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	rt.Env.ProcLauncher = hostenv.NoopClientLauncher{}
	t.Cleanup(func() { rt.Close() })
	return plug, plug.svc.Store, dir
}

func makeCodexTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal jwt claims: %v", err)
	}
	pay := base64.RawURLEncoding.EncodeToString(b)
	return hdr + "." + pay + ".sig"
}

func TestCodexRefreshPreservesRotatedTokenWhenUsageFailsAndWritesBackIdleLocalAuth(t *testing.T) {
	ctx := context.Background()
	plug, store, home := newCodexKeepaliveTestPlugin(t)
	plug.OAuthClientID = "" // 验证无需手动配置即可通过兜底公开 client_id 刷新

	expiredAT := makeCodexTestJWT(t, map[string]any{
		"exp":   time.Now().Add(-10 * time.Minute).Unix(),
		"email": "rotate@example.com",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acc-rot-1",
		},
	})
	freshAT := makeCodexTestJWT(t, map[string]any{
		"exp":   time.Now().Add(24 * time.Hour).Unix(),
		"email": "rotate@example.com",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acc-rot-1",
		},
	})

	var gotClientID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotClientID = body["client_id"]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshAT,
				"refresh_token": "rt-rotated-2",
			})
		case "/usage":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limit_exceeded"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	plug.AuthBaseURL = srv.URL
	plug.UsageURL = srv.URL + "/usage"

	// 写入本机默认 ~/.codex/auth.json（模拟客户端未运行但默认 auth.json 是该账号）
	codexDir := filepath.Join(home, ".codex")
	_ = os.MkdirAll(codexDir, 0o700)
	localAuthPath := filepath.Join(codexDir, "auth.json")
	_ = os.WriteFile(localAuthPath, []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"`+expiredAT+`","refresh_token":"rt-old-1","account_id":"acc-rot-1"}}`), 0o600)

	acc, _, err := store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:       "codex-rot-1",
		Platform: PlatformID,
		Identity: "rotate@example.com",
		CredentialsSealed: plug.sealCredentials(Credentials{
			AccessToken:  expiredAT,
			RefreshToken: "rt-old-1",
		}),
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode:        "oauth",
			AccountID:       "acc-rot-1",
			TokenGeneration: 1,
			TokenUpdatedAt:  time.Now().Add(-10 * 24 * time.Hour).Unix(),
		}),
	})
	if err != nil {
		t.Fatalf("UpsertAccount: %v", err)
	}

	mut, refErr := plug.RefreshAccount(ctx, acc, true)
	if refErr == nil {
		t.Fatalf("expected fetchUsage 429 error")
	}
	if gotClientID != defaultCodexPublicClientID {
		t.Fatalf("expected fallback client_id %q, got %q", defaultCodexPublicClientID, gotClientID)
	}
	if mut.CredentialsSealed == nil {
		t.Fatalf("expected rotated CredentialsSealed returned on error mutation")
	}

	// 验证新 refresh_token 已立即落盘至 SQLite（未被 429 错误丢弃）
	latest, found, _ := store.GetAccount(ctx, acc.ID)
	if !found {
		t.Fatalf("account disappeared")
	}
	gotCreds := plug.openCredentials(latest)
	if gotCreds.RefreshToken != "rt-rotated-2" || gotCreds.AccessToken != freshAT {
		t.Fatalf("expected rotated creds persisted despite usage 429, got rt=%q", gotCreds.RefreshToken)
	}
	if latest.RequiresReauth {
		t.Fatalf("429 should not mark RequiresReauth")
	}

	// 验证客户端未运行时已同步回写本机 auth.json，防止下次启动官方 Codex 拿旧 RT 互炸
	rawLocal, err := os.ReadFile(localAuthPath)
	if err != nil {
		t.Fatalf("read local auth.json: %v", err)
	}
	if !strings.Contains(string(rawLocal), "rt-rotated-2") {
		t.Fatalf("expected local auth.json updated with rotated refresh_token, got %s", string(rawLocal))
	}
}

func TestCodexTokenKeepaliveDefersDefaultProfileAndRefreshesStaleStandby(t *testing.T) {
	ctx := context.Background()
	plug, store, home := newCodexKeepaliveTestPlugin(t)

	defaultAT := makeCodexTestJWT(t, map[string]any{
		"exp":   time.Now().Add(48 * time.Hour).Unix(),
		"email": "default@example.com",
	})
	validAT := makeCodexTestJWT(t, map[string]any{
		"exp":   time.Now().Add(48 * time.Hour).Unix(),
		"email": "standby@example.com",
	})
	newAT := makeCodexTestJWT(t, map[string]any{
		"exp":   time.Now().Add(10 * 24 * time.Hour).Unix(),
		"email": "standby@example.com",
	})

	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  newAT,
			"refresh_token": "rt-standby-new",
		})
	}))
	defer srv.Close()
	plug.AuthBaseURL = srv.URL

	// 1. 本机默认 auth.json 持有 rt-default，后台保活必须让权跳过
	codexDir := filepath.Join(home, ".codex")
	_ = os.MkdirAll(codexDir, 0o700)
	_ = os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"`+defaultAT+`","refresh_token":"rt-default"}}`), 0o600)

	defAcc, _, _ := store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:       "codex-default",
		Platform: PlatformID,
		Identity: "default@example.com",
		CredentialsSealed: plug.sealCredentials(Credentials{
			AccessToken:  defaultAT,
			RefreshToken: "rt-default",
		}),
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode:        "oauth",
			TokenGeneration: 1,
			TokenUpdatedAt:  time.Now().Add(-9 * 24 * time.Hour).Unix(),
		}),
	})
	nowMs := time.Now().UnixMilli()
	if !plug.IsTokenKeepaliveDue(ctx, defAcc, nowMs) {
		t.Fatalf("expected 9-day-old account to be keepalive due")
	}
	resDef, err := plug.KeepaliveToken(ctx, defAcc, true, nowMs)
	if err != nil || resDef.Status != spi.TokenKeepaliveDeferred {
		t.Fatalf("expected default profile deferred, got status=%s err=%v", resDef.Status, err)
	}
	if tokenCalls.Load() != 0 {
		t.Fatalf("expected 0 network calls for deferred default profile, got %d", tokenCalls.Load())
	}

	// 2. 非默认备用号满 8 天未更新 -> 主动滚动保活成功
	standbyAcc, _, _ := store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:       "codex-standby",
		Platform: PlatformID,
		Identity: "standby@example.com",
		CredentialsSealed: plug.sealCredentials(Credentials{
			AccessToken:  validAT,
			RefreshToken: "rt-standby-old",
		}),
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode:        "oauth",
			TokenGeneration: 2,
			TokenUpdatedAt:  time.Now().Add(-9 * 24 * time.Hour).Unix(),
		}),
	})
	resStandby, err := plug.KeepaliveToken(ctx, standbyAcc, false, nowMs)
	if err != nil || resStandby.Status != spi.TokenKeepaliveUpdated || !resStandby.HasMutation {
		t.Fatalf("expected standby keepalive updated, got res=%+v err=%v", resStandby, err)
	}
	if tokenCalls.Load() != 1 {
		t.Fatalf("expected 1 refresh call, got %d", tokenCalls.Load())
	}
	if resStandby.Mutation.CredentialsSealed == nil {
		t.Fatalf("expected sealed credentials in keepalive mutation")
	}
}

func TestCodexClassifyAuthErrorDoesNotPermanentlyLockReused(t *testing.T) {
	class, reauth, revoked, _ := proto.ClassifyAuthError("refresh_token_reused", "HTTP 401")
	if class != proto.AuthErrReused || reauth || revoked {
		t.Fatalf("refresh_token_reused should not mark permanent revoked/reauth: class=%s reauth=%v revoked=%v", class, reauth, revoked)
	}
	class, reauth, revoked, _ = proto.ClassifyAuthError("refresh_token_expired", "HTTP 400")
	if class != proto.AuthErrRefreshInvalid || !reauth || revoked {
		t.Fatalf("refresh_token_expired should mark reauth without permanent revoked: class=%s reauth=%v revoked=%v", class, reauth, revoked)
	}
	class, reauth, revoked, _ = proto.ClassifyAuthError("token_revoked", "HTTP 401")
	if class != proto.AuthErrRevoked || !reauth || !revoked {
		t.Fatalf("token_revoked should mark reauth+revoked: class=%s reauth=%v revoked=%v", class, reauth, revoked)
	}
	class, reauth, revoked, _ = proto.ClassifyAuthError("unsupported_country_region_territory", "HTTP 403")
	if class != proto.AuthErrTransient || reauth || revoked {
		t.Fatalf("region error should be transient: class=%s reauth=%v revoked=%v", class, reauth, revoked)
	}
}
