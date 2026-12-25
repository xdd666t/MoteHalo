package t3code

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func TestT3CodeShadowAuthPreservesExtraKeysAndCacheKey(t *testing.T) {
	if got := usageCacheKey("inst", 90); got != "inst:90" {
		t.Fatalf("unexpected usageCacheKey(90): %q", got)
	}
	if got := usageCacheKey("inst", 1); got != "inst:1" {
		t.Fatalf("unexpected usageCacheKey(1): %q", got)
	}

	stateDir := t.TempDir()
	shadowDir := codexShadowDir(stateDir, "codex")
	if err := os.MkdirAll(shadowDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(shadowDir, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"custom_meta":"keep_me","tokens":{"access_token":"old"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := writeCodexShadowAuth(
		stateDir,
		"codex",
		spi.StoredAccount{Identity: "user@example.com"},
		map[string]any{"accessToken": "new_at", "refreshToken": "new_rt"},
		map[string]any{"accountId": "acct_1"},
	)
	if err != nil {
		t.Fatalf("writeCodexShadowAuth failed: %v", err)
	}
	raw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["custom_meta"] != "keep_me" {
		t.Fatalf("expected custom_meta preserved, got %+v", doc)
	}
	toks, _ := doc["tokens"].(map[string]any)
	if toks["access_token"] != "new_at" {
		t.Fatalf("expected updated access_token, got %+v", toks)
	}
}

func TestT3CodeRPCContractsHaveConcreteResponseTypes(t *testing.T) {
	fc := New().Contract()
	if len(fc.RPCSchemas) == 0 {
		t.Fatal("expected non-empty RPCSchemas")
	}
	for _, s := range fc.RPCSchemas {
		if s.RespTS == "" || s.RespTS == "unknown" || s.RespTS == "any" {
			t.Fatalf("RPC %s must declare a concrete RespTS, got %q", s.Method, s.RespTS)
		}
	}
}

func TestT3CodeUsageSummaryReturnsErrorCodeAndFollowsLocale(t *testing.T) {
	prev := i18n.CurrentLocale()
	t.Cleanup(func() { i18n.SetLocale(prev) })

	p, _ := newTestPlugin(t, nil)

	i18n.SetLocale(i18n.LocaleEnUS)
	respEn, err := p.GetUsageSummary(context.Background(), UsageQuery{InstanceID: "__default__", RangeDays: 30})
	if err != nil {
		t.Fatalf("GetUsageSummary en-US failed: %v", err)
	}
	if respEn.ErrorCode != "no_local_usage_snapshot" {
		t.Fatalf("expected errorCode no_local_usage_snapshot, got %q", respEn.ErrorCode)
	}
	if !strings.Contains(respEn.Error, "No local T3 Code usage snapshot") {
		t.Fatalf("expected en-US error text, got %q", respEn.Error)
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	respZh, err := p.GetUsageSummary(context.Background(), UsageQuery{InstanceID: "__default__", RangeDays: 30})
	if err != nil {
		t.Fatalf("GetUsageSummary zh-CN failed: %v", err)
	}
	if respZh.ErrorCode != "no_local_usage_snapshot" {
		t.Fatalf("expected errorCode no_local_usage_snapshot, got %q", respZh.ErrorCode)
	}
	if !strings.Contains(respZh.Error, "尚未检测到 T3 Code 本地用量快照") {
		t.Fatalf("expected zh-CN error text, got %q", respZh.Error)
	}
}
