package persistence

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

const (
	vaultPrefix              = "enc:v1:"
	vaultDPAPIKeyPrefix      = "dpapi:v1:"
	vaultKeychainKeyPrefix   = "keychain:v1:"
	vaultLibsecretKeyPrefix  = "libsecret:v1:"
	vaultKeyLen              = 32
	vaultPBKDF2Iters         = 210_000
	vaultSaltLen             = 16
	vaultDPAPIDescription    = "MoteHalo SecretVault Master Key"
	vaultProtectionDPAPI     = "windows-dpapi"
	vaultProtectionKeychain  = "macos-keychain"
	vaultProtectionLibsecret = "linux-libsecret"
	vaultProtectionFileOnly  = "file-0600"
)

var (
	vaultDPAPIEntropy       = []byte("motehalo:secret-vault:v1")
	legacyVaultDPAPIEntropy = []byte("mote:secret-vault:v1")
)

// v1 持久化账号去重指纹协议固定域盐（不可变更，确保旧版 SQLite 既有指纹完全兼容）。
const vaultFingerprintDomainSalt = "mote:vault-fp:v1:"

// SecretVault 使用本机 256-bit 随机主密钥对敏感 API Key / OAuth Token 进行 AES-256-GCM 静态加密。
// 在 Windows 上，主密钥文件 vault.key 通过 Windows DPAPI（CurrentUser + 应用独立熵）加密保护。
type SecretVault struct {
	key            []byte
	aead           cipher.AEAD
	fpKey          []byte
	protectionMode string
}

func newSecretVault(key []byte, protectionMode string) (*SecretVault, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	fpSum := sha256.Sum256(append([]byte(vaultFingerprintDomainSalt), key...))
	fpKey := make([]byte, len(fpSum))
	copy(fpKey, fpSum[:])
	return &SecretVault{
		key:            key,
		aead:           gcm,
		fpKey:          fpKey,
		protectionMode: protectionMode,
	}, nil
}

