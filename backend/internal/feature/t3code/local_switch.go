package t3code

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func (p *Plugin) defaultStateDir() string {
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		if envHome := strings.TrimSpace(os.Getenv("T3CODE_HOME")); envHome != "" {
			return filepath.Join(envHome, "userdata")
		}
	}
	home := "."
	if p.svc.Host != nil && strings.TrimSpace(p.svc.Host.HomeDir()) != "" {
		home = p.svc.Host.HomeDir()
	}
	return filepath.Join(home, ".t3", "userdata")
}

func stateDirForInstanceRoot(profileDir string) string {
	return filepath.Join(profileDir, "t3", "userdata")
}

func clerkTokensPath(stateDir string) string {
	return filepath.Join(stateDir, clerkDirName, clerkFileName)
}

func settingsJSONPath(stateDir string) string {
	return filepath.Join(stateDir, "settings.json")
}

func tokenFingerprint(jwt string) string {
	trimmed := strings.TrimSpace(jwt)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

func accountIDFromSeed(seed string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(seed))))
	return "t3code_" + hex.EncodeToString(sum[:12])
}

type clerkClaims struct {
	UserID    string
	SessionID string
	Email     string
	Name      string
	ExpiresAt int64
}

func parseClerkJWT(rawJWT string) clerkClaims {
	parts := strings.Split(strings.TrimSpace(rawJWT), ".")
	if len(parts) < 2 {
		return clerkClaims{}
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		if padded, pErr := base64.URLEncoding.DecodeString(parts[1]); pErr == nil {
			payloadBytes = padded
		} else {
			return clerkClaims{}
		}
	}
	var claims map[string]any
	if json.Unmarshal(payloadBytes, &claims) != nil || claims == nil {
		return clerkClaims{}
	}
	var expMs int64
	if expSec, ok := hostenv.JSONInt64Field(claims, "exp"); ok && expSec > 0 {
		if expSec < 1_000_000_000_000 {
			expMs = expSec * 1000
		} else {
			expMs = expSec
		}
	}
	return clerkClaims{
		UserID:    hostenv.FirstString(claims, "sub", "user_id", "userId", "uid"),
		SessionID: hostenv.FirstString(claims, "sid", "jti", "session_id", "sessionId"),
		Email:     hostenv.FirstString(claims, "email", "primary_email", "email_address"),
		Name:      hostenv.FirstString(claims, "name", "username", "full_name"),
		ExpiresAt: expMs,
	}
}

func readClerkTokenFile(stateDir string) (string, map[string]any, error) {
	path := clerkTokensPath(stateDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", nil, fmt.Errorf("%s: %w", i18n.T("t3code.parseClerkTokensFailed"), err)
	}
	jwt := hostenv.FirstString(parsed, clerkJWTKey)
	if jwt == "" {
		return "", parsed, errors.New(i18n.T("t3code.clerkTokensMissingJWT"))
	}
	return jwt, parsed, nil
}

