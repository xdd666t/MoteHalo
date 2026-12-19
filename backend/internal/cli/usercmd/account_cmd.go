package usercmd

import (
	"motehalo/backend/internal/cli/cliutil"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/app/desktopipc"
)

// DoctorReport 描述本机 MoteHalo 后台连通性与账户总览健康快照（零凭据、零 Token）。
type DoctorReport struct {
	Connected        bool   `json:"connected"`
	BaseURL          string `json:"baseUrl,omitempty"`
	PID              int    `json:"pid,omitempty"`
	AppVersion       string `json:"appVersion,omitempty"`
	PlatformKey      string `json:"platformKey,omitempty"`
	DataDir          string `json:"dataDir,omitempty"`
	EndpointPath     string `json:"endpointPath,omitempty"`
	PlatformCount    int    `json:"platformCount"`
	TotalAccounts    int    `json:"totalAccounts"`
	HealthyAccounts  int    `json:"healthyAccounts"`
	AbnormalAccounts int    `json:"abnormalAccounts"`
	DetectedClients  int    `json:"detectedClients"`
	Error            string `json:"error,omitempty"`
}

// PlatformSummaryItem 描述单个已注册平台的运行态摘要（零凭据）。
type PlatformSummaryItem struct {
	ID                  string `json:"id"`
	DisplayName         string `json:"displayName"`
	ShortName           string `json:"shortName"`
	TotalAccounts       int    `json:"totalAccounts"`
	HealthyAccounts     int    `json:"healthyAccounts"`
	AbnormalAccounts    int    `json:"abnormalAccounts"`
	ActiveAccountID     string `json:"activeAccountId,omitempty"`
	ActiveLabel         string `json:"activeLabel,omitempty"`
	ClientDetected      bool   `json:"clientDetected"`
	ClientRunning       bool   `json:"clientRunning"`
	DiskMatched         bool   `json:"diskMatched"`
}

// AccountSummaryItem 描述单个账号的脱敏摘要（严禁携带任何密钥或 Token）。
type AccountSummaryItem struct {
	ID              string          `json:"id"`
	Platform        string          `json:"platform"`
	Identity        string          `json:"identity"`
	DisplayName     string          `json:"displayName,omitempty"`
	PartitionKey    string          `json:"partitionKey,omitempty"`
	PlanLabel       string          `json:"planLabel,omitempty"`
	TierKey         string          `json:"tierKey,omitempty"`
	Health          string          `json:"health"`
	RemainingPct    *int            `json:"remainingPct,omitempty"`
	PrimaryMetric   string          `json:"primaryMetric,omitempty"`
	SecondaryMetric string          `json:"secondaryMetric,omitempty"`
	ResetHint       string          `json:"resetHint,omitempty"`
	QuotaChips      []spi.QuotaChip `json:"quotaChips,omitempty"`
	StatusWarning   string          `json:"statusWarning,omitempty"`
	IsActive        bool            `json:"isActive"`
	CanRefresh      bool            `json:"canRefresh"`
	CanSwitch       bool            `json:"canSwitch"`
	RequiresReauth  bool            `json:"requiresReauth"`
	LastRefreshedAt int64           `json:"lastRefreshedAt,omitempty"`
}

// AccountListOutput 表示单平台账号列表输出。
type AccountListOutput struct {
	Platform        string               `json:"platform"`
	DisplayName     string               `json:"displayName"`
	ActiveAccountID string               `json:"activeAccountId,omitempty"`
	ClientDetected  bool                 `json:"clientDetected"`
	ClientRunning   bool                 `json:"clientRunning"`
	Accounts        []AccountSummaryItem `json:"accounts"`
}

// AccountQuotaOutput 表示单账号配额详情输出（零凭据）。
type AccountQuotaOutput struct {
	Platform        string          `json:"platform"`
	AccountID       string          `json:"accountId"`
	Identity        string          `json:"identity"`
	Title           string          `json:"title"`
	PartitionKey    string          `json:"partitionKey,omitempty"`
	PlanLabel       string          `json:"planLabel,omitempty"`
	Health          string          `json:"health"`
	RemainingPct    *int            `json:"remainingPct,omitempty"`
	PrimaryMetric   string          `json:"primaryMetric,omitempty"`
	SecondaryMetric string          `json:"secondaryMetric,omitempty"`
	ResetAtMs       int64           `json:"resetAtMs,omitempty"`
	ResetHint       string          `json:"resetHint,omitempty"`
	QuotaChips      []spi.QuotaChip `json:"quotaChips,omitempty"`
	StatusWarning   string          `json:"statusWarning,omitempty"`
	RequiresReauth  bool            `json:"requiresReauth"`
	ReauthReason    string          `json:"reauthReason,omitempty"`
	QuotaError      string          `json:"quotaError,omitempty"`
	IsActive        bool            `json:"isActive"`
	Refreshed       bool            `json:"refreshed"`
	LastRefreshedAt int64           `json:"lastRefreshedAt,omitempty"`
}

