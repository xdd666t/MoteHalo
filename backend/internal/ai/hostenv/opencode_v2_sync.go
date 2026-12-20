package hostenv

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

const openCodeV2CLITimeout = 20 * time.Second

// OpenCodeV2SyncParams 描述通用 OpenCode V2 CLI 凭据同步参数（零平台硬编码）。
type OpenCodeV2SyncParams struct {
	HomeDir           string
	AppDataDir        string
	CustomAppPath     string
	CLIPathOverride   string
	Isolated          bool
	IntegrationID     string
	AccountKey        string
	ManagedPrefix     string
	Label             string
	MethodID          string
	RefreshToken      string
	AccessToken       string
	ExpiresMs         int64
	MetadataAccountID string
}

// ResolveOpenCodeDataDir 解析 OpenCode 数据目录（存放 auth.json 与 V2 opencode.db）。
func ResolveOpenCodeDataDir(homeDir, appDataDir string, isolated bool) string {
	authPath := ResolveOpenCodeAuthPath(homeDir, appDataDir, isolated)
	if authPath == "" {
		return ""
	}
	return filepath.Dir(authPath)
}

// HasOpenCodeV2DB 检测数据目录下是否存在 OpenCode V2 的 SQLite credential 表。
func HasOpenCodeV2DB(dataDir string, isolated bool) bool {
	dbPath := ""
	if !isolated {
		if envDB := strings.TrimSpace(os.Getenv("OPENCODE_DB")); envDB != "" && filepath.IsAbs(envDB) {
			dbPath = envDB
		}
	}
	if dbPath == "" {
		if strings.TrimSpace(dataDir) == "" {
			return false
		}
		dbPath = filepath.Join(dataDir, "opencode.db")
	}
	if !FileExistsRegular(dbPath) {
		return false
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro&_busy_timeout=1500")
	if err != nil {
		return false
	}
	defer db.Close()
	var exists int
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='credential')").Scan(&exists); err != nil {
		return false
	}
	return exists == 1
}

func parseMajorVersion(text string) (int, bool) {
	v := strings.TrimSpace(text)
	v = strings.TrimPrefix(v, "opencode ")
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	majorStr, rest, ok := strings.Cut(v, ".")
	if !ok || len(rest) == 0 || rest[0] < '0' || rest[0] > '9' {
		return 0, false
	}
	n, err := strconv.Atoi(majorStr)
	if err != nil {
		return 0, false
	}
	return n, true
}

func appendBundledOpenCodeCLI(out *[]string, appPath string) {
	trimmed := strings.Trim(strings.TrimSpace(appPath), `"`)
	if trimmed == "" {
		return
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ".app") {
		*out = append(*out, filepath.Join(trimmed, "Contents", "Resources", "opencode-cli"))
		return
	}
	dir := filepath.Dir(trimmed)
	cli := "opencode-cli"
	if runtime.GOOS == "windows" {
		cli = "opencode-cli.exe"
	}
	*out = append(*out, filepath.Join(dir, "resources", cli), filepath.Join(dir, cli))
}

func openCodeDesktopCandidates(homeDir, customAppPath string) []string {
	var out []string
	if c := strings.Trim(strings.TrimSpace(customAppPath), `"`); c != "" {
		out = append(out, c)
	}
	switch runtime.GOOS {
	case "darwin":
		out = append(out, "/Applications/OpenCode.app")
		if homeDir != "" {
			out = append(out, filepath.Join(homeDir, "Applications", "OpenCode.app"))
		}
	case "windows":
		if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
			out = append(out,
				filepath.Join(local, "Programs", "OpenCode", "OpenCode.exe"),
				filepath.Join(local, "OpenCode", "OpenCode.exe"),
			)
		}
	case "linux":
		out = append(out, "/usr/bin/opencode-desktop", "/opt/OpenCode/opencode")
	}
	return out
}

func collectOpenCodeCLICandidates(homeDir, customAppPath string, isolated bool) []string {
	var cands []string
	if customAppPath != "" {
		appendBundledOpenCodeCLI(&cands, customAppPath)
	}
	if isolated {
		return cands
	}
	for _, app := range openCodeDesktopCandidates(homeDir, "") {
		appendBundledOpenCodeCLI(&cands, app)
	}
	names := []string{"opencode"}
	dirs := ResolveUnixCLICandidateDirs(homeDir, isolated)
	if runtime.GOOS == "windows" {
		names = []string{"opencode.exe", "opencode.cmd"}
		dirs = filepath.SplitList(os.Getenv("PATH"))
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, n := range names {
			cands = append(cands, filepath.Join(dir, n))
		}
	}
	if homeDir != "" {
		for _, n := range names {
			cands = append(cands, filepath.Join(homeDir, ".opencode", "bin", n))
		}
	}
	return cands
}

