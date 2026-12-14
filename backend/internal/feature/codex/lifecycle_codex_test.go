package codex

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/runtime"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/wakeup"
)

func TestAuditCancel(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":"wake@example.com","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"ws-wake-1","chatgpt_plan_type":"team"}}`, time.Now().Add(2*time.Hour).Unix())))
	jwtTok := "eyJhbGciOiJub25lIn0." + jwtPayload + ".sig"
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-time.After(6 * time.Second):
		}
	}))
	defer srv.Close()
	defer close(release)
	plug := New()
	plug.UsageURL = srv.URL + "/usage"
	plug.CheckURL = srv.URL + "/check"
	plug.SubscriptionsURL = srv.URL + "/subscriptions"
	plug.ResponsesURL = srv.URL + "/responses"
	plug.WakeupSkipJitter = true
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	oauthAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "wake@example.com", DisplayName: "工作空间",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-wake-1", AccountName: "工作空间", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok}),
	})
	if err != nil {
		t.Fatalf("upsert oauth: %v", err)
	}
	refresh := false
	run := func(done chan struct{}) {
		defer close(done)
		plug.WakeupAccounts(ctx, WakeupAccountsInput{AccountIDs: []string{oauthAcc.ID}, Engine: WakeupEngineAPI, RefreshAfter: &refresh})
	}
	wait := func(ch chan struct{}) {
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout")
		}
	}
	a, b := make(chan struct{}), make(chan struct{})
	go run(a)
	wait(entered)
	go run(b)
	wait(entered)
	wait(a)
	if !plug.CancelWakeup() {
		t.Fatal("second batch active but cancel handle lost")
	}
	wait(b)
}
func TestAuditPartial(t *testing.T) {
	v, e := wakeup.ParseWakeupResponsesReply([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"hel\"}\n\n"))
	if e == nil {
		t.Errorf("partial stream reported success: %q", v)
	}
}
