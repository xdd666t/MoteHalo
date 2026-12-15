package wakeup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
)

const (
	WakeupOriginator          = "codex-tui"
	codexWakeupOriginator     = WakeupOriginator
	codexWakeupClientVer      = "0.153.4"
	codexWakeupAccountTimeout = 45 * time.Second
	codexWakeupMaxBodyBytes   = 2 * 1024 * 1024
)

type CodexCLIRunnerFunc func(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error)

type Deps struct {
	Svc                 spi.RuntimeServices
	ResponsesURL        func() string
	FallbackCLIRunner   func() CodexCLIRunnerFunc
	SyncFromLocal       func(ctx context.Context, acc spi.StoredAccount) (spi.StoredAccount, bool)
	IsUsedByClient      func(acc spi.StoredAccount, pl proto.Payload) bool
	OpenCredentials     func(acc spi.StoredAccount) proto.Credentials
	SealCredentials     func(c proto.Credentials) string
	RefreshToken        func(ctx context.Context, refreshToken, currentIDToken, currentAccessToken string) (proto.RefreshedToken, string, error)
	PersistRotatedCreds func(ctx context.Context, acc spi.StoredAccount, orig proto.Credentials, pl proto.Payload, next proto.Credentials, nowSec int64) (spi.StoredAccount, proto.Payload, proto.Credentials, bool)
	WriteBackLocalIdle  func(ctx context.Context, acc spi.StoredAccount, orig proto.Credentials, pl proto.Payload, next proto.Credentials)
	RecordAuthError     func(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, errMsg string, reauth, revoked bool)
	ReconcileWriteback  func(ctx context.Context, home string, acc spi.StoredAccount) bool
	RefreshAccount      func(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error)
}

type Manager struct {
	deps Deps

	CodexCLIBinaryOverride    string
	CodexCLIRunner            CodexCLIRunnerFunc
	WakeupSkipJitter          bool
	CodexNpmRegistryBaseURL   string
	CodexGitHubLatestURL      string
	CodexInstallAllowLoopback bool

	wakeupMu         sync.Mutex
	wakeupGeneration uint64
	wakeupHomes      sync.Map
	wakeupCancel     context.CancelFunc

	cliInstallMu  sync.Mutex
	cliInstallJob *codexCLIInstallJob
}

func NewManager(deps Deps) *Manager { return &Manager{deps: deps} }

func (m *Manager) UpdateDeps(deps Deps) {
	m.wakeupMu.Lock()
	m.deps = deps
	m.wakeupMu.Unlock()
}

type WakeupAccountsInput struct {
	AccountIDs      []string `json:"accountIds"`
	Engine          string   `json:"engine,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	Model           string   `json:"model,omitempty"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
	RefreshAfter    *bool    `json:"refreshAfter,omitempty"`
}

type WakeupAccountResult struct {
	AccountID         string `json:"accountId"`
	Email             string `json:"email"`
	WorkspaceName     string `json:"workspaceName,omitempty"`
	Engine            string `json:"engine"`
	Success           bool   `json:"success"`
	HTTPStatus        int    `json:"httpStatus,omitempty"`
	Model             string `json:"model"`
	ReasoningEffort   string `json:"reasoningEffort"`
	Reply             string `json:"reply,omitempty"`
	Error             string `json:"error,omitempty"`
	QuotaRefreshError string `json:"quotaRefreshError,omitempty"`
	DurationMs        int64  `json:"durationMs"`
}

type WakeupAccountsResult struct {
	Total        int                   `json:"total"`
	SuccessCount int                   `json:"successCount"`
	FailureCount int                   `json:"failureCount"`
	Cancelled    bool                  `json:"cancelled,omitempty"`
	Engine       string                `json:"engine"`
	Model        string                `json:"model"`
	Prompt       string                `json:"prompt"`
	DurationMs   int64                 `json:"durationMs"`
	Records      []WakeupAccountResult `json:"records"`
}

func normalizeWakeupEngine(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), proto.WakeupEngineAPI) {
		return proto.WakeupEngineAPI
	}
	return proto.WakeupEngineCLI
}

