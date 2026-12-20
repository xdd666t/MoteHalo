package degrade

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/appserver"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	DegradeTransportCLI = "app-server"

	DefaultDegradeBenchmarkID = "animation"
	DefaultDegradeModel       = proto.DefaultWakeupModel
	DefaultDegradeEffort      = "high"
	DefaultDegradeConcurrency = 1
	MaxDegradeConcurrency     = 5
	MaxDegradeAccounts        = 200
	MaxDegradePromptBytes     = 100 * 1024
	MaxDegradeArtifactBytes   = 4 * 1024 * 1024
	DefaultDegradeRetention   = 7
	MaxDegradeRetention       = 3650
	DegradePreviewRunes       = 1600
	DegradeHistoryDefaultPage = 20
)

const (
	DegradeStatusRunning     = "running"
	DegradeStatusCancelling  = "cancelling"
	DegradeStatusCompleted   = "completed"
	DegradeStatusCancelled   = "cancelled"
	DegradeStatusInterrupted = "interrupted"

	DegradeItemQueued      = "queued"
	DegradeItemRunning     = "running"
	DegradeItemCompleted   = "completed"
	DegradeItemFailed      = "failed"
	DegradeItemCancelled   = "cancelled"
	DegradeItemInterrupted = "interrupted"
)

type Deps struct {
	Svc            spi.RuntimeServices
	AppServer      *appserver.Manager
	SaveRateLimits func(ctx context.Context, acc spi.StoredAccount, rl appserver.RateLimitsResult) (*proto.Quota, error)
}

type Engine struct {
	deps Deps

	DegradeSkipJitter bool

	mu     sync.Mutex
	store  *degradeStore
	active *degradeActiveJob
}

func NewEngine(deps Deps) *Engine {
	return &Engine{deps: deps}
}

func (e *Engine) UpdateDeps(deps Deps) {
	e.mu.Lock()
	e.deps = deps
	e.store = nil
	e.mu.Unlock()
}

type DegradeStartInput struct {
	AccountIDs      []string `json:"accountIds"`
	BenchmarkID     string   `json:"benchmarkId"`
	Prompt          string   `json:"prompt,omitempty"`
	Model           string   `json:"model"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
	Concurrency     int      `json:"concurrency,omitempty"`
	RefreshAfter    bool     `json:"refreshAfter,omitempty"`
}

type DegradeTokenUsage struct {
	InputTokens       int64 `json:"inputTokens,omitempty"`
	CachedInputTokens int64 `json:"cachedInputTokens,omitempty"`
	OutputTokens      int64 `json:"outputTokens,omitempty"`
	TotalTokens       int64 `json:"totalTokens,omitempty"`
}

type DegradeQuotaSnapshot struct {
	ConsumedPercent        *float64 `json:"consumedPercent,omitempty"`
	BeforeRemainingPercent *int     `json:"beforeRemainingPercent,omitempty"`
	RemainingPercent       *int     `json:"remainingPercent,omitempty"`
	WindowMinutes          int64    `json:"windowMinutes,omitempty"`
	ResetAt                int64    `json:"resetAt,omitempty"`
}

type DegradeItem struct {
	ID            string                `json:"id"`
	AccountID     string                `json:"accountId"`
	AccountEmail  string                `json:"accountEmail"`
	WorkspaceName string                `json:"workspaceName,omitempty"`
	PlanType      string                `json:"planType,omitempty"`
	Status        string                `json:"status"`
	Stage         string                `json:"stage,omitempty"`
	StreamChars   int                   `json:"streamChars,omitempty"`
	StartedAt     int64                 `json:"startedAt,omitempty"`
	FinishedAt    int64                 `json:"finishedAt,omitempty"`
	RoundIndex    int                   `json:"roundIndex,omitempty"`
	TotalRounds   int                   `json:"totalRounds,omitempty"`
	ReplyPreview  string                `json:"replyPreview,omitempty"`
	HasHTML       bool                  `json:"hasHtml"`
	Error         string                `json:"error,omitempty"`
	ResponseModel string                `json:"responseModel,omitempty"`
	ReroutedFrom  string                `json:"reroutedFrom,omitempty"`
	Usage         *DegradeTokenUsage    `json:"usage,omitempty"`
	Quota         *DegradeQuotaSnapshot `json:"quota,omitempty"`
}

type DegradeBatch struct {
	ID           string        `json:"id"`
	Revision     uint64        `json:"revision"`
	CreatedAt    int64         `json:"createdAt"`
	FinishedAt   int64         `json:"finishedAt,omitempty"`
	Status       string        `json:"status"`
	BenchmarkID  string        `json:"benchmarkId"`
	Prompt       string        `json:"prompt"`
	Model        string        `json:"model"`
	Effort       string        `json:"effort"`
	Concurrency  int           `json:"concurrency"`
	RefreshAfter bool          `json:"refreshAfter"`
	Transport    string        `json:"transport"`
	Items        []DegradeItem `json:"items"`
	Error        string        `json:"error,omitempty"`
}

type DegradeArtifact struct {
	RawReply          string   `json:"rawReply"`
	HTML              string   `json:"html,omitempty"`
	SubReplies        []string `json:"subReplies,omitempty"`
	SubExpectedCounts []int    `json:"subExpectedCounts,omitempty"`
}

type DegradeBatchSummary struct {
	ID          string `json:"id"`
	CreatedAt   int64  `json:"createdAt"`
	FinishedAt  int64  `json:"finishedAt,omitempty"`
	Status      string `json:"status"`
	BenchmarkID string `json:"benchmarkId"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Total       int    `json:"total"`
	Completed   int    `json:"completed"`
	Failed      int    `json:"failed"`
}

type DegradeHistoryPage struct {
	Items   []DegradeBatchSummary `json:"items"`
	HasMore bool                  `json:"hasMore"`
	Total   int                   `json:"total"`
}

type DegradeRetentionSettings struct {
	Days int `json:"days"`
}

type DegradeCleanupSummary struct {
	DeletedCount int `json:"deletedCount"`
}

func IsBatchRunningStatus(status string) bool { return isDegradeBatchRunningStatus(status) }
func NewUUIDv4() string                       { return newDegradeUUIDv4() }

func isDegradeBatchRunningStatus(status string) bool {
	return status == DegradeStatusRunning || status == DegradeStatusCancelling
}

func isDegradeItemTerminal(status string) bool {
	return status != DegradeItemQueued && status != DegradeItemRunning
}

func newDegradeUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func isValidDegradeUUID(raw string) bool {
	if len(raw) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := raw[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func normalizeDegradeBenchmarkID(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return DefaultDegradeBenchmarkID
	}
	if len(clean) > 64 {
		return clean[:64]
	}
	return clean
}

func normalizeDegradeConcurrency(v int) (int, error) {
	switch v {
	case 0:
		return DefaultDegradeConcurrency, nil
	case 1, 2, 3, MaxDegradeConcurrency:
		return v, nil
	default:
		return 0, errors.New(i18n.T("codex.degradeConcurrencyOptions", MaxDegradeConcurrency))
	}
}
