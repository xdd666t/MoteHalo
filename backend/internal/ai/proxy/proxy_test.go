package proxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

func TestProxyServiceCRUDAndResolution(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()
	svc := NewService(repo, &hostenv.Env{Isolated: true}, nil, nil)
	defer svc.Bridges.StopAll()
	defer svc.Pool.CloseAll()

	view, err := svc.UpsertProfile(ctx, spi.ProxyProfileInput{
		Name:            "Tokyo",
		RawURL:          "socks5h://u1:s3cr3t@127.0.0.1:1080",
		ExpectedCountry: "jp",
	})
	if err != nil {
		t.Fatalf("UpsertProfile failed: %v", err)
	}
	if !view.HasPassword || view.ExpectedCountry != "JP" {
		t.Fatalf("unexpected view: %+v", view)
	}
	if err = svc.SetAccountBinding(ctx, "alpha", "acc1", spi.ProxyBindingConfig{
		Mode:      spi.ProxyModeProfile,
		ProfileID: view.ID,
	}); err != nil {
		t.Fatalf("SetAccountBinding failed: %v", err)
	}
	spec := svc.ResolveEffectiveForAccount("alpha", "acc1")
	if spec.Mode != spi.ProxyModeCustom || spec.Password != "s3cr3t" || !spec.NeedsLocalBridge() {
		t.Fatalf("unexpected resolved spec: %+v", spec)
	}
	if err = svc.DeleteProfile(ctx, view.ID); err != nil {
		t.Fatalf("DeleteProfile failed: %v", err)
	}
	if len(svc.ListProfiles(ctx)) != 0 {
		t.Fatalf("expected empty profile list after delete")
	}
}

func TestLocalProxyBridgeWithMockHTTPAuthUpstream(t *testing.T) {
	// Target HTTP server
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Errorf("upstream leaked Proxy-Authorization to target")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello-via-http-proxy"))
	}))
	defer target.Close()

	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret99"))
	var authSeen bool
	var mu sync.Mutex

	// Mock upstream HTTP proxy requiring Basic auth (handles both plain HTTP & CONNECT)
	upstreamProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != expectedAuth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		mu.Lock()
		authSeen = true
		mu.Unlock()
		if r.Method == http.MethodConnect {
			hj, ok := w.(http.Hijacker)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			upConn, err := net.DialTimeout("tcp", r.Host, 3*time.Second)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			clientConn, buf, err := hj.Hijack()
			if err != nil {
				_ = upConn.Close()
				return
			}
			_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			pipeBidirectional(clientConn, buf.Reader, upConn)
			_ = clientConn.Close()
			_ = upConn.Close()
			return
		}
		// Plain HTTP forward
		reqOut, _ := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), r.Body)
		resp, err := http.DefaultTransport.RoundTrip(reqOut)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer upstreamProxy.Close()

	u, _ := url.Parse(upstreamProxy.URL)
	port, _ := strconv.Atoi(u.Port())

	bm := NewBridgeManager()
	defer bm.StopAll()
	bridgeURL, err := bm.EnsureBridge("inst-http", spi.ResolvedProxySpec{
		Mode:     spi.ProxyModeCustom,
		Scheme:   "http",
		Host:     u.Hostname(),
		Port:     port,
		Username: "alice",
		Password: "secret99",
	})
	if err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}
	if bm.ActiveAddr("inst-http") != bridgeURL {
		t.Fatalf("ActiveAddr mismatch: got %q want %q", bm.ActiveAddr("inst-http"), bridgeURL)
	}

	// Send plain HTTP request via unauthenticated local bridge (credentials injected by bridge)
	parsedBridge, _ := url.Parse(bridgeURL)
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(parsedBridge)},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(target.URL + "/ping")
	if err != nil {
		t.Fatalf("GET via local bridge failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "hello-via-http-proxy" {
		t.Fatalf("unexpected proxied response: status=%d body=%q", resp.StatusCode, string(body))
	}
	mu.Lock()
	saw := authSeen
	mu.Unlock()
	if !saw {
		t.Fatalf("expected bridge to inject Proxy-Authorization to upstream proxy")
	}

	// Also verify HTTP CONNECT tunneling through local bridge -> upstream HTTP proxy -> target
	rawConn, err := net.DialTimeout("tcp", parsedBridge.Host, 3*time.Second)
	if err != nil {
		t.Fatalf("dial bridge: %v", err)
	}
	defer rawConn.Close()
	targetURL, _ := url.Parse(target.URL)
	_, _ = io.WriteString(rawConn, "CONNECT "+targetURL.Host+" HTTP/1.1\r\nHost: "+targetURL.Host+"\r\n\r\n")
	br := bufio.NewReader(rawConn)
	connectResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil || connectResp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT via bridge failed: resp=%v err=%v", connectResp, err)
	}
	_, _ = io.WriteString(rawConn, "GET /tunnel HTTP/1.1\r\nHost: "+targetURL.Host+"\r\nConnection: close\r\n\r\n")
	tunResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("tunneled HTTP read failed: %v", err)
	}
	tunBody, _ := io.ReadAll(tunResp.Body)
	_ = tunResp.Body.Close()
	if string(tunBody) != "hello-via-http-proxy" {
		t.Fatalf("unexpected tunneled body: %q", string(tunBody))
	}

	bm.Stop("inst-http")
	if bm.ActiveAddr("inst-http") != "" {
		t.Fatalf("expected empty ActiveAddr after Stop")
	}
}

