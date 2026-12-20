package webdav

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	netutil "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
)

const (
	maxWebdavRedirects   = 3
	maxWebdavResponseLen = 64 * 1024 * 1024
	propfindExistsBody   = `<?xml version="1.0" encoding="utf-8" ?><D:propfind xmlns:D="DAV:"><D:prop><D:resourcetype/></D:prop></D:propfind>`
	propfindListBody     = `<?xml version="1.0" encoding="utf-8" ?><D:propfind xmlns:D="DAV:"><D:prop><D:resourcetype/><D:getcontentlength/><D:getlastmodified/><D:getetag/></D:prop></D:propfind>`
)

type httpRequestSpec struct {
	URL       string
	Method    string
	Headers   map[string]string
	Body      []byte
	Timeout   time.Duration
	MaxBytes  int64
}

type httpResponseData struct {
	OK        bool
	Status    int
	Headers   http.Header
	BodyBytes []byte
}

type transportClient struct {
	httpClient *http.Client
}

func newTransportClient(tlsCfg *tls.Config) *transportClient {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy:                 netutil.ResolveProxy,
		DialContext:           dialer.DialContext,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSClientConfig:       tlsCfg,
	}

	return &transportClient{
		httpClient: &http.Client{
			Transport: tr,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func encodeRemoteDirPath(remoteDir string) string {
	if remoteDir == "" {
		return ""
	}
	parts := strings.Split(remoteDir, "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		escaped = append(escaped, url.PathEscape(seg))
	}
	return strings.Join(escaped, "/")
}

func resolveTargetURLs(rawURL, rawRemoteDir string) (baseURL, remoteDir, targetDirURL string, err error) {
	baseURL, err = NormalizeBaseURL(rawURL)
	if err != nil {
		return "", "", "", err
	}
	remoteDir, err = NormalizeRemoteDir(rawRemoteDir)
	if err != nil {
		return "", "", "", err
	}
	if remoteDir == "" {
		return baseURL, "", baseURL, nil
	}
	return baseURL, remoteDir, baseURL + "/" + encodeRemoteDirPath(remoteDir), nil
}

func buildBasicAuthHeader(username, password string) string {
	token := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	return "Basic " + token
}

func buildHTTPError(resp httpResponseData) *WebdavRequestError {
	bodyText := string(resp.BodyBytes)
	if len(bodyText) > 2048 {
		bodyText = bodyText[:2048]
	}
	base := &WebdavRequestError{
		Message:      fmt.Sprintf("HTTP %d", resp.Status),
		Status:       resp.Status,
		ResponseBody: bodyText,
	}
	return &WebdavRequestError{
		Message:      FormatWebdavError(base),
		Status:       resp.Status,
		ResponseBody: bodyText,
	}
}

func isRedirectStatus(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	default:
		return false
	}
}

func resolveSameOriginRedirect(currentURL, location string) (string, error) {
	prevU, err := url.Parse(currentURL)
	if err != nil {
		return "", &WebdavRequestError{Message: i18n.T("webdav.invalidRequestURL")}
	}
	locU, err := url.Parse(location)
	if err != nil {
		return "", &WebdavRequestError{Message: i18n.T("webdav.invalidRedirectURL")}
	}
	nextU := prevU.ResolveReference(locU)
	if !strings.EqualFold(nextU.Scheme, prevU.Scheme) || !strings.EqualFold(nextU.Host, prevU.Host) {
		return "", &WebdavRequestError{Message: i18n.T("webdav.crossOriginRedirect")}
	}
	return nextU.String(), nil
}

func (c *transportClient) send(ctx context.Context, username, password string, spec httpRequestSpec) (httpResponseData, error) {
	curURL := spec.URL
	method := strings.ToUpper(spec.Method)
	body := spec.Body
	headers := make(map[string]string, len(spec.Headers)+2)
	for k, v := range spec.Headers {
		headers[k] = v
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxBytes := spec.MaxBytes
	if maxBytes <= 0 {
		maxBytes = maxWebdavResponseLen
	}

	for hop := 0; hop <= maxWebdavRedirects; hop++ {
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		var bodyReader io.Reader
		if len(body) > 0 && method != http.MethodGet && method != http.MethodHead {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, curURL, bodyReader)
		if err != nil {
			cancel()
			return httpResponseData{}, err
		}
		req.Header.Set("User-Agent", "MoteHalo-Desktop-WebDAV/1.0")
		if username != "" || password != "" {
			req.Header.Set("Authorization", buildBasicAuthHeader(username, password))
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			cancel()
			return httpResponseData{}, &WebdavRequestError{Message: FormatWebdavError(doErr)}
		}

		limited := io.LimitReader(resp.Body, maxBytes+1)
		rawBody, readErr := io.ReadAll(limited)
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			return httpResponseData{}, &WebdavRequestError{Message: FormatWebdavError(readErr)}
		}
		if int64(len(rawBody)) > maxBytes {
			return httpResponseData{}, &WebdavRequestError{Message: i18n.T("webdav.responseTooLarge")}
		}

		out := httpResponseData{
			OK:        resp.StatusCode >= 200 && resp.StatusCode < 300,
			Status:    resp.StatusCode,
			Headers:   resp.Header,
			BodyBytes: rawBody,
		}
		loc := resp.Header.Get("Location")
		if !isRedirectStatus(resp.StatusCode) || loc == "" {
			return out, nil
		}
		if hop >= maxWebdavRedirects {
			return httpResponseData{}, &WebdavRequestError{
				Message: i18n.T("webdav.tooManyRedirectsMax", maxWebdavRedirects),
			}
		}
		nextURL, redirErr := resolveSameOriginRedirect(curURL, loc)
		if redirErr != nil {
			return httpResponseData{}, redirErr
		}
		if resp.StatusCode == 303 || ((resp.StatusCode == 301 || resp.StatusCode == 302) && method != http.MethodGet && method != http.MethodHead) {
			method = http.MethodGet
			body = nil
			delete(headers, "Content-Type")
			delete(headers, "Content-Length")
		}
		curURL = nextURL
	}

	return httpResponseData{}, &WebdavRequestError{Message: i18n.T("webdav.tooManyRedirects")}
}
