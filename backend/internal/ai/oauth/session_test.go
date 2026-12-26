package oauth

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func TestSessionManagerLifecycleAndConcurrency(t *testing.T) {
	var mu sync.Mutex
	var broadcasts []string
	mgr := NewSessionManager(func(platform string) {
		mu.Lock()
		broadcasts = append(broadcasts, platform)
		mu.Unlock()
	})

	if mgr.Snapshot() != nil {
		t.Fatalf("expected nil snapshot initially")
	}

	ctx1 := mgr.Begin(context.Background(), spi.OAuthSessionView{
		Platform: "alpha",
		LoginID:  "login-1",
		Mode:     "browser",
		Status:   "pending",
	})
	if !mgr.IsActive("login-1") || mgr.IsActive("login-2") {
		t.Fatalf("unexpected IsActive state for login-1")
	}
	mgr.SetPending("alpha", "state-1")
	if got := mgr.GetPending("alpha"); got != "state-1" {
		t.Fatalf("expected pending state-1, got %v", got)
	}

	// Update matching loginID mutates view; non-matching is ignored
	mgr.Update("login-1", func(s *spi.OAuthSessionView) { s.UserCode = "ABCD-1234" })
	mgr.Update("wrong-id", func(s *spi.OAuthSessionView) { s.UserCode = "POISON" })
	if snap := mgr.Snapshot(); snap == nil || snap.UserCode != "ABCD-1234" {
		t.Fatalf("unexpected snapshot after Update: %+v", snap)
	}

	// Starting a second session must cancel ctx1
	ctx2 := mgr.Begin(context.Background(), spi.OAuthSessionView{
		Platform: "beta",
		LoginID:  "login-2",
		Mode:     "device",
		Status:   "pending",
	})
	select {
	case <-ctx1.Done():
	case <-time.After(time.Second):
		t.Fatalf("expected previous session ctx1 to be cancelled when Begin is called again")
	}
	if ctx2.Err() != nil {
		t.Fatalf("ctx2 should still be active")
	}

	// FinishWithNotice updates fields and clears pending on completed
	mgr.SetPending("beta", "pending-beta")
	mgr.FinishWithNotice("login-2", "completed", "", "minor warn", "https://verify.example", "hint-ok")
	snap := mgr.Snapshot()
	if snap == nil || snap.Status != "completed" || snap.Warning != "minor warn" || snap.ValidationURL != "https://verify.example" || snap.CallbackHint != "hint-ok" {
		t.Fatalf("unexpected snapshot after FinishWithNotice: %+v", snap)
	}
	if mgr.GetPending("beta") != nil {
		t.Fatalf("expected pending map cleared on completed")
	}

	// Cancel with mismatched loginID should be a no-op
	if plat := mgr.Cancel("other-id"); plat != "" || mgr.Snapshot() == nil {
		t.Fatalf("Cancel with wrong loginID should not clear session, got plat=%q", plat)
	}
	// Cancel matching loginID cancels ctx2 and clears session
	if plat := mgr.Cancel("login-2"); plat != "beta" || mgr.Snapshot() != nil {
		t.Fatalf("expected Cancel to return beta and clear session, got plat=%q snap=%+v", plat, mgr.Snapshot())
	}
	select {
	case <-ctx2.Done():
	case <-time.After(time.Second):
		t.Fatalf("expected ctx2 cancelled")
	}

	// Concurrent Snapshot / SetPending / IsActive safety under -race
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			mgr.SetPending("p", id)
			_ = mgr.GetPending("p")
			_ = mgr.Snapshot()
			_ = mgr.IsActive("login-2")
		}(i)
	}
	wg.Wait()
	mgr.SetPending("p", nil)
	if mgr.GetPending("p") != nil {
		t.Fatalf("expected SetPending(nil) to delete key")
	}

	mu.Lock()
	bcCount := len(broadcasts)
	mu.Unlock()
	if bcCount < 4 {
		t.Fatalf("expected broadcast notifications, got %d", bcCount)
	}
}

func TestReadExternalOAuthClientsSection(t *testing.T) {
	dir := t.TempDir()
	type clientCfg struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	var out clientCfg
	if ReadExternalOAuthClientsSection("", "alpha", &out) {
		t.Fatalf("empty dataDir should return false")
	}
	if ReadExternalOAuthClientsSection(dir, "alpha", &out) {
		t.Fatalf("missing file should return false")
	}

	content := `{"alpha":{"client_id":"cid_123","client_secret":"sec_456"}}`
	if err := os.WriteFile(filepath.Join(dir, ExternalOAuthClientsFileName), []byte(content), 0o600); err != nil {
		t.Fatalf("write oauth_clients.json: %v", err)
	}
	if !ReadExternalOAuthClientsSection(dir, "  ALPHA ", &out) {
		t.Fatalf("expected case-insensitive section match")
	}
	if out.ClientID != "cid_123" || out.ClientSecret != "sec_456" {
		t.Fatalf("unexpected decoded config: %+v", out)
	}
	if ReadExternalOAuthClientsSection(dir, "missing", &out) {
		t.Fatalf("unknown section should return false")
	}
}