// WakeupAccount 执行 Codex 定时/单账号窗口唤醒（优先走本机官方 Codex CLI，未安装时回退 API 直连）。
func (m *Manager) WakeupAccount(ctx context.Context, acc spi.StoredAccount, model string) error {
	ctx, cancel := context.WithTimeout(ctx, proto.CLIAccountTimeout+proto.CLIVersionTimeout)
	defer cancel()
	normModel := proto.NormalizeWakeupModel(model)
	if cli := m.DetectCodexCLI(ctx); cli.Available {
		rec := m.wakeupSingleAccountCLI(ctx, cli, acc, normModel, proto.DefaultWakeupReasoningEffort, proto.DefaultWakeupPrompt, true)
		if !rec.Success {
			return errors.New(spi.NonEmptyOr(rec.Error, "Codex CLI 唤醒失败"))
		}
		return nil
	}
	rec := m.wakeupSingleAccount(ctx, acc, normModel, proto.DefaultWakeupReasoningEffort, proto.DefaultWakeupPrompt, true)
	if !rec.Success {
		return errors.New(spi.NonEmptyOr(rec.Error, "Codex 唤醒失败"))
	}
	return nil
}

// CancelWakeup 中止当前正在进行的 Codex 一键唤醒批次。
func (m *Manager) CancelWakeup() bool {
	m.wakeupMu.Lock()
	cancel := m.wakeupCancel
	m.wakeupCancel = nil
	m.wakeupMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// WakeupAccounts 按序批量执行 Codex OAuth 账号唤醒（支持官方 CLI 真机模式与 API 直连备选模式）。
func (m *Manager) WakeupAccounts(ctx context.Context, in WakeupAccountsInput) (WakeupAccountsResult, error) {
	engine := normalizeWakeupEngine(in.Engine)
	model := proto.NormalizeWakeupModel(in.Model)
	effort := proto.NormalizeWakeupReasoningEffort(in.ReasoningEffort)
	prompt := spi.NonEmptyOr(strings.TrimSpace(in.Prompt), proto.DefaultWakeupPrompt)
	refreshAfter := in.RefreshAfter == nil || *in.RefreshAfter

	var cliStatus proto.CodexCLIStatus
	if engine == proto.WakeupEngineCLI {
		cliStatus = m.DetectCodexCLI(ctx)
		if !cliStatus.Available {
			return WakeupAccountsResult{}, errors.New(spi.NonEmptyOr(cliStatus.Message, "未检测到本机官方 Codex CLI，请安装后再试或切换为「API 直连」模式"))
		}
	}
	targets, err := m.resolveWakeupTargets(ctx, in.AccountIDs)
	if err != nil {
		return WakeupAccountsResult{}, err
	}

	batchCtx, releaseBatch := m.beginWakeupBatch(ctx)
	defer releaseBatch()

	startedAt := time.Now()
	res := WakeupAccountsResult{
		Total: len(targets), Engine: engine, Model: model, Prompt: prompt,
		Records: make([]WakeupAccountResult, 0, len(targets)),
	}
	m.runWakeupBatchLoop(batchCtx, targets, engine, cliStatus, model, effort, prompt, refreshAfter, &res)
	res.DurationMs = time.Since(startedAt).Milliseconds()
	if m.deps.Svc.Events != nil {
		m.deps.Svc.Events.NotifyPlatformChanged(proto.PlatformID)
	}
	return res, nil
}

func (m *Manager) resolveWakeupTargets(ctx context.Context, rawIDs []string) ([]spi.StoredAccount, error) {
	if m.deps.Svc.Store == nil {
		return nil, errors.New("Codex 账号存储未就绪")
	}
	allAccs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 Codex 账号列表失败: %w", err)
	}
	byID := make(map[string]spi.StoredAccount, len(allAccs))
	for _, a := range allAccs {
		byID[a.ID] = a
	}
	seen := make(map[string]struct{}, len(rawIDs))
	targets := make([]spi.StoredAccount, 0, len(rawIDs))
	for _, rawID := range rawIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if acc, ok := byID[id]; ok {
			targets = append(targets, acc)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("请至少选择一个有效的 Codex OAuth 账号")
	}
	return targets, nil
}

func (m *Manager) beginWakeupBatch(ctx context.Context) (context.Context, func()) {
	batchCtx, cancel := context.WithCancel(ctx)
	m.wakeupMu.Lock()
	if prev := m.wakeupCancel; prev != nil {
		prev()
	}
	m.wakeupGeneration++
	gen := m.wakeupGeneration
	m.wakeupCancel = cancel
	m.wakeupMu.Unlock()
	return batchCtx, func() {
		cancel()
		m.wakeupMu.Lock()
		if gen == m.wakeupGeneration {
			m.wakeupCancel = nil
		}
		m.wakeupMu.Unlock()
	}
}

