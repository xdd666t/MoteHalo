package freebies

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"motehalo/backend/internal/core/i18n"
)

func (rt *Runtime) buildHTTPClientForProxy(ctx context.Context, proxyID string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 || timeout > 60*time.Second {
		timeout = 20 * time.Second
	}
	baseTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
	}

	pid := strings.TrimSpace(proxyID)
	if pid == "" || pid == "system" {
		baseTransport.Proxy = http.ProxyFromEnvironment
		return &http.Client{Timeout: timeout, Transport: baseTransport}, nil
	}
	if pid == "direct" {
		baseTransport.Proxy = nil
		return &http.Client{Timeout: timeout, Transport: baseTransport}, nil
	}

	rec, ok, err := rt.repo.getProxy(ctx, pid)
	if err != nil {
		return nil, err
	}
	if !ok || !rec.Enabled {
		baseTransport.Proxy = http.ProxyFromEnvironment
		return &http.Client{Timeout: timeout, Transport: baseTransport}, nil
	}

	var password string
	if rec.HasPassword && strings.TrimSpace(rec.AuthSealed) != "" {
		password, err = openString(rt.vault, rec.AuthSealed)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("freebies.decryptProxyCredFailed"), err)
		}
	}

	addr := net.JoinHostPort(strings.TrimSpace(rec.Host), strconv.Itoa(rec.Port))
	switch strings.ToLower(rec.Scheme) {
	case "http", "https":
		u := &url.URL{Scheme: strings.ToLower(rec.Scheme), Host: addr}
		if strings.TrimSpace(rec.Username) != "" {
			u.User = url.UserPassword(rec.Username, password)
		}
		baseTransport.Proxy = http.ProxyURL(u)
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if strings.TrimSpace(rec.Username) != "" || password != "" {
			auth = &proxy.Auth{User: rec.Username, Password: password}
		}
		dialer, dErr := proxy.SOCKS5("tcp", addr, auth, &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second})
		if dErr != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("freebies.initSOCKS5Failed"), dErr)
		}
		baseTransport.Proxy = nil
		if cd, okC := dialer.(proxy.ContextDialer); okC {
			baseTransport.DialContext = cd.DialContext
		} else {
			baseTransport.DialContext = func(_ context.Context, network, target string) (net.Conn, error) {
				return dialer.Dial(network, target)
			}
		}
	default:
		return nil, fmt.Errorf("%s", i18n.T("freebies.unsupportedProxyProto", rec.Scheme))
	}
	return &http.Client{Timeout: timeout, Transport: baseTransport}, nil
}

func (rt *Runtime) UpsertProxy(ctx context.Context, in ProxyUpsertInput) (ProxyView, error) {
	if strings.TrimSpace(in.Name) == "" {
		return ProxyView{}, fmt.Errorf("%s", i18n.T("freebies.emptyProxyName"))
	}
	if strings.TrimSpace(in.Host) == "" || in.Port <= 0 || in.Port > 65535 {
		return ProxyView{}, fmt.Errorf("%s", i18n.T("freebies.invalidProxyHostPort"))
	}
	rec := ProxyRecord{
		ID:       strings.TrimSpace(in.ID),
		Name:     strings.TrimSpace(in.Name),
		Scheme:   strings.ToLower(strings.TrimSpace(in.Scheme)),
		Host:     strings.TrimSpace(in.Host),
		Port:     in.Port,
		Username: strings.TrimSpace(in.Username),
		Enabled:  in.Enabled,
	}
	if rec.ID != "" {
		if old, ok, err := rt.repo.getProxy(ctx, rec.ID); err == nil && ok {
			rec.CreatedAt = old.CreatedAt
			rec.AuthSealed = old.AuthSealed
			rec.HasPassword = old.HasPassword
			rec.LastLatencyMs = old.LastLatencyMs
			rec.LastTestAt = old.LastTestAt
			rec.LastError = old.LastError
		}
	}
	if in.ClearPassword {
		rec.AuthSealed = ""
		rec.HasPassword = false
	} else if in.Password != "" {
		sealed, err := sealString(rt.vault, in.Password)
		if err != nil {
			return ProxyView{}, err
		}
		rec.AuthSealed = sealed
		rec.HasPassword = true
	}

	saved, err := rt.repo.saveProxy(ctx, rec)
	if err != nil {
		return ProxyView{}, err
	}
	rt.notifyUpdated()
	return toProxyView(saved), nil
}

func (rt *Runtime) DeleteProxy(ctx context.Context, id string) error {
	if err := rt.repo.deleteProxy(ctx, strings.TrimSpace(id)); err != nil {
		return err
	}
	rt.notifyUpdated()
	return nil
}

func (rt *Runtime) TestProxy(ctx context.Context, id string, probeURL string) (ProxyView, error) {
	rec, ok, err := rt.repo.getProxy(ctx, strings.TrimSpace(id))
	if err != nil {
		return ProxyView{}, err
	}
	if !ok {
		return ProxyView{}, fmt.Errorf("%s", i18n.T("freebies.proxyNotFound"))
	}
	target := strings.TrimSpace(probeURL)
	if target == "" {
		target = "https://www.gstatic.com/generate_204"
	}
	client, err := rt.buildHTTPClientForProxy(ctx, rec.ID, 12*time.Second)
	if err != nil {
		rec.LastTestAt = time.Now().UnixMilli()
		rec.LastError = err.Error()
		rec.LastLatencyMs = 0
		saved, _ := rt.repo.saveProxy(ctx, rec)
		rt.notifyUpdated()
		return toProxyView(saved), err
	}
	start := time.Now()
	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return toProxyView(rec), err
	}
	req.Header.Set("User-Agent", "MoteHalo-FreebiesProxyProbe/1.0")
	resp, err := client.Do(req)
	rec.LastTestAt = time.Now().UnixMilli()
	if err != nil {
		rec.LastLatencyMs = 0
		rec.LastError = scrubLogMessage(err.Error())
		saved, _ := rt.repo.saveProxy(ctx, rec)
		rt.notifyUpdated()
		return toProxyView(saved), err
	}
	defer resp.Body.Close()
	rec.LastLatencyMs = time.Since(start).Milliseconds()
	if resp.StatusCode >= 400 {
		rec.LastError = fmt.Sprintf("HTTP %d", resp.StatusCode)
	} else {
		rec.LastError = ""
	}
	saved, err := rt.repo.saveProxy(ctx, rec)
	if err != nil {
		return ProxyView{}, err
	}
	rt.notifyUpdated()
	return toProxyView(saved), nil
}

func toProxyView(p ProxyRecord) ProxyView {
	return ProxyView{
		ID:            p.ID,
		Name:          p.Name,
		Scheme:        p.Scheme,
		Host:          p.Host,
		Port:          p.Port,
		Username:      p.Username,
		HasPassword:   p.HasPassword,
		Enabled:       p.Enabled,
		LastLatencyMs: p.LastLatencyMs,
		LastTestAt:    p.LastTestAt,
		LastError:     p.LastError,
		CreatedAt:     p.CreatedAt,
		UpdatedAt:     p.UpdatedAt,
	}
}