func writeClerkTokenFile(stateDir, jwt string) error {
	path := clerkTokensPath(stateDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	doc := make(map[string]any)
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	doc[clerkJWTKey] = strings.TrimSpace(jwt)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(path, append(out, '\n'), 0o600)
}

func (p *Plugin) buildAccountCmdFromJWT(jwt, stateDir, fallbackEmail, fallbackName, plan string, tags []string, notes string) spi.UpsertAccountCmd {
	jwt = strings.TrimSpace(jwt)
	cl := parseClerkJWT(jwt)
	fp := tokenFingerprint(jwt)
	email := spi.NonEmptyOr(cl.Email, fallbackEmail)
	name := spi.NonEmptyOr(cl.Name, fallbackName)
	identity := spi.NonEmptyOr(email, spi.NonEmptyOr(cl.UserID, "clerk-"+fp[:8]))
	seed := spi.NonEmptyOr(cl.UserID, spi.NonEmptyOr(email, fp))
	pl := Payload{
		Email:            email,
		UserID:           cl.UserID,
		SessionID:        cl.SessionID,
		Name:             name,
		PlanType:         spi.NonEmptyOr(plan, "CLERK"),
		AuthMode:         "clerk",
		TokenFingerprint: fp,
		ExpiresAt:        cl.ExpiresAt,
		StateDir:         stateDir,
	}
	return spi.UpsertAccountCmd{
		ID:                accountIDFromSeed(seed),
		Platform:          PlatformID,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(name, identity),
		Tags:              tags,
		Notes:             notes,
		CredentialsSealed: p.sealCredentials(Credentials{ClerkJWT: jwt}),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     []string{cl.UserID, email, fp},
	}
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	stateDir := p.defaultStateDir()
	jwt, _, err := readClerkTokenFile(stateDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s", i18n.T("t3code.localCredNotFound", clerkTokensPath(stateDir)))
		}
		return nil, err
	}
	cmd := p.buildAccountCmdFromJWT(jwt, stateDir, "", "", "", nil, "")
	if ws, wsErr := p.ListProviderWorkspace(ctx, "__default__"); wsErr == nil {
		bound := 0
		for _, prov := range ws.Providers {
			if prov.BoundAccountID != "" {
				bound++
			}
		}
		cmd.Quota = hostenv.MustMarshalJSON(Quota{
			Plan:           "CLERK",
			HasUsage:       true,
			BoundProviders: bound,
			TotalProviders: len(ws.Providers),
			UpdatedAt:      time.Now().UnixMilli(),
		})
	}
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	creds := p.openCredentials(acc)
	if creds.ClerkJWT == "" {
		return spi.AccountMutation{
			RequiresReauth: hostenv.BoolPtr(true),
			ReauthReason:   hostenv.StrPtr(i18n.T("t3code.missingClerkJWTReimport")),
		}, errors.New(i18n.T("t3code.missingClerkJWT"))
	}
	pl := decodePayload(acc)
	cl := parseClerkJWT(creds.ClerkJWT)
	if cl.Email != "" {
		pl.Email = cl.Email
	}
	if cl.UserID != "" {
		pl.UserID = cl.UserID
	}
	if cl.SessionID != "" {
		pl.SessionID = cl.SessionID
	}
	if cl.Name != "" {
		pl.Name = cl.Name
	}
	if cl.ExpiresAt > 0 {
		pl.ExpiresAt = cl.ExpiresAt
	}
	pl.TokenFingerprint = tokenFingerprint(creds.ClerkJWT)

	nowMs := time.Now().UnixMilli()
	expired := pl.ExpiresAt > 0 && pl.ExpiresAt < nowMs
	q := Quota{
		Plan:      spi.NonEmptyOr(pl.PlanType, "CLERK"),
		HasUsage:  true,
		UpdatedAt: nowMs,
	}
	if ws, err := p.ListProviderWorkspace(ctx, "__default__"); err == nil {
		q.TotalProviders = len(ws.Providers)
		for _, prov := range ws.Providers {
			if prov.BoundAccountID != "" {
				q.BoundProviders++
			}
		}
	}
	mut := spi.AccountMutation{
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(q),
		RequiresReauth:   hostenv.BoolPtr(expired),
		ReauthReason:     hostenv.StrPtr(""),
		QuotaError:       hostenv.StrPtr(""),
		TouchedRefreshed: true,
	}
	if expired {
		mut.ReauthReason = hostenv.StrPtr(i18n.T("t3code.clerkJWTExpired"))
	}
	return mut, nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.ClerkJWT) == "" {
		return spi.SwitchResult{}, errors.New(i18n.T("t3code.accountMissingClerkJWT"))
	}
	pl := decodePayload(acc)
	label := spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Email, acc.Identity))
	stateDir := p.defaultStateDir()
	tokPath := clerkTokensPath(stateDir)
	wantRestart := opts.ShouldRestartClient()

	taskID := opts.OperationID
	var snapID string
	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, 1, 3, label, i18n.T("t3code.stageSaveSnapshot"))
		snapID = p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{tokPath}, nil)
	}

	var warns []string
	if wantRestart {
		if err := p.StopClient(ctx, PlatformID); err != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("t3code.stopFailed"), err)
		}
	}

	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 3, label, i18n.T("t3code.stageWriteClerkCred"))
	}
	if err := writeClerkTokenFile(stateDir, creds.ClerkJWT); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, fmt.Errorf("%s: %w", i18n.T("t3code.writeClerkCredFailed"), err)
	}

	restarted := false
	if wantRestart {
		if p.svc.SwitchSafety != nil {
			if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
				return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
			}
			p.svc.SwitchSafety.EmitStage(taskID, 3, 3, label, i18n.T("t3code.stageRestartClient"))
		}
		if err := p.LaunchClient(ctx, PlatformID); err != nil {
			warns = append(warns, i18n.T("t3code.restartFailedPrefix")+err.Error())
		} else {
			restarted = true
		}
	}
	warnText := strings.Join(warns, "；")
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: i18n.T("t3code.atomicWrotePrefix") + filepath.Base(tokPath),
		Restarted:     restarted,
		RestartWarn:   warnText,
	}, nil
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	running := false
	if p.svc.Host != nil && p.svc.Host.Launcher() != nil {
		running = p.svc.Host.Launcher().IsAnyImageRunning(p.ProcessImageNames(""))
	}
	stateDir := p.defaultStateDir()
	tokPath := clerkTokensPath(stateDir)
	status := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "T3 Code",
		Detected:        exe.ExePath != "" || hostenv.FileExistsRegular(tokPath),
		Running:         running,
		CredentialPath:  tokPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
	}
	jwt, _, err := readClerkTokenFile(stateDir)
	if err != nil {
		return status, activeID
	}
	fp := tokenFingerprint(jwt)
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.TokenFingerprint == fp || tokenFingerprint(p.openCredentials(a).ClerkJWT) == fp {
			status.ActiveAccountID = a.ID
			status.ActiveLabel = spi.NonEmptyOr(pl.Email, a.Identity)
			status.DiskMatched = true
			return status, a.ID
		}
	}
	cl := parseClerkJWT(jwt)
	status.ActiveLabel = spi.NonEmptyOr(cl.Email, cl.UserID)
	return status, activeID
}

