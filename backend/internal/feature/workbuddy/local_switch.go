package workbuddy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/workbuddy/codec"
)

func (p *Plugin) detectLocalCredential() (bool, string) {
	for _, part := range []string{PartitionCN, PartitionGlobal} {
		authFile := p.authFilePathFor(part)
		if hostenv.FileExistsRegular(authFile) && !hostenv.FileExistsRegular(logoutMarkerPath(authFile)) {
			return true, authFile
		}
	}
	legacyDB := filepath.Join(p.svc.Host.AppDataDir(), "WorkBuddy", "User", "globalStorage", "state.vscdb")
	if hostenv.FileExistsRegular(legacyDB) {
		return true, legacyDB
	}
	return false, p.authFilePath()
}

func (p *Plugin) ImportLocal(ctx context.Context, target string) ([]spi.UpsertAccountCmd, error) {
	parts := []string{PartitionCN, PartitionGlobal}
	if strings.TrimSpace(target) != "" {
		parts = []string{NormalizePartition(target)}
	}
	var out []spi.UpsertAccountCmd
	var lastErr error
	for _, part := range parts {
		authFile := p.authFilePathFor(part)
		var secret string
		if hostenv.FileExistsRegular(authFile) && !hostenv.FileExistsRegular(logoutMarkerPath(authFile)) {
			raw, err := os.ReadFile(authFile)
			if err != nil {
				lastErr = fmt.Errorf("%s: %w", i18n.T("workbuddy.readLocalAuthFailed", specForPartition(part).DisplayName), err)
				continue
			}
			secret = string(raw)
		} else if part == PartitionCN {
			legacy, err := readLegacyStateDB(p.svc.Host.AppDataDir())
			if err != nil || strings.TrimSpace(legacy) == "" {
				continue
			}
			secret = legacy
		} else {
			continue
		}
		parsed, err := p.parseLocalSecretFor(ctx, part, secret)
		if err != nil {
			lastErr = err
			continue
		}
		parsed.Partition = part
		if prof, pErr := p.fetchAccountsByToken(ctx, part, parsed.AccessToken); pErr == nil {
			parsed.UID = spi.NonEmptyOr(prof.UID, parsed.UID)
			parsed.Nickname = spi.NonEmptyOr(prof.Nickname, parsed.Nickname)
			if prof.Email != "" && prof.Email != "unknown" {
				parsed.Email = prof.Email
			}
			parsed.EnterpriseID = spi.NonEmptyOr(prof.EnterpriseID, parsed.EnterpriseID)
			parsed.EnterpriseName = spi.NonEmptyOr(prof.EnterpriseName, parsed.EnterpriseName)
			if parsed.ProfileRaw == nil {
				parsed.ProfileRaw = prof.ProfileRaw
			}
		}
		cmd := p.buildUpsertCmd(parsed)
		cmd.SetActive = len(out) == 0
		out = append(out, cmd)
	}
	if len(out) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New(i18n.T("workbuddy.localAuthNotFound", p.authFilePath()))
	}
	return out, nil
}

