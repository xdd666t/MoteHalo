package gateway

import (
	"errors"
	"fmt"
	"strings"
)

type Client struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Sealed  string `json:"sealed,omitempty"`
}
type Options struct {
	Affinity   bool           `json:"affinity"`
	Minutes    int            `json:"minutes"`
	Inherit    bool           `json:"inherit"`
	Retries    int            `json:"retries"`
	Wait       int            `json:"wait"`
	SSE        int            `json:"sse"`
	KeepAlive  int            `json:"keepAlive"`
	TLS        int            `json:"tls"`
	Weights    map[string]int `json:"weights"`
	Priorities map[string]int `json:"priorities"`
}

func Defaults() Options {
	return Options{Minutes: 60, Inherit: true, Retries: 3, Wait: 20, Weights: map[string]int{}, Priorities: map[string]int{}}
}

func (o Options) Validate() error {
	if o.Minutes < 1 || o.Minutes > 1440 || o.Retries < 0 || o.Retries > 5 || o.Wait < 0 || o.Wait > 120 ||
		o.SSE < 0 || o.SSE > 120 || o.KeepAlive < 0 || o.KeepAlive > 120 || o.TLS < 0 || o.TLS > 120 {
		return errors.New("会话时长需在 1–1440 分钟，重试次数 0–5，等待与保活 0–120 秒")
	}
	for _, v := range o.Weights {
		if v < 1 || v > 1000 {
			return errors.New("账号权重需在 1–1000")
		}
	}
	for _, v := range o.Priorities {
		if v < 0 || v > 100 {
			return errors.New("优先级需在 0–100")
		}
	}
	return nil
}

func Advanced(version string) bool {
	var major, minor, patch int
	_, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d.%d", &major, &minor, &patch)
	return err == nil && major == 8 && (minor > 1 || minor == 1 && patch >= 29)
}

func YAML(port int, keys []string, mgmt, strategy, proxy, dir string, o Options, advanced bool) string {
	var access strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&access, "    - %q\n", key)
	}
	affinity := ""
	if advanced {
		affinity = fmt.Sprintf("  session-affinity: %t\n  session-affinity-ttl: %dm\n  session-affinity-subagents: %t\n", o.Affinity, o.Minutes, o.Inherit)
	}
	return fmt.Sprintf(`config-version: 8
server:
  host: "127.0.0.1"
  port: %d
  commercial-mode: false
observability:
  usage:
    usage-statistics-enabled: true
management:
  allow-remote: false
  secret-key: %q
  disable-control-panel: true
access:
  api-keys:
%srequests:
  proxy-url: %q
  tls-handshake-timeout-seconds: %d
  nonstream-keepalive-interval: %d
  streaming:
    keepalive-seconds: %d
routing:
  strategy: %q
%s  retry:
    request-retry: %d
    max-retry-interval: %d
oauth:
  auth-dir: %q
`, port, mgmt, access.String(), proxy, o.TLS, o.KeepAlive, o.SSE, strategy, affinity, o.Retries, o.Wait, dir)
}
