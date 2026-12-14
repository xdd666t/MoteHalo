package codex

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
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
	"mote/backend/internal/feature/codex/reset"
)

const creditFixture = `{"available_count":2,"account_id":"space","user_id":"user","credits":[
 {"id":"secret-credit","status":"available","expires_at":2100000000000},
 {"status":"redeemed","expires_at":1765000000},
 {"status":"available","granted_at":"2026-01-01T00:00:00Z","expires_at":2090000000}
]}`

func TestQuotaResetCredits(t *testing.T) {
	for _, tc := range []struct {
		payload      string
		count, times int
	}{
		{creditFixture, 2, 2},
		{`{"available_count":1}`, 1, 0},
		{`{"available_count":3,"credits":"bad"}`, 3, 0},
		{`{"available_count":0,"credits":[{"status":"available"}]}`, 0, 0},
	} {
		var usage usageResponse
		if err := json.Unmarshal([]byte(`{"rate_limit_reset_credits":`+tc.payload+`}`), &usage); err != nil {
			t.Fatal(err)
		}
		q := normalizeQuota(&usage)
		if q.ResetCreditsAvailable != tc.count || len(q.ResetCredits) != tc.times {
			t.Fatalf("bad summary: %+v", q)
		}
		if tc.times > 0 && (q.ResetCredits[0].ExpiresAt != 2090000000000 || q.ResetCredits[0].GrantedAt != 1767225600000 || q.ResetCredits[1].ExpiresAt != 2100000000000) {
			t.Fatalf("bad credit dates: %+v", q.ResetCredits)
		}
		if strings.Contains(string(hostenv.MustMarshalJSON(q)), "secret-credit") {
			t.Fatal("credit ID leaked into quota")
		}
	}
}

type creditStore struct {
	spi.PlatformStore
	account spi.StoredAccount
	docs    map[string]string
}

func (s *creditStore) GetAccount(_ context.Context, id string) (spi.StoredAccount, bool, error) {
	return s.account, s.account.ID == id, nil
}

type creditTransport func(*http.Request) (*http.Response, error)

func (f creditTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func creditPlugin(transport creditTransport) (*Plugin, *creditStore) {
	p := New()
	host := &hostenv.Env{Isolated: true, Client: &http.Client{Transport: transport}, RiskGuard: hostenv.NewRiskGuardState()}
	store := &creditStore{account: spi.StoredAccount{
		ID: "a", Platform: PlatformID, Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "space", UserID: "user"}),
		CredentialsSealed: `{"accessToken":"mock","refreshToken":"unused"}`,
	}}
	p.Init(spi.RuntimeServices{Host: host, Store: store})
	return p, store
}

func TestResetCreditManualReadAndCache(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	p, store := creditPlugin(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != reset.ResetCreditsURL || req.Header.Get("ChatGPT-Account-Id") != "space" ||
			req.Header.Get("Authorization") != "Bearer mock" || req.Body != nil {
			t.Error("unexpected credit request")
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Error("missing timeout")
		}
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(creditFixture))}, nil
	})
	ctx := context.Background()
	done := make(chan error, 1)
	go func() { _, err := p.GetResetCreditTimes(ctx, "a"); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("query ended early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("query never started")
	}
	_, busyErr := p.GetResetCreditTimes(ctx, "a")
	close(release)
	if err := <-done; err != nil || busyErr == nil {
		t.Fatalf("unexpected query outcome %v / %v", err, busyErr)
	}
	result, err := p.GetResetCreditTimes(ctx, "a")
	if err != nil || result.AvailableCount != 2 || len(result.Credits) != 2 || result.CheckedAt == 0 {
		t.Fatalf("cache: %+v %v", result, err)
	}
	result.Credits[0].ExpiresAt = 0
	again, _ := p.GetResetCreditTimes(ctx, "a")
	if again.Credits[0].ExpiresAt == 0 || calls.Load() != 1 {
		t.Fatal("cache mutated or requested twice")
	}
	store.account.ID = "b"
	if _, err := p.GetResetCreditTimes(ctx, "b"); err != nil || calls.Load() != 2 {
		t.Fatalf("wrong account cache: %v", err)
	}
}

