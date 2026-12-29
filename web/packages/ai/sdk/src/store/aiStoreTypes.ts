import type { DisposableStoreApi } from "@motehalo/core-foundation";
import type {
  AccountDetailTab,
  AutoSwitchDryRunResult,
  CheckinLogRecord,
  CheckinState,
  CustomSwitchSessionInit,
  ExternalDriftEvent,
  GlobalAISettings,
  ImportCommitResult,
  OAuthSessionView,
  OverviewSnapshot,
  PlatformSnapshot,
  ProgressEvent,
  ProxyBindingConfig,
  SwitchOptions,
  SwitchResult,
  SwitchSessionState,
} from "../types";
import type { AccountTabFilterState } from "../filters";

export type PlatformSubTab = "accounts" | "instances" | "automation" | "wakeup";
export type AIViewMode = "grid" | "compact" | "list";

export type AIDialogRequest =
  | { readonly kind: "import"; readonly platform: string; readonly initialTab?: "file" | "local" | "oauth" | "token" }
  | {
      readonly kind: "export";
      readonly initialTab?: "export" | "backups";
      readonly platform?: string;
      readonly accountIds?: readonly string[];
      readonly singleAccountLabel?: string;
    }
  | {
      readonly kind: "detail";
      readonly platform: string;
      readonly accountId: string;
      readonly initialTab?: AccountDetailTab;
    }
  | { readonly kind: "meta"; readonly platform: string; readonly accountId: string }
  | { readonly kind: "launch"; readonly platform: string; readonly accountId: string; readonly accountLabel?: string }
  | { readonly kind: "delete_confirm"; readonly platform: string; readonly ids: readonly string[]; readonly label: string }
  | {
      readonly kind: "group_tags";
      readonly platform: string;
      readonly initialTab?: "groups" | "tags";
    }
  | { readonly kind: "recycle"; readonly platform?: string }
  | { readonly kind: "history"; readonly platform?: string }
  | {
      readonly kind: "settings";
      readonly platform?: string;
      readonly initialTab?: "general" | "linkage" | "checkin";
    }
  | { readonly kind: "refresh_strategy"; readonly scope?: string }
  | { readonly kind: "usage_recovery"; readonly scope?: string }
  | { readonly kind: "proxies"; readonly platform?: string }
  | { readonly kind: "fingerprints" }
  | { readonly kind: "cli_manager" }
  | { readonly kind: "instance_editor"; readonly platform: string; readonly instanceId?: string };

export interface AIStoreState {
  readonly overview: OverviewSnapshot | null;
  readonly platforms: Readonly<Record<string, PlatformSnapshot>>;
  readonly loadingOverview: boolean;
  readonly loadingPlatforms: Readonly<Record<string, boolean>>;
  readonly platformErrors: Readonly<Record<string, string | null>>;
  readonly reconciling: boolean;
  readonly refreshingAll: boolean;
  readonly batchBusy: boolean;
  readonly importingPlatform: string | null;
  readonly busyAccountIds: Readonly<Record<string, boolean>>;
  readonly busySwitchKey: string | null;
  readonly busyRefreshKey: string | null;
  readonly busyCheckinId: string | null;
  /** 主通道：配额刷新 / 切号 / 导入同步等后台任务进度 */
  readonly progress: ProgressEvent | null;
  /** 签到独立通道：批量签到进度，与主通道互不覆盖，由浮层置于主通道上方 */
  readonly checkinProgress: ProgressEvent | null;
  /** 切号独立通道：主窗口手动切号的完整步骤弹窗会话（支持转入后台收起与重试） */
  readonly switchSession: SwitchSessionState | null;
  readonly externalDrifts: Readonly<Record<string, ExternalDriftEvent>>;
  readonly viewModes: Readonly<Record<string, AIViewMode>>;
  readonly currentFirstByPlatform: Readonly<Record<string, boolean>>;
  readonly platformSubTabs: Readonly<Record<string, PlatformSubTab>>;
  readonly tabFilters: Readonly<Record<string, AccountTabFilterState>>;
  readonly selectedIds: Readonly<Record<string, readonly string[]>>;
  readonly activeDialog: AIDialogRequest | null;
  readonly cliUpdateCount: number;
  readonly lastError: string | null;

  // Queries & refreshes
  readonly loadOverview: () => Promise<OverviewSnapshot | null>;
  readonly loadPlatform: (platform: string, force?: boolean) => Promise<PlatformSnapshot | null>;
  readonly reconcileAll: () => Promise<OverviewSnapshot | null>;
  readonly reconcilePlatform: (platform: string) => Promise<PlatformSnapshot | null>;