func (p *Plugin) HostDataRoots() []string {
	return []string{p.defaultStateDir()}
}

func (p *Plugin) HostExtensionsDirs() []string {
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("t3code.exeNotDetected"))
	}
	t3Home := filepath.Join(req.Instance.ProfileDir, "t3")
	stateDir := stateDirForInstanceRoot(req.Instance.ProfileDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	if req.BoundAccount != nil {
		creds := p.openCredentials(*req.BoundAccount)
		if strings.TrimSpace(creds.ClerkJWT) != "" {
			if err := writeClerkTokenFile(stateDir, creds.ClerkJWT); err != nil {
				return spi.InstanceLaunchSpec{}, err
			}
		}
	}
	extraEnv := append([]string{"T3CODE_HOME=" + t3Home}, req.ProxyEnv...)
	return spi.InstanceLaunchSpec{
		ExePath:            exe.ExePath,
		Args:               append([]string(nil), req.ExtraArgs...),
		ExtraEnv:           extraEnv,
		RemoveEnv:          req.ProxyRemoveEnv,
		ImageNames:         p.ProcessImageNames(""),
		CmdlineMatchSubstr: t3Home,
		SkipEditorPrefSync: true,
	}, nil
}

func (p *Plugin) PreflightInstance(_ context.Context, inst spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	checks := []spi.InstancePreflightCheck{}
	exe := p.ResolveExecutable(nil)
	exeStatus := "pass"
	exeMsg := i18n.T("t3code.exeLocated")
	if exe.ExePath == "" {
		exeStatus = "block"
		exeMsg = i18n.T("t3code.exeNotDetected")
	}
	checks = append(checks, spi.InstancePreflightCheck{
		Key:     "client_exe",
		Label:   i18n.T("t3code.clientLabel"),
		Status:  exeStatus,
		Message: exeMsg,
		Detail:  exe.ExePath,
	})
	if acc != nil {
		hasJWT := strings.TrimSpace(p.openCredentials(*acc).ClerkJWT) != ""
		st := "pass"
		msg := i18n.T("t3code.boundClerkCred")
		if !hasJWT {
			st = "block"
			msg = i18n.T("t3code.boundMissingClerkJWT")
		}
		checks = append(checks, spi.InstancePreflightCheck{
			Key:     "account_cred",
			Label:   i18n.T("t3code.stageBindClerkCred"),
			Status:  st,
			Message: msg,
			Detail:  spi.NonEmptyOr(acc.Identity, acc.ID),
		})
	}
	if inst.ProfileDir != "" {
		checks = append(checks, spi.InstancePreflightCheck{
			Key:     "profile_dir",
			Label:   i18n.T("t3code.isolatedHome"),
			Status:  "pass",
			Message: i18n.T("t3code.isolatedDirReady"),
			Detail:  filepath.Join(inst.ProfileDir, "t3"),
		})
	}
	return checks
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	if p.svc.Store == nil || strings.TrimSpace(profileDir) == "" || strings.TrimSpace(acc.ID) == "" {
		return false
	}
	stateDir := stateDirForInstanceRoot(profileDir)
	jwt, _, err := readClerkTokenFile(stateDir)
	jwt = strings.TrimSpace(jwt)
	if err != nil || jwt == "" {
		return false
	}
	creds := p.openCredentials(acc)
	if tokenFingerprint(jwt) == tokenFingerprint(creds.ClerkJWT) {
		return false
	}
	cl := parseClerkJWT(jwt)
	pl := decodePayload(acc)
	if cl.UserID != "" && pl.UserID != "" && !strings.EqualFold(cl.UserID, pl.UserID) {
		return false
	}
	if cl.Email != "" && pl.Email != "" && !strings.EqualFold(cl.Email, pl.Email) {
		return false
	}
	creds.ClerkJWT = jwt
	if cl.UserID != "" {
		pl.UserID = cl.UserID
	}
	if cl.SessionID != "" {
		pl.SessionID = cl.SessionID
	}
	if cl.Email != "" {
		pl.Email = cl.Email
	}
	if cl.Name != "" {
		pl.Name = cl.Name
	}
	if cl.ExpiresAt > 0 {
		pl.ExpiresAt = cl.ExpiresAt
	}
	pl.TokenFingerprint = tokenFingerprint(jwt)
	sealed := p.sealCredentials(creds)
	expired := pl.ExpiresAt > 0 && pl.ExpiresAt < time.Now().UnixMilli()
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		RequiresReauth:    hostenv.BoolPtr(expired),
	})
	return err == nil
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(clerkTokensPath(stateDirForInstanceRoot(profileDir)))
}
