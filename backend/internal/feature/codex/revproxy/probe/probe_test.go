package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeAccountStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer ok-token":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "Bearer bad-token":
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer limit-token":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	resOK := ProbeAccount(context.Background(), srv.Client(), AccountProbeInput{
		AccountID:    "acc-1",
		AccessToken:  "ok-token",
		ChatGPTAccID: "acct-1",
		EndpointURL:  srv.URL,
	})
	if !resOK.OK || resOK.StatusCode != http.StatusOK {
		t.Fatalf("expected probe ok, got %+v", resOK)
	}

	res401 := ProbeAccount(context.Background(), srv.Client(), AccountProbeInput{
		AccountID:   "acc-2",
		AccessToken: "bad-token",
		EndpointURL: srv.URL,
	})
	if res401.OK || res401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 failure, got %+v", res401)
	}

	res429 := ProbeAccount(context.Background(), srv.Client(), AccountProbeInput{
		AccountID:   "acc-3",
		AccessToken: "limit-token",
		EndpointURL: srv.URL,
	})
	if res429.OK || res429.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 failure, got %+v", res429)
	}
}

func TestBuildDoctorReportScoring(t *testing.T) {
	healthy := BuildDoctorReport(DoctorInput{
		EngineInstalled:  true,
		EngineVersion:    "v8.2.0",
		AdvancedEngine:   true,
		Running:          true,
		BoundOAuthStatus: "healthy",
		PoolTotal:        3,
		PoolHealthy:      3,
		QuotaAware:       true,
		Affinity:         true,
		RoutingStrategy:  "weighted-round-robin",
	})
	if healthy.Overall != "ok" || healthy.Score != 100 {
		t.Fatalf("expected perfect doctor score, got %+v", healthy)
	}

	broken := BuildDoctorReport(DoctorInput{
		EngineInstalled: false,
		WatchdogCircuit: true,
		WatchdogCrashes: 5,
		PoolTotal:       0,
	})
	if broken.Overall != "error" || broken.Score >= 50 {
		t.Fatalf("expected degraded error report, got %+v", broken)
	}
}
