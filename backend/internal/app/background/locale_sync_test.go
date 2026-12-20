package background

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/core/i18n"
)

func TestSettingsLocalePersistenceColdRestartAndWebdavMergeReplace(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.LocaleZhCN)

	dataRoot := filepath.Join(t.TempDir(), "motehalo-locale-data")
	g1, err := NewRuntimeGraph(Config{
		CustomDataRoot: dataRoot,
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "tok-loc-1",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph 1 failed: %v", err)
	}

	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	defer client.CloseIdleConnections()
	postRPC := func(baseURL, token, body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/rpc", bytes.NewBufferString(body))
		req.Header.Set("X-MoteHalo-Token", token)
		resp, reqErr := client.Do(req)
		if reqErr != nil {
			t.Fatalf("rpc call failed: %v", reqErr)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
	}

	// 1. Hot-switch locale to en-US via trace.writeBatch and confirm persistence + global runtime sync.
	postRPC(g1.RPCServer.BaseURL(), "tok-loc-1", `{"requestId":"l1","method":"trace.writeBatch","params":{"updates":{"settings.locale":"en-US","shell.last_file_dir":"D:\\PrivateLocal"}}}`)
	if got := g1.Store.ReadTrace("settings.locale"); got != "en-US" {
		t.Fatalf("trace settings.locale = %q, want en-US", got)
	}
	if got := g1.SettingsRuntime.Snapshot().Settings.Locale; got != "en-US" {
		t.Fatalf("settings locale = %q, want en-US", got)
	}
	if got := i18n.CurrentLocale(); got != i18n.LocaleEnUS {
		t.Fatalf("runtime i18n locale = %q, want en-US", got)
	}

	portable, _, err := g1.newWebdavDataPort().CollectPortableData()
	if err != nil {
		t.Fatalf("CollectPortableData failed: %v", err)
	}
	if portable.Trace["settings.locale"] != "en-US" {
		t.Fatalf("expected settings.locale in WebDAV portable trace, got %#v", portable.Trace)
	}
	if _, leaked := portable.Trace["shell.last_file_dir"]; leaked {
		t.Fatalf("machine-local key shell.last_file_dir leaked into portable trace")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	_ = g1.Shutdown(shutdownCtx)
	cancel()

	// 2. Cold restart replays en-US automatically.
	i18n.SetLocale(i18n.LocaleZhCN)
	g2, err := NewRuntimeGraph(Config{
		CustomDataRoot: dataRoot,
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "tok-loc-2",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph 2 failed: %v", err)
	}
	defer func() {
		ctx, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		_ = g2.Shutdown(ctx)
	}()
	if got := g2.SettingsRuntime.Snapshot().Settings.Locale; got != "en-US" {
		t.Fatalf("cold restart settings locale = %q, want en-US", got)
	}
	if got := i18n.CurrentLocale(); got != i18n.LocaleEnUS {
		t.Fatalf("cold restart i18n locale = %q, want en-US", got)
	}

	// 3. Switch locally to zh-CN, then restore via WebDAV merge and replace.
	postRPC(g2.RPCServer.BaseURL(), "tok-loc-2", `{"requestId":"l2","method":"trace.writeBatch","params":{"updates":{"settings.locale":"zh-CN"}}}`)
	if i18n.CurrentLocale() != i18n.LocaleZhCN {
		t.Fatalf("expected zh-CN after local write, got %q", i18n.CurrentLocale())
	}
	if _, err := g2.newWebdavDataPort().ApplyPortableData(context.Background(), portable, "merge"); err != nil {
		t.Fatalf("ApplyPortableData(merge) failed: %v", err)
	}
	if got := g2.SettingsRuntime.Snapshot().Settings.Locale; got != "en-US" {
		t.Fatalf("merge restore settings locale = %q, want en-US", got)
	}
	if i18n.CurrentLocale() != i18n.LocaleEnUS {
		t.Fatalf("merge restore i18n locale = %q, want en-US", i18n.CurrentLocale())
	}

	postRPC(g2.RPCServer.BaseURL(), "tok-loc-2", `{"requestId":"l3","method":"trace.writeBatch","params":{"updates":{"settings.locale":"zh-CN"}}}`)
	if _, err := g2.newWebdavDataPort().ApplyPortableData(context.Background(), portable, "replace"); err != nil {
		t.Fatalf("ApplyPortableData(replace) failed: %v", err)
	}
	if got := g2.SettingsRuntime.Snapshot().Settings.Locale; got != "en-US" {
		t.Fatalf("replace restore settings locale = %q, want en-US", got)
	}
	if i18n.CurrentLocale() != i18n.LocaleEnUS {
		t.Fatalf("replace restore i18n locale = %q, want en-US", i18n.CurrentLocale())
	}
	if got := g2.Store.ReadTrace("shell.last_file_dir"); got != `D:\PrivateLocal` {
		t.Fatalf("machine-local shell.last_file_dir lost after replace, got %q", got)
	}
}
