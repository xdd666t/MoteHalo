package codex

import (
	"sync"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

type codexOAuthState struct {
	oauthDiscoveryMu sync.Mutex
	discoveredID     string
	oauthMu          sync.Mutex
	pending          *pendingOAuth
}

type codexCLIState struct {
	cliInstallMu              sync.Mutex
	cliInstallJob             *codexCLIInstallJob
	CodexCLIBinaryOverride    string
	CodexCLIRunner            CodexCLIRunnerFunc
	DegradeCLIRunner          DegradeCLIRunnerFunc
	DegradeCLICapsOverride    *DegradeCLICapabilities
	DegradeSkipJitter         bool
	TaskResumeRunner          TaskResumeRunnerFunc
	WakeupSkipJitter          bool
	CodexNpmRegistryBaseURL   string
	CodexGitHubLatestURL      string
	CodexInstallAllowLoopback bool
}

type codexDegradeState struct {
	degradeMu        sync.Mutex
	degradeStore     *degradeStore
	activeDegrade    *degradeActiveJob
	degradeCapsMu    sync.Mutex
	degradeCapsCache map[string]DegradeCLICapabilities
}

type codexUsageState struct {
	scanner      *rolloutScanner
	calibrator   *usage.QuotaCalibrator
	liveLog      *usage.LiveQuotaDebugLogger
	liveCache    codexLiveQuotaCache
	resetCredits resetCreditCache
	reconcileMu  sync.RWMutex
	reconciles   map[string]usage.LiveReconcileRecord
	smartMu      sync.Mutex
	smartHistory []int64
	smartStatus  spi.SmartRefreshStatus
}