func (v *SecretVault) getAEAD() (cipher.AEAD, error) {
	if v == nil {
		return nil, errors.New(i18n.T("core.persistence.vaultNotInitialized"))
	}
	if v.aead != nil {
		return v.aead, nil
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Fingerprint 使用与加密密钥域分离的派生密钥计算不可逆 128-bit HMAC-SHA256 指纹，供高频对账零解密比对。
func (v *SecretVault) Fingerprint(parts ...string) string {
	if v == nil || len(parts) == 0 {
		return ""
	}
	k := v.fpKey
	if len(k) == 0 {
		sum := sha256.Sum256(append([]byte(vaultFingerprintDomainSalt), v.key...))
		k = sum[:]
	}
	mac := hmac.New(sha256.New, k)
	var lenBuf [4]byte
	for _, p := range parts {
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(p)))
		_, _ = mac.Write(lenBuf[:])
		_, _ = mac.Write([]byte(p))
	}
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// ProtectionMode 返回当前主密钥落盘保护模式（"windows-dpapi" / "macos-keychain" / "linux-libsecret"，无密钥环或禁用时降级为 "file-0600"）。
func (v *SecretVault) ProtectionMode() string {
	if v == nil {
		return ""
	}
	return v.protectionMode
}

// IsDPAPIProtected 报告当前主密钥是否由 Windows DPAPI 当前用户上下文保护。
func (v *SecretVault) IsDPAPIProtected() bool {
	return v != nil && v.protectionMode == vaultProtectionDPAPI
}

// IsOSProtected 报告当前主密钥是否由操作系统级凭据库（DPAPI / macOS Keychain / Linux Secret Service）保护。
func (v *SecretVault) IsOSProtected() bool {
	if v == nil {
		return false
	}
	return v.protectionMode == vaultProtectionDPAPI ||
		v.protectionMode == vaultProtectionKeychain ||
		v.protectionMode == vaultProtectionLibsecret
}

func vaultKeyringSlotID(keyPath string) string {
	clean, err := filepath.Abs(keyPath)
	if err != nil {
		clean = filepath.Clean(keyPath)
	}
	sum := sha256.Sum256([]byte("motehalo:vault-slot:v1:" + clean))
	return hex.EncodeToString(sum[:12])
}

func vaultKeyringTarget(prefix, slotID string) string {
	if prefix == vaultKeychainKeyPrefix {
		return "MoteHalo SecretVault:" + slotID
	}
	return "motehalo-secret-vault:" + slotID
}

func legacyVaultKeyringTarget(prefix, slotID string) string {
	if prefix == vaultKeychainKeyPrefix {
		return "Mote SecretVault:" + slotID
	}
	return "mote-secret-vault:" + slotID
}

func isOSKeyringDisabledByEnv() bool {
	return os.Getenv("MOTEHALO_DISABLE_OS_KEYRING") == "1" || os.Getenv("MOTE_DISABLE_OS_KEYRING") == "1"
}

func tryWriteVaultKeyOSKeyring(keyPath string, key []byte) (string, bool) {
	if !platform.SupportsOSKeyring() || isOSKeyringDisabledByEnv() {
		return "", false
	}
	mode := platform.OSKeyringMode()
	var prefix string
	switch mode {
	case vaultProtectionKeychain:
		prefix = vaultKeychainKeyPrefix
	case vaultProtectionLibsecret:
		prefix = vaultLibsecretKeyPrefix
	default:
		return "", false
	}
	slotID := vaultKeyringSlotID(keyPath)
	target := vaultKeyringTarget(prefix, slotID)
	credSpec := platform.CredentialSpec{
		Service:       target,
		Account:       "motehalo-vault",
		WindowsTarget: target,
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := platform.WriteCredential(credSpec, []byte(encoded)); err != nil {
		return "", false
	}
	// 写后立即读回验证，避免无头会话假成功导致凭据不可逆丢失
	readBack, found, err := platform.ReadCredential(credSpec)
	if err != nil || !found || strings.TrimSpace(string(readBack)) != encoded {
		return "", false
	}
	if err := AtomicWriteFile(keyPath, []byte(prefix+slotID+"\n"), 0o600); err != nil {
		return "", false
	}
	return mode, true
}

// OpenSecretVault 在数据目录中加载或初始化本机加密主密钥（Windows 用 DPAPI、macOS 用 Keychain、Linux 用 Secret Service，无 keyring 时优雅降级 file-0600，绝不静默覆盖损坏密钥）。
func OpenSecretVault(dataDir string) (*SecretVault, error) {
	keyPath := filepath.Join(dataDir, "vault.key")
	raw, err := os.ReadFile(keyPath)
	if err == nil {
		return loadOrMigrateVaultKey(keyPath, raw)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.readMasterKeyFailed"), err)
	}

	key := make([]byte, vaultKeyLen)
	if _, randErr := io.ReadFull(rand.Reader, key); randErr != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.generateMasterKeyFailed"), randErr)
	}
	if platform.SupportsDPAPI() {
		if writeErr := writeVaultKeyDPAPI(keyPath, key); writeErr != nil {
			clear(key)
			return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.persistMasterKeyDPAPIFailed"), writeErr)
		}
		return newSecretVault(key, vaultProtectionDPAPI)
	}
	if mode, ok := tryWriteVaultKeyOSKeyring(keyPath, key); ok {
		return newSecretVault(key, mode)
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	if writeErr := AtomicWriteFile(keyPath, []byte(encoded), 0o600); writeErr != nil {
		clear(key)
		return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.persistMasterKeyFailed"), writeErr)
	}
	return newSecretVault(key, vaultProtectionFileOnly)
}

func loadVaultKeyFromOSKeyring(prefix, mode, slotID string) (*SecretVault, error) {
	cleanSlot := strings.TrimSpace(slotID)
	if cleanSlot == "" {
		return nil, errors.New(i18n.T("core.persistence.vaultKeyMissingSlot"))
	}
	if !platform.SupportsOSKeyring() || platform.OSKeyringMode() != mode {
		return nil, errors.New(i18n.T("core.persistence.vaultKeyKeyringInaccessible", mode))
	}
	target := vaultKeyringTarget(prefix, cleanSlot)
	secret, found, err := platform.ReadCredential(platform.CredentialSpec{
		Service:       target,
		Account:       "motehalo-vault",
		WindowsTarget: target,
	})
	if err != nil || !found || len(secret) == 0 {
		legacyTarget := legacyVaultKeyringTarget(prefix, cleanSlot)
		legacySecret, legacyFound, legacyErr := platform.ReadCredential(platform.CredentialSpec{
			Service:       legacyTarget,
			Account:       "mote-vault",
			WindowsTarget: legacyTarget,
		})
		if legacyErr == nil && legacyFound && len(legacySecret) > 0 {
			secret, found, err = legacySecret, true, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.readKeyringVaultKeyFailed", mode), err)
	}
	if !found || len(secret) == 0 {
		return nil, errors.New(i18n.T("core.persistence.keyringVaultKeyNotFound", mode, cleanSlot))
	}
	key, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(secret)))
	if decErr != nil || len(key) != vaultKeyLen {
		return nil, errors.New(i18n.T("core.persistence.keyringMasterKeyInvalid", mode))
	}
	return newSecretVault(key, mode)
}

func loadOrMigrateVaultKey(keyPath string, raw []byte) (*SecretVault, error) {
	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, vaultDPAPIKeyPrefix) {
		if !platform.SupportsDPAPI() {
			return nil, errors.New(i18n.T("core.persistence.vaultKeyDPAPIUnsupported"))
		}
		blob, decErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(text, vaultDPAPIKeyPrefix))
		if decErr != nil || len(blob) == 0 {
			return nil, errors.New(i18n.T("core.persistence.parseDPAPIVaultKeyFailed"))
		}
		key, unprotErr := platform.DPAPIUnprotectWithEntropy(blob, vaultDPAPIEntropy)
		if unprotErr != nil {
			legacyKey, legacyErr := platform.DPAPIUnprotectWithEntropy(blob, legacyVaultDPAPIEntropy)
			if legacyErr != nil {
				return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.decryptDPAPIVaultKeyFailed"), unprotErr)
			}
			key = legacyKey
			_ = writeVaultKeyDPAPI(keyPath, key)
		}
		if len(key) != vaultKeyLen {
			clear(key)
			return nil, errors.New(i18n.T("core.persistence.decryptedMasterKeyBadLen", len(key)))
		}
		return newSecretVault(key, vaultProtectionDPAPI)
	}
	if strings.HasPrefix(text, vaultKeychainKeyPrefix) {
		return loadVaultKeyFromOSKeyring(vaultKeychainKeyPrefix, vaultProtectionKeychain, strings.TrimPrefix(text, vaultKeychainKeyPrefix))
	}
	if strings.HasPrefix(text, vaultLibsecretKeyPrefix) {
		return loadVaultKeyFromOSKeyring(vaultLibsecretKeyPrefix, vaultProtectionLibsecret, strings.TrimPrefix(text, vaultLibsecretKeyPrefix))
	}

	decoded, decErr := base64.StdEncoding.DecodeString(text)
	if decErr != nil || len(decoded) != vaultKeyLen {
		return nil, errors.New(i18n.T("core.persistence.vaultKeyCorrupted"))
	}
	if platform.SupportsDPAPI() {
		if migErr := writeVaultKeyDPAPI(keyPath, decoded); migErr != nil {
			clear(decoded)
			return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.upgradeVaultKeyDPAPIFailed"), migErr)
		}
		return newSecretVault(decoded, vaultProtectionDPAPI)
	}
	if mode, ok := tryWriteVaultKeyOSKeyring(keyPath, decoded); ok {
		return newSecretVault(decoded, mode)
	}
	return newSecretVault(decoded, vaultProtectionFileOnly)
}