// FetchDoctorReport 探测本机 MoteHalo 后台健康态与 AI 账号概览。
func FetchDoctorReport(ctx context.Context, dataDir string) DoctorReport {
	ep, err := desktopipc.DiscoverLocalEndpoint(dataDir)
	report := DoctorReport{
		DataDir:      ep.DataDir,
		EndpointPath: ep.EndpointPath,
	}
	if err != nil {
		report.Error = err.Error()
		return report
	}
	report.BaseURL = ep.BaseURL
	report.PID = ep.PID

	client := desktopipc.NewClient(ep)
	health, err := client.Health(ctx)
	if err != nil {
		report.Error = err.Error()
		return report
	}
	if health.PID > 0 {
		report.PID = health.PID
	}

	var winStatus struct {
		AppVersion  string `json:"appVersion"`
		PlatformKey string `json:"platformKey"`
	}
	if err := client.Call(ctx, "host.windowStatus", nil, &winStatus); err != nil {
		report.Error = err.Error()
		return report
	}
	report.AppVersion = winStatus.AppVersion
	report.PlatformKey = winStatus.PlatformKey

	var ov spi.OverviewSnapshot
	if err := client.Call(ctx, "ai.getOverview", nil, &ov); err != nil {
		report.Error = err.Error()
		return report
	}
	report.Connected = health.OK
	report.PlatformCount = len(ov.Platforms)
	report.TotalAccounts = ov.TotalAccounts
	report.HealthyAccounts = ov.HealthyAccounts
	report.AbnormalAccounts = ov.AbnormalAccounts
	report.DetectedClients = ov.DetectedClients
	return report
}

// FetchPlatforms 查询本机 MoteHalo 已注册的所有 AI 平台摘要。
func FetchPlatforms(ctx context.Context, dataDir string) ([]PlatformSummaryItem, error) {
	client, err := desktopipc.DiscoverClient(dataDir)
	if err != nil {
		return nil, err
	}
	var ov spi.OverviewSnapshot
	if err := client.Call(ctx, "ai.getOverview", nil, &ov); err != nil {
		return nil, err
	}
	out := make([]PlatformSummaryItem, 0, len(ov.Platforms))
	for _, card := range ov.Platforms {
		activeLabel := ""
		if card.Summary.ActiveAccount != nil {
			activeLabel = card.Summary.ActiveAccount.Title
		} else if card.Client.ActiveLabel != "" {
			activeLabel = card.Client.ActiveLabel
		}
		out = append(out, PlatformSummaryItem{
			ID:                  card.Descriptor.ID,
			DisplayName:         card.Descriptor.DisplayName,
			ShortName:           card.Descriptor.ShortName,
			TotalAccounts:       card.Summary.Total,
			HealthyAccounts:     card.Summary.Healthy,
			AbnormalAccounts:    card.Summary.Abnormal,
			ActiveAccountID:     card.ActiveAccountID,
			ActiveLabel:         activeLabel,
			ClientDetected:      card.Client.Detected,
			ClientRunning:       card.Client.Running,
			DiskMatched:         card.Client.DiskMatched,
		})
	}
	return out, nil
}

