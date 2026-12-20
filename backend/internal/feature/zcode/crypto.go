package zcode

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

const (
	credentialPrefix         = "enc:v1:"
	credentialV2Prefix       = "enc:v2:"
	credentialKeyringService = "ZCode Credential Encryption"
	credentialSecretFile     = "credential-secret"
)

func zcodePlatformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "darwin"
	case "windows":
		return "win32"
	default:
		return runtime.GOOS
	}
}

func zcodeUsername() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	if u := os.Getenv("USERNAME"); u != "" {
		return u
	}
	return "unknown"
}

func fallbackCredentialSecret(platform, homeDir, username string) string {
	return fmt.Sprintf("zcode-credential-fallback:%s:%s:%s", platform, homeDir, username)
}

func credentialSecretForHome(homeDir string) string {
	if s := os.Getenv("ZCODE_CREDENTIAL_SECRET"); s != "" {
		return s
	}
	return fallbackCredentialSecret(zcodePlatformName(), homeDir, zcodeUsername())
}

func credentialKeyForHome(homeDir string) [32]byte {
	return sha256.Sum256([]byte(credentialSecretForHome(homeDir)))
}

func fallbackCredentialKey(homeDir string) [32]byte {
	return sha256.Sum256([]byte(fallbackCredentialSecret(zcodePlatformName(), homeDir, zcodeUsername())))
}

func encryptPayloadGCM(plain string, key [32]byte) (string, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.initCipherFailed"), err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.initGCMFailed"), err)
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.genNonceFailed"), err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plain), nil)
	if len(sealed) < 16 {
		return "", errors.New(i18n.T("zcode.encryptResultInvalid"))
	}
	ct := sealed[:len(sealed)-16]
	tag := sealed[len(sealed)-16:]
	enc := base64.RawURLEncoding
	return enc.EncodeToString(nonce) + "." + enc.EncodeToString(tag) + "." + enc.EncodeToString(ct), nil
}

func decryptPayloadGCM(payload string, key [32]byte) (string, error) {
	parts := strings.Split(payload, ".")
	if len(parts) != 3 {
		return "", errors.New(i18n.T("zcode.ciphertextFormatInvalid"))
	}
	dec := base64.RawURLEncoding
	nonce, err := dec.DecodeString(parts[0])
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.parseNonceFailed"), err)
	}
	tag, err := dec.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.parseTagFailed"), err)
	}
	ct, err := dec.DecodeString(parts[2])
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.parseCiphertextFailed"), err)
	}
	if len(nonce) != 12 || len(tag) != 16 {
		return "", errors.New(i18n.T("zcode.ciphertextParamsInvalid"))
	}
	combined := make([]byte, 0, len(ct)+len(tag))
	combined = append(combined, ct...)
	combined = append(combined, tag...)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.initDecipherFailed"), err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zcode.initDecryptGCMFailed"), err)
	}
	plain, err := gcm.Open(nil, nonce, combined, nil)
	if err != nil {
		return "", errors.New(i18n.T("zcode.decryptFailedEnvMismatch"))
	}
	return string(plain), nil
}

func encryptCredentialV1(plain, homeDir string) (string, error) {
	payload, err := encryptPayloadGCM(plain, credentialKeyForHome(homeDir))
	if err != nil {
		return "", err
	}
	return credentialPrefix + payload, nil
}

func zcodeKeyringAccount(credentialsPath string) (string, error) {
	absPath, err := filepath.Abs(credentialsPath)
	if err != nil {
		return "", errors.New(i18n.T("zcode.resolveCredPathFailed"))
	}
	resolved := filepath.Clean(absPath)
	if runtime.GOOS == "windows" {
		resolved = strings.ReplaceAll(resolved, "/", "\\")
	}
	sum := sha256.Sum256([]byte(resolved))
	return hex.EncodeToString(sum[:]), nil
}