// startMockSOCKS5 launches a minimal real RFC 1928 + RFC 1929 SOCKS5 server on 127.0.0.1:0.
func startMockSOCKS5(t *testing.T, wantUser, wantPass string) (string, int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock socks5: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				defer conn.Close()
				var head [2]byte
				if _, err := io.ReadFull(conn, head[:]); err != nil || head[0] != 0x05 {
					return
				}
				methods := make([]byte, head[1])
				if _, err := io.ReadFull(conn, methods); err != nil {
					return
				}
				if wantUser != "" || wantPass != "" {
					_, _ = conn.Write([]byte{0x05, 0x02})
					var ah [2]byte
					if _, err := io.ReadFull(conn, ah[:]); err != nil {
						return
					}
					u := make([]byte, ah[1])
					_, _ = io.ReadFull(conn, u)
					var pl [1]byte
					_, _ = io.ReadFull(conn, pl[:])
					p := make([]byte, pl[0])
					_, _ = io.ReadFull(conn, p)
					if string(u) != wantUser || string(p) != wantPass {
						_, _ = conn.Write([]byte{0x01, 0x01})
						return
					}
					_, _ = conn.Write([]byte{0x01, 0x00})
				} else {
					_, _ = conn.Write([]byte{0x05, 0x00})
				}
				var req [4]byte
				if _, err := io.ReadFull(conn, req[:]); err != nil || req[1] != 0x01 {
					return
				}
				var host string
				switch req[3] {
				case 0x01:
					var ip [4]byte
					_, _ = io.ReadFull(conn, ip[:])
					host = net.IP(ip[:]).String()
				case 0x03:
					var l [1]byte
					_, _ = io.ReadFull(conn, l[:])
					dom := make([]byte, l[0])
					_, _ = io.ReadFull(conn, dom)
					host = string(dom)
				default:
					return
				}
				var pb [2]byte
				_, _ = io.ReadFull(conn, pb[:])
				port := int(binary.BigEndian.Uint16(pb[:]))
				dst, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 3*time.Second)
				if err != nil {
					_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
					return
				}
				defer dst.Close()
				_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
				pipeBidirectional(conn, bufio.NewReader(conn), dst)
			}(c)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port, func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func TestLocalProxyBridgeWithMockSOCKS5AuthAndFailure(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello-via-socks5"))
	}))
	defer target.Close()

	sHost, sPort, stopS5 := startMockSOCKS5(t, "suser", "spass")
	defer stopS5()

	// Good credentials via SOCKS5 bridge
	br, err := StartLocalProxyBridge(spi.ResolvedProxySpec{
		Mode: spi.ProxyModeCustom, Scheme: "socks5h",
		Host: sHost, Port: sPort, Username: "suser", Password: "spass",
	})
	if err != nil {
		t.Fatalf("StartLocalProxyBridge socks5: %v", err)
	}
	defer br.Close()

	bridgeURL, _ := url.Parse(br.ProxyURL())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(bridgeURL)}, Timeout: 5 * time.Second}
	resp, err := client.Get(target.URL)
	if err != nil {
		t.Fatalf("GET via SOCKS5 bridge failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "hello-via-socks5" {
		t.Fatalf("unexpected SOCKS5 response: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Bad credentials must return 502 Bad Gateway from bridge
	badBr, err := StartLocalProxyBridge(spi.ResolvedProxySpec{
		Mode: spi.ProxyModeCustom, Scheme: "socks5h",
		Host: sHost, Port: sPort, Username: "suser", Password: "WRONG",
	})
	if err != nil {
		t.Fatalf("StartLocalProxyBridge bad: %v", err)
	}
	defer badBr.Close()
	badURL, _ := url.Parse(badBr.ProxyURL())
	badClient := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(badURL)}, Timeout: 5 * time.Second}
	resp2, err := badClient.Get(target.URL)
	if err != nil {
		t.Fatalf("expected HTTP 502 response, got transport error: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 on SOCKS5 auth failure, got %d", resp2.StatusCode)
	}
}

