package antigravity

import (
	"sync"

	"mote/backend/internal/ai/usage"
)

type agOAuthState struct {
	oauthDiscoveryMu   sync.Mutex
	discoveredID       string
	discoveredIDs      []string
	discoveredSecrets  []string
	discoveredVerified bool
	discoveredSrcPath  string
	discoveredSrcSize  int64
	discoveredSrcMod   int64
	oauthMu            sync.Mutex
	pending            *pendingOAuth
}

type agCLIState struct {
	AgyBinaryOverride    string
	AgyManifestBaseURL   string
	AgyAllowLoopbackTest bool
	AgyRunner            agyCLIRunner
	agyProbeMu           sync.Mutex
	agyProbeCache        *agyCLIProbeCache
	agyVerMu             sync.Mutex
	agyVerBin            string
	agyVerSize           int64
	agyVerModNano        int64
	agyVerChecked        bool
	agyVerErr            *agyCLIQuotaError
	agyInstallMu         sync.Mutex
	agyInstallJob        *agyCLIInstallJob
	cliProfileMu         sync.Mutex
	cliProfileLocks      map[string]*sync.Mutex
}

type agUsageState struct {
	cacheMu     sync.Mutex
	qCache      map[string]cachedQuota
	scanner     *convDBScanner
	calibrator  *usage.QuotaCalibrator
	pricing     *agPricingStore
	liveLog     *usage.LiveQuotaDebugLogger
	liveCache   agLiveQuotaCache
	reconcileMu sync.RWMutex
	reconciles  map[string]usage.LiveReconcileRecord
}
