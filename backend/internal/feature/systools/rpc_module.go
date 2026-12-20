package systools

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/systools/radar"
)

// Contract 返回「系统工具」独立业务模块的自治契约清单。
func Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:               "systools",
		RPCPrefixes:      []string{"systools."},
		FrontendPkg:      "feature/systools-ui",
		TraceConstPrefix: "SysTools",
		TSImports: []string{
			`import type {`,
			`  ContextMenuStatus,`,
			`  EnvSnapshot,`,
			`  HostsSnapshot,`,
			`  LatencyProbeReport,`,
			`  MemoryTrimResult,`,
			`  NetworkRadarSnapshot,`,
			`  PerfRadarSnapshot,`,
			`  SystemMetricsSample,`,
			`  SystemProxyStatus,`,
			`  TaskbarAIQuotaSnapshot,`,
			`  TaskbarMonitorConfig,`,
			`  TaskbarMonitorSnapshot,`,
			`  TaskbarMonitorState,`,
			`  UnlockerActionResult,`,
			`  UnlockerScanResult,`,
			`} from "../types";`,
		},
		Trace: &contract.TraceNamespace{
			Prefix: "systools",
			Defaults: map[string]string{
				"systools.active_tool":           "taskbar-monitor",
				"systools.unlocker_last_path":    "",
				"systools.unlocker_show_details": "false",
				"systools.ports_proto":           "ALL",
				"systools.ports_query":           "",
				"systools.ports_auto_refresh":    "false",
				"systools.env_query":             "",
				"systools.net_active_tab":        "conns",
				"systools.net_port_query":        "",
				"systools.perf_sort_by":          "mem",
				"systools.perf_expanded_group":   "",
			},
			NonPortableKeys: []string{
				"systools.unlocker_last_path",
			},
		},
		EventTopics: []contract.EventTopicEntry{
			{Topic: "systools.metrics", PayloadTS: "SystemMetricsSample"},
			{Topic: "systools.taskbarState", PayloadTS: "TaskbarMonitorState"},
			{Topic: "systools.taskbarQuota", PayloadTS: "TaskbarAIQuotaSnapshot"},
			{Topic: "systools.unlockerTarget", PayloadTS: "{ targetPath: string }"},
			{Topic: "systools.navigateTool", PayloadTS: "{ tool: string }"},
		},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "systools.taskbarStatus", ReqTS: "Record<string, never>", RespTS: "TaskbarMonitorSnapshot"},
			{Method: "systools.setTaskbarConfig", ReqTS: "TaskbarMonitorConfig | Record<string, unknown>", RespTS: "TaskbarMonitorState"},
			{Method: "systools.listNetworkAdapters", ReqTS: "Record<string, never>", RespTS: "{ adapters: unknown[] }"},
			{Method: "systools.contextMenuStatus", ReqTS: "Record<string, never>", RespTS: "ContextMenuStatus"},
			{Method: "systools.setContextMenu", ReqTS: "{ enabled: boolean }", RespTS: "ContextMenuStatus"},
			{Method: "systools.unlockerScan", ReqTS: "{ targetPath: string }", RespTS: "UnlockerScanResult"},
			{Method: "systools.unlockerAction", ReqTS: "Record<string, unknown>", RespTS: "UnlockerActionResult"},
			{Method: "systools.unlockerElevatedAction", ReqTS: "Record<string, unknown>", RespTS: "UnlockerActionResult"},
			{Method: "systools.openUnlockerWindow", ReqTS: "{ targetPath?: string }", RespTS: "{ ok: boolean }"},
			{Method: "systools.closeUnlockerWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
			{Method: "systools.revealInExplorer", ReqTS: "{ targetPath: string }", RespTS: "{ ok: boolean }"},
			{Method: "systools.listPorts", ReqTS: "Record<string, never>", RespTS: "{ ports: unknown[] }"},
			{Method: "systools.killProcess", ReqTS: "{ pid: number }", RespTS: "{ ok: boolean }"},
			{Method: "systools.hostsSnapshot", ReqTS: "Record<string, never>", RespTS: "HostsSnapshot", RespType: HostsSnapshot{}},
			{Method: "systools.upsertHostsProfile", ReqTS: "Record<string, unknown>", RespTS: "HostsSnapshot", RespType: HostsSnapshot{}},
			{Method: "systools.deleteHostsProfile", ReqTS: "{ id: string }", RespTS: "HostsSnapshot", RespType: HostsSnapshot{}},
			{Method: "systools.composeHosts", ReqTS: "Record<string, never>", RespTS: "{ content: string }"},
			{Method: "systools.applyHosts", ReqTS: "{ content: string }", RespTS: "{ message: string }"},
			{Method: "systools.flushDNS", ReqTS: "Record<string, never>", RespTS: "{ message: string }"},
			{Method: "systools.inspectEnv", ReqTS: "Record<string, never>", RespTS: "EnvSnapshot", RespType: EnvSnapshot{}},
			{Method: "systools.saveUserPath", ReqTS: "{ entries: string[] }", RespTS: "{ backupPath: string }"},
			{Method: "systools.upsertUserEnv", ReqTS: "{ key: string; value: string }", RespTS: "{ backupPath: string }"},
			{Method: "systools.deleteUserEnv", ReqTS: "{ key: string }", RespTS: "{ backupPath: string }"},
			{Method: "systools.netRadar", ReqTS: "Record<string, never>", RespTS: "NetworkRadarSnapshot"},
			{Method: "systools.setSystemProxy", ReqTS: "{ enabled: boolean }", RespTS: "SystemProxyStatus"},
			{Method: "systools.probeLatency", ReqTS: "Record<string, never>", RespTS: "LatencyProbeReport"},
			{Method: "systools.toggleHostsProfile", ReqTS: "{ id: string; enabled: boolean }", RespTS: "{ message: string; snapshot: HostsSnapshot }"},
			{Method: "systools.perfRadar", ReqTS: "{ sortBy?: string }", RespTS: "PerfRadarSnapshot"},
			{Method: "systools.trimMemory", ReqTS: "Record<string, never>", RespTS: "MemoryTrimResult"},
			{Method: "systools.openDrive", ReqTS: "{ drive: string }", RespTS: "{ ok: boolean }"},
			{Method: "systools.openTaskManager", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
			{Method: "systools.openMainTool", ReqTS: "{ tool?: string }", RespTS: "{ ok: boolean }"},
		},
	}
}

