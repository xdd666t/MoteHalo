package webdav

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/webdav/locales"
)

const (
	webdavManifestFormat        = "motehalo-webdav-sync-v1"
	legacyWebdavManifestFormat  = "mote-webdav-sync-v1"
	webdavBundleFormat          = "motehalo-sync-bundle-v1"
	webdavEnvelopeFormat        = "motehalo-encrypted-backup-v1"
	manifestEntryName           = "manifest.json"
	encryptedPayloadEntry       = "payload.motehalo.enc"
	legacyEncryptedPayloadEntry = "payload.mote.enc"
	maxArchiveEntries           = 32
	maxArchiveEntryBytes        = 32 * 1024 * 1024
	maxArchiveTotalBytes        = 64 * 1024 * 1024

	// 二进制加密信封帧格式（零 Base64 膨胀）：
	// Magic(8B="MTHLENC1" | 旧版兼容 "MOTEENC1") | Version(1B=1) | Flags(1B: bit0=gzip) | Iterations(4B BE) | Salt(16B) | Nonce(12B) | Ciphertext(...)
	binaryEnvelopeMagic       = "MTHLENC1"
	legacyBinaryEnvelopeMagic = "MOTEENC1"
	binaryEnvelopeVersion     = byte(1)
	binaryEnvelopeFlagGzip    = byte(1 << 0)
	binaryEnvelopeSaltLen     = 16
	binaryEnvelopeNonceLen    = 12
	binaryEnvelopeHeaderSize  = 8 + 1 + 1 + 4 + binaryEnvelopeSaltLen + binaryEnvelopeNonceLen
)

type encryptedEnvelope struct {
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

func encodeBinaryEnvelope(flags byte, iterations int, salt, nonce, ciphertext []byte) ([]byte, error) {
	if len(salt) != binaryEnvelopeSaltLen || len(nonce) != binaryEnvelopeNonceLen {
		return nil, errors.New(i18n.T("webdav.badCryptoParamsLen"))
	}
	if iterations <= 0 {
		return nil, errors.New(i18n.T("webdav.invalidIterations"))
	}
	out := make([]byte, binaryEnvelopeHeaderSize+len(ciphertext))
	copy(out[0:8], binaryEnvelopeMagic)
	out[8] = binaryEnvelopeVersion
	out[9] = flags
	binary.BigEndian.PutUint32(out[10:14], uint32(iterations))
	copy(out[14:30], salt)
	copy(out[30:42], nonce)
	copy(out[42:], ciphertext)
	return out, nil
}

func decodeBinaryEnvelope(raw []byte) (flags byte, iterations int, salt, nonce, ciphertext []byte, err error) {
	if len(raw) < binaryEnvelopeHeaderSize+16 {
		return 0, 0, nil, nil, nil, errors.New(i18n.T("webdav.payloadIncomplete"))
	}
	magic := string(raw[0:8])
	if magic != binaryEnvelopeMagic && magic != legacyBinaryEnvelopeMagic {
		return 0, 0, nil, nil, nil, errors.New(i18n.T("webdav.badPayloadMagic"))
	}
	if raw[8] != binaryEnvelopeVersion {
		return 0, 0, nil, nil, nil, fmt.Errorf("%s", i18n.T("webdav.badPayloadVersion", raw[8]))
	}
	flags = raw[9]
	iterations = int(binary.BigEndian.Uint32(raw[10:14]))
	if iterations <= 0 {
		return 0, 0, nil, nil, nil, errors.New(i18n.T("webdav.badPayloadKDF"))
	}
	salt = raw[14:30]
	nonce = raw[30:42]
	ciphertext = raw[42:]
	return flags, iterations, salt, nonce, ciphertext, nil
}

var volatileFingerprintKeys = map[string]struct{}{
	"quota":           {},
	"lastRefreshedAt": {},
	"lastUsedAt":      {},
	"lastSwitchedAt":  {},
	"lastRunAt":       {},
	"lastStatus":      {},
	"lastSummary":     {},
}

func stripVolatileFields(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			if _, skip := volatileFingerprintKeys[k]; skip {
				continue
			}
			out[k] = stripVolatileFields(val)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, el := range typed {
			out[i] = stripVolatileFields(el)
		}
		return out
	default:
		return v
	}
}

