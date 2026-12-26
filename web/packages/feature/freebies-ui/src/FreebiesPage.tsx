import "./locales/zh-CN";
import React, { useEffect, useState } from "react";
import { useAppEnvironment, useTraceState } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloErrorBoundary, SplitWorkbenchLayout } from "@motehalo/core-design-system";
import { useScopedStore } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useOptionalMoteHaloNavigation } from "@motehalo/core-navigation";
import { FreebiesTraceKeys } from "./generated/traceKeys";
import {
  FreebiesRadarIcon,
  KeyVaultIcon,
  OverviewIcon,
  ShieldPolicyIcon,
} from "./FreebiesIcons";
import { createFreebiesStore, FreebiesStoreContext } from "./store/freebiesStore";
import { OverviewStudio } from "./studios/OverviewStudio";
import { PolicyProxyStudio } from "./studios/PolicyProxyStudio";
import { RadarStudio } from "./studios/RadarStudio";
import { VaultStudio } from "./studios/VaultStudio";
import { formatCnyValue, type FreebiesToolId, type OfferItem } from "./types";

const VALID_TOOLS = new Set<FreebiesToolId>(["overview", "radar", "vault", "policy"]);

const normalizeTool = (raw: string): FreebiesToolId =>
  VALID_TOOLS.has(raw as FreebiesToolId) ? (raw as FreebiesToolId) : "overview";

const TOOL_GROUPS: readonly {
  readonly titleKey: string;
  readonly items: readonly { id: FreebiesToolId; labelKey: string; icon: React.ReactNode }[];
}[] = [
  {
    titleKey: "freebies:page.groupCheckinRadar",
    items: [
      { id: "overview", labelKey: "freebies:page.navOverview", icon: <OverviewIcon size={15} /> },
      { id: "radar", labelKey: "freebies:page.navRadar", icon: <FreebiesRadarIcon size={15} /> },
    ],
  },
  {
    titleKey: "freebies:page.groupVaultNetwork",
    items: [
      { id: "vault", labelKey: "freebies:page.navVault", icon: <KeyVaultIcon size={15} /> },
      { id: "policy", labelKey: "freebies:page.navPolicy", icon: <ShieldPolicyIcon size={15} /> },
    ],
  },
];

