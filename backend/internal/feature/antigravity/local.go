package antigravity

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"mote/backend/internal/ai/fingerprint"
	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/platform"
	"mote/backend/internal/feature/antigravity/hub"
	"mote/backend/internal/feature/antigravity/proto"
)

const (
	agWinCredMaxPayloadBytes = 2560
	agKeyringService         = "gemini"
)

func agCredSpec() platform.CredentialSpec {
	return platform.CredentialSpec{
		Service:       agKeyringService,
		Account:       agWinCredUser,
		WindowsTarget: agWinCredTarget,
	}
}

type systemCredentialPayload = proto.SystemCredentialPayload

func (p *Plugin) fallbackPath() string {
	return filepath.Join(p.svc.Host.HomeDir(), ".gemini", agFallbackFileName)
}

func (p *Plugin) cliSessionPath() string {
	return filepath.Join(p.svc.Host.HomeDir(), ".gemini", "antigravity-cli", agCLISessionFileName)
}

func (p *Plugin) detectLocalCredential() (bool, string) {
	if raw, found, err := p.svc.Host.Creds().Read(agCredSpec()); err == nil && found && len(raw) > 0 {
		return true, hostenv.OSCredentialStoreLabel() + " (" + agCredSpec().DisplayLabel() + ")"
	}
	fb := p.fallbackPath()
	if hostenv.FileExistsRegular(fb) {
		return true, fb
	}
	if cli := p.cliSessionPath(); hostenv.FileExistsRegular(cli) {
		return true, cli
	}
	if dbs := p.stateDBPaths(); len(dbs) > 0 {
		return true, dbs[0]
	}
	return false, fb
}

func (p *Plugin) extractLocalRefreshToken() (string, error) {
	if raw, found, err := p.svc.Host.Creds().Read(agCredSpec()); err == nil && found {
		if rt := parseSystemRefreshToken(raw); rt != "" {
			return rt, nil
		}
	}
	for _, path := range []string{p.fallbackPath(), p.cliSessionPath()} {
		if raw, err := os.ReadFile(path); err == nil {
			if rt := parseSystemRefreshToken(raw); rt != "" {
				return rt, nil
			}
		}
	}
	for _, dbPath := range p.stateDBPaths() {
		if rt, err := readRefreshTokenFromStateDB(dbPath); err == nil && rt != "" {
			return rt, nil
		}
	}
	return "", errors.New("未在本机 Antigravity 客户端找到已登录凭据，请先登录或使用浏览器 OAuth 授权")
}

func parseSystemRefreshToken(raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "go-keyring-base64:") && len(trimmed)%2 == 0 {
		if decHex, err := hex.DecodeString(trimmed); err == nil {
			cand := strings.TrimSpace(string(decHex))
			if strings.HasPrefix(cand, "{") || strings.HasPrefix(cand, "go-keyring-base64:") {
				trimmed = cand
			}
		}
	}
	if strings.HasPrefix(trimmed, "go-keyring-base64:") {
		if dec, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "go-keyring-base64:")); err == nil {
			trimmed = strings.TrimSpace(string(dec))
		}
	}
	var pl systemCredentialPayload
	if json.Unmarshal([]byte(trimmed), &pl) != nil {
		return ""
	}
	return strings.TrimSpace(pl.Token.RefreshToken)
}

