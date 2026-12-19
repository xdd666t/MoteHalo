package codex

import (
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/appserver"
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
	defer close(release)

	plug := New()
	plug.WakeupSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			runTurnFn: func(ctx context.Context, _ appserver.TurnRequest) (appserver.TurnResult, error) {
				entered <- struct{}{}
				select {
				case <-ctx.Done():
					return appserver.TurnResult{}, ctx.Err()
				case <-release:
					return appserver.TurnResult{Reply: "ok"}, nil
				case <-time.After(6 * time.Second):
					return appserver.TurnResult{Reply: "timeout"}, nil
				}
			},
		}, nil
	})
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
		_, _ = plug.WakeupAccounts(ctx, WakeupAccountsInput{AccountIDs: []string{oauthAcc.ID}, RefreshAfter: &refresh})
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
