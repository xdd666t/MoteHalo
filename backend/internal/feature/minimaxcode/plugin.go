package minimaxcode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

type Plugin struct {
	svc             spi.RuntimeServices
	CNAccountOrigin string
	ENAccountOrigin string
	CNAgentOrigin   string
	ENAgentOrigin   string

	oauthMu  sync.Mutex
	pending  *pendingOAuth
	accMu    sync.Mutex
	accLocks map[string]*sync.Mutex
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.OAuthCapable           = (*Plugin)(nil)
	_ spi.CheckinCapable         = (*Plugin)(nil)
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
		CNAccountOrigin: defaultCNAccountOrigin,
		ENAccountOrigin: defaultENAccountOrigin,
		CNAgentOrigin:   defaultCNAgentOrigin,
		ENAgentOrigin:   defaultENAgentOrigin,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"minimaxcode."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "minimaxcode.importTokens", ReqTS: "{ text: string; partitionKey?: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/minimaxcode-ui",
		TraceConstPrefix: "MINIMAXCODE",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("minimaxcode.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text         string `json:"text"`
			PartitionKey string `json:"partitionKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text, in.PartitionKey)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
}

func (p *Plugin) accountOrigin(region string) string {
	if NormalizeRegion(region) == PartitionEN {
		return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.ENAccountOrigin), defaultENAccountOrigin), "/")
	}
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.CNAccountOrigin), defaultCNAccountOrigin), "/")
}

func (p *Plugin) agentOrigin(region string) string {
	if NormalizeRegion(region) == PartitionEN {
		return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.ENAgentOrigin), defaultENAgentOrigin), "/")
	}
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.CNAgentOrigin), defaultCNAgentOrigin), "/")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken", "access_token"),
		RefreshToken: hostenv.FirstString(m, "refreshToken", "refresh_token"),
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
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) defaultDataDir() string {
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		for _, k := range []string{"MINIMAX_DATA_DIR", "MAVIS_DATA_DIR", "DATA_DIR"} {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				return v
			}
		}
	}
	if p.svc.Host != nil {
		return filepath.Join(p.svc.Host.HomeDir(), ".minimax")
	}
	return ""
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host == nil {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	if runtime.GOOS != "windows" {
		if found := hostenv.FindDesktopApp(
			p.svc.Host.HomeDir(),
			p.svc.Host.IsolatedHost(),
			[]string{"MiniMax Code.app"},
			[]string{"minimax-code"},
			[]string{"/usr/bin/minimax-code", "/usr/local/bin/minimax-code", "/opt/MiniMax Code/minimax-code"},
		); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	var cands []string
	{
		local := p.svc.Host.LocalAppDir()
		cands = append(cands,
			filepath.Join(local, "Programs", "MiniMax Code", "MiniMax Code.exe"),
			filepath.Join(local, "MiniMax Code", "MiniMax Code.exe"),
		)
		if !p.svc.Host.IsolatedHost() {
			for _, envKey := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)"} {
				if pf := os.Getenv(envKey); pf != "" {
					cands = append(cands, filepath.Join(pf, "MiniMax Code", "MiniMax Code.exe"))
				}
			}
		}
	}
	for _, c := range cands {
		if hostenv.FileExistsRegular(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, minimaxProcessNames(), []string{"MiniMax Code.app/"}, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath == "" {
		return errors.New("未检测到本机 MiniMax Code 可执行程序，请在设置中指定路径")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}
