package codex

import (
	"context"
	"encoding/json"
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
)

func fixtureRateLimitsWithCredits() appserver.RateLimitsResult {
	return appserver.RateLimitsResult{
		AccountID:             "space",
		PlanType:              "pro",
		ResetCreditsAvailable: 2,
		ResetCredits: []appserver.ResetCreditRecord{
			{ID: "secret-credit-2", Status: "available", ExpiresAtMs: 2100000000000},
			{ID: "secret-credit-1", Status: "available", GrantedAtMs: 1767225600000, ExpiresAtMs: 2090000000000},
		},
	}
}

func TestQuotaResetCredits(t *testing.T) {
	q := fixtureRateLimitsWithCredits().ToQuota()
	if q.ResetCreditsAvailable != 2 || len(q.ResetCredits) != 2 {
		t.Fatalf("bad summary: %+v", q)
	}
	if q.ResetCredits[0].ExpiresAt != 2090000000000 || q.ResetCredits[0].GrantedAt != 1767225600000 || q.ResetCredits[1].ExpiresAt != 2100000000000 {
		t.Fatalf("bad credit dates: %+v", q.ResetCredits)
	}
	if strings.Contains(string(hostenv.MustMarshalJSON(q)), "secret-credit") {
		t.Fatal("credit ID leaked into quota")
	}

	qZero := (&appserver.RateLimitsResult{ResetCreditsAvailable: 0}).ToQuota()
	if qZero.ResetCreditsAvailable != 0 || len(qZero.ResetCredits) != 0 {
		t.Fatalf("unexpected zero summary: %+v", qZero)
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

func creditPlugin(factory appserver.SessionFactory) (*Plugin, *creditStore) {
	p := New()
	host := &hostenv.Env{Isolated: true, RiskGuard: hostenv.NewRiskGuardState()}
	store := &creditStore{account: spi.StoredAccount{
		ID: "a", Platform: PlatformID, Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "space", UserID: "user"}),
		CredentialsSealed: `{"accessToken":"mock","refreshToken":"unused"}`,
	}}
	p.Init(spi.RuntimeServices{Host: host, Store: store})
	attachFakeCodexCLI(p, "0.172.0", factory)
	return p, store
}

func TestResetCreditManualReadAndCache(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readLimitsFn: func(ctx context.Context) (appserver.RateLimitsResult, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing timeout")
				}
				if calls.Add(1) == 1 {
					close(started)
					<-release
				}
				return fixtureRateLimitsWithCredits(), nil
			},
		}, nil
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

func TestResetCreditFailuresNeverRetry(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  appserver.RateLimitsResult
		err  error
		isRL bool
	}{
		{"limited", appserver.RateLimitsResult{}, &appserver.RPCError{HTTPStatus: 429, IsRateLimited: true, Message: "private 429"}, true},
		{"expired", appserver.RateLimitsResult{}, &appserver.RPCError{HTTPStatus: 401, IsUnauthorized: true, Message: "private 401"}, false},
		{"wrong account", appserver.RateLimitsResult{AccountID: "other", ResetCreditsAvailable: 1}, nil, false},
		{"method not found", appserver.RateLimitsResult{}, &appserver.RPCError{Code: -32601, IsMethodNotFound: true, Message: "private method"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
				return &fakeAppServerSession{
					readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
						calls++
						return tc.res, tc.err
					},
				}, nil
			})
			for range 2 {
				_, err := p.GetResetCreditTimes(context.Background(), "a")
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Fatalf("unsafe response: %v", err)
				}
			}
			if tc.isRL {
				store.account.ID = "b"
				if _, err := p.GetResetCreditTimes(context.Background(), "b"); err == nil || p.Reset().BackoffUntil().Before(time.Now()) {
					t.Fatal("rate limit backoff not honored")
				}
			}
			if calls != 1 {
				t.Fatalf("got %d requests", calls)
			}
		})
	}
}

func TestResetCreditBlockedAccountsStayOffline(t *testing.T) {
	p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		t.Fatal("unexpected session open")
		return nil, nil
	})
	initial := store.account
	for _, change := range []func(*spi.StoredAccount){
		func(a *spi.StoredAccount) { a.RequiresReauth = true },
		func(a *spi.StoredAccount) { a.Status = "banned" },
		func(a *spi.StoredAccount) { a.Platform = "other" },
		func(a *spi.StoredAccount) { a.Payload = json.RawMessage(`{"authMode":"apikey","accountId":"space"}`) },
		func(a *spi.StoredAccount) { a.CredentialsSealed = "" },
		func(a *spi.StoredAccount) { a.Payload = json.RawMessage(`{"deviceRestricted":true,"accountId":"space"}`) },
		func(a *spi.StoredAccount) { p.svc.Host.RecordRateLimit(PlatformID, a.ID, time.Minute, "test", false) },
	} {
		store.account = initial
		change(&store.account)
		if _, err := p.GetResetCreditTimes(context.Background(), "a"); err == nil {
			t.Fatal("expected rejection")
		}
	}
}

func TestCreditRestartAndConsume(t *testing.T) {
	ctx := context.Background()
	var calls int
	var gotCreditID string
	p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				calls++
				return appserver.RateLimitsResult{
					AccountID: "space", ResetCreditsAvailable: 1,
					ResetCredits: []appserver.ResetCreditRecord{{ID: "private-id", Status: "available", ExpiresAtMs: 2100000000000}},
				}, nil
			},
			consumeFn: func(_ context.Context, creditID, _ string) (appserver.ConsumeResetResult, error) {
				calls++
				gotCreditID = creditID
				return appserver.ConsumeResetResult{Outcome: "reset"}, nil
			},
		}, nil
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
	if gotCreditID != "private-id" {
		t.Fatalf("expected private-id passed to app-server consume, got %q", gotCreditID)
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
	p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				return fixtureRateLimitsWithCredits(), nil
			},
			consumeFn: func(_ context.Context, _, _ string) (appserver.ConsumeResetResult, error) {
				return appserver.ConsumeResetResult{Outcome: "reset"}, nil
			},
		}, nil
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
	p, store := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				if calls.Add(1) == 1 {
					return appserver.RateLimitsResult{}, &appserver.RPCError{HTTPStatus: 500, Message: "oops"}
				}
				return fixtureRateLimitsWithCredits(), nil
			},
		}, nil
	})
	if _, err := p.GetResetCreditTimes(ctx, "a"); err == nil {
		t.Fatal("expected first call to fail")
	}
	if _, err := p.GetResetCreditTimes(ctx, "a"); err == nil || calls.Load() != 1 {
		t.Fatalf("expected unchanged account to reuse negative cache, calls=%d err=%v", calls.Load(), err)
	}
	store.account.LastRefreshedAt = time.Now().UnixMilli()
	if r, err := p.GetResetCreditTimes(ctx, "a"); err != nil || r.AvailableCount != 2 || calls.Load() != 2 {
		t.Fatalf("expected refreshed account to retry cleanly, got %+v err=%v calls=%d", r, err, calls.Load())
	}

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
			mock, fixture := creditPlugin(func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
				return &fakeAppServerSession{
					readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
						return fixtureRateLimitsWithCredits(), nil
					},
				}, nil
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
