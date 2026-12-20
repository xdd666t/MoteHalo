package qoder

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/qoder/codec"
)

// SwitchAccount 严格按渠道隔离切号（CN 只写 CN Desktop/CLI，国际只写 Global IDE/Desktop/CLI）。
func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	ch := pl.Channel
	spec := specForChannel(ch)
	creds := p.openCredentials(acc)
	if err := validateChannelMarker(creds.UserInfoRaw, creds.UserPlanRaw, ch); err != nil {
		return spi.SwitchResult{}, errors.New(i18n.T("qoder.channelBlockSwitch", err.Error()))
	}
	accessTok, refreshTok := strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken)
	if accessTok == "" {
		return spi.SwitchResult{}, errors.New(i18n.T("qoder.accountMissingAccessToken"))
	}

	var warnParts []string
	var err error
	accessTok, refreshTok, warnParts, err = p.renewTokenBeforeSwitch(ctx, acc.ID, ch, accessTok, refreshTok, &pl, &creds)
	if err != nil {
		return spi.SwitchResult{}, err
	}

	label := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UserID)))
	deskDir, cliDir := p.desktopDir(ch), p.cliDir(ch)
	deskFile, cliFile := filepath.Join(deskDir, qoderDesktopAuthFile), filepath.Join(cliDir, qoderCLIUserFile)
	ideRoot := p.ideDataRootForChannel(ch, p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths)
	ideDB := filepath.Join(ideRoot, "User", "globalStorage", "state.vscdb")

	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("qoder.stageSnapshotPrefix")+spec.DisplayName+i18n.T("qoder.stageSnapshotSuffix"))
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, []string{deskFile, cliFile}, nil, buildSwitchSQLiteSpecs(spec, ideDB))

	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("qoder.stageClosingPrefix")+spec.DisplayName)
		if stopErr := p.StopClient(ctx, ch); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("qoder.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("qoder.stageInjectingPrefix")+spec.DisplayName+i18n.T("qoder.stageInjectingSuffix"))
	written, writeWarns := p.writeSwitchTargets(spec, acc, pl, creds, accessTok, refreshTok, deskDir, deskFile, cliDir, cliFile, ideRoot, ideDB)
	warnParts = append(warnParts, writeWarns...)
	if len(written) == 0 {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, errors.New(i18n.T("qoder.writeAnyStorageFailed", spec.DisplayName))
	}
	p.recordSwitchTimeline(ctx, acc, pl, ch)

	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("qoder.stageStartingPrefix")+spec.DisplayName)
		if rErr := p.launchSwitchTarget(ctx, spec, ch, opts.Target); rErr != nil {
			warnParts = append(warnParts, rErr.Error())
		} else {
			restarted = true
		}
	}
	warn := strings.Join(warnParts, "；")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label, SnapshotID: snapID,
		WrittenTarget: i18n.T("qoder.writtenTarget", spec.DisplayName, strings.Join(written, "+")),
		Restarted:     restarted, RestartWarn: warn,
	}, nil
}

func (p *Plugin) renewTokenBeforeSwitch(ctx context.Context, accID, ch, accessTok, refreshTok string, pl *Payload, creds *Credentials) (string, string, []string, error) {
	if refreshTok == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt-time.Now().UnixMilli() > qoderRenewalWindowMs {
		return accessTok, refreshTok, nil, nil
	}
	newAT, newRT, newExp, rErr := p.renewDeviceToken(ctx, p.openAPIBase(ch), accessTok, refreshTok)
	if rErr == nil && newAT != "" {
		accessTok, creds.AccessToken = newAT, newAT
		if newRT != "" {
			refreshTok, creds.RefreshToken = newRT, newRT
		}
		if newExp > 0 {
			pl.ExpiresAt = newExp
		}
		if p.svc.Store != nil {
			sealed := p.sealCredentials(*creds)
			_, _ = p.svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
				CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
			})
		}
		return accessTok, refreshTok, nil, nil
	}
	if rErr != nil && strings.Contains(rErr.Error(), "QODER_REAUTH_REQUIRED") {
		return accessTok, refreshTok, nil, errors.New(i18n.T("qoder.refreshTokenInvalid"))
	}
	if rErr != nil {
		return accessTok, refreshTok, []string{i18n.T("qoder.switchRenewTempFail")}, nil
	}
	return accessTok, refreshTok, nil, nil
}

