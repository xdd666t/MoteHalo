//go:build darwin

package platform

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const securityBinary = "/usr/bin/security"

var (
	macosSafeStorageMu    sync.Mutex
	macosSafeStorageCache = make(map[string]cachedKeychainSecret)
)

type cachedKeychainSecret struct {
	value         string
	found         bool
	accessBlocked bool
	expiresAt     time.Time
}

func isKeychainAccessBlocked(stderr string) bool {
	low := strings.ToLower(stderr)
	for _, needle := range []string{
		"user interaction is not allowed",
		"errsecinteractionnotallowed",
		"errsecauthfailed",
		"user canceled",
		"user cancelled",
		"authorization",
		"-25293",
		"-25308",
		"-128",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}

func runSecurityCmd(timeout time.Duration, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, securityBinary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func isKeychainNotFound(stderr string) bool {
	low := strings.ToLower(stderr)
	return strings.Contains(low, "could not be found") || strings.Contains(low, "secitemnotfound")
}

func isInternetCredentialTarget(target string) bool {
	low := strings.ToLower(strings.TrimSpace(target))
	return strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")
}

func parseKeychainAccountAttr(meta string) string {
	for _, line := range strings.Split(meta, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `"acct"<blob>=`) {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, `"acct"<blob>=`))
		if strings.HasPrefix(val, "0x") {
			fields := strings.Fields(val)
			if len(fields) > 0 {
				hexPart := strings.TrimPrefix(fields[0], "0x")
				if b, err := hex.DecodeString(hexPart); err == nil {
					return strings.TrimSpace(string(b))
				}
			}
		}
		if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
			return val[1 : len(val)-1]
		}
		return strings.Trim(val, `"`)
	}
	return ""
}

func decodeSecurityPassword(raw string) []byte {
	return decodeMacOSSecurityPassword(raw)
}

func keychainCommandName(op string, spec CredentialSpec) string {
	if spec.EffectiveKind() == CredentialKindInternet || isInternetCredentialTarget(spec.EffectiveService()) {
		return op + "-internet-password"
	}
	return op + "-generic-password"
}

func ReadCredential(spec CredentialSpec) ([]byte, bool, error) {
	_, secret, found, err := ReadCredentialWithUser(spec)
	return secret, found, err
}

func ReadCredentialWithUser(spec CredentialSpec) (string, []byte, bool, error) {
	service := spec.EffectiveService()
	if service == "" {
		return "", nil, false, nil
	}
	account := spec.EffectiveAccount()
	findCmd := keychainCommandName("find", spec)

	metaArgs := []string{findCmd, "-s", service}
	if account != "" {
		metaArgs = append(metaArgs, "-a", account)
	}
	metaOut, metaErr, err := runSecurityCmd(10*time.Second, metaArgs...)
	if err != nil {
		if isKeychainNotFound(metaErr) {
			return "", nil, false, nil
		}
		return "", nil, false, fmt.Errorf("%s", i18n.T("core.platform.readKeychainMetaFailed", service, strings.TrimSpace(metaErr)))
	}
	userName := parseKeychainAccountAttr(metaOut + "\n" + metaErr)
	if userName == "" {
		userName = account
	}

	passArgs := append(append([]string(nil), metaArgs...), "-w")
	passOut, passErr, err := runSecurityCmd(10*time.Second, passArgs...)
	if err != nil {
		if isKeychainNotFound(passErr) {
			return "", nil, false, nil
		}
		return "", nil, false, fmt.Errorf("%s", i18n.T("core.platform.readKeychainSecretFailed", service, strings.TrimSpace(passErr)))
	}
	return userName, decodeSecurityPassword(passOut), true, nil
}

func deleteAllKeychainForService(spec CredentialSpec) error {
	service := spec.EffectiveService()
	if service == "" {
		return nil
	}
	delCmd := keychainCommandName("delete", spec)
	for i := 0; i < 32; i++ {
		_, stderr, err := runSecurityCmd(10*time.Second, delCmd, "-s", service)
		if err == nil {
			continue
		}
		if isKeychainNotFound(stderr) {
			return nil
		}
		return fmt.Errorf("%s", i18n.T("core.platform.clearKeychainFailed", service, strings.TrimSpace(stderr)))
	}
	return nil
}