func TestResetCreditFailuresNeverRetryOrFollowRedirects(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"limited", 429, "private"}, {"expired", 401, "private"}, {"redirect", 302, "private"},
		{"wrong account", 200, `{"account_id":"other","available_count":1}`},
		{"wrong user", 200, `{"user_id":"other","available_count":1}`},
		{"invalid", 200, `{}`}, {"too large", 200, strings.Repeat(" ", 128*1024) + creditFixture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			p, store := creditPlugin(func(req *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.invalid/"}, "Retry-After": {"3600"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			for range 2 {
				_, err := p.GetResetCreditTimes(context.Background(), "a")
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Fatalf("unsafe response: %v", err)
				}
			}
			if tc.status == 429 {
				store.account.ID = "b"
				if _, err := p.GetResetCreditTimes(context.Background(), "b"); err == nil || time.Until(p.Reset().BackoffUntil()) < 59*time.Minute {
					t.Fatal("Retry-After not honored")
				}
			}
			if calls != 1 {
				t.Fatalf("got %d requests", calls)
			}
		})
	}
}

func TestResetCreditBlockedAccountsStayOffline(t *testing.T) {
	p, store := creditPlugin(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
	initial := store.account
	for _, change := range []func(*spi.StoredAccount){
		func(a *spi.StoredAccount) { a.RequiresReauth = true },
		func(a *spi.StoredAccount) { a.Status = "banned" },
		func(a *spi.StoredAccount) { a.Platform = "other" },
		func(a *spi.StoredAccount) { a.Payload = json.RawMessage(`{"authMode":"apikey","accountId":"space"}`) },
		func(a *spi.StoredAccount) { a.CredentialsSealed = "" },
		func(a *spi.StoredAccount) {
			a.Payload = json.RawMessage(`{"deviceRestricted":true,"accountId":"space"}`)
		},
		func(a *spi.StoredAccount) { p.svc.Host.RecordRateLimit(PlatformID, a.ID, time.Minute, "test", false) },
	} {
		store.account = initial
		change(&store.account)
		if _, err := p.GetResetCreditTimes(context.Background(), "a"); err == nil {
			t.Fatal("expected rejection")
		}
	}
}

func (s *creditStore) GetRawDocument(_ context.Context, k string) (string, bool, error) {
	v, ok := s.docs[k]
	return v, ok, nil
}
func (s *creditStore) PutRawDocument(_ context.Context, k, v string) error {
	if s.docs == nil {
		s.docs = map[string]string{}
	}
	s.docs[k] = v
	return nil
}
func TestCreditRestartAndConsume(t *testing.T) {
	ctx := context.Background()
	var calls int
	p, store := creditPlugin(func(req *http.Request) (*http.Response, error) {
		calls++
		body := `{"available_count":1,"credits":[{"id":"private-id","status":"available","expires_at":2100000000}]}`
		if req.Method == "POST" {
			if req.URL.String() != reset.ResetCreditsURL+"/consume" {
				t.Error(req.URL)
			}
			body = `{"code":"reset","windows_reset":1,"credit":{"id":"private-id"}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	r, err := p.GetResetCreditTimes(ctx, "a")
	if err != nil || r.Confirmation == "" {
		t.Fatalf("missing confirmation %v", err)
	}
	for _, v := range store.docs {
		if strings.Contains(v, r.Confirmation) || strings.Contains(v, "private-id") {
			t.Fatal("secret persisted")
		}
	}
	fresh := New()
	fresh.Init(p.svc)
	local, err := fresh.CachedResetTimes(ctx, "a")
	if err != nil || local == nil || local.Confirmation != "" || local.Credits[0].ExpiresAt != 2100000000000 || calls != 1 {
		t.Fatalf("restart %v %v", local, err)
	}
	store.account.Quota = hostenv.MustMarshalJSON(Quota{UpdatedAt: r.CheckedAt + 1, ResetCreditsAvailable: 2})
	if local, _ := fresh.CachedResetTimes(ctx, "a"); local != nil {
		t.Fatal("stale count")
	}
	store.account.Quota = nil
	raw := hostenv.MustMarshalJSON(map[string]string{"accountId": "a", "confirmation": r.Confirmation})
	if _, err := p.ConsumeResetCredit(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ConsumeResetCredit(ctx, raw); err == nil || calls != 2 {
		t.Fatal("duplicate")
	}
	if local, _ := fresh.CachedResetTimes(ctx, "a"); local != nil {
		t.Fatal("consumed credit restored")
	}
}

func TestResetCreditIgnoresForegroundAndSiblingCooldowns(t *testing.T) {
	ctx := context.Background()
	const twoCredits = `{"available_count":2,"account_id":"space","user_id":"user","credits":[
		{"id":"secret-credit-1","status":"available","granted_at":"2026-01-01T00:00:00Z","expires_at":2090000000},
		{"id":"secret-credit-2","status":"available","expires_at":2100000000000}
	]}`
	p, store := creditPlugin(func(req *http.Request) (*http.Response, error) {
		if req.Method == "POST" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":"reset","windows_reset":1,"credit":{"id":"secret-credit-1"}}`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(twoCredits))}, nil
	})
	env := p.svc.Host.(*hostenv.Env)
	env.RiskGuard.MarkForegroundRefreshAttempt(PlatformID, "a", time.Now())
	env.RecordRateLimit(PlatformID, "sibling", time.Minute, "codex_429", true)

	r, err := p.GetResetCreditTimes(ctx, "a")
	if err != nil || r.Confirmation == "" {
		t.Fatalf("foreground cooldown or sibling 429 should not block explicit reset query, got %+v err=%v", r, err)
	}
	env.RiskGuard.MarkForegroundRefreshAttempt(PlatformID, "a", time.Now())
	raw := hostenv.MustMarshalJSON(map[string]string{"accountId": "a", "confirmation": r.Confirmation})
	if _, err := p.ConsumeResetCredit(ctx, raw); err != nil {
		t.Fatalf("foreground cooldown or sibling 429 should not block consume, got %v", err)
	}

	// Once quota syncs after consume, querying remaining credits must work immediately instead of waiting 15m.
	time.Sleep(2 * time.Millisecond)
	store.account.Quota = hostenv.MustMarshalJSON(Quota{
		UpdatedAt:             time.Now().UnixMilli(),
		ResetCreditsAvailable: 1,
	})
	next, err := p.GetResetCreditTimes(ctx, "a")
	if err != nil || next.AvailableCount != 2 {
		t.Fatalf("expected synced account to allow fresh query, got %+v err=%v", next, err)
	}
}

