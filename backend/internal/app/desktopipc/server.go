package desktopipc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	corehttp "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func init() {
	// 确保 Windows 下静态服务返回标准 WebAssembly / ES Module Worker / CMap / 字体 MIME 类型。
	_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".bcmap", "application/octet-stream")
	_ = mime.AddExtensionType(".ttf", "font/ttf")
	_ = mime.AddExtensionType(".pfb", "application/octet-stream")
}

const (
	endpointFileName  = "motehalo-ipc.endpoint.json"
	maxRPCBodyBytes   = 8 * 1024 * 1024
	subscriberBufSize = 64
)

type HandlerFunc = contract.HandlerFunc

type BroadcastEvent struct {
	Topic     string `json:"topic"`
	Payload   any    `json:"payload"`
	Timestamp int64  `json:"timestamp"`
}

type rpcRequest struct {
	RequestID string          `json:"requestId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
}

type rpcErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	RequestID string        `json:"requestId,omitempty"`
	OK        bool          `json:"ok"`
	Result    any           `json:"result,omitempty"`
	Error     *rpcErrorBody `json:"error,omitempty"`
}

type endpointMetadata struct {
	BaseURL   string `json:"baseUrl"`
	Token     string `json:"token"`
	PID       int    `json:"pid"`
	StartedAt int64  `json:"startedAt"`
}

// GenerateSessionToken 生成 256-bit 随机本地 IPC 会话令牌（严禁硬编码）。
func GenerateSessionToken() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type ServerConfig struct {
	ListenAddr   string
	DataDir      string
	StageDir     string
	SessionToken string
	RequireToken bool
	StaticFS     fs.FS
	OnWake       func() error
	OnWakeAction func(contract.WakeAction) error
}

// Server 提供本地回环 JSON-RPC、SSE 事件推送、受控本地文件 Range 流代理与安全静态前端托管。
type Server struct {
	cfg          ServerConfig
	mu           sync.RWMutex
	handlers         map[string]HandlerFunc
	extraRoutes      map[string]http.HandlerFunc
	extraCORSHeaders []string
	fileRegistry     *LocalFileRegistry
	subMu        sync.Mutex
	subscribers  map[uint64]chan BroadcastEvent
	nextSubID    uint64
	httpServer   *http.Server
	listener     net.Listener
	baseURL      string
	endpointPath string
	stopCtx      context.Context
	stopCancel   context.CancelFunc
	stopCh       chan struct{}
	stopOnce     sync.Once
}

func NewServer(cfg ServerConfig) *Server {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = "127.0.0.1:18180"
	}
	if strings.TrimSpace(cfg.SessionToken) == "" {
		cfg.SessionToken = GenerateSessionToken()
	}
	stageDir := strings.TrimSpace(cfg.StageDir)
	if stageDir == "" && cfg.DataDir != "" {
		stageDir = filepath.Join(cfg.DataDir, "temp", "staged")
	}
	stopCtx, stopCancel := context.WithCancel(context.Background())
	return &Server{
		cfg:          cfg,
		handlers:     make(map[string]HandlerFunc),
		extraRoutes:  make(map[string]http.HandlerFunc),
		fileRegistry: NewLocalFileRegistry(stageDir),
		subscribers:  make(map[uint64]chan BroadcastEvent),
		endpointPath: filepath.Join(cfg.DataDir, endpointFileName),
		stopCtx:      stopCtx,
		stopCancel:   stopCancel,
		stopCh:       make(chan struct{}),
	}
}

func (s *Server) Register(method string, fn HandlerFunc) {
	s.mu.Lock()
	s.handlers[method] = fn
	s.mu.Unlock()
}

// RegisterHTTPHandler 在 Start 前挂载额外的受控本地 HTTP 端点（用于二进制流式接口，避免 Base64 膨胀）。
func (s *Server) RegisterHTTPHandler(pattern string, fn http.HandlerFunc) {
	s.mu.Lock()
	s.extraRoutes[pattern] = fn
	s.mu.Unlock()
}

// AllowCORSHeaders 允许业务模块按需声明自定义本地请求头，避免 desktopipc 硬编码单模块私货。
func (s *Server) AllowCORSHeaders(headers ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range headers {
		clean := strings.TrimSpace(h)
		if clean == "" {
			continue
		}
		exists := false
		for _, cur := range s.extraCORSHeaders {
			if strings.EqualFold(cur, clean) {
				exists = true
				break
			}
		}
		if !exists {
			s.extraCORSHeaders = append(s.extraCORSHeaders, clean)
		}
	}
}

// CheckAuth 供外部挂载的二进制端点复用统一本地会话令牌鉴权逻辑。
func (s *Server) CheckAuth(r *http.Request) bool {
	return s.checkAuth(r)
}

func (s *Server) RegisteredMethods() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.handlers))
	for m := range s.handlers {
		out = append(out, m)
	}
	return out
}

func (s *Server) Dispatch(ctx context.Context, method string, rawParams json.RawMessage) (any, error) {
	s.mu.RLock()
	h, ok := s.handlers[method]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf(i18n.T("desktopipc.server.unknownMethod"), method)
	}
	if len(rawParams) == 0 {
		rawParams = json.RawMessage("{}")
	}
	return h(ctx, rawParams)
}

func (s *Server) Subscribe() (<-chan BroadcastEvent, func()) {
	ch := make(chan BroadcastEvent, subscriberBufSize)
	s.subMu.Lock()
	s.nextSubID++
	id := s.nextSubID
	s.subscribers[id] = ch
	s.subMu.Unlock()

	return ch, func() {
		s.subMu.Lock()
		if existing, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(existing)
		}
		s.subMu.Unlock()
	}
}

func (s *Server) Broadcast(topic string, payload any) {
	ev := BroadcastEvent{
		Topic:     topic,
		Payload:   payload,
		Timestamp: time.Now().UnixMilli(),
	}
	s.subMu.Lock()
	for _, ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
			// 背压保护：丢弃最旧事件防阻塞业务线程
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
	s.subMu.Unlock()
}

func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		// 端口冲突时自动退回随机回环端口
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return fmt.Errorf(i18n.T("desktopipc.server.listenFailed"), err)
		}
	}
	s.listener = ln
	s.baseURL = "http://" + ln.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/wake", s.handleWake)
	mux.HandleFunc("/api/rpc", s.handleRPC)
	mux.HandleFunc("/api/events", s.handleSSE)
	mux.HandleFunc("/api/local-file/", s.handleLocalFile)
	mux.HandleFunc("/api/stage-file", s.handleStageFile)
	s.mu.RLock()
	for pattern, fn := range s.extraRoutes {
		mux.HandleFunc(pattern, fn)
	}
	s.mu.RUnlock()
	if s.cfg.StaticFS != nil {
		fileServer := corehttp.WrapStaticFrontendCacheControl(http.FileServer(http.FS(s.cfg.StaticFS)))
		mux.Handle("/", fileServer)
	}

	s.httpServer = &http.Server{
		Handler:           s.withLocalCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return s.stopCtx
		},
	}

	if s.cfg.DataDir != "" {
		metaBytes, _ := json.Marshal(endpointMetadata{
			BaseURL:   s.baseURL,
			Token:     s.cfg.SessionToken,
			PID:       os.Getpid(),
			StartedAt: time.Now().UnixMilli(),
		})
		_ = persistence.AtomicWriteFile(s.endpointPath, metaBytes, 0o600)
	}

	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return nil
}

func (s *Server) BaseURL() string {
	return s.baseURL
}

func (s *Server) SessionToken() string {
	return s.cfg.SessionToken
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.stopOnce.Do(func() {
		if s.stopCancel != nil {
			s.stopCancel()
		}
		close(s.stopCh)
	})
	if s.cfg.DataDir != "" {
		_ = os.Remove(s.endpointPath)
	}
	if s.httpServer != nil {
		s.httpServer.SetKeepAlivesEnabled(false)
		const maxHTTPGrace = 500 * time.Millisecond
		shutCtx := ctx
		var cancel context.CancelFunc
		if shutCtx == nil {
			shutCtx, cancel = context.WithTimeout(context.Background(), maxHTTPGrace)
		} else if dl, ok := shutCtx.Deadline(); !ok || time.Until(dl) > maxHTTPGrace {
			shutCtx, cancel = context.WithTimeout(shutCtx, maxHTTPGrace)
		}
		if cancel != nil {
			defer cancel()
		}
		if err := s.httpServer.Shutdown(shutCtx); err != nil {
			_ = s.httpServer.Close()
			return err
		}
	}
	return nil
}

func (s *Server) withLocalCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if isTrustedLoopbackOrigin(origin) {
			allowHeaders := "Content-Type, Authorization, X-MoteHalo-Token, X-File-Name"
			s.mu.RLock()
			if len(s.extraCORSHeaders) > 0 {
				allowHeaders += ", " + strings.Join(s.extraCORSHeaders, ", ")
			}
			s.mu.RUnlock()
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
			w.Header().Set("Access-Control-Expose-Headers", "X-MoteHalo-Ext, X-MoteHalo-Width, X-MoteHalo-Height, X-MoteHalo-Degraded-To-Thumb")
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isTrustedLoopbackOrigin(origin string) bool {
	trimmed := strings.TrimSpace(origin)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if scheme == "mygo" {
		return host != ""
	}
	if scheme != "http" && scheme != "https" {
		return false
	}
	return host == "127.0.0.1" ||
		host == "::1" ||
		host == "localhost" ||
		host == "mygo.localhost" ||
		strings.HasSuffix(host, ".mygo.localhost")
}

func (s *Server) checkAuth(r *http.Request) bool {
	if !s.cfg.RequireToken {
		return true
	}
	token := strings.TrimSpace(r.Header.Get("X-MoteHalo-Token"))
	if token == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			token = strings.TrimSpace(auth[7:])
		}
	}
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.SessionToken)) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":  true,
		"pid": os.Getpid(),
	})
}

func (s *Server) handleWake(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkAuth(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var act contract.WakeAction
	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 16*1024))
		if len(strings.TrimSpace(string(raw))) > 0 {
			_ = json.Unmarshal(raw, &act)
		}
	}
	if strings.TrimSpace(act.Action) != "" && s.cfg.OnWakeAction != nil {
		_ = s.cfg.OnWakeAction(act)
	} else if s.cfg.OnWake != nil {
		_ = s.cfg.OnWake()
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkAuth(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(rpcResponse{
			OK:    false,
			Error: &rpcErrorBody{Code: "UNAUTHORIZED", Message: i18n.T("desktopipc.server.invalidToken")},
		})
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRPCBodyBytes))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var req rpcRequest
	if err = json.Unmarshal(raw, &req); err != nil || strings.TrimSpace(req.Method) == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(rpcResponse{
			OK:    false,
			Error: &rpcErrorBody{Code: "BAD_REQUEST", Message: i18n.T("desktopipc.server.badRequest")},
		})
		return
	}

	result, err := s.Dispatch(r.Context(), strings.TrimSpace(req.Method), req.Params)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(rpcResponse{
			RequestID: req.RequestID,
			OK:        false,
			Error:     &rpcErrorBody{Code: "RPC_ERROR", Message: err.Error()},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(rpcResponse{
		RequestID: req.RequestID,
		OK:        true,
		Result:    result,
	})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher.Flush()

	ch, unsub := s.Subscribe()
	defer unsub()

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			encoded, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
			flusher.Flush()
		}
	}
}

// TryWakeInstance 检测已有常驻后台实例并发送安全唤醒信号。
func TryWakeInstance(dataDir string) bool {
	return TryWakeWithAction(dataDir, contract.WakeAction{})
}

// TryWakeWithAction 向已运行后台实例发送带动作参数的本地安全唤醒信号（如资源管理器右键解锁目标路径）。
func TryWakeWithAction(dataDir string, act contract.WakeAction) bool {
	meta, ok := readEndpointMeta(dataDir)
	if !ok {
		return false
	}
	var body io.Reader
	if strings.TrimSpace(act.Action) != "" {
		raw, err := json.Marshal(act)
		if err == nil {
			body = strings.NewReader(string(raw))
		}
	}
	req, err := http.NewRequest(http.MethodPost, meta.BaseURL+"/api/wake", body)
	if err != nil {
		return false
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-MoteHalo-Token", meta.Token)
	resp, err := (&http.Client{Timeout: 1200 * time.Millisecond}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// IsInstanceAlive 仅探测已有后台实例健康态，不唤醒窗口。
func IsInstanceAlive(dataDir string) bool {
	meta, ok := readEndpointMeta(dataDir)
	if !ok {
		return false
	}
	resp, err := (&http.Client{Timeout: 800 * time.Millisecond}).Get(meta.BaseURL + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func readEndpointMeta(dataDir string) (endpointMetadata, bool) {
	if strings.TrimSpace(dataDir) == "" {
		return endpointMetadata{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, endpointFileName))
	if err != nil {
		return endpointMetadata{}, false
	}
	var meta endpointMetadata
	if json.Unmarshal(raw, &meta) != nil || strings.TrimSpace(meta.BaseURL) == "" {
		return endpointMetadata{}, false
	}
	return meta, true
}

// DecodeParams 复用 core/contract.DecodeParams 统一解码 JSON-RPC 参数。
func DecodeParams[T any](raw json.RawMessage) (T, error) {
	return contract.DecodeParams[T](raw)
}
