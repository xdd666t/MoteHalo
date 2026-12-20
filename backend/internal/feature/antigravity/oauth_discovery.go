package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/proto"
)

func (p *Plugin) installRoots(ctx context.Context) []string {
	var customPaths map[string]string
	if p.svc.Store != nil {
		customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	home, localApp, isolated := "", "", true
	if p.svc.Host != nil {
		home = p.svc.Host.HomeDir()
		localApp = p.svc.Host.LocalAppDir()
		isolated = p.svc.Host.IsolatedHost()
	}
	return proto.InstallRootsForOS(runtime.GOOS, home, localApp, isolated, customPaths)
}

func (p *Plugin) resolveOAuthCandidates(ctx context.Context) (oauthCandidates, error) {
	if c, ok := p.resolveStaticOAuthCandidates(); ok {
		return c, nil
	}
	p.oauthDiscoveryMu.Lock()
	defer p.oauthDiscoveryMu.Unlock()
	if c, ok := p.loadCachedOAuthDiscoveryLocked(ctx); ok {
		return c, nil
	}
	preferredCID, fallbackCIDs, secrets, srcPath, srcSize, srcMod := p.scanInstallRootsForOAuth(ctx)
	if len(secrets) == 0 || (preferredCID == "" && len(fallbackCIDs) == 0) {
		fallbackCIDs, secrets, srcPath, srcSize, srcMod = p.scanCLIBinariesForOAuth(fallbackCIDs, secrets, srcPath, srcSize, srcMod)
	}
	allCIDs := mergePreferredCIDs(preferredCID, fallbackCIDs)
	if len(allCIDs) == 0 || len(secrets) == 0 {
		return oauthCandidates{}, errors.New(i18n.T("antigravity.oauthConfigNotFound", oauth.ExternalOAuthClientsFileName))
	}
	cid := allCIDs[0]
	verified := len(allCIDs) == 1 && len(secrets) == 1
	p.discoveredID, p.discoveredIDs, p.discoveredSecrets, p.discoveredVerified = cid, allCIDs, secrets, verified
	p.discoveredSrcPath, p.discoveredSrcSize, p.discoveredSrcMod = srcPath, srcSize, srcMod
	return oauthCandidates{ClientID: cid, ClientIDs: allCIDs, Secrets: secrets, Verified: verified, SourcePath: srcPath, SourceSize: srcSize, SourceMod: srcMod}, nil
}

func (p *Plugin) resolveStaticOAuthCandidates() (oauthCandidates, bool) {
	if p.OAuthClientID != "" && p.OAuthClientSecret != "" {
		return oauthCandidates{ClientID: p.OAuthClientID, ClientIDs: []string{p.OAuthClientID}, Secrets: []string{p.OAuthClientSecret}, Verified: true}, true
	}
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		if id, sec := strings.TrimSpace(os.Getenv(envOAuthClientID)), strings.TrimSpace(os.Getenv(envOAuthClientSecret)); id != "" && sec != "" {
			return oauthCandidates{ClientID: id, ClientIDs: []string{id}, Secrets: []string{sec}, Verified: true}, true
		}
	}
	if p.svc.Host != nil {
		var ext struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		}
		if oauth.ReadExternalOAuthClientsSection(p.svc.Host.Paths().DataDir, PlatformID, &ext) && ext.ClientID != "" && ext.ClientSecret != "" {
			return oauthCandidates{ClientID: ext.ClientID, ClientIDs: []string{ext.ClientID}, Secrets: []string{ext.ClientSecret}, Verified: true}, true
		}
	}
	return oauthCandidates{}, false
}

func (p *Plugin) loadCachedOAuthDiscoveryLocked(ctx context.Context) (oauthCandidates, bool) {
	if p.discoveredID != "" && len(p.discoveredSecrets) > 0 {
		ids := append([]string(nil), p.discoveredIDs...)
		if len(ids) == 0 {
			ids = []string{p.discoveredID}
		}
		return oauthCandidates{
			ClientID: p.discoveredID, ClientIDs: ids, Secrets: append([]string(nil), p.discoveredSecrets...),
			Verified: p.discoveredVerified, SourcePath: p.discoveredSrcPath, SourceSize: p.discoveredSrcSize, SourceMod: p.discoveredSrcMod,
		}, true
	}
	if p.svc.Store == nil {
		return oauthCandidates{}, false
	}
	raw, ok, _ := p.svc.Store.GetRawDocument(ctx, discoveryCacheDocKey)
	if !ok || raw == "" {
		return oauthCandidates{}, false
	}
	var doc struct {
		CIDSealed, SecSealed, SrcPath string
		SrcSize, SrcMod               int64
	}
	if json.Unmarshal([]byte(raw), &doc) != nil || doc.SrcPath == "" {
		return oauthCandidates{}, false
	}
	cid := strings.TrimSpace(p.svc.Host.OpenSecret(doc.CIDSealed))
	sec := strings.TrimSpace(p.svc.Host.OpenSecret(doc.SecSealed))
	st, err := os.Stat(doc.SrcPath)
	if cid == "" || sec == "" || err != nil || st.Size() != doc.SrcSize || st.ModTime().Unix() != doc.SrcMod {
		return oauthCandidates{}, false
	}
	p.discoveredID, p.discoveredIDs, p.discoveredSecrets, p.discoveredVerified = cid, []string{cid}, []string{sec}, true
	p.discoveredSrcPath, p.discoveredSrcSize, p.discoveredSrcMod = doc.SrcPath, doc.SrcSize, doc.SrcMod
	return oauthCandidates{ClientID: cid, ClientIDs: []string{cid}, Secrets: []string{sec}, Verified: true, SourcePath: doc.SrcPath, SourceSize: doc.SrcSize, SourceMod: doc.SrcMod}, true
}