func readZCodeV2ManagedKey(credentialsPath string) ([32]byte, error) {
	var zero [32]byte
	envSecret := os.Getenv("ZCODE_CREDENTIAL_SECRET")
	envFile := os.Getenv("ZCODE_CREDENTIAL_SECRET_FILE")
	if envSecret != "" {
		if envFile != "" {
			return zero, errors.New(i18n.T("zcode.envAndKeyFileConflict"))
		}
		return sha256.Sum256([]byte(envSecret)), nil
	}
	secretPath := envFile
	if secretPath == "" {
		secretPath = filepath.Join(filepath.Dir(credentialsPath), credentialSecretFile)
	}
	info, err := os.Stat(secretPath)
	if err != nil || info.IsDir() {
		return zero, errors.New(i18n.T("zcode.keyFileNotFound"))
	}
	if info.Size() < 32 || info.Size() > 4096 {
		return zero, errors.New(i18n.T("zcode.keyFileLengthInvalid"))
	}
	raw, err := os.ReadFile(secretPath)
	if err != nil || len(raw) < 32 || len(raw) > 4096 {
		return zero, errors.New(i18n.T("zcode.keyFileReadFailed"))
	}
	return sha256.Sum256(raw), nil
}

func zcodeV2CredSpecs(account string) []platform.CredentialSpec {
	return []platform.CredentialSpec{
		{
			Service:       credentialKeyringService,
			Account:       account,
			WindowsTarget: account + "." + credentialKeyringService,
		},
		{
			Service:       credentialKeyringService,
			Account:       account,
			WindowsTarget: credentialKeyringService + ":" + account,
		},
	}
}

func readZCodeV2SystemKey(credentialsPath string, creds spi.CredentialStore) ([32]byte, error) {
	var zero [32]byte
	if creds == nil {
		return zero, errors.New(i18n.T("zcode.hostNoKeyring"))
	}
	account, err := zcodeKeyringAccount(credentialsPath)
	if err != nil {
		return zero, err
	}
	var raw []byte
	var found bool
	for _, spec := range zcodeV2CredSpecs(account) {
		data, ok, rErr := creds.Read(spec)
		if rErr == nil && ok && len(data) > 0 {
			raw = data
			found = true
			break
		}
	}
	if !found {
		return zero, errors.New(i18n.T("zcode.keyringMissingFileKey"))
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(decoded) != 32 {
		return zero, errors.New(i18n.T("zcode.keyringKeyLengthInvalid"))
	}
	var key [32]byte
	copy(key[:], decoded)
	return key, nil
}

func isValidHex24(s string) bool {
	if len(s) != 24 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func decryptCredentialValue(
	value, credsPath, homeDir string,
	creds spi.CredentialStore,
	v2Cache map[string][32]byte,
) (string, error) {
	if strings.HasPrefix(value, credentialV2Prefix) {
		rest := strings.TrimPrefix(value, credentialV2Prefix)
		parts := strings.SplitN(rest, ":", 3)
		if len(parts) != 3 {
			return "", errors.New(i18n.T("zcode.v2CiphertextFormatInvalid"))
		}
		source, fp, payload := parts[0], parts[1], parts[2]
		if !isValidHex24(fp) {
			return "", errors.New(i18n.T("zcode.v2KeyFingerprintInvalid"))
		}
		var key [32]byte
		var ok bool
		if v2Cache != nil {
			key, ok = v2Cache[source]
		}
		if !ok {
			var err error
			switch source {
			case "os":
				key, err = readZCodeV2SystemKey(credsPath, creds)
			case "env":
				key, err = readZCodeV2ManagedKey(credsPath)
			default:
				return "", errors.New(i18n.T("zcode.v2UnsupportedKeySource"))
			}
			if err != nil {
				return "", err
			}
			if v2Cache != nil {
				v2Cache[source] = key
			}
		}
		sum := sha256.Sum256(key[:])
		if hex.EncodeToString(sum[:])[:24] != fp {
			return "", errors.New(i18n.T("zcode.v2KeyFingerprintMismatch"))
		}
		return decryptPayloadGCM(payload, key)
	}
	if strings.HasPrefix(value, credentialPrefix) {
		payload := strings.TrimPrefix(value, credentialPrefix)
		plain, err := decryptPayloadGCM(payload, credentialKeyForHome(homeDir))
		if err == nil {
			return plain, nil
		}
		if os.Getenv("ZCODE_CREDENTIAL_SECRET") != "" {
			if fbPlain, fbErr := decryptPayloadGCM(payload, fallbackCredentialKey(homeDir)); fbErr == nil {
				return fbPlain, nil
			}
		}
		return "", err
	}
	if strings.HasPrefix(value, "enc:") {
		return "", errors.New(i18n.T("zcode.unsupportedCipherVersion"))
	}
	return value, nil
}
