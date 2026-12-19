package background

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/tray"
	"motehalo/backend/internal/core/contract"
)

func TestTraceWriteBatchRefreshesTrayOnAITabFilterUpdate(t *testing.T) {
	dir := t.TempDir()
	var trayUpdateCount atomic.Int32
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "tray-trace-token",
		RequireToken:   true,
		OnTrayUpdated: func(_ contract.TrayContribution) {
			trayUpdateCount.Add(1)
		},
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	defer client.CloseIdleConnections()
	rpcURL := g.RPCServer.BaseURL() + "/api/rpc"

	callTraceWrite := func(body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, rpcURL, bytes.NewBufferString(body))
		req.Header.Set("X-MoteHalo-Token", "tray-trace-token")
		resp, reqErr := client.Do(req)
		if reqErr != nil {
			t.Fatalf("rpc call failed: %v", reqErr)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
	}

	// 非筛选轨迹键不触发托盘刷新
	callTraceWrite(`{"requestId":"r1","method":"trace.writeBatch","params":{"updates":{"ai.view_mode_codex":"list"}}}`)
	if got := trayUpdateCount.Load(); got != 0 {
		t.Fatalf("expected 0 tray updates for non-filter trace key, got %d", got)
	}

	// 写入平台筛选轨迹键应立刻触发托盘刷新
	callTraceWrite(`{"requestId":"r2","method":"trace.writeBatch","params":{"updates":{"ai.tab_filter_antigravity":"{\"tagFilters\":[\"付费\"]}"}}}`)
	if got := trayUpdateCount.Load(); got != 1 {
		t.Fatalf("expected 1 tray update after writing ai.tab_filter_antigravity, got %d", got)
	}

	// 写入平台置顶轨迹键应立刻触发托盘刷新
	callTraceWrite(`{"requestId":"r3","method":"trace.writeBatch","params":{"updates":{"ai.current_first_antigravity":"false"}}}`)
	if got := trayUpdateCount.Load(); got != 2 {
		t.Fatalf("expected 2 tray updates after writing ai.current_first_antigravity, got %d", got)
	}
}

type mockTaskbarMonitorHost struct {
	selectedPlatform string
	onSelected       func(string)
}

func (m *mockTaskbarMonitorHost) State() contract.TaskbarMonitorState {
	return contract.TaskbarMonitorState{}
}
func (m *mockTaskbarMonitorHost) ApplyConfig(cfg contract.TaskbarMonitorConfig) (contract.TaskbarMonitorState, error) {
	return contract.TaskbarMonitorState{Config: cfg}, nil
}
func (m *mockTaskbarMonitorHost) NotifyNativeReady()                           {}
func (m *mockTaskbarMonitorHost) PushSample(contract.SystemMetricsSample)      {}
func (m *mockTaskbarMonitorHost) PushAIQuota(contract.TaskbarAIQuotaSnapshot)  {}
func (m *mockTaskbarMonitorHost) SelectPlatform(platform string)               { m.selectedPlatform = platform }
func (m *mockTaskbarMonitorHost) SetPlatformSelectedCallback(fn func(string))  { m.onSelected = fn }
func (m *mockTaskbarMonitorHost) SetConfigChangedCallback(func(contract.TaskbarMonitorConfig)) {}
func (m *mockTaskbarMonitorHost) SetOpenSettingsCallback(func())               {}
func (m *mockTaskbarMonitorHost) SetQuotaMenuProvider(func() contract.TrayContribution) {}
func (m *mockTaskbarMonitorHost) SetTrayActionHandler(func(string))            {}
func (m *mockTaskbarMonitorHost) SetOpenPopoverCallback(func(contract.TaskbarAnchorRect, contract.TaskbarPopoverTarget)) {
}
func (m *mockTaskbarMonitorHost) Close() {}

