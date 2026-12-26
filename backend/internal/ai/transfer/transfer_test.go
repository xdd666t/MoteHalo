package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type mockTransferPlugin struct {
	id string
}

func (m *mockTransferPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: m.id, DisplayName: "Alpha", ShortName: "AL"}
}
func (m *mockTransferPlugin) Init(_ spi.RuntimeServices) {}
func (m *mockTransferPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	return spi.AccountProjection{ID: acc.ID, Platform: m.id, Title: acc.DisplayName, Subtitle: acc.Identity}
}
func (m *mockTransferPlugin) ProjectSummary(accs []spi.StoredAccount, _ string, _ int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: m.id, Total: len(accs)}
}
func (m *mockTransferPlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (m *mockTransferPlugin) SwitchAccount(_ context.Context, _ spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (m *mockTransferPlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (m *mockTransferPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (m *mockTransferPlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (m *mockTransferPlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (m *mockTransferPlugin) LaunchClient(_ context.Context, _ string) error { return nil }

type mockTransferHost struct {
	plugins             []spi.PlatformPlugin
	refreshedByPlatform map[string][]string
}

func (h *mockTransferHost) AllPlugins() []spi.PlatformPlugin { return h.plugins }
func (h *mockTransferHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	for _, p := range h.plugins {
		if p.Descriptor().ID == id {
			return p, true
		}
	}
	return nil, false
}
func (h *mockTransferHost) BuildOverview(_ context.Context) spi.OverviewSnapshot {
	return spi.OverviewSnapshot{}
}
func (h *mockTransferHost) TriggerRefreshAccounts(_ context.Context, accountsByPlatform map[string][]string) {
	h.refreshedByPlatform = make(map[string][]string, len(accountsByPlatform))
	for k, v := range accountsByPlatform {
		h.refreshedByPlatform[k] = append([]string(nil), v...)
	}
}
func (h *mockTransferHost) NotifyPlatformChanged(_ string) {}

func TestExportImportEncryptedV2RoundTrip(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	host := &mockTransferHost{plugins: []spi.PlatformPlugin{&mockTransferPlugin{id: "alpha"}}}
	svc := NewService(repo, env, host, context.Background(), nil)

	ctx := context.Background()
	sealed, err := env.SealSecret(`{"accessToken":"tok-secret-123"}`)
	if err != nil {
		t.Fatalf("seal secret: %v", err)
	}
	acc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform:          "alpha",
		Identity:          "user@example.com",
		DisplayName:       "User Alpha",
		CredentialsSealed: sealed,
		Payload:           json.RawMessage(`{"tier":"pro"}`),
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	outPath := filepath.Join(dir, "backup.motehalo.json")
	exp, err := svc.ExportData(ctx, spi.ExportRequest{
		Mode:       "encrypted",
		Passphrase: "password123",
		SavePath:   outPath,
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !exp.Encrypted || exp.AccountCount != 1 || exp.DecryptorPath == "" {
		t.Fatalf("unexpected export result: %+v", exp)
	}
	if _, err := os.Stat(exp.DecryptorPath); err != nil {
		t.Fatalf("decryptor html missing: %v", err)
	}

	// Clean DB and re-import from encrypted file
	if _, err := repo.DeleteAccountsToRecycle(ctx, "alpha", []string{acc.ID}, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	needPass, err := svc.PreviewImportBytes(ctx, "backup.motehalo.json", raw, "", "")
	if err != nil {
		t.Fatalf("preview without pass: %v", err)
	}
	if !needPass.Encrypted || !needPass.NeedsPassphrase {
		t.Fatalf("expected needs passphrase: %+v", needPass)
	}
	if needPass.Platforms == nil {
		t.Fatalf("expected non-nil empty Platforms slice when needsPassphrase=true")
	}
	if encoded, mErr := json.Marshal(needPass); mErr != nil || !strings.Contains(string(encoded), `"platforms":[]`) {
		t.Fatalf("expected serialized platforms:[] for needsPassphrase preview, got %s (err=%v)", string(encoded), mErr)
	}
	needPassPath, err := svc.PreviewImport(ctx, []string{outPath}, "", "", "")
	if err != nil {
		t.Fatalf("preview file path without pass: %v", err)
	}
	if !needPassPath.NeedsPassphrase || needPassPath.Platforms == nil {
		t.Fatalf("expected non-nil Platforms on file path encrypted preview: %+v", needPassPath)
	}
	prev, err := svc.PreviewImportBytes(ctx, "backup.motehalo.json", raw, "", "password123")
	if err != nil {
		t.Fatalf("preview with pass: %v", err)
	}
	if prev.TotalAccounts != 1 || prev.PreviewID == "" {
		t.Fatalf("expected 1 preview account, got %+v", prev)
	}
	// Seed an unrelated existing account so we can confirm RefreshAfter only targets the imported account.
	existingAcc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "alpha", Identity: "existing@alpha.dev", DisplayName: "Existing",
	})
	if err != nil {
		t.Fatalf("seed existing account: %v", err)
	}
	res, err := svc.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		ImportGroups: true,
		RefreshAfter: true,
	})
	if err != nil {
		t.Fatalf("commit import: %v", err)
	}
	if res.ImportedCount != 1 || !res.Encrypted || len(res.PlatformSummaries) != 1 ||
		res.PlatformSummaries[0].Platform != "alpha" || res.PlatformSummaries[0].NewCount != 1 {
		t.Fatalf("expected 1 imported encrypted summary, got %+v", res)
	}
	if got := host.refreshedByPlatform["alpha"]; len(got) != 1 || got[0] != acc.ID || got[0] == existingAcc.ID {
		t.Fatalf("expected post-import refresh to target only imported account %s, got %+v", acc.ID, host.refreshedByPlatform)
	}
	list, err := repo.ListAccounts(ctx, "alpha")
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 accounts (1 existing + 1 restored), got %d (%v)", len(list), err)
	}
	var restored spi.StoredAccount
	for _, item := range list {
		if item.ID == acc.ID {
			restored = item
			break
		}
	}
	var gotCreds map[string]string
	if err := json.Unmarshal([]byte(env.OpenSecret(restored.CredentialsSealed)), &gotCreds); err != nil || gotCreds["accessToken"] != "tok-secret-123" {
		t.Fatalf("restored credentials mismatch: %s (err=%v)", env.OpenSecret(restored.CredentialsSealed), err)
	}
}

type mockSanitizingPlugin struct {
	mockTransferPlugin
}

func (m *mockSanitizingPlugin) ClaimImportItem(_ map[string]any, _ string) (spi.UpsertAccountCmd, bool, error) {
	return spi.UpsertAccountCmd{}, false, nil
}
func (m *mockSanitizingPlugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "quotaRaw", "usageRaw")
	return acc
}

func TestExportCompactStripRawAndVaultGzipRoundTrip(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	plug := &mockSanitizingPlugin{mockTransferPlugin: mockTransferPlugin{id: "alpha"}}
	svc := NewService(repo, env, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, context.Background(), nil)
	svc.sealIters = 1000

	ctx := context.Background()
	bigBlob := strings.Repeat(`{"k":"redundant-raw-billing-data"},`, 200)
	rawCreds, _ := json.Marshal(map[string]any{
		"accessToken": "tok-keep-1",
		"quotaRaw":    bigBlob,
		"usageRaw":    map[string]any{"blob": bigBlob},
	})
	sealed, err := env.SealSecret(string(rawCreds))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	acc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "alpha", Identity: "slim@example.com", DisplayName: "Slim",
		CredentialsSealed: sealed,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 1. Encrypted export must be compact (no pretty-print newlines) and strip redundant raw keys.
	exp, err := svc.ExportData(ctx, spi.ExportRequest{Mode: "encrypted", Passphrase: "password123"})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.Contains(exp.Content, "\n") {
		t.Fatalf("expected compact encrypted envelope JSON without indentation newlines")
	}
	plain, isEnc, needP, err := TryOpenEncryptedEnvelope([]byte(exp.Content), "password123")
	if err != nil || !isEnc || needP {
		t.Fatalf("open envelope failed: isEnc=%v needP=%v err=%v", isEnc, needP, err)
	}
	if bytes.Contains(plain, []byte("\n")) {
		t.Fatalf("expected compact inner bundle JSON without indentation newlines")
	}
	if bytes.Contains(plain, []byte("quotaRaw")) || bytes.Contains(plain, []byte("usageRaw")) {
		t.Fatalf("expected redundant raw fields stripped from exported bundle")
	}
	if !bytes.Contains(plain, []byte("tok-keep-1")) {
		t.Fatalf("expected essential accessToken preserved")
	}
	if bytes.Contains(plain, []byte(`"priority":0`)) {
		t.Fatalf("expected zero priority omitted from PortableAccount")
	}

	// 2. Managed vault backup must gzip-compress and round-trip cleanly.
	entry, err := svc.CreateBackup(ctx, "manual", "vault", "")
	if err != nil {
		t.Fatalf("create vault backup: %v", err)
	}
	rawBackup, err := os.ReadFile(entry.FilePath)
	if err != nil {
		t.Fatalf("read vault backup: %v", err)
	}
	var wrap map[string]any
	if err := json.Unmarshal(rawBackup, &wrap); err != nil {
		t.Fatalf("unmarshal vault backup: %v", err)
	}
	if wrap["compression"] != "gzip" {
		t.Fatalf("expected gzip compression on vault backup, got %+v", wrap["compression"])
	}
	prev, err := svc.PreviewImportBytes(ctx, entry.FileName, rawBackup, "", "")
	if err != nil || prev.TotalAccounts != 1 {
		t.Fatalf("preview gzip vault backup failed: prev=%+v err=%v", prev, err)
	}

	// 3. Legacy uncompressed motehalo-ai-vault-v2 backup remains backwards-compatible.
	legacyPlain, _ := json.Marshal(svc.ExportSyncBundle(ctx))
	legacySealed, err := env.SealSecret(string(legacyPlain))
	if err != nil {
		t.Fatalf("seal legacy: %v", err)
	}
	legacyRaw, _ := json.Marshal(map[string]any{"format": "motehalo-ai-vault-v2", "sealed": legacySealed})
	legacyPrev, err := svc.PreviewImportBytes(ctx, "legacy.json", legacyRaw, "", "")
	if err != nil || legacyPrev.TotalAccounts != 1 {
		t.Fatalf("preview legacy uncompressed vault backup failed: prev=%+v err=%v", legacyPrev, err)
	}

	// 4. ExportRecycled must also strip redundant raw keys and encode compactly.
	if _, err := repo.DeleteAccountsToRecycle(ctx, "alpha", []string{acc.ID}, nil); err != nil {
		t.Fatalf("delete to recycle: %v", err)
	}
	recycled, err := repo.ListRecycledEntries(ctx, nil)
	if err != nil || len(recycled) != 1 {
		t.Fatalf("list recycled: len=%d err=%v", len(recycled), err)
	}
	recSealed, isRecEnc, err := svc.ExportRecycled(ctx, []string{recycled[0].View.RecycleID}, "password123")
	if err != nil || !isRecEnc {
		t.Fatalf("export recycled: isEnc=%v err=%v", isRecEnc, err)
	}
	recPlain, _, _, err := TryOpenEncryptedEnvelope([]byte(recSealed), "password123")
	if err != nil {
		t.Fatalf("open recycled envelope: %v", err)
	}
	if bytes.Contains(recPlain, []byte("quotaRaw")) || bytes.Contains(recPlain, []byte("\n")) {
		t.Fatalf("expected recycled export compact and stripped of quotaRaw")
	}
}

type mockCockpitAndSanitizeSettingsPlugin struct {
	mockTransferPlugin
}

func (m *mockCockpitAndSanitizeSettingsPlugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	return map[string]any{"email": acc.Identity, "token": cm["accessToken"]}, true
}

func (m *mockCockpitAndSanitizeSettingsPlugin) SanitizeSyncedSettings(incoming, local json.RawMessage) json.RawMessage {
	var inM, locM map[string]any
	_ = json.Unmarshal(incoming, &inM)
	_ = json.Unmarshal(local, &locM)
	if inM == nil {
		inM = map[string]any{}
	}
	if v, ok := locM["localOnlyPath"]; ok {
		inM["localOnlyPath"] = v
	}
	b, _ := json.Marshal(inM)
	return b
}

func TestCockpitExportSyncPathPreservationAndBackupSecurity(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	plug := &mockCockpitAndSanitizeSettingsPlugin{mockTransferPlugin: mockTransferPlugin{id: "alpha"}}
	svc := NewService(repo, env, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, context.Background(), nil)
	ctx := context.Background()

	sealed, _ := env.SealSecret(`{"accessToken":"plain-tok-42"}`)
	_, _, err = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "alpha", Identity: "mig@example.com", CredentialsSealed: sealed,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 1. cockpit_json export outputs plaintext JSON array via CockpitExportCapable.
	exp, err := svc.ExportData(ctx, spi.ExportRequest{Mode: "cockpit_json", Platform: "alpha"})
	if err != nil || exp.Encrypted || exp.AccountCount != 1 || !strings.Contains(exp.Content, "plain-tok-42") {
		t.Fatalf("unexpected cockpit export: exp=%+v err=%v", exp, err)
	}

	// 2. CreateBackup refuses encrypted->vault downgrade when passphrase is empty.
	if _, err := svc.CreateBackup(ctx, "manual", "encrypted", ""); err == nil {
		t.Fatalf("expected error when creating encrypted backup with empty passphrase")
	}

	// 3. ListBackups returns real metadata (trigger, format, accountCount).
	if _, err := svc.CreateBackup(ctx, "auto", "vault", ""); err != nil {
		t.Fatalf("create auto vault backup: %v", err)
	}
	_, list := svc.ListBackups()
	if len(list) != 1 || list[0].Trigger != "auto" || list[0].Format != "vault" || list[0].AccountCount != 1 {
		t.Fatalf("unexpected backup list metadata: %+v", list)
	}

	// 4. ApplySyncBundle preserves local CustomClientPaths, LastBackupAt, and platform localOnlyPath via SettingsSyncSanitizer.
	gs := repo.GetGlobalSettings(ctx)
	gs.CustomClientPaths = map[string]string{"alpha": `C:\Local\alpha.exe`}
	gs.AutoBackup.LastBackupAt = 1711111111000
	_ = repo.SaveGlobalSettings(ctx, gs)
	_ = repo.SavePlatformSettings(ctx, "alpha", json.RawMessage(`{"localOnlyPath":"D:\\local-wsl","flag":false}`))

	remoteGs := gs
	remoteGs.CustomClientPaths = map[string]string{"alpha": `/remote/other`}
	remoteGs.AutoBackup.LastBackupAt = 0
	remoteBundle := spi.PortableBundleV2{
		Schema:         "motehalo.ai.bundle.v2",
		GlobalSettings: &remoteGs,
		PlatformSettings: map[string]json.RawMessage{
			"alpha": json.RawMessage(`{"localOnlyPath":"/remote/wsl","flag":true}`),
		},
	}
	if err := svc.ApplySyncBundle(ctx, remoteBundle, "replace"); err != nil {
		t.Fatalf("ApplySyncBundle: %v", err)
	}
	afterGs := repo.GetGlobalSettings(ctx)
	if afterGs.CustomClientPaths["alpha"] != `C:\Local\alpha.exe` || afterGs.AutoBackup.LastBackupAt != 1711111111000 {
		t.Fatalf("local global settings not preserved: %+v", afterGs)
	}
	rawPlat := repo.GetPlatformSettings(ctx, "alpha")
	var afterPlat map[string]any
	_ = json.Unmarshal(rawPlat, &afterPlat)
	if afterPlat["localOnlyPath"] != `D:\local-wsl` || afterPlat["flag"] != true {
		t.Fatalf("SettingsSyncSanitizer did not preserve localOnlyPath: %+v", afterPlat)
	}
}

func TestMergeSyncKeepsLocallyEditedAccount(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	svc := NewService(repo, &hostenv.Env{}, &mockTransferHost{
		plugins: []spi.PlatformPlugin{&mockTransferPlugin{id: "alpha"}},
	}, ctx, nil)
	older := spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "alice@example.com", Notes: "old note",
		CreatedAt: 100, LastUsedAt: 100,
	}
	if _, _, err := repo.UpsertAccount(ctx, older); err != nil {
		t.Fatal(err)
	}
	backup := svc.ExportSyncBundle(ctx)
	if err := repo.UpdateAccountMeta(ctx, "alpha", "a1", "local edit", nil, nil); err != nil {
		t.Fatal(err)
	}
	diff := svc.DiffSyncModules(ctx, backup, "merge")
	if len(diff) == 0 || diff[0].KeptLocal != 1 || diff[0].Updated != 0 {
		t.Errorf("preview should keep the locally edited account, got %+v", diff)
	}
	for _, tc := range []struct{ mode, want string }{
		{"merge", "local edit"}, {"replace", "old note"},
	} {
		if err := svc.ApplySyncBundle(ctx, backup, tc.mode); err != nil {
			t.Fatal(err)
		}
		got, ok, err := repo.GetAccount(ctx, "alpha", "a1")
		if err != nil || !ok || got.Notes != tc.want {
			t.Errorf("%s: notes=%q, found=%v, err=%v", tc.mode, got.Notes, ok, err)
		}
	}
}

func TestSyncBundleRoundTripInfraAndCustomPathsMerge(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	srcVault, err := persistence.OpenSecretVault(filepath.Join(srcDir, "src.key"))
	if err != nil {
		t.Fatal(err)
	}
	srcRepo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srcRepo.Close()
	srcEnv := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: srcDir, BackupsDir: filepath.Join(srcDir, "backups")},
		Home:        srcDir,
		Isolated:    true,
		SecretVault: srcVault,
	}
	plug := &mockCockpitAndSanitizeSettingsPlugin{mockTransferPlugin: mockTransferPlugin{id: "alpha"}}
	srcSvc := NewService(srcRepo, srcEnv, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, ctx, nil)

	// 写入代理池、代理绑定、设备指纹、指纹绑定、多开实例、签到计划和自定义路径
	gs := srcRepo.GetGlobalSettings(ctx)
	gs.CustomClientPaths = map[string]string{"alpha": `D:\Src\alpha.exe`, "beta": `D:\Src\beta.exe`}
	_ = srcRepo.SaveGlobalSettings(ctx, gs)

	sealedPwd, _ := srcEnv.SealSecret("proxy-secret-99")
	_ = srcRepo.SaveProxyProfile(ctx, spi.StoredProxyProfile{
		ID: "px_1", Name: "Tokyo", Scheme: "socks5h", Host: "127.0.0.1", Port: 10808,
		Username: "u1", PasswordSealed: sealedPwd, ExpectedCountry: "JP",
	})
	sealedCustom, _ := srcEnv.SealSecret("http://u:p@1.2.3.4:8080")
	_ = srcRepo.SetProxyBinding(ctx, "platform:alpha", &spi.ProxyBindingConfig{
		Mode: spi.ProxyModeCustom, CustomURLRedacted: "http://u:***@1.2.3.4:8080", CustomAuthSealed: sealedCustom, FailClosed: true,
	})
	_ = srcRepo.SaveFingerprintProfile(ctx, spi.DeviceFingerprintProfile{
		ID: "fp_1", Name: "WorkFP", Source: "generated", MachineID: "m-1", DevDeviceID: "d-1",
	})
	_ = srcRepo.SetAccountFingerprintBinding(ctx, "alpha:acc1", "fp_1")
	_ = srcRepo.SaveInstance(ctx, spi.ManagedInstance{
		ID: "inst_alpha_1", Platform: "alpha", Name: "Work", ProfileDir: filepath.Join(srcDir, "ai_instances", "alpha", "inst_alpha_1"),
		BindAccountID: "acc1", LaunchMode: "ide", WorkDir: `D:\Workspace\proj`, ExtraArgs: "--reuse-window",
		FingerprintMode: spi.FingerprintModeBoundProfile, FingerprintID: "fp_1",
		Proxy: spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: "px_1"},
	})
	_ = srcRepo.SaveCheckinSchedule(ctx, "alpha", json.RawMessage(`{"enabled":true,"hour":9,"minute":30}`))
	_, _ = srcRepo.SaveAccountUsagePref(ctx, spi.AccountUsagePref{
		Platform: "alpha", AccountKey: "user@alpha.test", Preset: "24h", ActiveTab: "requests", HeatmapMetric: "cost", UpdatedAt: 1712345678000,
	})

	bundle := srcSvc.ExportSyncBundle(ctx)
	if len(bundle.Proxies) != 1 || bundle.Proxies[0].Password != "proxy-secret-99" {
		t.Fatalf("expected decrypted proxy password in sync bundle: %+v", bundle.Proxies)
	}
	if bundle.GlobalSettings != nil && len(bundle.GlobalSettings.CustomClientPaths) != 0 {
		t.Fatalf("machine-local CustomClientPaths must not be exported in sync bundle: %+v", bundle.GlobalSettings.CustomClientPaths)
	}
	if len(bundle.Instances) != 1 || bundle.Instances[0].WorkDir != "" || bundle.Instances[0].ProfileDir != "" {
		t.Fatalf("expected managed instance without machine-local paths in sync bundle: %+v", bundle.Instances)
	}
	if len(bundle.CheckinSchedules) != 1 {
		t.Fatalf("expected checkin schedule in sync bundle")
	}

	// 目标机器使用完全不同的 Vault 密钥与本地目录，且仅预设了 alpha 路径（beta 留空）
	dstDir := t.TempDir()
	dstVault, err := persistence.OpenSecretVault(filepath.Join(dstDir, "dst.key"))
	if err != nil {
		t.Fatal(err)
	}
	dstRepo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dstRepo.Close()
	dstEnv := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dstDir, BackupsDir: filepath.Join(dstDir, "backups")},
		Home:        dstDir,
		Isolated:    true,
		SecretVault: dstVault,
	}
	dstSvc := NewService(dstRepo, dstEnv, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, ctx, nil)
	dstGS := dstRepo.GetGlobalSettings(ctx)
	dstGS.CustomClientPaths = map[string]string{"alpha": `C:\Local\alpha.exe`}
	_ = dstRepo.SaveGlobalSettings(ctx, dstGS)

	diffs := dstSvc.DiffSyncModules(ctx, bundle, "merge")
	if len(diffs) < 6 {
		t.Fatalf("expected infra diff modules, got %+v", diffs)
	}
	if err = dstSvc.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("ApplySyncBundle failed: %v", err)
	}

	afterGS := dstRepo.GetGlobalSettings(ctx)
	if afterGS.CustomClientPaths["alpha"] != `C:\Local\alpha.exe` || afterGS.CustomClientPaths["beta"] != "" {
		t.Fatalf("expected local alpha preserved and foreign beta NOT inherited, got %+v", afterGS.CustomClientPaths)
	}
	dstProxies, _ := dstRepo.ListProxyProfiles(ctx)
	if len(dstProxies) != 1 || dstEnv.OpenSecret(dstProxies[0].PasswordSealed) != "proxy-secret-99" {
		t.Fatalf("proxy password not re-sealed with target vault: %+v", dstProxies)
	}
	dstBind, ok := dstRepo.GetProxyBinding(ctx, "platform:alpha")
	if !ok || dstEnv.OpenSecret(dstBind.CustomAuthSealed) != "http://u:p@1.2.3.4:8080" {
		t.Fatalf("proxy binding custom auth not re-sealed: %+v ok=%v", dstBind, ok)
	}
	dstInsts, _ := dstRepo.ListInstances(ctx, "alpha")
	wantRoot := filepath.Join(dstDir, "ai_instances")
	if len(dstInsts) != 1 || dstInsts[0].WorkDir != "" || !isInsideDir(dstInsts[0].ProfileDir, wantRoot) {
		t.Fatalf("instance not restored with local managed profile dir and empty foreign workDir: %+v", dstInsts)
	}
	if dstRepo.GetAccountFingerprintBinding(ctx, "alpha:acc1") != "fp_1" {
		t.Fatalf("fingerprint binding not restored")
	}
	if rawCk, _ := dstRepo.GetCheckinSchedule(ctx, "alpha"); len(rawCk) == 0 {
		t.Fatalf("checkin schedule not restored")
	}
	dstPref, hasPref := dstRepo.GetAccountUsagePref(ctx, "alpha", "user@alpha.test")
	if !hasPref || dstPref.Preset != "24h" || dstPref.ActiveTab != "requests" || dstPref.HeatmapMetric != "cost" {
		t.Fatalf("account usage pref not restored via sync bundle: ok=%v pref=%+v", hasPref, dstPref)
	}
}

