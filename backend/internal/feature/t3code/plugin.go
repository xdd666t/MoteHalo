package t3code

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
	svc        spi.RuntimeServices
	provMu     sync.Mutex
	stateLocks map[string]*sync.Mutex
}

func (p *Plugin) lockProviderStateDir(stateDir string) func() {
	key := strings.ToLower(filepath.Clean(strings.TrimSpace(stateDir)))
	p.provMu.Lock()
	if p.stateLocks == nil {
		p.stateLocks = make(map[string]*sync.Mutex)
	}
	m, ok := p.stateLocks[key]
	if !ok {
		m = &sync.Mutex{}
		p.stateLocks[key] = m
	}
	p.provMu.Unlock()
	m.Lock()
	return m.Unlock
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.InstanceCapable        = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TransferCapable        = (*Plugin)(nil)
	_ spi.CockpitImportCapable   = (*Plugin)(nil)
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.SettingsCapable        = (*Plugin)(nil)
	_ spi.CustomRPCCapable       = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

const (
	providerWorkspaceRespTS = "{ t3InstanceId: string; stateDir: string; t3Running: boolean; providers: Array<{ instanceId: string; driver: string; displayName: string; enabled: boolean; boundAccountId?: string; boundAccountName?: string; boundPlan?: string; boundRemaining?: number; homePath?: string; authStatus?: string; statusMessage?: string; updatedAt?: number }>; bindableAccounts: Array<{ platform: string; accountId: string; title: string; subtitle?: string; planLabel?: string; remainingPct?: number; health?: string }> }"
	usageSummaryRespTS      = "{ instanceId: string; stateDir: string; t3Running: boolean; liveConnected: boolean; fromCache: boolean; rangeDays: number; fetchedAt?: number; summary?: { source?: string; providerCount?: number; totalModels?: number; providers?: Array<{ instanceId?: string; driver?: string; displayName?: string; status?: string; modelCount?: number; checkedAt?: string; usageLimits?: unknown }> }; error?: string }"
)

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"t3code."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "t3code.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
			{Method: "t3code.listProviders", ReqTS: "{ t3InstanceId?: string }", RespTS: providerWorkspaceRespTS},
			{Method: "t3code.bindProvider", ReqTS: "{ t3InstanceId?: string; providerInstanceId: string; driver: string; displayName?: string; accountId: string }", RespTS: providerWorkspaceRespTS},
			{Method: "t3code.removeProvider", ReqTS: "{ t3InstanceId?: string; providerInstanceId: string }", RespTS: providerWorkspaceRespTS},
			{Method: "t3code.usageSummary", ReqTS: "{ instanceId?: string; rangeDays?: number; cacheOnly?: boolean }", RespTS: usageSummaryRespTS},
		},
		FrontendPkg:      "feature/t3code-ui",
		TraceConstPrefix: "T3CODE",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("t3code.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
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

	reg.Register("t3code.listProviders", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			T3InstanceID string `json:"t3InstanceId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return p.ListProviderWorkspace(ctx, in.T3InstanceID)
	})

	reg.Register("t3code.bindProvider", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[BindProviderReq](raw)
		if err != nil {
			return nil, err
		}
		ws, err := p.BindProviderAccount(ctx, in)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return ws, nil
	})

	reg.Register("t3code.removeProvider", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[RemoveProviderReq](raw)
		if err != nil {
			return nil, err
		}
		ws, err := p.RemoveProviderBinding(ctx, in)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return ws, nil
	})

	reg.Register("t3code.usageSummary", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[UsageQuery](raw)
		if err != nil {
			return nil, err
		}
		return p.GetUsageSummary(ctx, in)
	})
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		ClerkJWT: hostenv.FirstString(m, "clerkJwt", "clerk_jwt", clerkJWTKey),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if strings.TrimSpace(c.ClerkJWT) != "" {
		m["clerkJwt"] = strings.TrimSpace(c.ClerkJWT)
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ProcessImageNames(_ string) []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"T3 Code"}
	case "linux":
		return []string{"t3-code", "T3 Code"}
	default:
		return []string{"T3 Code.exe"}
	}
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if custom := strings.TrimSpace(customPaths[PlatformID]); custom != "" {
		if hostenv.AppTargetExists(custom) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: custom}
		}
	}
	home := ""
	localApp := ""
	if p.svc.Host != nil {
		home = p.svc.Host.HomeDir()
		localApp = p.svc.Host.LocalAppDir()
	}
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{
			"/Applications/T3 Code.app",
			filepath.Join(home, "Applications", "T3 Code.app"),
		}
	case "linux":
		cands = []string{
			"/usr/bin/t3-code",
			"/usr/local/bin/t3-code",
			filepath.Join(home, ".local", "bin", "t3-code"),
		}
	default:
		cands = []string{
			filepath.Join(localApp, "Programs", "T3 Code", "T3 Code.exe"),
			filepath.Join(localApp, "T3 Code", "T3 Code.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "T3 Code", "T3 Code.exe"),
		}
	}
	for _, cand := range cands {
		if cand != "" && hostenv.AppTargetExists(cand) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	if p.svc.Host == nil || p.svc.Host.Launcher() == nil {
		return nil
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, p.ProcessImageNames(""), []string{"T3 Code", "t3-code"}, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	if p.svc.Host == nil || p.svc.Host.Launcher() == nil {
		return errors.New("进程启动器未初始化")
	}
	var customPaths map[string]string
	if p.svc.Store != nil {
		customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(customPaths)
	if exe.ExePath == "" {
		return errors.New("未找到 T3 Code 客户端可执行文件，请在路径配置中指定")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ImportAliases() []string {
	return []string{"t3code", "t3_code", "t3-code"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"t3code_groups", "t3_code_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	return strings.ToLower(spi.NonEmptyOr(pl.UserID, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.TokenFingerprint, spi.NonEmptyOr(cmd.Identity, cmd.ID)))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	if lowHint != "" && lowHint != "t3code" && lowHint != "t3_code" && lowHint != "t3-code" && lowHint != "auto" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	jwt := hostenv.FirstString(raw, clerkJWTKey, "clerk_jwt", "clerkJwt")
	if jwt == "" {
		if tokObj, ok := raw["clerk_tokens"].(map[string]any); ok {
			jwt = hostenv.FirstString(tokObj, clerkJWTKey)
		}
	}
	if jwt == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	cmd := p.buildAccountCmdFromJWT(
		jwt,
		hostenv.FirstString(raw, "state_dir", "stateDir"),
		hostenv.FirstString(raw, "email"),
		hostenv.FirstString(raw, "name", "display_name"),
		hostenv.FirstString(raw, "plan_type", "planType"),
		hostenv.ExtractStringSlice(raw, "tags"),
		hostenv.FirstString(raw, "notes"),
	)
	if id := hostenv.FirstString(raw, "id"); id != "" {
		cmd.ID = id
	}
	cmd.CreatedAt = hostenv.ParseTimestampMs(raw["created_at"])
	cmd.LastUsedAt = hostenv.ParseTimestampMs(raw["last_used"])
	return cmd, true, nil
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	jwt := hostenv.FirstString(cm, "clerkJwt", "clerk_jwt", clerkJWTKey)
	if jwt == "" {
		return nil, false
	}
	item := map[string]any{
		"id":               acc.ID,
		"email":            spi.NonEmptyOr(pl.Email, acc.Identity),
		"name":             pl.Name,
		"user_id":          pl.UserID,
		"session_id":       pl.SessionID,
		"plan_type":        pl.PlanType,
		clerkJWTKey:        jwt,
		"created_at":       acc.CreatedAt / 1000,
		"last_used":        acc.LastUsedAt / 1000,
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	return item, true
}

func extractT3CodeJSONItems(trimmed string) ([]map[string]any, bool) {
	var root any
	if json.Unmarshal([]byte(trimmed), &root) != nil {
		return nil, false
	}
	var rawList []any
	switch v := root.(type) {
	case []any:
		rawList = v
	case map[string]any:
		if arr, ok := v["accounts"].([]any); ok {
			rawList = arr
		} else {
			return []map[string]any{v}, true
		}
	default:
		return nil, true
	}
	items := make([]map[string]any, 0, len(rawList))
	for _, it := range rawList {
		if m, ok := it.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items, true
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New("请粘贴 T3 Code Clerk JWT、clerk-tokens.json 或导出 JSON")
	}
	var cmds []spi.UpsertAccountCmd
	if items, isJSON := extractT3CodeJSONItems(trimmed); isJSON {
		for _, m := range items {
			if cmd, claimed, _ := p.ClaimImportItem(m, PlatformID); claimed {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		for _, line := range strings.Split(trimmed, "\n") {
			if tok := strings.TrimSpace(line); tok != "" {
				cmds = append(cmds, p.buildAccountCmdFromJWT(tok, p.defaultStateDir(), "", "", "", nil, ""))
			}
		}
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New("未识别到有效的 T3 Code Clerk 凭据")
	}
	added, updated := 0, 0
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
