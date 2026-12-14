package antigravity

import (
	"sync"

	"mote/backend/internal/feature/antigravity/agcli"
	"mote/backend/internal/feature/antigravity/telemetry"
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

type agQuotaCacheState struct {
	cacheMu sync.Mutex
	qCache  map[string]cachedQuota
}

type agEmbeddedSubsystems struct {
	*agcli.Manager
	*telemetry.Engine
}
