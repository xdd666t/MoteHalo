package hostenv

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/core/platform"
)

func TestVSCodeItemsAndSecretStorageRoundtrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := VSCodeStateDBPath(dir)

	if err := WriteVSCodeItems(dbPath, map[string]string{"demo.key": "demo-val"}); err != nil {
		t.Fatalf("WriteVSCodeItems failed: %v", err)
	}
	got, ok, err := ReadVSCodeItem(dbPath, "demo.key")
	if err != nil || !ok || got != "demo-val" {
		t.Fatalf("ReadVSCodeItem mismatch: got=%q ok=%v err=%v", got, ok, err)
	}

	if !platform.SupportsDPAPI() {
		return
	}
	rawKey := []byte("abcdef0123456789abcdef0123456789")
	dpapiBlob, err := platform.DPAPIProtect(rawKey)
	if err != nil {
		t.Fatalf("DPAPIProtect failed: %v", err)
	}
	encKey := base64.StdEncoding.EncodeToString(append([]byte("DPAPI"), dpapiBlob...))
	lsRaw, _ := json.Marshal(map[string]any{"os_crypt": map[string]any{"encrypted_key": encKey}})
	if err = os.WriteFile(filepath.Join(dir, "Local State"), lsRaw, 0o600); err != nil {
		t.Fatalf("write Local State failed: %v", err)
	}

	secretPlain := `{"token":"tok_123","user":"alice"}`
	if err = WriteVSCodeSecretStorage(dir, "demo.ext", "auth.session", secretPlain); err != nil {
		t.Fatalf("WriteVSCodeSecretStorage failed: %v", err)
	}
	dec, ok, err := ReadVSCodeSecretStorage(dir, "demo.ext", "auth.session")
	if err != nil || !ok || dec != secretPlain {
		t.Fatalf("ReadVSCodeSecretStorage mismatch: dec=%q ok=%v err=%v", dec, ok, err)
	}
}

func TestDeleteVSCodeItemsByPrefix(t *testing.T) {
	dir := t.TempDir()
	dbPath := VSCodeStateDBPath(dir)
	if err := WriteVSCodeItems(dbPath, map[string]string{
		"windsurf_auth-old@example.com":        "[]",
		"windsurf_auth-old@example.com-usages": "[]",
		"windsurfAuthStatus":                   "keep",
	}); err != nil {
		t.Fatalf("WriteVSCodeItems failed: %v", err)
	}
	if err := DeleteVSCodeItemsByPrefix(dbPath, "windsurf_auth-"); err != nil {
		t.Fatalf("DeleteVSCodeItemsByPrefix failed: %v", err)
	}
	if _, ok, _ := ReadVSCodeItem(dbPath, "windsurf_auth-old@example.com"); ok {
		t.Fatalf("expected windsurf_auth-old@example.com deleted")
	}
	if _, ok, _ := ReadVSCodeItem(dbPath, "windsurf_auth-old@example.com-usages"); ok {
		t.Fatalf("expected windsurf_auth-old@example.com-usages deleted")
	}
	if got, ok, err := ReadVSCodeItem(dbPath, "windsurfAuthStatus"); err != nil || !ok || got != "keep" {
		t.Fatalf("expected unrelated key preserved, got=%q ok=%v err=%v", got, ok, err)
	}
}