func TestApplySyncBundleScheduledPollingMigrationV1(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	vault, err := persistence.OpenSecretVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(repo, &hostenv.Env{Isolated: true, SecretVault: vault}, &mockTransferHost{}, ctx, nil)

	// 1. 还原旧版未迁移备份：强制将定时轮询清零，避免旧备份重新打开高风控定时刷新
	legacyGS := spi.GlobalAISettings{
		DisplayCurrency: "USD",
		PricingMode:     "standard",
		RefreshStrategy: spi.QuotaRefreshStrategySettings{
			Mode:                 "remote_first",
			ActiveRefreshMinutes: 15,
			AutoRefreshMinutes:   30,
		},
		QuotaRefreshCustomProfile: &spi.QuotaRefreshStrategySettings{
			Mode:                 "custom",
			ActiveRefreshMinutes: 30,
			AutoRefreshMinutes:   120,
		},
	}
	if err = svc.ApplySyncBundle(ctx, spi.PortableBundleV2{Schema: spi.BundleSchemaV2, GlobalSettings: &legacyGS}, "merge"); err != nil {
		t.Fatalf("ApplySyncBundle legacy: %v", err)
	}
	gotLegacy := repo.GetGlobalSettings(ctx)
	if !gotLegacy.ScheduledPollingResetV1 || gotLegacy.RefreshStrategy.Mode != "hybrid" ||
		gotLegacy.RefreshStrategy.ActiveRefreshMinutes != 0 || gotLegacy.RefreshStrategy.AutoRefreshMinutes != 0 {
		t.Fatalf("legacy sync bundle must reset scheduled polling, got %+v", gotLegacy)
	}
	if gotLegacy.QuotaRefreshCustomProfile.ActiveRefreshMinutes != 0 || gotLegacy.QuotaRefreshCustomProfile.AutoRefreshMinutes != 0 {
		t.Fatalf("legacy sync bundle custom profile not cleared: %+v", gotLegacy.QuotaRefreshCustomProfile)
	}

	// 2. 还原已迁移后用户主动开启的备份：完整保留用户选择
	optInGS := spi.DefaultGlobalAISettings()
	optInGS.RefreshStrategy.Mode = "custom"
	optInGS.RefreshStrategy.ActiveRefreshMinutes = 15
	optInGS.RefreshStrategy.AutoRefreshMinutes = 60
	if err = svc.ApplySyncBundle(ctx, spi.PortableBundleV2{Schema: spi.BundleSchemaV2, GlobalSettings: &optInGS}, "merge"); err != nil {
		t.Fatalf("ApplySyncBundle opt-in: %v", err)
	}
	gotOptIn := repo.GetGlobalSettings(ctx)
	if gotOptIn.RefreshStrategy.Mode != "custom" ||
		gotOptIn.RefreshStrategy.ActiveRefreshMinutes != 15 ||
		gotOptIn.RefreshStrategy.AutoRefreshMinutes != 60 {
		t.Fatalf("migrated opt-in sync bundle must preserve intervals, got %+v", gotOptIn.RefreshStrategy)
	}
}

