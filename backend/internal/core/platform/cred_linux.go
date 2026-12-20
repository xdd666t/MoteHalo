//go:build linux

package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

func runSecretTool(timeout time.Duration, stdin []byte, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "secret-tool", args...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func hasLinuxSessionBus() bool {
	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) != "" {
		return true
	}
	uid := os.Getuid()
	if uid >= 0 {
		if _, err := os.Stat(fmt.Sprintf("/run/user/%d/bus", uid)); err == nil {
			return true
		}
	}
	return false
}

func SupportsDPAPI() bool { return false }

func SupportsOSKeyring() bool {
	if !hasLinuxSessionBus() {
		return false
	}
	_, err := exec.LookPath("secret-tool")
	return err == nil
}

func OSKeyringMode() string {
	if SupportsOSKeyring() {
		return "linux-libsecret"
	}
	return ""
}

func parseSecretToolSearchUser(out string) string {
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, pref := range []string{"attribute.username =", "attribute.account =", "attribute.user ="} {
			if strings.HasPrefix(trimmed, pref) {
				if val := strings.TrimSpace(strings.TrimPrefix(trimmed, pref)); val != "" {
					return val
				}
			}
		}
	}
	return ""
}

func ReadCredential(spec CredentialSpec) ([]byte, bool, error) {
	_, secret, found, err := ReadCredentialWithUser(spec)
	return secret, found, err
}

func ReadCredentialWithUser(spec CredentialSpec) (string, []byte, bool, error) {
	service := spec.EffectiveService()
	if service == "" || !SupportsOSKeyring() {
		return "", nil, false, nil
	}
	account := spec.EffectiveAccount()
	if account != "" {
		for _, acctAttr := range []string{"username", "account", "user"} {
			out, _, err := runSecretTool(8*time.Second, nil, "lookup", "service", service, acctAttr, account)
			if err == nil && len(out) > 0 {
				return account, []byte(strings.TrimRight(out, "\r\n")), true, nil
			}
		}
	}
	attrs := []string{"service", "application", "target"}
	if spec.EffectiveKind() == CredentialKindInternet {
		attrs = []string{"url", "service", "application", "target"}
	}
	for _, attr := range attrs {
		out, _, err := runSecretTool(8*time.Second, nil, "lookup", attr, service)
		if err == nil && len(out) > 0 {
			userName := account
			if userName == "" {
				if searchOut, _, sErr := runSecretTool(6*time.Second, nil, "search", attr, service); sErr == nil {
					userName = parseSecretToolSearchUser(searchOut)
				}
			}
			return userName, []byte(strings.TrimRight(out, "\r\n")), true, nil
		}
	}
	return "", nil, false, nil
}

func WriteCredential(spec CredentialSpec, secret []byte) error {
	service := spec.EffectiveService()
	if service == "" {
		return errors.New(i18n.T("core.platform.emptySecretServiceTarget"))
	}
	if !SupportsOSKeyring() {
		return errors.New(i18n.T("core.platform.linuxSecretToolMissing"))
	}
	acct := spec.EffectiveAccount()
	if acct == "" {
		acct = "default"
	}
	if spec.ClearServiceBeforeWrite {
		_, _, _ = runSecretTool(8*time.Second, nil, "clear", "service", service)
	}
	args := []string{"store", "--label=" + service, "service", service, "username", acct}
	if spec.EffectiveKind() == CredentialKindInternet {
		args = append(args, "url", service)
	}
	_, stderr, err := runSecretTool(12*time.Second, secret, args...)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("core.platform.writeLinuxSecretServiceFailed", service, strings.TrimSpace(stderr)))
	}
	return nil
}

