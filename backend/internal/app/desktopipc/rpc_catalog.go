package desktopipc

import "motehalo/backend/internal/core/contract"

// RPCSchemaEntry 与 EventTopicEntry 复用 core/contract 标准契约结构。
type RPCSchemaEntry = contract.RPCSchemaEntry
type EventTopicEntry = contract.EventTopicEntry

// RPCSchemaCatalog 仅声明平台壳与核心底座 JSON-RPC 契约（host / trace / settings / webdav / updater / diagnostics）。
// 各独立业务模块在各自 internal/feature/<id>/ 中自声明。
var RPCSchemaCatalog = []RPCSchemaEntry{
	// 1. 宿主窗口与原生文件系统动作
	{Method: "host.windowStatus", ReqTS: "Record<string, never>", RespTS: "{ attached: boolean; maximized?: boolean; nativeReady: boolean; appVersion: string; platformKey: string; os?: string; arch?: string; vaultProtectionMode?: string; capabilities?: { fileUnlocker: boolean; contextMenu: boolean; registryEnvWrite: boolean; taskbarMonitor: boolean; nativeTrafficLights: boolean }; httpBaseUrl: string; sessionToken?: string }"},
	{Method: "host.serviceWindow", ReqTS: "{ action: string; tab?: string }", RespTS: "{ standalone: boolean }"},
	{Method: "host.minimizeWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
	{Method: "host.maximizeWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean; maximized?: boolean }"},
	{Method: "host.closeWindow", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
	{Method: "host.openPath", ReqTS: "{ path: string }", RespTS: "{ ok: boolean }"},
	{Method: "host.showInFolder", ReqTS: "{ path: string }", RespTS: "{ ok: boolean }"},
	{Method: "host.openExternal", ReqTS: "{ url: string }", RespTS: "{ ok: boolean }"},
	{Method: "host.pickFile", ReqTS: "{ title?: string; defaultDir?: string }", RespTS: "{ path: string | null }"},
	{Method: "host.pickFiles", ReqTS: "{ title?: string; defaultDir?: string; extensions?: string[] }", RespTS: "{ paths: string[] }"},
	{Method: "host.pickDirectory", ReqTS: "{ title?: string; defaultDir?: string }", RespTS: "{ path: string | null }"},
	{Method: "host.pickPath", ReqTS: "{ title?: string; defaultDir?: string }", RespTS: "{ path: string | null }"},
	{Method: "host.pickSavePath", ReqTS: "{ title?: string; defaultName?: string; extensions?: string[] }", RespTS: "{ path: string | null }"},
	{Method: "host.saveFileAs", ReqTS: "{ sourcePath: string; title?: string; defaultName?: string }", RespTS: "{ savedPath: string | null }"},
	{Method: "host.writeClipboard", ReqTS: "{ text: string }", RespTS: "{ ok: boolean }"},
	{Method: "host.readClipboard", ReqTS: "Record<string, never>", RespTS: "{ text: string }"},
	{Method: "host.registerLocalFiles", ReqTS: "{ paths: string[] }", RespTS: "{ files: unknown[] }"},
	{Method: "host.automationInfo", ReqTS: "Record<string, never>", RespTS: "{ cliPath: string; cliDetected: boolean; dataDir: string; mcpConfigJson: string; doctorCommand: string }"},

	// 2. 操作轨迹与现场记忆
	{Method: "trace.snapshot", ReqTS: "Record<string, never>", RespTS: "Record<string, string>"},
	{Method: "trace.writeBatch", ReqTS: "{ updates: Record<string, string> }", RespTS: "Record<string, string>"},

	// 3. 系统设置、WebDAV 同步、应用更新与离线加密备份
	{Method: "settings.snapshot", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
	{Method: "settings.update", ReqTS: "object", RespTS: "Record<string, unknown>"},
	{Method: "settings.exportBackup", ReqTS: "{ passphrase?: string }", RespTS: "{ backupPath: string; decryptorHtmlPath?: string }"},
	{Method: "settings.previewBackup", ReqTS: "{ path: string; passphrase?: string }", RespTS: "{ path: string; fileName: string; sizeBytes: number; encrypted: boolean; needsPassword: boolean; format: string; version: string; exportedAt: string; hasSettings: boolean; hasTaskbarConfig?: boolean; accountCount: number; hostsProfileCount?: number; freebiesTaskCount?: number; freebiesKeyCount?: number; traceKeyCount?: number }"},
	{Method: "settings.importBackup", ReqTS: "{ path: string; passphrase?: string; restoreSettings?: boolean; restoreAI?: boolean }", RespTS: "{ restoredSettings: boolean; restoredTaskbar: boolean; restoredHosts: number; restoredFreebies: number; restoredTrace: number; restoredAccounts: number }"},
	{Method: "webdav.snapshot", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
	{Method: "webdav.updateConfig", ReqTS: "object", RespTS: "Record<string, unknown>"},
	{Method: "webdav.testConnection", ReqTS: "{ enabled?: boolean; autoSync?: boolean; url?: string; username?: string; password?: string; syncPassphrase?: string; remoteDir?: string; retentionDays?: number; intervalHours?: number }", RespTS: "{ ok: boolean; baseUrl: string; remoteDir: string; targetDirUrl: string; message: string }"},
	{Method: "webdav.listBackups", ReqTS: "Record<string, never>", RespTS: "{ items: unknown[] }"},
	{Method: "webdav.uploadNow", ReqTS: "{ force?: boolean }", RespTS: "{ skipped: boolean; fileName?: string; uploadedAt?: number; sizeBytes?: number; remoteDir?: string; deletedExpiredFiles?: readonly string[]; message: string }"},
	{Method: "webdav.previewRestore", ReqTS: "{ fileName: string; passphrase?: string }", RespTS: "{ fileName: string; sizeBytes: number; manifest: { format: string; appVersion: string; createdAt: string; createdAtMs: number; deviceName?: string; encrypted: boolean; kdf: string; cipher: string; compression?: string; iterations: number; fingerprint: string; stats: { hasSettings: boolean; hasAISettings: boolean; hasTaskbarConfig?: boolean; aiPlatformCounts?: Readonly<Record<string, number>>; groupCount: number; wakeupTaskCount: number; proxyCount?: number; fingerprintCount?: number; instanceCount?: number; hostsProfileCount: number; freebiesTaskCount?: number; freebiesAccountCount?: number; freebiesKeyCount?: number; traceKeyCount: number } }; unlocked: boolean; autoUnlockedVault: boolean; needsPassword: boolean; decryptError?: string; mergeDiff?: { mode: 'merge' | 'replace'; totalAdded: number; totalUpdated: number; totalKept: number; totalRemoved: number; modules: readonly { label: string; added: number; updated: number; keptLocal: number; removed: number }[] }; replaceDiff?: { mode: 'merge' | 'replace'; totalAdded: number; totalUpdated: number; totalKept: number; totalRemoved: number; modules: readonly { label: string; added: number; updated: number; keptLocal: number; removed: number }[] } }"},
	{Method: "webdav.applyRestore", ReqTS: "{ fileName: string; mode: string; passphrase?: string }", RespTS: "{ fileName: string; mode: 'merge' | 'replace'; diff: { mode: 'merge' | 'replace'; totalAdded: number; totalUpdated: number; totalKept: number; totalRemoved: number; modules: readonly { label: string; added: number; updated: number; keptLocal: number; removed: number }[] } }"},
	{Method: "webdav.deleteBackup", ReqTS: "{ fileName: string }", RespTS: "{ ok: boolean }"},
	{Method: "webdav.exportDecryptor", ReqTS: "{ fileName: string }", RespTS: "{ htmlPath: string }"},
	{Method: "webdav.dismissNotice", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
	{Method: "updater.status", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
	{Method: "updater.check", ReqTS: "{ manual?: boolean }", RespTS: "Record<string, unknown>"},
	{Method: "updater.install", ReqTS: "Record<string, never>", RespTS: "Record<string, unknown>"},
	{Method: "updater.skipVersion", ReqTS: "{ version?: string }", RespTS: "Record<string, unknown>"},

	// 4. 诊断日志
	{Method: "diagnostics.queryLogs", ReqTS: "{ level?: string; scope?: string; keyword?: string; limit?: number }", RespTS: "{ entries: unknown[] }"},
	{Method: "diagnostics.clearLogs", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
}

// EventTopicCatalog 仅声明平台壳与核心底座广播事件主题。
var EventTopicCatalog = []EventTopicEntry{
	{Topic: "host.serviceTarget", PayloadTS: "{ tab: string }"},
	{Topic: "host.windowState", PayloadTS: "Record<string, unknown>"},
	{Topic: "host.appForeground", PayloadTS: "{ reason?: string }"},
	{Topic: "host.popoverRoute", PayloadTS: "{ view: string; kind: string; platform?: string }"},
	{Topic: "host.popoverVisibility", PayloadTS: "{ visible: boolean }"},
	{Topic: "host.navigateRoute", PayloadTS: "{ route: string; subTab?: string }"},
	{Topic: "host.toast", PayloadTS: "{ title?: string; message: string; tone?: 'success' | 'warning' | 'error' | 'info' }"},
	{Topic: "trace.updated", PayloadTS: "{ updates: Record<string, string>; replace?: boolean }"},
	{Topic: "settings.updated", PayloadTS: "Record<string, unknown>"},
	{Topic: "webdav.updated", PayloadTS: "Record<string, unknown>"},
	{Topic: "updater.status", PayloadTS: "Record<string, unknown>"},
	{Topic: "updater.progress", PayloadTS: "Record<string, unknown>"},
}
