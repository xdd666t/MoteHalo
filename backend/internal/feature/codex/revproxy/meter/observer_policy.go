package meter

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/feature/codex/revproxy/policy"
)

func newLoopbackTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableCompression:    true,
	}
}

// SwapUpstream 原子切换 Observer 指向的内部 CLIProxyAPI 回环端点，实现外端口零断流蓝绿热切。
func (o *Observer) SwapUpstream(upstreamURL string) error {
	parsed, err := url.Parse(upstreamURL)
	if err != nil {
		return err
	}
	o.target.Store(parsed)
	return nil
}

// SetPolicy 绑定客户端预算、模型白名单与请求体改写守卫。
func (o *Observer) SetPolicy(guard *policy.Guard) {
	o.mu.Lock()
	o.guard = guard
	o.mu.Unlock()
}

func (o *Observer) getPolicy() *policy.Guard {
	o.mu.Lock()
	g := o.guard
	o.mu.Unlock()
	return g
}

func writePolicyDeny(w http.ResponseWriter, deny *policy.DenyError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(deny.Status)
	payload, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": deny.Message,
			"type":    deny.Type,
			"code":    deny.Code,
		},
	})
	_, _ = w.Write(payload)
}

// inspectAndGuardRequest 统一处理请求元数据嗅探、模型别名/参数改写与客户端预算/模型白名单校验。
func (o *Observer) inspectAndGuardRequest(clientID string, r *http.Request) (origModel, effModel string, stream bool, deny *policy.DenyError) {
	guard := o.getPolicy()
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if guard != nil {
			deny = guard.CheckRequest(clientID, "", time.Now())
		}
		return "", "", true, deny
	}
	if guard != nil && guard.NeedsRewrite(clientID) && r.Body != nil && r.Method == http.MethodPost && isTrackedAPIPath(r.URL.Path) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, policy.MaxRewriteBodyBytes+1))
		if err == nil && len(raw) <= policy.MaxRewriteBodyBytes {
			res := guard.RewriteBody(clientID, r.URL.Path, raw)
			origModel = res.OriginalModel
			effModel = res.EffectiveModel
			stream = res.Stream
			r.Body = io.NopCloser(bytes.NewReader(res.Body))
			r.ContentLength = int64(len(res.Body))
			r.Header.Del("Content-Length")
			if deny = guard.CheckRequest(clientID, effModel, time.Now()); deny != nil {
				return origModel, effModel, stream, deny
			}
			return origModel, effModel, stream, nil
		}
		if err == nil {
			origBody := r.Body
			r.Body = struct {
				io.Reader
				io.Closer
			}{
				Reader: io.MultiReader(bytes.NewReader(raw), origBody),
				Closer: origBody,
			}
		}
	}
	origModel, stream = peekRequestMeta(r)
	effModel = origModel
	if guard != nil && isTrackedAPIPath(r.URL.Path) {
		deny = guard.CheckRequest(clientID, effModel, time.Now())
	}
	return origModel, effModel, stream, deny
}
