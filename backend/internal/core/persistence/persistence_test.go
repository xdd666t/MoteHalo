package persistence

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/platform"
)

func TestAtomicWriteAndVaultRoundtrip(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")
	if err := AtomicWriteFile(target, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("AtomicWriteFile failed: %v", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil || string(raw) != `{"ok":true}` {
		t.Fatalf("unexpected content: %q, err=%v", string(raw), err)
	}

	vault, err := OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("OpenSecretVault failed: %v", err)
	}
	sealed, err := vault.Seal("sk-ant-super-secret-12345")
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	if sealed == "sk-ant-super-secret-12345" {
		t.Fatal("secret was not encrypted")
	}
	opened, err := vault.Open(sealed)
	if err != nil || opened != "sk-ant-super-secret-12345" {
		t.Fatalf("Open mismatch: %q, err=%v", opened, err)
	}

	salt, nonce, ct, iters, err := EncryptWithPassphrase("motehalo-master-pass", []byte("backup-payload"))
	if err != nil || iters != vaultPBKDF2Iters {
		t.Fatalf("EncryptWithPassphrase failed: iters=%d err=%v", iters, err)
	}
	plain, err := DecryptWithPassphrase("motehalo-master-pass", salt, nonce, ct, iters)
	if err != nil || string(plain) != "backup-payload" {
		t.Fatalf("DecryptWithPassphrase failed: %q, err=%v", string(plain), err)
	}

	rawBig := make([]byte, 0, 8192)
	for i := 0; i < 256; i++ {
		rawBig = append(rawBig, []byte(`{"account":"demo","quota":{"remaining":100}}`)...)
	}
	gz, err := GzipCompress(rawBig)
	if err != nil || len(gz) >= len(rawBig)/5 {
		t.Fatalf("GzipCompress ineffective: raw=%d gz=%d err=%v", len(rawBig), len(gz), err)
	}
	saltB, nonceB, ctB, itersB, err := encryptBytesWithPassphraseIters("motehalo-bin-pass", gz, 1000)
	if err != nil {
		t.Fatalf("encryptBytesWithPassphraseIters failed: %v", err)
	}
	decGz, err := DecryptBytesWithPassphrase("motehalo-bin-pass", saltB, nonceB, ctB, itersB)
	if err != nil {
		t.Fatalf("DecryptBytesWithPassphrase failed: %v", err)
	}
	if _, wrongErr := DecryptBytesWithPassphrase("wrong-pass", saltB, nonceB, ctB, itersB); wrongErr == nil {
		t.Fatal("expected wrong passphrase to fail")
	}
	restored, err := GzipDecompress(decGz, 1024*1024)
	if err != nil || string(restored) != string(rawBig) {
		t.Fatalf("GzipDecompress mismatch: len=%d err=%v", len(restored), err)
	}
	if _, bombErr := GzipDecompress(decGz, 128); bombErr == nil {
		t.Fatal("expected gzip bomb size limit error")
	}
}

func TestSecretVaultDPAPIProtectionMigrationAndFailClosed(t *testing.T) {
	// 1. 新建 vault.key 在 Windows 上必须使用 dpapi:v1: 密封落盘，且二次打开可无缝解密
	freshDir := t.TempDir()
	v1, err := OpenSecretVault(freshDir)
	if err != nil {
		t.Fatalf("OpenSecretVault(fresh) failed: %v", err)
	}
	rawKeyFile, err := os.ReadFile(filepath.Join(freshDir, "vault.key"))
	if err != nil {
		t.Fatalf("read vault.key failed: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !v1.IsDPAPIProtected() || v1.ProtectionMode() != vaultProtectionDPAPI {
			t.Fatalf("expected windows-dpapi protection, got %q", v1.ProtectionMode())
		}
		if !strings.HasPrefix(strings.TrimSpace(string(rawKeyFile)), vaultDPAPIKeyPrefix) {
			t.Fatalf("expected vault.key to start with %q, got %q", vaultDPAPIKeyPrefix, string(rawKeyFile))
		}
		rawB64 := base64.StdEncoding.EncodeToString(v1.key)
		if strings.Contains(string(rawKeyFile), rawB64) {
			t.Fatal("vault.key on Windows must not contain raw base64 master key")
		}
	}
	sealed, err := v1.Seal("oauth-refresh-token-xyz")
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	v2, err := OpenSecretVault(freshDir)
	if err != nil {
		t.Fatalf("reopen OpenSecretVault failed: %v", err)
	}
	opened, err := v2.Open(sealed)
	if err != nil || opened != "oauth-refresh-token-xyz" {
		t.Fatalf("reopened vault decrypt mismatch: %q, err=%v", opened, err)
	}

	// 2. 存量旧版明文 Base64 vault.key 必须无损迁移至 dpapi:v1:，既有密文 100% 可解密
	legacyDir := t.TempDir()
	legacyKey := make([]byte, vaultKeyLen)
	if _, err = rand.Read(legacyKey); err != nil {
		t.Fatalf("rand.Read failed: %v", err)
	}
	legacyVault := &SecretVault{key: append([]byte(nil), legacyKey...)}
	legacyCipher, err := legacyVault.Seal("legacy-account-token-999")
	if err != nil {
		t.Fatalf("legacy Seal failed: %v", err)
	}
	legacyKeyPath := filepath.Join(legacyDir, "vault.key")
	legacyPlainText := base64.StdEncoding.EncodeToString(legacyKey) + "\n"
	if err = os.WriteFile(legacyKeyPath, []byte(legacyPlainText), 0o600); err != nil {
		t.Fatalf("write legacy vault.key failed: %v", err)
	}

	migrated, err := OpenSecretVault(legacyDir)
	if err != nil {
		t.Fatalf("OpenSecretVault(legacy) migration failed: %v", err)
	}
	decryptedLegacy, err := migrated.Open(legacyCipher)
	if err != nil || decryptedLegacy != "legacy-account-token-999" {
		t.Fatalf("migrated vault failed to decrypt legacy ciphertext: %q, err=%v", decryptedLegacy, err)
	}
	migratedRaw, err := os.ReadFile(legacyKeyPath)
	if err != nil {
		t.Fatalf("read migrated vault.key failed: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(strings.TrimSpace(string(migratedRaw)), vaultDPAPIKeyPrefix) {
			t.Fatalf("legacy vault.key was not upgraded to DPAPI: %q", string(migratedRaw))
		}
		if strings.Contains(string(migratedRaw), strings.TrimSpace(legacyPlainText)) {
			t.Fatal("migrated vault.key still contains plaintext base64 key")
		}
	}
	reopenedAfterMig, err := OpenSecretVault(legacyDir)
	if err != nil {
		t.Fatalf("reopen after migration failed: %v", err)
	}
	decryptedAgain, err := reopenedAfterMig.Open(legacyCipher)
	if err != nil || decryptedAgain != "legacy-account-token-999" {
		t.Fatalf("reopened migrated vault decrypt mismatch: %q, err=%v", decryptedAgain, err)
	}

	// 3. 损坏或跨机器无法解密的 vault.key 必须 Fail-Closed 报错且严禁覆盖原文件
	corruptDir := t.TempDir()
	corruptPath := filepath.Join(corruptDir, "vault.key")
	corruptPayload := []byte("dpapi:v1:bm90LWEtdmFsaWQtZHBhcGktYmxvYg==\n")
	if err = os.WriteFile(corruptPath, corruptPayload, 0o600); err != nil {
		t.Fatalf("write corrupt vault.key failed: %v", err)
	}
	if _, err = OpenSecretVault(corruptDir); err == nil {
		t.Fatal("expected corrupted DPAPI vault.key to fail closed")
	}
	afterCorrupt, err := os.ReadFile(corruptPath)
	if err != nil || !bytes.Equal(afterCorrupt, corruptPayload) {
		t.Fatalf("corrupted vault.key must not be overwritten; got %q", string(afterCorrupt))
	}

	// 4. 跨平台 keychain:v1 / libsecret:v1 在非对应系统上也必须 Fail-Closed 拒绝覆盖
	for _, foreign := range []string{"keychain:v1:deadbeef0011223344556677\n", "libsecret:v1:deadbeef0011223344556677\n"} {
		fDir := t.TempDir()
		fPath := filepath.Join(fDir, "vault.key")
		if err = os.WriteFile(fPath, []byte(foreign), 0o600); err != nil {
			t.Fatalf("write foreign vault.key failed: %v", err)
		}
		if _, err = OpenSecretVault(fDir); err == nil {
			t.Fatalf("expected foreign keyring vault.key %q to fail closed", foreign)
		}
		afterForeign, _ := os.ReadFile(fPath)
		if string(afterForeign) != foreign {
			t.Fatalf("foreign vault.key must not be overwritten; got %q", string(afterForeign))
		}
	}

	garbageDir := t.TempDir()
	garbagePath := filepath.Join(garbageDir, "vault.key")
	garbagePayload := []byte("not-valid-base64-at-all!!!\n")
	if err = os.WriteFile(garbagePath, garbagePayload, 0o600); err != nil {
		t.Fatalf("write garbage vault.key failed: %v", err)
	}
	if _, err = OpenSecretVault(garbageDir); err == nil {
		t.Fatal("expected garbage vault.key to fail closed")
	}
	afterGarbage, err := os.ReadFile(garbagePath)
	if err != nil || !bytes.Equal(afterGarbage, garbagePayload) {
		t.Fatalf("garbage vault.key must not be overwritten; got %q", string(afterGarbage))
	}

	// 5. 旧版 Mote DPAPI entropy 加密的 vault.key 必须无损解密并自动升级为 MoteHalo 新 entropy
	if platform.SupportsDPAPI() {
		legacyDir := t.TempDir()
		rawKey := bytes.Repeat([]byte{0x42}, vaultKeyLen)
		legacyBlob, pErr := platform.DPAPIProtectWithEntropy(rawKey, legacyVaultDPAPIEntropy, "Mote SecretVault Master Key")
		if pErr != nil {
			t.Fatalf("protect with legacy entropy failed: %v", pErr)
		}
		legacyKeyPath := filepath.Join(legacyDir, "vault.key")
		encodedLegacy := vaultDPAPIKeyPrefix + base64.StdEncoding.EncodeToString(legacyBlob) + "\n"
		if err = os.WriteFile(legacyKeyPath, []byte(encodedLegacy), 0o600); err != nil {
			t.Fatalf("write legacy dpapi vault.key failed: %v", err)
		}
		vLegacy, oErr := OpenSecretVault(legacyDir)
		if oErr != nil {
			t.Fatalf("OpenSecretVault should migrate legacy DPAPI entropy, got err: %v", oErr)
		}
		if !bytes.Equal(vLegacy.key, rawKey) {
			t.Fatal("migrated vault key mismatch")
		}
		// 重封后应可被新 entropy 正常再次打开
		vReopened, rErr := OpenSecretVault(legacyDir)
		if rErr != nil || !bytes.Equal(vReopened.key, rawKey) {
			t.Fatalf("reopened migrated vault mismatch: err=%v", rErr)
		}
	}
}

func TestStoreTraceBatchPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "motehalo.db")
	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore failed: %v", err)
	}
	snap, err := store.WriteTraceBatch(context.Background(), map[string]string{
		"shell.active_route":  "codex",
		"settings.theme_mode": "dark",
		"unknown.ignored_key": "hack",
	}, 1000)
	if err != nil {
		t.Fatalf("WriteTraceBatch failed: %v", err)
	}
	if snap["shell.active_route"] != "codex" || snap["settings.theme_mode"] != "dark" {
		t.Fatalf("unexpected snap: %#v", snap)
	}
	if _, exists := snap["unknown.ignored_key"]; exists {
		t.Fatal("unknown key should not enter OperationTrace")
	}
	if err = store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	reopened, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("Reopen failed: %v", err)
	}
	defer reopened.Close()
	if reopened.ReadTrace("shell.active_route") != "codex" {
		t.Fatalf("persisted trace not restored: %q", reopened.ReadTrace("shell.active_route"))
	}
}

