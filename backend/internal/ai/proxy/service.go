package proxy

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

type accountProxyCtxKey struct{}

// Service 统一管理代理池、独立 HTTP Transport 池、多开回环代理桥与连通性探活（完全平台无关）。
type Service struct {
	repo     *store.Repository
	env      *hostenv.Env
	Pool     *TransportPool
	Bridges  *BridgeManager
	ProbeURL string
}

var _ spi.ProxyServices = (*Service)(nil)

func NewService(repo *store.Repository, env *hostenv.Env, pool *TransportPool, bridges *BridgeManager) *Service {
	if pool == nil {
		pool = NewTransportPool()
	}
	if bridges == nil {
		bridges = NewBridgeManager()
	}
	return &Service{repo: repo, env: env, Pool: pool, Bridges: bridges}
}

func (s *Service) WithAccountProxy(ctx context.Context, platformID, accountID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, already := ResolvedProxyFromContext(ctx); already {
		return ctx
	}
	spec := s.ResolveEffectiveForAccount(platformID, accountID)
	if spec.Mode == spi.ProxyModeInherit {
		return ctx
	}
	return context.WithValue(ctx, accountProxyCtxKey{}, spec)
}

func ResolvedProxyFromContext(ctx context.Context) (spi.ResolvedProxySpec, bool) {
	if ctx == nil {
		return spi.ResolvedProxySpec{}, false
	}
	spec, ok := ctx.Value(accountProxyCtxKey{}).(spi.ResolvedProxySpec)
	return spec, ok
}

type TransportPool struct {
	mu            sync.Mutex
	transports    map[string]*http.Transport
	AllowLoopback bool
}

func NewTransportPool() *TransportPool {
	return &TransportPool{transports: make(map[string]*http.Transport)}
}

func proxySpecTransportKey(spec spi.ResolvedProxySpec) string {
	if spec.Mode == spi.ProxyModeDirect {
		return "direct"
	}
	sum := sha256.Sum256([]byte(spec.RawURL()))
	return "proxy:" + hex.EncodeToString(sum[:12])
}

func (p *TransportPool) TransportFor(spec spi.ResolvedProxySpec) *http.Transport {
	key := proxySpecTransportKey(spec)
	p.mu.Lock()
	if tr, ok := p.transports[key]; ok {
		p.mu.Unlock()
		return tr
	}
	tr := BuildIsolatedProxyTransport(spec)
	p.transports[key] = tr
	p.mu.Unlock()
	return tr
}

func BuildIsolatedProxyTransport(spec spi.ResolvedProxySpec) *http.Transport {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, ClientSessionCache: nil},
	}
	if spec.Mode == spi.ProxyModeDirect {
		tr.Proxy = nil
		tr.DialContext = dialer.DialContext
		return tr
	}
	switch spec.Scheme {
	case "socks5", "socks5h":
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialViaSOCKS5(ctx, spec, addr)
		}
	default:
		proxyURL, _ := url.Parse(spec.RawURL())
		tr.Proxy = http.ProxyURL(proxyURL)
		tr.DialContext = dialer.DialContext
	}
	return tr
}

func (p *TransportPool) CloseAll() {
	if p == nil {
		return
	}
	p.mu.Lock()
	all := make([]*http.Transport, 0, len(p.transports))
	for k, tr := range p.transports {
		all = append(all, tr)
		delete(p.transports, k)
	}
	p.mu.Unlock()
	for _, tr := range all {
		tr.CloseIdleConnections()
	}
}

type AccountProxyRoundTripper struct {
	Fallback http.RoundTripper
	Pool     *TransportPool
}

func (rt *AccountProxyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.Pool != nil {
		if spec, ok := ResolvedProxyFromContext(req.Context()); ok {
			if spec.Mode == spi.ProxyModeProfile && spec.FailClosed {
				return nil, errors.New(i18n.T("ai.proxy.profileBrokenFailClosed"))
			}
			if spec.Mode == spi.ProxyModeDirect || (spec.Mode == spi.ProxyModeCustom && spec.Host != "" && spec.Port > 0) {
				if !rt.Pool.AllowLoopback && IsLoopbackHost(req.URL.Hostname()) {
					return rt.Fallback.RoundTrip(req)
				}
				return rt.Pool.TransportFor(spec).RoundTrip(req)
			}
		}
	}
	return rt.Fallback.RoundTrip(req)
}