func TestSyncBundlePerPlatformStrategiesIsolation(t *testing.T) {
	ctx := context.Background()
	srcRepo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srcRepo.Close()
	dstRepo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dstRepo.Close()
	vault, err := persistence.OpenSecretVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	host := &mockTransferHost{plugins: []spi.PlatformPlugin{&mockTransferPlugin{id: "alpha"}}}
	srcSvc := NewService(srcRepo, &hostenv.Env{Isolated: true, SecretVault: vault}, host, ctx, nil)
	dstSvc := NewService(dstRepo, &hostenv.Env{Isolated: true, SecretVault: vault}, host, ctx, nil)

	srcGS := spi.DefaultGlobalAISettings()
	srcGS.CustomClientPaths = map[string]string{"alpha": `D:\local\alpha.exe`}
	srcGS.PlatformStrategiesMigratedV1 = true
	srcGS.PlatformStrategies = map[string]spi.PlatformQuotaStrategyEntry{
		"alpha": {
			Strategy:    spi.QuotaRefreshStrategySettings{Mode: "custom", LocalPollSeconds: 60},
			PricingMode: "promo",
		},
	}
	_ = srcRepo.SaveGlobalSettings(ctx, srcGS)
	bundle := srcSvc.ExportSyncBundle(ctx)

	dstGS := spi.DefaultGlobalAISettings()
	dstGS.CustomClientPaths = map[string]string{"alpha": `C:\target\alpha.exe`}
	dstGS.PlatformStrategiesMigratedV1 = true
	dstGS.PlatformStrategies = map[string]spi.PlatformQuotaStrategyEntry{
		"beta": {
			Strategy:    spi.QuotaRefreshStrategySettings{Mode: "manual_only"},
			PricingMode: "standard",
		},
	}
	_ = dstRepo.SaveGlobalSettings(ctx, dstGS)

	if err = dstSvc.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("ApplySyncBundle merge: %v", err)
	}
	got := dstRepo.GetGlobalSettings(ctx)
	if got.CustomClientPaths["alpha"] != `C:\target\alpha.exe` {
		t.Fatalf("expected target machine CustomClientPaths preserved, got %+v", got.CustomClientPaths)
	}
	if got.PlatformStrategies["alpha"].Strategy.LocalPollSeconds != 60 || got.PlatformStrategies["alpha"].PricingMode != "promo" {
		t.Fatalf("expected alpha strategy synced, got %+v", got.PlatformStrategies["alpha"])
	}
	if got.PlatformStrategies["beta"].Strategy.Mode != "manual_only" {
		t.Fatalf("merge mode must preserve local beta strategy, got %+v", got.PlatformStrategies["beta"])
	}
}

