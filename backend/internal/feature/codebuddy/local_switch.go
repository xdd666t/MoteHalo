package codebuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codebuddy/session"
)

func (p *Plugin) readLocalTokenFromRoot(dataRoot, partition string) (token, uid string, err error) {
	sess, err := p.readLocalSessionFromRoot(dataRoot, partition)
	return sess.AccessToken, sess.UID, err
}

func buildClientSessionJSON(acc spi.StoredAccount, pl Payload, creds Credentials) string {
	return session.BuildClientSessionJSON(specForPartition(pl.Partition).ClientID, toAccountAuthInput(acc, pl, creds))
}

func (p *Plugin) injectIntoDataRoot(dataRoot string, acc spi.StoredAccount) error {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		return errors.New(i18n.T("codebuddy.missingAccessTokenSwitch"))
	}
	spec := specForPartition(pl.Partition)
	sessionJSON := buildClientSessionJSON(acc, pl, creds)
	if err := hostenv.WriteVSCodeSecretStorageForApp(dataRoot, spec.SafeStorageHints, codebuddySecretExtID, spec.SecretKey, sessionJSON); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codebuddy.writeStateVscdbFailed", spec.DisplayName), err)
	}
	return nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	spec := specForPartition(pl.Partition)
	creds := p.openCredentials(acc)
	label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.Email, acc.Identity))
	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID

	if strings.ToLower(strings.TrimSpace(opts.Target)) == "cli" {
		return p.switchCLITarget(ctx, acc, pl, creds, label, taskID, restart)
	}

	cfg := p.loadSettings(ctx)
	root := p.dataRootForPartition(pl.Partition)
	snapFiles, sqliteSpecs := p.collectSwitchSnapshotTargets(cfg, root, spec)

	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("codebuddy.stageBackupStateVscdb", spec.DisplayName))
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, snapFiles, nil, sqliteSpecs)
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("codebuddy.stageStoppingClient", spec.DisplayName))
		if stopErr := p.StopClient(ctx, pl.Partition); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("codebuddy.stopClientCanceledWrite"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("codebuddy.stageWritingSecretStorage", spec.DisplayName))
	_, prevUID, _ := p.readLocalTokenFromRoot(root, pl.Partition)
	if err := p.injectIntoDataRoot(root, acc); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	targetsDesc, warns := p.syncSwitchLinkages(ctx, cfg, root, prevUID, spec, acc, pl, creds)

	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("codebuddy.stageStartingClient", spec.DisplayName))
		if err := p.LaunchClient(ctx, pl.Partition); err != nil {
			warns = append(warns, err.Error())
		} else {
			restarted = true
		}
	}
	warn := strings.Join(warns, "；")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label, SnapshotID: snapID,
		WrittenTarget: i18n.T("codebuddy.writtenTargetPrefix", strings.Join(targetsDesc, " + ")), Restarted: restarted, RestartWarn: warn,
	}, nil
}

func (p *Plugin) switchCLITarget(ctx context.Context, acc spi.StoredAccount, pl Payload, creds Credentials, label, taskID string, restart bool) (spi.SwitchResult, error) {
	cliPath := p.cliAuthFilePath()
	p.svc.SwitchSafety.EmitStage(taskID, 1, 2, label, i18n.T("codebuddy.stageBackupCLIAuth"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{cliPath}, nil)
	p.svc.SwitchSafety.EmitStage(taskID, 2, 2, label, i18n.T("codebuddy.stageInjectingCLIAuth"))
	writtenPath, err := p.writeCLIAuthFile(acc, pl, creds)
	if err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	token, uid, partition, checkErr := p.readLocalCLIToken()
	if checkErr != nil || token == "" || token != creds.AccessToken || partition != pl.Partition || (uid != "" && pl.UID != "" && uid != pl.UID) {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, errors.New(i18n.T("codebuddy.cliCredentialReadbackMismatch"))
	}
	var warn string
	restarted := false
	if restart {
		if _, lErr := p.LaunchCLI(ctx, "", ""); lErr != nil {
			warn = lErr.Error()
		} else {
			restarted = true
		}
	}
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label, SnapshotID: snapID,
		CredentialsVerified: true, WrittenTarget: i18n.T("codebuddy.writtenCLIAuth", filepath.Base(writtenPath)), Restarted: restarted, RestartWarn: warn,
	}, nil
}