// FetchAccountList 查询指定平台下的全部脱敏账号摘要。
func FetchAccountList(ctx context.Context, dataDir, platform string) (AccountListOutput, error) {
	cleanPlatform := strings.ToLower(strings.TrimSpace(platform))
	if cleanPlatform == "" {
		return AccountListOutput{}, errors.New("缺少 platform 参数")
	}
	client, err := desktopipc.DiscoverClient(dataDir)
	if err != nil {
		return AccountListOutput{}, err
	}
	var snap spi.PlatformSnapshot
	if err := client.Call(ctx, "ai.getPlatformSnapshot", map[string]any{"platform": cleanPlatform}, &snap); err != nil {
		return AccountListOutput{}, err
	}
	items := make([]AccountSummaryItem, 0, len(snap.Accounts))
	for _, acc := range snap.Accounts {
		proj := acc.Projection
		items = append(items, AccountSummaryItem{
			ID:              acc.ID,
			Platform:        acc.Platform,
			Identity:        acc.Identity,
			DisplayName:     spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(acc.DisplayName, acc.Identity)),
			PartitionKey:    acc.PartitionKey,
			PlanLabel:       proj.PlanLabel,
			TierKey:         proj.TierKey,
			Health:          proj.Health,
			RemainingPct:    proj.RemainingPct,
			PrimaryMetric:   proj.PrimaryMetric,
			SecondaryMetric: proj.SecondaryMetric,
			ResetHint:       proj.ResetHint,
			QuotaChips:      proj.QuotaChips,
			StatusWarning:   proj.StatusWarning,
			IsActive:        snap.ActiveAccountID != "" && acc.ID == snap.ActiveAccountID,
			CanRefresh:      proj.CanRefresh,
			CanSwitch:       proj.CanSwitch,
			RequiresReauth:  acc.RequiresReauth,
			LastRefreshedAt: acc.LastRefreshedAt,
		})
	}
	return AccountListOutput{
		Platform:        snap.Platform,
		DisplayName:     snap.Descriptor.DisplayName,
		ActiveAccountID: snap.ActiveAccountID,
		ClientDetected:  snap.Client.Detected,
		ClientRunning:   snap.Client.Running,
		Accounts:        items,
	}, nil
}

func resolveAccountEnvelope(accounts []spi.PublicAccountEnvelope, accountID string) (spi.PublicAccountEnvelope, bool) {
	want := strings.TrimSpace(accountID)
	if want == "" {
		return spi.PublicAccountEnvelope{}, false
	}
	for _, a := range accounts {
		if a.ID == want {
			return a, true
		}
	}
	var identityMatches []spi.PublicAccountEnvelope
	for _, a := range accounts {
		if strings.EqualFold(strings.TrimSpace(a.Identity), want) {
			identityMatches = append(identityMatches, a)
		}
	}
	if len(identityMatches) == 1 {
		return identityMatches[0], true
	}
	return spi.PublicAccountEnvelope{}, false
}

// FetchAccountQuota 获取指定账号的配额详情，可选触发实时远端刷新。
func FetchAccountQuota(ctx context.Context, dataDir, platform, accountID string, refresh bool) (AccountQuotaOutput, error) {
	cleanPlatform := strings.ToLower(strings.TrimSpace(platform))
	cleanID := strings.TrimSpace(accountID)
	if cleanPlatform == "" || cleanID == "" {
		return AccountQuotaOutput{}, errors.New("缺少 platform 或 account_id 参数")
	}
	client, err := desktopipc.DiscoverClient(dataDir)
	if err != nil {
		return AccountQuotaOutput{}, err
	}
	var snap spi.PlatformSnapshot
	if err := client.Call(ctx, "ai.getPlatformSnapshot", map[string]any{"platform": cleanPlatform}, &snap); err != nil {
		return AccountQuotaOutput{}, err
	}
	acc, ok := resolveAccountEnvelope(snap.Accounts, cleanID)
	if !ok {
		return AccountQuotaOutput{}, fmt.Errorf("未在平台 %s 下找到账号: %s", cleanPlatform, cleanID)
	}
	refreshed := false
	if refresh {
		if err := client.Call(ctx, "ai.refreshAccount", map[string]any{
			"platform": cleanPlatform,
			"id":       acc.ID,
			"force":    true,
		}, nil); err != nil {
			return AccountQuotaOutput{}, fmt.Errorf("刷新账号配额失败: %w", err)
		}
		refreshed = true
		if err := client.Call(ctx, "ai.getPlatformSnapshot", map[string]any{"platform": cleanPlatform}, &snap); err != nil {
			return AccountQuotaOutput{}, err
		}
		if latest, found := resolveAccountEnvelope(snap.Accounts, acc.ID); found {
			acc = latest
		}
	}
	proj := acc.Projection
	return AccountQuotaOutput{
		Platform:        acc.Platform,
		AccountID:       acc.ID,
		Identity:        acc.Identity,
		Title:           spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(acc.DisplayName, acc.Identity)),
		PartitionKey:    acc.PartitionKey,
		PlanLabel:       proj.PlanLabel,
		Health:          proj.Health,
		RemainingPct:    proj.RemainingPct,
		PrimaryMetric:   proj.PrimaryMetric,
		SecondaryMetric: proj.SecondaryMetric,
		ResetAtMs:       proj.ResetAtMs,
		ResetHint:       proj.ResetHint,
		QuotaChips:      proj.QuotaChips,
		StatusWarning:   proj.StatusWarning,
		RequiresReauth:  acc.RequiresReauth,
		ReauthReason:    acc.ReauthReason,
		QuotaError:      acc.QuotaError,
		IsActive:        snap.ActiveAccountID != "" && acc.ID == snap.ActiveAccountID,
		Refreshed:       refreshed,
		LastRefreshedAt: acc.LastRefreshedAt,
	}, nil
}