func TestRoundTripperFailClosedBuildLaunchArtifactsAndProbe(t *testing.T) {
	pool := NewTransportPool()
	defer pool.CloseAll()
	fallbackCalled := 0
	rt := &AccountProxyRoundTripper{
		Pool: pool,
		Fallback: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			fallbackCalled++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("fallback"))}, nil
		}),
	}

	// Fail-Closed blocks request when profile is broken
	failCtx := context.WithValue(context.Background(), accountProxyCtxKey{}, spi.ResolvedProxySpec{
		Mode: spi.ProxyModeProfile, FailClosed: true,
	})
	req, _ := http.NewRequestWithContext(failCtx, http.MethodGet, "https://api.example.com/v1", nil)
	if _, err := rt.RoundTrip(req); err == nil || !strings.Contains(err.Error(), "Fail-Closed") {
		t.Fatalf("expected Fail-Closed block error, got %v", err)
	}

	// Loopback host bypasses proxy transport when AllowLoopback is false
	directCtx := context.WithValue(context.Background(), accountProxyCtxKey{}, spi.ResolvedProxySpec{
		Mode: spi.ProxyModeDirect,
	})
	loopReq, _ := http.NewRequestWithContext(directCtx, http.MethodGet, "http://127.0.0.1:12345/local", nil)
	if _, err := rt.RoundTrip(loopReq); err != nil || fallbackCalled != 1 {
		t.Fatalf("expected loopback bypass to fallback, err=%v called=%d", err, fallbackCalled)
	}

	// BuildLaunchArtifacts: direct vs custom (WebRTC + StrictDNS)
	flags, extraEnv, rmEnv := BuildLaunchArtifacts(spi.ResolvedProxySpec{Mode: spi.ProxyModeDirect}, "")
	if len(flags) != 1 || flags[0] != "--no-proxy-server" || len(extraEnv) != 0 || len(rmEnv) != 8 {
		t.Fatalf("unexpected direct launch artifacts: flags=%v extra=%v rm=%v", flags, extraEnv, rmEnv)
	}
	flags, extraEnv, rmEnv = BuildLaunchArtifacts(spi.ResolvedProxySpec{
		Mode: spi.ProxyModeCustom, Scheme: "http", Host: "10.0.0.1", Port: 8080,
		BypassList: "localhost,.corp", WebRTCLeakGuard: true, StrictDNSGuard: true,
	}, "http://127.0.0.1:45678")
	joinedFlags := strings.Join(flags, " ")
	if !strings.Contains(joinedFlags, "--proxy-server=http://127.0.0.1:45678") ||
		!strings.Contains(joinedFlags, "<-loopback>;localhost;.corp") ||
		!strings.Contains(joinedFlags, "--force-webrtc-ip-handling-policy=disable_non_proxied_udp") ||
		!strings.Contains(joinedFlags, "--host-resolver-rules=") ||
		len(extraEnv) != 8 || len(rmEnv) != 8 {
		t.Fatalf("unexpected custom launch artifacts: flags=%v extra=%v", flags, extraEnv)
	}

	// ProbeResolved & ProbeProfile against httptest geoip endpoint
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"203.0.113.7","country_code":"JP","country":"Japan","city":"Tokyo","connection":{"isp":"IIJ"}}`))
	}))
	defer geoSrv.Close()

	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()
	svc := NewService(repo, &hostenv.Env{Isolated: true, Client: geoSrv.Client()}, nil, nil)
	svc.ProbeURL = geoSrv.URL

	resMatch := svc.ProbeResolved(context.Background(), spi.ResolvedProxySpec{Mode: spi.ProxyModeDirect, ExpectedCountry: "jp"})
	if !resMatch.Reachable || resMatch.ExitIP != "203.0.113.7" || !resMatch.CountryMatched || resMatch.ISP != "IIJ" {
		t.Fatalf("expected matching JP probe, got %+v", resMatch)
	}
	resMismatch := svc.ProbeResolved(context.Background(), spi.ResolvedProxySpec{Mode: spi.ProxyModeDirect, ExpectedCountry: "US"})
	if !resMismatch.Reachable || resMismatch.CountryMatched {
		t.Fatalf("expected CountryMatched=false for US vs JP, got %+v", resMismatch)
	}
	resMissing := svc.ProbeResolved(context.Background(), spi.ResolvedProxySpec{Mode: spi.ProxyModeProfile})
	if resMissing.Reachable || resMissing.Error == "" {
		t.Fatalf("expected unreachable error for missing profile, got %+v", resMissing)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDeleteProfileFailClosedAndPlatformDefaultCleared(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()
	svc := NewService(repo, &hostenv.Env{Isolated: true}, nil, nil)

	prof, err := svc.UpsertProfile(ctx, spi.ProxyProfileInput{
		Name: "DelTarget", Scheme: "http", Host: "10.0.0.2", Port: 8080,
	})
	if err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	if err = svc.SetPlatformDefault(ctx, "platx", spi.ProxyBindingConfig{
		Mode: spi.ProxyModeProfile, ProfileID: prof.ID,
	}); err != nil {
		t.Fatalf("SetPlatformDefault: %v", err)
	}
	if err = svc.SetPlatformDefault(ctx, "platfc", spi.ProxyBindingConfig{
		Mode: spi.ProxyModeProfile, ProfileID: prof.ID, FailClosed: true,
	}); err != nil {
		t.Fatalf("SetPlatformDefault platfc: %v", err)
	}
	if err = svc.SetAccountBinding(ctx, "platfc", "acc_fc", spi.ProxyBindingConfig{
		Mode: spi.ProxyModeProfile, ProfileID: prof.ID, FailClosed: true,
	}); err != nil {
		t.Fatalf("SetAccountBinding acc_fc: %v", err)
	}
	instFC := spi.ManagedInstance{
		ID: "inst_fc", Platform: "platx", Name: "FC",
		Proxy: spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: prof.ID, FailClosed: true},
	}
	instOpen := spi.ManagedInstance{
		ID: "inst_open", Platform: "platx", Name: "Open",
		Proxy: spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: prof.ID, FailClosed: false},
	}
	if err = repo.SaveInstance(ctx, instFC); err != nil {
		t.Fatal(err)
	}
	if err = repo.SaveInstance(ctx, instOpen); err != nil {
		t.Fatal(err)
	}

	if err = svc.DeleteProfile(ctx, prof.ID); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	if _, ok := repo.GetProxyBinding(ctx, "platform:platx"); ok {
		t.Fatal("expected platform default proxy binding cleared after profile deletion")
	}
	if platFC, ok := repo.GetProxyBinding(ctx, "platform:platfc"); !ok || platFC.Mode != spi.ProxyModeProfile || !platFC.FailClosed || platFC.ProfileID != "" {
		t.Fatalf("Fail-Closed platform default must retain profile mode, got ok=%v cfg=%+v", ok, platFC)
	}
	if accFC, ok := repo.GetProxyBinding(ctx, "account:platfc:acc_fc"); !ok || accFC.Mode != spi.ProxyModeProfile || !accFC.FailClosed || accFC.ProfileID != "" {
		t.Fatalf("Fail-Closed account binding must retain profile mode, got ok=%v cfg=%+v", ok, accFC)
	}

	afterFC, ok, _ := repo.GetInstance(ctx, "inst_fc")
	if !ok || afterFC.Proxy.Mode != spi.ProxyModeProfile || !afterFC.Proxy.FailClosed {
		t.Fatalf("Fail-Closed instance must retain profile mode, got ok=%v proxy=%+v", ok, afterFC.Proxy)
	}
	effFC := svc.ResolveEffectiveForInstance(ctx, afterFC)
	if effFC.Mode != spi.ProxyModeProfile || !effFC.FailClosed || effFC.Host != "" || effFC.Label == "" {
		t.Fatalf("expected missing profile Fail-Closed spec with readable label, got %+v", effFC)
	}
	if effFC.Label == i18n.T("ai.proxy.inheritSystem") {
		t.Fatalf("Fail-Closed instance must never fall back to inheritSystem label, got %q", effFC.Label)
	}
	probeFC := svc.ProbeResolved(ctx, effFC)
	if probeFC.Reachable || probeFC.Error == "" {
		t.Fatalf("expected unreachable probe with readable error, got %+v", probeFC)
	}
	fallbackCalled := 0
	rt := &AccountProxyRoundTripper{
		Pool: NewTransportPool(),
		Fallback: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			fallbackCalled++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("leak"))}, nil
		}),
	}
	req, _ := http.NewRequestWithContext(context.WithValue(ctx, accountProxyCtxKey{}, effFC), http.MethodGet, "https://api.example.com", nil)
	if _, rtErr := rt.RoundTrip(req); rtErr == nil || fallbackCalled != 0 {
		t.Fatalf("Fail-Closed deleted profile must block direct fallback: err=%v fallbackCalled=%d", rtErr, fallbackCalled)
	}

	afterOpen, ok, _ := repo.GetInstance(ctx, "inst_open")
	if !ok || afterOpen.Proxy.Mode != spi.ProxyModeAccount || afterOpen.Proxy.ProfileID != "" {
		t.Fatalf("non-Fail-Closed instance should revert to account mode, got ok=%v proxy=%+v", ok, afterOpen.Proxy)
	}

	// 账号级与平台默认级 Fail-Closed 绑定在档案删除后同样拒绝直连
	for _, accID := range []string{"acc_fc", "other_acc"} {
		eff := svc.ResolveEffectiveForAccount("platfc", accID)
		if eff.Mode != spi.ProxyModeProfile || !eff.FailClosed || eff.Host != "" || eff.Label != i18n.T("ai.proxy.missingProfileLabel") {
			t.Fatalf("expected deleted Fail-Closed spec for %s, got %+v", accID, eff)
		}
		probe := svc.ProbeResolved(ctx, eff)
		if probe.Reachable || probe.Error == "" {
			t.Fatalf("expected unreachable probe for %s, got %+v", accID, probe)
		}
		reqAcc, _ := http.NewRequestWithContext(context.WithValue(ctx, accountProxyCtxKey{}, eff), http.MethodGet, "https://api.example.com", nil)
		if _, rtErr := rt.RoundTrip(reqAcc); rtErr == nil || fallbackCalled != 0 {
			t.Fatalf("Fail-Closed deleted profile must block direct fallback for %s: err=%v fallbackCalled=%d", accID, rtErr, fallbackCalled)
		}
	}
}