func isOpenCodeV2Binary(ctx context.Context, clean string) bool {
	if strings.EqualFold(strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean)), "opencode-cli") {
		if verBytes, err := os.ReadFile(filepath.Join(filepath.Dir(clean), "opencode-cli.version")); err == nil {
			if major, ok := parseMajorVersion(string(verBytes)); ok && major >= 2 {
				return true
			}
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	res, err := process.RunCaptured(probeCtx, process.CaptureOptions{
		Name:           "opencode-version",
		Executable:     clean,
		Args:           []string{"--version"},
		MaxOutputBytes: 4096,
	})
	cancel()
	if err == nil && res.ExitCode == 0 {
		if major, ok := parseMajorVersion(string(res.Stdout)); ok && major >= 2 {
			return true
		}
	}
	return false
}

// DetectOpenCodeV2CLI 探测本机 OpenCode V2 CLI 可执行文件路径。
func DetectOpenCodeV2CLI(ctx context.Context, homeDir, customAppPath string, isolated bool) string {
	cands := collectOpenCodeCLICandidates(homeDir, customAppPath, isolated)
	seen := make(map[string]struct{}, len(cands))
	for _, cli := range cands {
		clean := filepath.Clean(cli)
		if _, dup := seen[clean]; dup || !FileExistsRegular(clean) {
			continue
		}
		seen[clean] = struct{}{}
		if isOpenCodeV2Binary(ctx, clean) {
			return clean
		}
	}
	return ""
}

func isManagedOpenCodeV2ID(id, prefix string) bool {
	rest, ok := strings.CutPrefix(id, prefix)
	if !ok || len(rest) != 64 {
		return false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func buildManagedOpenCodeV2ID(prefix, accountKey, refreshToken string) string {
	h := sha256.New()
	var lenBuf [8]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(accountKey)))
	h.Write(lenBuf[:])
	h.Write([]byte(accountKey))
	h.Write([]byte(refreshToken))
	return prefix + hex.EncodeToString(h.Sum(nil))
}

func parseOpenCodeIntegrationIDs(stdout []byte, integrationID string) ([]string, error) {
	var integrations []struct {
		ID          string `json:"id"`
		Connections []struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(stdout, &integrations); err != nil {
		return nil, errors.New(i18n.T("ai.hostenv.openCodeV2InvalidList"))
	}
	var ids []string
	for _, it := range integrations {
		if it.ID != integrationID {
			continue
		}
		for _, conn := range it.Connections {
			if conn.Type == "credential" && strings.TrimSpace(conn.ID) != "" {
				ids = append(ids, conn.ID)
			}
		}
	}
	return ids, nil
}

func buildOpenCodeV2ImportPayload(p OpenCodeV2SyncParams, integrationID, prefix string) (string, []byte, error) {
	label := strings.TrimSpace(p.Label)
	if label == "" {
		label = "MoteHalo"
	}
	credID := buildManagedOpenCodeV2ID(prefix, p.AccountKey, p.RefreshToken)
	val := map[string]any{
		"type":    "oauth",
		"refresh": p.RefreshToken,
		"access":  p.AccessToken,
		"expires": p.ExpiresMs,
	}
	if strings.TrimSpace(p.MethodID) != "" {
		val["methodID"] = strings.TrimSpace(p.MethodID)
	}
	if strings.TrimSpace(p.MetadataAccountID) != "" {
		val["metadata"] = map[string]any{"accountID": strings.TrimSpace(p.MetadataAccountID)}
	}
	payload, err := json.Marshal([]map[string]any{{
		"id":            credID,
		"integrationID": integrationID,
		"label":         label,
		"active":        false,
		"value":         val,
	}})
	return credID, payload, err
}

func runOpenCodeV2AuthCLI(ctx context.Context, cli, dataDir string, args []string, stdin []byte) (process.CaptureResult, error) {
	cctx, cancel := context.WithTimeout(ctx, openCodeV2CLITimeout)
	defer cancel()
	res, rErr := process.RunCaptured(cctx, process.CaptureOptions{
		Name:           "opencode-v2-auth",
		Executable:     cli,
		Args:           args,
		WorkDir:        dataDir,
		Stdin:          stdin,
		MaxOutputBytes: 128 * 1024,
	})
	if rErr != nil || res.ExitCode != 0 {
		action := "auth"
		if len(args) > 1 {
			action = args[1]
		}
		return res, fmt.Errorf("%s", i18n.T("ai.hostenv.openCodeV2AuthFail", i18n.Vars{"action": action, "code": res.ExitCode}))
	}
	return res, nil
}

// SyncOpenCodeV2Credential 通过 OpenCode V2 CLI 原子导入、激活并清理托管旧凭据。
// 返回 usedV2=false 时表示未检测到 OpenCode V2，调用方可回退至 V1 auth.json 写入。
func SyncOpenCodeV2Credential(ctx context.Context, p OpenCodeV2SyncParams) (bool, string, error) {
	integrationID := strings.TrimSpace(p.IntegrationID)
	if integrationID == "" {
		return false, "", errors.New(i18n.T("ai.hostenv.openCodeV2IntegrationEmpty"))
	}
	if strings.TrimSpace(p.RefreshToken) == "" {
		return false, "", errors.New(i18n.T("ai.hostenv.openCodeV2MissingRefresh"))
	}
	dataDir := ResolveOpenCodeDataDir(p.HomeDir, p.AppDataDir, p.Isolated)
	if dataDir == "" {
		return false, "", errors.New(i18n.T("ai.hostenv.openCodeV2DataDirErr"))
	}
	cli := strings.TrimSpace(p.CLIPathOverride)
	if cli == "" {
		cli = DetectOpenCodeV2CLI(ctx, p.HomeDir, p.CustomAppPath, p.Isolated)
	}
	if cli == "" {
		if HasOpenCodeV2DB(dataDir, p.Isolated) {
			return true, "", errors.New(i18n.T("ai.hostenv.openCodeV2MissingCLI"))
		}
		return false, "", nil
	}

	prefix := strings.TrimSpace(p.ManagedPrefix)
	if prefix == "" {
		prefix = "cred_motehalo_managed_"
	}
	credID, payload, err := buildOpenCodeV2ImportPayload(p, integrationID, prefix)
	if err != nil {
		return true, "", err
	}

	externalAuthSyncMu.Lock()
	defer externalAuthSyncMu.Unlock()
	_ = os.MkdirAll(dataDir, 0o700)

	if _, err = runOpenCodeV2AuthCLI(ctx, cli, dataDir, []string{"auth", "import"}, payload); err != nil {
		return true, "", err
	}
	if _, err = runOpenCodeV2AuthCLI(ctx, cli, dataDir, []string{"auth", "switch", integrationID, credID}, nil); err != nil {
		return true, "", err
	}
	listRes, err := runOpenCodeV2AuthCLI(ctx, cli, dataDir, []string{"auth", "list", "--format", "json"}, nil)
	if err != nil {
		return true, "", err
	}
	stored, err := parseOpenCodeIntegrationIDs(listRes.Stdout, integrationID)
	if err != nil {
		return true, "", err
	}
	if len(stored) == 0 || stored[0] != credID {
		return true, "", errors.New(i18n.T("ai.hostenv.openCodeV2ActivateUnconfirmed"))
	}
	for _, oldID := range stored[1:] {
		if oldID != credID && isManagedOpenCodeV2ID(oldID, prefix) {
			_, _ = runOpenCodeV2AuthCLI(ctx, cli, dataDir, []string{"auth", "logout", integrationID, oldID}, nil)
		}
	}
	return true, "OpenCode V2 (" + integrationID + ")", nil
}

// RestartOpenCodeDesktop 在非隔离宿主机上可选重启已安装的 OpenCode 桌面客户端。
func RestartOpenCodeDesktop(ctx context.Context, homeDir, customAppPath string, isolated bool) error {
	if isolated {
		return nil
	}
	target := ""
	for _, cand := range openCodeDesktopCandidates(homeDir, customAppPath) {
		if AppTargetExists(cand) {
			target = cand
			break
		}
	}
	if target == "" {
		return nil
	}
	_ = process.StopProcessTreeByImageNames(ctx, []string{"OpenCode.exe", "OpenCode", "opencode-desktop"}, []string{"OpenCode.app/"}, 5*time.Second)
	_, err := process.LaunchDetached(target, nil)
	return err
}
