package background

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

type fakeWindowHost struct {
	attached  bool
	maximized bool
}

func (f *fakeWindowHost) OpenWindow(string) error         { f.attached = true; return nil }
func (f *fakeWindowHost) MinimizeWindow() error           { return nil }
func (f *fakeWindowHost) MaximizeWindow() error           { f.maximized = !f.maximized; return nil }
func (f *fakeWindowHost) CloseWindow() error              { f.attached = false; return nil }
func (f *fakeWindowHost) UnloadWindowToBackground() error { f.attached = false; return nil }
func (f *fakeWindowHost) IsWindowAttached() bool          { return f.attached }
func (f *fakeWindowHost) IsWindowMaximized() bool         { return f.maximized }

func TestRuntimeGraphCatalogAlignmentAndIPCAuth(t *testing.T) {
	dir := t.TempDir()
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "secret-test-session-token",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if shutErr := g.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown failed: %v", shutErr)
		}
	}()

	if err = g.VerifyCatalogAlignment(); err != nil {
		t.Fatalf("RPC catalog drift detected: %v", err)
	}

	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	defer client.CloseIdleConnections()
	rpcURL := g.RPCServer.BaseURL() + "/api/rpc"

	// 1. 缺令牌必须 401
	unauthResp, err := client.Post(rpcURL, "application/json", bytes.NewBufferString(`{"method":"host.windowStatus"}`))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthResp.StatusCode)
	}

	// 2. 非法 JSON 必须 400
	badReq, _ := http.NewRequest(http.MethodPost, rpcURL, bytes.NewBufferString(`{bad-json`))
	badReq.Header.Set("X-MoteHalo-Token", "secret-test-session-token")
	badResp, err := client.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad json, got %d", badResp.StatusCode)
	}

	// 3. 合法令牌 + 方法调用必须 200
	okReq, _ := http.NewRequest(http.MethodPost, rpcURL, bytes.NewBufferString(`{"requestId":"r1","method":"host.windowStatus","params":{}}`))
	okReq.Header.Set("X-MoteHalo-Token", "secret-test-session-token")
	okResp, err := client.Do(okReq)
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid rpc, got %d", okResp.StatusCode)
	}
}

func TestRuntimeGraphShutdownCompletesPromptly(t *testing.T) {
	dir := t.TempDir()
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "shutdown-speed-token",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph failed: %v", err)
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := g.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("RuntimeGraph.Shutdown took too long: %v", elapsed)
	}
}

func TestRuntimeGraphMaximizeWindowStateAndRPC(t *testing.T) {
	dir := t.TempDir()
	host := &fakeWindowHost{attached: true, maximized: false}
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "max-test-token",
		RequireToken:   true,
		WindowHost:     host,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	if got, _ := g.WindowStatus()["maximized"].(bool); got {
		t.Fatalf("expected initial maximized=false, got true")
	}

	callRPC := func(method string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, g.RPCServer.BaseURL()+"/api/rpc", bytes.NewBufferString(`{"requestId":"m","method":"`+method+`","params":{}}`))
		req.Header.Set("X-MoteHalo-Token", "max-test-token")
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Result map[string]any `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Result
	}

	maxRes := callRPC("host.maximizeWindow")
	if maxRes["maximized"] != true {
		t.Fatalf("expected maximized=true after first toggle, got %+v", maxRes)
	}
	if status := callRPC("host.windowStatus"); status["maximized"] != true {
		t.Fatalf("expected windowStatus maximized=true, got %+v", status)
	}

	restoreRes := callRPC("host.maximizeWindow")
	if restoreRes["maximized"] != false {
		t.Fatalf("expected maximized=false after second toggle, got %+v", restoreRes)
	}
}