func buildSwitchSQLiteSpecs(spec channelSpec, ideDB string) []spi.SQLiteKeyBackupSpec {
	if !spec.SupportsIDE {
		return nil
	}
	return []spi.SQLiteKeyBackupSpec{{
		DBPath: ideDB,
		Table:  "ItemTable",
		Keys:   []string{qoderIDEKeyUserInfo, qoderIDEKeyUserPlan, qoderIDEKeyCreditUsage, qoderIDEKeyEnterpriseUsage},
	}}
}

func (p *Plugin) writeSwitchTargets(spec channelSpec, acc spi.StoredAccount, pl Payload, creds Credentials, accessTok, refreshTok, deskDir, deskFile, cliDir, cliFile, ideRoot, ideDB string) ([]string, []string) {
	written := make([]string, 0, 3)
	var warns []string
	if codec.WriteEncryptedCLIProfile(cliDir, cliFile, buildClientProfile(acc, pl, creds.UserInfoRaw, accessTok, refreshTok, false)) {
		written = append(written, "CLI")
	}
	if hostenv.IsElectronSafeStorageReady(deskDir) && codec.WriteEncryptedDesktopProfile(deskDir, deskFile, spec.Channel, buildClientProfile(acc, pl, creds.UserInfoRaw, accessTok, refreshTok, true)) {
		written = append(written, "Desktop")
	}
	if spec.SupportsIDE && hostenv.FileExistsRegular(ideDB) {
		if ideErr := p.injectIDEStateDBAt(spec.Channel, ideRoot, ideDB, creds.UserInfoRaw, creds.UserPlanRaw, creds.CreditUsageRaw, accessTok, refreshTok); ideErr != nil {
			warns = append(warns, i18n.T("qoder.syncIDEFailedPrefix")+ideErr.Error())
		} else {
			written = append(written, "IDE")
		}
	}
	return written, warns
}

func (p *Plugin) recordSwitchTimeline(ctx context.Context, acc spi.StoredAccount, pl Payload, ch string) {
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	chCnt := 0
	for _, a := range accs {
		if decodePayload(a).Channel == ch {
			chCnt++
		}
	}
	key := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.DisplayName, pl.UserID))))
	p.svc.Events.RecordUsageTimeline(ch, key, time.Now().UnixMilli(), chCnt)
}

func (p *Plugin) launchSwitchTarget(ctx context.Context, spec channelSpec, ch, target string) error {
	launchTarget := ch
	if strings.EqualFold(strings.TrimSpace(target), "cli") {
		if spec.IsCN {
			launchTarget = "qoder_cn_cli"
		} else {
			launchTarget = "qoder_cli"
		}
	}
	return p.LaunchClient(ctx, launchTarget)
}

func buildClientProfile(acc spi.StoredAccount, pl Payload, info map[string]any, accessTok, refreshTok string, desktop bool) map[string]any {
	return codec.BuildClientProfile(codec.ClientProfileInput{
		UserID: pl.UserID, DisplayName: pl.DisplayName, Email: acc.Identity, ExpiresAt: pl.ExpiresAt,
		Info: info, AccessToken: accessTok, RefreshToken: refreshTok, Desktop: desktop,
	})
}

var buildIDESecretPayloads = codec.BuildIDESecretPayloads