func (p *Plugin) scanInstallRootsForOAuth(ctx context.Context) (preferredCID string, fallbackCIDs, secrets []string, srcPath string, srcSize, srcMod int64) {
	for _, root := range p.installRoots(ctx) {
		for _, res := range []string{filepath.Join(root, "Contents", "Resources"), filepath.Join(root, "resources"), root} {
			if preferredCID == "" {
				if asar := filepath.Join(res, "app.asar"); hostenv.FileExistsRegular(asar) {
					preferredCID = proto.ExtractClientIDFromAsar(asar)
				}
			}
			if len(secrets) > 0 {
				continue
			}
			fallbackCIDs, secrets, srcPath, srcSize, srcMod = scanDirOAuthBinaries(res, fallbackCIDs, secrets, srcPath, srcSize, srcMod)
		}
	}
	return preferredCID, fallbackCIDs, secrets, srcPath, srcSize, srcMod
}

func scanDirOAuthBinaries(res string, fallbackCIDs, secrets []string, srcPath string, srcSize, srcMod int64) ([]string, []string, string, int64, int64) {
	for _, lp := range proto.FindOAuthScanBinaries(res) {
		cids, secs, sz, mod := proto.ScanBinaryForOAuth(lp)
		fallbackCIDs = appendUniqueStrings(fallbackCIDs, cids)
		if len(secs) > 0 {
			return fallbackCIDs, secs, lp, sz, mod
		}
	}
	return fallbackCIDs, secrets, srcPath, srcSize, srcMod
}

func (p *Plugin) scanCLIBinariesForOAuth(fallbackCIDs, secrets []string, srcPath string, srcSize, srcMod int64) ([]string, []string, string, int64, int64) {
	var cliBins []string
	if ov := strings.TrimSpace(p.AgyBinaryOverride); ov != "" {
		cliBins = append(cliBins, ov)
	}
	if bin := p.DetectBinary(); bin != "" {
		cliBins = append(cliBins, bin)
	}
	if p.svc.Host != nil && strings.TrimSpace(p.svc.Host.HomeDir()) != "" {
		cliBins = append(cliBins, filepath.Join(p.svc.Host.HomeDir(), ".gemini", "bin", "agy"))
	}
	for _, bin := range cliBins {
		if !hostenv.FileExistsRegular(bin) {
			continue
		}
		cids, secs, sz, mod := proto.ScanBinaryForOAuth(bin)
		fallbackCIDs = appendUniqueStrings(fallbackCIDs, cids)
		if len(secrets) == 0 && len(secs) > 0 {
			return fallbackCIDs, secs, bin, sz, mod
		}
	}
	return fallbackCIDs, secrets, srcPath, srcSize, srcMod
}

func appendUniqueStrings(dst, items []string) []string {
	for _, c := range items {
		if c == "" {
			continue
		}
		dup := false
		for _, ex := range dst {
			if ex == c {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, c)
		}
	}
	return dst
}

func mergePreferredCIDs(preferredCID string, fallbackCIDs []string) []string {
	var all []string
	if preferredCID != "" {
		all = append(all, preferredCID)
	}
	for _, c := range fallbackCIDs {
		if c != preferredCID {
			all = append(all, c)
		}
	}
	return all
}

func (p *Plugin) lockVerifiedSecret(ctx context.Context, cid, sec, srcPath string, srcSize, srcMod int64) {
	p.oauthDiscoveryMu.Lock()
	p.discoveredID, p.discoveredIDs, p.discoveredSecrets, p.discoveredVerified = cid, []string{cid}, []string{sec}, true
	p.oauthDiscoveryMu.Unlock()
	if p.svc.Store != nil && p.svc.Host != nil && srcPath != "" {
		cidS, _ := p.svc.Host.SealSecret(cid)
		secS, _ := p.svc.Host.SealSecret(sec)
		raw, _ := json.Marshal(map[string]any{"CIDSealed": cidS, "SecSealed": secS, "SrcPath": srcPath, "SrcSize": srcSize, "SrcMod": srcMod})
		_ = p.svc.Store.PutRawDocument(ctx, discoveryCacheDocKey, string(raw))
	}
}
