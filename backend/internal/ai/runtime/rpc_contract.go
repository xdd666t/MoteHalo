package runtime

import (
	"motehalo/backend/internal/ai/runtime/accountdetail"
	"motehalo/backend/internal/ai/runtime/climanage"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func coreTSImports() []string {
	return []string{
		`import type { AccountDetailView, AccountUsagePref, AutoBackupEntry, AutoSwitchDryRunResult, CheckinLogRecord, CheckinState, CLIStatusItem, DeviceFingerprintProfile, ExportRequest, ExportResult, ExternalDriftEvent, GlobalAISettings, ImportCommitResult, ImportPreviewResult, InstancePreflightReport, ManagedInstance, OAuthSessionView, OverviewSnapshot, PlatformQuotaStrategyEntry, PlatformSnapshot, PricingState, ProgressEvent, ProxyBindingConfig, ProxyProbeResult, ProxyProfileView, RecycledAccountView, SwitchHistoryEntry, SwitchOptions, SwitchResult, UsageDashboardResult, UsageEventsPage, UsageRecoveryRunResult, UsageRecoveryStatus, UsageSummariesResponse, WakeupHistoryEntry, WakeupTask, WeeklyBudgetHistoryResult } from "../types";`,
	}
}

func coreAccountAndClientRPCs() []contract.RPCSchemaEntry {
	return []contract.RPCSchemaEntry{
		{Method: "ai.getOverview", ReqTS: "Record<string, never>", RespTS: "OverviewSnapshot", RespType: spi.OverviewSnapshot{}},
		{Method: "ai.getPlatformSnapshot", ReqTS: "{ platform: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.reconcileAll", ReqTS: "Record<string, never>", RespTS: "OverviewSnapshot", RespType: spi.OverviewSnapshot{}},
		{Method: "ai.reconcilePlatform", ReqTS: "{ platform: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.importLocal", ReqTS: "{ platform: string; target?: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.importAllLocal", ReqTS: "Record<string, never>", RespTS: "{ importedCount: number; overview: OverviewSnapshot }"},
		{Method: "ai.switchAccount", ReqTS: "SwitchOptions", RespTS: "SwitchResult", ReqType: spi.SwitchOptions{}, RespType: spi.SwitchResult{}},
		{Method: "ai.refreshAccount", ReqTS: "{ platform: string; id: string; force?: boolean }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.refreshAll", ReqTS: "{ scope?: string; force?: boolean; visibleKeys?: readonly string[]; priorityKeys?: readonly string[] }", RespTS: "{ taskId: string }"},
		{Method: "ai.cancelTask", ReqTS: "{ taskId: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.refreshActiveOnForeground", ReqTS: "{ scope?: string }", RespTS: "{ refreshed: number }"},
		{Method: "ai.recomputeLiveQuota", ReqTS: "{ platform?: string }", RespTS: "{ changedPlatforms: string[] }"},
		{Method: "ai.batchRefresh", ReqTS: "{ platform: string; ids: readonly string[]; force?: boolean }", RespTS: "{ taskId: string }"},
		{Method: "ai.deleteAccounts", ReqTS: "{ platform: string; ids: readonly string[] }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.reorderAccounts", ReqTS: "{ platform: string; orderedIds: readonly string[] }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.updateAccountMeta", ReqTS: "{ platform: string; id: string; groupId?: string; tags?: readonly string[]; notes?: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.batchUpdateTags", ReqTS: "{ platform: string; ids: readonly string[]; tags: readonly string[]; mode: 'add' | 'remove' | 'replace' }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.batchAssignGroup", ReqTS: "{ platform: string; ids: readonly string[]; groupId: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.stopClient", ReqTS: "{ platform: string; target?: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.launchClient", ReqTS: "{ platform: string; target?: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.restartClient", ReqTS: "{ platform: string; target?: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.startOAuth", ReqTS: "{ platform: string; mode?: string; reauthAccountId?: string; extra?: Record<string, unknown> }", RespTS: "OAuthSessionView", RespType: spi.OAuthSessionView{}},
		{Method: "ai.submitOAuthCallback", ReqTS: "{ platform: string; loginId: string; callbackUrl: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.cancelOAuth", ReqTS: "{ loginId?: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.getCheckinStatus", ReqTS: "{ platform: string; id: string }", RespTS: "CheckinState", RespType: spi.CheckinState{}},
		{Method: "ai.performCheckin", ReqTS: "{ platform: string; id: string }", RespTS: "{ state: CheckinState; snapshot: PlatformSnapshot }"},
		{Method: "ai.performCheckinAll", ReqTS: "{ platform: string; trigger?: string }", RespTS: "{ log: CheckinLogRecord; snapshot: PlatformSnapshot }"},
		{Method: "ai.listCheckinLogs", ReqTS: "{ platform: string }", RespTS: "CheckinLogRecord[]", RespType: []spi.CheckinLogRecord{}},
		{Method: "ai.clearCheckinLogs", ReqTS: "{ platform: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.upsertGroup", ReqTS: "{ platform: string; id?: string; name: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.deleteGroup", ReqTS: "{ platform: string; id: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.upsertTag", ReqTS: "{ platform: string; id?: string; name: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.deleteTag", ReqTS: "{ platform: string; id: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
	}
}

func coreInfraAndTransferRPCs() []contract.RPCSchemaEntry {
	return []contract.RPCSchemaEntry{
		{Method: "ai.listRecycled", ReqTS: "{ platform?: string }", RespTS: "RecycledAccountView[]", RespType: []spi.RecycledAccountView{}},
		{Method: "ai.restoreRecycled", ReqTS: "{ recycleId: string }", RespTS: "{ platform: string; accountId: string }"},
		{Method: "ai.purgeRecycled", ReqTS: "{ recycleIds: readonly string[] }", RespTS: "RecycledAccountView[]", RespType: []spi.RecycledAccountView{}},
		{Method: "ai.emptyRecycleBin", ReqTS: "{ platform?: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.exportRecycled", ReqTS: "{ recycleIds: readonly string[]; passphrase: string }", RespTS: "{ content: string; encrypted: boolean }"},
		{Method: "ai.listSwitchHistory", ReqTS: "{ platform?: string }", RespTS: "SwitchHistoryEntry[]", RespType: []spi.SwitchHistoryEntry{}},
		{Method: "ai.rollbackSwitch", ReqTS: "{ snapshotId: string }", RespTS: "{ ok: boolean; warnings?: readonly string[] }"},
		{Method: "ai.getGlobalSettings", ReqTS: "Record<string, never>", RespTS: "GlobalAISettings", RespType: spi.GlobalAISettings{}},
		{Method: "ai.updateGlobalSettings", ReqTS: "GlobalAISettings", RespTS: "GlobalAISettings", ReqType: spi.GlobalAISettings{}, RespType: spi.GlobalAISettings{}},
		{Method: "ai.updatePlatformQuotaStrategy", ReqTS: "{ platform: string; entry?: PlatformQuotaStrategyEntry; pricingMode?: string; displayCurrency?: string }", RespTS: "GlobalAISettings", RespType: spi.GlobalAISettings{}},
		{Method: "ai.getPlatformSettings", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
		{Method: "ai.updatePlatformSettings", ReqTS: "{ platform: string; settings: Record<string, unknown> }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.dryRunAutoSwitch", ReqTS: "{ platform: string }", RespTS: "AutoSwitchDryRunResult", RespType: spi.AutoSwitchDryRunResult{}},
		{Method: "ai.resetAutoSwitchGuard", ReqTS: "{ platform: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.upsertWakeupTask", ReqTS: "Partial<WakeupTask>", RespTS: "WakeupTask", ReqType: spi.WakeupTask{}, RespType: spi.WakeupTask{}},
		{Method: "ai.deleteWakeupTask", ReqTS: "{ platform: string; id: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.runWakeupTaskNow", ReqTS: "{ id: string }", RespTS: "WakeupHistoryEntry", RespType: spi.WakeupHistoryEntry{}},
		{Method: "ai.listWakeupHistory", ReqTS: "{ platform?: string }", RespTS: "WakeupHistoryEntry[]", RespType: []spi.WakeupHistoryEntry{}},
		{Method: "ai.listProxyProfiles", ReqTS: "Record<string, never>", RespTS: "ProxyProfileView[]", RespType: []spi.ProxyProfileView{}},
		{Method: "ai.upsertProxyProfile", ReqTS: "object", RespTS: "ProxyProfileView", RespType: spi.ProxyProfileView{}},
		{Method: "ai.deleteProxyProfile", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.setAccountProxy", ReqTS: "{ platform: string; accountId: string; binding: ProxyBindingConfig }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.setPlatformProxy", ReqTS: "{ platform: string; binding: ProxyBindingConfig }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.probeProxyProfile", ReqTS: "{ id: string }", RespTS: "ProxyProbeResult", RespType: spi.ProxyProbeResult{}},
		{Method: "ai.probeAllProxies", ReqTS: "Record<string, never>", RespTS: "Record<string, ProxyProbeResult>"},
		{Method: "ai.probeProxyBinding", ReqTS: "{ binding: ProxyBindingConfig; platform?: string; bindAccountId?: string }", RespTS: "ProxyProbeResult", RespType: spi.ProxyProbeResult{}},
		{Method: "ai.listFingerprintProfiles", ReqTS: "Record<string, never>", RespTS: "DeviceFingerprintProfile[]", RespType: []spi.DeviceFingerprintProfile{}},
		{Method: "ai.generateFingerprint", ReqTS: "{ name?: string; platformHint?: string }", RespTS: "DeviceFingerprintProfile", RespType: spi.DeviceFingerprintProfile{}},
		{Method: "ai.captureHostFingerprint", ReqTS: "{ platform: string; name?: string }", RespTS: "DeviceFingerprintProfile", RespType: spi.DeviceFingerprintProfile{}},
		{Method: "ai.upsertFingerprint", ReqTS: "object", RespTS: "DeviceFingerprintProfile", RespType: spi.DeviceFingerprintProfile{}},
		{Method: "ai.deleteFingerprint", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.setAccountFingerprint", ReqTS: "{ platform: string; accountId: string; profileId: string }", RespTS: "PlatformSnapshot", RespType: spi.PlatformSnapshot{}},
		{Method: "ai.listInstances", ReqTS: "{ platform?: string }", RespTS: "ManagedInstance[]", RespType: []spi.ManagedInstance{}},
		{Method: "ai.upsertInstance", ReqTS: "object", RespTS: "ManagedInstance", RespType: spi.ManagedInstance{}},
		{Method: "ai.deleteInstance", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.cloneInstance", ReqTS: "{ id: string; name?: string }", RespTS: "ManagedInstance", RespType: spi.ManagedInstance{}},
		{Method: "ai.resetInstanceProfile", ReqTS: "{ id: string; preserveEditorPrefs?: boolean }", RespTS: "{ ok: boolean }"},
		{Method: "ai.preflightInstance", ReqTS: "{ id: string; probeNetwork?: boolean }", RespTS: "InstancePreflightReport", RespType: spi.InstancePreflightReport{}},
		{Method: "ai.startInstance", ReqTS: "{ id: string; unboundBootstrap?: boolean }", RespTS: "ManagedInstance", RespType: spi.ManagedInstance{}},
		{Method: "ai.stopInstance", ReqTS: "{ id: string; force?: boolean }", RespTS: "{ ok: boolean }"},
		{Method: "ai.stopAllInstances", ReqTS: "{ platform?: string; force?: boolean }", RespTS: "{ stopped: number }"},
		{Method: "ai.focusInstance", ReqTS: "{ id: string }", RespTS: "{ focused: boolean }"},
		{Method: "ai.exportData", ReqTS: "ExportRequest", RespTS: "ExportResult", ReqType: spi.ExportRequest{}, RespType: spi.ExportResult{}},
		{Method: "ai.previewImport", ReqTS: "{ filePaths?: readonly string[]; fileName?: string; fileBytesBase64?: string; files?: readonly { fileName: string; fileBytesBase64: string }[]; rawText?: string; platformHint?: string; passphrase?: string }", RespTS: "ImportPreviewResult", RespType: spi.ImportPreviewResult{}},
		{Method: "ai.importTokens", ReqTS: "{ platform?: string; rawText: string; partitionKey?: string; passphrase?: string; forcePlatform?: boolean; refreshAfter?: boolean }", RespTS: "ImportCommitResult", RespType: spi.ImportCommitResult{}},
		{Method: "ai.commitImport", ReqTS: "{ previewId: string; platforms?: readonly string[]; importGroups?: boolean; refreshAfter?: boolean }", RespTS: "ImportCommitResult", RespType: spi.ImportCommitResult{}},
		{Method: "ai.listBackups", ReqTS: "Record<string, never>", RespTS: "{ backupDir: string; items: AutoBackupEntry[] }"},
		{Method: "ai.createBackup", ReqTS: "{ format?: string; passphrase?: string }", RespTS: "AutoBackupEntry", RespType: spi.AutoBackupEntry{}},
		{Method: "ai.deleteBackup", ReqTS: "{ fileName: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.cleanupBackups", ReqTS: "Record<string, never>", RespTS: "{ removed: number }"},
		{Method: "ai.openBackupDir", ReqTS: "Record<string, never>", RespTS: "{ dir: string; ok: boolean }"},
	}
}

func coreUsageAndWindowRPCs() []contract.RPCSchemaEntry {
	return []contract.RPCSchemaEntry{
		{Method: "ai.getUsageSummaries", ReqTS: "{ platform: string; forceScan?: boolean }", RespTS: "UsageSummariesResponse", RespType: spi.UsageSummariesResponse{}},
		{Method: "ai.getUsageDashboard", ReqTS: "{ platform: string; preset?: string; accountKey?: string; modelFilter?: string; forceScan?: boolean }", RespTS: "UsageDashboardResult", RespType: spi.UsageDashboardResult{}},
		{Method: "ai.getUsageEvents", ReqTS: "{ platform: string; errorsOnly?: boolean; query?: string; accountKey?: string; model?: string; modelGroup?: string; status?: string; offset?: number; limit?: number; forceScan?: boolean }", RespTS: "UsageEventsPage", RespType: spi.UsageEventsPage{}},
		{Method: "ai.getUsagePricing", ReqTS: "{ platform: string }", RespTS: "PricingState", RespType: spi.PricingState{}},
		{Method: "ai.getWeeklyBudgetHistory", ReqTS: "{ platform: string; accountKey?: string }", RespTS: "WeeklyBudgetHistoryResult", RespType: spi.WeeklyBudgetHistoryResult{}},
		{Method: "ai.resetUsageCalibration", ReqTS: "{ platform: string; accountKey: string }", RespTS: "{ removed: number }"},
		{Method: "ai.refreshUsagePricing", ReqTS: "{ platform: string }", RespTS: "PricingState", RespType: spi.PricingState{}},
		{Method: "ai.triggerUsageScan", ReqTS: "{ platform: string; forceReparse?: boolean }", RespTS: "{ ok: boolean }"},
		{Method: "ai.getAccountUsagePref", ReqTS: "{ platform: string; accountKey: string }", RespTS: "AccountUsagePref", RespType: spi.AccountUsagePref{}},
		{Method: "ai.listAccountUsagePrefs", ReqTS: "{ platform: string }", RespTS: "{ platform: string; prefs: Record<string, AccountUsagePref> }"},
		{Method: "ai.setAccountUsagePref", ReqTS: "{ platform: string; accountKey: string; preset?: string; activeTab?: string; heatmapMetric?: string; modelFilter?: string; eventModel?: string; eventModelGroup?: string; eventStatus?: string }", RespTS: "AccountUsagePref", RespType: spi.AccountUsagePref{}},
		{Method: "ai.getUsageRecoveryStatus", ReqTS: "{ scope?: string }", RespTS: "UsageRecoveryStatus", RespType: spi.UsageRecoveryStatus{}},
		{Method: "ai.runUsageRecoveryScan", ReqTS: "{ scope?: string; mode?: 'incremental' | 'full'; forceReparse?: boolean }", RespTS: "UsageRecoveryRunResult", RespType: spi.UsageRecoveryRunResult{}},
		{Method: "ai.dismissUsageRecoveryPrompt", ReqTS: "{ fingerprint: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.assignUnattributedUsage", ReqTS: "{ platform: string; targetAccountKey: string }", RespTS: "UsageRecoveryRunResult", RespType: spi.UsageRecoveryRunResult{}},
		{Method: "ai.openUsageWindow", ReqTS: "{ platform: string; accountKey?: string; tab?: string }", RespTS: "{ standalone: boolean }"},
		{Method: "ai.closeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "ai.minimizeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "ai.maximizeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "ai.setTaskbarPopoverPlatform", ReqTS: "{ platform: string }", RespTS: "{ ok: boolean }"},
		{Method: "ai.focusMainWindow", ReqTS: "{ platform?: string }", RespTS: "{ ok: boolean }"},
	}
}

func coreEventTopics() []contract.EventTopicEntry {
	return []contract.EventTopicEntry{
		{Topic: "ai.overview.updated", PayloadTS: "OverviewSnapshot", PayloadType: spi.OverviewSnapshot{}},
		{Topic: "ai.platform.updated", PayloadTS: "PlatformSnapshot", PayloadType: spi.PlatformSnapshot{}},
		{Topic: "ai.progress", PayloadTS: "ProgressEvent", PayloadType: spi.ProgressEvent{}},
		{Topic: "ai.externalDrift", PayloadTS: "ExternalDriftEvent", PayloadType: spi.ExternalDriftEvent{}},
		{Topic: "ai.popoverPlatform", PayloadTS: "{ platform: string }"},
		{Topic: "ai.usageWindowTarget", PayloadTS: "{ platform: string; accountKey: string; tab: string }"},
		{Topic: "ai.usageUpdated", PayloadTS: "{ platform: string; updatedAtMs: number }"},
		{Topic: "ai.usagePrefsUpdated", PayloadTS: "AccountUsagePref", PayloadType: spi.AccountUsagePref{}},
		{Topic: "ai.usagePrefsReset", PayloadTS: "{ mode: string }"},
	}
}

func coreTraceNamespace() *contract.TraceNamespace {
	return &contract.TraceNamespace{
		Prefix: "ai",
		Defaults: map[string]string{
			"ai.taskbar_active_platform":    "",
			"ai.overview_search_query":      "",
			"ai.settings_active_tab":        "general",
			"ai.settings_checkin_platform":  "",
			"ai.refresh_strategy_platform":  "",
			"ai.backup_dialog_active_tab":   "export",
			"ai.backup_export_mode":         "encrypted",
			"ai.import_dialog_active_tab":   "file",
			"ai.instance_editor_active_tab": "basic",
			"ai.switch_history_platform":    "all",
			"ai.recycle_bin_platform":       "all",
			"ai.group_tag_manager_tab":      "groups",
			"ai.group_tag_manager_platform": "",
			"ai.cli_manager_expanded_ids":   "[]",
		},
		DynamicPrefixes: []string{
			"ai.tab_filter_",
			"ai.sub_tab_",
			"ai.view_mode_",
			"ai.current_first_",
			"ai.launch_dialog_mode_",
			"ai.launch_dialog_workdir_",
			"ai.automation_show_history_",
			"ai.automation_advanced_open_",
			"ai.refresh_strategy_tab_",
			"ai.usage_last_account_",
			"ai.usage_event_query_",
		},
		NonPortablePrefixes: []string{
			"ai.launch_dialog_workdir_",
		},
	}
}

// CoreContract 返回 AI 微内核平台无关的核心 RPC 契约、事件主题与 Trace 命名空间。
func CoreContract() contract.FeatureContract {
	rpcs := make([]contract.RPCSchemaEntry, 0, 114)
	rpcs = append(rpcs, coreAccountAndClientRPCs()...)
	rpcs = append(rpcs, accountdetail.RPCContracts()...)
	rpcs = append(rpcs, climanage.RPCContracts()...)
	rpcs = append(rpcs, coreInfraAndTransferRPCs()...)
	rpcs = append(rpcs, coreUsageAndWindowRPCs()...)
	return contract.FeatureContract{
		ID:               "ai",
		RPCPrefixes:      []string{"ai."},
		RPCSchemas:       rpcs,
		EventTopics:      coreEventTopics(),
		Trace:            coreTraceNamespace(),
		CORSHeaders:      []string{"X-MoteHalo-Import-Hint", "X-MoteHalo-Import-Passphrase", "X-MoteHalo-File-Name"},
		FrontendPkg:      "ai/sdk",
		TraceConstPrefix: "AI",
		TSImports:        coreTSImports(),
	}
}

// AllContracts 返回核心 AI 契约 + 所有声明了 spi.CustomRPCCapable 的平台自治契约列表。
func AllContracts(plugins []spi.PlatformPlugin) []contract.FeatureContract {
	out := []contract.FeatureContract{CoreContract()}
	for _, p := range plugins {
		if cp := spi.ResolveCapabilities(p).Meta.CustomRPC; cp != nil {
			out = append(out, cp.Contract())
		}
	}
	return out
}