func (p *Plugin) parseLocalSecretFor(ctx context.Context, partition, secret string) (wbUpsertInput, error) {
	trimmed := strings.TrimSpace(secret)
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil && parsed != nil {
		if containsWBEncryptedWrapper(parsed) {
			key, kErr := p.getOfficialKeyFor(ctx, partition)
			if kErr != nil {
				return wbUpsertInput{}, kErr
			}
			if dErr := decodeWBSessionWithKey(parsed, key); dErr != nil {
				if dErr.Error() == wbKeyMismatchMsg() {
					p.invalidateOfficialKey(partition)
				}
				return wbUpsertInput{}, dErr
			}
		}
		rawTok := extractWBJSONAccessToken(parsed)
		if rawTok == "" {
			return wbUpsertInput{}, errors.New(i18n.T("workbuddy.loginInfoMissingAccessToken"))
		}
		uidFromTok, cleanTok := extractWBTokenParts(rawTok)
		accObj, _ := parsed["account"].(map[string]any)
		authObj, _ := parsed["auth"].(map[string]any)
		uid := spi.NonEmptyOr(hostenv.FirstString(parsed, "uid"), spi.NonEmptyOr(hostenv.FirstString(accObj, "uid", "id"), uidFromTok))
		nick := spi.NonEmptyOr(hostenv.FirstString(parsed, "nickname", "name"), hostenv.FirstString(accObj, "nickname", "label"))
		email := spi.NonEmptyOr(hostenv.FirstString(parsed, "email"), spi.NonEmptyOr(hostenv.FirstString(accObj, "email"), hostenv.FirstString(authObj, "email")))
		email = spi.NonEmptyOr(email, spi.NonEmptyOr(nick, spi.NonEmptyOr(uid, "unknown")))
		expAt := parseWBTokenExpiryMs(parsed)
		if expAt == 0 {
			expAt = parseWBTokenExpiryMs(authObj)
		}
		return wbUpsertInput{
			Email: email, UID: uid, Nickname: nick,
			EnterpriseID:   spi.NonEmptyOr(hostenv.FirstString(parsed, "enterpriseId", "enterprise_id"), hostenv.FirstString(accObj, "enterpriseId", "enterprise_id")),
			EnterpriseName: spi.NonEmptyOr(hostenv.FirstString(parsed, "enterpriseName", "enterprise_name"), hostenv.FirstString(accObj, "enterpriseName", "enterprise_name")),
			AccessToken:    cleanTok,
			RefreshToken:   spi.NonEmptyOr(hostenv.FirstString(parsed, "refreshToken", "refresh_token"), hostenv.FirstString(authObj, "refreshToken", "refresh_token")),
			TokenType:      spi.NonEmptyOr(hostenv.FirstString(parsed, "tokenType", "token_type"), spi.NonEmptyOr(hostenv.FirstString(authObj, "tokenType", "token_type"), "Bearer")),
			ExpiresAt:      expAt,
			Domain:         spi.NonEmptyOr(hostenv.FirstString(parsed, "domain"), hostenv.FirstString(authObj, "domain")),
			AuthRaw:        parsed, ProfileRaw: accObj,
		}, nil
	}
	uidFromTok, cleanTok := extractWBTokenParts(trimmed)
	if cleanTok == "" {
		return wbUpsertInput{}, errors.New(i18n.T("workbuddy.parseLoginCredFailed"))
	}
	return wbUpsertInput{Email: spi.NonEmptyOr(uidFromTok, "unknown"), UID: uidFromTok, AccessToken: cleanTok, TokenType: "Bearer"}, nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.AccessToken) == "" {
		return spi.SwitchResult{}, errors.New(i18n.T("workbuddy.accountMissingAccessToken"))
	}
	pl := decodePayload(acc)
	label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UID)))
	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	spec := specForPartition(pl.Partition)
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("workbuddy.stageSnapshot"))
	authFile := p.authFilePathFor(pl.Partition)
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{authFile, logoutMarkerPath(authFile)}, nil)

	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("workbuddy.stageClosingPrefix")+spec.DisplayName+i18n.T("workbuddy.clientSuffix"))
		if stopErr := p.StopClient(ctx, pl.Partition); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("workbuddy.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("workbuddy.stageWritingPrefix")+spec.DisplayName+i18n.T("workbuddy.stageWritingSuffix"))
	prevUID, prevEnt := p.captureSourceUIDBeforeSwitch(ctx, authFile, pl.Partition, pl.UID)
	if err := p.writeSessionToFile(ctx, authFile, acc, true); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	transferNote, transferWarn := p.maybeTransferSessionsOnSwitch(ctx, prevUID, prevEnt, pl)
	var warns []string
	if transferWarn != "" {
		warns = append(warns, transferWarn)
	}
	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("workbuddy.stageStartingPrefix")+spec.DisplayName)
		if err := p.LaunchClient(ctx, pl.Partition); err != nil {
			warns = append(warns, err.Error())
		} else {
			restarted = true
		}
	}
	restartWarn := strings.Join(warns, "；")
	writtenTarget := authFile
	if transferNote != "" {
		writtenTarget += " | " + transferNote
	}
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label,
		SnapshotID: snapID, WrittenTarget: writtenTarget, Restarted: restarted, RestartWarn: restartWarn,
	}, nil
}

func (p *Plugin) writeSessionToFile(ctx context.Context, authFile string, acc spi.StoredAccount, checkConcurrent bool) error {
	creds := p.openCredentials(acc)
	accessToken := strings.TrimSpace(creds.AccessToken)
	if accessToken == "" {
		return errors.New(i18n.T("workbuddy.accountMissingAccessToken"))
	}
	if err := os.MkdirAll(filepath.Dir(authFile), 0o700); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("workbuddy.prepareCredDirFailed"), err)
	}
	markerPath := logoutMarkerPath(authFile)
	markerHashBefore, hasMarkerBefore := codec.ReadFileSHA256(markerPath)
	existingBytes, existingHash, existingJSON, hasExisting, err := codec.ReadExistingSessionFile(authFile)
	if err != nil {
		return err
	}
	authRaw, profileRaw := codec.UnmarshalOptionalJSON(creds.AuthRaw), codec.UnmarshalOptionalJSON(creds.ProfileRaw)
	pl := decodePayload(acc)
	encrypt := containsWBEncryptedWrapper(existingJSON) || containsWBEncryptedWrapper(authRaw) || containsWBEncryptedWrapper(profileRaw)
	wbKey, err := p.decryptWBSessionInputs(ctx, pl.Partition, encrypt, existingJSON, authRaw, &profileRaw)
	if err != nil {
		return err
	}
	toWrite := buildWBClientSession(pl, accessToken, creds.RefreshToken, authRaw, profileRaw, existingJSON)
	if encrypt {
		toWrite, err = encodeWBSessionWithKey(toWrite, wbKey)
		if err != nil {
			return err
		}
	}
	encoded, err := json.MarshalIndent(toWrite, "", "  ")
	if err != nil {
		return err
	}
	if checkConcurrent && hasExisting {
		if curBytes, rErr := os.ReadFile(authFile); rErr == nil && !bytes.Equal(existingBytes, curBytes) && sha256.Sum256(curBytes) != existingHash {
			return errors.New(i18n.T("workbuddy.concurrentUpdateAborted"))
		}
	}
	if err = persistence.AtomicWriteFile(authFile, append(encoded, '\n'), 0o600); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("workbuddy.writeLoginFileFailed"), err)
	}
	if hasMarkerBefore {
		if curHash, ok := codec.ReadFileSHA256(markerPath); ok && curHash == markerHashBefore {
			_ = os.Remove(markerPath)
		}
	}
	return codec.VerifyWrittenSessionFile(authFile, accessToken, encrypt, wbKey)
}