func TestStoreTraceNamespaceRegistrationAndMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ns.db")
	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore failed: %v", err)
	}
	if _, execErr := store.DB().Exec(`INSERT INTO operation_trace(key, value, updated_at) VALUES('demo.legacy_v1', 'hello', 1000), ('demo.saved', 'persisted', 1000)`); execErr != nil {
		t.Fatalf("seed rows failed: %v", execErr)
	}
	if err = store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	reopened, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("Reopen failed: %v", err)
	}
	defer reopened.Close()

	// 前缀不匹配必须拒绝
	if badErr := reopened.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix:   "demo",
		Defaults: map[string]string{"other.key": "1"},
	}); badErr == nil {
		t.Fatal("expected mismatched prefix registration to fail")
	}

	err = reopened.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix: "demo",
		Defaults: map[string]string{
			"demo.saved":    "default",
			"demo.migrated": "",
			"demo.dir":      "",
		},
		NonPortableKeys: []string{"demo.dir"},
		Migrate: func(raw map[string]string, target map[string]string) {
			if target["demo.migrated"] == "" && raw["demo.legacy_v1"] != "" {
				target["demo.migrated"] = "v2:" + raw["demo.legacy_v1"]
			}
		},
	})
	if err != nil {
		t.Fatalf("RegisterTraceNamespace failed: %v", err)
	}

	if reopened.ReadTrace("demo.saved") != "persisted" {
		t.Fatalf("expected persisted value, got %q", reopened.ReadTrace("demo.saved"))
	}
	if reopened.ReadTrace("demo.migrated") != "v2:hello" {
		t.Fatalf("expected migrated value, got %q", reopened.ReadTrace("demo.migrated"))
	}
	if !reopened.IsNonPortableTraceKey("demo.dir") {
		t.Fatal("expected demo.dir to be marked non-portable")
	}
	if _, wErr := reopened.WriteTraceBatch(context.Background(), map[string]string{"demo.saved": "updated"}, 2000); wErr != nil {
		t.Fatalf("WriteTraceBatch on registered namespace failed: %v", wErr)
	}
	if reopened.ReadTrace("demo.saved") != "updated" {
		t.Fatalf("expected updated value, got %q", reopened.ReadTrace("demo.saved"))
	}
}