// RegisterRPC 自治注册系统工具模块全部 JSON-RPC 方法。
func (r *Runtime) RegisterRPC(reg contract.RPCRegistrar, deps RPCHostDeps) {
	r.BindHostDeps(deps)
	r.registerTaskbarAndUnlockerRPC(reg)
	r.registerPortsHostsAndEnvRPC(reg)
	r.registerRadarRPC(reg)
}

func (r *Runtime) registerTaskbarAndUnlockerRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("systools.taskbarStatus", func(_ context.Context, _ json.RawMessage) (any, error) {
		return r.TaskbarSnapshot(), nil
	})
	bind("systools.setTaskbarConfig", func(ctx context.Context, raw json.RawMessage) (any, error) {
		cfg, err := contract.DecodeParams[contract.TaskbarMonitorConfig](raw)
		if err != nil {
			return nil, err
		}
		return r.SetTaskbarConfig(ctx, cfg)
	})
	bind("systools.listNetworkAdapters", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"adapters": r.collector.ListAdapters()}, nil
	})
	bind("systools.contextMenuStatus", func(_ context.Context, _ json.RawMessage) (any, error) {
		return GetContextMenuStatus(), nil
	})
	bind("systools.setContextMenu", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Enabled bool `json:"enabled"` }](raw)
		if err != nil {
			return nil, err
		}
		return SetContextMenuEnabled(p.Enabled)
	})
	bind("systools.unlockerScan", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ TargetPath string `json:"targetPath"` }](raw)
		if err != nil {
			return nil, err
		}
		return ScanFileLocks(ctx, p.TargetPath)
	})
	bind("systools.unlockerAction", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[UnlockerActionRequest](raw)
		if err != nil {
			return nil, err
		}
		return ExecuteUnlockerAction(ctx, p)
	})
	bind("systools.unlockerElevatedAction", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[UnlockerActionRequest](raw)
		if err != nil {
			return nil, err
		}
		return RunElevatedUnlockerAction(ctx, r.paths.TempDir, p)
	})
	bind("systools.openUnlockerWindow", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ TargetPath string `json:"targetPath"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, r.OpenUnlockerWindow(p.TargetPath)
	})
	bind("systools.closeUnlockerWindow", func(_ context.Context, _ json.RawMessage) (any, error) {
		r.CloseUnlockerWindow()
		return map[string]any{"ok": true}, nil
	})
	bind("systools.revealInExplorer", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ TargetPath string `json:"targetPath"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, RevealPathInExplorer(ctx, p.TargetPath)
	})
}