func TestResetCreditOwnBackoffReportsRemainingWaitAndRefreshesClearTransientError(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	p, store := creditPlugin(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("oops"))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(creditFixture))}, nil
	})
	if _, err := p.GetResetCreditTimes(ctx, "a"); err == nil {
		t.Fatal("expected first call to fail")
	}
	if _, err := p.GetResetCreditTimes(ctx, "a"); err == nil || calls.Load() != 1 {
		t.Fatalf("expected unchanged account to reuse negative cache, calls=%d err=%v", calls.Load(), err)
	}
	// Account refresh updates LastRefreshedAt, invalidating transient negative cache.
	store.account.LastRefreshedAt = time.Now().UnixMilli()
	if r, err := p.GetResetCreditTimes(ctx, "a"); err != nil || r.AvailableCount != 2 || calls.Load() != 2 {
		t.Fatalf("expected refreshed account to retry cleanly, got %+v err=%v calls=%d", r, err, calls.Load())
	}

	// Own-account rate limit blocks with remaining wait time (no vague cooldown wording).
	p.Reset().ClearEntries()
	p.svc.Host.RecordRateLimit(PlatformID, "a", 90*time.Second, "codex_429", false)
	_, err := p.GetResetCreditTimes(ctx, "a")
	if err == nil || !strings.Contains(err.Error(), "限流") || !strings.Contains(err.Error(), "后再试") || strings.Contains(err.Error(), "冷却期") {
		t.Fatalf("unexpected own backoff error: %v", err)
	}
}

func TestResetTimesSQLiteReopen(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		db, err := persistence.OpenStore(filepath.Join(dir, "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		plug := New()
		rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, db, vault, nil, nil, plug)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			mock, fixture := creditPlugin(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(creditFixture))}, nil
			})
			_, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a", Platform: PlatformID, Identity: "a@example.test", Payload: fixture.account.Payload, CredentialsSealed: fixture.account.CredentialsSealed})
			if err != nil {
				t.Fatal(err)
			}
			svc := mock.svc
			svc.Store = plug.svc.Store
			mock.Init(svc)
			if _, err := mock.GetResetCreditTimes(ctx, "a"); err != nil {
				t.Fatal(err)
			}
		} else {
			r, err := plug.CachedResetTimes(ctx, "a")
			if err != nil || r == nil || r.AvailableCount != 2 || len(r.Credits) != 2 || r.Confirmation != "" {
				t.Errorf("reopen %v %v", r, err)
			}
		}
		rt.Close()
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
