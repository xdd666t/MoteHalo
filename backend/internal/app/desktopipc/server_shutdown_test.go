package desktopipc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestServerShutdownCancelsInFlightRPCImmediately(t *testing.T) {
	srv := NewServer(ServerConfig{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      t.TempDir(),
		SessionToken: "test-token",
		RequireToken: true,
	})
	started := make(chan struct{})
	canceled := make(chan struct{})
	srv.Register("test.block", func(ctx context.Context, _ json.RawMessage) (any, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		req, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/rpc", bytes.NewBufferString(`{"method":"test.block","params":{}}`))
		req.Header.Set("X-MoteHalo-Token", "test-token")
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight RPC never started")
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 600*time.Millisecond {
		t.Fatalf("Shutdown took too long (%v); expected immediate BaseContext cancellation", elapsed)
	}
	select {
	case <-canceled:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("in-flight RPC context was not canceled on Shutdown")
	}
	<-reqDone
}
