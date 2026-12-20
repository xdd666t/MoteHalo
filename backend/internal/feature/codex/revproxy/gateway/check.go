package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/process"
)

type Probe struct {
	Model string
}
type Result struct {
	Models  []string `json:"models"`
	Latency int64    `json:"latency"`
}

func Check(ctx context.Context, port int, key, model string) (Result, error) {
	start := time.Now()
	method, path, body := "GET", "models", ""
	if model != "" {
		method, path = "POST", "responses"
		raw, _ := json.Marshal(map[string]any{"model": model, "input": "Reply OK", "max_output_tokens": 16, "stream": false})
		body = string(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d/v1/%s", port, path), strings.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Result{}, errors.New(i18n.T("codex.gwLocalGatewayHTTP", path, resp.StatusCode))
	}
	var data struct {
		Data   []struct{ ID string }
		Error  json.RawMessage
		Status string
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&data); err != nil {
		return Result{}, err
	}
	if data.Status == "failed" || len(data.Error) > 0 && string(data.Error) != "null" {
		return Result{}, errors.New(i18n.T("codex.gwModelTestFailed"))
	}
	out := Result{Models: []string{}, Latency: time.Since(start).Milliseconds()}
	for _, m := range data.Data {
		if m.ID != "" {
			out.Models = append(out.Models, m.ID)
		}
	}
	return out, nil
}

func AwaitModels(ctx context.Context, port int, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for {
		_, err := Check(ctx, port, key, "")
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", i18n.T("codex.gwModelEndpointNotReady"), err)
		case <-time.After(180 * time.Millisecond):
		}
	}
}

func FreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func WaitInternalReady(ctx context.Context, port int, mp *process.ManagedProcess) error {
	deadline := time.Now().Add(8 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !mp.IsRunning() {
			return errors.New(i18n.T("codex.gwStartedExited", logging.RedactSecrets(mp.RecentLogs())))
		}
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errors.New(i18n.T("codex.gwStartReadyTimeout"))
}