func (p *Plugin) injectIDEStateDBAt(ch, ideRoot, dbPath string, info, plan, usage map[string]any, accessTok, refreshTok string) error {
	if !hostenv.IsElectronSafeStorageReady(ideRoot) {
		return errors.New(i18n.T("qoder.ideSafeStorageUninitialized"))
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return err
	}
	infoCopy, planCopy, personalUsage, enterpriseUsage := buildIDESecretPayloads(ch, info, plan, usage, accessTok, refreshTok)

	encodeBuffer := func(v any) (string, error) {
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		enc, err := encryptQoderSafeStorage(ideRoot, ch, raw)
		if err != nil {
			return "", err
		}
		nums := make([]int, len(enc))
		for i, b := range enc {
			nums[i] = int(b)
		}
		buf, err := json.Marshal(map[string]any{"type": "Buffer", "data": nums})
		return string(buf), err
	}
	valInfo, err := encodeBuffer(infoCopy)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_busy_timeout=3000", filepath.ToSlash(dbPath)))
	if err != nil {
		return err
	}
	defer db.Close()

	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value TEXT)`)
	if _, err := db.Exec(`BEGIN IMMEDIATE`); err != nil {
		return err
	}
	upsert := func(k, v string) error {
		_, e := db.Exec(`INSERT OR REPLACE INTO ItemTable(key, value) VALUES (?, ?)`, k, v)
		return e
	}
	if err := upsert(qoderIDEKeyUserInfo, valInfo); err != nil {
		_, _ = db.Exec(`ROLLBACK`)
		return err
	}
	if planCopy != nil {
		if vp, e := encodeBuffer(planCopy); e == nil {
			_ = upsert(qoderIDEKeyUserPlan, vp)
		}
	}
	if personalUsage != nil {
		if vu, e := encodeBuffer(personalUsage); e == nil {
			_ = upsert(qoderIDEKeyCreditUsage, vu)
		}
	}
	// 第 4 键：始终同步写入 enterpriseUsage（无企业配额时写入加密 null，防止残留上一个企业账号配额）
	if ve, e := encodeBuffer(enterpriseUsage); e == nil {
		_ = upsert(qoderIDEKeyEnterpriseUsage, ve)
	}
	if _, err = db.Exec(`COMMIT`); err != nil {
		return err
	}
	// 写后回读校验，确保 userInfo 已落库
	var checkVal string
	if err := db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, qoderIDEKeyUserInfo).Scan(&checkVal); err != nil || checkVal == "" {
		return errors.New(i18n.T("qoder.ideReadbackFailed"))
	}
	return nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{
		p.desktopDir(ChannelCN),
		p.desktopDir(ChannelGlobal),
		p.ideDataRootForChannel(ChannelCN, nil),
		p.ideDataRootForChannel(ChannelGlobal, nil),
	}
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".qoder", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.IsElectronSafeStorageReady(profileDir)
}

func (p *Plugin) PreflightInstance(_ context.Context, inst spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	var checks []spi.InstancePreflightCheck
	if acc != nil {
		if acc.RequiresReauth {
			checks = append(checks, spi.InstancePreflightCheck{Key: "qoder_auth", Label: i18n.T("qoder.credLabel"), Status: "block", Message: i18n.T("qoder.reloginRequired")})
		}
		if !p.IsInstanceLocalStateReady(inst.ProfileDir) {
			checks = append(checks, spi.InstancePreflightCheck{
				Key: "qoder_local_state", Label: i18n.T("qoder.isolatedLocalState"), Status: "block",
				Message: i18n.T("qoder.isolatedLocalStateHint"),
			})
		}
	}
	return checks
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	ch := ChannelCN
	if strings.TrimSpace(req.Instance.TargetVariant) != "" {
		ch = NormalizeChannel(req.Instance.TargetVariant)
	}
	baseEnv := hostenv.BuildIsolatedDesktopBaseEnv(req.Instance.ProfileDir)
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		acc := *req.BoundAccount
		pl := decodePayload(acc)
		ch = pl.Channel
		spec := specForChannel(ch)
		creds := p.openCredentials(acc)
		if err := validateChannelMarker(creds.UserInfoRaw, creds.UserPlanRaw, ch); err != nil {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("qoder.channelBlockInstance", err.Error()))
		}
		accessTok := strings.TrimSpace(creds.AccessToken)
		refreshTok := strings.TrimSpace(creds.RefreshToken)
		if accessTok == "" {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("qoder.accountMissingAccessToken"))
		}
		cliDir := filepath.Join(req.Instance.ProfileDir, spec.CLIDir, ".auth")
		if req.Fingerprint != nil {
			_ = fingerprint.ApplyCLIMachineID(cliDir, *req.Fingerprint)
		}
		cliProfile := buildClientProfile(acc, pl, creds.UserInfoRaw, accessTok, refreshTok, false)
		if rawCLI, err := json.Marshal(cliProfile); err == nil {
			if encCLI, err := encryptCLIBytes(cliDir, rawCLI); err == nil {
				_ = persistence.AtomicWriteFile(filepath.Join(cliDir, qoderCLIUserFile), encCLI, 0o600)
			}
		}
		if !p.IsInstanceLocalStateReady(req.Instance.ProfileDir) {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("qoder.instanceLocalStateHint"))
		}
		deskProfile := buildClientProfile(acc, pl, creds.UserInfoRaw, accessTok, refreshTok, true)
		rawDesk, err := json.Marshal(deskProfile)
		if err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
		encDesk, err := encryptQoderSafeStorage(req.Instance.ProfileDir, ch, rawDesk)
		if err != nil {
			return spi.InstanceLaunchSpec{}, fmt.Errorf("%s: %w", i18n.T("qoder.encryptInstanceDesktopFailed"), err)
		}
		if err := persistence.AtomicWriteFile(filepath.Join(req.Instance.ProfileDir, qoderDesktopAuthFile), encDesk, 0o600); err != nil {
			return spi.InstanceLaunchSpec{}, fmt.Errorf("%s: %w", i18n.T("qoder.writeInstanceDesktopFailed"), err)
		}
		for _, ov := range qoderDesktopOverlayFiles {
			_ = os.Remove(filepath.Join(req.Instance.ProfileDir, ov))
		}
		if spec.SupportsIDE {
			_ = p.injectIDEStateDBAt(ch, req.Instance.ProfileDir, filepath.Join(req.Instance.ProfileDir, "User", "globalStorage", "state.vscdb"), creds.UserInfoRaw, creds.UserPlanRaw, creds.CreditUsageRaw, accessTok, refreshTok)
		}
	}
	if req.Instance.LaunchMode == "cli" {
		bin := p.detectCLIBinaryForChannel(ch, req.CustomPaths)
		if bin == "" {
			return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(specForChannel(ch).DisplayName + " CLI")
		}
		return spi.InstanceLaunchSpec{
			UseTerminal: true, ExePath: bin, Args: req.ExtraArgs, WorkDir: req.Instance.WorkDir,
			ExtraEnv: append(baseEnv, req.ProxyEnv...), RemoveEnv: req.ProxyRemoveEnv, SkipEditorPrefSync: true,
		}, nil
	}
	exe := p.resolveChannelExecutable(ch, req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(specForChannel(ch).DisplayName + i18n.T("qoder.clientSuffix"))
	}
	_ = fingerprint.ApplyVSCodeProxySettings(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	extraEnv := append(baseEnv, req.ProxyEnv...)
	return spi.InstanceLaunchSpec{
		ExePath: exe.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: extraEnv, RemoveEnv: req.ProxyRemoveEnv,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	if p.svc.Store == nil || strings.TrimSpace(profileDir) == "" || strings.TrimSpace(acc.ID) == "" {
		return false
	}
	pl := decodePayload(acc)
	disk, found := codec.ReadProfileDiskAuth(profileDir, specForChannel(pl.Channel))
	if !found || disk.AccessToken == "" {
		return false
	}
	if disk.UserID != "" && pl.UserID != "" && !strings.EqualFold(disk.UserID, pl.UserID) {
		return false
	}
	if disk.Email != "" && acc.Identity != "" && !strings.EqualFold(acc.Identity, "unknown@qoder.local") && !strings.EqualFold(disk.Email, acc.Identity) {
		return false
	}
	creds := p.openCredentials(acc)
	if disk.AccessToken == creds.AccessToken && (disk.RefreshToken == "" || disk.RefreshToken == creds.RefreshToken) {
		return false
	}
	creds.AccessToken = disk.AccessToken
	if disk.RefreshToken != "" {
		creds.RefreshToken = disk.RefreshToken
	}
	if disk.ExpiresAt > 0 {
		pl.ExpiresAt = disk.ExpiresAt
	}
	sealed := p.sealCredentials(creds)
	_, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}