func (p *Plugin) collectSwitchSnapshotTargets(cfg Settings, root string, spec partitionSpec) ([]string, []spi.SQLiteKeyBackupSpec) {
	var snapFiles []string
	sqliteSpecs := []spi.SQLiteKeyBackupSpec{{
		DBPath: hostenv.VSCodeStateDBPath(root), Table: "ItemTable",
		Keys: []string{hostenv.VSCodeSecretStorageKey(codebuddySecretExtID, spec.SecretKey)},
	}}
	if cfg.SyncCLIOnSwitch {
		if cliPath := p.cliAuthFilePath(); cliPath != "" && hostenv.FileExistsRegular(cliPath) {
			snapFiles = append(snapFiles, cliPath)
		}
	}
	if cfg.SyncVSCodeExtOnSwitch {
		if vsDB := hostenv.VSCodeStateDBPath(p.vscodeDataRoot()); hostenv.FileExistsRegular(vsDB) {
			sqliteSpecs = append(sqliteSpecs, spi.SQLiteKeyBackupSpec{
				DBPath: vsDB, Table: "ItemTable",
				Keys: []string{hostenv.VSCodeSecretStorageKey(codebuddySecretExtID, spec.SecretKey)},
			})
		}
	}
	if cfg.SyncJetBrainsOnSwitch {
		cfgRoot, linuxPlugRoot := p.jetbrainsRoots()
		for _, t := range listJetBrainsTargetsIn(cfgRoot, linuxPlugRoot) {
			if t.PluginInstalled {
				sp := filepath.Join(t.ConfigDir, filepath.FromSlash(jetbrainsSecretRelPath))
				if hostenv.FileExistsRegular(sp) {
					snapFiles = append(snapFiles, sp)
				}
			}
		}
	}
	return snapFiles, sqliteSpecs
}

func (p *Plugin) syncSwitchLinkages(ctx context.Context, cfg Settings, root, prevUID string, spec partitionSpec, acc spi.StoredAccount, pl Payload, creds Credentials) ([]string, []string) {
	targetsDesc := []string{fmt.Sprintf("%s state.vscdb (%s)", spec.DisplayName, spec.SecretKey)}
	var warns []string
	if note, w := p.maybeTransferSessionsOnSwitch(ctx, root, prevUID, pl); note != "" || w != "" {
		if note != "" {
			targetsDesc = append(targetsDesc, note)
		}
		if w != "" {
			warns = append(warns, w)
		}
	}
	p.syncTerminalFollowPointerBestEffort(pl.Partition, acc.ID)
	if cfg.SyncCLIOnSwitch {
		if _, err := p.writeCLIAuthFile(acc, pl, creds); err != nil {
			warns = append(warns, i18n.T("codebuddy.cliSyncFailed", err.Error()))
		} else {
			targetsDesc = append(targetsDesc, "CodeBuddy CLI (cbc)")
		}
	}
	if cfg.SyncVSCodeExtOnSwitch {
		if _, err := p.injectVSCodeExtension(acc, pl, creds); err != nil {
			warns = append(warns, i18n.T("codebuddy.vscodeExtSyncFailed", err.Error()))
		} else {
			targetsDesc = append(targetsDesc, i18n.T("codebuddy.vscodeExtLabel"))
		}
	}
	if cfg.SyncJetBrainsOnSwitch {
		writtenJB, err := p.injectJetBrainsPlugins(acc, pl, creds)
		if len(writtenJB) > 0 {
			targetsDesc = append(targetsDesc, i18n.T("codebuddy.jetbrainsCount", len(writtenJB)))
		}
		if err != nil {
			warns = append(warns, i18n.T("codebuddy.jetbrainsSyncFailed", err.Error()))
		}
	}
	return targetsDesc, warns
}

