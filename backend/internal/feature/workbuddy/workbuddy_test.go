package workbuddy

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestWorkBuddyEncryptedSwitchAndCreditsAndScanner(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	var keyBytes [32]byte
	for i := range keyBytes {
		keyBytes[i] = byte(i + 1)
	}
	plug.WBKeyOverride = newWBOfficialKey(keyBytes)

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	// Seed an existing 5.6+ encrypted workbuddy-desktop.info on disk
	authFile := plug.authFilePath()
	_ = os.MkdirAll(filepath.Dir(authFile), 0o700)
	encExisting, err := encodeWBSessionWithKey(map[string]any{
		"account": map[string]any{"uid": "old", "nickname": "OldUser"},
		"auth":    map[string]any{"accessToken": "old-tok", "refreshToken": "old-ref"},
	}, plug.WBKeyOverride)
	if err != nil {
		t.Fatalf("encode existing: %v", err)
	}
	rawExist, _ := json.Marshal(encExisting)
	_ = os.WriteFile(authFile, rawExist, 0o600)

	ctx := context.Background()
	cmd := plug.buildUpsertCmd(wbUpsertInput{
		Email: "dev@tencent.com", UID: "u100", Nickname: "Dev",
		AccessToken: "new-access-token", RefreshToken: "new-refresh-token",
	})
	acc, _, err := rt.Repo.UpsertAccount(ctx, cmd)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	res, err := rt.SwitchAccount(ctx, PlatformID, acc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err == nil && !res.CredentialsVerified {
		t.Fatal("missing credential verification")
	}
	if err != nil || res.AccountID != acc.ID {
		t.Fatalf("SwitchAccount failed: res=%+v err=%v", res, err)
	}
	// Verify written file stays field-level encrypted and decodes back to new-access-token
	writtenRaw, _ := os.ReadFile(authFile)
	var writtenDoc map[string]any
	_ = json.Unmarshal(writtenRaw, &writtenDoc)
	if !containsWBEncryptedWrapper(writtenDoc) {
		t.Fatalf("expected encrypted wrapper preserved on writeback")
	}
	if err := decodeWBSessionWithKey(writtenDoc, plug.WBKeyOverride); err != nil {
		t.Fatalf("decode written session: %v", err)
	}
	if authObj, _ := writtenDoc["auth"].(map[string]any); hostenv.FirstString(authObj, "accessToken") != "new-access-token" {
		t.Fatalf("expected new-access-token, got %+v", authObj)
	}

	// Verify Credits + 24h expiry calculation
	nowMs := time.Now().UnixMilli()
	q := buildWorkBuddyQuota(map[string]any{
		"data": map[string]any{
			"resources": []any{
				map[string]any{"ResourceId": "r1", "PackageCode": wbPkgProMon, "CycleCapacitySizePrecise": "1000", "CycleCapacityRemainPrecise": "600", "Status": 0},
				map[string]any{"ResourceId": "r2", "PackageCode": wbPkgActivity, "CycleCapacitySizePrecise": "100", "CycleCapacityRemainPrecise": "40", "DeductionEndTime": float64(nowMs + 12*3600*1000), "Status": 0},
			},
		},
	}, nil, nil, nil, nowMs)
	if q.PlanBadge != "PRO" || q.TotalLeft != 640 || q.Expiring24h != 40 {
		t.Fatalf("unexpected quota: %+v", q)
	}

	// Verify JSONL + 429 usage scanner
	projDir := filepath.Join(dir, ".workbuddy", "projects", "demo")
	_ = os.MkdirAll(projDir, 0o700)
	_ = os.WriteFile(filepath.Join(projDir, "s1.jsonl"), []byte(`{"timestamp":"2026-12-06T10:00:00Z","message":{"id":"m1","model":"claude-sonnet-4-6","usage":{"input_tokens":1200,"cache_read_input_tokens":800,"output_tokens":300}}}`+"\n"), 0o600)
	scanRes, err := plug.ScanOrFetchEvents(ctx, spi.UsageScanReq{ForceReparseAll: true})
	if err != nil || len(scanRes.Events) != 1 || scanRes.Events[0].InputTokens != 1200 {
		t.Fatalf("unexpected scanRes: %+v err=%v", scanRes, err)
	}

	// Verify ProjectAccount sets ExpiringSoon when Expiring24h > 0 & NormalizeTierKey handles Chinese tiers
	expAcc := spi.StoredAccount{
		ID: "wb_exp", Platform: PlatformID, Identity: "exp@tencent.com",
		Quota: hostenv.MustMarshalJSON(Quota{PlanLabel: "旗舰版", HasTotalLeft: true, TotalLeft: 640, Expiring24h: 40}),
	}
	proj := plug.ProjectAccount(expAcc, nowMs)
	if !proj.ExpiringSoon || proj.TierKey != "ULTRA" {
		t.Fatalf("expected ExpiringSoon=true and TierKey=ULTRA for 旗舰版, got %+v", proj)
	}
	if spi.NormalizeTierKey("专业版") != "PRO" || spi.NormalizeTierKey("企业版") != "ENTERPRISE" || spi.NormalizeTierKey("免费版") != "FREE" {
		t.Fatalf("Chinese tier normalization mismatch")
	}

	// Verify SanitizeExportAccount strips redundant quotaRaw while preserving auth credentials.
	san := plug.SanitizeExportAccount(spi.PortableAccount{
		Credentials: json.RawMessage(`{"accessToken":"at","refreshToken":"rt","authRaw":"{}","profileRaw":"{}","quotaRaw":"{\"huge\":true}"}`),
	}, "encrypted")
	var got map[string]any
	if err := json.Unmarshal(san.Credentials, &got); err != nil {
		t.Fatalf("unmarshal sanitized creds: %v", err)
	}
	if _, leaked := got["quotaRaw"]; leaked {
		t.Fatalf("expected quotaRaw stripped on encrypted export")
	}
	if got["accessToken"] != "at" || got["authRaw"] != "{}" || got["profileRaw"] != "{}" {
		t.Fatalf("expected essential creds preserved, got %+v", got)
	}
}

func TestWorkBuddyInternationalPartitionIsolationAndSwitch(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	var keyBytes [32]byte
	for i := range keyBytes {
		keyBytes[i] = byte(0xA0 + i)
	}
	plug.WBKeyOverride = newWBOfficialKey(keyBytes)

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	cnCmd := plug.buildUpsertCmd(wbUpsertInput{
		Email: "cn@tencent.com", UID: "same_uid", Nickname: "CNUser", AccessToken: "cn-tok",
	})
	glCmd := plug.buildUpsertCmd(wbUpsertInput{
		Partition: PartitionGlobal, Email: "intl@workbuddy.ai", UID: "same_uid", Nickname: "IntlUser",
		AccessToken: "intl-tok", Domain: wbAIDomain,
	})
	cnAcc, _, err := rt.Repo.UpsertAccount(ctx, cnCmd)
	if err != nil {
		t.Fatalf("upsert CN: %v", err)
	}
	glAcc, _, err := rt.Repo.UpsertAccount(ctx, glCmd)
	if err != nil {
		t.Fatalf("upsert Global: %v", err)
	}
	if cnAcc.ID == glAcc.ID {
		t.Fatalf("expected distinct account IDs across CN & workbuddy_ai partitions")
	}
	cnProj := plug.ProjectAccount(cnAcc, time.Now().UnixMilli())
	glProj := plug.ProjectAccount(glAcc, time.Now().UnixMilli())
	if cnProj.PartitionKey != PartitionCN || !cnProj.CanCheckin {
		t.Fatalf("unexpected CN projection: %+v", cnProj)
	}
	if glProj.PartitionKey != PartitionGlobal || glProj.CanCheckin {
		t.Fatalf("unexpected Global projection: %+v", glProj)
	}

	// International account switch writes to workbuddy-desktop-ai.info without touching workbuddy-desktop.info.
	res, err := rt.SwitchAccount(ctx, PlatformID, glAcc.ID, spi.SwitchOptions{AutoIdleWriteOnly: true})
	if err == nil && !res.CredentialsVerified {
		t.Fatal("missing credential verification")
	}
	if err != nil || filepath.Base(res.WrittenTarget) != wbAIAuthFile {
		t.Fatalf("SwitchAccount Global failed: res=%+v err=%v", res, err)
	}
	if hostenv.FileExistsRegular(plug.authFilePathFor(PartitionCN)) {
		t.Fatalf("Global switch must not write CN auth file")
	}
	imported, err := plug.ImportLocal(ctx, PartitionGlobal)
	if err != nil || len(imported) != 1 || imported[0].PartitionKey != PartitionGlobal {
		t.Fatalf("ImportLocal Global failed: err=%v imported=%+v", err, imported)
	}

	// Global checkin must be rejected.
	if _, err = plug.PerformCheckin(ctx, glAcc); err == nil {
		t.Fatalf("expected Global PerformCheckin to fail")
	}

	// Cockpit import alias workbuddy_ai claims Global partition.
	claimed, ok, err := plug.ClaimImportItem(map[string]any{
		"id": "workbuddy_ai_abc", "email": "ai@workbuddy.ai", "access_token": "tok_ai", "domain": wbAIDomain,
	}, "workbuddy_ai")
	if err != nil || !ok || claimed.PartitionKey != PartitionGlobal {
		t.Fatalf("ClaimImportItem workbuddy_ai failed: ok=%v err=%v claimed=%+v", ok, err, claimed)
	}
}

func TestWorkBuddySwitchAndLegacyTimelineMigrationAttribution(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	usageDir := filepath.Join(dir, "ai_usage")
	if err := os.MkdirAll(usageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Reproduce legacy split timelines: stale "workbuddy" ends at 小扑街 while "cn" has newer 路人.
	nowMs := time.Now().UnixMilli()
	tOld := nowMs - 600_000
	tMid := nowMs - 300_000
	tSwitch := nowMs - 60_000
	legacyJSON := fmt.Sprintf(`{
  "version": 1,
  "scopes": {
    "workbuddy": [
      {"accountKey": "路人", "sinceMs": %d},
      {"accountKey": "小扑街", "sinceMs": %d}
    ],
    "cn": [
      {"accountKey": "路人", "sinceMs": %d},
      {"accountKey": "小扑街", "sinceMs": %d},
      {"accountKey": "路人", "sinceMs": %d}
    ]
  }
}`, tOld, tMid, tOld+10_000, tMid, tSwitch)
	if err := os.WriteFile(filepath.Join(usageDir, "ai_usage_timelines_v1.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	plug1 := New()
	var keyBytes [32]byte
	for i := range keyBytes {
		keyBytes[i] = byte(0x50 + i)
	}
	plug1.WBKeyOverride = newWBOfficialKey(keyBytes)

	ps, err := persistence.OpenStore(filepath.Join(dir, "motehalo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer ps.Close()

	// Step 1: seed accounts into SQLite first, then restart Runtime to trigger bootstrap migration.
	rtSeed, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, ps, vault, nil, nil, plug1)
	if err != nil {
		t.Fatalf("seed runtime: %v", err)
	}
	cnA, _, err := rtSeed.Repo.UpsertAccount(ctx, plug1.buildUpsertCmd(wbUpsertInput{
		Partition: PartitionCN, Email: "路人", UID: "uid_luren", Nickname: "路人", AccessToken: "tok_luren",
	}))
	if err != nil {
		t.Fatalf("upsert 路人: %v", err)
	}
	cnB, _, err := rtSeed.Repo.UpsertAccount(ctx, plug1.buildUpsertCmd(wbUpsertInput{
		Partition: PartitionCN, Email: "小扑街", UID: "uid_xpj", Nickname: "小扑街", AccessToken: "tok_xpj",
	}))
	if err != nil {
		t.Fatalf("upsert 小扑街: %v", err)
	}
	_, _, err = rtSeed.Repo.UpsertAccount(ctx, plug1.buildUpsertCmd(wbUpsertInput{
		Partition: PartitionGlobal, Email: "intl@workbuddy.ai", UID: "uid_intl", Nickname: "Intl", AccessToken: "tok_intl", Domain: wbAIDomain,
	}))
	if err != nil {
		t.Fatalf("upsert Global: %v", err)
	}
	rtSeed.Close()

	// Step 2: reopen Runtime so bootstrapUsageTimelineForPlugin migrates legacy scopes into workbuddy:cn.
	plug := New()
	plug.WBKeyOverride = newWBOfficialKey(keyBytes)
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, ps, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	// Write a CN event after tSwitch and a Global event at the same time.
	cnProj := filepath.Join(dir, ".workbuddy", "projects", "demo-cn")
	glProj := filepath.Join(dir, ".workbuddy-ai", "projects", "demo-gl")
	_ = os.MkdirAll(cnProj, 0o700)
	_ = os.MkdirAll(glProj, 0o700)
	evAfterSwitchTs := tSwitch + 15_000
	cnLine := fmt.Sprintf(`{"timestamp":%d,"type":"message","sessionId":"cn-s1","providerData":{"messageId":"m-cn-1","model":"deepseek-v4.1-flash"},"message":{"usage":{"input_tokens":500,"output_tokens":100,"total_tokens":600,"cache_read_input_tokens":200}}}`, evAfterSwitchTs)
	glLine := fmt.Sprintf(`{"timestamp":%d,"type":"message","sessionId":"gl-s1","providerData":{"messageId":"m-gl-1","model":"deepseek-v4.1-flash"},"message":{"usage":{"input_tokens":400,"output_tokens":80,"total_tokens":480,"cache_read_input_tokens":100}}}`, evAfterSwitchTs)
	_ = os.WriteFile(filepath.Join(cnProj, "cn-s1.jsonl"), []byte(cnLine+"\n"), 0o600)
	_ = os.WriteFile(filepath.Join(glProj, "gl-s1.jsonl"), []byte(glLine+"\n"), 0o600)

	scanRes, err := plug.ScanOrFetchEvents(ctx, spi.UsageScanReq{BypassThrottle: true})
	if err != nil || len(scanRes.Events) != 2 {
		t.Fatalf("expected 2 events across CN+Global, err=%v events=%+v", err, scanRes.Events)
	}
	gotByConv := make(map[string]string, 2)
	for _, ev := range scanRes.Events {
		gotByConv[ev.ConversationID] = ev.AccountEmail
	}
	if gotByConv["cn-s1"] != "路人" {
		t.Fatalf("expected CN event after switch attributed to 路人 (not stale 小扑街), got %q", gotByConv["cn-s1"])
	}
	if gotByConv["gl-s1"] != "intl@workbuddy.ai" {
		t.Fatalf("expected Global single-account event attributed to intl@workbuddy.ai, got %q", gotByConv["gl-s1"])
	}

	// Step 3: switch CN account from 路人 -> 小扑街 and verify new CN event attributes to 小扑街 immediately.
	if _, err := rt.SwitchAccount(ctx, PlatformID, cnB.ID, spi.SwitchOptions{AutoIdleWriteOnly: true}); err != nil {
		t.Fatalf("switch to 小扑街: %v", err)
	}
	afterSwitchB := time.Now().UnixMilli() + 2000
	cnLine2 := fmt.Sprintf(`{"timestamp":%d,"type":"message","sessionId":"cn-s2","providerData":{"messageId":"m-cn-2","model":"deepseek-v4.1-flash"},"message":{"usage":{"input_tokens":300,"output_tokens":50,"total_tokens":350}}}`, afterSwitchB)
	_ = os.WriteFile(filepath.Join(cnProj, "cn-s2.jsonl"), []byte(cnLine2+"\n"), 0o600)

	// Verify Usage.GetEvents reflects the newly switched account (cache invalidated on switch).
	_ = cnA
	page, err := rt.Usage.GetEvents(ctx, spi.UsageEventsQuery{Platform: PlatformID, ForceScan: true})
	if err != nil {
		t.Fatalf("Usage.GetEvents: %v", err)
	}
	gotAfterB := ""
	for _, ev := range page.Items {
		if ev.ConversationID == "cn-s2" {
			gotAfterB = ev.AccountEmail
		}
	}
	if gotAfterB != "小扑街" {
		t.Fatalf("expected event after switching to 小扑街 attributed to 小扑街, got %q", gotAfterB)
	}
}