func TestExportSanitizedRejectedAndEncryptedPasteSummaries(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	host := &mockTransferHost{plugins: []spi.PlatformPlugin{
		&mockTransferPlugin{id: "alpha"},
		&mockTransferPlugin{id: "beta"},
	}}
	svc := NewService(repo, env, host, context.Background(), nil)
	svc.sealIters = 1000
	ctx := context.Background()

	if _, err := svc.ExportData(ctx, spi.ExportRequest{Mode: "sanitized"}); err == nil {
		t.Fatalf("expected sanitized export mode to be rejected")
	}

	sealed, err := env.SealSecret(`{"accessToken":"tok-beta-1"}`)
	if err != nil {
		t.Fatalf("seal secret: %v", err)
	}
	acc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform:          "beta",
		Identity:          "beta@example.com",
		DisplayName:       "Beta User",
		CredentialsSealed: sealed,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	exp, err := svc.ExportData(ctx, spi.ExportRequest{
		Mode:       "encrypted",
		Platform:   "beta",
		AccountIDs: []string{acc.ID},
		Passphrase: "secret66",
	})
	if err != nil || exp.Content == "" {
		t.Fatalf("expected encrypted content for clipboard copy, got res=%+v err=%v", exp, err)
	}
	if _, err := repo.DeleteAccountsToRecycle(ctx, "beta", []string{acc.ID}, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// Simulate pasting encrypted text from another platform page (hint="alpha"):
	// must ask for passphrase first, then auto-identify "beta" on decrypt + commit.
	needPass, err := svc.PreviewImport(ctx, nil, exp.Content, "alpha", "")
	if err != nil || !needPass.NeedsPassphrase || !needPass.Encrypted {
		t.Fatalf("expected encrypted paste to require passphrase, got %+v err=%v", needPass, err)
	}
	prev, err := svc.PreviewImport(ctx, nil, exp.Content, "alpha", "secret66")
	if err != nil || prev.TotalAccounts != 1 {
		t.Fatalf("expected decrypted preview with 1 account, got %+v err=%v", prev, err)
	}
	commitRes, err := svc.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		RefreshAfter: false,
	})
	if err != nil {
		t.Fatalf("commit import: %v", err)
	}
	if commitRes.ImportedCount != 1 || !commitRes.Encrypted || len(commitRes.PlatformSummaries) != 1 {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}
	sum := commitRes.PlatformSummaries[0]
	if sum.Platform != "beta" || sum.Count != 1 || sum.NewCount != 1 || len(sum.Samples) != 1 || sum.Samples[0] != "Beta User" {
		t.Fatalf("unexpected platform summary: %+v", sum)
	}
}

