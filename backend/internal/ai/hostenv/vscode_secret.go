package hostenv

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

// VSCodeStateDBPath 返回给定 Electron/VSCode UserDataRoot 对应的 state.vscdb 路径。
func VSCodeStateDBPath(dataRoot string) string {
	return filepath.Join(dataRoot, "User", "globalStorage", "state.vscdb")
}

// VSCodeSecretStorageKey 按 VS Code SecretStorage 约定构造 ItemTable 键名。
func VSCodeSecretStorageKey(extensionID, key string) string {
	b, _ := json.Marshal(struct {
		ExtensionID string `json:"extensionId"`
		Key         string `json:"key"`
	}{
		ExtensionID: extensionID,
		Key:         key,
	})
	return "secret://" + string(b)
}

// ReadVSCodeItem 以只读方式读取 state.vscdb ItemTable 中单个键值。
func ReadVSCodeItem(dbPath, key string) (string, bool, error) {
	if !FileExistsRegular(dbPath) {
		return "", false, os.ErrNotExist
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return "", false, err
	}
	defer db.Close()

	var val string
	err = db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// WriteVSCodeItems 在单事务内原子写入/更新 state.vscdb ItemTable 多个键值（若表不存在自动建表）。
func WriteVSCodeItems(dbPath string, items map[string]string) error {
	if len(items) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for k, v := range items {
		if _, err = stmt.Exec(k, v); err != nil {
			return fmt.Errorf("%s", i18n.T("ai.hostenv.writeVSCodeItemErr", i18n.Vars{"key": k, "err": err}))
		}
	}
	return tx.Commit()
}

// DeleteVSCodeItems 在单事务内删除 state.vscdb ItemTable 指定键。
func DeleteVSCodeItems(dbPath string, keys ...string) error {
	if len(keys) == 0 || !FileExistsRegular(dbPath) {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, k := range keys {
		if _, err = tx.Exec(`DELETE FROM ItemTable WHERE key = ?`, k); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteVSCodeItemsByPrefix 在单事务内删除 state.vscdb ItemTable 中指定前缀的键（用于清理旧版动态账号键）。
func DeleteVSCodeItemsByPrefix(dbPath, prefix string) error {
	if prefix == "" || !FileExistsRegular(dbPath) {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix)
	_, err = db.Exec(`DELETE FROM ItemTable WHERE key LIKE ? ESCAPE '\'`, escaped+"%")
	return err
}

type nodeBufferJSON struct {
	Type string `json:"type"`
	Data []byte `json:"data"`
}

// ReadVSCodeSecretStorage 读取并解密 state.vscdb 中 Electron SafeStorage 加密项（兼容明文回退）。
func ReadVSCodeSecretStorage(dataRoot, extensionID, key string) (string, bool, error) {
	return ReadVSCodeSecretStorageForApp(dataRoot, nil, extensionID, key)
}

// ReadVSCodeSecretStorageForApp 读取并解密 state.vscdb 中 Electron SafeStorage 加密项，支持为多开目录显式传入宿主应用名提示。
func ReadVSCodeSecretStorageForApp(dataRoot string, appHints []string, extensionID, key string) (string, bool, error) {
	dbPath := VSCodeStateDBPath(dataRoot)
	raw, ok, err := ReadVSCodeItem(dbPath, VSCodeSecretStorageKey(extensionID, key))
	if err != nil || !ok {
		return "", ok, err
	}
	return decodeVSCodeSecretValue(dataRoot, appHints, raw)
}

func decodeVSCodeSecretValue(dataRoot string, appHints []string, raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, nil
	}
	var buf nodeBufferJSON
	if json.Unmarshal([]byte(trimmed), &buf) == nil && len(buf.Data) > 0 {
		if len(buf.Data) >= 3 && (string(buf.Data[:3]) == "v10" || string(buf.Data[:3]) == "v11") {
			plain, err := platform.DecryptElectronSafeStorageForApp(dataRoot, appHints, buf.Data)
			if err != nil {
				return "", true, err
			}
			return strings.TrimSpace(string(plain)), true, nil
		}
		return strings.TrimSpace(string(buf.Data)), true, nil
	}
	return trimmed, true, nil
}

// DecodeVSCodeSecretStorageForApp 解密从任意 state.vscdb 读取到的 Electron SafeStorage 值（兼容明文回退）。
func DecodeVSCodeSecretStorageForApp(dataRoot string, appHints []string, raw string) (string, bool, error) {
	return decodeVSCodeSecretValue(dataRoot, appHints, raw)
}

// EncodeVSCodeSecretStorageForApp 使用指定目录对应的 Electron SafeStorage 密钥加密明文并返回 Node Buffer JSON 字符串。
func EncodeVSCodeSecretStorageForApp(dataRoot string, appHints []string, plain string) (string, error) {
	sealed, err := platform.EncryptElectronSafeStorageForApp(dataRoot, appHints, []byte(plain))
	if err != nil {
		return "", err
	}
	// Node Buffer JSON 使用整数数组，避免 Go 将 []byte 编码为 Base64。
	nums := make([]int, len(sealed))
	for i, b := range sealed {
		nums[i] = int(b)
	}
	encoded, err := json.Marshal(struct {
		Type string `json:"type"`
		Data []int  `json:"data"`
	}{
		Type: "Buffer",
		Data: nums,
	})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// WriteVSCodeSecretStorage 加密明文并以 Electron Buffer JSON 格式原子写入 state.vscdb SecretStorage。
func WriteVSCodeSecretStorage(dataRoot, extensionID, key, plain string) error {
	return WriteVSCodeSecretStorageForApp(dataRoot, nil, extensionID, key, plain)
}

// WriteVSCodeSecretStorageForApp 加密明文并原子写入 state.vscdb SecretStorage，支持为多开目录显式传入宿主应用名提示。
func WriteVSCodeSecretStorageForApp(dataRoot string, appHints []string, extensionID, key, plain string) error {
	encoded, err := EncodeVSCodeSecretStorageForApp(dataRoot, appHints, plain)
	if err != nil {
		return err
	}
	return WriteVSCodeItems(VSCodeStateDBPath(dataRoot), map[string]string{
		VSCodeSecretStorageKey(extensionID, key): encoded,
	})
}
