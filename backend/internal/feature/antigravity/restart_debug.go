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

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/hub"
	"motehalo/backend/internal/feature/antigravity/proto"
)

type agSwitchRestorePlan struct {
	launchTargets    []string
	debugArgsByTgt   map[string][]string
	hubsToRestart    []hub.Snapshot
	foreignFocusHWND uintptr
	postSwitchWarns  []string
}

func (p *Plugin) resolveStopAndRestoreTargets(ctx context.Context, target string, cfg Settings) (stopTargets []string, launchTargets []string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	deskRun := p.isTargetRunning("desktop", p.resolveTargetExecutable("desktop", gs.CustomClientPaths).ExePath)
	ideRun := p.isTargetRunning("ide", p.resolveTargetExecutable("ide", gs.CustomClientPaths).ExePath)

	if target == "ide" {
		if ideRun {
			stopTargets = append(stopTargets, "ide")
		}
		return stopTargets, []string{"ide"}
	}
	if cfg.SyncIDE {
		if deskRun {
			stopTargets = append(stopTargets, "desktop")
		}
		if ideRun {
			stopTargets = append(stopTargets, "ide")
		}
		if len(stopTargets) > 0 {
			return stopTargets, append([]string(nil), stopTargets...)
		}
		return nil, []string{spi.NonEmptyOr(target, "desktop")}
	}
	if deskRun {
		stopTargets = append(stopTargets, "desktop")
	}
	return stopTargets, []string{spi.NonEmptyOr(target, "desktop")}
}

func (p *Plugin) stopTargetsForSwitch(ctx context.Context, taskID, identity, target string, cfg Settings, opts spi.SwitchOptions, dbPaths []string, restartClient bool) (agSwitchRestorePlan, []string) {
	plan := agSwitchRestorePlan{debugArgsByTgt: make(map[string][]string)}
	var warns []string
	if restartClient && runtime.GOOS == "darwin" && p.svc.Host != nil && !p.svc.Host.IsolatedHost() && target != "cli" {
		hubTarget := spi.NonEmptyOr(target, "desktop")
		if hubs := hub.SnapshotMacSharedHubs(p.svc.Host.HomeDir(), hubTarget, cfg.SyncIDE && restartClient); len(hubs) > 0 {
			var hubWarns []string
			plan.hubsToRestart, hubWarns = hub.StopMacSharedHubs(ctx, hubs)
			warns = append(warns, hubWarns...)
		}
	}
	if !restartClient || target == "cli" {
		if target == "cli" {
			warns = append(warns, p.cleanupOrphanAndExternalProcesses(ctx, taskID, identity, cfg, &plan)...)
		}
		return plan, warns
	}
	if strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") {
		plan.foreignFocusHWND = p.captureForeignForegroundWindow()
	}
	if p.Scanner != nil {
		p.Scanner.CloseAllROConns()
	}

	stopTargets, launchTargets := p.resolveStopAndRestoreTargets(ctx, target, cfg)
	plan.launchTargets = launchTargets
	for _, lt := range launchTargets {
		if args := p.captureRunningLoopbackDebugArgs(lt); len(args) > 0 {
			plan.debugArgsByTgt[lt] = args
		}
	}

	usedForceFallback := false
	stopCtx := process.WithStopProgressCallback(ctx, func(ev process.StopProgress) {
		if ev.UsedForceFallback {
			usedForceFallback = true
		}
		switch ev.Phase {
		case "graceful_wait":
			p.emitSwitchPhase(taskID, "stop_client", identity, formatGracefulStopDetail(ev))
		case "force_fallback":
			p.emitSwitchPhase(taskID, "stop_client", identity, i18n.T("antigravity.forceFallbackCleanup", ev.RemainingTotal))
		}
	})

	if len(stopTargets) > 0 {
		p.emitSwitchPhase(taskID, "stop_client", identity, i18n.T("antigravity.sendingGracefulClose"))
		stopTarget := stopTargets[0]
		if len(stopTargets) > 1 {
			stopTarget = ""
		}
		if stopErr := p.StopClient(stopCtx, stopTarget); stopErr != nil {
			warns = append(warns, i18n.T("antigravity.closePartialFailPrefix")+stopErr.Error())
		}
	} else {
		p.emitSwitchPhase(taskID, "stop_client", identity, i18n.T("antigravity.clientNotRunningSkipStop"))
	}

	// 清理任何历史残留的孤儿 language_server / agy --hub 及外部共享凭据的 ACP/CLI 进程，防止后台旧会话反写凭据导致账号回弹。
	warns = append(warns, p.cleanupOrphanAndExternalProcesses(ctx, taskID, identity, cfg, &plan)...)
	if cfg.SyncIDE && len(dbPaths) > 0 {
		for _, dbPath := range dbPaths {
			_ = hostenv.WaitForSQLiteReady(ctx, dbPath, 2500*time.Millisecond)
		}
	}
	if usedForceFallback {
		for _, dir := range p.userDataDirs() {
			_ = hostenv.RepairChromiumCleanExitFlag(dir)
		}
	}
	return plan, warns
}