func WriteCredential(spec CredentialSpec, secret []byte) error {
	service := spec.EffectiveService()
	if service == "" {
		return errors.New(i18n.T("core.platform.emptyKeychainTarget"))
	}
	acct := spec.EffectiveAccount()
	if acct == "" {
		acct = "default"
	}
	if spec.ClearServiceBeforeWrite {
		if err := deleteAllKeychainForService(spec); err != nil {
			return err
		}
	}
	addCmd := keychainCommandName("add", spec)
	// 使用 -U 原地更新保留原有访问控制，避免每次切号反复弹出 Keychain 授权确认；
	// 含换行、非 ASCII 或二进制字节时改用 -X 十六进制写入防止截断。
	addArgs := []string{addCmd, "-U", "-s", service, "-a", acct}
	if shouldUseMacOSKeychainHexWrite(secret) {
		addArgs = append(addArgs, "-X", hex.EncodeToString(secret))
	} else {
		addArgs = append(addArgs, "-w", string(secret))
	}
	_, stderr, err := runSecurityCmd(15*time.Second, addArgs...)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("core.platform.writeKeychainFailed", service, strings.TrimSpace(stderr)))
	}
	return nil
}

func DeleteCredential(spec CredentialSpec) error {
	service := spec.EffectiveService()
	if service == "" {
		return nil
	}
	account := spec.EffectiveAccount()
	if account == "" || spec.ClearServiceBeforeWrite {
		return deleteAllKeychainForService(spec)
	}
	delCmd := keychainCommandName("delete", spec)
	_, stderr, err := runSecurityCmd(10*time.Second, delCmd, "-s", service, "-a", account)
	if err != nil && !isKeychainNotFound(stderr) {
		return fmt.Errorf("%s", i18n.T("core.platform.deleteKeychainFailed", service, strings.TrimSpace(stderr)))
	}
	return nil
}

func SupportsDPAPI() bool { return false }

func SupportsOSKeyring() bool {
	_, err := exec.LookPath(securityBinary)
	return err == nil
}

func OSKeyringMode() string {
	if SupportsOSKeyring() {
		return "macos-keychain"
	}
	return ""
}

func DPAPIProtect(_ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.dpapiUnsupported"))
}

func DPAPIProtectWithEntropy(_, _ []byte, _ string) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.dpapiUnsupported"))
}

func DPAPIUnprotect(_ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.dpapiUnsupported"))
}

func DPAPIUnprotectWithEntropy(_, _ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.dpapiUnsupported"))
}

func macosSafeStorageServiceCandidates(dataRoot string, appHints []string, allowGenericFallback bool) []string {
	apps := resolveSafeStorageAppNames(dataRoot, appHints)
	var out []string
	seen := make(map[string]struct{})
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, app := range apps {
		add(app + " Safe Storage")
		add(app + " IDE Safe Storage")
		add(app + " App Safe Storage")
	}
	if allowGenericFallback && len(out) == 0 {
		add("Code Safe Storage")
	}
	return out
}

func lookupMacOSSafeStoragePassword(service string) (string, bool, bool) {
	now := time.Now()
	macosSafeStorageMu.Lock()
	if c, ok := macosSafeStorageCache[service]; ok && now.Before(c.expiresAt) {
		macosSafeStorageMu.Unlock()
		return c.value, c.found, c.accessBlocked
	}
	macosSafeStorageMu.Unlock()

	passOut, stderr, err := runSecurityCmd(8*time.Second, "find-generic-password", "-s", service, "-w")
	found := err == nil && strings.TrimSpace(passOut) != ""
	blocked := err != nil && isKeychainAccessBlocked(stderr)
	val := string(decodeMacOSSecurityPassword(passOut))

	ttl := 45 * time.Second
	if blocked {
		// 用户拒绝或钥匙串锁定时进入 10 分钟冷却，避免后台巡检反复弹出系统授权窗
		ttl = 10 * time.Minute
	} else if !found {
		ttl = 20 * time.Second
	}
	macosSafeStorageMu.Lock()
	macosSafeStorageCache[service] = cachedKeychainSecret{
		value:         val,
		found:         found,
		accessBlocked: blocked,
		expiresAt:     now.Add(ttl),
	}
	macosSafeStorageMu.Unlock()
	return val, found, blocked
}