// PerformAccountSwitch 通过本机运行中 MoteHalo 守护进程执行安全重启切号（自动走快照备份与锁保护）。
func PerformAccountSwitch(ctx context.Context, dataDir, platform, accountID, target string) (spi.SwitchResult, error) {
	cleanPlatform := strings.ToLower(strings.TrimSpace(platform))
	cleanID := strings.TrimSpace(accountID)
	if cleanPlatform == "" || cleanID == "" {
		return spi.SwitchResult{}, errors.New("缺少 platform 或 account_id 参数")
	}
	client, err := desktopipc.DiscoverClient(dataDir)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	var snap spi.PlatformSnapshot
	if err := client.Call(ctx, "ai.getPlatformSnapshot", map[string]any{"platform": cleanPlatform}, &snap); err != nil {
		return spi.SwitchResult{}, err
	}
	if acc, found := resolveAccountEnvelope(snap.Accounts, cleanID); found {
		cleanID = acc.ID
	}
	var res spi.SwitchResult
	err = client.Call(ctx, "ai.switchAccount", spi.SwitchOptions{
		Platform:  cleanPlatform,
		AccountID: cleanID,
		Target:    strings.TrimSpace(target),
		Trigger:   "cli",
	}, &res)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	return res, nil
}

func writeJSONLine(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

// RunDoctorCommand 执行 `motehalo-cli doctor [--data-dir <dir>] [--json]`。
func RunDoctorCommand(args []string, stdout, stderr io.Writer) int {
	flags := cliutil.ParseArgsFlexible(args, map[string]bool{"data-dir": true})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	report := FetchDoctorReport(ctx, flags.Strings["data-dir"])
	if flags.Bools["json"] {
		_ = writeJSONLine(stdout, report)
		if !report.Connected {
			return 1
		}
		return 0
	}
	if !report.Connected {
		fmt.Fprintf(stderr, "MoteHalo 后台未连接: %s\n", report.Error)
		return 1
	}
	fmt.Fprintf(stdout, "MoteHalo 后台已连接 (v%s, PID=%d, %s)\n", report.AppVersion, report.PID, report.BaseURL)
	fmt.Fprintf(stdout, "数据目录: %s\n", report.DataDir)
	fmt.Fprintf(stdout, "已注册平台: %d | 账号总数: %d (健康 %d / 异常 %d) | 已探测客户端: %d\n",
		report.PlatformCount, report.TotalAccounts, report.HealthyAccounts, report.AbnormalAccounts, report.DetectedClients)
	return 0
}

// RunAccountCommand 执行 `motehalo-cli account <platforms|list|quota|switch> ...`。
func RunAccountCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, `用法:
  motehalo-cli account platforms [--data-dir <dir>] [--json]
  motehalo-cli account list <platform> [--data-dir <dir>] [--json]
  motehalo-cli account quota <platform> <account-id> [--refresh] [--data-dir <dir>] [--json]
  motehalo-cli account switch <platform> <account-id> [--target <variant>] [--data-dir <dir>] [--json]`)
		return 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	flags := cliutil.ParseArgsFlexible(args[1:], map[string]bool{"data-dir": true, "target": true})
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	switch sub {
	case "platforms":
		return runAccountPlatformsSubcmd(ctx, flags, stdout, stderr)
	case "list":
		return runAccountListSubcmd(ctx, flags, stdout, stderr)
	case "quota":
		return runAccountQuotaSubcmd(ctx, flags, stdout, stderr)
	case "switch":
		return runAccountSwitchSubcmd(ctx, flags, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "[motehalo-cli account] 未知子命令: %s\n", sub)
		return 2
	}
}

