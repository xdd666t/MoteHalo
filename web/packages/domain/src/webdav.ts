import { formatLocaleDateTime, t } from "@motehalo/core-i18n";
import "./locales/zh-CN";

export type WebdavOperation =
  | "idle"
  | "testing"
  | "uploading"
  | "restoring"
  | "deleting"
  | "listing";

export interface WebdavConfigView {
  readonly enabled: boolean;
  readonly autoSync: boolean;
  readonly url: string;
  readonly username: string;
  readonly remoteDir: string;
  readonly retentionDays: number;
  readonly intervalHours: number;
  readonly hasPassword: boolean;
  readonly hasSyncPassphrase: boolean;
}

export interface WebdavRemoteNotice {
  readonly fileName: string;
  readonly createdAt: number;
  readonly sizeBytes: number;
  readonly encrypted: boolean;
  readonly remoteDir: string;
}

export interface WebdavStatusSnapshot {
  readonly config: WebdavConfigView;
  readonly operation: WebdavOperation;
  readonly deviceName: string;
  readonly lastSyncAt?: number;
  readonly lastSyncStatus?: "" | "success" | "error";
  readonly lastSyncError?: string;
  readonly lastUploadFileName?: string;
  readonly lastAutoSkipAt?: number;
  readonly lastRestoreAt?: number;
  readonly lastRestoreFileName?: string;
  readonly remoteNotice?: WebdavRemoteNotice;
}

export interface WebdavBackupItem {
  readonly fileName: string;
  readonly href: string;
  readonly encrypted: boolean;
  readonly sizeBytes: number;
  readonly lastModified?: number;
  readonly etag?: string;
  readonly createdAt?: number;
}

export interface WebdavManifestStats {
  readonly hasSettings: boolean;
  readonly hasAISettings: boolean;
  readonly hasTaskbarConfig?: boolean;
  readonly aiPlatformCounts?: Readonly<Record<string, number>>;
  readonly groupCount: number;
  readonly wakeupTaskCount: number;
  readonly proxyCount?: number;
  readonly fingerprintCount?: number;
  readonly instanceCount?: number;
  readonly hostsProfileCount: number;
  readonly freebiesTaskCount?: number;
  readonly freebiesAccountCount?: number;
  readonly freebiesKeyCount?: number;
  readonly traceKeyCount: number;
}

export interface WebdavManifest {
  readonly format: string;
  readonly appVersion: string;
  readonly createdAt: string;
  readonly createdAtMs: number;
  readonly deviceName?: string;
  readonly encrypted: boolean;
  readonly kdf: string;
  readonly cipher: string;
  readonly compression?: string;
  readonly iterations: number;
  readonly fingerprint: string;
  readonly stats: WebdavManifestStats;
}

export interface WebdavModuleDiff {
  readonly label: string;
  readonly added: number;
  readonly updated: number;
  readonly keptLocal: number;
  readonly removed: number;
}

export interface WebdavSyncDiffPreview {
  readonly mode: "merge" | "replace";
  readonly totalAdded: number;
  readonly totalUpdated: number;
  readonly totalKept: number;
  readonly totalRemoved: number;
  readonly modules: readonly WebdavModuleDiff[];
}

export interface WebdavRestorePreviewResult {
  readonly fileName: string;
  readonly sizeBytes: number;
  readonly manifest: WebdavManifest;
  readonly unlocked: boolean;
  readonly autoUnlockedVault: boolean;
  readonly needsPassword: boolean;
  readonly decryptError?: string;
  readonly mergeDiff?: WebdavSyncDiffPreview;
  readonly replaceDiff?: WebdavSyncDiffPreview;
}

export interface WebdavRestoreApplyResult {
  readonly fileName: string;
  readonly mode: "merge" | "replace";
  readonly diff: WebdavSyncDiffPreview;
}

export interface WebdavTestConnectionResult {
  readonly ok: boolean;
  readonly baseUrl: string;
  readonly remoteDir: string;
  readonly targetDirUrl: string;
  readonly message: string;
}

export interface WebdavUploadResult {
  readonly skipped: boolean;
  readonly fileName?: string;
  readonly uploadedAt?: number;
  readonly sizeBytes?: number;
  readonly remoteDir?: string;
  readonly deletedExpiredFiles?: readonly string[];
  readonly message: string;
}

export interface WebdavProviderPreset {
  readonly id: string;
  readonly label: string;
  readonly url: string;
  readonly remoteDir: string;
  readonly hint: string;
}