// ComputePortableFingerprint 对核心可移植数据做去噪规范化并计算 SHA-256 指纹，用于 24h 自动同步去重跳过。
func ComputePortableFingerprint(data PortableData) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	var generic any
	if err = json.Unmarshal(raw, &generic); err != nil {
		return "", err
	}
	cleaned := stripVolatileFields(generic)
	canonical, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// PackEncryptedArchive 先对紧凑 JSON 执行 gzip-9 压缩，再用 PBKDF2+AES-256-GCM 加密为紧凑二进制载荷，封装为受控 .enc.zip 归档。
func PackEncryptedArchive(bundle SyncBundle, stats ManifestStats, passphrase string) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New(i18n.T("webdav.missingSyncPassphrase"))
	}
	if bundle.Format == "" {
		bundle.Format = webdavBundleFormat
	}
	if bundle.Version == "" {
		bundle.Version = foundation.AppVersion()
	}
	plainBytes, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	compressed, err := persistence.GzipCompress(plainBytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("webdav.compressFailed"), err)
	}
	salt, nonce, ct, iters, encErr := persistence.EncryptBytesWithPassphrase(passphrase, compressed)
	if encErr != nil {
		return nil, encErr
	}
	payloadBin, err := encodeBinaryEnvelope(binaryEnvelopeFlagGzip, iters, salt, nonce, ct)
	if err != nil {
		return nil, err
	}

	manifest := Manifest{
		Format:      webdavManifestFormat,
		AppVersion:  bundle.Version,
		CreatedAt:   bundle.ExportedAt,
		CreatedAtMs: bundle.ExportedMs,
		DeviceName:  bundle.DeviceName,
		Encrypted:   true,
		KDF:         "PBKDF2-SHA256",
		Cipher:      "AES-256-GCM",
		Compression: "gzip",
		Iterations:  iters,
		Fingerprint: bundle.Fingerprint,
		Stats:       stats,
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	mw, err := zw.CreateHeader(&zip.FileHeader{
		Name:     manifestEntryName,
		Method:   zip.Deflate,
		Modified: time.UnixMilli(bundle.ExportedMs),
	})
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err = mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		return nil, err
	}

	// 二进制密文已是高熵随机字节，采用 Store 避免无意义的二次 Deflate 开销。
	pw, err := zw.CreateHeader(&zip.FileHeader{
		Name:     encryptedPayloadEntry,
		Method:   zip.Store,
		Modified: time.UnixMilli(bundle.ExportedMs),
	})
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err = pw.Write(payloadBin); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err = zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// InspectArchive 安全校验 ZIP 结构（防 Zip-Slip / Zip-Bomb），免密读取脱敏 Manifest 并提取加密信封。
func InspectArchive(zipBytes []byte) (Manifest, []byte, error) {
	if int64(len(zipBytes)) == 0 {
		return Manifest{}, nil, errors.New(i18n.T("webdav.archiveEmpty"))
	}
	if int64(len(zipBytes)) > maxArchiveTotalBytes {
		return Manifest{}, nil, errors.New(i18n.T("webdav.archiveTooLarge"))
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("%s: %w", i18n.T("webdav.archiveCorrupted"), err)
	}
	if len(zr.File) > maxArchiveEntries {
		return Manifest{}, nil, errors.New(i18n.T("webdav.archiveTooManyEntries"))
	}

	var (
		manifestRaw []byte
		envRaw      []byte
		totalRead   int64
	)
	for _, f := range zr.File {
		cleanName := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(cleanName, "/") || strings.HasPrefix(cleanName, "..") || strings.Contains(cleanName, "/..") {
			return Manifest{}, nil, fmt.Errorf("%s", i18n.T("webdav.illegalArchivePath", f.Name))
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if cleanName != manifestEntryName && cleanName != encryptedPayloadEntry && cleanName != legacyEncryptedPayloadEntry {
			continue
		}
		rc, openErr := f.Open()
		if openErr != nil {
			return Manifest{}, nil, openErr
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxArchiveEntryBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return Manifest{}, nil, readErr
		}
		if int64(len(data)) > maxArchiveEntryBytes {
			return Manifest{}, nil, fmt.Errorf("%s", i18n.T("webdav.entryTooLarge", cleanName))
		}
		totalRead += int64(len(data))
		if totalRead > maxArchiveTotalBytes {
			return Manifest{}, nil, errors.New(i18n.T("webdav.extractedTooLarge"))
		}
		if cleanName == manifestEntryName {
			manifestRaw = data
		} else if cleanName == encryptedPayloadEntry || cleanName == legacyEncryptedPayloadEntry {
			envRaw = data
		}
	}

	if len(manifestRaw) == 0 || len(envRaw) == 0 {
		return Manifest{}, nil, errors.New(i18n.T("webdav.missingManifestOrPayload"))
	}
	var man Manifest
	if err = json.Unmarshal(manifestRaw, &man); err != nil {
		return Manifest{}, nil, fmt.Errorf("%s: %w", i18n.T("webdav.parseManifestFailed"), err)
	}
	if man.Format != webdavManifestFormat && man.Format != legacyWebdavManifestFormat {
		return Manifest{}, nil, fmt.Errorf("%s", i18n.T("webdav.unsupportedSnapshotFormat", man.Format))
	}
	return man, envRaw, nil
}

// BuildOfflineEnvelopeJSON 将二进制加密载荷转换为离线单文件 HTML 解密器所需的 JSON 信封。
func BuildOfflineEnvelopeJSON(payloadRaw []byte, exportedAt string) ([]byte, error) {
	flags, iters, salt, nonce, ct, err := decodeBinaryEnvelope(payloadRaw)
	if err != nil {
		return nil, err
	}
	compression := ""
	if flags&binaryEnvelopeFlagGzip != 0 {
		compression = "gzip"
	}
	env := encryptedEnvelope{
		Format:      webdavEnvelopeFormat,
		KDF:         "PBKDF2-SHA256",
		Cipher:      "AES-256-GCM",
		Compression: compression,
		Iterations:  iters,
		Salt:        base64.StdEncoding.EncodeToString(salt),
		Nonce:       base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:  base64.StdEncoding.EncodeToString(ct),
		ExportedAt:  exportedAt,
	}
	return json.Marshal(env)
}

// DecryptArchivePayload 用主密码解密二进制归档载荷，自动执行 gzip 解压并还原 SyncBundle。
func DecryptArchivePayload(payloadRaw []byte, passphrase string) (SyncBundle, error) {
	if strings.TrimSpace(passphrase) == "" {
		return SyncBundle{}, errors.New(i18n.T("webdav.enterDecryptPassphrase"))
	}
	flags, iters, salt, nonce, ct, err := decodeBinaryEnvelope(payloadRaw)
	if err != nil {
		return SyncBundle{}, fmt.Errorf("%s: %w", i18n.T("webdav.parsePayloadFailed"), err)
	}
	plain, err := persistence.DecryptBytesWithPassphrase(passphrase, salt, nonce, ct, iters)
	if err != nil {
		return SyncBundle{}, errors.New(i18n.T("webdav.decryptFailed"))
	}
	if flags&binaryEnvelopeFlagGzip != 0 {
		plain, err = persistence.GzipDecompress(plain, maxArchiveEntryBytes)
		if err != nil {
			return SyncBundle{}, fmt.Errorf("%s: %w", i18n.T("webdav.decompressFailed"), err)
		}
	}
	var bundle SyncBundle
	if err = json.Unmarshal(plain, &bundle); err != nil {
		return SyncBundle{}, fmt.Errorf("%s: %w", i18n.T("webdav.parseBundleFailed"), err)
	}
	return bundle, nil
}