func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func (s *Service) InvalidatePool() {
	if s != nil && s.Pool != nil {
		s.Pool.CloseAll()
	}
}

func (s *Service) EnsureBridge(instanceID string, upstream spi.ResolvedProxySpec) (string, error) {
	if s == nil || s.Bridges == nil {
		return "", nil
	}
	return s.Bridges.EnsureBridge(instanceID, upstream)
}

func (s *Service) StopBridge(instanceID string) {
	if s != nil && s.Bridges != nil {
		s.Bridges.Stop(instanceID)
	}
}

func (s *Service) ActiveBridgeAddr(instanceID string) string {
	if s == nil || s.Bridges == nil {
		return ""
	}
	return s.Bridges.ActiveAddr(instanceID)
}

func BuildLaunchArtifacts(spec spi.ResolvedProxySpec, bridgeURL string) (cliFlags []string, extraEnv []string, removeEnv []string) {
	allProxyEnvKeys := []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	}
	switch spec.Mode {
	case spi.ProxyModeDirect:
		return []string{"--no-proxy-server"}, nil, allProxyEnvKeys
	case spi.ProxyModeCustom:
		effectiveURL := strings.TrimSpace(bridgeURL)
		if effectiveURL == "" {
			effectiveURL = spec.RawURL()
		}
		if effectiveURL == "" {
			return nil, nil, nil
		}
		bypass := spi.NonEmptyOr(spec.BypassList, "localhost,127.0.0.1,::1,.local")
		chromiumBypass := strings.ReplaceAll(bypass, ",", ";")
		if !strings.Contains(chromiumBypass, "<-loopback>") {
			chromiumBypass = "<-loopback>;" + chromiumBypass
		}
		cliFlags = append(cliFlags, "--proxy-server="+effectiveURL, "--proxy-bypass-list="+chromiumBypass)
		if spec.WebRTCLeakGuard {
			cliFlags = append(cliFlags, "--force-webrtc-ip-handling-policy=disable_non_proxied_udp")
		}
		if spec.StrictDNSGuard {
			cliFlags = append(cliFlags, "--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE 127.0.0.1 , EXCLUDE localhost")
		}
		extraEnv = []string{
			"HTTP_PROXY=" + effectiveURL, "HTTPS_PROXY=" + effectiveURL, "ALL_PROXY=" + effectiveURL, "NO_PROXY=" + bypass,
			"http_proxy=" + effectiveURL, "https_proxy=" + effectiveURL, "all_proxy=" + effectiveURL, "no_proxy=" + bypass,
		}
		return cliFlags, extraEnv, allProxyEnvKeys
	default:
		return nil, nil, nil
	}
}

var defaultProxyProbeEndpoints = []string{"https://ipwho.is/", "https://api.ip.sb/geoip"}

func (s *Service) ProbeProfile(ctx context.Context, profileID string) (spi.ProxyProbeResult, error) {
	prof, found, err := s.repo.GetProxyProfile(ctx, profileID)
	if err != nil {
		return spi.ProxyProbeResult{}, err
	}
	if !found {
		return spi.ProxyProbeResult{}, fmt.Errorf("%s", i18n.T("ai.proxy.profileNotFound", i18n.Vars{"id": profileID}))
	}
	spec := spi.ResolvedProxySpec{
		Mode: spi.ProxyModeCustom, ProfileID: prof.ID, Label: prof.Name,
		Scheme: prof.Scheme, Host: prof.Host, Port: prof.Port,
		Username: prof.Username, Password: s.env.OpenSecret(prof.PasswordSealed),
		ExpectedCountry: prof.ExpectedCountry, BypassList: prof.BypassList,
	}
	res := s.ProbeResolved(ctx, spec)
	prof.LastProbe = &res
	_ = s.repo.SaveProxyProfile(ctx, prof)
	return res, nil
}

