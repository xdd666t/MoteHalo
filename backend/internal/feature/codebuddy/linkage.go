package codebuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/feature/codebuddy/session"
)

const (
	codebuddyExtSecretKey       = session.ExtSecretKey
	jetbrainsSecretRelPath      = session.JetBrainsSecretRelPath
	terminalPointerFileName     = session.TerminalPointerFileName
	profileBlockStart           = session.ProfileBlockStart
	profileBlockEnd             = session.ProfileBlockEnd
	codebuddyCLIAuthFileName    = session.CLIAuthFileName
	codebuddyCLIDefaultDomainGL = session.CLIDefaultDomainGL
)

type (
	SessionTransferReport = session.SessionTransferReport
	JetBrainsTarget       = session.JetBrainsTarget
	LinkageStatus         = session.LinkageStatus
	TerminalFollowStatus  = session.TerminalFollowStatus
	xmlSecretEntry        = session.XMLSecretEntry
)

const (
	encUTF8    = session.EncUTF8
	encUTF16LE = session.EncUTF16LE
	encUTF16BE = session.EncUTF16BE
)

var (
	TransferLocalSessions           = session.TransferLocalSessions
	PublishTerminalPointer          = session.PublishTerminalPointer
	ClearTerminalPointerIfMatching  = session.ClearTerminalPointerIfMatching
	splitUIDAndToken                = session.SplitUIDAndToken
	listJetBrainsTargetsIn          = session.ListJetBrainsTargetsIn
	readJetBrainsSecret             = session.ReadJetBrainsSecret
	writeJetBrainsSecret            = session.WriteJetBrainsSecret
	parseJetBrainsSecretEntries     = session.ParseJetBrainsSecretEntries
	buildTerminalProfileBlock       = session.BuildTerminalProfileBlock
	removeManagedProfileBlock       = session.RemoveManagedProfileBlock
	applyManagedProfileBlock        = session.ApplyManagedProfileBlock
	readProfilePreserving           = session.ReadProfilePreserving
	writeProfilePreserving          = session.WriteProfilePreserving
	readCLITokenFromFile            = session.ReadCLITokenFromFile
	cliLogoutMarkerPath             = session.CLILogoutMarkerPath
	serializeJetBrainsSecretEntries = session.SerializeJetBrainsSecretEntries
)

func toAccountAuthInput(acc spi.StoredAccount, pl Payload, creds Credentials) session.AccountAuthInput {
	return session.AccountAuthInput{
		DisplayName: acc.DisplayName, Partition: pl.Partition, Email: pl.Email, UID: pl.UID,
		Nickname: pl.Nickname, EnterpriseID: pl.EnterpriseID, EnterpriseName: pl.EnterpriseName,
		Domain: pl.Domain, TokenType: pl.TokenType, ExpiresAt: pl.ExpiresAt,
		AccessToken: creds.AccessToken, RefreshToken: creds.RefreshToken,
	}
}

func (p *Plugin) extensionDataDir() string {
	if p.svc.Host == nil {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "CodeBuddyExtension", "Data")
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".local", "share", "CodeBuddyExtension", "Data")
	default:
		return filepath.Join(p.svc.Host.LocalAppDir(), "CodeBuddyExtension", "Data")
	}
}

func (p *Plugin) catalogDBPath() string {
	if p.svc.Host == nil {
		return ""
	}
	if !p.svc.Host.IsolatedHost() {
		if envDir := strings.TrimSpace(os.Getenv("CODEBUDDY_CONFIG_DIR")); envDir != "" {
			return filepath.Join(envDir, "codebuddy.db")
		}
	}
	return filepath.Join(p.svc.Host.HomeDir(), ".codebuddy", "codebuddy.db")
}

func (p *Plugin) maybeTransferSessionsOnSwitch(ctx context.Context, userDataDir, sourceUID string, target Payload) (string, string) {
	cfg := p.loadSettings(ctx)
	if !cfg.ShareSessionsOnSwitch || p.svc.Host == nil {
		return "", ""
	}
	sourceUID = strings.TrimSpace(sourceUID)
	targetUID := strings.TrimSpace(target.UID)
	if sourceUID == "" || targetUID == "" || sourceUID == targetUID {
		return "", ""
	}
	backupRoot := filepath.Join(p.svc.Host.Paths().BackupsDir, "session_transfer", "codebuddy", fmt.Sprintf("%d", time.Now().UnixNano()))
	rep, err := TransferLocalSessions(p.extensionDataDir(), userDataDir, p.catalogDBPath(), sourceUID, targetUID, backupRoot)
	if err != nil {
		return "", i18n.T("codebuddy.sessionShareFailed", err.Error())
	}
	if rep.AddedConversations+rep.ReplacedConversations+rep.UpdatedSessionRows+rep.UpdatedCatalogRows == 0 {
		return "", ""
	}
	return i18n.T("codebuddy.sessionShareSummary", rep.AddedConversations, rep.UpdatedSessionRows, rep.UpdatedCatalogRows), ""
}

