package systools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/systools/metrics"
)

func TestHostsMigrationAndTaskbarPersistence(t *testing.T) {
	dir := t.TempDir()
	paths, err := foundation.ResolveAppPaths(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 模拟老版本 sysgeek 存储的 Hosts 方案，验证 systools 自动无损迁移
	legacy := []HostsProfile{
		{ID: "hosts_legacy_1", Name: "本地开发", Content: "127.0.0.1 api.local", Enabled: true, UpdatedAt: 1000},
	}
	raw, _ := json.Marshal(legacy)
	if err = store.PutDocument(context.Background(), legacySysGeekNamespace, hostsProfilesKey, string(raw), 1000); err != nil {
		t.Fatal(err)
	}

	rt := NewRuntime(paths, store, nil, nil)
	defer func() { _ = rt.Shutdown(context.Background()) }()

	snap := rt.HostsSnapshot()
	if len(snap.Profiles) != 1 || snap.Profiles[0].Name != "本地开发" {
		t.Fatalf("expected migrated legacy hosts profile, got %+v", snap.Profiles)
	}

	// 验证任务栏配置持久化
	cfg := contract.DefaultTaskbarMonitorConfig()
	cfg.Enabled = true
	cfg.Style = "trio"
	cfg.Dock = "tray-left"
	cfg.OffsetX = 24
	if _, err = rt.SetTaskbarConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}

	rt2 := NewRuntime(paths, store, nil, nil)
	defer func() { _ = rt2.Shutdown(context.Background()) }()
	got := rt2.TaskbarState().Config
	if !got.Enabled || got.Dock != "tray-left" || got.OffsetX != 24 {
		t.Fatalf("taskbar config not persisted: %+v", got)
	}
	if contract.DefaultTaskbarMonitorConfig().AiQuotaMode != "compact" {
		t.Fatalf("expected default AiQuotaMode=compact, got %q", contract.DefaultTaskbarMonitorConfig().AiQuotaMode)
	}

	// 验证任务栏配置同步桥（保留本机非空网卡，应用其余全部配置）
	incoming := contract.DefaultTaskbarMonitorConfig()
	incoming.Enabled = true
	incoming.AiQuotaMode = "ring"
	incoming.OffsetX = 42
	if u, _ := rt2.DiffTaskbarConfig(incoming); u != 1 {
		t.Fatalf("expected DiffTaskbarConfig updated=1, got %d", u)
	}
	if err = rt2.ApplyTaskbarConfig(context.Background(), incoming, "merge"); err != nil {
		t.Fatalf("ApplyTaskbarConfig failed: %v", err)
	}
	afterSync := rt2.ExportTaskbarConfig()
	if afterSync.AiQuotaMode != "ring" || afterSync.OffsetX != 42 {
		t.Fatalf("expected synced taskbar config, got %+v", afterSync)
	}
}

func TestLiveMetricsSampling(t *testing.T) {
	c := metrics.NewCollector()
	_ = c.Sample("")
	time.Sleep(220 * time.Millisecond)
	s := c.Sample("")
	if s.TimestampMs <= 0 {
		t.Fatalf("invalid timestamp: %+v", s)
	}
	if runtime.GOOS == "windows" {
		if s.MemTotalMB == 0 || s.MemPercent <= 0 {
			t.Fatalf("expected real Windows memory stats, got %+v", s)
		}
		if len(c.ListAdapters()) == 0 {
			t.Fatalf("expected at least one network adapter on Windows")
		}
	}
}
