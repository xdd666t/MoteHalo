//go:build !windows && !darwin && !linux

package platform

import (
	"errors"

	"motehalo/backend/internal/core/i18n"
)

func ReadCredential(_ CredentialSpec) ([]byte, bool, error) {
	return nil, false, nil
}

func ReadCredentialWithUser(_ CredentialSpec) (string, []byte, bool, error) {
	return "", nil, false, nil
}

func WriteCredential(_ CredentialSpec, _ []byte) error {
	return errors.New(i18n.T("core.platform.credStoreUnsupported"))
}

func DeleteCredential(_ CredentialSpec) error {
	return nil
}

func SupportsDPAPI() bool {
	return false
}

func SupportsOSKeyring() bool {
	return false
}

func OSKeyringMode() string {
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

func DecryptElectronSafeStorage(_ string, _ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.safeStorageDecryptUnsupported"))
}

func DecryptElectronSafeStorageForApp(_ string, _ []string, _ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.safeStorageDecryptUnsupported"))
}

func EncryptElectronSafeStorage(_ string, _ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.safeStorageEncryptUnsupported"))
}

func EncryptElectronSafeStorageForApp(_ string, _ []string, _ []byte) ([]byte, error) {
	return nil, errors.New(i18n.T("core.platform.safeStorageEncryptUnsupported"))
}