func (p *Plugin) ImportLocal(ctx context.Context, target string) ([]spi.UpsertAccountCmd, error) {
	partitions := []string{PartitionCN, PartitionGlobal}
	if strings.TrimSpace(target) != "" {
		partitions = []string{NormalizePartition(target)}
	}
	var out []spi.UpsertAccountCmd
	for _, part := range partitions {
		root := p.dataRootForPartition(part)
		sess, err := p.readLocalSessionFromRoot(root, part)
		if err != nil || sess.AccessToken == "" {
			continue
		}
		pl, _ := p.fetchAccountsByToken(ctx, part, sess.AccessToken)
		pl.Partition = part
		pl.UID = spi.NonEmptyOr(pl.UID, sess.UID)
		pl.Domain = spi.NonEmptyOr(pl.Domain, sess.Domain)
		if pl.ExpiresAt <= 0 && sess.ExpiresAt > 0 {
			pl.ExpiresAt = sess.ExpiresAt
		}
		creds := Credentials{AccessToken: sess.AccessToken, RefreshToken: sess.RefreshToken}
		var quotaRaw json.RawMessage
		if q, qErr := p.fetchQuota(ctx, pl, sess.AccessToken); qErr == nil {
			pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
		identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.UID, part+"_local")))
		cmd := spi.UpsertAccountCmd{
			Platform:          PlatformID,
			PartitionKey:      part,
			Identity:          identity,
			DisplayName:       spi.NonEmptyOr(pl.Nickname, identity),
			CredentialsSealed: p.sealCredentials(creds),
			Payload:           hostenv.MustMarshalJSON(pl),
			Quota:             quotaRaw,
			LastRefreshedAt:   time.Now().UnixMilli(),
			SetActive:         len(out) == 0,
		}
		out = append(out, cmd)
	}
	if len(out) == 0 {
		if tok, uid, cliPart, err := p.readLocalCLIToken(); err == nil && tok != "" {
			if strings.TrimSpace(target) == "" || NormalizePartition(target) == cliPart {
				pl, _ := p.fetchAccountsByToken(ctx, cliPart, tok)
				pl.Partition = cliPart
				if pl.UID == "" {
					pl.UID = uid
				}
				var quotaRaw json.RawMessage
				if q, qErr := p.fetchQuota(ctx, pl, tok); qErr == nil {
					pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
					quotaRaw = hostenv.MustMarshalJSON(q)
				}
				identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.UID, cliPart+"_cli")))
				out = append(out, spi.UpsertAccountCmd{
					Platform:          PlatformID,
					PartitionKey:      cliPart,
					Identity:          identity,
					DisplayName:       spi.NonEmptyOr(pl.Nickname, identity),
					CredentialsSealed: p.sealCredentials(Credentials{AccessToken: tok}),
					Payload:           hostenv.MustMarshalJSON(pl),
					Quota:             quotaRaw,
					LastRefreshedAt:   time.Now().UnixMilli(),
					SetActive:         true,
				})
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New(i18n.T("codebuddy.noLocalAccountFound"))
	}
	return out, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{p.dataRootForPartition(PartitionCN), p.dataRootForPartition(PartitionGlobal)}
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{
		filepath.Join(p.svc.Host.HomeDir(), ".codebuddy-cn", "extensions"),
		filepath.Join(p.svc.Host.HomeDir(), ".codebuddy", "extensions"),
	}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.IsElectronSafeStorageReady(profileDir) &&
		hostenv.FileExistsRegular(hostenv.VSCodeStateDBPath(profileDir))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "codebuddy_auth", Label: i18n.T("codebuddy.preflightAuthLabel"), Status: "block", Message: i18n.T("codebuddy.preflightAuthExpired"),
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	part := PartitionCN
	if strings.TrimSpace(req.Instance.TargetVariant) != "" {
		part = NormalizePartition(req.Instance.TargetVariant)
	} else if req.BoundAccount != nil {
		part = decodePayload(*req.BoundAccount).Partition
	}
	if req.Instance.LaunchMode == "cli" {
		if req.BoundAccount != nil && !req.UnboundBootstrap {
			pl := decodePayload(*req.BoundAccount)
			creds := p.openCredentials(*req.BoundAccount)
			if _, err := p.writeCLIAuthFile(*req.BoundAccount, pl, creds); err != nil {
				return spi.InstanceLaunchSpec{}, err
			}
		}
		bin := p.detectCLIBinary(req.CustomPaths)
		if bin == "" {
			return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError("CodeBuddy Code CLI (codebuddy/cbc)")
		}
		return spi.InstanceLaunchSpec{
			UseTerminal: true,
			ExePath:     bin, Args: req.ExtraArgs,
			WorkDir:            req.Instance.WorkDir,
			ExtraEnv:           req.ProxyEnv,
			RemoveEnv:          req.ProxyRemoveEnv,
			SkipEditorPrefSync: true,
		}, nil
	}
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		accPart := decodePayload(*req.BoundAccount).Partition
		if accPart != part {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("codebuddy.instancePartitionMismatch", part, accPart))
		}
		if err := p.injectIntoDataRoot(req.Instance.ProfileDir, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.resolveExecutableForPartition(req.CustomPaths, part)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(i18n.T("codebuddy.clientLabel", specForPartition(part).DisplayName))
	}
	_ = fingerprint.ApplyVSCodeProxySettings(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath:    exe.ExePath,
		Args:       args,
		WorkDir:    req.Instance.WorkDir,
		ExtraEnv:   req.ProxyEnv,
		RemoveEnv:  req.ProxyRemoveEnv,
		ImageNames: specForPartition(part).WindowsExes,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	sess, err := p.readLocalSessionFromRoot(profileDir, pl.Partition)
	if err != nil || sess.AccessToken == "" {
		return false
	}
	creds := p.openCredentials(acc)
	if sess.AccessToken == creds.AccessToken && (sess.RefreshToken == "" || sess.RefreshToken == creds.RefreshToken) {
		return false
	}
	creds.AccessToken = sess.AccessToken
	if sess.RefreshToken != "" {
		creds.RefreshToken = sess.RefreshToken
	}
	if sess.ExpiresAt > 0 {
		pl.ExpiresAt = sess.ExpiresAt
	}
	if sess.Domain != "" {
		pl.Domain = sess.Domain
	}
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}