func (p *Plugin) cleanupOrphanAndExternalProcesses(ctx context.Context, taskID, identity string, cfg Settings, plan *agSwitchRestorePlan) []string {
	if p.svc.Host == nil || p.svc.Host.IsolatedHost() {
		return nil
	}
	stopExt := cfg.ShouldStopExternalACP()
	stopped, summary, orphanWarns := hub.StopOrphanAntigravityServers(ctx, stopExt)
	if stopped > 0 {
		detail := i18n.T("antigravity.cleanedOrphans", stopped)
		if summary != "" {
			detail += i18n.WrapParens(summary)
		}
		p.emitSwitchPhase(taskID, "stop_client", identity, detail)
	}
	if !stopExt {
		if ext := hub.FindRunningExternalACPProcesses(); len(ext) > 0 {
			plan.postSwitchWarns = append(plan.postSwitchWarns,
				i18n.T("antigravity.externalACPStillRunning", hub.FormatExternalSharedSummary(ext)))
		}
	}
	return orphanWarns
}

func formatGracefulStopDetail(ev process.StopProgress) string {
	if ev.RemainingChildren > 0 {
		return i18n.T("antigravity.waitingGracefulWithChildren", ev.RemainingChildren, ev.Elapsed.Seconds())
	}
	return i18n.T("antigravity.waitingGraceful", ev.Elapsed.Seconds())
}

func (p *Plugin) restartTargetsAfterSwitch(ctx context.Context, taskID, identity, target, workDir string, plan agSwitchRestorePlan, restartClient bool) (bool, []string) {
	var warns []string
	restarted := false
	if restartClient {
		p.emitSwitchPhase(taskID, "launch_client", identity, i18n.T("antigravity.launchingClient"))
		if target == "cli" {
			if lErr := p.launchCLI(workDir); lErr != nil {
				warns = append(warns, lErr.Error())
			} else {
				restarted = true
			}
		} else {
			targets := plan.launchTargets
			if len(targets) == 0 {
				targets = []string{spi.NonEmptyOr(target, "desktop")}
			}
			for _, lt := range targets {
				if lErr := p.launchClientWithArgs(ctx, lt, plan.debugArgsByTgt[lt]); lErr != nil {
					warns = append(warns, lErr.Error())
				} else {
					restarted = true
				}
			}
			if restarted {
				proto.ScheduleForeignFocusRestore(plan.foreignFocusHWND)
			}
		}
	}
	if len(plan.hubsToRestart) > 0 {
		warns = append(warns, hub.RestartMacSharedHubs(ctx, plan.hubsToRestart)...)
	}
	return restarted, warns
}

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
	target string,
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
				setFatal(fmt.Errorf("%s: %w", i18n.T("antigravity.writeKeyringFailed"), err))
			} else {
				addWarn(i18n.T("antigravity.writeKeyringFallbackWarn", hostenv.OSCredentialStoreLabel(), err))
			}
			return
		}
		addTarget("Keyring:" + agCredSpec().DisplayLabel())
	}()
	go func() {
		defer wg.Done()
		if err := persistence.AtomicWriteFile(fbPath, payloadBytes, 0o600); err != nil {
			setFatal(fmt.Errorf("%s: %w", i18n.T("antigravity.writeFallbackFailed"), err))
			return
		}
		addTarget(fbPath)
	}()

	if cfg.SyncCLI || target == "cli" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if cliErr := writeCLISessionWithRetry(cliDir, cliPath, payloadBytes); cliErr != nil {
				if target == "cli" {
					setFatal(fmt.Errorf("%s: %w", i18n.T("antigravity.writeCLISessionFailed"), cliErr))
				} else {
					addWarn(i18n.T("antigravity.syncCLISessionWarn", cliErr))
				}
				return
			}
			addTarget(cliPath)
		}()
	}
	if cfg.SyncIDE {
		for _, dbPath := range dbPaths {
			targetDB := dbPath
			wg.Add(1)
			go func() {
				defer wg.Done()
				if dbErr := injectStateDB(ctx, targetDB, identity, pl, access, refresh, idTok, expSec); dbErr != nil {
					addWarn(i18n.T("antigravity.syncIDEDBWarn", dbErr))
				} else {
					addTarget(targetDB)
				}
			}()
		}
	}
	wg.Wait()
	return writtenTargets, warns, fatalErr
}

func writeCLISessionWithRetry(cliDir, cliPath string, payloadBytes []byte) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := os.MkdirAll(cliDir, 0o700); err != nil {
			lastErr = err
		} else if err := persistence.AtomicWriteFile(cliPath, payloadBytes, 0o600); err != nil {
			lastErr = err
		} else {
			return nil
		}
		if attempt < 2 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return lastErr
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
	return errors.New(i18n.T("antigravity.isolationUnsupported"))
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