func DeleteCredential(spec CredentialSpec) error {
	service := spec.EffectiveService()
	if service == "" || !SupportsOSKeyring() {
		return nil
	}
	account := spec.EffectiveAccount()
	if account != "" && !spec.ClearServiceBeforeWrite {
		_, _, _ = runSecretTool(8*time.Second, nil, "clear", "service", service, "username", account)
		return nil
	}
	_, _, _ = runSecretTool(8*time.Second, nil, "clear", "service", service)
	return nil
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

func lookupLinuxKWalletPassword(app string) (string, bool) {
	kwalletBin, err := exec.LookPath("kwallet-query")
	if err != nil || strings.TrimSpace(app) == "" {
		return "", false
	}
	folders := []string{app + " Keys", "Chrome Keys", "Chromium Keys"}
	entries := []string{app + " Safe Storage", "Chrome Safe Storage", "Chromium Safe Storage"}
	for _, folder := range folders {
		for _, entry := range entries {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			cmd := exec.CommandContext(ctx, kwalletBin, "kdewallet", "-f", folder, "-r", entry)
			out, rErr := cmd.Output()
			cancel()
			if rErr == nil {
				pass := strings.TrimRight(string(out), "\r\n")
				if pass != "" && !strings.HasPrefix(pass, "Failed to read") {
					return pass, true
				}
			}
		}
	}
	return "", false
}

func lookupLinuxSecretToolKey(app string) ([]byte, bool) {
	out, _, err := runSecretTool(6*time.Second, nil, "lookup", "application", app)
	if err != nil {
		return nil, false
	}
	pass := strings.TrimRight(out, "\r\n")
	if pass == "" {
		return nil, false
	}
	key, kErr := DeriveSafeStorageCBCKey(pass, 1)
	return key, kErr == nil
}

func lookupLinuxSafeStorageV11Key(dataRoot string, appHints []string, allowGenericFallback bool) ([]byte, bool) {
	candidates := resolveSafeStorageAppNames(dataRoot, appHints)
	if allowGenericFallback && len(candidates) == 0 {
		candidates = append(candidates, "code", "Code")
	}
	seen := make(map[string]struct{}, len(candidates))
	var unique []string
	for _, app := range candidates {
		if app == "" {
			continue
		}
		if _, dup := seen[app]; dup {
			continue
		}
		seen[app] = struct{}{}
		unique = append(unique, app)
	}
	if SupportsOSKeyring() {
		for _, app := range unique {
			if key, ok := lookupLinuxSecretToolKey(app); ok {
				return key, true
			}
		}
	}
	for _, app := range unique {
		pass, ok := lookupLinuxKWalletPassword(app)
		if !ok {
			continue
		}
		if key, kErr := DeriveSafeStorageCBCKey(pass, 1); kErr == nil {
			return key, true
		}
	}
	return nil, false
}

// DecryptElectronSafeStorage 支持 Linux Electron v11（Secret Service / KWallet）与 v10（peanuts / 空串回退）AES-128-CBC 解密。
func DecryptElectronSafeStorage(dataRoot string, encrypted []byte) ([]byte, error) {
	return DecryptElectronSafeStorageForApp(dataRoot, nil, encrypted)
}

// DecryptElectronSafeStorageForApp 允许为多开隔离目录显式指定宿主 Electron 应用名以查询正确的 Secret Service / KWallet 密钥。
func DecryptElectronSafeStorageForApp(dataRoot string, appHints []string, encrypted []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(encrypted, safeStorageV11Pref):
		if key, ok := lookupLinuxSafeStorageV11Key(dataRoot, appHints, true); ok {
			plain, err := DecryptSafeStorageCBC(safeStorageV11Pref, key, encrypted)
			clear(key)
			if err == nil {
				return plain, nil
			}
		}
		if emptyKey, err := DeriveSafeStorageCBCKey("", 1); err == nil {
			plain, decErr := DecryptSafeStorageCBC(safeStorageV11Pref, emptyKey, encrypted)
			clear(emptyKey)
			if decErr == nil {
				return plain, nil
			}
		}
		return nil, errors.New(i18n.T("core.platform.linuxV11DecryptFailed"))

	case bytes.HasPrefix(encrypted, safeStorageV10Pref):
		for _, fallbackPass := range []string{"peanuts", ""} {
			if key, err := DeriveSafeStorageCBCKey(fallbackPass, 1); err == nil {
				plain, decErr := DecryptSafeStorageCBC(safeStorageV10Pref, key, encrypted)
				clear(key)
				if decErr == nil {
					return plain, nil
				}
			}
		}
		return nil, errors.New(i18n.T("core.platform.linuxV10DecryptFailed"))

	default:
		return nil, errors.New(i18n.T("core.platform.invalidLinuxElectronV10V11"))
	}
}

// EncryptElectronSafeStorage 在 Linux 优先使用目标应用专属 Secret Service / KWallet 密钥加密为 v11；无 keyring 时回退标准 Chromium v10 peanuts 加密。
func EncryptElectronSafeStorage(dataRoot string, plain []byte) ([]byte, error) {
	return EncryptElectronSafeStorageForApp(dataRoot, nil, plain)
}

// EncryptElectronSafeStorageForApp 允许为多开隔离目录显式指定宿主 Electron 应用名进行 Linux Secret Service / KWallet 加密。
func EncryptElectronSafeStorageForApp(dataRoot string, appHints []string, plain []byte) ([]byte, error) {
	if key, ok := lookupLinuxSafeStorageV11Key(dataRoot, appHints, false); ok {
		defer clear(key)
		return EncryptSafeStorageCBC(safeStorageV11Pref, key, plain)
	}
	fallbackKey, err := DeriveSafeStorageCBCKey("peanuts", 1)
	if err != nil {
		return nil, err
	}
	defer clear(fallbackKey)
	return EncryptSafeStorageCBC(safeStorageV10Pref, fallbackKey, plain)
}
