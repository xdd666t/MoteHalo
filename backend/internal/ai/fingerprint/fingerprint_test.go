package fingerprint

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
)

func TestApplyVSCodeFingerprintProxyEnvAndReadBack(t *testing.T) {
	dir := t.TempDir()
	globalDir := filepath.Join(dir, "User", "globalStorage")
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		t.Fatalf("mkdir globalStorage: %v", err)
	}
	// Pre-populate storage.json with user key that must survive lossless merge
	storagePath := filepath.Join(globalDir, "storage.json")
	if err := os.WriteFile(storagePath, []byte(`{"user.customTheme":"nord","telemetry.machineId":"old"}`), 0o600); err != nil {
		t.Fatalf("write initial storage.json: %v", err)
	}
	// Pre-create state.vscdb so syncStateDBServiceMachineID runs
	dbPath := filepath.Join(globalDir, "state.vscdb")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		t.Fatalf("create ItemTable: %v", err)
	}
	_ = db.Close()

	fp := spi.DeviceFingerprintProfile{
		MachineID:        "mach-hex-01",
		MacMachineID:     "mac-hex-02",
		DevDeviceID:      "11111111-2222-4333-8444-555555555555",
		SqmID:            "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		ServiceMachineID: "svc-id-99",
		CLIMachineID:     "cli-machine-id-1234567890",
	}
	if err := ApplyVSCodeFingerprint(dir, fp, true); err != nil {
		t.Fatalf("ApplyVSCodeFingerprint: %v", err)
	}

	// Verify lossless merge in storage.json
	rawStorage, err := os.ReadFile(storagePath)
	if err != nil {
		t.Fatalf("read storage.json: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawStorage, &doc); err != nil {
		t.Fatalf("unmarshal storage.json: %v", err)
	}
	if doc["user.customTheme"] != "nord" {
		t.Fatalf("lost existing key in storage.json: %+v", doc)
	}
	if doc["telemetry.machineId"] != "mach-hex-01" || doc["telemetry.sqmId"] != "{AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE}" {
		t.Fatalf("fingerprint fields not applied properly: %+v", doc)
	}

	// Verify machineid file
	midRaw, err := os.ReadFile(filepath.Join(dir, "machineid"))
	if err != nil || string(midRaw) != fp.DevDeviceID {
		t.Fatalf("machineid mismatch: got %q err=%v", string(midRaw), err)
	}

	// Verify SQLite ItemTable storage.serviceMachineId
	db2, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	var gotSvcID string
	if err := db2.QueryRow(`SELECT value FROM ItemTable WHERE key = 'storage.serviceMachineId'`).Scan(&gotSvcID); err != nil {
		t.Fatalf("query serviceMachineId: %v", err)
	}
	_ = db2.Close()
	if gotSvcID != "svc-id-99" {
		t.Fatalf("expected serviceMachineId=svc-id-99, got %q", gotSvcID)
	}

	// Verify disableTelemetry patched User/settings.json
	setRaw, err := os.ReadFile(filepath.Join(dir, "User", "settings.json"))
	if err != nil || !strings.Contains(string(setRaw), `"telemetry.telemetryLevel": "off"`) {
		t.Fatalf("expected telemetry off in settings.json, got %q err=%v", string(setRaw), err)
	}

	// Verify ReadFingerprintFromUserDataDir reads back everything
	readFP, ok := ReadFingerprintFromUserDataDir(dir)
	if !ok || readFP.MachineID != "mach-hex-01" || readFP.ServiceMachineID != "svc-id-99" || readFP.DevDeviceID != fp.DevDeviceID {
		t.Fatalf("ReadFingerprintFromUserDataDir mismatch: ok=%v fp=%+v", ok, readFP)
	}

	// Verify ApplyVSCodeProxySettings transitions: custom -> direct -> inherit
	if err := ApplyVSCodeProxySettings(dir, "http://127.0.0.1:9999", spi.ProxyModeCustom); err != nil {
		t.Fatalf("ApplyVSCodeProxySettings custom: %v", err)
	}
	setRaw, _ = os.ReadFile(filepath.Join(dir, "User", "settings.json"))
	if !strings.Contains(string(setRaw), `"http.proxy": "http://127.0.0.1:9999"`) || !strings.Contains(string(setRaw), `"http.proxySupport": "override"`) {
		t.Fatalf("custom proxy not written: %s", string(setRaw))
	}
	if err := ApplyVSCodeProxySettings(dir, "", spi.ProxyModeDirect); err != nil {
		t.Fatalf("ApplyVSCodeProxySettings direct: %v", err)
	}
	setRaw, _ = os.ReadFile(filepath.Join(dir, "User", "settings.json"))
	if strings.Contains(string(setRaw), `"http.proxy":`) || !strings.Contains(string(setRaw), `"http.proxySupport": "off"`) {
		t.Fatalf("direct proxy settings unexpected: %s", string(setRaw))
	}
	if err := ApplyVSCodeProxySettings(dir, "", spi.ProxyModeInherit); err != nil {
		t.Fatalf("ApplyVSCodeProxySettings inherit: %v", err)
	}
	setRaw, _ = os.ReadFile(filepath.Join(dir, "User", "settings.json"))
	if strings.Contains(string(setRaw), `"http.proxySupport"`) {
		t.Fatalf("inherit should delete http.proxySupport: %s", string(setRaw))
	}

	// Verify ApplyInstanceEnvProxyFile preserves custom user keys and cleans up on inherit
	envPath := filepath.Join(dir, ".env")
	_ = os.WriteFile(envPath, []byte("MY_CUSTOM_VAR=keep_me\nHTTP_PROXY=http://old:1\n"), 0o600)
	if err := ApplyInstanceEnvProxyFile(dir, "http://127.0.0.1:18080", "localhost,internal", spi.ProxyModeCustom); err != nil {
		t.Fatalf("ApplyInstanceEnvProxyFile custom: %v", err)
	}
	envRaw, _ := os.ReadFile(envPath)
	envStr := string(envRaw)
	if !strings.Contains(envStr, "MY_CUSTOM_VAR=keep_me") || !strings.Contains(envStr, "HTTPS_PROXY=http://127.0.0.1:18080") || strings.Contains(envStr, "http://old:1") {
		t.Fatalf("unexpected .env content: %s", envStr)
	}
	if err := ApplyInstanceEnvProxyFile(dir, "", "", spi.ProxyModeInherit); err != nil {
		t.Fatalf("ApplyInstanceEnvProxyFile inherit: %v", err)
	}
	envRaw, _ = os.ReadFile(envPath)
	if strings.Contains(string(envRaw), "HTTPS_PROXY=") || !strings.Contains(string(envRaw), "MY_CUSTOM_VAR=keep_me") {
		t.Fatalf("inherit should remove proxy keys while preserving user keys: %s", string(envRaw))
	}

	// Verify ApplyCLIMachineID
	cliDir := filepath.Join(dir, "cli")
	if err := ApplyCLIMachineID(cliDir, fp); err != nil {
		t.Fatalf("ApplyCLIMachineID: %v", err)
	}
	cliMid, err := os.ReadFile(filepath.Join(cliDir, "machine_id"))
	if err != nil || string(cliMid) != fp.CLIMachineID {
		t.Fatalf("cli machine_id mismatch: %q err=%v", string(cliMid), err)
	}
}

