package freebies

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"motehalo/backend/internal/core/contract"
)

type aiCheckinIface = contract.AICheckinSummaryProvider

type mockAICheckinProvider struct {
	mu        sync.Mutex
	triggered []string
	doneCount int
}

func (m *mockAICheckinProvider) SummarizeCheckins(_ context.Context) []contract.AICheckinPlatformSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	done := m.doneCount
	if done == 0 {
		done = 1
	}
	return []contract.AICheckinPlatformSummary{
		{
			PlatformID:          "p1",
			DisplayName:         "Platform 1",
			ShortName:           "P1",
			TotalAccounts:       2,
			CheckedInTodayCount: done,
			PendingCount:        2 - done,
		},
	}
}

func (m *mockAICheckinProvider) TriggerPlatformCheckinAll(_ context.Context, platformID, _ string) (contract.AICheckinPlatformSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.triggered = append(m.triggered, platformID)
	m.doneCount = 2
	return contract.AICheckinPlatformSummary{
		PlatformID:          platformID,
		DisplayName:         "Platform 1",
		ShortName:           "P1",
		TotalAccounts:       2,
		CheckedInTodayCount: 2,
		PendingCount:        0,
	}, nil
}

func TestAICheckinAggregationVaultProxyTrayAndPortableSync(t *testing.T) {
	aiMock := &mockAICheckinProvider{}
	rt := newTestRuntime(t, aiMock)
	ctx := context.Background()

	// 1. 聚合 MoteHalo 内置 AI 平台签到进度并一键补签
	snap0, err := rt.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if snap0.Overview.TotalAllAccounts != 2 || snap0.Overview.DoneAllToday != 1 || snap0.Overview.PendingAllToday != 1 {
		t.Fatalf("unexpected initial overview: %+v", snap0.Overview)
	}

	sum, err := rt.RunAllDueCheckins(ctx, "manual")
	if err != nil || sum.TriggeredPlatforms != 1 || sum.DoneToday != 2 || sum.PendingToday != 0 {
		t.Fatalf("RunAllDueCheckins unexpected: %+v err=%v", sum, err)
	}

	// 2. 托盘贡献正确反映 AI 平台进度
	tray := rt.TrayContribution()
	if len(tray.Items) < 2 || !strings.Contains(tray.Items[1].Label, "2/2") {
		t.Fatalf("unexpected tray contribution: %+v", tray)
	}

	// 3. Vault Key DPAPI 加密入库、探活、零明文泄露与接入片段复制
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-free-1234567890" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-free"},{"id":"qwen-free"}]}`))
	}))
	defer apiSrv.Close()

	vk, err := rt.UpsertVaultKey(ctx, VaultKeyUpsertInput{
		Name: "测试免费站", Provider: "TestProvider", APIStyle: "openai",
		BaseURL: apiSrv.URL, APIKey: "sk-free-1234567890", FreeModels: []string{"deepseek-free"},
	})
	if err != nil || strings.Contains(vk.KeyMask, "123456") {
		t.Fatalf("unexpected vault key view: %+v err=%v", vk, err)
	}

	snap1, err := rt.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	snapJSON, _ := json.Marshal(snap1)
	if strings.Contains(string(snapJSON), "sk-free-1234567890") {
		t.Fatal("plaintext API key leaked into public Snapshot JSON!")
	}

	probed, err := rt.ProbeVaultKey(ctx, vk.ID)
	if err != nil || probed.Status != "healthy" || probed.LastModelsCount != 2 {
		t.Fatalf("ProbeVaultKey failed: %+v err=%v", probed, err)
	}
	snip, err := rt.BuildVaultSnippet(ctx, vk.ID, "env")
	if err != nil || !strings.Contains(snip, "sk-free-1234567890") {
		t.Fatalf("BuildVaultSnippet failed: %q err=%v", snip, err)
	}

	// 4. 代理节点保存与跨机 PortableBundle 导出/恢复重封
	_, err = rt.UpsertProxy(ctx, ProxyUpsertInput{
		Name: "本地代理", Scheme: "http", Host: "127.0.0.1", Port: 7890, Password: "secret-proxy-password", Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertProxy failed: %v", err)
	}

	bundle, err := rt.ExportPortableBundle(ctx)
	if err != nil {
		t.Fatalf("ExportPortableBundle failed: %v", err)
	}
	rt2 := newTestRuntime(t, nil)
	added, updated, kept, removed := rt2.DiffPortableBundle(ctx, bundle, "merge")
	if added != 2 || updated != 0 || kept != 1 || removed != 0 {
		t.Fatalf("unexpected diff: added=%d updated=%d kept=%d removed=%d", added, updated, kept, removed)
	}
	if err = rt2.ApplyPortableBundle(ctx, bundle, "merge"); err != nil {
		t.Fatalf("ApplyPortableBundle failed: %v", err)
	}
	snip2, err := rt2.BuildVaultSnippet(ctx, vk.ID, "raw_key")
	if err != nil || snip2 != "sk-free-1234567890" {
		t.Fatalf("re-sealed vault key mismatch on target machine: %q err=%v", snip2, err)
	}
}