func readRefreshTokenFromStateDB(dbPath string) (string, error) {
	vals, err := hostenv.ReadSQLiteItemTable(dbPath, []string{"antigravityUnifiedStateSync.oauthToken"})
	if err != nil {
		return "", err
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(vals["antigravityUnifiedStateSync.oauthToken"]))
	if err != nil {
		return "", err
	}
	rt := agExtractRefreshTokenFromUnifiedOAuth(blob)
	if rt == "" {
		return "", errors.New("state.vscdb 未解析出 refresh_token")
	}
	return rt, nil
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	rt, err := p.extractLocalRefreshToken()
	if err != nil {
		return nil, err
	}
	tok, _, err := p.refreshToken(ctx, rt)
	if err != nil {
		return nil, err
	}
	ui, err := p.fetchUserInfo(ctx, tok.AccessToken)
	if err != nil {
		return nil, err
	}
	cmd := p.buildOAuthUpsertCmd(ui.Email, ui.displayName(), tok, "")
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) buildOAuthUpsertCmd(email, displayName string, tok tokenResponse, reauthID string) spi.UpsertAccountCmd {
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	expSec := time.Now().Unix() + tok.ExpiresIn
	if tok.ExpiresIn <= 0 {
		expSec = time.Now().Unix() + 3600
	}
	targetID := strings.TrimSpace(reauthID)
	if targetID == "" {
		targetID = spi.StableID("ag", cleanEmail)
	}
	pl := Payload{TokenExpirySec: expSec, OAuthScope: strings.TrimSpace(tok.Scope)}
	return spi.UpsertAccountCmd{
		ID: targetID, Platform: PlatformID, Identity: cleanEmail, DisplayName: displayName,
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken, IDToken: tok.IDToken}),
		Payload:           hostenv.MustMarshalJSON(pl), MarkUsed: true,
	}
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if err := validateSwitchPreconditions(pl, creds.RefreshToken); err != nil {
		return spi.SwitchResult{}, err
	}
	taskID := opts.OperationID
	p.emitSwitchStage(taskID, 1, acc.Identity, "正在刷新并校验 Google Token")

	access, refresh, idTok, expSec, warns, err := p.prepareSwitchToken(ctx, acc, pl, creds)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	cfg := p.loadSettings(ctx)
	restartClient := opts.ShouldRestartClient()
	fbPath, cliDir, cliPath, dbPaths := p.resolveSwitchTargetPaths()
	snapID := p.captureSwitchSnapshot(cfg, fbPath, cliPath, dbPaths)

	target := strings.ToLower(strings.TrimSpace(opts.Target))
	debugArgs, hubsToRestart, foreignFocusHWND, stopWarns := p.stopTargetsForSwitch(ctx, taskID, acc.Identity, target, cfg, opts, restartClient)
	if len(stopWarns) > 0 {
		return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("关闭客户端失败，已取消写入: %s", strings.Join(stopWarns, "；"))
	}

	p.emitSwitchStage(taskID, 3, acc.Identity, "正在并发原子写入三端凭据")
	credPayload, payloadBytes, err := marshalSwitchCredPayloads(access, refresh, idTok, expSec)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	writtenTargets, writeWarns, writeErr := p.writeSwitchTargetsConcurrent(ctx, acc.Identity, pl, cfg, fbPath, cliDir, cliPath, dbPaths, credPayload, payloadBytes, access, refresh, idTok, expSec)
	if writeErr != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, writeErr
	}
	warns = append(warns, writeWarns...)

	restarted, restartWarns := p.restartTargetsAfterSwitch(ctx, taskID, acc.Identity, target, opts.WorkDir, debugArgs, hubsToRestart, foreignFocusHWND, restartClient)
	warns = append(warns, restartWarns...)

	warnText := strings.Join(warns, "；")
	writtenStr := strings.Join(writtenTargets, " | ")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: acc.Identity,
		SnapshotID: snapID, WrittenTarget: writtenStr, Restarted: restarted, RestartWarn: warnText,
	}, nil
}

func (p *Plugin) emitSwitchStage(taskID string, stage int, identity, msg string) {
	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, stage, 4, identity, msg)
	}
}

func (p *Plugin) prepareSwitchToken(ctx context.Context, acc spi.StoredAccount, pl Payload, creds Credentials) (string, string, string, int64, []string, error) {
	access, refresh, idTok, expSec, err := p.ensureFreshToken(ctx, acc, pl, creds)
	if err == nil {
		return access, refresh, idTok, expSec, nil, nil
	}
	if !isAntigravityPermanentAuthError(err) && strings.TrimSpace(creds.AccessToken) != "" && pl.TokenExpirySec > time.Now().Unix()+60 {
		return creds.AccessToken, creds.RefreshToken, creds.IDToken, pl.TokenExpirySec, []string{"刷新 Token 遇临时故障，已使用当前有效凭据继续切号"}, nil
	}
	return "", "", "", 0, nil, fmt.Errorf("切号前刷新 Google Token 失败: %w", err)
}

func (p *Plugin) resolveSwitchTargetPaths() (fbPath, cliDir, cliPath string, dbPaths []string) {
	fbPath = p.fallbackPath()
	cliDir = filepath.Join(p.svc.Host.HomeDir(), ".gemini", "antigravity-cli")
	cliPath = filepath.Join(cliDir, agCLISessionFileName)
	return fbPath, cliDir, cliPath, p.stateDBPaths()
}

