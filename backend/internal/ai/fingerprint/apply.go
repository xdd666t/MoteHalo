package fingerprint

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// ApplyVSCodeFingerprint 无损合并写入受管隔离目录的 storage.json、machineid、state.vscdb 与 telemetry 开关。
func ApplyVSCodeFingerprint(profileDir string, fp spi.DeviceFingerprintProfile, disableTelemetry bool) error {
	fp = NormalizeProfile(fp)
	globalDir := filepath.Join(profileDir, "User", "globalStorage")
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.fingerprint.prepGlobalStorageErr", i18n.Vars{"err": err}))
	}
	storagePath := filepath.Join(globalDir, "storage.json")
	doc := map[string]any{}
	if raw, err := os.ReadFile(storagePath); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &doc)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	doc["telemetry.machineId"] = fp.MachineID
	doc["telemetry.macMachineId"] = fp.MacMachineID
	doc["telemetry.devDeviceId"] = fp.DevDeviceID
	doc["telemetry.sqmId"] = fp.SqmID
	doc["storage.serviceMachineId"] = fp.ServiceMachineID
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err = persistence.AtomicWriteFile(storagePath, append(encoded, '\n'), 0o600); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.fingerprint.writeStorageErr", i18n.Vars{"err": err}))
	}
	if err = persistence.AtomicWriteFile(filepath.Join(profileDir, "machineid"), []byte(fp.DevDeviceID), 0o600); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.fingerprint.writeMachineIDErr", i18n.Vars{"err": err}))
	}
	dbPath := filepath.Join(globalDir, "state.vscdb")
	if hostenv.FileExistsRegular(dbPath) {
		_ = syncStateDBServiceMachineID(dbPath, fp.ServiceMachineID)
	}
	if disableTelemetry {
		_ = PatchVSCodeUserSettings(profileDir, map[string]any{"telemetry.telemetryLevel": "off"}, nil)
	}
	return nil
}

func syncStateDBServiceMachineID(dbPath, serviceMachineID string) error {
	if strings.TrimSpace(serviceMachineID) == "" {
		return nil
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=3000")
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = db.Exec(`BEGIN IMMEDIATE`); err != nil {
		return err
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		_, _ = db.Exec(`ROLLBACK`)
		return err
	}
	if _, err = db.Exec(`INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)`, "storage.serviceMachineId", serviceMachineID); err != nil {
		_, _ = db.Exec(`ROLLBACK`)
		return err
	}
	_, err = db.Exec(`COMMIT`)
	return err
}

func ApplyVSCodeProxySettings(profileDir, proxyURL, mode string) error {
	switch mode {
	case spi.ProxyModeCustom:
		if strings.TrimSpace(proxyURL) == "" {
			return nil
		}
		return PatchVSCodeUserSettings(profileDir, map[string]any{
			"http.proxy":        strings.TrimSpace(proxyURL),
			"http.proxySupport": "override",
		}, nil)
	case spi.ProxyModeDirect:
		return PatchVSCodeUserSettings(profileDir, map[string]any{"http.proxySupport": "off"}, []string{"http.proxy"})
	default:
		return PatchVSCodeUserSettings(profileDir, nil, []string{"http.proxy", "http.proxySupport"})
	}
}

func PatchVSCodeUserSettings(profileDir string, updates map[string]any, deletes []string) error {
	settingsPath := filepath.Join(profileDir, "User", "settings.json")
	if len(updates) == 0 && len(deletes) == 0 {
		return nil
	}
	if len(updates) == 0 && !hostenv.FileExistsRegular(settingsPath) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		return err
	}
	doc := map[string]any{}
	if raw, err := os.ReadFile(settingsPath); err == nil && len(raw) > 0 {
		if uErr := json.Unmarshal(raw, &doc); uErr != nil || doc == nil {
			return nil
		}
	}
	changed := false
	for _, k := range deletes {
		if _, exists := doc[k]; exists {
			delete(doc, k)
			changed = true
		}
	}
	for k, v := range updates {
		if cur, ok := doc[k]; !ok || fmt.Sprint(cur) != fmt.Sprint(v) {
			doc[k] = v
			changed = true
		}
	}
	if !changed && hostenv.FileExistsRegular(settingsPath) {
		return nil
	}
	rawOut, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(settingsPath, append(rawOut, '\n'), 0o600)
}