// --- TransferCapable & CockpitImportCapable ---

func (p *Plugin) ImportAliases() []string {
	return []string{"codebuddy", "codebuddy_cn"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"codebuddy_groups", "codebuddy_cn_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	part := NormalizePartition(spi.NonEmptyOr(pl.Partition, cmd.PartitionKey))
	return strings.ToLower(part + ":" + spi.NonEmptyOr(pl.UID, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(cmd.Identity, cmd.ID))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	accessTok := hostenv.FirstString(raw, "access_token", "accessToken")
	if accessTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if hostenv.FirstString(raw, "github_access_token", "windsurf_api_key", "devin_auth1_token", "oidc_client_id") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if lowHint != "" && lowHint != "codebuddy" && lowHint != "codebuddy_cn" && lowHint != "auto" {
		if hostenv.FirstString(raw, "dosage_notify_code", "enterprise_id", "checkin_streak") == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	domain := hostenv.FirstString(raw, "domain")
	part := PartitionCN
	if lowHint == PartitionGlobal {
		part = PartitionGlobal
	} else if lowHint == PartitionCN {
		part = PartitionCN
	} else if rawPart := hostenv.FirstString(raw, "partition", "partitionKey"); rawPart != "" {
		part = NormalizePartition(rawPart)
	} else if strings.Contains(strings.ToLower(domain), "codebuddy.ai") {
		part = PartitionGlobal
	}

	pl := Payload{
		Partition:        part,
		Email:            hostenv.FirstString(raw, "email"),
		UID:              hostenv.FirstString(raw, "uid"),
		Nickname:         hostenv.FirstString(raw, "nickname"),
		EnterpriseID:     hostenv.FirstString(raw, "enterprise_id", "enterpriseId"),
		EnterpriseName:   hostenv.FirstString(raw, "enterprise_name", "enterpriseName"),
		Domain:           domain,
		TokenType:        spi.NonEmptyOr(hostenv.FirstString(raw, "token_type", "tokenType"), "Bearer"),
		PlanType:         hostenv.FirstString(raw, "plan_type", "planType"),
		PaymentType:      hostenv.FirstString(raw, "payment_type", "paymentType"),
		DosageNotifyCode: hostenv.FirstString(raw, "dosage_notify_code", "dosageNotifyCode"),
		DosageNotifyZh:   hostenv.FirstString(raw, "dosage_notify_zh", "dosageNotifyZh"),
	}
	if expMs := hostenv.ParseTimestampMs(raw["expires_at"]); expMs > 0 {
		pl.ExpiresAt = expMs
	}
	identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, pl.UID))
	if identity == "" {
		identity = part + "_" + spi.RandomHex(4)
	}
	idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), part+"_"+strings.ToLower(spi.NonEmptyOr(pl.UID, identity)))
	return spi.UpsertAccountCmd{
		ID:                idSeed,
		Platform:          PlatformID,
		PartitionKey:      part,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(pl.Nickname, identity),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: accessTok, RefreshToken: hostenv.FirstString(raw, "refresh_token", "refreshToken")}),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     []string{pl.UID, pl.Email, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}, true, nil
}

