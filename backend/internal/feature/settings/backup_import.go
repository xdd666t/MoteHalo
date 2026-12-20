package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/settings/locales"
)

// BackupPreviewResult 向前端展示恢复前备份文件的元数据与包含内容统计（强制二次确认）。
type BackupPreviewResult struct {
	Path              string `json:"path"`
	FileName          string `json:"fileName"`
	SizeBytes         int64  `json:"sizeBytes"`
	Encrypted         bool   `json:"encrypted"`
	NeedsPassword     bool   `json:"needsPassword"`
	Format            string `json:"format"`
	Version           string `json:"version"`
	ExportedAt        string `json:"exportedAt"`
	HasSettings       bool   `json:"hasSettings"`
	HasTaskbarConfig  bool   `json:"hasTaskbarConfig,omitempty"`
	AccountCount      int    `json:"accountCount"`
	HostsProfileCount int    `json:"hostsProfileCount,omitempty"`
	FreebiesTaskCount int    `json:"freebiesTaskCount,omitempty"`
	FreebiesKeyCount  int    `json:"freebiesKeyCount,omitempty"`
	TraceKeyCount     int    `json:"traceKeyCount,omitempty"`
}

// DecodedBackupBundle 保存已解密并校验的完整备份内容。
type DecodedBackupBundle struct {
	Format          string            `json:"format"`
	Version         string            `json:"version"`
	ExportedAt      string            `json:"exportedAt"`
	Settings        *AppSettings      `json:"settings"`
	AIBundle        json.RawMessage   `json:"aiBundle"`
	TaskbarConfig   json.RawMessage   `json:"taskbarConfig,omitempty"`
	HostsProfiles   json.RawMessage   `json:"hostsProfiles,omitempty"`
	Freebies        json.RawMessage   `json:"freebies,omitempty"`
	Trace           map[string]string `json:"trace,omitempty"`
}

type encryptedBackupEnvelope struct {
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

// PreviewBackup 检查明文或加密备份文件，支持先探知加密态，再凭口令解密预览明细。
func PreviewBackup(filePath, passphrase string) (BackupPreviewResult, *DecodedBackupBundle, error) {
	clean := filepath.Clean(strings.TrimSpace(filePath))
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return BackupPreviewResult{}, nil, fmt.Errorf("%s", i18n.T("settings.backupNotFound", clean))
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return BackupPreviewResult{}, nil, err
	}

	var probe struct {
		Format     string `json:"format"`
		ExportedAt string `json:"exportedAt"`
	}
	if err = json.Unmarshal(raw, &probe); err != nil {
		return BackupPreviewResult{}, nil, fmt.Errorf("%s: %w", i18n.T("settings.invalidBackupJSON"), err)
	}

	res := BackupPreviewResult{
		Path:       clean,
		FileName:   filepath.Base(clean),
		SizeBytes:  info.Size(),
		Format:     probe.Format,
		ExportedAt: probe.ExportedAt,
	}

	plainBytes := raw
	if probe.Format == "motehalo-encrypted-backup-v1" {
		res.Encrypted = true
		if strings.TrimSpace(passphrase) == "" {
			res.NeedsPassword = true
			return res, nil, nil
		}
		var env encryptedBackupEnvelope
		if err = json.Unmarshal(raw, &env); err != nil {
			return res, nil, fmt.Errorf("%s: %w", i18n.T("settings.parseEnvelopeFailed"), err)
		}
		dec, decErr := persistence.DecryptWithPassphrase(passphrase, env.Salt, env.Nonce, env.Ciphertext, env.Iterations)
		if decErr != nil {
			return res, nil, fmt.Errorf("%s", i18n.T("settings.decryptFailed"))
		}
		if env.Compression == "gzip" {
			dec, decErr = persistence.GzipDecompress(dec, 64*1024*1024)
			if decErr != nil {
				return res, nil, fmt.Errorf("%s: %w", i18n.T("settings.decompressFailed"), decErr)
			}
		}
		plainBytes = dec
	} else if probe.Format != "motehalo-backup-v1" {
		return res, nil, fmt.Errorf("%s", i18n.T("settings.unsupportedFormat", probe.Format))
	}

	var bundle DecodedBackupBundle
	if err = json.Unmarshal(plainBytes, &bundle); err != nil {
		return res, nil, fmt.Errorf("%s: %w", i18n.T("settings.parseBundleFailed"), err)
	}
	res.Version = bundle.Version
	if bundle.ExportedAt != "" {
		res.ExportedAt = bundle.ExportedAt
	}
	res.HasSettings = bundle.Settings != nil
	res.HasTaskbarConfig = len(bundle.TaskbarConfig) > 0 && string(bundle.TaskbarConfig) != "null"
	res.AccountCount = countBundleAccounts(bundle.AIBundle)
	res.HostsProfileCount = countJSONArrayItems(bundle.HostsProfiles)
	res.FreebiesTaskCount, res.FreebiesKeyCount = countFreebiesBundle(bundle.Freebies)
	res.TraceKeyCount = len(bundle.Trace)
	return res, &bundle, nil
}

func countBundleAccounts(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var obj struct {
		Accounts []json.RawMessage `json:"accounts"`
	}
	if json.Unmarshal(raw, &obj) == nil && len(obj.Accounts) > 0 {
		return len(obj.Accounts)
	}
	return countJSONArrayItems(raw)
}

func countJSONArrayItems(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return len(arr)
	}
	return 0
}

func countFreebiesBundle(raw json.RawMessage) (tasks, keys int) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, 0
	}
	var obj struct {
		Tasks     []json.RawMessage `json:"tasks"`
		VaultKeys []json.RawMessage `json:"vaultKeys"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return len(obj.Tasks), len(obj.VaultKeys)
	}
	return 0, 0
}