func TestStoreDynamicPrefixTracePersistenceAndReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dyn.db")
	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore failed: %v", err)
	}
	err = store.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix:          "demo",
		Defaults:        map[string]string{"demo.mode": "grid"},
		DynamicPrefixes: []string{"demo.tab_filter_", "demo.sub_tab_"},
	})
	if err != nil {
		t.Fatalf("RegisterTraceNamespace failed: %v", err)
	}
	snap, err := store.WriteTraceBatch(context.Background(), map[string]string{
		"demo.tab_filter_alpha": `{"sortBy":"quota_desc"}`,
		"demo.sub_tab_alpha":    "instances",
		"demo.tab_filter_":      "empty-suffix-rejected",
		"other.tab_filter_x":    "wrong-ns-rejected",
	}, 1000)
	if err != nil {
		t.Fatalf("WriteTraceBatch failed: %v", err)
	}
	if snap["demo.tab_filter_alpha"] != `{"sortBy":"quota_desc"}` || snap["demo.sub_tab_alpha"] != "instances" {
		t.Fatalf("dynamic trace keys not saved: %#v", snap)
	}
	if _, ok := snap["demo.tab_filter_"]; ok {
		t.Fatal("empty dynamic suffix should be rejected")
	}
	if _, ok := snap["other.tab_filter_x"]; ok {
		t.Fatal("unregistered namespace key should be rejected")
	}
	_ = store.Close()

	reopened, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer reopened.Close()
	if err = reopened.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix:          "demo",
		Defaults:        map[string]string{"demo.mode": "grid"},
		DynamicPrefixes: []string{"demo.tab_filter_", "demo.sub_tab_"},
	}); err != nil {
		t.Fatalf("re-register failed: %v", err)
	}
	if reopened.ReadTrace("demo.tab_filter_alpha") != `{"sortBy":"quota_desc"}` || reopened.ReadTrace("demo.sub_tab_alpha") != "instances" {
		t.Fatalf("dynamic trace keys not restored after reopen: filter=%q sub=%q", reopened.ReadTrace("demo.tab_filter_alpha"), reopened.ReadTrace("demo.sub_tab_alpha"))
	}
}