func (p *Plugin) decryptWBSessionInputs(ctx context.Context, partition string, encrypt bool, existingJSON, authRaw map[string]any, profileRaw *map[string]any) (*wbOfficialKey, error) {
	if !encrypt {
		return nil, nil
	}
	wbKey, err := p.getOfficialKeyFor(ctx, partition)
	if err != nil {
		return nil, err
	}
	if existingJSON != nil {
		if err := decodeWBSessionWithKey(existingJSON, wbKey); err != nil {
			return nil, err
		}
	}
	if authRaw != nil {
		if err := decodeWBSessionWithKey(authRaw, wbKey); err != nil {
			return nil, err
		}
	}
	if *profileRaw != nil {
		wrap := map[string]any{"account": *profileRaw}
		if err := decodeWBSessionWithKey(wrap, wbKey); err != nil {
			return nil, err
		}
		*profileRaw, _ = wrap["account"].(map[string]any)
	}
	return wbKey, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.AppDataDir(), "WorkBuddy")}
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".workbuddy", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	for _, part := range []string{PartitionCN, PartitionGlobal} {
		af := instanceAuthFilePathFor(profileDir, part)
		if hostenv.FileExistsRegular(af) && !hostenv.FileExistsRegular(logoutMarkerPath(af)) {
			return true
		}
	}
	return false
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{Key: "wb_auth", Label: i18n.T("workbuddy.credLabel"), Status: "block", Message: i18n.T("workbuddy.reauthRequired")}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	part := PartitionCN
	if strings.TrimSpace(req.Instance.TargetVariant) != "" {
		part = NormalizePartition(req.Instance.TargetVariant)
	} else if req.BoundAccount != nil {
		part = decodePayload(*req.BoundAccount).Partition
	}
	exe := p.resolveExecutableForPartition(req.CustomPaths, part)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("workbuddy.clientExeNotDetected", specForPartition(part).DisplayName))
	}
	prof := req.Instance.ProfileDir
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if req.BoundAccount.RequiresReauth {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("workbuddy.instanceReauthBlocked"))
		}
		accPart := decodePayload(*req.BoundAccount).Partition
		if accPart != part {
			return spi.InstanceLaunchSpec{}, errors.New(i18n.T("workbuddy.instancePartitionMismatch", part, accPart))
		}
		if err := p.writeSessionToFile(ctx, instanceAuthFilePathFor(prof, part), *req.BoundAccount, false); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	_ = fingerprint.ApplyVSCodeProxySettings(prof, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	extraEnv := append([]string{"HOME=" + prof, "USERPROFILE=" + prof, "LOCALAPPDATA=" + filepath.Join(prof, "localappdata")}, req.ProxyEnv...)
	args := append([]string{"--user-data-dir=" + prof}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath: exe.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: extraEnv, RemoveEnv: req.ProxyRemoveEnv, ImageNames: specForPartition(part).ExeNames,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	af := instanceAuthFilePathFor(profileDir, pl.Partition)
	if !hostenv.FileExistsRegular(af) || hostenv.FileExistsRegular(logoutMarkerPath(af)) {
		return false
	}
	raw, err := os.ReadFile(af)
	if err != nil || len(raw) == 0 {
		return false
	}
	parsed, err := p.parseLocalSecretFor(ctx, pl.Partition, string(raw))
	if err != nil || parsed.AccessToken == "" || parsed.ExpiresAt <= pl.ExpiresAt {
		return false
	}
	if pl.UID != "" && parsed.UID != "" && !strings.EqualFold(pl.UID, parsed.UID) {
		return false
	}
	creds := p.openCredentials(acc)
	creds.AccessToken = parsed.AccessToken
	if parsed.RefreshToken != "" {
		creds.RefreshToken = parsed.RefreshToken
	}
	pl.ExpiresAt = parsed.ExpiresAt
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}