func (p *Plugin) vscodeDataRoot() string {
	if p.svc.Host == nil {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "Code")
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", "Code")
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), "Code")
	}
}

func (p *Plugin) injectVSCodeExtension(acc spi.StoredAccount, pl Payload, creds Credentials) (string, error) {
	if strings.TrimSpace(creds.AccessToken) == "" {
		return "", errors.New(i18n.T("codebuddy.missingAccessTokenVSCode"))
	}
	root := p.vscodeDataRoot()
	dbPath := hostenv.VSCodeStateDBPath(root)
	if !hostenv.FileExistsRegular(dbPath) {
		return "", errors.New(i18n.T("codebuddy.vscodeDBNotDetected", dbPath))
	}
	existing, _, _ := hostenv.ReadVSCodeSecretStorage(root, codebuddySecretExtID, codebuddyExtSecretKey)
	payload := session.BuildExtSessionJSON(toAccountAuthInput(acc, pl, creds), existing)
	if err := hostenv.WriteVSCodeSecretStorage(root, codebuddySecretExtID, codebuddyExtSecretKey, payload); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("codebuddy.writeVSCodeExtFailed"), err)
	}
	return dbPath, nil
}

func (p *Plugin) jetbrainsRoots() (configRoot string, linuxPluginRoot string) {
	if p.svc.Host == nil {
		return "", ""
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "JetBrains"), ""
	case "windows":
		return filepath.Join(p.svc.Host.AppDataDir(), "JetBrains"), ""
	default:
		return filepath.Join(p.svc.Host.HomeDir(), ".config", "JetBrains"),
			filepath.Join(p.svc.Host.HomeDir(), ".local", "share", "JetBrains")
	}
}

func (p *Plugin) injectJetBrainsPlugins(acc spi.StoredAccount, pl Payload, creds Credentials) ([]string, error) {
	if strings.TrimSpace(creds.AccessToken) == "" {
		return nil, errors.New(i18n.T("codebuddy.missingAccessTokenJetBrains"))
	}
	cfgRoot, linuxPlugRoot := p.jetbrainsRoots()
	in := toAccountAuthInput(acc, pl, creds)
	var written, errs []string
	for _, t := range listJetBrainsTargetsIn(cfgRoot, linuxPlugRoot) {
		if !t.PluginInstalled {
			continue
		}
		existing, _, rErr := readJetBrainsSecret(t.ConfigDir)
		if rErr != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", t.Name, rErr))
			continue
		}
		if path, wErr := writeJetBrainsSecret(t.ConfigDir, session.BuildExtSessionJSON(in, existing)); wErr != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", t.Name, wErr))
		} else {
			written = append(written, path)
		}
	}
	if len(errs) > 0 {
		return written, errors.New(strings.Join(errs, "; "))
	}
	return written, nil
}

func (p *Plugin) GetLinkageStatus(ctx context.Context) LinkageStatus {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	cliBin := p.detectCLIBinary(custom)
	cliAuth := p.cliAuthFilePath()
	vsDB := hostenv.VSCodeStateDBPath(p.vscodeDataRoot())
	cfgRoot, linuxPlugRoot := p.jetbrainsRoots()
	return LinkageStatus{
		CLIAvailable: cliBin != "", CLIBinaryPath: cliBin, CLIAuthPath: cliAuth,
		CLIAuthExists: cliAuth != "" && hostenv.FileExistsRegular(cliAuth),
		VSCodeDetected: vsDB != "" && hostenv.FileExistsRegular(vsDB), VSCodeDBPath: vsDB,
		JetBrainsTargets: listJetBrainsTargetsIn(cfgRoot, linuxPlugRoot),
	}
}

func (p *Plugin) cliAuthDir() string {
	if p.svc.Host == nil {
		return ""
	}
	var root string
	switch runtime.GOOS {
	case "darwin":
		root = filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support")
	case "windows":
		root = p.svc.Host.LocalAppDir()
	default:
		root = filepath.Join(p.svc.Host.HomeDir(), ".local", "share")
	}
	return filepath.Join(root, "CodeBuddyExtension", "Data", "Public", "auth")
}