func writeVaultKeyDPAPI(keyPath string, key []byte) error {
	protected, err := platform.DPAPIProtectWithEntropy(key, vaultDPAPIEntropy, vaultDPAPIDescription)
	if err != nil {
		return err
	}
	encoded := vaultDPAPIKeyPrefix + base64.StdEncoding.EncodeToString(protected) + "\n"
	return AtomicWriteFile(keyPath, []byte(encoded), 0o600)
}

// Seal 使用随机 Nonce 对明文执行 AES-256-GCM 认证加密。
func (v *SecretVault) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if strings.HasPrefix(plaintext, vaultPrefix) {
		return plaintext, nil
	}
	gcm, err := v.getAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return vaultPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open 解密 AES-256-GCM 密文；非加密前缀原样返回以兼容只读读取。
func (v *SecretVault) Open(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, vaultPrefix) {
		return ciphertext, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, vaultPrefix))
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("core.persistence.parseCiphertextFailed"), err)
	}
	gcm, err := v.getAEAD()
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New(i18n.T("core.persistence.invalidCiphertextLen"))
	}
	nonce := raw[:gcm.NonceSize()]
	body := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("core.persistence.decryptCredentialFailed"), err)
	}
	return string(plain), nil
}

// GzipCompress 使用最高压缩率（BestCompression）对字节切片执行 gzip 压缩。
func GzipCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err = gw.Write(data); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err = gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GzipDecompress 执行带上限保护（防 Gzip-Bomb）的 gzip 解压；maxBytes <= 0 时默认上限 64 MB。
func GzipDecompress(data []byte, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 64 * 1024 * 1024
	}
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()
	out, err := io.ReadAll(io.LimitReader(gr, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > maxBytes {
		return nil, errors.New(i18n.T("core.persistence.decompressedSizeExceeded"))
	}
	return out, nil
}

// EncryptBytesWithPassphrase 使用 PBKDF2-SHA256 + AES-256-GCM 加密原始字节，返回原始二进制 salt/nonce/ciphertext（零 Base64 膨胀）。
func EncryptBytesWithPassphrase(passphrase string, plaintext []byte) (salt, nonce, ciphertext []byte, iterations int, err error) {
	return encryptBytesWithPassphraseIters(passphrase, plaintext, vaultPBKDF2Iters)
}

func encryptBytesWithPassphraseIters(passphrase string, plaintext []byte, iterations int) (salt, nonce, ciphertext []byte, usedIters int, err error) {
	if iterations <= 0 {
		iterations = vaultPBKDF2Iters
	}
	if strings.TrimSpace(passphrase) == "" {
		return nil, nil, nil, 0, errors.New(i18n.T("core.persistence.emptyEncryptionPassphrase"))
	}
	salt = make([]byte, vaultSaltLen)
	if _, err = io.ReadFull(rand.Reader, salt); err != nil {
		return nil, nil, nil, 0, err
	}
	derivedKey, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, vaultKeyLen)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	block, err := aes.NewCipher(derivedKey)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, nil, 0, err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	return salt, nonce, sealed, iterations, nil
}

