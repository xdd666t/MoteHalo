package hostenv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUpsertOpenCodeAuthEntryMergeAndFailClosed(t *testing.T) {
	home := t.TempDir()
	path := ResolveOpenCodeAuthPath(home, "", true)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"existing":{"type":"api","key":"keep"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	written, err := UpsertOpenCodeAuthEntry(home, "", true, "provider_a", map[string]any{
		"type":    "oauth",
		"access":  "tok_1",
		"refresh": "rt_1",
		"expires": int64(1800000000000),
	})
	if err != nil || written != path {
		t.Fatalf("UpsertOpenCodeAuthEntry failed: written=%q err=%v", written, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["existing"]; !ok {
		t.Fatalf("existing provider entry lost: %+v", doc)
	}
	pa, _ := doc["provider_a"].(map[string]any)
	if pa["access"] != "tok_1" {
		t.Fatalf("unexpected provider_a: %+v", pa)
	}

	// 畸形 JSON 必须 fail-closed
	if err := os.WriteFile(path, []byte("{bad-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertOpenCodeAuthEntry(home, "", true, "provider_a", map[string]any{"type": "api", "key": "x"}); err == nil {
		t.Fatal("expected fail-closed error on invalid JSON")
	}
}

func TestUpsertOpenClawAuthProfileMerge(t *testing.T) {
	home := t.TempDir()
	path := ResolveOpenClawAuthProfilesPath(home, true)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := `{"version":1,"customMeta":"preserve","profiles":{"other:default":{"type":"api","key":"k"},"acct:old-user":{"type":"oauth","access":"stale"}},"usageStats":{"acct:old-user":{"cooldownUntil":9999999999999}}}`
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	written, err := UpsertOpenClawAuthProfile(home, true, "acct:default", map[string]any{
		"type":    "oauth",
		"access":  "acc_tok",
		"refresh": "ref_tok",
		"expires": int64(1800000000000),
	})
	if err != nil || written != path {
		t.Fatalf("UpsertOpenClawAuthProfile failed: written=%q err=%v", written, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["customMeta"] != "preserve" {
		t.Fatalf("customMeta lost: %+v", doc)
	}
	profiles, _ := doc["profiles"].(map[string]any)
	if _, ok := profiles["other:default"]; !ok {
		t.Fatalf("other profile lost: %+v", profiles)
	}
	if _, ok := profiles["acct:old-user"]; ok {
		t.Fatalf("stale profile not pruned: %+v", profiles)
	}
	if _, ok := profiles["acct:default"]; !ok {
		t.Fatalf("acct profile missing: %+v", profiles)
	}
	lastGood, _ := doc["lastGood"].(map[string]any)
	if lastGood["acct"] != "acct:default" {
		t.Fatalf("lastGood not updated: %+v", lastGood)
	}
	usageStats, _ := doc["usageStats"].(map[string]any)
	if _, ok := usageStats["acct:old-user"]; ok {
		t.Fatalf("stale usageStats not cleared: %+v", usageStats)
	}
}

func TestUpsertHermesAuthEntryMerge(t *testing.T) {
	home := t.TempDir()
	path := ResolveHermesAuthPath(home, true)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := `{"providers":{"keep":{"key":"1"}},"credential_pool":{"prov":[{"email":"a@example.com","access_token":"old"},{"email":"b@example.com","access_token":"keep_b"}]}}`
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	written, err := UpsertHermesAuthEntry(home, true, "prov", map[string]any{
		"type":         "oauth",
		"email":        "a@example.com",
		"access_token": "new_a",
	})
	if err != nil || written != path {
		t.Fatalf("UpsertHermesAuthEntry failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	pool, _ := doc["credential_pool"].(map[string]any)
	items, _ := pool["prov"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 deduplicated pool items, got %d (%+v)", len(items), items)
	}
	first, _ := items[0].(map[string]any)
	if first["access_token"] != "new_a" {
		t.Fatalf("expected updated entry at index 0, got %+v", first)
	}
}

func TestOpenCodeV2Helpers(t *testing.T) {
	if major, ok := parseMajorVersion("opencode v2.4.1"); !ok || major != 2 {
		t.Fatalf("unexpected parseMajorVersion: %d %v", major, ok)
	}
	id := buildManagedOpenCodeV2ID("cred_motehalo_test_", "acc-1", "rt-1")
	if !isManagedOpenCodeV2ID(id, "cred_motehalo_test_") {
		t.Fatalf("expected valid managed id, got %q", id)
	}
	ids, err := parseOpenCodeIntegrationIDs([]byte(`[{"id":"provider_x","connections":[{"type":"credential","id":"c1"},{"type":"credential","id":"c2"}]}]`), "provider_x")
	if err != nil || len(ids) != 2 || ids[0] != "c1" {
		t.Fatalf("unexpected parseOpenCodeIntegrationIDs: %v %v", ids, err)
	}
}
