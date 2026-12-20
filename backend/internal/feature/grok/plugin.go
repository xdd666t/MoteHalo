package grok

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/grok/locales"
)

type Plugin struct {
	svc                spi.RuntimeServices
	OIDCIssuerURL      string
	BillingBaseURL     string
	GrokWebBaseURL     string
	VersionRegistryURL string

	verCache clientVersionCache
	oauthMu  sync.Mutex
	pending  *pendingOAuth
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.OAuthCapable           = (*Plugin)(nil)
	_ spi.InstanceCapable        = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TransferCapable        = (*Plugin)(nil)
	_ spi.CockpitImportCapable   = (*Plugin)(nil)
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.SettingsCapable        = (*Plugin)(nil)
	_ spi.CustomRPCCapable       = (*Plugin)(nil)
	_ spi.RefreshFilterCapable   = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable  = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		OIDCIssuerURL:  defaultOIDCIssuer,
		BillingBaseURL: defaultBillingBaseURL,
		GrokWebBaseURL: defaultGrokWebBaseURL,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"grok."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "grok.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
			{Method: "grok.addApiKey", ReqTS: "{ apiKey: string; apiBaseUrl?: string; apiModel?: string; label?: string }", RespTS: "{ accountId: string }"},
		},
		FrontendPkg:      "feature/grok-ui",
		TraceConstPrefix: "GROK",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("grok.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text string `json:"text"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
	reg.Register("grok.addApiKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			APIKey     string `json:"apiKey"`
			APIBaseURL string `json:"apiBaseUrl"`
			APIModel   string `json:"apiModel"`
			Label      string `json:"label"`
		}](raw)
		if err != nil {
			return nil, err
		}
		accID, err := p.AddAPIKeyAccount(ctx, in.APIKey, in.APIBaseURL, in.APIModel, in.Label)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]string{"accountId": accID}, nil
	})
}

func (p *Plugin) oidcIssuer() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.OIDCIssuerURL), defaultOIDCIssuer), "/")
}

func (p *Plugin) billingBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.BillingBaseURL), defaultBillingBaseURL), "/")
}

func (p *Plugin) webBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.GrokWebBaseURL), defaultGrokWebBaseURL), "/")
}

func (p *Plugin) defaultGrokHome() string {
	if p.svc.Host == nil {
		return ""
	}
	return filepath.Join(p.svc.Host.HomeDir(), ".grok")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken", "access_token", "key"),
		RefreshToken: hostenv.FirstString(m, "refreshToken", "refresh_token"),
		IDToken:      hostenv.FirstString(m, "idToken", "id_token"),
		TokenType:    hostenv.FirstString(m, "tokenType", "token_type"),
		APIKey:       hostenv.FirstString(m, "apiKey", "api_key"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.IDToken != "" {
		m["idToken"] = c.IDToken
	}
	if c.TokenType != "" {
		m["tokenType"] = c.TokenType
	}
	if c.APIKey != "" {
		m["apiKey"] = c.APIKey
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func validateAPIProviderConfig(rawBaseURL, rawModel string) (string, string, error) {
	baseURL := strings.TrimSpace(rawBaseURL)
	model := strings.TrimSpace(rawModel)
	if baseURL == "" && model == "" {
		return "", "", nil
	}
	if baseURL == "" {
		return "", "", errors.New(i18n.T("grok.thirdPartyMissingBaseURL"))
	}
	if model == "" {
		return "", "", errors.New(i18n.T("grok.thirdPartyMissingModelID"))
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", "", errors.New(i18n.T("grok.invalidBaseURL"))
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", errors.New(i18n.T("grok.baseURLNoExtras"))
	}
	return strings.TrimRight(baseURL, "/"), model, nil
}

func maskAPIKeyLabel(apiKey string) string {
	s := strings.TrimSpace(apiKey)
	if len(s) <= 4 {
		return "xai-****"
	}
	return "xai-****" + s[len(s)-4:]
}

func (p *Plugin) AddAPIKeyAccount(ctx context.Context, apiKey, apiBaseURL, apiModel, label string) (string, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return "", errors.New(i18n.T("grok.emptyAPIKey"))
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return "", errors.New(i18n.T("grok.apiKeyNoWhitespace"))
	}
	normBase, normModel, err := validateAPIProviderConfig(apiBaseURL, apiModel)
	if err != nil {
		return "", err
	}
	seed := key
	if normBase != "" && normModel != "" {
		seed = key + "\n" + normBase + "\n" + normModel
	}
	sum := md5.Sum([]byte(seed))
	accID := "grok_api_" + hex.EncodeToString(sum[:8])

	display := strings.TrimSpace(label)
	if display == "" {
		if normBase != "" && normModel != "" {
			if u, uErr := url.Parse(normBase); uErr == nil && u.Hostname() != "" {
				display = normModel + " @ " + u.Hostname()
			} else {
				display = normModel
			}
		} else {
			display = maskAPIKeyLabel(key)
		}
	}
	pl := Payload{
		Email:      display,
		AuthMode:   AuthModeAPIKey,
		APIBaseURL: normBase,
		APIModel:   normModel,
		PlanType:   "API_KEY",
	}
	stored, _, err := p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:                accID,
		Platform:          PlatformID,
		Identity:          display,
		DisplayName:       display,
		CredentialsSealed: p.sealCredentials(Credentials{APIKey: key}),
		Payload:           hostenv.MustMarshalJSON(pl),
	})
	if err != nil {
		return "", err
	}
	return stored.ID, nil
}