func runAccountPlatformsSubcmd(ctx context.Context, flags cliutil.ParsedFlags, stdout, stderr io.Writer) int {
	items, err := FetchPlatforms(ctx, flags.Strings["data-dir"])
	if err != nil {
		fmt.Fprintf(stderr, "[motehalo-cli account platforms] %v\n", err)
		return 1
	}
	if flags.Bools["json"] {
		_ = writeJSONLine(stdout, map[string]any{"platforms": items})
		return 0
	}
	for _, p := range items {
		active := p.ActiveLabel
		if active == "" {
			active = "-"
		}
		fmt.Fprintf(stdout, "%-14s %-16s 账号:%-3d 健康:%-3d 当前:%s\n", p.ID, p.DisplayName, p.TotalAccounts, p.HealthyAccounts, active)
	}
	return 0
}

func runAccountListSubcmd(ctx context.Context, flags cliutil.ParsedFlags, stdout, stderr io.Writer) int {
	if len(flags.Positionals) < 1 {
		fmt.Fprintln(stderr, "[motehalo-cli account list] 缺少 <platform> 参数")
		return 2
	}
	out, err := FetchAccountList(ctx, flags.Strings["data-dir"], flags.Positionals[0])
	if err != nil {
		fmt.Fprintf(stderr, "[motehalo-cli account list] %v\n", err)
		return 1
	}
	if flags.Bools["json"] {
		_ = writeJSONLine(stdout, out)
		return 0
	}
	fmt.Fprintf(stdout, "%s (%s) — 共 %d 个账号:\n", out.DisplayName, out.Platform, len(out.Accounts))
	for _, a := range out.Accounts {
		mark := " "
		if a.IsActive {
			mark = "*"
		}
		metric := a.PrimaryMetric
		if metric == "" {
			metric = a.Health
		}
		fmt.Fprintf(stdout, " %s %-28s %-12s %-10s %s\n", mark, a.ID, a.PlanLabel, a.Health, metric)
	}
	return 0
}

func runAccountQuotaSubcmd(ctx context.Context, flags cliutil.ParsedFlags, stdout, stderr io.Writer) int {
	if len(flags.Positionals) < 2 {
		fmt.Fprintln(stderr, "[motehalo-cli account quota] 用法: motehalo-cli account quota <platform> <account-id> [--refresh] [--json]")
		return 2
	}
	out, err := FetchAccountQuota(ctx, flags.Strings["data-dir"], flags.Positionals[0], flags.Positionals[1], flags.Bools["refresh"])
	if err != nil {
		fmt.Fprintf(stderr, "[motehalo-cli account quota] %v\n", err)
		return 1
	}
	if flags.Bools["json"] {
		_ = writeJSONLine(stdout, out)
		return 0
	}
	fmt.Fprintf(stdout, "[%s] %s (%s) | 套餐: %s | 健康: %s | 主指标: %s\n",
		out.Platform, out.Title, out.AccountID, out.PlanLabel, out.Health, out.PrimaryMetric)
	for _, chip := range out.QuotaChips {
		if chip.Percentage >= 0 {
			fmt.Fprintf(stdout, "  - %s: %d%% %s\n", chip.Label, chip.Percentage, chip.ResetHint)
		} else {
			fmt.Fprintf(stdout, "  - %s: %s\n", chip.Label, chip.ValueText)
		}
	}
	return 0
}

func runAccountSwitchSubcmd(ctx context.Context, flags cliutil.ParsedFlags, stdout, stderr io.Writer) int {
	if len(flags.Positionals) < 2 {
		fmt.Fprintln(stderr, "[motehalo-cli account switch] 用法: motehalo-cli account switch <platform> <account-id> [--target <variant>] [--json]")
		return 2
	}
	res, err := PerformAccountSwitch(ctx, flags.Strings["data-dir"], flags.Positionals[0], flags.Positionals[1], flags.Strings["target"])
	if err != nil {
		fmt.Fprintf(stderr, "[motehalo-cli account switch] %v\n", err)
		return 1
	}
	if flags.Bools["json"] {
		_ = writeJSONLine(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "%s · %s (%s)\n", res.Platform, res.AccountLabel, res.AccountID)
	if res.RestartWarn != "" {
		fmt.Fprintln(stderr, res.RestartWarn)
	}
	if res.Message != "" {
		fmt.Fprintln(stdout, res.Message)
	}
	return 0
}
