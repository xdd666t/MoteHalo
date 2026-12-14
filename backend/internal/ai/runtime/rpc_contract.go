package runtime

import (
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

// CoreContract 返回 AI 微内核平台无关的核心 RPC 契约、事件主题与 Trace 命名空间。
func CoreContract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          "ai",
		RPCPrefixes: []string{"ai."},
		RPCSchemas: []contract.RPCSchemaEntry{
			// 概览与分片快照
			{Method: "ai.getOverview", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
			{Method: "ai.getPlatformSnapshot", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.reconcileAll", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
			{Method: "ai.reconcilePlatform", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},

			// 账号核心操作（全部由 platform 路由至对应 spi.PlatformPlugin）
			{Method: "ai.importLocal", ReqTS: "{ platform: string; target?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.importAllLocal", ReqTS: "Record<string, never>", RespTS: "{ importedCount: number; overview: Record<string, unknown> }"},
			{Method: "ai.switchAccount", ReqTS: "{ platform: string; id: string; target?: string; workDir?: string; instanceId?: string; trigger?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.refreshAccount", ReqTS: "{ platform: string; id: string; force?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.refreshAll", ReqTS: "{ scope?: string; force?: boolean; visibleKeys?: string[]; priorityKeys?: string[] }", RespTS: "{ taskId: string }"},
			{Method: "ai.cancelTask", ReqTS: "{ taskId: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.refreshActiveOnForeground", ReqTS: "{ scope?: string }", RespTS: "{ refreshed: number }"},
			{Method: "ai.recomputeLiveQuota", ReqTS: "{ platform?: string }", RespTS: "{ changedPlatforms: string[] }"},
			{Method: "ai.batchRefresh", ReqTS: "{ platform: string; ids: string[]; force?: boolean }", RespTS: "{ taskId: string }"},
			{Method: "ai.deleteAccounts", ReqTS: "{ platform: string; ids: string[] }", RespTS: "Record<string, unknown>"},
			{Method: "ai.reorderAccounts", ReqTS: "{ platform: string; orderedIds: string[] }", RespTS: "Record<string, unknown>"},
			{Method: "ai.updateAccountMeta", ReqTS: "{ platform: string; id: string; groupId?: string; tags?: string[]; notes?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.batchUpdateTags", ReqTS: "{ platform: string; ids: string[]; tags: string[]; mode: 'add' | 'remove' | 'replace' }", RespTS: "Record<string, unknown>"},
			{Method: "ai.batchAssignGroup", ReqTS: "{ platform: string; ids: string[]; groupId: string }", RespTS: "Record<string, unknown>"},

			// 本机客户端探测与启停
			{Method: "ai.stopClient", ReqTS: "{ platform: string; target?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.launchClient", ReqTS: "{ platform: string; target?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.restartClient", ReqTS: "{ platform: string; target?: string }", RespTS: "Record<string, unknown>"},

			// OAuth 通用流程
			{Method: "ai.startOAuth", ReqTS: "{ platform: string; mode?: string; reauthAccountId?: string; extra?: Record<string, unknown> }", RespTS: "Record<string, unknown>"},
			{Method: "ai.submitOAuthCallback", ReqTS: "{ platform: string; loginId: string; callbackUrl: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.cancelOAuth", ReqTS: "{ loginId?: string }", RespTS: "{ ok: boolean }"},

			// 每日签到（委托 spi.CheckinCapable）
			{Method: "ai.getCheckinStatus", ReqTS: "{ platform: string; id: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.performCheckin", ReqTS: "{ platform: string; id: string }", RespTS: "{ state: Record<string, unknown>; snapshot: Record<string, unknown> }"},
			{Method: "ai.performCheckinAll", ReqTS: "{ platform: string; trigger?: string }", RespTS: "{ log: Record<string, unknown>; snapshot: Record<string, unknown> }"},
			{Method: "ai.listCheckinLogs", ReqTS: "{ platform: string }", RespTS: "unknown[]"},
			{Method: "ai.clearCheckinLogs", ReqTS: "{ platform: string }", RespTS: "{ ok: boolean }"},

			// 分组与标签
			{Method: "ai.upsertGroup", ReqTS: "{ platform: string; id?: string; name: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteGroup", ReqTS: "{ platform: string; id: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.upsertTag", ReqTS: "{ platform: string; id?: string; name: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteTag", ReqTS: "{ platform: string; id: string }", RespTS: "Record<string, unknown>"},

			// 回收站与切号历史回滚
			{Method: "ai.listRecycled", ReqTS: "{ platform?: string }", RespTS: "unknown[]"},
			{Method: "ai.restoreRecycled", ReqTS: "{ recycleId: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.purgeRecycled", ReqTS: "{ recycleIds: string[] }", RespTS: "unknown[]"},
			{Method: "ai.emptyRecycleBin", ReqTS: "{ platform?: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.exportRecycled", ReqTS: "{ recycleIds: string[]; passphrase: string }", RespTS: "{ content: string; encrypted: boolean }"},
			{Method: "ai.listSwitchHistory", ReqTS: "{ platform?: string }", RespTS: "unknown[]"},
			{Method: "ai.rollbackSwitch", ReqTS: "{ snapshotId: string }", RespTS: "Record<string, unknown>"},

			// 全局与单平台设置
			{Method: "ai.getGlobalSettings", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
			{Method: "ai.updateGlobalSettings", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.updatePlatformQuotaStrategy", ReqTS: "{ platform: string; entry?: Record<string, unknown>; pricingMode?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getPlatformSettings", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.updatePlatformSettings", ReqTS: "{ platform: string; settings: Record<string, unknown> }", RespTS: "Record<string, unknown>"},
			{Method: "ai.dryRunAutoSwitch", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},

			// 定时唤醒
			{Method: "ai.upsertWakeupTask", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteWakeupTask", ReqTS: "{ platform: string; id: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.runWakeupTaskNow", ReqTS: "{ id: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.listWakeupHistory", ReqTS: "{ platform?: string }", RespTS: "unknown[]"},

			// 代理池
			{Method: "ai.listProxyProfiles", ReqTS: "Record<string, never>", RespTS: "unknown[]"},
			{Method: "ai.upsertProxyProfile", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteProxyProfile", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.setAccountProxy", ReqTS: "{ platform: string; accountId: string; binding: Record<string, unknown> }", RespTS: "Record<string, unknown>"},
			{Method: "ai.setPlatformProxy", ReqTS: "{ platform: string; binding: Record<string, unknown> }", RespTS: "Record<string, unknown>"},
			{Method: "ai.probeProxyProfile", ReqTS: "{ id: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.probeAllProxies", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
			{Method: "ai.probeProxyBinding", ReqTS: "{ binding: Record<string, unknown>; platform?: string; bindAccountId?: string }", RespTS: "Record<string, unknown>"},

			// 设备指纹库
			{Method: "ai.listFingerprintProfiles", ReqTS: "Record<string, never>", RespTS: "unknown[]"},
			{Method: "ai.generateFingerprint", ReqTS: "{ name?: string; platformHint?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.captureHostFingerprint", ReqTS: "{ platform: string; name?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.upsertFingerprint", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteFingerprint", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.setAccountFingerprint", ReqTS: "{ platform: string; accountId: string; profileId: string }", RespTS: "Record<string, unknown>"},

			// 独立多开实例
			{Method: "ai.listInstances", ReqTS: "{ platform?: string }", RespTS: "unknown[]"},
			{Method: "ai.upsertInstance", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteInstance", ReqTS: "{ id: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.cloneInstance", ReqTS: "{ id: string; name?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.resetInstanceProfile", ReqTS: "{ id: string; preserveEditorPrefs?: boolean }", RespTS: "{ ok: boolean }"},
			{Method: "ai.preflightInstance", ReqTS: "{ id: string; probeNetwork?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.startInstance", ReqTS: "{ id: string; unboundBootstrap?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.stopInstance", ReqTS: "{ id: string; force?: boolean }", RespTS: "{ ok: boolean }"},
			{Method: "ai.stopAllInstances", ReqTS: "{ platform?: string; force?: boolean }", RespTS: "{ stopped: number }"},
			{Method: "ai.focusInstance", ReqTS: "{ id: string }", RespTS: "{ focused: boolean }"},

			// 导出、导入与定时加密备份
			{Method: "ai.exportData", ReqTS: "Record<string, unknown>", RespTS: "Record<string, unknown>"},
			{Method: "ai.previewImport", ReqTS: "{ filePaths?: string[]; fileName?: string; fileBytesBase64?: string; rawText?: string; platformHint?: string; passphrase?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.importTokens", ReqTS: "{ platform?: string; rawText: string; partitionKey?: string; passphrase?: string; forcePlatform?: boolean; refreshAfter?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.commitImport", ReqTS: "{ previewId: string; platforms?: string[]; importGroups?: boolean; refreshAfter?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.listBackups", ReqTS: "Record<string, never>", RespTS: "{ backupDir: string; items: unknown[] }"},
			{Method: "ai.createBackup", ReqTS: "{ format?: string; passphrase?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.deleteBackup", ReqTS: "{ fileName: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.cleanupBackups", ReqTS: "Record<string, never>", RespTS: "{ removed: number }"},
			{Method: "ai.openBackupDir", ReqTS: "Record<string, never>", RespTS: "{ dir: string; ok: boolean }"},

			// 全平台统一用量统计引擎与独立弹窗
			{Method: "ai.getUsageSummaries", ReqTS: "{ platform: string; forceScan?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getUsageDashboard", ReqTS: "{ platform: string; preset?: string; accountKey?: string; modelFilter?: string; forceScan?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getUsageEvents", ReqTS: "{ platform: string; errorsOnly?: boolean; query?: string; accountKey?: string; model?: string; modelGroup?: string; status?: string; offset?: number; limit?: number; forceScan?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getUsagePricing", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getWeeklyBudgetHistory", ReqTS: "{ platform: string; accountKey?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.resetUsageCalibration", ReqTS: "{ platform: string; accountKey: string }", RespTS: "{ removed: number }"},
			{Method: "ai.refreshUsagePricing", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.triggerUsageScan", ReqTS: "{ platform: string; forceReparse?: boolean }", RespTS: "{ ok: boolean }"},
			{Method: "ai.getAccountUsagePref", ReqTS: "{ platform: string; accountKey: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.listAccountUsagePrefs", ReqTS: "{ platform: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.setAccountUsagePref", ReqTS: "{ platform: string; accountKey: string; preset?: string; activeTab?: string; heatmapMetric?: string; modelFilter?: string; eventModel?: string; eventModelGroup?: string; eventStatus?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.getUsageRecoveryStatus", ReqTS: "{ scope?: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.runUsageRecoveryScan", ReqTS: "{ scope?: string; mode?: 'incremental' | 'full'; forceReparse?: boolean }", RespTS: "Record<string, unknown>"},
			{Method: "ai.dismissUsageRecoveryPrompt", ReqTS: "{ fingerprint: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.assignUnattributedUsage", ReqTS: "{ platform: string; targetAccountKey: string }", RespTS: "Record<string, unknown>"},
			{Method: "ai.openUsageWindow", ReqTS: "{ platform: string; accountKey?: string; tab?: string }", RespTS: "{ standalone: boolean }"},
			{Method: "ai.closeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
			{Method: "ai.minimizeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
			{Method: "ai.maximizeUsageWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
			{Method: "ai.setTaskbarPopoverPlatform", ReqTS: "{ platform: string }", RespTS: "{ ok: boolean }"},
			{Method: "ai.focusMainWindow", ReqTS: "{ platform?: string }", RespTS: "{ ok: boolean }"},
		},
		EventTopics: []contract.EventTopicEntry{
			{Topic: "ai.overview.updated", PayloadTS: "Record<string, unknown>"},
			{Topic: "ai.platform.updated", PayloadTS: "Record<string, unknown>"},
			{Topic: "ai.progress", PayloadTS: "Record<string, unknown>"},
			{Topic: "ai.popoverPlatform", PayloadTS: "{ platform: string }"},
			{Topic: "ai.usageWindowTarget", PayloadTS: "{ platform: string; accountKey: string; tab: string }"},
			{Topic: "ai.usageUpdated", PayloadTS: "{ platform: string; updatedAtMs: number }"},
			{Topic: "ai.usagePrefsUpdated", PayloadTS: "Record<string, unknown>"},
			{Topic: "ai.usagePrefsReset", PayloadTS: "{ mode: string }"},
		},
		Trace: &contract.TraceNamespace{
			Prefix: "ai",
			Defaults: map[string]string{
				"ai.taskbar_active_platform":   "",
				"ai.overview_search_query":     "",
				"ai.view_mode":                 "grid",
				"ai.current_first":             "true",
				"ai.settings_active_tab":       "general",
				"ai.settings_checkin_platform": "",
				"ai.refresh_strategy_platform":   "",
				"ai.backup_dialog_active_tab":    "export",
				"ai.backup_export_mode":          "encrypted",
				"ai.import_dialog_active_tab":    "file",
				"ai.instance_editor_active_tab":  "basic",
				"ai.switch_history_platform":     "all",
				"ai.recycle_bin_platform":        "all",
				"ai.group_tag_manager_tab":       "groups",
				"ai.group_tag_manager_platform":  "",
				"ai.launch_dialog_mode":          "restart",
				"ai.launch_dialog_workdir":       "",
				"ai.automation_show_history":     "false",
				"ai.automation_advanced_open":    "false",
			},
			DynamicPrefixes: []string{
				"ai.tab_filter_",
				"ai.sub_tab_",
				"ai.refresh_strategy_tab_",
				"ai.usage_last_account_",
				"ai.usage_event_query_",
			},
			NonPortableKeys: []string{
				"ai.launch_dialog_workdir",
			},
		},
		CORSHeaders:      []string{"X-Mote-Import-Hint", "X-Mote-Import-Passphrase", "X-Mote-File-Name"},
		FrontendPkg:      "ai/sdk",
		TraceConstPrefix: "AI",
	}
}

// AllContracts 返回核心 AI 契约 + 所有声明了 spi.CustomRPCCapable 的平台自治契约列表。
func AllContracts(plugins []spi.PlatformPlugin) []contract.FeatureContract {
	out := []contract.FeatureContract{CoreContract()}
	for _, p := range plugins {
		if cp, ok := p.(spi.CustomRPCCapable); ok {
			out = append(out, cp.Contract())
		}
	}
	return out
}
