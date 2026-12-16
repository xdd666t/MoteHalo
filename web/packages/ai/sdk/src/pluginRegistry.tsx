import React, { useSyncExternalStore } from "react";
import type {
  AccountDetailTab,
  AccountGroup,
  AccountUsageSummary,
  CompactAccountItem,
  PlatformDescriptor,
  PlatformSnapshot,
  PublicAccountEnvelope,
  UnifiedTableRow,
  UsageDashboardResult,
} from "./types";

export interface PlatformIconProps {
  readonly size?: number;
  readonly className?: string;
}

export interface PlatformCardRenderContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
> {
  readonly account: PublicAccountEnvelope<TPayload, TQuota>;
  readonly descriptor?: PlatformDescriptor;
  readonly isActive: boolean;
  readonly isRecommended: boolean;
  readonly isSelected: boolean;
  readonly isBusy: boolean;
  readonly busyRefresh?: boolean;
  readonly busySwitch?: boolean;
  readonly busyCheckin?: boolean;
  readonly sortable?: boolean;
  readonly nowMs?: number;
  readonly privacyMode: boolean;
  readonly groupName?: string;
  readonly proxyLabel?: string;
  readonly fingerprintLabel?: string;
  readonly usageSummary?: AccountUsageSummary;
  readonly usageCurrency?: string;
  readonly usageFxRate?: number;
  readonly onToggleSelect: () => void;
  readonly onCopyIdentity?: (identity: string) => void;
  readonly onSwitch: () => void;
  readonly onRefresh: () => void;
  readonly onReauth?: () => void;
  readonly onDelete: (label?: string) => void;
  readonly onOpenDetail: (section?: "all" | "models", initialTab?: AccountDetailTab) => void;
  readonly onOpenMeta: () => void;
  readonly onOpenLaunch: (label?: string) => void;
  readonly onExport?: (label: string) => void;
  readonly onOpenUsage?: (accountKey?: string) => void;
  readonly onCheckin?: () => void;
  readonly onOpenExternal?: (url: string) => void;
  readonly onCopyText?: (text: string, label?: string) => void;
}

export interface PlatformRowAdapterContext {
  readonly isActive: boolean;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly groupName?: string;
  readonly refreshing: boolean;
  readonly onOpenExternal?: (url: string) => void;
  readonly onCopyText?: (text: string, label?: string) => void;
  readonly onReauth?: (accountId: string) => void;
  readonly onRefresh?: (accountId: string) => void;
  readonly onInstallCli?: () => void;
}

export interface PlatformDetailRenderContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
> {
  readonly account: PublicAccountEnvelope<TPayload, TQuota>;
  readonly section: "all" | "models";
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onCopyText?: (text: string, label?: string) => void;
  readonly onOpenExternal?: (url: string) => void;
}

export interface PlatformOverviewBodyContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
> {
  readonly account: PublicAccountEnvelope<TPayload, TQuota>;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly refreshing?: boolean;
}

export interface PlatformImportRenderContext {
  readonly platform: string;
  readonly onDone: () => void;
  readonly onClose: () => void;
}

export interface PlatformImportTabExtraContext {
  readonly platform: string;
  readonly partitionKey: string;
  readonly onChangePartitionKey: (key: string) => void;
  readonly oauthMode?: string;
  readonly oauthExtra?: Readonly<Record<string, unknown>>;
  readonly onChangeOAuthMode?: (mode: string) => void;
  readonly onChangeOAuthExtra?: (patch: Record<string, unknown>) => void;
  readonly onDone: () => void;
}

export interface PlatformToolbarRenderContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
> {
  readonly snapshot: PlatformSnapshot<TPayload, TQuota, TSettings>;
  readonly visibleAccounts?: readonly PublicAccountEnvelope<TPayload, TQuota>[];
  readonly partitionKey?: string;
  readonly onChangePartitionKey?: (key: string) => void;
  readonly refresh: () => Promise<void>;
}

export interface PlatformAutoGuardRenderContext<TSettings = Record<string, unknown>> {
  readonly platform: string;
  readonly settings: TSettings;
  readonly groups: readonly AccountGroup[];
  readonly accounts: readonly PublicAccountEnvelope[];
  readonly privacyMode?: boolean;
  readonly saving: boolean;
  readonly onSave: (next: TSettings) => Promise<void>;
  readonly onPatchImmediate?: (patch: Record<string, unknown>) => void;
  readonly onPatchDebounced?: (patch: Record<string, unknown>) => void;
}