func (p *Plugin) importCBTokenLines(ctx context.Context, trimmed, part string) []spi.UpsertAccountCmd {
	var cmds []spi.UpsertAccountCmd
	for _, line := range strings.Split(trimmed, "\n") {
		rawLine := strings.TrimSpace(line)
		if rawLine == "" {
			continue
		}
		uid, tok := splitUIDAndToken(rawLine)
		pl, _ := p.fetchAccountsByToken(ctx, part, tok)
		pl.Partition = part
		if pl.UID == "" {
			pl.UID = uid
		}
		var quotaRaw json.RawMessage
		if q, qErr := p.fetchQuota(ctx, pl, tok); qErr == nil {
			pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
		identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.UID, part+"_"+spi.RandomHex(4))))
		cmds = append(cmds, spi.UpsertAccountCmd{
			Platform: PlatformID, PartitionKey: part, Identity: identity, DisplayName: spi.NonEmptyOr(pl.Nickname, identity),
			CredentialsSealed: p.sealCredentials(Credentials{AccessToken: tok}), Payload: hostenv.MustMarshalJSON(pl),
			Quota: quotaRaw, LastRefreshedAt: time.Now().UnixMilli(),
		})
	}
	return cmds
}

func (p *Plugin) ImportTokens(ctx context.Context, text, partitionKey string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("codebuddy.pasteTokenOrJSON"))
	}
	part := NormalizePartition(partitionKey)
	var cmds []spi.UpsertAccountCmd
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		for _, it := range session.ExtractImportJSONItems(trimmed) {
			if cmd, ok, err := p.ClaimImportItem(it, part); err == nil && ok {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		cmds = p.importCBTokenLines(ctx, trimmed, part)
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New(i18n.T("codebuddy.noValidAccountCredential"))
	}
	var added, updated int
	for _, cmd := range cmds {
		_, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			return added, updated, err
		}
		if isNew {
			added++
		} else {
			updated++
		}
	}
	return added, updated, nil
}
