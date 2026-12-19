package codebuddy

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func TestCodeBuddySessionTransferEndToEnd(t *testing.T) {
	root := t.TempDir()
	extDir := filepath.Join(root, "CodeBuddyExtension", "Data")
	userDir := filepath.Join(root, "CodeBuddyCN")
	catalogDB := filepath.Join(root, ".codebuddy", "codebuddy.db")
	backupDir := filepath.Join(root, "backups")
	_ = os.MkdirAll(userDir, 0o700)
	_ = os.MkdirAll(filepath.Dir(catalogDB), 0o700)

	// 1. Extension history
	srcWS := filepath.Join(extDir, "u1", "CodeBuddy CN", "u1", "history", "wsA")
	_ = os.MkdirAll(filepath.Join(srcWS, "c1"), 0o700)
	_ = os.WriteFile(filepath.Join(srcWS, "c1", "body.json"), []byte(`{}`), 0o600)
	_ = os.WriteFile(filepath.Join(srcWS, "index.json"), []byte(`{"conversations":[{"id":"c1","lastMessageAt":5000}]}`), 0o600)

	// 2. codebuddy-sessions.vscdb
	vscDB := filepath.Join(userDir, "codebuddy-sessions.vscdb")
	db1, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(vscDB))
	_, _ = db1.Exec(`CREATE TABLE ItemTable (key TEXT PRIMARY KEY, value TEXT); INSERT INTO ItemTable VALUES ('session:c1', '{"id":"c1","userId":"u1"}');`)
	_ = db1.Close()

	// 3. 5.0+ codebuddy.db catalog
	db2, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(catalogDB))
	_, _ = db2.Exec(`CREATE TABLE conversations (id TEXT PRIMARY KEY, user_id TEXT, revision INTEGER, deleted_at INTEGER); INSERT INTO conversations VALUES ('c1', 'u1', 1, NULL);`)
	_ = db2.Close()

	rep, err := TransferLocalSessions(extDir, userDir, catalogDB, "u1", "u2", backupDir)
	if err != nil {
		t.Fatalf("TransferLocalSessions failed: %v", err)
	}
	if rep.AddedConversations != 1 || rep.UpdatedSessionRows != 1 || rep.UpdatedCatalogRows != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	dbCheck, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(catalogDB))
	defer dbCheck.Close()
	var uid string
	var rev int
	_ = dbCheck.QueryRow("SELECT user_id, revision FROM conversations WHERE id='c1'").Scan(&uid, &rev)
	if uid != "u2" || rev != 2 {
		t.Fatalf("unexpected catalog row: uid=%q rev=%d", uid, rev)
	}
}

