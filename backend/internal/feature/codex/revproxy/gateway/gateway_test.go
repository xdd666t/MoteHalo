package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngineConfigAndModelReadiness(t *testing.T) {
	if Advanced("v8.1.28") || !Advanced("8.1.29") || Advanced("9.0.0") {
		t.Fatal("incorrect version gating")
	}
	opts := Defaults()
	opts.Affinity = true
	rendered := YAML(8123, []string{"example", "example2"}, "local", "round-robin", "", "auth", opts, true)
	for _, field := range []string{"session-affinity: true", "session-affinity-ttl: 60m", "request-retry: 3", "example2", "127.0.0.1"} {
		if !strings.Contains(rendered, field) {
			t.Fatal("missing", field)
		}
	}
	if strings.Contains(YAML(8123, nil, "", "", "", "", opts, false), "session-affinity") {
		t.Fatal("legacy engine received advanced config")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"example"}]}`)
	}))
	defer srv.Close()
	res, err := Check(context.Background(), srv.Listener.Addr().(*net.TCPAddr).Port, "", "")
	if err != nil || len(res.Models) != 1 || res.Models[0] != "example" {
		t.Fatal(res, err)
	}
}

func TestFailedRestartRestoresEngine(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "bin")
	meta := filepath.Join(dir, "meta.json")
	for path, body := range map[string]string{binary: "old", meta: "old meta"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	attempts := 0
	err := Install(binary, []byte("new"), []byte("new meta"), func() error {
		attempts++
		if attempts == 1 {
			return errors.New("startup failed")
		}
		return nil
	})
	if err == nil || attempts != 2 {
		t.Fatal(err, attempts)
	}
	for path, body := range map[string]string{binary: "old", meta: "old meta"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != body {
			t.Fatal(err, string(data))
		}
	}
}
