package desktopipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

// EndpointInfo 描述本机运行中 MoteHalo 后台 IPC 服务的回环连接信息。
type EndpointInfo struct {
	BaseURL      string
	Token        string
	PID          int
	StartedAt    int64
	DataDir      string
	EndpointPath string
}

// HealthStatus 表示 /api/health 返回的本机守护态。
type HealthStatus struct {
	OK  bool `json:"ok"`
	PID int  `json:"pid"`
}

func isLoopbackBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// DiscoverLocalEndpoint 从数据目录读取 motehalo-ipc.endpoint.json，并严格校验仅允许回环地址。
func DiscoverLocalEndpoint(dataDir string) (EndpointInfo, error) {
	resolvedDir := strings.TrimSpace(dataDir)
	if resolvedDir == "" {
		paths, err := foundation.ResolveAppPaths("")
		if err != nil {
			return EndpointInfo{}, fmt.Errorf(i18n.T("desktopipc.client.resolveDataDirFailed"), err)
		}
		resolvedDir = paths.DataDir
	} else {
		absDir, err := filepath.Abs(resolvedDir)
		if err == nil {
			resolvedDir = absDir
		}
	}

	epPath := filepath.Join(resolvedDir, endpointFileName)
	meta, ok := readEndpointMeta(resolvedDir)
	if !ok {
		return EndpointInfo{
			DataDir:      resolvedDir,
			EndpointPath: epPath,
		}, fmt.Errorf(i18n.T("desktopipc.client.daemonNotRunning"), epPath)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(meta.BaseURL), "/")
	if !isLoopbackBaseURL(baseURL) {
		return EndpointInfo{
			DataDir:      resolvedDir,
			EndpointPath: epPath,
		}, fmt.Errorf(i18n.T("desktopipc.client.nonLoopbackRefused"), baseURL)
	}
	return EndpointInfo{
		BaseURL:      baseURL,
		Token:        strings.TrimSpace(meta.Token),
		PID:          meta.PID,
		StartedAt:    meta.StartedAt,
		DataDir:      resolvedDir,
		EndpointPath: epPath,
	}, nil
}

// Client 封装面向本机 MoteHalo 后台的带会话令牌 JSON-RPC HTTP 客户端。
type Client struct {
	endpoint   EndpointInfo
	httpClient *http.Client
	seq        atomic.Uint64
}

func NewClient(ep EndpointInfo) *Client {
	return &Client{
		endpoint: ep,
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}
}

func DiscoverClient(dataDir string) (*Client, error) {
	ep, err := DiscoverLocalEndpoint(dataDir)
	if err != nil {
		return nil, err
	}
	return NewClient(ep), nil
}

func (c *Client) Endpoint() EndpointInfo {
	if c == nil {
		return EndpointInfo{}
	}
	return c.endpoint
}

func (c *Client) Health(ctx context.Context) (HealthStatus, error) {
	if c == nil || c.endpoint.BaseURL == "" {
		return HealthStatus{}, errors.New(i18n.T("desktopipc.client.notInitialized"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint.BaseURL+"/api/health", nil)
	if err != nil {
		return HealthStatus{}, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return HealthStatus{}, fmt.Errorf(i18n.T("desktopipc.client.connectFailed"), c.endpoint.BaseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return HealthStatus{}, fmt.Errorf(i18n.T("desktopipc.client.healthHttpError"), resp.StatusCode)
	}
	var status HealthStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&status); err != nil {
		return HealthStatus{}, fmt.Errorf(i18n.T("desktopipc.client.healthDecodeFailed"), err)
	}
	return status, nil
}

type rawRPCResponse struct {
	RequestID string          `json:"requestId,omitempty"`
	OK        bool            `json:"ok"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *rpcErrorBody   `json:"error,omitempty"`
}

func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if c == nil || c.endpoint.BaseURL == "" {
		return errors.New(i18n.T("desktopipc.client.notInitialized"))
	}
	cleanMethod := strings.TrimSpace(method)
	if cleanMethod == "" {
		return errors.New(i18n.T("desktopipc.client.emptyMethod"))
	}
	var rawParams json.RawMessage
	if params == nil {
		rawParams = json.RawMessage("{}")
	} else {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf(i18n.T("desktopipc.client.marshalParamsFailed"), err)
		}
		rawParams = b
	}
	reqID := fmt.Sprintf("cli-%d", c.seq.Add(1))
	body, err := json.Marshal(rpcRequest{
		RequestID: reqID,
		Method:    cleanMethod,
		Params:    rawParams,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint.BaseURL+"/api/rpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.endpoint.Token != "" {
		req.Header.Set("X-MoteHalo-Token", c.endpoint.Token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf(i18n.T("desktopipc.client.callFailedConnect"), cleanMethod, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxRPCBodyBytes))
	if err != nil {
		return fmt.Errorf(i18n.T("desktopipc.client.readRespFailed"), cleanMethod, err)
	}
	var env rawRPCResponse
	if err := json.Unmarshal(respBytes, &env); err != nil {
		return fmt.Errorf(i18n.T("desktopipc.client.parseRespFailed"), cleanMethod, resp.StatusCode, err)
	}
	if !env.OK {
		if env.Error != nil && strings.TrimSpace(env.Error.Message) != "" {
			return errors.New(strings.TrimSpace(env.Error.Message))
		}
		return fmt.Errorf(i18n.T("desktopipc.client.callHttpError"), cleanMethod, resp.StatusCode)
	}
	if out != nil && len(env.Result) > 0 && string(bytes.TrimSpace(env.Result)) != "null" {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf(i18n.T("desktopipc.client.decodeResultFailed"), cleanMethod, err)
		}
	}
	return nil
}
