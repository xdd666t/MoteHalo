package platform

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestSafeStorageCBCVectorsAndRoundtrip(t *testing.T) {
	// Chromium Linux v10 已知公开向量：PBKDF2-HMAC-SHA1("peanuts", "saltysalt", 1, 16)
	peanutsKey, err := DeriveSafeStorageCBCKey("peanuts", 1)
	if err != nil {
		t.Fatalf("DeriveSafeStorageCBCKey(peanuts): %v", err)
	}
	if got := hex.EncodeToString(peanutsKey); got != "fd621fe5a2b402539dfa147ca9272778" {
		t.Fatalf("unexpected peanuts key vector: %s", got)
	}

	emptyKey, err := DeriveSafeStorageCBCKey("", 1)
	if err != nil {
		t.Fatalf("DeriveSafeStorageCBCKey(empty): %v", err)
	}
	if got := hex.EncodeToString(emptyKey); got != "d0d0ec9c7d77d43ac54187fa4818d17f" {
		t.Fatalf("unexpected empty key vector: %s", got)
	}

	// macOS v10 (1003 iterations) roundtrip
	macKey, err := DeriveSafeStorageCBCKey("sample-macos-keychain-pass", 1003)
	if err != nil {
		t.Fatalf("DeriveSafeStorageCBCKey(macos): %v", err)
	}
	plain := []byte(`{"accessToken":"secret-session-token","account":"demo@example.com"}`)
	enc, err := EncryptSafeStorageCBC(safeStorageV10Pref, macKey, plain)
	if err != nil {
		t.Fatalf("EncryptSafeStorageCBC: %v", err)
	}
	if !bytes.HasPrefix(enc, safeStorageV10Pref) {
		t.Fatalf("expected v10 prefix")
	}
	dec, err := DecryptSafeStorageCBC(safeStorageV10Pref, macKey, enc)
	if err != nil || !bytes.Equal(dec, plain) {
		t.Fatalf("DecryptSafeStorageCBC mismatch: (%q, %v)", string(dec), err)
	}

	// Wrong key must fail PKCS7 validation
	if _, err := DecryptSafeStorageCBC(safeStorageV10Pref, peanutsKey, enc); err == nil {
		t.Fatalf("expected wrong key decryption to fail")
	}

	// Linux v11 roundtrip
	linuxV11Key, err := DeriveSafeStorageCBCKey("gnome-keyring-secret-value", 1)
	if err != nil {
		t.Fatalf("DeriveSafeStorageCBCKey(linux v11): %v", err)
	}
	encV11, err := EncryptSafeStorageCBC(safeStorageV11Pref, linuxV11Key, plain)
	if err != nil {
		t.Fatalf("EncryptSafeStorageCBC(v11): %v", err)
	}
	decV11, err := DecryptSafeStorageCBC(safeStorageV11Pref, linuxV11Key, encV11)
	if err != nil || !bytes.Equal(decV11, plain) {
		t.Fatalf("DecryptSafeStorageCBC(v11) mismatch: (%q, %v)", string(decV11), err)
	}

	names := extractSafeStorageAppNames("/Users/dev/Library/Application Support/Code - Insiders")
	if len(names) == 0 || names[0] != "Code - Insiders" {
		t.Fatalf("unexpected app names: %+v", names)
	}

	// Explicit app hints must override generated multi-instance folder names (inst_<plat>_<hex>)
	instNames := resolveSafeStorageAppNames("/Users/dev/.motehalo/ai_instances/copilot/inst_copilot_a1b2c3", []string{"Code", "Code - Insiders"})
	if len(instNames) < 2 || instNames[0] != "Code" {
		t.Fatalf("unexpected explicit hint names: %+v", instNames)
	}
	for _, n := range instNames {
		if n == "inst_copilot_a1b2c3" {
			t.Fatalf("instance directory name must not leak into SafeStorage hints: %+v", instNames)
		}
	}
}

func TestDecodeMacOSSecurityPasswordAndWriteMode(t *testing.T) {
	// 1. 0x-prefixed hex (arbitrary bytes)
	if got := decodeMacOSSecurityPassword("0x7b2261223a317d\n"); string(got) != `{"a":1}` {
		t.Fatalf("0x hex decode failed: %q", string(got))
	}
	// 2. Unprefixed lowercase hex produced by `security -w` for multiline JSON
	multilineJSON := "{\n  \"tokens\": {\n    \"access_token\": \"tok_123\"\n  }\n}\n"
	if got := decodeMacOSSecurityPassword(hex.EncodeToString([]byte(multilineJSON)) + "\n"); string(got) != multilineJSON {
		t.Fatalf("unprefixed multiline JSON hex decode failed: got=%q want=%q", string(got), multilineJSON)
	}
	// 3. Unprefixed lowercase hex for non-ASCII UTF-8
	utf8Secret := `{"name":"中文测试"}`
	if got := decodeMacOSSecurityPassword(hex.EncodeToString([]byte(utf8Secret))); string(got) != utf8Secret {
		t.Fatalf("unprefixed UTF-8 hex decode failed: got=%q want=%q", string(got), utf8Secret)
	}
	// 4. Plain ASCII hex API token must NOT be falsely hex-decoded
	asciiHexToken := "deadbeef0123456789abcdef01234567"
	if got := decodeMacOSSecurityPassword(asciiHexToken + "\n"); string(got) != asciiHexToken {
		t.Fatalf("ASCII hex token was falsely decoded: %q", string(got))
	}
	// 5. Write mode selection
	if shouldUseMacOSKeychainHexWrite([]byte("simple-ascii-token-123")) {
		t.Fatalf("simple ASCII should use -w")
	}
	if !shouldUseMacOSKeychainHexWrite([]byte(multilineJSON)) {
		t.Fatalf("multiline JSON should use -X hex")
	}
	if !shouldUseMacOSKeychainHexWrite([]byte{0x00, 0x01, 0xfe}) {
		t.Fatalf("binary secret should use -X hex")
	}
}