func TestSpawnLoopbackServerAndListener(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotCode := make(chan string, 1)
	port, err := SpawnLoopbackServer(ctx, nil, "/cb", func(q url.Values) (bool, string) {
		code := q.Get("code")
		if code == "bad" {
			return false, "denied"
		}
		gotCode <- code
		return true, "welcome"
	})
	if err != nil || port <= 0 {
		t.Fatalf("SpawnLoopbackServer failed: port=%d err=%v", port, err)
	}

	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/cb?code=ok_xyz")
	if err != nil {
		t.Fatalf("GET loopback callback failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "welcome") {
		t.Fatalf("unexpected callback response: status=%d body=%s", resp.StatusCode, string(body))
	}
	if c := <-gotCode; c != "ok_xyz" {
		t.Fatalf("expected callback code ok_xyz, got %q", c)
	}

	// Test SpawnLoopbackListener error path + WaitGroup completion on ctx cancel
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	lCtx, lCancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	SpawnLoopbackListener(&wg, lCtx, ln, "/oauth", func(reqURL *url.URL) (string, error) {
		if reqURL.Query().Get("err") != "" {
			return "", io.ErrUnexpectedEOF
		}
		return "user@example.com", nil
	})
	resp2, err := http.Get("http://" + ln.Addr().String() + "/oauth?err=1")
	if err != nil {
		t.Fatalf("GET listener failed: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on handler error, got %d", resp2.StatusCode)
	}
	lCancel()
	wg.Wait()
}

func TestOAuthCallbackHTMLEscapesXSS(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	xss := `<script>alert("x")</script>`

	port, err := SpawnLoopbackServer(ctx, nil, "/cb", func(_ url.Values) (bool, string) {
		return true, xss
	})
	if err != nil {
		t.Fatalf("SpawnLoopbackServer: %v", err)
	}
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/cb")
	if err != nil {
		t.Fatalf("GET /cb: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	body := string(bodyBytes)
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("expected escaped script tag in SpawnLoopbackServer response, got: %s", body)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	lCtx, lCancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	SpawnLoopbackListener(&wg, lCtx, ln, "/oauth", func(reqURL *url.URL) (string, error) {
		if reqURL.Query().Get("err") != "" {
			return "", errors.New(xss)
		}
		return xss, nil
	})
	respErr, err := http.Get("http://" + ln.Addr().String() + "/oauth?err=1")
	if err != nil {
		t.Fatalf("GET /oauth?err=1: %v", err)
	}
	errBodyBytes, _ := io.ReadAll(respErr.Body)
	_ = respErr.Body.Close()
	errBody := string(errBodyBytes)
	if strings.Contains(errBody, "<script>") || !strings.Contains(errBody, "&lt;script&gt;") {
		t.Fatalf("expected escaped script tag in error response, got: %s", errBody)
	}
	lCancel()
	wg.Wait()

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen2: %v", err)
	}
	lCtx2, lCancel2 := context.WithCancel(context.Background())
	var wg2 sync.WaitGroup
	SpawnLoopbackListener(&wg2, lCtx2, ln2, "/oauth", func(_ *url.URL) (string, error) {
		return xss, nil
	})
	respOk, err := http.Get("http://" + ln2.Addr().String() + "/oauth")
	if err != nil {
		t.Fatalf("GET /oauth: %v", err)
	}
	okBodyBytes, _ := io.ReadAll(respOk.Body)
	_ = respOk.Body.Close()
	okBody := string(okBodyBytes)
	if strings.Contains(okBody, "<script>") || !strings.Contains(okBody, "&lt;script&gt;") {
		t.Fatalf("expected escaped script tag in success label response, got: %s", okBody)
	}
	lCancel2()
	wg2.Wait()
}

func TestOAuthCryptoAndParsingHelpers(t *testing.T) {
	// RFC 7636 Appendix B test vector for PKCE S256
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	wantChallenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := PKCEChallenge(verifier); got != wantChallenge {
		t.Fatalf("PKCEChallenge mismatch: got %q want %q", got, wantChallenge)
	}

	if r := RandomBase64URL(24); len(r) < 32 {
		t.Fatalf("expected >=32 chars from RandomBase64URL(24), got %d", len(r))
	}

	// DecodeJWTPayload with unpadded base64url (mod 2 / mod 3)
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"a@b.c"}`))
	claims := DecodeJWTPayload("hdr." + payload + ".sig")
	if claims == nil || claims["email"] != "a@b.c" {
		t.Fatalf("unexpected JWT claims: %+v", claims)
	}
	if DecodeJWTPayload("invalid") != nil {
		t.Fatalf("expected nil for invalid JWT")
	}

	if code := ExtractJSONErrorCode([]byte(`{"error":{"code":"token_expired"}}`)); code != "token_expired" {
		t.Fatalf("expected nested error code token_expired, got %q", code)
	}
	if code := ExtractJSONErrorCode([]byte(`{"error":"slow_down"}`)); code != "slow_down" {
		t.Fatalf("expected flat error code slow_down, got %q", code)
	}
	if code := ExtractJSONErrorCode([]byte(`not json`)); code != "" {
		t.Fatalf("expected empty on non-json, got %q", code)
	}

	if got := ParseIntervalSeconds(float64(7), 5); got != 7 {
		t.Fatalf("expected 7, got %d", got)
	}
	if got := ParseIntervalSeconds("12", 5); got != 12 {
		t.Fatalf("expected 12, got %d", got)
	}
	if got := ParseIntervalSeconds(float64(0), 5); got != 5 {
		t.Fatalf("expected fallback 5, got %d", got)
	}

	if ms := ParseISO8601Ms("2026-06-01T12:00:00Z"); ms != time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("unexpected ParseISO8601Ms: %d", ms)
	}
	if ms := ParseISO8601Ms("not-a-date"); ms != 0 {
		t.Fatalf("expected 0 for invalid timestamp, got %d", ms)
	}
}
