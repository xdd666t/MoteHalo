package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// LocalProxyBridge 在 127.0.0.1:<ephemeral> 提供零明文凭据的 HTTP CONNECT / HTTP 转发桥，
// 透明对接 HTTP/HTTPS（含 Basic 鉴权）与 SOCKS5/SOCKS5H（含 RFC 1929 鉴权与 ATYP=0x03 远端 DNS 解析）。
type LocalProxyBridge struct {
	listener  net.Listener
	upstream  spi.ResolvedProxySpec
	addr      string
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func StartLocalProxyBridge(upstream spi.ResolvedProxySpec) (*LocalProxyBridge, error) {
	if upstream.Mode != spi.ProxyModeCustom || upstream.Host == "" || upstream.Port <= 0 {
		return nil, errors.New(i18n.T("ai.proxy.upstreamIncomplete"))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.proxy.bridgeListenErr", i18n.Vars{"err": err}))
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &LocalProxyBridge{
		listener: ln,
		upstream: upstream,
		addr:     ln.Addr().String(),
		cancel:   cancel,
	}
	b.wg.Add(1)
	go b.acceptLoop(ctx)
	return b, nil
}

func (b *LocalProxyBridge) ProxyURL() string { return "http://" + b.addr }

func (b *LocalProxyBridge) Close() {
	if b == nil {
		return
	}
	b.closeOnce.Do(func() {
		b.cancel()
		_ = b.listener.Close()
		b.wg.Wait()
	})
}

func (b *LocalProxyBridge) acceptLoop(ctx context.Context) {
	defer b.wg.Done()
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		b.wg.Add(1)
		go func(c net.Conn) {
			defer b.wg.Done()
			b.handleClient(ctx, c)
		}(conn)
	}
}

func (b *LocalProxyBridge) handleClient(ctx context.Context, clientConn net.Conn) {
	defer clientConn.Close()
	stopClient := context.AfterFunc(ctx, func() { _ = clientConn.Close() })
	defer stopClient()
	_ = clientConn.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReaderSize(clientConn, 16*1024)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	_ = clientConn.SetReadDeadline(time.Time{})

	if strings.EqualFold(req.Method, http.MethodConnect) {
		targetAddr := req.Host
		if !strings.Contains(targetAddr, ":") {
			targetAddr += ":443"
		}
		upConn, dialErr := b.dialTargetThroughUpstream(ctx, targetAddr)
		if dialErr != nil {
			_, _ = io.WriteString(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		defer upConn.Close()
		stopUp := context.AfterFunc(ctx, func() { _ = upConn.Close() })
		defer stopUp()
		_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		pipeBidirectional(clientConn, br, upConn)
		return
	}
	if !req.URL.IsAbs() {
		_, _ = io.WriteString(clientConn, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	b.forwardPlainHTTP(ctx, clientConn, req)
}

func (b *LocalProxyBridge) forwardPlainHTTP(ctx context.Context, clientConn net.Conn, req *http.Request) {
	req.RequestURI = ""
	req.Close = true
	req.Header.Set("Connection", "close")
	req.Header.Del("Proxy-Connection")
	req.Header.Del("Proxy-Authorization")

	if strings.HasPrefix(b.upstream.Scheme, "socks5") {
		targetHost := req.URL.Host
		if !strings.Contains(targetHost, ":") {
			if strings.EqualFold(req.URL.Scheme, "https") {
				targetHost += ":443"
			} else {
				targetHost += ":80"
			}
		}
		upConn, err := dialViaSOCKS5(ctx, b.upstream, targetHost)
		if err != nil {
			_, _ = io.WriteString(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		defer upConn.Close()
		stopUp := context.AfterFunc(ctx, func() { _ = upConn.Close() })
		defer stopUp()
		if err = req.Write(upConn); err != nil {
			return
		}
		_, _ = io.Copy(clientConn, upConn)
		return
	}

	upConn, err := dialUpstreamProxyConn(ctx, b.upstream)
	if err != nil {
		_, _ = io.WriteString(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer upConn.Close()
	stopUp := context.AfterFunc(ctx, func() { _ = upConn.Close() })
	defer stopUp()
	if b.upstream.HasAuth() {
		cred := base64.StdEncoding.EncodeToString([]byte(b.upstream.Username + ":" + b.upstream.Password))
		req.Header.Set("Proxy-Authorization", "Basic "+cred)
	}
	if err = req.WriteProxy(upConn); err != nil {
		return
	}
	_, _ = io.Copy(clientConn, upConn)
}

func (b *LocalProxyBridge) dialTargetThroughUpstream(ctx context.Context, targetAddr string) (net.Conn, error) {
	if strings.HasPrefix(b.upstream.Scheme, "socks5") {
		return dialViaSOCKS5(ctx, b.upstream, targetAddr)
	}
	return dialViaHTTPConnect(ctx, b.upstream, targetAddr)
}

func dialUpstreamProxyConn(ctx context.Context, upstream spi.ResolvedProxySpec) (net.Conn, error) {
	addr := net.JoinHostPort(upstream.Host, strconv.Itoa(upstream.Port))
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if upstream.Scheme == "https" {
		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName:         upstream.Host,
			MinVersion:         tls.VersionTLS12,
			ClientSessionCache: nil,
		})
		if err = tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		return tlsConn, nil
	}
	return rawConn, nil
}

func dialViaHTTPConnect(ctx context.Context, upstream spi.ResolvedProxySpec, targetAddr string) (net.Conn, error) {
	conn, err := dialUpstreamProxyConn(ctx, upstream)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	var sb strings.Builder
	sb.WriteString("CONNECT ")
	sb.WriteString(targetAddr)
	sb.WriteString(" HTTP/1.1\r\nHost: ")
	sb.WriteString(targetAddr)
	sb.WriteString("\r\nProxy-Connection: Keep-Alive\r\n")
	if upstream.HasAuth() {
		cred := base64.StdEncoding.EncodeToString([]byte(upstream.Username + ":" + upstream.Password))
		sb.WriteString("Proxy-Authorization: Basic ")
		sb.WriteString(cred)
		sb.WriteString("\r\n")
	}
	sb.WriteString("\r\n")
	if _, err = io.WriteString(conn, sb.String()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("%s", i18n.T("ai.proxy.httpConnectErr", i18n.Vars{"status": resp.Status}))
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func dialViaSOCKS5(ctx context.Context, upstream spi.ResolvedProxySpec, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.proxy.invalidTargetAddr", i18n.Vars{"addr": targetAddr, "err": err}))
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("%s", i18n.T("ai.proxy.invalidTargetPort", i18n.Vars{"port": portStr}))
	}
	proxyAddr := net.JoinHostPort(upstream.Host, strconv.Itoa(upstream.Port))
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.proxy.socks5DialErr", i18n.Vars{"err": err}))
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	if err := socks5Handshake(conn, upstream); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := socks5ConnectTarget(conn, host, portNum); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func socks5Handshake(conn net.Conn, upstream spi.ResolvedProxySpec) error {
	methods := []byte{0x05, 0x01, 0x00}
	if upstream.HasAuth() {
		methods = []byte{0x05, 0x02, 0x00, 0x02}
	}
	if _, err := conn.Write(methods); err != nil {
		return err
	}
	var methodResp [2]byte
	if _, err := io.ReadFull(conn, methodResp[:]); err != nil {
		return err
	}
	if methodResp[0] != 0x05 {
		return errors.New(i18n.T("ai.proxy.socks5VersionErr"))
	}
	switch methodResp[1] {
	case 0x00:
		return nil
	case 0x02:
		if len(upstream.Username) > 255 || len(upstream.Password) > 255 {
			return errors.New(i18n.T("ai.proxy.socks5CredLenErr"))
		}
		authBuf := make([]byte, 0, 3+len(upstream.Username)+len(upstream.Password))
		authBuf = append(authBuf, 0x01, byte(len(upstream.Username)))
		authBuf = append(authBuf, upstream.Username...)
		authBuf = append(authBuf, byte(len(upstream.Password)))
		authBuf = append(authBuf, upstream.Password...)
		if _, err := conn.Write(authBuf); err != nil {
			return err
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return err
		}
		if authResp[1] != 0x00 {
			return errors.New(i18n.T("ai.proxy.socks5AuthErr"))
		}
		return nil
	default:
		return fmt.Errorf("%s", i18n.T("ai.proxy.socks5AuthMethodErr", i18n.Vars{"method": fmt.Sprintf("%02x", methodResp[1])}))
	}
}

func socks5ConnectTarget(conn net.Conn, host string, portNum int) error {
	reqBuf := make([]byte, 0, 16+len(host))
	reqBuf = append(reqBuf, 0x05, 0x01, 0x00)
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			reqBuf = append(reqBuf, 0x01)
			reqBuf = append(reqBuf, ip4...)
		} else {
			reqBuf = append(reqBuf, 0x04)
			reqBuf = append(reqBuf, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return errors.New(i18n.T("ai.proxy.socks5DomainLenErr"))
		}
		reqBuf = append(reqBuf, 0x03, byte(len(host)))
		reqBuf = append(reqBuf, host...)
	}
	var portBytes [2]byte
	binary.BigEndian.PutUint16(portBytes[:], uint16(portNum))
	reqBuf = append(reqBuf, portBytes[:]...)
	if _, err := conn.Write(reqBuf); err != nil {
		return err
	}
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return err
	}
	if head[0] != 0x05 || head[1] != 0x00 {
		return fmt.Errorf("%s", i18n.T("ai.proxy.socks5ConnectRejected", i18n.Vars{"rep": fmt.Sprintf("%02x", head[1])}))
	}
	switch head[3] {
	case 0x01:
		var skip [6]byte
		_, err := io.ReadFull(conn, skip[:])
		return err
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return err
		}
		skip := make([]byte, int(l[0])+2)
		_, err := io.ReadFull(conn, skip)
		return err
	case 0x04:
		var skip [18]byte
		_, err := io.ReadFull(conn, skip[:])
		return err
	default:
		return fmt.Errorf("%s", i18n.T("ai.proxy.socks5UnknownAddrType", i18n.Vars{"atyp": fmt.Sprintf("%02x", head[3])}))
	}
}

type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func pipeBidirectional(clientConn net.Conn, clientReader *bufio.Reader, upstreamConn net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstreamConn, clientReader)
		if cw, ok := upstreamConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, upstreamConn)
		if cw, ok := clientConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	wg.Wait()
}

type BridgeManager struct {
	mu      sync.Mutex
	bridges map[string]*LocalProxyBridge
}

func NewBridgeManager() *BridgeManager {
	return &BridgeManager{bridges: make(map[string]*LocalProxyBridge)}
}

func (m *BridgeManager) EnsureBridge(instanceID string, upstream spi.ResolvedProxySpec) (string, error) {
	m.Stop(instanceID)
	br, err := StartLocalProxyBridge(upstream)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.bridges[instanceID] = br
	m.mu.Unlock()
	return br.ProxyURL(), nil
}

func (m *BridgeManager) ActiveAddr(instanceID string) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if br, ok := m.bridges[instanceID]; ok {
		return br.ProxyURL()
	}
	return ""
}

func (m *BridgeManager) Stop(instanceID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	br := m.bridges[instanceID]
	delete(m.bridges, instanceID)
	m.mu.Unlock()
	if br != nil {
		br.Close()
	}
}

func (m *BridgeManager) StopAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	all := make([]*LocalProxyBridge, 0, len(m.bridges))
	for k, br := range m.bridges {
		all = append(all, br)
		delete(m.bridges, k)
	}
	m.mu.Unlock()
	for _, br := range all {
		br.Close()
	}
}
