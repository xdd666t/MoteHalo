package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/agcli"
	"motehalo/backend/internal/feature/antigravity/proto"
)

func TestReconcileDetectsKeyringAndJetskiCredentialSplit(t *testing.T) {
	p, rt, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	accA, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ag_dsa", Platform: PlatformID, Identity: "dsa666t@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{RefreshToken: "1//rt-dsa", AccessToken: "ya29.dsa"}),
		Payload:           hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 3600}),
	})
	if err != nil {
		t.Fatalf("upsert A: %v", err)
	}
	accB, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ag_xsg", Platform: PlatformID, Identity: "xsg666c@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{RefreshToken: "1//rt-xsg", AccessToken: "ya29.xsg"}),
		Payload:           hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 3600}),
		SetActive:         true,
	})
	if err != nil {
		t.Fatalf("upsert B: %v", err)
	}

	// Simulate Android Studio ACP overwriting WinCred to dsa666t while jetski-standalone-oauth-token remains xsg666c.
	dsaPayload, _ := json.Marshal(map[string]any{
		"token":          map[string]any{"refresh_token": "1//rt-dsa", "access_token": "ya29.dsa"},
		"id_token_email": "dsa666t@gmail.com",
	})
	xsgPayload, _ := json.Marshal(map[string]any{
		"token":          map[string]any{"refresh_token": "1//rt-xsg", "access_token": "ya29.xsg"},
		"id_token_email": "xsg666c@gmail.com",
	})
	if err := p.svc.Host.Creds().Write(agCredSpec(), dsaPayload); err != nil {
		t.Fatalf("write keyring: %v", err)
	}
	fbDir := filepath.Join(root, ".gemini")
	if err := os.MkdirAll(fbDir, 0o700); err != nil {
		t.Fatalf("mkdir .gemini: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fbDir, agFallbackFileName), xsgPayload, 0o600); err != nil {
		t.Fatalf("write jetski fallback: %v", err)
	}

	st, matchedID := p.ReconcileClient(ctx, []spi.StoredAccount{accA, accB}, accB.ID)
	if matchedID != accA.ID {
		t.Fatalf("expected keyring match %s, got %s", accA.ID, matchedID)
	}
	if !strings.Contains(st.SyncWarning, "凭据脑裂") || !strings.Contains(st.SyncWarning, "dsa666t@gmail.com") || !strings.Contains(st.SyncWarning, "xsg666c@gmail.com") {
		t.Fatalf("expected credential split warning naming both accounts, got %q", st.SyncWarning)
	}
	if len(st.Targets) == 0 || st.Targets[0].Synced {
		t.Fatalf("expected desktop target Synced=false on credential split, got %+v", st.Targets)
	}
	now := time.Now().UnixMilli()
	if !rt.HasUsageDriftInWindow(PlatformID, now-60_000, now+60_000) {
		t.Fatal("expected credential split to record usage drift marker")
	}
}

func TestWriteSwitchTargetsConcurrentReportsCLIWriteFailure(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	fbPath := filepath.Join(root, ".gemini", agFallbackFileName)
	cliDir := filepath.Join(root, ".gemini", "antigravity-cli")
	cliPath := filepath.Join(cliDir, agCLISessionFileName)
	// Place a directory at cliPath so AtomicWriteFile/Rename fails deterministically on all OSes.
	if err := os.MkdirAll(cliPath, 0o700); err != nil {
		t.Fatalf("mkdir blocker at cliPath: %v", err)
	}
	payload := []byte(`{"token":{"access_token":"a","refresh_token":"1//rt"}}`)
	cfg := DefaultSettings()
	cfg.SyncCLI = true
	cfg.SyncIDE = false

	_, warns, fatalErr := p.writeSwitchTargetsConcurrent(ctx, "desktop", "xsg666c@gmail.com", Payload{}, cfg, fbPath, cliDir, cliPath, nil, payload, payload, "a", "1//rt", "", time.Now().Unix()+3600)
	if fatalErr != nil {
		t.Fatalf("desktop switch should degrade CLI write failure to warning, got fatalErr=%v", fatalErr)
	}
	joined := strings.Join(warns, ";")
	if !strings.Contains(joined, "同步 agy CLI 会话凭据失败") {
		t.Fatalf("expected CLI write failure warning, got warns=%v", warns)
	}

	_, _, cliFatal := p.writeSwitchTargetsConcurrent(ctx, "cli", "xsg666c@gmail.com", Payload{}, cfg, fbPath, cliDir, cliPath, nil, payload, payload, "a", "1//rt", "", time.Now().Unix()+3600)
	if cliFatal == nil || !strings.Contains(cliFatal.Error(), "写入 agy CLI 会话凭据失败") {
		t.Fatalf("expected fatal error when target=cli fails writing CLI session, got %v", cliFatal)
	}
}