func TestStorePortableSnapshotAndReplacePortableTrace(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "portable.db")
	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore failed: %v", err)
	}
	defer store.Close()

	if err = store.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix:              "demo",
		Defaults:            map[string]string{"demo.tab": "a", "demo.last_path": ""},
		DynamicPrefixes:     []string{"demo.filter_", "demo.workdir_"},
		NonPortableKeys:     []string{"demo.last_path"},
		NonPortablePrefixes: []string{"demo.workdir_"},
	}); err != nil {
		t.Fatalf("RegisterTraceNamespace failed: %v", err)
	}

	_, err = store.WriteTraceBatch(context.Background(), map[string]string{
		"shell.last_file_dir": `D:\LocalOnly`,
		"demo.last_path":      `C:\LocalFile.txt`,
		"demo.workdir_alpha":  `D:\AlphaRepo`,
		"demo.tab":            "b",
		"demo.filter_old":     "stale",
	}, 1000)
	if err != nil {
		t.Fatalf("WriteTraceBatch failed: %v", err)
	}

	portable := store.PortableTraceSnapshot()
	if _, leaked := portable["shell.last_file_dir"]; leaked {
		t.Fatal("core non-portable path leaked into PortableTraceSnapshot")
	}
	if _, leaked := portable["demo.last_path"]; leaked {
		t.Fatal("module non-portable path leaked into PortableTraceSnapshot")
	}
	if _, leaked := portable["demo.workdir_alpha"]; leaked {
		t.Fatal("module non-portable prefix path leaked into PortableTraceSnapshot")
	}
	if portable["demo.tab"] != "b" || portable["demo.filter_old"] != "stale" {
		t.Fatalf("expected portable keys preserved, got %#v", portable)
	}

	// ReplacePortableTrace 应保留本机非便携键与非便携动态前缀、复位未包含的静态键、清除旧动态键并写入新便携键
	replaced, err := store.ReplacePortableTrace(context.Background(), map[string]string{
		"shell.last_file_dir": `Z:\Foreign`,
		"demo.last_path":      `Z:\Foreign.txt`,
		"demo.workdir_alpha":  `Z:\ForeignAlpha`,
		"demo.filter_new":     "fresh",
	}, 2000)
	if err != nil {
		t.Fatalf("ReplacePortableTrace failed: %v", err)
	}
	if replaced["shell.last_file_dir"] != `D:\LocalOnly` || replaced["demo.last_path"] != `C:\LocalFile.txt` || replaced["demo.workdir_alpha"] != `D:\AlphaRepo` {
		t.Fatalf("non-portable local paths must be preserved during replace, got %#v", replaced)
	}
	if replaced["demo.tab"] != "a" {
		t.Fatalf("missing static key should reset to default 'a', got %q", replaced["demo.tab"])
	}
	if _, exists := replaced["demo.filter_old"]; exists {
		t.Fatalf("stale dynamic key should be cleared during replace: %#v", replaced)
	}
	if replaced["demo.filter_new"] != "fresh" {
		t.Fatalf("new dynamic key missing after replace: %#v", replaced)
	}
}