export interface PlatformUsageStripContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
> {
  readonly account: PublicAccountEnvelope<TPayload, TQuota>;
  readonly summary: AccountUsageSummary;
  readonly currency: string;
  readonly fxRate: number;
  readonly onOpenUsage: () => void;
}

export interface PlatformUsageExtraTab {
  readonly id: string;
  readonly label: string;
  readonly replacesStandardViews?: boolean;
  readonly render: () => React.ReactNode;
}

export interface PlatformUsageExtraTabsContext {
  readonly platform: string;
  readonly dashboard: UsageDashboardResult | null;
  readonly loading?: boolean;
  readonly preset?: string;
  readonly accountKey: string;
  readonly privacyMode?: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly onChangePreset?: (preset: string) => void;
  readonly onChangeAccount?: (key: string) => void;
}

export interface PlatformSettingsRenderContext<TSettings = Record<string, unknown>> {
  readonly platform: string;
  readonly settings: TSettings;
  readonly onChange: (next: TSettings) => void;
  readonly onPickClientExe?: (label: string) => Promise<string | null>;
  readonly onPickDirectory?: (title: string) => Promise<string | null>;
}

export interface PlatformMetaEditorContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
> {
  readonly account: PublicAccountEnvelope<TPayload, TQuota>;
  readonly notes: string;
  readonly registerSubmit: (fn: (() => Promise<boolean>) | null) => void;
}

export interface PlatformLeadingCardContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
> {
  readonly variant: "grid" | "compact" | "list";
  readonly snapshot: PlatformSnapshot<TPayload, TQuota, TSettings>;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onRefreshPlatform: () => Promise<void>;
}

export interface PlatformMoreMenuRenderContext<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
> {
  readonly snapshot: PlatformSnapshot<TPayload, TQuota, TSettings>;
  readonly refresh: () => Promise<void>;
  readonly closeMenu: () => void;
}

export interface PlatformPopoverLeadingContext {
  readonly platform: string;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onSwitched: () => Promise<void>;
}

/**
 * 每个独立 AI 平台前端包必须导出并注册的强类型客户端插件契约。
 * 共享 SDK、总览页、工作台组件与用量面板严格只消费本接口，零硬编码平台名。
 */