func (p *Plugin) captureSwitchSnapshot(cfg Settings, fbPath, cliPath string, dbPaths []string) string {
	if p.svc.SwitchSafety == nil {
		return ""
	}
	var snapFiles []string
	if hostenv.FileExistsRegular(fbPath) {
		snapFiles = append(snapFiles, fbPath)
	}
	if cfg.SyncCLI && hostenv.FileExistsRegular(cliPath) {
		snapFiles = append(snapFiles, cliPath)
	}
	var sqliteSpecs []spi.SQLiteKeyBackupSpec
	if cfg.SyncIDE {
		agStateKeys := []string{
			"antigravityUnifiedStateSync.oauthToken",
			"antigravityUnifiedStateSync.userStatus",
			"antigravityUnifiedStateSync.enterprisePreferences",
			agAuthSyncSecretKey,
			"antigravityOnboarding",
		}
		for _, dbPath := range dbPaths {
			sqliteSpecs = append(sqliteSpecs, spi.SQLiteKeyBackupSpec{DBPath: dbPath, Table: "ItemTable", Keys: agStateKeys})
		}
	}
	return p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, snapFiles, []platform.CredentialSpec{agCredSpec()}, sqliteSpecs)
}

func (p *Plugin) stopTargetsForSwitch(ctx context.Context, taskID, identity, target string, cfg Settings, opts spi.SwitchOptions, restartClient bool) (debugArgs []string, hubsToRestart []hub.Snapshot, foreignFocusHWND uintptr, warns []string) {
	if restartClient && runtime.GOOS == "darwin" && p.svc.Host != nil && !p.svc.Host.IsolatedHost() && target != "cli" {
		hubTarget := spi.NonEmptyOr(target, "desktop")
		if hubs := hub.SnapshotMacSharedHubs(p.svc.Host.HomeDir(), hubTarget, cfg.SyncIDE && restartClient); len(hubs) > 0 {
			var hubWarns []string
			hubsToRestart, hubWarns = hub.StopMacSharedHubs(ctx, hubs)
			warns = append(warns, hubWarns...)
		}
	}
	if !restartClient || target == "cli" {
		return nil, hubsToRestart, 0, warns
	}
	if strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") {
		foreignFocusHWND = p.captureForeignForegroundWindow()
	}
	if p.Scanner != nil {
		p.Scanner.CloseAllROConns()
	}
	debugArgs = p.captureRunningLoopbackDebugArgs(target)
	p.emitSwitchStage(taskID, 2, identity, "正在关闭 Antigravity 客户端进程树")
	stopTarget := target
	if (stopTarget == "" || stopTarget == "desktop") && cfg.SyncIDE {
		stopTarget = ""
	}
	if stopErr := p.StopClient(ctx, stopTarget); stopErr != nil {
		warns = append(warns, "关闭客户端未完全成功: "+stopErr.Error())
	}
	return debugArgs, hubsToRestart, foreignFocusHWND, warns
}

func marshalSwitchCredPayloads(access, refresh, idTok string, expSec int64) (credPayload, payloadBytes []byte, err error) {
	var credPl systemCredentialPayload
	credPl.Token.AccessToken = access
	credPl.Token.TokenType = "Bearer"
	credPl.Token.RefreshToken = refresh
	credPl.Token.Expiry = time.Unix(expSec, 0).UTC().Format("2006-01-02T15:04:05.000000Z")
	credPl.AuthMethod = "consumer"
	credPl.IDToken = idTok
	payloadBytes, err = json.Marshal(credPl)
	if err != nil {
		return nil, nil, err
	}
	if runtime.GOOS == "windows" && len(payloadBytes) > agWinCredMaxPayloadBytes {
		return nil, nil, errors.New("Antigravity 凭据超过 Windows 凭据管理器 2560B 上限，已中止写入")
	}
	credPayload = payloadBytes
	if runtime.GOOS == "darwin" {
		credPayload = []byte("go-keyring-base64:" + base64.StdEncoding.EncodeToString(payloadBytes))
	}
	return credPayload, payloadBytes, nil
}