func TestSyncBundlePreservesAccountGroupAssignmentAndRemapsCollisions(t *testing.T) {
	ctx := context.Background()
	newEnv := func(t *testing.T) (*store.Repository, *Service) {
		t.Helper()
		dir := t.TempDir()
		vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
		if err != nil {
			t.Fatal(err)
		}
		repo, err := store.NewRepository(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = repo.Close() })
		env := &hostenv.Env{
			AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
			Home:        dir,
			Isolated:    true,
			SecretVault: vault,
		}
		plug := &mockTransferPlugin{id: "alpha"}
		svc := NewService(repo, env, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, ctx, nil)
		svc.sealIters = 1000
		return repo, svc
	}

	// Machine A: create group "A组", assign account a1 to it, and reference it in platform settings.
	srcRepo, srcSvc := newEnv(t)
	srcGroup, err := srcRepo.UpsertGroup(ctx, "alpha", "", "A组")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := srcRepo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "carry@duck.com", DisplayName: "Carry",
		CreatedAt: 1000, LastRefreshedAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	gid := srcGroup.ID
	if err := srcRepo.UpdateAccountMeta(ctx, "alpha", "a1", "主力号", []string{"team"}, &gid); err != nil {
		t.Fatal(err)
	}
	if err := srcRepo.SavePlatformSettings(ctx, "alpha", json.RawMessage(`{"autoSwitch":{"scopeMode":"group","candidateGroupId":"`+srcGroup.ID+`"}}`)); err != nil {
		t.Fatal(err)
	}
	bundle := srcSvc.ExportSyncBundle(ctx)

	// 1. Fresh Machine B: group ID must be preserved verbatim so account card groupId matches groups[].id.
	dstRepo1, dstSvc1 := newEnv(t)
	if err := dstSvc1.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("fresh ApplySyncBundle failed: %v", err)
	}
	groups1, _ := dstRepo1.ListGroups(ctx, "alpha")
	acc1, ok1, _ := dstRepo1.GetAccount(ctx, "alpha", "a1")
	if len(groups1) != 1 || groups1[0].ID != srcGroup.ID || groups1[0].Name != "A组" {
		t.Fatalf("expected preserved group id %s on fresh machine, got %+v", srcGroup.ID, groups1)
	}
	if !ok1 || acc1.GroupID != groups1[0].ID {
		t.Fatalf("expected account groupId=%s matching group, got %+v", groups1[0].ID, acc1)
	}
	for _, entry := range dstSvc1.DiffSyncModules(ctx, bundle, "merge") {
		if entry.Label == "账号分组" && (entry.Added != 0 || entry.Removed != 0) {
			t.Fatalf("expected stable group diff after sync, got %+v", entry)
		}
	}

	// 2. Machine B already has "A组" under a different local ID AND a previously orphaned account + newer refresh.
	dstRepo2, dstSvc2 := newEnv(t)
	localGroup, err := dstRepo2.UpsertGroup(ctx, "alpha", "", "A组")
	if err != nil {
		t.Fatal(err)
	}
	if localGroup.ID == srcGroup.ID {
		t.Fatalf("unexpected id collision in test setup")
	}
	if _, _, err := dstRepo2.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "carry@duck.com", GroupID: srcGroup.ID,
		CreatedAt: 1000, LastRefreshedAt: 9999999999999,
	}); err != nil {
		t.Fatal(err)
	}
	if err := dstSvc2.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("collision ApplySyncBundle failed: %v", err)
	}
	acc2, ok2, _ := dstRepo2.GetAccount(ctx, "alpha", "a1")
	if !ok2 || acc2.GroupID != localGroup.ID {
		t.Fatalf("expected remapped & self-healed groupId=%s, got %+v", localGroup.ID, acc2)
	}
	var cfg2 map[string]map[string]any
	_ = json.Unmarshal(dstRepo2.GetPlatformSettings(ctx, "alpha"), &cfg2)
	if cfg2["autoSwitch"]["candidateGroupId"] != localGroup.ID {
		t.Fatalf("expected candidateGroupId remapped to %s, got %+v", localGroup.ID, cfg2)
	}

	// 3. Machine B already had account with newer refresh and NO group yet -> merge must still apply group from PC-A.
	dstRepo3, dstSvc3 := newEnv(t)
	if _, _, err := dstRepo3.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "carry@duck.com",
		CreatedAt: 1000, LastRefreshedAt: 9999999999999,
	}); err != nil {
		t.Fatal(err)
	}
	if err := dstSvc3.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("merge with newer local refresh failed: %v", err)
	}
	acc3, ok3, _ := dstRepo3.GetAccount(ctx, "alpha", "a1")
	if !ok3 || acc3.GroupID != srcGroup.ID || acc3.LastRefreshedAt != 9999999999999 {
		t.Fatalf("expected group synced while keeping newer refresh, got %+v", acc3)
	}

	// 4. Encrypted export -> import on Machine C with pre-existing same-name group remaps account.GroupID.
	exp, err := srcSvc.ExportData(ctx, spi.ExportRequest{Mode: "encrypted", Passphrase: "sync-pass-1"})
	if err != nil {
		t.Fatal(err)
	}
	dstRepo4, dstSvc4 := newEnv(t)
	localGroupC, err := dstRepo4.UpsertGroup(ctx, "alpha", "", "A组")
	if err != nil {
		t.Fatal(err)
	}
	prev, err := dstSvc4.PreviewImportBytes(ctx, "bundle.json", []byte(exp.Content), "", "sync-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dstSvc4.CommitImport(ctx, spi.ImportCommitInput{PreviewID: prev.PreviewID, ImportGroups: true}); err != nil {
		t.Fatal(err)
	}
	acc4, ok4, _ := dstRepo4.GetAccount(ctx, "alpha", "a1")
	if !ok4 || acc4.GroupID != localGroupC.ID {
		t.Fatalf("expected imported account groupId remapped to %s, got %+v", localGroupC.ID, acc4)
	}
}