func (m *Manager) runWakeupBatchLoop(batchCtx context.Context, targets []spi.StoredAccount, engine string, cliStatus proto.CodexCLIStatus, model, effort, prompt string, refreshAfter bool, res *WakeupAccountsResult) {
	jitterMinMs, jitterMaxMs, accTimeout := 2000, 4500, proto.CLIAccountTimeout
	if engine == proto.WakeupEngineAPI {
		jitterMinMs, jitterMaxMs, accTimeout = 3000, 6500, codexWakeupAccountTimeout
	}
	appendCancelled := func(acc spi.StoredAccount) {
		res.Cancelled = true
		pl := proto.DecodePayload(acc)
		res.Records = append(res.Records, WakeupAccountResult{
			AccountID: acc.ID, Email: spi.NonEmptyOr(acc.Identity, acc.DisplayName), WorkspaceName: pl.AccountName,
			Engine: engine, Model: model, ReasoningEffort: effort, Error: "已取消唤醒",
		})
		res.FailureCount++
	}
	for idx, acc := range targets {
		if batchCtx.Err() != nil {
			appendCancelled(acc)
			continue
		}
		if idx > 0 && !m.WakeupSkipJitter && m.deps.Svc.Host != nil && !m.deps.Svc.Host.SleepWithJitter(batchCtx, jitterMinMs, jitterMaxMs) {
			appendCancelled(acc)
			continue
		}
		accCtx, accCancel := context.WithTimeout(batchCtx, accTimeout)
		var rec WakeupAccountResult
		if engine == proto.WakeupEngineCLI {
			rec = m.wakeupSingleAccountCLI(accCtx, cliStatus, acc, model, effort, prompt, refreshAfter)
		} else {
			rec = m.wakeupSingleAccount(accCtx, acc, model, effort, prompt, refreshAfter)
		}
		accCancel()
		if batchCtx.Err() != nil && !rec.Success {
			res.Cancelled = true
			rec.Error = "已取消唤醒"
		}
		if rec.Success {
			res.SuccessCount++
		} else {
			res.FailureCount++
		}
		res.Records = append(res.Records, rec)
	}
}

func (m *Manager) wakeupSingleAccount(ctx context.Context, acc spi.StoredAccount, model, effort, prompt string, refreshAfter bool) WakeupAccountResult {
	startedAt := time.Now()
	pl := proto.DecodePayload(acc)
	rec := WakeupAccountResult{
		AccountID: acc.ID, Email: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		WorkspaceName: pl.AccountName, Engine: proto.WakeupEngineAPI, Model: model, ReasoningEffort: effort,
	}
	finish := func(errMsg string) WakeupAccountResult {
		rec.DurationMs = time.Since(startedAt).Milliseconds()
		if errMsg != "" {
			rec.Error = logging.RedactSecrets(errMsg)
		}
		return rec
	}
	if pl.AuthMode == "apikey" {
		return finish("Codex API 直连唤醒仅支持 OAuth 账号（API Key 账号不支持）")
	}
	if acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned" || pl.DeviceRestricted || pl.TokenRevoked {
		return finish("账号当前状态不可唤醒，请先检查或重新授权")
	}
	if m.deps.Svc.Proxy != nil {
		ctx = m.deps.Svc.Proxy.WithAccountProxy(ctx, proto.PlatformID, acc.ID)
	}
	if m.deps.SyncFromLocal != nil {
		if synced, changed := m.deps.SyncFromLocal(ctx, acc); changed {
			acc, pl = synced, proto.DecodePayload(synced)
		}
	}

	officialUsing := m.deps.IsUsedByClient != nil && m.deps.IsUsedByClient(acc, pl)
	acc, pl, creds, preErr := m.ensureWakeupAPIToken(ctx, acc, pl, officialUsing)
	if preErr != "" {
		return finish(preErr)
	}
	reply, statusCode, retryAfter, err := m.executeWakeupHTTPWithRetry(ctx, acc, pl, creds, officialUsing, model, effort, prompt)
	rec.HTTPStatus = statusCode
	if errMsg := m.handleWakeupHTTPError(ctx, acc, pl, statusCode, retryAfter, err); errMsg != "" {
		return finish(errMsg)
	}
	rec.Success = true
	rec.Reply = proto.TruncateRunes(reply, 240)
	if refreshAfter {
		rec.QuotaRefreshError = m.refreshAccountAfterWakeup(ctx, acc)
	}
	return finish("")
}

