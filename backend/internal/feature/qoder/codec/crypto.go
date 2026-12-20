package codec

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

const CLIMachineFile = "machine_id"

func EncryptSafeStorage(dataRoot string, ch string, plaintext []byte) ([]byte, error) {
	hints := SpecForChannel(ch).SafeStorageHints
	enc, err := platform.EncryptElectronSafeStorageForApp(dataRoot, hints, plaintext)
	if err != nil {
		return nil, err
	}
	dec, err := platform.DecryptElectronSafeStorageForApp(dataRoot, hints, enc)
	if err != nil || !bytes.Equal(dec, plaintext) {
		return nil, errors.New("QODER_NATIVE_ROUNDTRIP_FAILED")
	}
	return enc, nil
}

func EncryptV10WithKey(aesKey, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, 3+len(nonce)+len(ct))
	out = append(out, []byte("v10")...)
	out = append(out, nonce...)
	out = append(out, ct...)
	dec, err := DecryptV10WithKey(aesKey, out)
	if err != nil || !bytes.Equal(dec, plaintext) {
		return nil, errors.New("QODER_NATIVE_ROUNDTRIP_FAILED")
	}
	return out, nil
}

func DecryptV10WithKey(aesKey, encrypted []byte) ([]byte, error) {
	if len(encrypted) < 31 || string(encrypted[:3]) != "v10" {
		return nil, errors.New(i18n.T("qoder.invalidV10Cipher"))
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, encrypted[3:15], encrypted[15:], nil)
}

func DecryptCLIBytes(cliDir string, raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New(i18n.T("qoder.emptyCLICredFile"))
	}
	if trimmed[0] == '{' {
		return trimmed, nil
	}
	midBytes, err := os.ReadFile(filepath.Join(cliDir, CLIMachineFile))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("qoder.readCLIMachineIDFailed"), err)
	}
	mid := strings.TrimSpace(string(midBytes))
	if len(mid) < 16 {
		return nil, errors.New("QODER_NATIVE_MACHINE_ID_INVALID")
	}
	key := []byte(mid[:16])
	ct, err := base64.StdEncoding.DecodeString(string(trimmed))
	if err != nil || len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("QODER_NATIVE_ENVELOPE_INVALID")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, key).CryptBlocks(plain, ct)
	unpadded, ok := hostenv.PKCS7Unpad(plain, aes.BlockSize)
	if !ok {
		return nil, errors.New("QODER_NATIVE_DECRYPT_FAILED")
	}
	return unpadded, nil
}

func EncryptCLIBytes(cliDir string, plaintext []byte) ([]byte, error) {
	if err := os.MkdirAll(cliDir, 0o700); err != nil {
		return nil, err
	}
	midPath := filepath.Join(cliDir, CLIMachineFile)
	midBytes, err := os.ReadFile(midPath)
	if err != nil {
		newMid := spi.RandomUUIDv4()
		if wErr := persistence.AtomicWriteFile(midPath, []byte(newMid), 0o600); wErr != nil {
			return nil, wErr
		}
		midBytes = []byte(newMid)
	}
	mid := strings.TrimSpace(string(midBytes))
	if len(mid) < 16 {
		return nil, errors.New("QODER_NATIVE_MACHINE_ID_INVALID")
	}
	key := []byte(mid[:16])
	padded := hostenv.PKCS7Pad(plaintext, aes.BlockSize)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, key).CryptBlocks(ct, padded)
	encoded := []byte(base64.StdEncoding.EncodeToString(ct))
	if dec, dErr := DecryptCLIBytes(cliDir, encoded); dErr != nil || !bytes.Equal(dec, plaintext) {
		return nil, errors.New("QODER_NATIVE_ROUNDTRIP_FAILED")
	}
	return encoded, nil
}

func ReadIDESecretJSON(db *sql.DB, ideRoot, key string) map[string]any {
	var val string
	if err := db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, key).Scan(&val); err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(val), &m) != nil || m == nil {
		return nil
	}
	if m["type"] != "Buffer" {
		return m
	}
	arr, ok := m["data"].([]any)
	if !ok {
		return nil
	}
	buf := make([]byte, 0, len(arr))
	for _, x := range arr {
		if f, ok := x.(float64); ok {
			buf = append(buf, byte(f))
		}
	}
	dec, err := platform.DecryptElectronSafeStorage(ideRoot, buf)
	if err != nil {
		return nil
	}
	var inner map[string]any
	if json.Unmarshal(dec, &inner) == nil {
		return inner
	}
	return nil
}