// ApplyInstanceEnvProxyFile 同步更新实例目录 .env 中的代理环境变量（保留用户自定义其他键）。
func ApplyInstanceEnvProxyFile(profileDir, proxyURL, noProxy, mode string) error {
	envPath := filepath.Join(profileDir, ".env")
	proxyKeys := map[string]struct{}{
		"HTTP_PROXY": {}, "HTTPS_PROXY": {}, "ALL_PROXY": {}, "NO_PROXY": {},
		"http_proxy": {}, "https_proxy": {}, "all_proxy": {}, "no_proxy": {},
	}
	var keptLines []string
	if raw, err := os.ReadFile(envPath); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if k, _, ok := strings.Cut(trimmed, "="); ok {
				if _, isManaged := proxyKeys[strings.TrimSpace(k)]; isManaged {
					continue
				}
			}
			if trimmed != "" || len(keptLines) > 0 {
				keptLines = append(keptLines, line)
			}
		}
	}
	for len(keptLines) > 0 && strings.TrimSpace(keptLines[len(keptLines)-1]) == "" {
		keptLines = keptLines[:len(keptLines)-1]
	}
	if mode == spi.ProxyModeCustom && strings.TrimSpace(proxyURL) != "" {
		np := spi.NonEmptyOr(noProxy, "localhost,127.0.0.1,::1,.local")
		keptLines = append(keptLines,
			"HTTP_PROXY="+proxyURL, "HTTPS_PROXY="+proxyURL, "ALL_PROXY="+proxyURL, "NO_PROXY="+np,
			"http_proxy="+proxyURL, "https_proxy="+proxyURL, "all_proxy="+proxyURL, "no_proxy="+np,
		)
	}
	if len(keptLines) == 0 {
		if hostenv.FileExistsRegular(envPath) {
			_ = os.Remove(envPath)
		}
		return nil
	}
	return persistence.AtomicWriteFile(envPath, []byte(strings.Join(keptLines, "\n")+"\n"), 0o600)
}

func ApplyCLIMachineID(cliDir string, fp spi.DeviceFingerprintProfile) error {
	mid := strings.TrimSpace(fp.CLIMachineID)
	if len(mid) < 16 {
		mid = spi.RandomUUIDv4()
	}
	if err := os.MkdirAll(cliDir, 0o700); err != nil {
		return err
	}
	return persistence.AtomicWriteFile(filepath.Join(cliDir, "machine_id"), []byte(mid), 0o600)
}

func ReadFingerprintFromUserDataDir(dataRoot string) (spi.DeviceFingerprintProfile, bool) {
	var fp spi.DeviceFingerprintProfile
	found := false
	storagePath := filepath.Join(dataRoot, "User", "globalStorage", "storage.json")
	if raw, err := os.ReadFile(storagePath); err == nil {
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil && doc != nil {
			getStr := func(k string) string {
				if v, ok := doc[k].(string); ok {
					return strings.TrimSpace(v)
				}
				return ""
			}
			fp.MachineID = getStr("telemetry.machineId")
			fp.MacMachineID = getStr("telemetry.macMachineId")
			fp.DevDeviceID = getStr("telemetry.devDeviceId")
			fp.SqmID = getStr("telemetry.sqmId")
			fp.ServiceMachineID = getStr("storage.serviceMachineId")
			if fp.MachineID != "" || fp.DevDeviceID != "" || fp.SqmID != "" {
				found = true
			}
		}
	}
	if rawMid, err := os.ReadFile(filepath.Join(dataRoot, "machineid")); err == nil {
		if mid := strings.TrimSpace(string(rawMid)); mid != "" {
			if fp.DevDeviceID == "" {
				fp.DevDeviceID = mid
			}
			fp.CLIMachineID = mid
			found = true
		}
	}
	return fp, found
}