func (p *Plugin) restartTargetsAfterSwitch(ctx context.Context, taskID, identity, target, workDir string, debugArgs []string, hubsToRestart []hub.Snapshot, foreignFocusHWND uintptr, restartClient bool) (bool, []string) {
	var warns []string
	restarted := false
	if restartClient {
		p.emitSwitchStage(taskID, 4, identity, "正在启动目标客户端")
		var lErr error
		if target == "cli" {
			lErr = p.launchCLI(workDir)
		} else {
			lErr = p.launchClientWithArgs(ctx, target, debugArgs)
		}
		if lErr != nil {
			warns = append(warns, lErr.Error())
		} else {
			restarted = true
			proto.ScheduleForeignFocusRestore(foreignFocusHWND)
		}
	}
	if len(hubsToRestart) > 0 {
		warns = append(warns, hub.RestartMacSharedHubs(ctx, hubsToRestart)...)
	}
	return restarted, warns
}

func validateSwitchPreconditions(pl Payload, refreshToken string) error {
	if strings.TrimSpace(refreshToken) == "" {
		return errors.New("该 Antigravity 账号缺少有效 refresh_token，请先完成 OAuth 授权")
	}
	if strings.EqualFold(pl.ErrorReason, "INVALID_GRANT") {
		return errors.New("该账号授权已失效 (invalid_grant)，请重新 OAuth 授权")
	}
	return nil
}

func injectStateDB(ctx context.Context, dbPath, email string, pl Payload, access, refresh, idTok string, expirySec int64) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=4000")
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	_, _ = conn.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)")
	var currentTopic []byte
	var existingB64 string
	if conn.QueryRowContext(ctx, "SELECT value FROM ItemTable WHERE key = ?", "antigravityUnifiedStateSync.oauthToken").Scan(&existingB64) == nil {
		if dec, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(existingB64)); dErr == nil {
			currentTopic = dec
		}
	}
	topic, _ := agRemoveUnifiedTopicEntry(currentTopic, proto.OAuthTokenSentinelKey)
	if cleaned, rErr := agRemoveUnifiedTopicEntry(topic, proto.AuthContextSentinelKey); rErr == nil {
		topic = cleaned
	}
	oauthInfo := agCreateOAuthInfo(access, refresh, expirySec, pl.IsGCPTos, idTok, email)
	topic = append(topic, agCreateUnifiedTopicEntry(proto.OAuthTokenSentinelKey, oauthInfo)...)
	if _, err = conn.ExecContext(ctx, "INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)",
		"antigravityUnifiedStateSync.oauthToken", base64.StdEncoding.EncodeToString(topic)); err != nil {
		return err
	}
	if email != "" {
		preserve := false
		var curStatusB64 string
		if conn.QueryRowContext(ctx, "SELECT value FROM ItemTable WHERE key = ?", "antigravityUnifiedStateSync.userStatus").Scan(&curStatusB64) == nil {
			if rawSt, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(curStatusB64)); dErr == nil {
				preserve = strings.EqualFold(agExtractUserStatusEmail(rawSt), strings.TrimSpace(email))
			}
		}
		if !preserve {
			userTopic := agCreateUnifiedTopicEntry(proto.UserStatusSentinelKey, agCreateMinimalUserStatusPayload(email))
			_, _ = conn.ExecContext(ctx, "INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)",
				"antigravityUnifiedStateSync.userStatus", base64.StdEncoding.EncodeToString(userTopic))
		}
	}
	if pid := validProjectID(pl.ProjectID); pid != "" {
		entTopic := agCreateUnifiedTopicEntry("enterpriseGcpProjectId", agCreateStringValuePayload(pid))
		_, _ = conn.ExecContext(ctx, "INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)",
			"antigravityUnifiedStateSync.enterprisePreferences", base64.StdEncoding.EncodeToString(entTopic))
	} else {
		_, _ = conn.ExecContext(ctx, "DELETE FROM ItemTable WHERE key = ?", "antigravityUnifiedStateSync.enterprisePreferences")
	}
	_, _ = conn.ExecContext(ctx, "DELETE FROM ItemTable WHERE key = ?", agAuthSyncSecretKey)
	_, _ = conn.ExecContext(ctx, "INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)", "antigravityOnboarding", "true")
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

// --- spi.InstanceCapable 实现（带 AGY_CLI_FORCE_FILE_TOKEN_STORAGE 隔离自检）---