func TestFingerprintServiceCRUDCaptureBindingResolveAndSafeSync(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	hostRoot := t.TempDir()
	// Seed fake host VS Code directory with fingerprint + sensitive settings
	_ = ApplyVSCodeFingerprint(hostRoot, spi.DeviceFingerprintProfile{
		MachineID:   "host-mach-id-1234",
		DevDeviceID: "dddddddd-1111-4222-8333-444444444444",
		SqmID:       "{EEEEEEEE-1111-4222-8333-444444444444}",
	}, false)
	_ = os.WriteFile(filepath.Join(hostRoot, "User", "settings.json"), []byte(`{
		"editor.fontSize": 15,
		"http.proxy": "http://secret:pwd@1.1.1.1:8080",
		"telemetry.telemetryLevel": "all",
		"demo.apiKey": "sk-secret",
		"auth.access_token": "tok-secret"
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(hostRoot, "User", "keybindings.json"), []byte(`[{"key":"ctrl+k"}]`), 0o600)

	svc := NewService(repo, func(platformID string) []string {
		if platformID == "alpha" {
			return []string{hostRoot}
		}
		return nil
	})

	// Upsert validation: empty name fails
	if _, err := svc.UpsertProfile(ctx, spi.FingerprintProfileInput{Name: "   "}); err == nil {
		t.Fatalf("expected error on empty profile name")
	}

	genFP, err := svc.GenerateProfile(ctx, "Work Profile", "alpha")
	if err != nil || genFP.ID == "" || !strings.HasPrefix(genFP.SqmID, "{") {
		t.Fatalf("GenerateProfile failed: %+v err=%v", genFP, err)
	}
	// Update existing profile
	updated, err := svc.UpsertProfile(ctx, spi.FingerprintProfileInput{
		ID:    genFP.ID,
		Name:  "Work Profile V2",
		Notes: "updated",
	})
	if err != nil || updated.Name != "Work Profile V2" || updated.MachineID != genFP.MachineID {
		t.Fatalf("UpsertProfile update failed: %+v err=%v", updated, err)
	}

	// Capture host fingerprint
	captured, err := svc.CaptureHostFingerprint(ctx, "alpha", "")
	if err != nil || captured.MachineID != "host-mach-id-1234" || captured.Source != "captured_host" {
		t.Fatalf("CaptureHostFingerprint failed: %+v err=%v", captured, err)
	}
	if _, err := svc.CaptureHostFingerprint(ctx, "missing_plat", ""); err == nil {
		t.Fatalf("expected error capturing from nonexistent platform")
	}

	// Account binding validation & ResolveEffective precedence
	if err := svc.SetAccountBinding(ctx, "alpha", "acc1", "fp_nonexistent"); err == nil {
		t.Fatalf("expected error binding unknown fingerprint ID")
	}
	if err := svc.SetAccountBinding(ctx, "alpha", "acc1", captured.ID); err != nil {
		t.Fatalf("SetAccountBinding failed: %v", err)
	}

	// Precedence 1: system_default -> nil
	if fp, _ := svc.ResolveEffective(ctx, spi.ManagedInstance{Platform: "alpha", BindAccountID: "acc1", FingerprintMode: spi.FingerprintModeSystemDefault}); fp != nil {
		t.Fatalf("system_default should resolve nil, got %+v", fp)
	}
	// Precedence 2: bound_profile overrides account binding
	if fp, label := svc.ResolveEffective(ctx, spi.ManagedInstance{
		Platform: "alpha", BindAccountID: "acc1",
		FingerprintMode: spi.FingerprintModeBoundProfile, FingerprintID: updated.ID,
	}); fp == nil || fp.ID != updated.ID || label != "Work Profile V2" {
		t.Fatalf("bound_profile precedence failed: fp=%+v label=%q", fp, label)
	}
	// Precedence 3: auto_isolated uses account binding when present
	if fp, label := svc.ResolveEffective(ctx, spi.ManagedInstance{
		Platform: "alpha", BindAccountID: "acc1",
		FingerprintMode: spi.FingerprintModeAutoIsolated,
	}); fp == nil || fp.ID != captured.ID || !strings.Contains(label, "账号绑定") {
		t.Fatalf("account binding precedence failed: fp=%+v label=%q", fp, label)
	}
	// Precedence 4: inline fingerprint fallback
	inline := NewGeneratedProfile("inline", "alpha")
	if fp, _ := svc.ResolveEffective(ctx, spi.ManagedInstance{
		Platform: "alpha", FingerprintMode: spi.FingerprintModeAutoIsolated, InlineFingerprint: &inline,
	}); fp == nil || fp.MachineID != inline.MachineID {
		t.Fatalf("inline fingerprint fallback failed: %+v", fp)
	}

	// DeleteProfile unbinds ManagedInstance referencing it
	inst := spi.ManagedInstance{
		ID: "inst_1", Platform: "alpha", Name: "Inst 1", ProfileDir: t.TempDir(),
		FingerprintMode: spi.FingerprintModeBoundProfile, FingerprintID: updated.ID,
	}
	if err := repo.SaveInstance(ctx, inst); err != nil {
		t.Fatalf("SaveInstance: %v", err)
	}
	if err := svc.DeleteProfile(ctx, updated.ID); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	insts, _ := repo.ListInstances(ctx, "alpha")
	if len(insts) != 1 || insts[0].FingerprintID != "" || insts[0].FingerprintMode != spi.FingerprintModeAutoIsolated {
		t.Fatalf("DeleteProfile should unbind instance, got %+v", insts)
	}

	// SyncSafeUserEditorAssets strips proxy/telemetry/token/apiKey keys while keeping safe settings & keybindings
	targetProfile := t.TempDir()
	svc.SyncSafeUserEditorAssets(false, "alpha", targetProfile)
	syncedRaw, err := os.ReadFile(filepath.Join(targetProfile, "User", "settings.json"))
	if err != nil {
		t.Fatalf("expected synced settings.json: %v", err)
	}
	syncedStr := string(syncedRaw)
	if !strings.Contains(syncedStr, `"editor.fontSize": 15`) {
		t.Fatalf("expected editor.fontSize preserved, got %s", syncedStr)
	}
	for _, forbidden := range []string{"http.proxy", "telemetry.", "apiKey", "access_token"} {
		if strings.Contains(syncedStr, forbidden) {
			t.Fatalf("SyncSafeUserEditorAssets leaked forbidden key %q: %s", forbidden, syncedStr)
		}
	}
	if _, err := os.Stat(filepath.Join(targetProfile, "User", "keybindings.json")); err != nil {
		t.Fatalf("expected keybindings.json copied: %v", err)
	}
}