const FreebiesWorkbenchInner: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const nav = useOptionalMoteHaloNavigation();
  const [tool, setTool] = useTraceState<FreebiesToolId>(
    FreebiesTraceKeys.freebiesActiveTool,
    normalizeTool,
  );
  const [draftVaultOffer, setDraftVaultOffer] = useState<OfferItem | null>(null);

  const overview = FreebiesStoreContext.useSelector((s) => s.snapshot?.overview ?? null);

  useEffect(() => {
    const unsub = env.backend.subscribe("freebies.navigateTool", (payload) => {
      if (payload?.tool && VALID_TOOLS.has(payload.tool as FreebiesToolId)) {
        setTool(payload.tool as FreebiesToolId);
      }
    });
    return () => unsub();
  }, [env, setTool]);

  useEffect(() => {
    const relay = nav?.consumeRelay("freebies");
    if (!relay?.subTab) return;
    if (VALID_TOOLS.has(relay.subTab as FreebiesToolId)) {
      setTool(relay.subTab as FreebiesToolId);
    }
  }, [nav, nav?.pendingRelay, setTool]);

  const handleSaveOfferToVault = (offer: OfferItem) => {
    setDraftVaultOffer(offer);
    setTool("vault");
  };

  const summaryText = overview
    ? t("freebies:page.summaryText", {
        done: overview.doneAllToday,
        total: overview.totalAllAccounts,
        offers: overview.activeOffersCount,
        value: formatCnyValue(overview.totalCnyValue),
      })
    : t("freebies:page.summaryFallback");

  const getBadgeCount = (id: FreebiesToolId): number => {
    if (id === "overview" && (overview?.pendingAllToday ?? 0) > 0) return overview?.pendingAllToday ?? 0;
    if (id === "radar" && (overview?.newOffersCount ?? 0) > 0) return overview?.newOffersCount ?? 0;
    if (id === "vault" && (overview?.vaultExpiringCount ?? 0) > 0) return overview?.vaultExpiringCount ?? 0;
    return 0;
  };

  return (
    <SplitWorkbenchLayout
      sidebarWidthClass="w-[200px]"
      header={
        <>
          <div className="flex min-w-0 shrink-0 items-center gap-2 text-xs font-semibold">
            <span className="shrink-0 whitespace-nowrap">{t("freebies:page.title")}</span>
            <MoteHaloBadge tone="accent" className="hidden shrink-0 whitespace-nowrap lg:inline-flex">
              {t("freebies:page.subtitleBadge")}
            </MoteHaloBadge>
          </div>
          <span
            className="min-w-0 truncate text-right text-[11px] whitespace-nowrap"
            style={{ color: "var(--motehalo-text-tertiary)" }}
            title={summaryText}
          >
            {summaryText}
          </span>
        </>
      }
      mobileNav={TOOL_GROUPS.flatMap((g) => g.items).map((item) => {
        const active = tool === item.id;
        const badgeCount = getBadgeCount(item.id);
        return (
          <button
            key={item.id}
            type="button"
            data-testid={`freebies-mobile-item-${item.id}`}
            onClick={() => setTool(item.id)}
            className="motehalo-focus-ring inline-flex h-7 shrink-0 items-center gap-1.5 rounded-[8px] px-2.5 text-xs font-medium whitespace-nowrap cursor-pointer transition-colors"
            style={{
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            }}
          >
            <span className="shrink-0">{item.icon}</span>
            <span>{t(item.labelKey)}</span>
            {badgeCount > 0 && (
              <span
                className="inline-flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold"
                style={{
                  backgroundColor:
                    item.id === "vault"
                      ? "var(--motehalo-warning-soft)"
                      : "var(--motehalo-accent-soft-strong)",
                  color:
                    item.id === "vault"
                      ? "var(--motehalo-warning-text)"
                      : "var(--motehalo-accent-text)",
                }}
              >
                {badgeCount}
              </span>
            )}
          </button>
        );
      })}
      sidebar={
        <div className="flex flex-col gap-3.5 p-2.5">
          {TOOL_GROUPS.map((group) => (
            <div key={group.titleKey} className="flex flex-col gap-0.5">
              <span
                className="px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                {t(group.titleKey)}
              </span>
              {group.items.map((item) => {
                const active = tool === item.id;
                const badgeCount = getBadgeCount(item.id);
                return (
                  <button
                    key={item.id}
                    type="button"
                    data-testid={`freebies-item-${item.id}`}
                    onClick={() => setTool(item.id)}
                    className="motehalo-focus-ring flex h-8 items-center justify-between gap-2 rounded-[9px] px-2.5 text-xs font-medium cursor-pointer transition-colors"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    }}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <span className="shrink-0">{item.icon}</span>
                      <span className="truncate">{t(item.labelKey)}</span>
                    </span>
                    {badgeCount > 0 && (
                      <span
                        className="inline-flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold"
                        style={{
                          backgroundColor:
                            item.id === "vault"
                              ? "var(--motehalo-warning-soft)"
                              : "var(--motehalo-accent-soft-strong)",
                          color:
                            item.id === "vault"
                              ? "var(--motehalo-warning-text)"
                              : "var(--motehalo-accent-text)",
                        }}
                      >
                        {badgeCount}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      }
    >
      <MoteHaloErrorBoundary
        resetKey={tool}
        title={t("freebies:page.errorTitle")}
        description={t("freebies:page.errorDesc")}
        fallbackActionLabel={tool !== "overview" ? t("freebies:page.backToOverview") : undefined}
        onFallbackAction={tool !== "overview" ? () => setTool("overview") : undefined}
      >
        {tool === "overview" && <OverviewStudio onJumpTool={setTool} />}
        {tool === "radar" && <RadarStudio onCreateVaultKeyFromOffer={handleSaveOfferToVault} />}
        {tool === "vault" && (
          <VaultStudio
            initialOffer={draftVaultOffer}
            onConsumeInitialOffer={() => setDraftVaultOffer(null)}
          />
        )}
        {tool === "policy" && <PolicyProxyStudio />}
      </MoteHaloErrorBoundary>
    </SplitWorkbenchLayout>
  );
};

export const FreebiesPage: React.FC = () => {
  const env = useAppEnvironment();
  const store = useScopedStore(() => createFreebiesStore(env, { deferEffects: true }));
  return (
    <FreebiesStoreContext.Provider store={store}>
      <FreebiesWorkbenchInner />
    </FreebiesStoreContext.Provider>
  );
};
