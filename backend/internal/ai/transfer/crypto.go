package transfer

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
	"motehalo/backend/internal/core/i18n"
)

const (
	EncryptedEnvelopeFormatV2       = "motehalo-ai-encrypted-v2"
	legacyEncryptedEnvelopeFormatV2 = "mote-ai-encrypted-v2"
	pbkdf2Iterations                = 200_000
	maxZipTotalBytes                = 64 * 1024 * 1024
	maxZipEntries                   = 256
	maxZipEntryBytes                = 32 * 1024 * 1024
)

type EncryptedEnvelopeV2 struct {
	Format      string `json:"format"`
	KDF         string `json:"kdf"`
	Cipher      string `json:"cipher"`
	Compression string `json:"compression,omitempty"`
	Iterations  int    `json:"iterations"`
	Salt        string `json:"salt"`
	Nonce       string `json:"nonce"`
	Ciphertext  string `json:"ciphertext"`
	ExportedAt  string `json:"exportedAt"`
}

func SealWithPassphrase(plain []byte, passphrase string) ([]byte, error) {
	return sealWithPassphraseIters(plain, passphrase, pbkdf2Iterations)
}

func sealWithPassphraseIters(plain []byte, passphrase string, iters int) ([]byte, error) {
	if iters <= 0 {
		iters = pbkdf2Iterations
	}
	pass := strings.TrimSpace(passphrase)
	if len(pass) < 6 {
		return nil, errors.New(i18n.T("ai.transfer.passphraseTooShort"))
	}
	var gzBuf bytes.Buffer
	gzw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gzw.Write(plain); err != nil {
		_ = gzw.Close()
		return nil, err
	}
	if err := gzw.Close(); err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	nonce := make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	key := pbkdf2.Key([]byte(pass), salt, iters, 32, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ct := aead.Seal(nil, nonce, gzBuf.Bytes(), nil)
	env := EncryptedEnvelopeV2{
		Format:      EncryptedEnvelopeFormatV2,
		KDF:         "PBKDF2-SHA256",
		Cipher:      "AES-256-GCM",
		Compression: "gzip",
		Iterations:  iters,
		Salt:        base64.StdEncoding.EncodeToString(salt),
		Nonce:       base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:  base64.StdEncoding.EncodeToString(ct),
		ExportedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	return json.Marshal(env)
}

func TryOpenEncryptedEnvelope(raw []byte, passphrase string) (plain []byte, isEncrypted bool, needsPass bool, err error) {
	var env EncryptedEnvelopeV2
	if json.Unmarshal(raw, &env) != nil ||
		(env.Format != EncryptedEnvelopeFormatV2 && env.Format != legacyEncryptedEnvelopeFormatV2) ||
		env.Ciphertext == "" {
		return nil, false, false, nil
	}
	pass := strings.TrimSpace(passphrase)
	if pass == "" {
		return nil, true, true, nil
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil {
		return nil, true, false, fmt.Errorf("%s", i18n.T("ai.transfer.saltCorrupt", i18n.Vars{"err": err}))
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, true, false, fmt.Errorf("%s", i18n.T("ai.transfer.nonceCorrupt", i18n.Vars{"err": err}))
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, true, false, fmt.Errorf("%s", i18n.T("ai.transfer.ciphertextCorrupt", i18n.Vars{"err": err}))
	}
	iters := env.Iterations
	if iters <= 0 {
		iters = pbkdf2Iterations
	}
	key := pbkdf2.Key([]byte(pass), salt, iters, 32, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, true, false, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, true, false, err
	}
	dec, err := aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, true, false, errors.New(i18n.T("ai.transfer.wrongPassphrase"))
	}
	if strings.EqualFold(env.Compression, "gzip") {
		gzr, gErr := gzip.NewReader(bytes.NewReader(dec))
		if gErr != nil {
			return nil, true, false, gErr
		}
		defer gzr.Close()
		unpacked, rErr := io.ReadAll(io.LimitReader(gzr, maxZipTotalBytes))
		if rErr != nil {
			return nil, true, false, rErr
		}
		return unpacked, true, false, nil
	}
	return dec, true, false, nil
}

func isZipMagic(data []byte) bool {
	return len(data) >= 4 && data[0] == 0x50 && data[1] == 0x4B && (data[2] == 0x03 || data[2] == 0x05 || data[2] == 0x07)
}

type zipJSONEntry struct {
	Name string
	Raw  []byte
}

func readZipJSONEntries(data []byte) ([]zipJSONEntry, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipInvalid", i18n.Vars{"err": err}))
	}
	if len(zr.File) > maxZipEntries {
		return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipTooManyEntries", i18n.Vars{"got": len(zr.File), "max": maxZipEntries}))
	}
	var total int64
	out := make([]zipJSONEntry, 0, len(zr.File))
	for _, f := range zr.File {
		cleanName := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(cleanName, "/") || strings.HasPrefix(cleanName, "..") || strings.Contains(cleanName, "../") {
			return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipPathTraversal", i18n.Vars{"name": f.Name}))
		}
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(cleanName), ".json") {
			continue
		}
		if f.UncompressedSize64 > maxZipEntryBytes {
			return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipEntryTooLarge", i18n.Vars{"name": cleanName}))
		}
		rc, oErr := f.Open()
		if oErr != nil {
			return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipOpenEntryErr", i18n.Vars{"name": cleanName, "err": oErr}))
		}
		buf, rErr := io.ReadAll(io.LimitReader(rc, maxZipEntryBytes+1))
		_ = rc.Close()
		if rErr != nil {
			return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipReadEntryErr", i18n.Vars{"name": cleanName, "err": rErr}))
		}
		if int64(len(buf)) > maxZipEntryBytes {
			return nil, fmt.Errorf("%s", i18n.T("ai.transfer.zipEntryDecompTooLarge", i18n.Vars{"name": cleanName}))
		}
		total += int64(len(buf))
		if total > maxZipTotalBytes {
			return nil, errors.New(i18n.T("ai.transfer.zipTotalTooLarge"))
		}
		out = append(out, zipJSONEntry{Name: cleanName, Raw: buf})
	}
	return out, nil
}
