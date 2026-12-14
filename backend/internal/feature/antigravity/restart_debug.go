package antigravity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
)

const agyPowertoolsDebugArg = "--remote-debugging-port=0"

func (p *Plugin) captureRunningLoopbackDebugArgs(target string) []string {
	if p.svc.Host != nil && p.svc.Host.IsolatedHost() {
		return nil
	}
	t := strings.ToLower(strings.TrimSpace(target))
	isDesktop := t != "ide"
	wantSubstr := "antigravity"
	if t == "ide" {
		wantSubstr = "antigravity ide"
	}
	for _, proc := range process.SnapshotProcesses() {
		lowName := strings.ToLower(strings.TrimSpace(proc.Name))
		if !strings.Contains(lowName, wantSubstr) || (isDesktop && strings.Contains(lowName, "ide")) {
			continue
		}
		normCmd := strings.ToLower(strings.ReplaceAll(proc.Cmdline, "/", `\`))
		if strings.Contains(normCmd, `\ai_instances\`) {
			continue
		}
		if args := extractSafeLoopbackDebugArgs(splitCmdlineArgs(proc.Cmdline), isDesktop); len(args) > 0 {
			return args
		}
	}
	return nil
}

// isAgyPowertoolsActive 检测本机用户目录下是否已安装且未禁用 agy-powertools 插件。
func (p *Plugin) isAgyPowertoolsActive() bool {
	if p.svc.Host == nil {
		return false
	}
	home := strings.TrimSpace(p.svc.Host.HomeDir())
	if home == "" {
		return false
	}
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "agy-powertools")
	if !hostenv.FileExistsRegular(filepath.Join(pluginDir, "plugin.json")) &&
		!hostenv.FileExistsRegular(filepath.Join(pluginDir, "package.json")) {
		return false
	}
	configPath := filepath.Join(home, ".gemini", "config", "config.json")
	if raw, err := os.ReadFile(configPath); err == nil {
		var cfg struct {
			Plugins map[string]struct {
				Enabled *bool `json:"enabled"`
			} `json:"plugins"`
		}
		if json.Unmarshal(raw, &cfg) == nil {
			if ent, ok := cfg.Plugins["agy-powertools"]; ok && ent.Enabled != nil && !*ent.Enabled {
				return false
			}
		}
	}
	settingsPath := filepath.Join(home, ".gemini", "antigravity", "plugin_data", "agy-powertools", "settings.json")
	if raw, err := os.ReadFile(settingsPath); err == nil {
		var st struct {
			Enabled *bool `json:"enabled"`
		}
		if json.Unmarshal(raw, &st) == nil && st.Enabled != nil && !*st.Enabled {
			return false
		}
	}
	return true
}

// resolveLaunchDebugArgs 为桌面端启动补齐所需调试参数：保留已捕获参数；若缺失且 agy-powertools 已启用则补全 --remote-debugging-port=0。
func (p *Plugin) resolveLaunchDebugArgs(target string, extraArgs []string) []string {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "ide" || t == "cli" || hasRemoteDebugPortArg(extraArgs) || !p.isAgyPowertoolsActive() {
		return extraArgs
	}
	out := make([]string, len(extraArgs), len(extraArgs)+1)
	copy(out, extraArgs)
	return append(out, agyPowertoolsDebugArg)
}

// ReconcileInstanceWriteback 将隔离实例内自动续期产生的最新 OAuth 凭据安全写回账号库。
func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	if p.svc.Store == nil || strings.TrimSpace(profileDir) == "" || strings.TrimSpace(acc.ID) == "" {
		return false
	}
	diskPl, diskEmail, found := readInstanceDiskCreds(profileDir)
	if !found {
		return false
	}
	if diskEmail != "" && acc.Identity != "" && !strings.EqualFold(diskEmail, strings.TrimSpace(acc.Identity)) {
		return false
	}
	creds := p.openCredentials(acc)
	pl := decodePayload(acc)
	newAT := strings.TrimSpace(diskPl.Token.AccessToken)
	newRT := strings.TrimSpace(diskPl.Token.RefreshToken)
	newID := strings.TrimSpace(diskPl.IDToken)
	var newExp int64
	if ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(diskPl.Token.Expiry)); err == nil {
		newExp = ts.Unix()
	}
	if newAT == creds.AccessToken && (newRT == "" || newRT == creds.RefreshToken) && (newID == "" || newID == creds.IDToken) {
		return false
	}
	if newExp > 0 && pl.TokenExpirySec > 0 && newExp < pl.TokenExpirySec && newRT == creds.RefreshToken {
		return false
	}
	creds.AccessToken = newAT
	if newRT != "" {
		creds.RefreshToken = newRT
	}
	if newID != "" {
		creds.IDToken = newID
	}
	if newExp > 0 {
		pl.TokenExpirySec = newExp
	}
	sealed := p.sealCredentials(creds)
	_, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}

func readInstanceDiskCreds(profileDir string) (systemCredentialPayload, string, bool) {
	candidates := []string{
		filepath.Join(profileDir, ".gemini", agFallbackFileName),
		filepath.Join(profileDir, ".gemini", "antigravity-cli", agCLISessionFileName),
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) == 0 {
			continue
		}
		trimmed := strings.TrimSpace(string(raw))
		if strings.HasPrefix(trimmed, "go-keyring-base64:") {
			if dec, dErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "go-keyring-base64:")); dErr == nil {
				trimmed = strings.TrimSpace(string(dec))
			}
		}
		var doc map[string]any
		var cand systemCredentialPayload
		if json.Unmarshal([]byte(trimmed), &doc) != nil || json.Unmarshal([]byte(trimmed), &cand) != nil || strings.TrimSpace(cand.Token.AccessToken) == "" {
			continue
		}
		diskEmail := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(
			hostenv.FirstString(doc, "id_token_email"),
			extractJWTEmailClaim(cand.IDToken),
		)))
		return cand, diskEmail, true
	}
	return systemCredentialPayload{}, "", false
}

func (p *Plugin) captureForeignForegroundWindow() uintptr {
	if p.svc.Host != nil && p.svc.Host.IsolatedHost() {
		return 0
	}
	hwnd, pid := process.CaptureForegroundWindow()
	if hwnd == 0 || pid == 0 {
		return 0
	}
	for _, ap := range process.FindPIDsByImageNames([]string{"Antigravity.exe", "Antigravity IDE.exe"}) {
		if ap == pid {
			return 0
		}
	}
	return hwnd
}

// writeSwitchTargetsConcurrent 并发原子写入 Keyring、Desktop 回退文件、CLI 会话与所有 IDE state.vscdb，将写盘阶段压缩至 <15ms。
func (p *Plugin) writeSwitchTargetsConcurrent(
	ctx context.Context,
	identity string,
	pl Payload,
	cfg Settings,
	fbPath, cliDir, cliPath string,
	dbPaths []string,
	credPayload, payloadBytes []byte,
	access, refresh, idTok string,
	expSec int64,
) (writtenTargets []string, warns []string, fatalErr error) {
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	addTarget := func(t string) {
		mu.Lock()
		writtenTargets = append(writtenTargets, t)
		mu.Unlock()
	}
	addWarn := func(w string) {
		mu.Lock()
		warns = append(warns, w)
		mu.Unlock()
	}
	setFatal := func(err error) {
		mu.Lock()
		if fatalErr == nil {
			fatalErr = err
		}
		mu.Unlock()
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := p.svc.Host.Creds().Write(agCredSpec(), credPayload); err != nil {
			if runtime.GOOS == "windows" {
				setFatal(fmt.Errorf("写入 Antigravity 系统凭据失败: %w", err))
			} else {
				addWarn(fmt.Sprintf("写入 %s 失败（已回退磁盘凭据文件）: %v", hostenv.OSCredentialStoreLabel(), err))
			}
			return
		}
		addTarget("Keyring:" + agCredSpec().DisplayLabel())
	}()
	go func() {
		defer wg.Done()
		if err := persistence.AtomicWriteFile(fbPath, payloadBytes, 0o600); err != nil {
			setFatal(fmt.Errorf("写入 Antigravity 桌面回退凭据失败: %w", err))
			return
		}
		addTarget(fbPath)
	}()

	if cfg.SyncCLI {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if os.MkdirAll(cliDir, 0o700) == nil && persistence.AtomicWriteFile(cliPath, payloadBytes, 0o600) == nil {
				addTarget(cliPath)
			}
		}()
	}
	if cfg.SyncIDE {
		for _, dbPath := range dbPaths {
			targetDB := dbPath
			wg.Add(1)
			go func() {
				defer wg.Done()
				if dbErr := injectStateDB(ctx, targetDB, identity, pl, access, refresh, idTok, expSec); dbErr != nil {
					addWarn(fmt.Sprintf("同步 IDE state.vscdb 失败: %v", dbErr))
				} else {
					addTarget(targetDB)
				}
			}()
		}
	}
	wg.Wait()
	return writtenTargets, warns, fatalErr
}

var (
	isoProbeMu    sync.Mutex
	isoProbeCache = make(map[string]struct {
		size, mod int64
		ok        bool
	})
)

func verifyDesktopIsolationSupport(exePath string) error {
	installDir := filepath.Dir(exePath)
	dirs := []string{
		installDir,
		filepath.Join(installDir, "resources", "app", "extensions", "antigravity", "bin"),
		filepath.Join(installDir, "resources", "app", "bin"),
		filepath.Join(installDir, "resources", "bin"),
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(exePath)), ".app") {
		dirs = append(dirs,
			filepath.Join(exePath, "Contents", "Resources", "app", "extensions", "antigravity", "bin"),
			filepath.Join(exePath, "Contents", "Resources", "app", "bin"),
			filepath.Join(exePath, "Contents", "Resources", "bin"),
		)
	}
	cands := findLanguageServerCandidates(dirs)
	if len(cands) == 0 {
		return nil
	}
	for _, c := range cands {
		if checkBinaryIsolationSupport(c) {
			return nil
		}
	}
	return errors.New("当前安装的 Antigravity Desktop 不支持 AGY_CLI_FORCE_FILE_TOKEN_STORAGE 文件隔离，已阻止多开以防覆盖全局凭据")
}

func findLanguageServerCandidates(dirs []string) []string {
	var cands []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "language_server") {
				cands = append(cands, filepath.Join(d, e.Name()))
			}
		}
	}
	return cands
}

func checkBinaryIsolationSupport(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	isoProbeMu.Lock()
	ent, ok := isoProbeCache[path]
	isoProbeMu.Unlock()
	if ok && ent.size == st.Size() && ent.mod == st.ModTime().UnixNano() {
		return ent.ok
	}
	found := fileContainsMarker(path, []byte(agDesktopForceEnv))
	isoProbeMu.Lock()
	isoProbeCache[path] = struct {
		size, mod int64
		ok        bool
	}{size: st.Size(), mod: st.ModTime().UnixNano(), ok: found}
	isoProbeMu.Unlock()
	return found
}

func fileContainsMarker(path string, needle []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 256*1024+len(needle))
	carry := 0
	for {
		n, rErr := f.Read(buf[carry : carry+256*1024])
		if n > 0 {
			win := buf[:carry+n]
			if bytes.Contains(win, needle) {
				return true
			}
			ov := min(len(needle)-1, len(win))
			copy(buf[:ov], win[len(win)-ov:])
			carry = ov
		}
		if rErr == io.EOF || rErr != nil {
			return false
		}
	}
}