func (s *Service) ProbeAll(ctx context.Context) map[string]spi.ProxyProbeResult {
	list, _ := s.repo.ListProxyProfiles(ctx)
	results := make(map[string]spi.ProxyProbeResult, len(list))
	var wg sync.WaitGroup
	var resMu sync.Mutex
	sem := make(chan struct{}, 4)
	for _, prof := range list {
		p := prof
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			spec := spi.ResolvedProxySpec{
				Mode: spi.ProxyModeCustom, ProfileID: p.ID, Label: p.Name,
				Scheme: p.Scheme, Host: p.Host, Port: p.Port,
				Username: p.Username, Password: s.env.OpenSecret(p.PasswordSealed),
				ExpectedCountry: p.ExpectedCountry, BypassList: p.BypassList,
			}
			r1 := s.ProbeResolved(ctx, spec)
			if ctx.Err() != nil {
				return // 被终止的探测结果不可信，不记录也不落盘
			}
			resMu.Lock()
			results[p.ID] = r1
			resMu.Unlock()
		}()
	}
	wg.Wait()
	saveCtx := context.WithoutCancel(ctx)
	for _, p := range list {
		if r1, ok := results[p.ID]; ok {
			cp := r1
			p.LastProbe = &cp
			_ = s.repo.SaveProxyProfile(saveCtx, p)
		}
	}
	return results
}

func (s *Service) ProbeBinding(ctx context.Context, cfg spi.ProxyBindingConfig, platformID, bindAccountID string) spi.ProxyProbeResult {
	inst := spi.ManagedInstance{
		Platform:      strings.ToLower(strings.TrimSpace(platformID)),
		BindAccountID: strings.TrimSpace(bindAccountID),
		Proxy:         cfg,
	}
	return s.ProbeResolved(ctx, s.ResolveEffectiveForInstance(ctx, inst))
}

func (s *Service) ProbeResolved(ctx context.Context, spec spi.ResolvedProxySpec) spi.ProxyProbeResult {
	nowMs := time.Now().UnixMilli()
	if spec.Mode == spi.ProxyModeProfile && spec.Host == "" {
		return spi.ProxyProbeResult{Reachable: false, Error: i18n.T("ai.proxy.bindingDeleted"), CheckedAt: nowMs}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var client *http.Client
	if spec.Mode == spi.ProxyModeInherit {
		if s.env != nil && s.env.Client != nil {
			client = s.env.Client
		} else {
			client = &http.Client{Timeout: 9 * time.Second}
		}
	} else {
		tr := BuildIsolatedProxyTransport(spec)
		defer tr.CloseIdleConnections()
		client = &http.Client{Timeout: 9 * time.Second, Transport: tr}
	}

	endpoints := defaultProxyProbeEndpoints
	if strings.TrimSpace(s.ProbeURL) != "" {
		endpoints = []string{strings.TrimSpace(s.ProbeURL)}
	}
	var lastErr error
	for _, ep := range endpoints {
		started := time.Now()
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, ep, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "MoteHalo-ProxyCheck/1.0")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("%s", i18n.T("ai.proxy.probeHTTPStatus", i18n.Vars{"status": resp.StatusCode}))
			continue
		}
		parsed, ok := parseGeoIPProbeBody(body)
		if !ok {
			lastErr = errors.New(i18n.T("ai.proxy.probeInvalidIP"))
			continue
		}
		parsed.Reachable = true
		parsed.LatencyMs = time.Since(started).Milliseconds()
		parsed.CheckedAt = time.Now().UnixMilli()
		exp := NormalizeCountryCode(spec.ExpectedCountry)
		parsed.CountryMatched = exp == "" || strings.EqualFold(parsed.CountryCode, exp)
		return parsed
	}
	errMsg := i18n.T("ai.proxy.probeFailed")
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	return spi.ProxyProbeResult{Reachable: false, Error: errMsg, CheckedAt: time.Now().UnixMilli()}
}

func parseGeoIPProbeBody(body []byte) (spi.ProxyProbeResult, bool) {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil || m == nil {
		return spi.ProxyProbeResult{}, false
	}
	getStr := func(doc map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := doc[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	ip := getStr(m, "ip", "query", "ip_address")
	if ip == "" {
		return spi.ProxyProbeResult{}, false
	}
	cc := strings.ToUpper(getStr(m, "country_code", "country_iso", "countryCode"))
	cn := getStr(m, "country", "country_name")
	if cc == "" && len(cn) == 2 {
		cc = strings.ToUpper(cn)
	}
	isp := getStr(m, "isp", "organization", "asn_org")
	if isp == "" {
		if connObj, ok := m["connection"].(map[string]any); ok {
			isp = getStr(connObj, "isp", "org")
		}
	}
	return spi.ProxyProbeResult{
		ExitIP: ip, CountryCode: cc, CountryName: cn,
		Region: getStr(m, "region", "regionName", "region_name"),
		City:   getStr(m, "city"), ISP: isp,
	}, true
}