func (p *Plugin) cliAuthFilePath() string {
	dir := p.cliAuthDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, codebuddyCLIAuthFileName)
}

func (p *Plugin) writeCLIAuthFile(acc spi.StoredAccount, pl Payload, creds Credentials) (string, error) {
	authPath := p.cliAuthFilePath()
	if authPath == "" {
		return "", errors.New(i18n.T("codebuddy.cliAuthPathNotFound"))
	}
	if err := session.WriteCLIAuthFileAt(authPath, toAccountAuthInput(acc, pl, creds)); err != nil {
		return "", err
	}
	return authPath, nil
}

func (p *Plugin) writeCLIAuthFileWithRetry(acc spi.StoredAccount, pl Payload, creds Credentials) error {
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		_, err = p.writeCLIAuthFile(acc, pl, creds)
		if err == nil {
			return nil
		}
		if !strings.Contains(err.Error(), i18n.T("codebuddy.cliAuthModifiedDuringInject")) && !strings.Contains(err.Error(), i18n.T("codebuddy.cliAuthCreatedDuringInject")) {
			return err
		}
		time.Sleep(40 * time.Millisecond)
	}
	return err
}

func (p *Plugin) readLocalCLIToken() (token, uid, partition string, err error) {
	authPath := p.cliAuthFilePath()
	if authPath == "" || !hostenv.FileExistsRegular(authPath) || hostenv.FileExistsRegular(session.CLILogoutMarkerPath(authPath)) {
		return "", "", "", nil
	}
	return readCLITokenFromFile(authPath)
}

func (p *Plugin) detectCLIBinary(customPaths map[string]string) string {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths["codebuddy_cli"]); c != "" && hostenv.FileExistsRegular(c) {
			return c
		}
	}
	if p.svc.Host != nil && p.svc.Host.IsolatedHost() {
		return ""
	}
	var cands []string
	if p.svc.Host != nil {
		switch runtime.GOOS {
		case "windows":
			appData, local := p.svc.Host.AppDataDir(), p.svc.Host.LocalAppDir()
			cands = append(cands, filepath.Join(appData, "npm", "codebuddy.cmd"), filepath.Join(appData, "npm", "cbc.cmd"), filepath.Join(local, "Programs", "codebuddy", "codebuddy.exe"))
		case "darwin":
			home := p.svc.Host.HomeDir()
			cands = append(cands, "/opt/homebrew/bin/codebuddy", "/usr/local/bin/codebuddy", filepath.Join(home, ".local", "bin", "codebuddy"), filepath.Join(home, ".npm-global", "bin", "codebuddy"))
		default:
			home := p.svc.Host.HomeDir()
			cands = append(cands, filepath.Join(home, ".local", "bin", "codebuddy"), "/usr/local/bin/codebuddy", "/usr/bin/codebuddy")
		}
	}
	return platform.FindExecutable([]string{"codebuddy", "cbc"}, cands)
}

func (p *Plugin) LaunchCLI(ctx context.Context, accountID, workDir string) (string, error) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	bin := p.detectCLIBinary(custom)
	if bin == "" {
		return "", errors.New(i18n.T("codebuddy.cliNotDetected"))
	}
	authPath := p.cliAuthFilePath()
	if strings.TrimSpace(accountID) != "" && p.svc.Store != nil {
		acc, found, err := p.svc.Store.GetAccount(ctx, strings.TrimSpace(accountID))
		if err != nil {
			return "", err
		}
		if !found {
			return "", errors.New(i18n.T("codebuddy.accountNotFound", accountID))
		}
		written, err := p.writeCLIAuthFile(acc, decodePayload(acc), p.openCredentials(acc))
		if err != nil {
			return "", err
		}
		authPath = written
	}
	if err := p.svc.Host.Launcher().LaunchInTerminal(strings.TrimSpace(workDir), `"`+bin+`"`, nil); err != nil {
		return authPath, fmt.Errorf("%s: %w", i18n.T("codebuddy.launchCLITerminalFailed"), err)
	}
	return authPath, nil
}

func (p *Plugin) terminalPointerPath() string {
	if p.svc.Host == nil {
		return ""
	}
	return filepath.Join(p.svc.Host.Paths().DataDir, terminalPointerFileName)
}

