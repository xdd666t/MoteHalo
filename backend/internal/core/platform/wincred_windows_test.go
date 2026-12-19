//go:build windows

package platform

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIProtectAndUnprotectRoundtrip(t *testing.T) {
	if !SupportsDPAPI() {
		t.Fatal("expected SupportsDPAPI() == true on Windows")
	}
	plain := []byte("0123456789abcdef0123456789abcdef")
	blob, err := DPAPIProtect(plain)
	if err != nil {
		t.Fatalf("DPAPIProtect failed: %v", err)
	}
	if bytes.Equal(blob, plain) || bytes.Contains(blob, plain) {
		t.Fatal("DPAPI blob unexpectedly contains plaintext")
	}
	got, err := DPAPIUnprotect(blob)
	if err != nil {
		t.Fatalf("DPAPIUnprotect failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("DPAPI roundtrip mismatch: got %x, want %x", got, plain)
	}
}

func TestDPAPIWithEntropyRejectsWrongEntropyAndTampering(t *testing.T) {
	plain := []byte("super-secret-master-key-32bytes!")
	entropy := []byte("motehalo:test-entropy:v1")

	blob, err := DPAPIProtectWithEntropy(plain, entropy, "MoteHalo Test Key")
	if err != nil {
		t.Fatalf("DPAPIProtectWithEntropy failed: %v", err)
	}

	got, err := DPAPIUnprotectWithEntropy(blob, entropy)
	if err != nil {
		t.Fatalf("DPAPIUnprotectWithEntropy failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("entropy roundtrip mismatch")
	}

	if _, wrongErr := DPAPIUnprotectWithEntropy(blob, []byte("motehalo:wrong-entropy")); wrongErr == nil {
		t.Fatal("expected wrong entropy to fail DPAPI unprotect")
	}
	if _, noEntropyErr := DPAPIUnprotect(blob); noEntropyErr == nil {
		t.Fatal("expected missing entropy to fail DPAPI unprotect")
	}

	tampered := append([]byte(nil), blob...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, tamperErr := DPAPIUnprotectWithEntropy(tampered, entropy); tamperErr == nil {
		t.Fatal("expected tampered DPAPI blob to fail unprotect")
	}
}

func TestElectronSafeStorageEncryptDecryptRoundtrip(t *testing.T) {
	dir := t.TempDir()
	rawKey := []byte("0123456789abcdef0123456789abcdef")
	dpapiBlob, err := DPAPIProtect(rawKey)
	if err != nil {
		t.Fatalf("DPAPIProtect key failed: %v", err)
	}
	encKey := base64.StdEncoding.EncodeToString(append([]byte("DPAPI"), dpapiBlob...))
	localState, _ := json.Marshal(map[string]any{
		"os_crypt": map[string]any{"encrypted_key": encKey},
	})
	if err = os.WriteFile(filepath.Join(dir, "Local State"), localState, 0o600); err != nil {
		t.Fatalf("write Local State failed: %v", err)
	}

	plain := []byte(`[{"id":"sess_1","accessToken":"gho_secret_token"}]`)
	sealed, err := EncryptElectronSafeStorage(dir, plain)
	if err != nil {
		t.Fatalf("EncryptElectronSafeStorage failed: %v", err)
	}
	if !bytes.HasPrefix(sealed, []byte("v10")) {
		t.Fatalf("expected v10 prefix, got %q", string(sealed[:3]))
	}
	opened, err := DecryptElectronSafeStorage(dir, sealed)
	if err != nil {
		t.Fatalf("DecryptElectronSafeStorage failed: %v", err)
	}
	if !bytes.Equal(opened, plain) {
		t.Fatalf("roundtrip mismatch: got %q want %q", opened, plain)
	}
}