// DecryptBytesWithPassphrase 使用 PBKDF2-SHA256 + AES-256-GCM 解密原始二进制密文。
func DecryptBytesWithPassphrase(passphrase string, salt, nonce, ciphertext []byte, iterations int) ([]byte, error) {
	if iterations <= 0 {
		iterations = vaultPBKDF2Iters
	}
	derivedKey, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, vaultKeyLen)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(derivedKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New(i18n.T("core.persistence.invalidNonceLen"))
	}
	return gcm.Open(nil, nonce, ciphertext, nil)
}

// EncryptWithPassphrase 使用 PBKDF2-SHA256 + AES-256-GCM 加密导出快照，返回 Base64 编码的 salt/nonce/ciphertext 供 JSON 信封与离线 HTML 解密器使用。
func EncryptWithPassphrase(passphrase string, plaintext []byte) (saltB64, nonceB64, cipherB64 string, iterations int, err error) {
	salt, nonce, sealed, iters, err := EncryptBytesWithPassphrase(passphrase, plaintext)
	if err != nil {
		return "", "", "", 0, err
	}
	return base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(nonce),
		base64.StdEncoding.EncodeToString(sealed),
		iters,
		nil
}

// DecryptWithPassphrase 使用 PBKDF2-SHA256 + AES-256-GCM 解密 Base64 编码快照。
func DecryptWithPassphrase(passphrase, saltB64, nonceB64, cipherB64 string, iterations int) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil {
		return nil, err
	}
	ciphertext, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		return nil, err
	}
	return DecryptBytesWithPassphrase(passphrase, salt, nonce, ciphertext, iterations)
}