func TestDirtyCycleDriftSuppressesEWMACalibrationAndSeparatesCLIScope(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()

	now := time.Now().UnixMilli()
	rt.RecordUsageTimeline(PlatformID, "xsg666c@gmail.com", now-3_600_000, 2)
	rt.RecordUsageTimeline(PlatformID+":cli", "dsa666t@gmail.com", now-3_600_000, 2)

	p.Scanner.SeedCached(now, []spi.UsageEvent{
		{ID: "desk-1", ConversationID: "c1", TimestampMs: now - 60_000, Model: "gemini-2.5-pro", InputTokens: 1000, OutputTokens: 500, SourceScope: ""},
		{ID: "cli-1", ConversationID: "c2", TimestampMs: now - 60_000, Model: "gemini-2.5-pro", InputTokens: 2000, OutputTokens: 800, SourceScope: "cli"},
	})
	scanRes, err := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	if err != nil {
		t.Fatalf("ScanOrFetchEvents: %v", err)
	}
	gotByID := map[string]string{}
	for _, ev := range scanRes.Events {
		gotByID[ev.ID] = ev.AccountEmail
	}
	if gotByID["desk-1"] != "xsg666c@gmail.com" {
		t.Fatalf("desktop event should map to xsg666c@gmail.com, got %q", gotByID["desk-1"])
	}
	if gotByID["cli-1"] != "dsa666t@gmail.com" {
		t.Fatalf("cli event should map to dsa666t@gmail.com, got %q", gotByID["cli-1"])
	}

	// Verify drift marker inside the active 5h cycle blocks EWMA calibration pollution.
	resetAt := now + 3*3600*1000
	rt.RecordUsageDrift(PlatformID, now-30_000)

	prevFrac := 1.0
	nextFrac := 0.738
	prevQ := hostenv.MustMarshalJSON(Quota{
		SubscriptionTier: "PRO", UpdatedAt: now - 120_000,
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 100, RemainingFraction: &prevFrac, ResetAt: resetAt}},
	})
	nextQ := hostenv.MustMarshalJSON(Quota{
		SubscriptionTier: "PRO", UpdatedAt: now,
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 73, RemainingFraction: &nextFrac, ResetAt: resetAt}},
	})
	acc := spi.StoredAccount{ID: "ag_xsg", Platform: PlatformID, Identity: "xsg666c@gmail.com", Quota: nextQ}
	p.OnQuotaUpdated(ctx, acc, prevQ, now-120_000)

	if len(p.Calibrator.ExportPortableBundle(PlatformID).Memories) != 0 {
		t.Fatalf("dirty cycle with drift marker must not pollute EWMA calibration memories, got %+v", p.Calibrator.ExportPortableBundle(PlatformID).Memories)
	}
}

func TestMissingAICodeScopeDetectedAndSkipsFutureCreditsProbe(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()

	var creditsCalls int
	p.AgyBinaryOverride = "/fake/agy"
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("agy 1.5.29\n"), ExitCode: 0}, nil
		}
		profileDir := filepath.Join(workDir, ".gemini", "antigravity-cli")
		_ = os.MkdirAll(profileDir, 0o700)
		if len(args) > 0 && args[0] == "usage" {
			logContent := "composite_token_storage.go:10 Using file-based token storage\nserver_oauth.go:20 applyAuthResult: email=legacy@gmail.com\nOAuth token lacks https://www.googleapis.com/auth/aicode; routing AICode traffic to CCPA (ACCESS_TOKEN_SCOPE_INSUFFICIENT)\n"
			_ = os.WriteFile(filepath.Join(profileDir, "cli.log"), []byte(logContent), 0o600)
			return process.CaptureResult{
				Stdout: []byte(`{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-carbon-5h","window":"5h","remaining_fraction":0.8,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`),
			}, nil
		}
		if len(args) > 1 && args[1] == "/credits" {
			creditsCalls++
			return process.CaptureResult{ExitCode: 1}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}

	acc := spi.StoredAccount{
		ID: "ag_legacy", Platform: PlatformID, Identity: "legacy@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{RefreshToken: "1//rt-legacy", AccessToken: "ya29.legacy"}),
		Payload:           hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 3600}),
	}
	mut, err := p.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount failed: %v", err)
	}
	if creditsCalls != 0 {
		t.Fatalf("expected /credits probe to be skipped when usage log reports missing aicode scope, got %d calls", creditsCalls)
	}
	pl := proto.DecodePayload(spi.StoredAccount{Payload: mut.Payload})
	if !strings.Contains(pl.ScopeWarning, "aicode") {
		t.Fatalf("expected ScopeWarning to be persisted on payload, got %q", pl.ScopeWarning)
	}
	if !agcli.ShouldSkipCreditsProbe(pl, false) {
		t.Fatal("expected ShouldSkipCreditsProbe=true once ScopeWarning is cached")
	}
}