  // Account operations
  readonly importLocal: (platform: string, target?: string) => Promise<PlatformSnapshot>;
  readonly importAllLocal: () => Promise<{ readonly importedCount: number; readonly overview: OverviewSnapshot }>;
  readonly importTokens: (
    platform: string,
    rawText: string,
    opts?: {
      readonly partitionKey?: string;
      readonly passphrase?: string;
      readonly forcePlatform?: boolean;
      readonly refreshAfter?: boolean;
    },
  ) => Promise<ImportCommitResult>;
  readonly switchAccount: (opts: SwitchOptions) => Promise<SwitchResult>;
  readonly refreshAccount: (platform: string, id: string, force?: boolean) => Promise<PlatformSnapshot>;
  readonly refreshAll: (
    scope?: string,
    visibleKeys?: readonly string[],
    force?: boolean,
  ) => Promise<{ taskId: string }>;
  readonly cancelTask: (taskId: string) => Promise<void>;
  readonly refreshActiveOnForeground: (scope?: string) => Promise<{ refreshed: number }>;
  readonly recomputeLiveQuota: (platform?: string) => Promise<{ changedPlatforms: string[] }>;
  readonly batchRefresh: (platform: string, ids: readonly string[], force?: boolean) => Promise<{ taskId: string }>;
  readonly deleteAccounts: (platform: string, ids: readonly string[]) => Promise<PlatformSnapshot>;
  readonly reorderAccounts: (platform: string, orderedIds: readonly string[]) => Promise<PlatformSnapshot>;
  readonly updateAccountMeta: (
    platform: string,
    id: string,
    patch: { groupId?: string; tags?: readonly string[]; notes?: string },
  ) => Promise<PlatformSnapshot>;
  readonly batchUpdateTags: (
    platform: string,
    ids: readonly string[],
    tags: readonly string[],
    mode: "add" | "remove" | "replace",
  ) => Promise<PlatformSnapshot>;
  readonly batchAssignGroup: (
    platform: string,
    ids: readonly string[],
    groupId: string,
  ) => Promise<PlatformSnapshot>;
  readonly stopClient: (platform: string, target?: string) => Promise<PlatformSnapshot>;
  readonly launchClient: (platform: string, target?: string) => Promise<PlatformSnapshot>;
  readonly restartClient: (platform: string, target?: string) => Promise<PlatformSnapshot>;

  // OAuth & Checkin
  readonly startOAuth: (
    platform: string,
    opts?: { mode?: string; reauthAccountId?: string; extra?: Record<string, unknown> },
  ) => Promise<OAuthSessionView>;
  readonly submitOAuthCallback: (platform: string, loginId: string, callbackUrl: string) => Promise<void>;
  readonly cancelOAuth: (loginId?: string) => Promise<void>;
  readonly getCheckinStatus: (platform: string, id: string) => Promise<CheckinState>;
  readonly performCheckin: (platform: string, id: string) => Promise<CheckinState>;
  readonly performCheckinAll: (platform: string, trigger?: string) => Promise<CheckinLogRecord>;

  // Groups, tags, settings, bindings
  readonly upsertGroup: (platform: string, name: string, id?: string) => Promise<PlatformSnapshot>;
  readonly deleteGroup: (platform: string, id: string) => Promise<PlatformSnapshot>;
  readonly upsertTag: (platform: string, name: string, id?: string) => Promise<PlatformSnapshot>;
  readonly deleteTag: (platform: string, id: string) => Promise<PlatformSnapshot>;
  readonly updatePlatformQuotaStrategy: (
    platform: string,
    update:
      | { readonly entry: import("../types").PlatformQuotaStrategyEntry; readonly displayCurrency?: string }
      | { readonly pricingMode?: "standard" | "promo"; readonly displayCurrency?: string },
  ) => Promise<GlobalAISettings>;
  readonly updateGlobalSettings: (next: GlobalAISettings) => Promise<GlobalAISettings>;
  readonly togglePrivacyMode: () => Promise<boolean>;
  readonly updatePlatformSettings: (platform: string, settings: Record<string, unknown>) => Promise<PlatformSnapshot>;
  readonly dryRunAutoSwitch: (platform: string) => Promise<AutoSwitchDryRunResult>;
  readonly resetAutoSwitchGuard: (platform: string) => Promise<PlatformSnapshot>;
  readonly setAccountProxy: (
    platform: string,
    accountId: string,
    binding: ProxyBindingConfig,
  ) => Promise<PlatformSnapshot>;
  readonly setAccountFingerprint: (
    platform: string,
    accountId: string,
    profileId: string,
  ) => Promise<PlatformSnapshot>;

  // Local UI state
  readonly setViewMode: (platform: string, mode: AIViewMode) => void;
  readonly cycleViewMode: (platform: string) => AIViewMode;
  readonly setCurrentFirst: (platform: string, enabled: boolean) => void;
  readonly setPlatformSubTab: (platform: string, tab: PlatformSubTab) => void;
  readonly setTabFilter: (platform: string, filter: AccountTabFilterState) => void;
  readonly resetTabFilter: (platform: string) => void;
  readonly selectConfigPreset: (platform: string, presetId: string) => AccountTabFilterState;
  readonly saveConfigPreset: (platform: string, name: string, overwriteId?: string) => AccountTabFilterState;
  readonly deleteConfigPreset: (platform: string, presetId: string) => AccountTabFilterState;
  readonly toggleSelectAccount: (platform: string, id: string) => void;
  readonly selectAllAccounts: (platform: string, ids: readonly string[]) => void;
  readonly clearSelection: (platform: string) => void;
  readonly openDialog: (dialog: AIDialogRequest) => void;
  readonly closeDialog: () => void;
  readonly setCliUpdateCount: (count: number) => void;
  readonly clearProgress: () => void;
  readonly clearCheckinProgress: () => void;
  readonly minimizeSwitchSession: () => void;
  readonly restoreSwitchSession: () => void;
  readonly dismissSwitchSession: () => void;
  readonly beginCustomSwitchSession: (init: CustomSwitchSessionInit) => void;
  readonly completeCustomSwitchSession: (message: string, warning?: string) => void;
  readonly failCustomSwitchSession: (errMsg: string) => void;
  readonly dismissExternalDrift: (platform: string) => void;
}

export type AIStoreApi = DisposableStoreApi<AIStoreState>;
