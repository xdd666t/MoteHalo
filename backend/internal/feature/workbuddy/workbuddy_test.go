package workbuddy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/runtime"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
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