func TestCommitImportReportsSkippedReasonsAndBatchPreview(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	vault, err := persistence.OpenSecretVault(filepath.Join(t.TempDir(), "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	host := &mockTransferHost{plugins: []spi.PlatformPlugin{
		&mockTransferPlugin{id: "alpha"},
		&mockTransferPlugin{id: "beta"},
	}}
	svc := NewService(repo, env, host, ctx, nil)

	f1, _ := json.Marshal(spi.PortableBundleV2{
		Schema: spi.BundleSchemaV2,
		Accounts: []spi.PortableAccount{
			{ID: "a1", Platform: "alpha", Identity: "a1@alpha.test"},
		},
	})
	f2, _ := json.Marshal(spi.PortableBundleV2{
		Schema: spi.BundleSchemaV2,
		Accounts: []spi.PortableAccount{
			{ID: "b1", Platform: "beta", Identity: "b1@beta.test"},
		},
	})
	prev, err := svc.PreviewImportBytesBatch(ctx, []ImportUploadFile{
		{FileName: "alpha.json", Data: f1},
		{FileName: "beta.json", Data: f2},
	}, "", "")
	if err != nil {
		t.Fatalf("PreviewImportBytesBatch: %v", err)
	}
	if prev.TotalAccounts != 2 || !strings.Contains(prev.SourceLabel, "alpha.json") || !strings.Contains(prev.SourceLabel, "beta.json") {
		t.Fatalf("unexpected merged batch preview: %+v", prev)
	}

	// 仅勾选 alpha，beta 应被跳过且透出 SkippedReasons
	res, err := svc.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID: prev.PreviewID,
		Platforms: []string{"alpha"},
	})
	if err != nil {
		t.Fatalf("CommitImport: %v", err)
	}
	if res.ImportedCount != 1 || res.SkippedCount != 1 || len(res.SkippedReasons) != 1 || res.SkippedReasons[0].Platform != "beta" {
		t.Fatalf("expected skipped beta with reason, got %+v", res)
	}

	// 超出 20 份文件上限应直接报错
	tooMany := make([]ImportUploadFile, maxImportUploadFiles+1)
	for i := range tooMany {
		tooMany[i] = ImportUploadFile{FileName: "x.json", Data: f1}
	}
	if _, err := svc.PreviewImportBytesBatch(ctx, tooMany, "", ""); err == nil {
		t.Fatalf("expected error when batch exceeds %d files", maxImportUploadFiles)
	}

	// BUG-8: 单空文件报错；混合批次含空文件时在 Warnings 明确列出
	if _, err := svc.PreviewImportBytesBatch(ctx, []ImportUploadFile{{FileName: "empty.json", Data: nil}}, "", ""); err == nil {
		t.Fatalf("expected empty upload error for single empty file")
	}
	mixedPrev, err := svc.PreviewImportBytesBatch(ctx, []ImportUploadFile{
		{FileName: "empty.json", Data: nil},
		{FileName: "alpha.json", Data: f1},
	}, "", "")
	if err != nil {
		t.Fatalf("expected mixed batch with valid file to succeed, got %v", err)
	}
	if mixedPrev.TotalAccounts != 1 || len(mixedPrev.Warnings) == 0 || !strings.Contains(strings.Join(mixedPrev.Warnings, ";"), "empty.json") {
		t.Fatalf("expected warning listing skipped empty.json, got %+v", mixedPrev.Warnings)
	}

	// BUG-8B: PreviewImportFromRequest 单空文件传 fileName 且 fileBytesBase64="" 应返回上传为空错误
	_, emptyReqErr := svc.PreviewImportFromRequest(ctx, PreviewImportRequest{
		FileName:        "empty.json",
		FileBytesBase64: "",
	})
	if emptyReqErr == nil || !strings.Contains(emptyReqErr.Error(), "为空") && !strings.Contains(strings.ToLower(emptyReqErr.Error()), "empty") {
		t.Fatalf("expected uploadEmpty error for single empty file request, got %v", emptyReqErr)
	}
}