// DecryptElectronSafeStorage 使用 macOS Keychain Safe Storage + PBKDF2-SHA1(1003) + AES-128-CBC 解密 Electron SecretStorage。
func DecryptElectronSafeStorage(dataRoot string, encrypted []byte) ([]byte, error) {
	return DecryptElectronSafeStorageForApp(dataRoot, nil, encrypted)
}

// DecryptElectronSafeStorageForApp 允许为多开隔离目录显式指定宿主 Electron 应用名以查询正确的 Keychain Safe Storage。
func DecryptElectronSafeStorageForApp(dataRoot string, appHints []string, encrypted []byte) ([]byte, error) {
	var prefix []byte
	switch {
	case bytes.HasPrefix(encrypted, safeStorageV10Pref):
		prefix = safeStorageV10Pref
	case bytes.HasPrefix(encrypted, safeStorageV11Pref):
		prefix = safeStorageV11Pref
	default:
		return nil, errors.New(i18n.T("core.platform.invalidMacElectronV10V11"))
	}

	var lastErr error
	var blockedAny bool
	for _, svc := range macosSafeStorageServiceCandidates(dataRoot, appHints, true) {
		pass, ok, blocked := lookupMacOSSafeStoragePassword(svc)
		if blocked {
			blockedAny = true
			continue
		}
		if !ok {
			continue
		}
		if key, err := DeriveSafeStorageCBCKey(pass, 1003); err == nil {
			plain, decErr := DecryptSafeStorageCBC(prefix, key, encrypted)
			clear(key)
			if decErr == nil {
				return plain, nil
			}
			lastErr = decErr
		}
		if bytes.Equal(prefix, safeStorageV11Pref) {
			if key, err := DeriveSafeStorageCBCKey(pass, 1); err == nil {
				plain, decErr := DecryptSafeStorageCBC(prefix, key, encrypted)
				clear(key)
				if decErr == nil {
					return plain, nil
				}
				lastErr = decErr
			}
		}
	}
	if lastErr != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.platform.macSafeStorageDecryptFailed"), lastErr)
	}
	if blockedAny {
		return nil, errors.New(i18n.T("core.platform.macKeychainLockedCooldown"))
	}
	return nil, errors.New(i18n.T("core.platform.macSafeStorageKeyNotFound"))
}

// EncryptElectronSafeStorage 严格使用目标应用对应的 macOS Keychain Safe Storage 密钥加密，严禁跨应用回退污染。
func EncryptElectronSafeStorage(dataRoot string, plain []byte) ([]byte, error) {
	return EncryptElectronSafeStorageForApp(dataRoot, nil, plain)
}

// EncryptElectronSafeStorageForApp 允许为多开隔离目录显式指定宿主 Electron 应用名进行 macOS Keychain Safe Storage 加密。
func EncryptElectronSafeStorageForApp(dataRoot string, appHints []string, plain []byte) ([]byte, error) {
	var blockedAny bool
	for _, svc := range macosSafeStorageServiceCandidates(dataRoot, appHints, false) {
		pass, ok, blocked := lookupMacOSSafeStoragePassword(svc)
		if blocked {
			blockedAny = true
			continue
		}
		if !ok {
			continue
		}
		key, err := DeriveSafeStorageCBCKey(pass, 1003)
		if err != nil {
			continue
		}
		sealed, encErr := EncryptSafeStorageCBC(safeStorageV10Pref, key, plain)
		clear(key)
		if encErr == nil {
			return sealed, nil
		}
	}
	if blockedAny {
		return nil, errors.New(i18n.T("core.platform.macKeychainLockedEncrypt"))
	}
	return nil, errors.New(i18n.T("core.platform.macSafeStorageAppKeyNotFound"))
}