export const WebdavProviderPresets: readonly WebdavProviderPreset[] = [
  {
    id: "jianguoyun",
    get label() { return t("domain:webdav.providers.jianguoyun.label"); },
    url: "https://dav.jianguoyun.com/dav/",
    remoteDir: "MoteHaloBackups",
    get hint() { return t("domain:webdav.providers.jianguoyun.hint"); },
  },
  {
    id: "nextcloud",
    get label() { return t("domain:webdav.providers.nextcloud.label"); },
    url: "https://cloud.example.com/remote.php/dav/files/USERNAME/",
    remoteDir: "MoteHaloBackups",
    get hint() { return t("domain:webdav.providers.nextcloud.hint"); },
  },
  {
    id: "koofr",
    get label() { return t("domain:webdav.providers.koofr.label"); },
    url: "https://app.koofr.net/dav/Koofr",
    remoteDir: "MoteHaloBackups",
    get hint() { return t("domain:webdav.providers.koofr.hint"); },
  },
  {
    id: "infinicloud",
    get label() { return t("domain:webdav.providers.infinicloud.label"); },
    url: "https://teracloud.jp/dav/",
    remoteDir: "MoteHaloBackups",
    get hint() { return t("domain:webdav.providers.infinicloud.hint"); },
  },
];

export const DefaultWebdavStatusSnapshot: WebdavStatusSnapshot = {
  config: {
    enabled: false,
    autoSync: false,
    url: "",
    username: "",
    remoteDir: "MoteHaloBackups",
    retentionDays: 30,
    intervalHours: 24,
    hasPassword: false,
    hasSyncPassphrase: false,
  },
  operation: "idle",
  deviceName: "",
};

function asObj(raw: unknown): Record<string, unknown> {
  return raw && typeof raw === "object" && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {};
}

function asNum(v: unknown, fallback = 0): number {
  return typeof v === "number" && Number.isFinite(v) ? v : fallback;
}

function asStr(v: unknown, fallback = ""): string {
  return typeof v === "string" ? v : fallback;
}

export function normalizeWebdavSnapshot(raw: unknown): WebdavStatusSnapshot {
  const obj = asObj(raw);
  const cfg = asObj(obj.config);
  const op = asStr(obj.operation, "idle") as WebdavOperation;
  const noticeRaw = obj.remoteNotice ? asObj(obj.remoteNotice) : null;
  const noticeFile = noticeRaw ? asStr(noticeRaw.fileName) : "";

  return {
    config: {
      enabled: Boolean(cfg.enabled),
      autoSync: Boolean(cfg.autoSync),
      url: asStr(cfg.url),
      username: asStr(cfg.username),
      remoteDir: asStr(cfg.remoteDir, "MoteHaloBackups") || "MoteHaloBackups",
      retentionDays: asNum(cfg.retentionDays, 30),
      intervalHours: asNum(cfg.intervalHours, 24),
      hasPassword: Boolean(cfg.hasPassword),
      hasSyncPassphrase: Boolean(cfg.hasSyncPassphrase),
    },
    operation:
      op === "testing" || op === "uploading" || op === "restoring" || op === "deleting" || op === "listing"
        ? op
        : "idle",
    deviceName: asStr(obj.deviceName),
    lastSyncAt: asNum(obj.lastSyncAt, 0) || undefined,
    lastSyncStatus:
      obj.lastSyncStatus === "success" || obj.lastSyncStatus === "error" ? obj.lastSyncStatus : "",
    lastSyncError: asStr(obj.lastSyncError) || undefined,
    lastUploadFileName: asStr(obj.lastUploadFileName) || undefined,
    lastAutoSkipAt: asNum(obj.lastAutoSkipAt, 0) || undefined,
    lastRestoreAt: asNum(obj.lastRestoreAt, 0) || undefined,
    lastRestoreFileName: asStr(obj.lastRestoreFileName) || undefined,
    remoteNotice: noticeFile
      ? {
          fileName: noticeFile,
          createdAt: asNum(noticeRaw?.createdAt, 0),
          sizeBytes: asNum(noticeRaw?.sizeBytes, 0),
          encrypted: Boolean(noticeRaw?.encrypted ?? true),
          remoteDir: asStr(noticeRaw?.remoteDir),
        }
      : undefined,
  };
}

export function formatWebdavDateTime(ts?: number): string {
  return formatLocaleDateTime(ts);
}

export function validateWebdavUrlHint(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (!/^https?:\/\//i.test(trimmed)) {
    return t("domain:webdav.validation.protocol");
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.username || parsed.password) {
      return t("domain:webdav.validation.embeddedCredentials");
    }
    if (parsed.search || parsed.hash) {
      return t("domain:webdav.validation.queryOrHash");
    }
    return null;
  } catch {
    return t("domain:webdav.validation.invalidUrl");
  }
}
