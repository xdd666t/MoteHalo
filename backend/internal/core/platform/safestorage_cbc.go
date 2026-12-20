package platform

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
)

var (
	safeStorageSalt     = []byte("saltysalt")
	safeStorageCBCIV    = bytes.Repeat([]byte{' '}, 16)
	safeStorageV10Pref  = []byte("v10")
	safeStorageV11Pref  = []byte("v11")
)

// DeriveSafeStorageCBCKey 按 Chromium/Electron os_crypt 规范派生 16 字节 AES-128-CBC 密钥：
// macOS 使用 1003 次迭代，Linux 使用 1 次迭代，固定盐 "saltysalt"。
func DeriveSafeStorageCBCKey(password string, iterations int) ([]byte, error) {
	if iterations <= 0 {
		iterations = 1
	}
	return pbkdf2.Key(sha1.New, password, safeStorageSalt, iterations, 16)
}

// EncryptSafeStorageCBC 使用 Electron/Chromium 规范（prefix + AES-128-CBC + PKCS7 + 16 空格 IV）加密明文。
func EncryptSafeStorageCBC(prefix []byte, key []byte, plain []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, fmt.Errorf("%s", i18n.T("core.platform.safeStorageBadKeyLen", len(key)))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padLen := aes.BlockSize - (len(plain) % aes.BlockSize)
	padded := make([]byte, len(plain)+padLen)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(padLen)
	}
	enc := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, safeStorageCBCIV).CryptBlocks(enc, padded)

	out := make([]byte, 0, len(prefix)+len(enc))
	out = append(out, prefix...)
	out = append(out, enc...)
	return out, nil
}

// DecryptSafeStorageCBC 按 Electron/Chromium 规范解密带 v10/v11 前缀的 AES-128-CBC + PKCS7 密文。
func DecryptSafeStorageCBC(prefix []byte, key []byte, encrypted []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, fmt.Errorf("%s", i18n.T("core.platform.safeStorageBadKeyLen", len(key)))
	}
	if len(encrypted) <= len(prefix) || !bytes.HasPrefix(encrypted, prefix) {
		return nil, errors.New(i18n.T("core.platform.safeStoragePrefixMismatch"))
	}
	body := encrypted[len(prefix):]
	if len(body) == 0 || len(body)%aes.BlockSize != 0 {
		return nil, errors.New(i18n.T("core.platform.safeStorageBadBlockLen"))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, safeStorageCBCIV).CryptBlocks(plain, body)

	padLen := int(plain[len(plain)-1])
	if padLen == 0 || padLen > aes.BlockSize || padLen > len(plain) {
		return nil, errors.New(i18n.T("core.platform.safeStorageInvalidPKCS7"))
	}
	for _, b := range plain[len(plain)-padLen:] {
		if int(b) != padLen {
			return nil, errors.New(i18n.T("core.platform.safeStoragePKCS7VerifyFailed"))
		}
	}
	return plain[:len(plain)-padLen], nil
}

// extractSafeStorageAppNames 从 Electron 应用用户数据目录名自动推导本机 SafeStorage 候选应用名（零业务硬编码）。
func extractSafeStorageAppNames(dataRoot string) []string {
	clean := filepath.Clean(strings.TrimSpace(dataRoot))
	if clean == "" || clean == "." {
		return nil
	}
	base := strings.TrimSpace(filepath.Base(clean))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return nil
	}
	if strings.EqualFold(base, "User") || strings.EqualFold(base, "globalStorage") {
		parent := strings.TrimSpace(filepath.Base(filepath.Dir(clean)))
		if parent != "" && parent != "." {
			base = parent
		}
	}
	return expandSafeStorageAppCandidates([]string{base})
}

// resolveSafeStorageAppNames 优先使用显式传入的宿主应用名提示（解决多开实例目录名 inst_<plat>_<hex>
// 在 macOS Keychain / Linux Secret Service 查不到真实 Safe Storage 密钥的问题）；未传提示时回退目录名推导。
func resolveSafeStorageAppNames(dataRoot string, appHints []string) []string {
	if expanded := expandSafeStorageAppCandidates(appHints); len(expanded) > 0 {
		return expanded
	}
	return extractSafeStorageAppNames(dataRoot)
}

func expandSafeStorageAppCandidates(rawNames []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, raw := range rawNames {
		base := strings.TrimSpace(raw)
		if base == "" {
			continue
		}
		add(base)
		if strings.Contains(base, "-") {
			add(strings.ReplaceAll(base, "-", " "))
		}
		if strings.Contains(base, " ") {
			add(strings.ReplaceAll(base, " ", "-"))
			add(strings.ReplaceAll(base, " ", ""))
		}
		if lower := strings.ToLower(base); lower != base {
			add(lower)
		}
	}
	return out
}