func TestTaskbarActivePlatformPersistenceColdRestartAndWebdavReplace(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "motehalo-data")
	host1 := &mockTaskbarMonitorHost{}
	g1, err := NewRuntimeGraph(Config{
		CustomDataRoot:     dataRoot,
		ListenAddr:         "127.0.0.1:0",
		SessionToken:       "tok-1",
		RequireToken:       true,
		TaskbarMonitorHost: host1,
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

	// 1. 切换任务栏浮窗平台至 antigravity，并写入本机私有路径 + 便携轨迹
	postRPC(g1.RPCServer.BaseURL(), "tok-1", `{"requestId":"p1","method":"ai.setTaskbarPopoverPlatform","params":{"platform":"antigravity"}}`)
	if host1.selectedPlatform != "antigravity" {
		t.Fatalf("expected taskbar host selected antigravity, got %q", host1.selectedPlatform)
	}
	if got := g1.Store.ReadTrace("ai.taskbar_active_platform"); got != "antigravity" {
		t.Fatalf("expected ai.taskbar_active_platform persisted as antigravity, got %q", got)
	}
	_, _ = g1.Store.WriteTraceBatch(context.Background(), map[string]string{
		"shell.last_file_dir":           `D:\LocalOnly`,
		"systools.unlocker_last_path":   `C:\Locked.txt`,
		"ai.launch_dialog_workdir_codex": `D:\WorkRepo`,
		"systools.net_active_tab":       "ports",
	}, time.Now().UnixMilli())

	// 导出 WebDAV 便携数据：必须包含 ai.taskbar_active_platform 与便携轨迹，绝不含本机路径
	portable, _, err := g1.newWebdavDataPort().CollectPortableData()
	if err != nil {
		t.Fatalf("CollectPortableData failed: %v", err)
	}
	if portable.Trace["ai.taskbar_active_platform"] != "antigravity" || portable.Trace["systools.net_active_tab"] != "ports" {
		t.Fatalf("expected portable trace keys present, got %#v", portable.Trace)
	}
	for _, localOnly := range []string{"shell.last_file_dir", "systools.unlocker_last_path", "ai.launch_dialog_workdir_codex"} {
		if _, leaked := portable.Trace[localOnly]; leaked {
			t.Fatalf("machine-local path key %q leaked into WebDAV portable data", localOnly)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	_ = g1.Shutdown(shutdownCtx)
	cancel()

	// 2. 冷重启 RuntimeGraph：任务栏宿主必须自动回放 antigravity，绝不回落 codex
	host2 := &mockTaskbarMonitorHost{}
	g2, err := NewRuntimeGraph(Config{
		CustomDataRoot:     dataRoot,
		ListenAddr:         "127.0.0.1:0",
		SessionToken:       "tok-2",
		RequireToken:       true,
		TaskbarMonitorHost: host2,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph 2 failed: %v", err)
	}
	defer func() {
		ctx, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		_ = g2.Shutdown(ctx)
	}()
	if host2.selectedPlatform != "antigravity" {
		t.Fatalf("expected cold restart to replay antigravity to TaskbarMonitorHost, got %q", host2.selectedPlatform)
	}

	// 3. 修改当前状态并添加多余动态键，然后以 WebDAV replace 还原：必须恢复 antigravity、清除多余动态键、保留本机路径
	_, _ = g2.Store.WriteTraceBatch(context.Background(), map[string]string{
		"ai.taskbar_active_platform": "codex",
		"ai.tab_filter_stale":        `{"sortBy":"recent"}`,
	}, time.Now().UnixMilli())
	host2.SelectPlatform("codex")
	if _, err = g2.newWebdavDataPort().ApplyPortableData(context.Background(), portable, "replace"); err != nil {
		t.Fatalf("ApplyPortableData(replace) failed: %v", err)
	}
	if host2.selectedPlatform != "antigravity" {
		t.Fatalf("expected WebDAV replace restore to sync TaskbarMonitorHost to antigravity, got %q", host2.selectedPlatform)
	}
	if g2.Store.ReadTrace("shell.last_file_dir") != `D:\LocalOnly` {
		t.Fatalf("expected machine-local shell.last_file_dir preserved after replace, got %q", g2.Store.ReadTrace("shell.last_file_dir"))
	}
	if got := g2.Store.ReadTrace("ai.tab_filter_stale"); got != "" {
		t.Fatalf("expected stale dynamic key cleared after replace, got %q", got)
	}
}

func TestAITrayFilterAndRecommendationParity(t *testing.T) {
	ov := spi.OverviewSnapshot{
		Platforms: []spi.OverviewPlatformCard{
			{
				Descriptor: spi.PlatformDescriptor{ID: "codex", DisplayName: "Codex", ShortName: "CX"},
				Summary:    spi.PlatformSummary{Platform: "codex", Total: 3},
				Accounts: []spi.AccountProjection{
					{ID: "c-active", Platform: "codex", Title: "active@example.com", TierKey: "TEAM", Health: "healthy", Score: 71, PrimaryMetric: "71%", CanSwitch: true},
					{ID: "c-team", Platform: "codex", Title: "team-best@example.com", TierKey: "TEAM", Health: "healthy", Score: 85, PrimaryMetric: "85%", CanSwitch: true},
					{ID: "c-free", Platform: "codex", Title: "free-100@example.com", TierKey: "FREE", Health: "healthy", Score: 100, PrimaryMetric: "100%", CanSwitch: true},
				},
				ActiveAccountID: "c-active",
			},
			{
				Descriptor: spi.PlatformDescriptor{ID: "antigravity", DisplayName: "Antigravity", ShortName: "AG"},
				Summary:    spi.PlatformSummary{Platform: "antigravity", Total: 2},
				Accounts: []spi.AccountProjection{
					{ID: "ag-other", Platform: "antigravity", Title: "other@gmail.com", TierKey: "ULTRA", Health: "healthy", Score: 99, PrimaryMetric: "99%", CanSwitch: true, SearchHaystack: "other@gmail.com"},
					{ID: "ag-paid", Platform: "antigravity", Title: "paid@gmail.com", TierKey: "PRO", Health: "healthy", Score: 90, PrimaryMetric: "90%", CanSwitch: true, SearchHaystack: "paid@gmail.com 付费"},
				},
				ActiveAccountID: "ag-other",
			},
		},
	}

	contrib := tray.BuildTrayContribution(ov, map[string]string{
		"codex":       `{"tierFilters":["TEAM"]}`,
		"antigravity": `{"query":"付费"}`,
	})
	var codexGroup, agGroup *contract.TrayMenuItemSpec
	for i := range contrib.Items {
		switch contrib.Items[i].ID {
		case "tray_group_codex":
			codexGroup = &contrib.Items[i]
		case "tray_group_antigravity":
			agGroup = &contrib.Items[i]
		}
	}
	if codexGroup == nil || agGroup == nil {
		t.Fatalf("missing platform tray groups: %+v", contrib.Items)
	}
	for _, sub := range codexGroup.Submenu {
		if strings.Contains(sub.Label, "free-100@example.com") {
			t.Fatalf("filtered-out FREE account leaked into tray: %+v", sub)
		}
	}
	foundPaid := false
	for _, sub := range agGroup.Submenu {
		if sub.ID == "tray_antigravity_ag-paid" && strings.Contains(sub.Label, "paid") {
			foundPaid = true
		}
		if sub.ID == "tray_antigravity_ag-other" {
			t.Fatalf("filtered-out account leaked into antigravity tray submenu: %+v", sub)
		}
	}
	if !foundPaid {
		t.Fatalf("expected filtered paid account in antigravity tray submenu: %+v", agGroup.Submenu)
	}
}