func (p *Plugin) HostDataRoots() []string {
	var out []string
	if p.svc.Host != nil {
		out = append(out, filepath.Join(p.svc.Host.HomeDir(), ".gemini"))
		out = append(out, p.userDataDirs()...)
	}
	return out
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".antigravity", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, ".gemini", agFallbackFileName)) ||
		hostenv.FileExistsRegular(filepath.Join(profileDir, "User", "globalStorage", "state.vscdb"))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	var checks []spi.InstancePreflightCheck
	if acc != nil {
		if err := validateSwitchPreconditions(decodePayload(*acc), p.openCredentials(*acc).RefreshToken); err != nil {
			checks = append(checks, spi.InstancePreflightCheck{Key: "ag_auth", Label: "Google 凭据状态", Status: "block", Message: err.Error()})
		}
	}
	return checks
}

func (p *Plugin) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	prof := req.Instance.ProfileDir
	extraEnv := []string{
		"HOME=" + prof, "USERPROFILE=" + prof, "GEMINI_HOME=" + filepath.Join(prof, ".gemini"),
		agDesktopForceEnv + "=1", agCLIForceProfileEnv + "=1",
	}
	extraEnv = append(extraEnv, req.ProxyEnv...)
	removeEnv := append([]string{
		"ANTIGRAVITY_GEMINI_DIR", "ANTIGRAVITY_APP_DATA_DIR", "JETSKI_OAUTH_TOKEN", "GOOGLE_APPLICATION_CREDENTIALS",
		"GOOGLE_CLOUD_PROJECT", "GOOGLE_CLOUD_QUOTA_PROJECT", "AGY_ACP_CCPA_PROJECT",
	}, req.ProxyRemoveEnv...)

	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if err := p.writeBoundInstanceCreds(ctx, prof, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	if req.Instance.LaunchMode == "cli" {
		bin := p.DetectBinary()
		if bin == "" {
			return spi.InstanceLaunchSpec{}, errors.New("未检测到本机 agy CLI")
		}
		return spi.InstanceLaunchSpec{
			UseTerminal: true, ExePath: bin, Args: req.ExtraArgs, WorkDir: req.Instance.WorkDir,
			ExtraEnv: extraEnv, RemoveEnv: removeEnv, SkipEditorPrefSync: true,
		}, nil
	}
	target := p.resolveTargetExecutable(spi.NonEmptyOr(req.Instance.TargetVariant, "desktop"), req.CustomPaths)
	if target.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError("Antigravity 客户端")
	}
	if !p.svc.Host.IsolatedHost() {
		if err := verifyDesktopIsolationSupport(target.ExePath); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	_ = fingerprint.ApplyVSCodeProxySettings(prof, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + prof}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath: target.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: extraEnv, RemoveEnv: removeEnv,
	}, nil
}

func (p *Plugin) writeBoundInstanceCreds(ctx context.Context, prof string, acc spi.StoredAccount) error {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	access, refresh, idTok, expSec, err := p.ensureFreshToken(ctx, acc, pl, creds)
	if err != nil {
		if !isAntigravityPermanentAuthError(err) && strings.TrimSpace(creds.AccessToken) != "" && pl.TokenExpirySec > time.Now().Unix()+60 {
			access, refresh, idTok, expSec = creds.AccessToken, creds.RefreshToken, creds.IDToken, pl.TokenExpirySec
		} else {
			return fmt.Errorf("刷新 Antigravity 绑定账号凭据失败: %w", err)
		}
	}
	var credPl systemCredentialPayload
	credPl.Token.AccessToken, credPl.Token.TokenType, credPl.Token.RefreshToken = access, "Bearer", refresh
	credPl.Token.Expiry = time.Unix(expSec, 0).UTC().Format("2006-01-02T15:04:05.000000Z")
	credPl.AuthMethod, credPl.IDToken = "consumer", idTok
	if raw, mErr := json.Marshal(credPl); mErr == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(prof, ".gemini", agFallbackFileName), raw, 0o600)
		_ = persistence.AtomicWriteFile(filepath.Join(prof, ".gemini", "antigravity-cli", agCLISessionFileName), raw, 0o600)
	}
	dbPath := filepath.Join(prof, "User", "globalStorage", "state.vscdb")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o700)
	_ = injectStateDB(ctx, dbPath, acc.Identity, pl, access, refresh, idTok, expSec)
	return nil
}