export interface AIPlatformClientPlugin<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
> {
  readonly id: string;
  readonly displayName: string;
  readonly shortName: string;
  readonly route: string;
  readonly brandColorLight: string;
  readonly brandColorDark: string;
  readonly brandSoftBg?: string;
  readonly usageMenuLabel?: string;
  readonly usagePeriodLabel?: string;
  readonly usagePeriodPresetLabel?: string;
  readonly usageQuotaSectionTitle?: string;
  readonly usageSmartRefreshNote?: string;
  readonly hideUsageSourceBadge?: boolean;
  readonly usagePriorBudgetFallback?: (tier: string) => number;
  readonly defaultUsageMetricMode?: "usd_budget" | "credits_ledger" | "usd_spent_only";
  readonly tierFilterOptions?: readonly { readonly value: string; readonly label: string }[];
  readonly shortHint?: string;
  readonly localImportDesc?: string;
  readonly tokenImportPlaceholder?: string;
  readonly oauthButtonLabel?: string;
  readonly supportsManualOAuthCallback?: boolean;
  readonly oauthNote?: string;
  readonly isolationHint?: string;
  readonly instanceVariantOptions?: readonly { readonly value: string; readonly label: string }[];
  readonly supportsCliInstance?: boolean;
  readonly cliInstanceLabel?: string;
  readonly supportsExtensionsIsolation?: boolean;
  readonly supportsLocalStateBootstrap?: boolean;
  readonly launchRestartDesc?: string;
  readonly launchCliCommand?: string;
  readonly refreshProfileTags?: readonly string[];
  readonly refreshTransportDesc?: string;
  readonly refreshSkipRuleDesc?: string;
  readonly checkinTabLabel?: string;
  readonly autoGuardSwitchDesc?: string;
  readonly clientPathEntries?: readonly { readonly key: string; readonly label: string }[];
  readonly getDetailTitle?: (section: "all" | "models") => string;
  readonly getAccountMetaTitle?: (acc: PublicAccountEnvelope<TPayload, TQuota>) => string | undefined;
  readonly order: number;
  readonly defaultPinned?: boolean;
  readonly renderIcon: (props: PlatformIconProps) => React.ReactNode;
  readonly renderAccountCard: (ctx: PlatformCardRenderContext<TPayload, TQuota>) => React.ReactNode;
  readonly toCompactItem?: (
    acc: PublicAccountEnvelope<TPayload, TQuota>,
    ctx: PlatformRowAdapterContext,
  ) => CompactAccountItem;
  readonly toTableRow?: (
    acc: PublicAccountEnvelope<TPayload, TQuota>,
    ctx: PlatformRowAdapterContext,
  ) => UnifiedTableRow;
  readonly renderDetailBody?: (ctx: PlatformDetailRenderContext<TPayload, TQuota>) => React.ReactNode;
  readonly renderDetailSections?: (acc: PublicAccountEnvelope<TPayload, TQuota>) => React.ReactNode;
  readonly renderAccountMetaExtra?: (
    ctx: PlatformMetaEditorContext<TPayload, TQuota>,
  ) => React.ReactNode;
  readonly renderOverviewActiveBody?: (
    ctx: PlatformOverviewBodyContext<TPayload, TQuota>,
  ) => React.ReactNode;
  readonly renderTaskbarFloatingBody?: (
    ctx: PlatformOverviewBodyContext<TPayload, TQuota>,
  ) => React.ReactNode;
  readonly renderImportTab?: (ctx: PlatformImportRenderContext) => React.ReactNode;
  readonly renderImportWizardExtras?: (ctx: PlatformImportRenderContext) => React.ReactNode;
  readonly renderImportLocalExtras?: (ctx: PlatformImportTabExtraContext) => React.ReactNode;
  readonly renderImportAuthExtras?: (ctx: PlatformImportTabExtraContext) => React.ReactNode;
  readonly renderImportTokenExtras?: (ctx: PlatformImportTabExtraContext) => React.ReactNode;
  readonly renderPlatformToolbarExtra?: (
    ctx: PlatformToolbarRenderContext<TPayload, TQuota, TSettings>,
  ) => React.ReactNode;
  readonly renderToolbarAfterFilterExtra?: (
    ctx: PlatformToolbarRenderContext<TPayload, TQuota, TSettings>,
  ) => React.ReactNode;
  readonly renderLeadingGridCard?: (
    ctx: PlatformLeadingCardContext<TPayload, TQuota, TSettings>,
  ) => React.ReactNode;
  readonly renderMoreMenuExtra?: (
    ctx: PlatformMoreMenuRenderContext<TPayload, TQuota, TSettings>,
  ) => React.ReactNode;
  readonly renderPopoverLeadingEntry?: (
    ctx: PlatformPopoverLeadingContext,
  ) => React.ReactNode;
  readonly renderFloatingExtra?: (
    ctx: PlatformToolbarRenderContext<TPayload, TQuota, TSettings>,
  ) => React.ReactNode;
  readonly renderAutoGuardSection?: (ctx: PlatformAutoGuardRenderContext<TSettings>) => React.ReactNode;
  readonly renderUsageStrip?: (ctx: PlatformUsageStripContext<TPayload, TQuota>) => React.ReactNode;
  readonly renderUsageExtraTabs?: (ctx: PlatformUsageExtraTabsContext) => readonly PlatformUsageExtraTab[];
  readonly renderSettingsSection?: (ctx: PlatformSettingsRenderContext<TSettings>) => React.ReactNode;
  readonly renderLinkageSettingsSection?: (ctx: PlatformSettingsRenderContext<TSettings>) => React.ReactNode;
  readonly renderRefreshStrategyExtra?: (ctx: {
    readonly platform: string;
    readonly settings: TSettings;
    readonly disabled: boolean;
    readonly onChange: (patch: Partial<TSettings>, debounce?: boolean) => void;
  }) => React.ReactNode;
  readonly resolveRefreshPresetPatch?: (
    mode: "hybrid" | "local_first" | "remote_first" | "manual_only",
    current: TSettings,
  ) => Partial<TSettings> | null;
  readonly formatQuotaSummary?: (acc: PublicAccountEnvelope<TPayload, TQuota>) => string;
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type AnyAIPlatformClientPlugin = AIPlatformClientPlugin<any, any, any>;

type AnyPlatformPlugin = AnyAIPlatformClientPlugin;

const pluginRegistry = new Map<string, AnyPlatformPlugin>();
const listeners = new Set<() => void>();
let registryRevision = 0;
let cachedSorted: readonly AnyPlatformPlugin[] = [];

function notifyListeners(): void {
  registryRevision += 1;
  cachedSorted = Array.from(pluginRegistry.values()).sort((a, b) =>
    a.order !== b.order ? a.order - b.order : a.id.localeCompare(b.id),
  );
  for (const fn of listeners) {
    fn();
  }
}

export function registerAIPlatformPlugin(plugin: AnyPlatformPlugin): void {
  const key = plugin.id.trim().toLowerCase();
  if (!key) return;
  pluginRegistry.set(key, plugin);
  notifyListeners();
}

export function registerAIPlatformPlugins(plugins: readonly AnyPlatformPlugin[]): void {
  let changed = false;
  for (const p of plugins) {
    const key = p.id.trim().toLowerCase();
    if (!key) continue;
    pluginRegistry.set(key, p);
    changed = true;
  }
  if (changed) notifyListeners();
}

export function unregisterAIPlatformPlugin(id: string): void {
  if (pluginRegistry.delete(id.trim().toLowerCase())) {
    notifyListeners();
  }
}

export function clearAIPlatformPlugins(): void {
  if (pluginRegistry.size > 0) {
    pluginRegistry.clear();
    notifyListeners();
  }
}

export function getAIPlatformPlugin<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
>(id: string | null | undefined): AIPlatformClientPlugin<TPayload, TQuota, TSettings> | undefined {
  if (!id) return undefined;
  return pluginRegistry.get(id.trim().toLowerCase()) as
    | AIPlatformClientPlugin<TPayload, TQuota, TSettings>
    | undefined;
}

export function getAllAIPlatformPlugins(): readonly AnyPlatformPlugin[] {
  return cachedSorted;
}

export function subscribeAIPlatformPlugins(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getAIPlatformRegistryRevision(): number {
  return registryRevision;
}

export function useAIPlatformPlugins(): readonly AnyPlatformPlugin[] {
  return useSyncExternalStore(
    subscribeAIPlatformPlugins,
    getAllAIPlatformPlugins,
    getAllAIPlatformPlugins,
  );
}

export function useAIPlatformPlugin<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
>(id: string | null | undefined): AIPlatformClientPlugin<TPayload, TQuota, TSettings> | undefined {
  useSyncExternalStore(
    subscribeAIPlatformPlugins,
    getAIPlatformRegistryRevision,
    getAIPlatformRegistryRevision,
  );
  return getAIPlatformPlugin<TPayload, TQuota, TSettings>(id);
}

/**
 * 通用矢量品牌图标渲染器：优先调用已注册平台插件图标，缺省时直接消费后端下发的 Descriptor.glyphLayers。
 */
export const PlatformBrandIcon: React.FC<{
  readonly platformId: string;
  readonly descriptor?: PlatformDescriptor;
  readonly size?: number;
  readonly className?: string;
}> = ({ platformId, descriptor, size = 18, className }) => {
  const plugin = useAIPlatformPlugin(platformId);
  if (plugin) {
    return <>{plugin.renderIcon({ size, className })}</>;
  }
  const layers = descriptor?.glyphLayers ?? [];
  if (layers.length > 0) {
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="currentColor"
        className={className}
        aria-hidden="true"
      >
        {layers.map((layer, idx) => (
          <path key={idx} d={layer.path} fillOpacity={layer.opacity} />
        ))}
      </svg>
    );
  }
  const code = (descriptor?.shortName || platformId.slice(0, 2)).toUpperCase();
  return (
    <span
      className={`inline-flex items-center justify-center rounded font-bold ${className ?? ""}`}
      style={{ width: size, height: size, fontSize: Math.max(9, Math.round(size * 0.5)) }}
      aria-hidden="true"
    >
      {code}
    </span>
  );
};