func findExecutableInPath(names []string) string {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return ""
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, name := range names {
			cand := filepath.Join(dir, name)
			if hostenv.FileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.FileExistsRegular(c) {
			return spi.ExecutableTarget{InstallKind: "cli", ExePath: c}
		}
	}
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		var names []string
		if runtime.GOOS == "windows" {
			names = []string{"grok.exe", "grok.cmd", "grok.bat"}
		} else {
			names = []string{"grok"}
		}
		if found := findExecutableInPath(names); found != "" {
			return spi.ExecutableTarget{InstallKind: "cli", ExePath: found}
		}
	}
	if p.svc.Host != nil {
		var cands []string
		if runtime.GOOS == "windows" {
			cands = []string{
				filepath.Join(p.svc.Host.AppDataDir(), "npm", "grok.cmd"),
				filepath.Join(p.svc.Host.HomeDir(), ".cargo", "bin", "grok.exe"),
				filepath.Join(p.svc.Host.LocalAppDir(), "Programs", "grok", "grok.exe"),
			}
		} else {
			cands = []string{
				filepath.Join(p.svc.Host.HomeDir(), ".cargo", "bin", "grok"),
				filepath.Join(p.svc.Host.HomeDir(), ".local", "bin", "grok"),
			}
			if !p.svc.Host.IsolatedHost() {
				cands = append(cands, "/opt/homebrew/bin/grok", "/usr/local/bin/grok", "/usr/bin/grok")
			}
		}
		for _, c := range cands {
			if hostenv.FileExistsRegular(c) {
				return spi.ExecutableTarget{InstallKind: "cli", ExePath: c}
			}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(_ context.Context, _ string) error {
	return nil
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var extraEnv []string
	if p.svc.Store != nil {
		activeID := p.svc.Store.GetActiveAccountID(ctx)
		if activeID != "" {
			if acc, ok, _ := p.svc.Store.GetAccount(ctx, activeID); ok {
				pl := decodePayload(acc)
				creds := p.openCredentials(acc)
				if pl.AuthMode == AuthModeAPIKey && creds.APIKey != "" {
					extraEnv = append(extraEnv, "XAI_API_KEY="+creds.APIKey)
				}
			}
		}
	}
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	cmd := "grok"
	if exe.ExePath != "" {
		cmd = fmt.Sprintf(`"%s"`, exe.ExePath)
	}
	return p.svc.Host.Launcher().LaunchInTerminal("", cmd, extraEnv)
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	authPath := filepath.Join(p.defaultGrokHome(), "auth.json")
	authExists := hostenv.FileExistsRegular(authPath)
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyImageRunning(grokProcessNames())

	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "Grok CLI",
		Detected:        exe.ExePath != "" || authExists,
		Running:         running,
		CredentialPath:  authPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
	}

	if entry := readActiveAuthEntry(authPath); entry != nil {
		diskEmail := hostenv.FirstString(entry, "email")
		diskKey := hostenv.FirstString(entry, "key")
		diskUID := hostenv.FirstString(entry, "user_id", "principal_id")
		st.ActiveLabel = spi.NonEmptyOr(diskEmail, diskUID)
		for _, a := range accs {
			pl := decodePayload(a)
			if pl.AuthMode == AuthModeAPIKey {
				continue
			}
			creds := p.openCredentials(a)
			if (diskKey != "" && creds.AccessToken == diskKey) ||
				(diskUID != "" && (pl.UserID == diskUID || pl.PrincipalID == diskUID)) ||
				(diskEmail != "" && strings.EqualFold(pl.Email, diskEmail)) {
				st.ActiveAccountID = a.ID
				st.DiskMatched = true
				activeID = a.ID
				break
			}
		}
		if !st.DiskMatched && st.ActiveLabel != "" {
			st.SyncWarning = i18n.T("grok.localAccountNotImportedPrefix") + st.ActiveLabel + i18n.T("grok.localAccountNotImportedSuffix")
		}
	}
	return st, activeID
}