func TestCodeBuddyTerminalFollowProfileAndPointer(t *testing.T) {
	dir := t.TempDir()
	if err := PublishTerminalPointer(dir, PartitionCN, "acc_123", `C:\MoteHalo\motehalo.exe`); err != nil {
		t.Fatalf("PublishTerminalPointer failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, terminalPointerFileName))
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(string(raw))
	if strings.Contains(low, "token") || strings.Contains(low, "email") {
		t.Fatalf("pointer must stay secret-free: %s", string(raw))
	}
	if err := PublishTerminalPointer(dir, PartitionCN, "../evil", "x"); err == nil {
		t.Fatal("expected traversal accountId to be rejected")
	}

	// UTF-16 LE BOM roundtrip + idempotent install/uninstall
	prof := filepath.Join(dir, "profile.ps1")
	orig := "# 用户备注\r\nfunction prompt { 'PS>' }\r\n"
	if err := writeProfilePreserving(prof, orig, encUTF16LE); err != nil {
		t.Fatal(err)
	}
	text, enc, err := readProfilePreserving(prof)
	if err != nil || enc != encUTF16LE || text != orig {
		t.Fatalf("UTF-16 roundtrip failed: enc=%v err=%v", enc, err)
	}
	block := buildTerminalProfileBlock(filepath.Join(dir, terminalPointerFileName), "windows")
	if strings.Contains(block, "MOTEHALO_CODEBUDDY_") {
		t.Fatalf("profile block should not export inert MOTEHALO_CODEBUDDY_* env vars: %s", block)
	}
	updated, ok := applyManagedProfileBlock(text, block)
	if !ok || strings.Count(updated, profileBlockStart) != 1 {
		t.Fatalf("applyManagedProfileBlock failed")
	}
	reapplied, ok := applyManagedProfileBlock(updated, block)
	if !ok || strings.Count(reapplied, profileBlockStart) != 1 {
		t.Fatalf("idempotent reapply failed")
	}
	cleaned, ok := removeManagedProfileBlock(reapplied)
	if !ok || strings.TrimSpace(cleaned) != strings.TrimSpace(orig) {
		t.Fatalf("removeManagedProfileBlock mismatch: got %q", cleaned)
	}
	// Fail-closed on unterminated marker
	if _, ok := removeManagedProfileBlock("keep\n" + profileBlockStart + "\npartial"); ok {
		t.Fatal("expected fail-closed on unterminated marker")
	}

	// ClearTerminalPointerIfMatching preserves non-matching pointer and clears matching pointer
	_ = PublishTerminalPointer(dir, PartitionCN, "acc_keep", `C:\MoteHalo\motehalo.exe`)
	if err := ClearTerminalPointerIfMatching(dir, PartitionCN, "acc_other"); err != nil {
		t.Fatalf("ClearTerminalPointerIfMatching mismatch failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, terminalPointerFileName)); err != nil {
		t.Fatalf("non-matching clear should preserve pointer: %v", err)
	}
	if err := ClearTerminalPointerIfMatching(dir, PartitionCN, "acc_keep"); err != nil {
		t.Fatalf("ClearTerminalPointerIfMatching match failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, terminalPointerFileName)); !os.IsNotExist(err) {
		t.Fatalf("matching clear should remove pointer file")
	}
}

func TestCodeBuddyV59EdgeCasesAndRefreshSyncsFollowedCLI(t *testing.T) {
	mode := "dedupe"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/plugin/auth/token/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"accessToken": "at_refreshed_cli", "refreshToken": "rt_new", "expiresIn": 3600},
			})
		case "/billing/meter/get-user-resource-summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		case "/billing/meter/get-user-resource-paid-packages":
			switch mode {
			case "incomplete":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"TotalCount": 5, "Accounts": []any{}}})
			case "page_limit":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"TotalCount": 999999, "Accounts": []any{}}})
			case "invalid_accounts":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"Accounts": 42}})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
					"TotalCount": 1,
					"Accounts": []any{
						map[string]any{"ResourceId": float64(556677), "PackageCode": "TCACA_code_002", "CycleCapacitySize": 1000, "CycleCapacityUsed": 200, "CycleCapacityRemain": 800},
					},
				}})
			}
		case "/billing/meter/get-user-resource-free-packages":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
				"TotalCount": 1,
				"Accounts": []any{
					map[string]any{"ResourceId": "556677", "PackageCode": "TCACA_code_002", "CycleCapacitySize": 1000, "CycleCapacityUsed": 200, "CycleCapacityRemain": 800},
				},
			}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL, srv.URL)
	ctx := context.Background()

	// 1. Numeric ResourceId 556677 dedupes with string "556677" (total=1000, NOT 2000)
	q, fb, err := plug.fetchQuotaV59(ctx, Payload{Partition: PartitionCN}, "at_ok")
	if err != nil || fb || q.TotalCredits != 1000 || q.RemainingCredits != 800 {
		t.Fatalf("numeric ResourceId dedupe failed: q=%+v fb=%v err=%v", q, fb, err)
	}

	// 2. Incomplete, PageLimit, AccountsInvalid errors
	mode = "incomplete"
	if _, _, err := plug.fetchQuotaV59(ctx, Payload{Partition: PartitionCN}, "at_ok"); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_INCOMPLETE") {
		t.Fatalf("expected BUDDY_RESOURCE_INCOMPLETE, got %v", err)
	}
	mode = "page_limit"
	if _, _, err := plug.fetchQuotaV59(ctx, Payload{Partition: PartitionCN}, "at_ok"); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_PAGE_LIMIT") {
		t.Fatalf("expected BUDDY_RESOURCE_PAGE_LIMIT, got %v", err)
	}
	mode = "invalid_accounts"
	if _, _, err := plug.fetchQuotaV59(ctx, Payload{Partition: PartitionCN}, "at_ok"); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_ACCOUNTS_INVALID") {
		t.Fatalf("expected BUDDY_RESOURCE_ACCOUNTS_INVALID, got %v", err)
	}

	// 3. RefreshAccount re-syncs CLI .info file when refreshed token belongs to followed pointer
	mode = "dedupe"
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "cb_follow_1", Platform: PlatformID, PartitionKey: PartitionCN, Identity: "follow@tencent.com",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "at_old", RefreshToken: "rt_old"}),
		Payload:           hostenv.MustMarshalJSON(Payload{Partition: PartitionCN, UID: "u_f1", Email: "follow@tencent.com", ExpiresAt: 1}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := PublishTerminalPointer(plug.svc.Host.Paths().DataDir, PartitionCN, acc.ID, "motehalo.exe"); err != nil {
		t.Fatal(err)
	}
	if _, err := plug.RefreshAccount(ctx, acc, true); err != nil {
		t.Fatalf("RefreshAccount failed: %v", err)
	}
	cliRaw, err := os.ReadFile(plug.cliAuthFilePath())
	if err != nil || !strings.Contains(string(cliRaw), "at_refreshed_cli") {
		t.Fatalf("expected refreshed token synced to CLI auth file, got %q err=%v", string(cliRaw), err)
	}
}

func TestWxIDEParsers(t *testing.T) {
	if got := extractWxLoginUUID(`<img src="/connect/qrcode/021abc_XYZ-99?uuid=021abc_XYZ-99">`); got != "021abc_XYZ-99" {
		t.Fatalf("unexpected uuid: %q", got)
	}
	code, wxc := parseWxLoginPoll("window.wx_errcode=405;window.wx_code='code_xyz';")
	if code != 405 || wxc != "code_xyz" {
		t.Fatalf("unexpected poll parse: %d %q", code, wxc)
	}
	appID, err := resolveWxAppID(map[string]any{"appid": ""}, map[string]any{"appinfo_list": []any{map[string]any{"appid": "wx_member_1"}}})
	if err != nil || appID != "wx_member_1" {
		t.Fatalf("unexpected appid resolution: %q %v", appID, err)
	}
	tc, err := extractWxTmpCode(map[string]any{"base_resp": map[string]any{"ret": float64(0)}, "tmpcode": "tc-9"})
	if err != nil || tc != "tc-9" {
		t.Fatalf("unexpected tmpcode: %q %v", tc, err)
	}
	if _, err := extractWxExchangeData(map[string]any{"code": float64(12101)}); err == nil {
		t.Fatal("expected error for non-zero exchange code")
	}
}