func (r *Runtime) registerPortsHostsAndEnvRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("systools.listPorts", func(ctx context.Context, _ json.RawMessage) (any, error) {
		list, err := r.ListListeningPorts(ctx)
		if list == nil {
			list = []PortEntry{}
		}
		return map[string]any{"ports": list}, err
	})
	bind("systools.killProcess", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ PID int `json:"pid"` }](raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, r.KillProcessByPID(ctx, p.PID)
	})
	bind("systools.hostsSnapshot", func(_ context.Context, _ json.RawMessage) (any, error) {
		return r.HostsSnapshot(), nil
	})
	bind("systools.upsertHostsProfile", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[HostsProfile](raw)
		if err != nil {
			return nil, err
		}
		return r.UpsertHostsProfile(ctx, p)
	})
	bind("systools.deleteHostsProfile", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ ID string `json:"id"` }](raw)
		if err != nil {
			return nil, err
		}
		return r.DeleteHostsProfile(ctx, p.ID)
	})
	bind("systools.composeHosts", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"content": r.ComposeEnabledHosts()}, nil
	})
	bind("systools.applyHosts", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Content string `json:"content"` }](raw)
		if err != nil {
			return nil, err
		}
		msg, err := r.ApplyHostsContent(ctx, p.Content)
		return map[string]any{"message": msg}, err
	})
	bind("systools.flushDNS", func(ctx context.Context, _ json.RawMessage) (any, error) {
		msg, err := r.FlushDNS(ctx)
		return map[string]any{"message": msg}, err
	})
	bind("systools.inspectEnv", func(_ context.Context, _ json.RawMessage) (any, error) {
		return InspectEnvironment(), nil
	})
	bind("systools.saveUserPath", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Entries []string `json:"entries"` }](raw)
		if err != nil {
			return nil, err
		}
		bak, err := r.SaveUserPath(ctx, p.Entries)
		return map[string]any{"backupPath": bak}, err
	})
	bind("systools.upsertUserEnv", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}](raw)
		if err != nil {
			return nil, err
		}
		bak, err := r.UpsertUserEnvVar(ctx, p.Key, p.Value)
		return map[string]any{"backupPath": bak}, err
	})
	bind("systools.deleteUserEnv", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Key string `json:"key"` }](raw)
		if err != nil {
			return nil, err
		}
		bak, err := r.DeleteUserEnvVar(ctx, p.Key)
		return map[string]any{"backupPath": bak}, err
	})
}

func (r *Runtime) registerRadarRPC(reg contract.RPCRegistrar) {
	bind := reg.Register
	bind("systools.netRadar", func(_ context.Context, _ json.RawMessage) (any, error) {
		return r.NetworkRadarSnapshot(), nil
	})
	bind("systools.setSystemProxy", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Enabled bool `json:"enabled"` }](raw)
		if err != nil {
			return nil, err
		}
		return SetSystemProxyEnabled(p.Enabled, r.collector.ListAdapters())
	})
	bind("systools.probeLatency", func(ctx context.Context, _ json.RawMessage) (any, error) {
		r.mu.RLock()
		adapter := r.taskbarCfg.AdapterName
		r.mu.RUnlock()
		active := radar.ReadActiveAdapterDetail(adapter, r.collector.ListAdapters())
		return ProbeNetworkLatency(ctx, active.Gateway), nil
	})
	bind("systools.toggleHostsProfile", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		}](raw)
		if err != nil {
			return nil, err
		}
		msg, snap, err := r.ToggleHostsProfileAndApply(ctx, p.ID, p.Enabled)
		return map[string]any{"message": msg, "snapshot": snap}, err
	})
	bind("systools.perfRadar", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, _ := contract.DecodeParams[struct{ SortBy string `json:"sortBy"` }](raw)
		return r.PerfRadarSnapshot(p.SortBy), nil
	})
	bind("systools.trimMemory", func(_ context.Context, _ json.RawMessage) (any, error) {
		if runtime.GOOS != "windows" {
			return MemoryTrimResult{}, errors.New(i18n.T("systools.trimMemUnsupported"))
		}
		return TrimUserWorkingSets(), nil
	})
	bind("systools.openDrive", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct{ Drive string `json:"drive"` }](raw)
		if err != nil {
			return nil, err
		}
		r.HideTaskbarPopover()
		return map[string]any{"ok": true}, OpenDriveInExplorer(p.Drive)
	})
	bind("systools.openTaskManager", func(_ context.Context, _ json.RawMessage) (any, error) {
		r.HideTaskbarPopover()
		return map[string]any{"ok": true}, LaunchTaskManager()
	})
	bind("systools.openMainTool", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, _ := contract.DecodeParams[struct{ Tool string `json:"tool"` }](raw)
		return map[string]any{"ok": true}, r.OpenMainTool(p.Tool)
	})
}
