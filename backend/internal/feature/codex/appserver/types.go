package appserver

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	DefaultTurnIdleTimeout = 120 * time.Second
	DefaultCallTimeout     = 30 * time.Second
	MinAppServerSemver     = "0.160.0"
)

// RPCError 表示 codex app-server 返回的结构化 JSON-RPC 或业务错误。
type RPCError struct {
	Code              int
	Method            string
	Message           string
	CodexErrorInfo    string
	AdditionalDetails string
	HTTPStatus        int
	IsMethodNotFound  bool
	IsDeviceLimited   bool
	IsRateLimited     bool
	IsUnauthorized    bool
	IsIdleTimeout     bool
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if strings.TrimSpace(e.Message) != "" {
		parts = append(parts, strings.TrimSpace(e.Message))
	}
	if strings.TrimSpace(e.CodexErrorInfo) != "" && !strings.Contains(strings.ToLower(e.Message), strings.ToLower(e.CodexErrorInfo)) {
		parts = append(parts, fmt.Sprintf("[%s]", e.CodexErrorInfo))
	}
	if strings.TrimSpace(e.AdditionalDetails) != "" && !strings.Contains(e.Message, e.AdditionalDetails) {
		parts = append(parts, strings.TrimSpace(e.AdditionalDetails))
	}
	if len(parts) == 0 {
		if e.Code != 0 {
			return i18n.T("codex.rpcErrorCode", e.Code)
		}
		return i18n.T("codex.rpcExecFailed")
	}
	return strings.Join(parts, " ")
}

// LaunchConfig 描述单次 codex app-server --listen stdio:// 启动配置。
type LaunchConfig struct {
	BinaryPath string
	Version    string
	CodexHome  string
	WorkDir    string
	ExtraEnv   []string
	RemoveEnv  []string
}

// AccountReadResult 映射 app-server `account/read` 返回值。
type AccountReadResult struct {
	AccountType      string
	Email            string
	PlanType         string
	WorkspaceName    string
	UserID           string
	RequiresOpenAI   bool
	RawWorkspaceName string
}

// RateLimitWindow 映射 app-server `RateLimitWindow`。
type RateLimitWindow struct {
	UsedPercent        float64
	WindowDurationMins int64
	ResetsAtSec        int64
}

// ResetCreditRecord 映射 app-server `RateLimitResetCredit`（保留服务端不透明 ID 供幂等兑换）。
type ResetCreditRecord struct {
	ID          string
	Status      string
	ResetType   string
	GrantedAtMs int64
	ExpiresAtMs int64
}

// RateLimitsResult 映射 app-server `account/rateLimits/read` 或 `account/rateLimits/updated`。
type RateLimitsResult struct {
	AccountID             string
	PlanType              string
	Primary               *RateLimitWindow
	Secondary             *RateLimitWindow
	CodeReview            *RateLimitWindow
	ResetCreditsAvailable int
	ResetCredits          []ResetCreditRecord
	OrdinaryUsageAllowed  *bool
	RateLimitReachedType  string
}

// TokenUsage 映射 app-server `thread/tokenUsage/updated`。
type TokenUsage struct {
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	TotalTokens       int64
}

// TurnProgress 用于向调用方流式上报当前阶段与实时预览。
type TurnProgress struct {
	Stage            string // connecting | thinking | streaming
	Delta            string
	AccumulatedChars int
	Preview          string
}

// TurnRequest 描述通过 `thread/start` + `turn/start` 执行的一轮只读无工具对话请求。
type TurnRequest struct {
	Prompt                string
	Model                 string
	Effort                string
	DeveloperInstructions string
	WorkspaceDir          string
	IdleTimeout           time.Duration
	OnProgress            func(TurnProgress)
}

// TurnResult 映射一轮 `turn/start` 完成后的结构化产物。
type TurnResult struct {
	Reply         string
	ResponseModel string
	ReroutedFrom  string
	Usage         *TokenUsage
	RateLimits    *RateLimitsResult
}

// ConsumeResetResult 映射 `account/rateLimitResetCredit/consume` 返回结果。
type ConsumeResetResult struct {
	Outcome string // reset | nothingToReset | noCredit | alreadyRedeemed
}

// Session 定义单个隔离 `codex app-server` 会话的协议能力，便于单测无副作用替换。
type Session interface {
	Initialize(ctx context.Context) error
	ReadAccount(ctx context.Context, refreshToken bool) (AccountReadResult, error)
	ReadRateLimits(ctx context.Context) (RateLimitsResult, error)
	ListModels(ctx context.Context) ([]proto.CodexModelOption, error)
	ConsumeResetCredit(ctx context.Context, creditID, idempotencyKey string) (ConsumeResetResult, error)
	RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error)
	Close() error
}

// SessionFactory 允许单测注入无子进程的 app-server 会话桩。
type SessionFactory func(ctx context.Context, cfg LaunchConfig) (Session, error)

// CommandRunnerFunc 允许单测注入 `--version` / `app-server --help` 探针桩。
type CommandRunnerFunc func(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error)

type Deps struct {
	Svc                 spi.RuntimeServices
	SyncFromLocal       func(ctx context.Context, acc spi.StoredAccount) (spi.StoredAccount, bool)
	IsUsedByClient      func(acc spi.StoredAccount, pl proto.Payload) bool
	OpenCredentials     func(acc spi.StoredAccount) proto.Credentials
	ReconcileWriteback  func(ctx context.Context, home string, acc spi.StoredAccount) bool
	WriteBackLocalIdle  func(ctx context.Context, acc spi.StoredAccount, orig proto.Credentials, pl proto.Payload, next proto.Credentials)
	OnDrainBeforeUpdate func()
}

type cliInstallJob struct {
	status proto.CodexCLIStatus
	cancel context.CancelFunc
}

type cachedCompat struct {
	mtimeUnixNano int64
	size          int64
	version       string
	compatible    bool
	reason        string
}

// Manager 统一管理官方 Codex CLI 探测、版本择优、能力校验、原子安装升级、隔离目录与 app-server 会话。
type Manager struct {
	deps Deps

	CodexCLIBinaryOverride    string
	CommandRunner             CommandRunnerFunc
	SessionFactory            SessionFactory
	CodexNpmRegistryBaseURL   string
	CodexGitHubLatestURL      string
	CodexInstallAllowLoopback bool

	mu               sync.Mutex
	compatCache      map[string]cachedCompat
	incompatPaths    map[string]string
	latestVerCache   string
	latestCheckedAt  time.Time
	cliInstallMu     sync.Mutex
	cliInstallJob    *cliInstallJob
	modelsMu         sync.Mutex
	cachedCatalog    *proto.CodexModelCatalog
	activeSessionsMu sync.Mutex
	activeSessions   map[uint64]context.CancelFunc
	nextSessionSeq   uint64
	activeWG         sync.WaitGroup
}

func NewManager(deps Deps) *Manager {
	return &Manager{
		deps:           deps,
		compatCache:    make(map[string]cachedCompat),
		incompatPaths:  make(map[string]string),
		activeSessions: make(map[uint64]context.CancelFunc),
	}
}

func (m *Manager) UpdateDeps(deps Deps) {
	m.mu.Lock()
	m.deps = deps
	m.mu.Unlock()
}

// ErrCLIUnavailable / ErrCLIIncompatible 供上层快速识别 CLI 缺失或版本不兼容。
var (
	ErrCLIUnavailable  = proto.LocalizedErr("codex.cliUnavailable")
	ErrCLIIncompatible = proto.LocalizedErr("codex.cliIncompatible")
)