func (m *Manager) ensureWakeupAPIToken(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, officialUsing bool) (spi.StoredAccount, proto.Payload, proto.Credentials, string) {
	creds := m.deps.OpenCredentials(acc)
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		m.deps.RecordAuthError(ctx, acc, pl, mismatchMsg, true, false)
		return acc, pl, creds, mismatchMsg
	}
	if (creds.AccessToken == "" || proto.IsJWTExpired(creds.AccessToken)) && creds.RefreshToken != "" && !officialUsing {
		origCreds := creds
		refreshed, errCode, err := m.deps.RefreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
		if err != nil {
			class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
			if class == proto.AuthErrReused && m.deps.SyncFromLocal != nil {
				if synced, changed := m.deps.SyncFromLocal(ctx, acc); changed {
					acc, pl = synced, proto.DecodePayload(synced)
					creds = m.deps.OpenCredentials(acc)
					err = nil
				}
			}
			if err != nil && (reauth || class == proto.AuthErrReused || creds.AccessToken == "") {
				m.deps.RecordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
				return acc, pl, creds, friendly
			}
		} else {
			creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
			acc, pl, creds, _ = m.deps.PersistRotatedCreds(ctx, acc, origCreds, pl, creds, time.Now().Unix())
			m.deps.WriteBackLocalIdle(ctx, acc, origCreds, pl, creds)
		}
	}
	if strings.TrimSpace(creds.AccessToken) == "" {
		return acc, pl, creds, "账号缺少有效的 access_token，请先刷新或重新授权"
	}
	return acc, pl, creds, ""
}

func (m *Manager) executeWakeupHTTPWithRetry(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials, officialUsing bool, model, effort, prompt string) (string, int, time.Duration, error) {
	accountHeader := spi.NonEmptyOr(pl.AccountID, proto.ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
	reply, statusCode, retryAfter, err := m.sendWakeupResponsesRequest(ctx, acc.ID, creds.AccessToken, accountHeader, model, effort, prompt)
	if err == nil || statusCode != http.StatusUnauthorized || creds.RefreshToken == "" {
		return reply, statusCode, retryAfter, err
	}
	if m.deps.SyncFromLocal != nil {
		if synced, changed := m.deps.SyncFromLocal(ctx, acc); changed {
			acc, pl = synced, proto.DecodePayload(synced)
			creds = m.deps.OpenCredentials(acc)
			accountHeader = spi.NonEmptyOr(pl.AccountID, proto.ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
			reply, statusCode, retryAfter, err = m.sendWakeupResponsesRequest(ctx, acc.ID, creds.AccessToken, accountHeader, model, effort, prompt)
		}
	}
	if err != nil && statusCode == http.StatusUnauthorized && !officialUsing {
		origCreds := creds
		refreshed, errCode, refErr := m.deps.RefreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
		if refErr != nil {
			_, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, refErr.Error())
			m.deps.RecordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
			return "", statusCode, retryAfter, errors.New(friendly)
		}
		creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
		acc, pl, creds, _ = m.deps.PersistRotatedCreds(ctx, acc, origCreds, pl, creds, time.Now().Unix())
		m.deps.WriteBackLocalIdle(ctx, acc, origCreds, pl, creds)
		accountHeader = spi.NonEmptyOr(pl.AccountID, proto.ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
		reply, statusCode, retryAfter, err = m.sendWakeupResponsesRequest(ctx, acc.ID, creds.AccessToken, accountHeader, model, effort, prompt)
	}
	return reply, statusCode, retryAfter, err
}

func (m *Manager) handleWakeupHTTPError(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, statusCode int, retryAfter time.Duration, err error) string {
	if errors.Is(err, proto.ErrDeviceRestricted) {
		pl.DeviceRestricted = true
		pl.DeviceRestrictedReason = proto.DeviceLimitMsg
		if m.deps.Svc.Store != nil {
			_, _ = m.deps.Svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
				Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(proto.DeviceLimitMsg),
			})
		}
		return proto.DeviceLimitMsg
	}
	if err != nil {
		if statusCode == http.StatusTooManyRequests && m.deps.Svc.Host != nil {
			m.deps.Svc.Host.RecordRateLimit(proto.PlatformID, acc.ID, retryAfter, "codex_wakeup_429", false)
		}
		return err.Error()
	}
	return ""
}

func (m *Manager) refreshAccountAfterWakeup(ctx context.Context, acc spi.StoredAccount) string {
	refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var refreshErr error
	if m.deps.Svc.Events != nil {
		refreshErr = m.deps.Svc.Events.TriggerRefreshAccount(refreshCtx, proto.PlatformID, acc.ID, true)
	} else if m.deps.RefreshAccount != nil {
		_, refreshErr = m.deps.RefreshAccount(refreshCtx, acc, true)
	}
	if refreshErr != nil {
		return logging.RedactSecrets(refreshErr.Error())
	}
	return ""
}