func (p *Plugin) candidateShellProfiles() []string {
	if p.svc.Host == nil || p.svc.Host.HomeDir() == "" {
		return nil
	}
	home := p.svc.Host.HomeDir()
	if runtime.GOOS == "windows" {
		return []string{
			filepath.Join(home, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"),
			filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"),
		}
	}
	return []string{filepath.Join(home, ".zshrc"), filepath.Join(home, ".bashrc")}
}

func (p *Plugin) syncTerminalFollowPointerBestEffort(partition, accountID string) {
	if p.svc.Host == nil {
		return
	}
	exe, _ := os.Executable()
	_ = PublishTerminalPointer(p.svc.Host.Paths().DataDir, partition, accountID, exe)
}

func (p *Plugin) GetTerminalFollowStatus() TerminalFollowStatus {
	ptrPath := p.terminalPointerPath()
	profiles := p.candidateShellProfiles()
	st := TerminalFollowStatus{PointerPath: ptrPath, ProfilePaths: profiles, InstalledProfiles: []string{}}
	if raw, err := os.ReadFile(ptrPath); err == nil {
		var ptr session.TerminalFollowPointer
		if json.Unmarshal(raw, &ptr) == nil && ptr.Version == 1 && ptr.AccountID != "" {
			st.PointerExists, st.ActivePartition, st.ActiveAccountID = true, ptr.Partition, ptr.AccountID
		}
	}
	for _, prof := range profiles {
		if text, _, err := readProfilePreserving(prof); err == nil && strings.Contains(text, profileBlockStart) && strings.Contains(text, profileBlockEnd) {
			st.InstalledProfiles = append(st.InstalledProfiles, prof)
		}
	}
	st.Installed = len(st.InstalledProfiles) > 0
	return st
}

func (p *Plugin) InstallTerminalFollow(ctx context.Context) (TerminalFollowStatus, error) {
	if p.svc.Host == nil {
		return TerminalFollowStatus{}, errors.New(i18n.T("codebuddy.hostNotInitialized"))
	}
	block := buildTerminalProfileBlock(p.terminalPointerPath(), runtime.GOOS)
	profiles := p.candidateShellProfiles()
	if len(profiles) == 0 {
		return TerminalFollowStatus{}, errors.New(i18n.T("codebuddy.noShellProfilePath"))
	}
	for _, prof := range profiles {
		content, enc, err := readProfilePreserving(prof)
		if err != nil {
			return TerminalFollowStatus{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.readProfileFailed", prof), err)
		}
		updated, ok := applyManagedProfileBlock(content, block)
		if !ok {
			return TerminalFollowStatus{}, errors.New(i18n.T("codebuddy.profileUnclosedMarkerAbortOverwrite", prof))
		}
		if err = writeProfilePreserving(prof, updated, enc); err != nil {
			return TerminalFollowStatus{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.writeProfileFailed", prof), err)
		}
	}
	if p.svc.Store != nil && !p.GetTerminalFollowStatus().PointerExists {
		if activeID := p.svc.Store.GetActiveAccountID(ctx); activeID != "" {
			if acc, ok, _ := p.svc.Store.GetAccount(ctx, activeID); ok {
				p.syncTerminalFollowPointerBestEffort(decodePayload(acc).Partition, acc.ID)
			}
		}
	}
	return p.GetTerminalFollowStatus(), nil
}

func (p *Plugin) pointerPointsTo(partition, accountID string) bool {
	st := p.GetTerminalFollowStatus()
	return st.PointerExists && NormalizePartition(st.ActivePartition) == NormalizePartition(partition) && strings.TrimSpace(st.ActiveAccountID) == strings.TrimSpace(accountID)
}

func (p *Plugin) UninstallTerminalFollow() (TerminalFollowStatus, error) {
	for _, prof := range p.candidateShellProfiles() {
		if _, err := os.Stat(prof); errors.Is(err, os.ErrNotExist) {
			continue
		}
		content, enc, err := readProfilePreserving(prof)
		if err != nil {
			return TerminalFollowStatus{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.readProfileFailed", prof), err)
		}
		cleaned, ok := removeManagedProfileBlock(content)
		if !ok {
			return TerminalFollowStatus{}, errors.New(i18n.T("codebuddy.profileUnclosedMarkerAbort", prof))
		}
		if cleaned != content {
			if err = writeProfilePreserving(prof, cleaned, enc); err != nil {
				return TerminalFollowStatus{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.updateProfileFailed", prof), err)
			}
		}
	}
	if p.svc.Host != nil {
		_ = PublishTerminalPointer(p.svc.Host.Paths().DataDir, PartitionCN, "", "")
	}
	return p.GetTerminalFollowStatus(), nil
}
