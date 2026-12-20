import React from "react";
import type { PlatformSnapshot } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { openPlatformUsageWindow } from "@motehalo/ai-usage";
import { AIEmptyState } from "./components/AIEmptyState";
import { SortableAccountGrid } from "./components/SortableAccountGrid";
import { CompactAccountGrid } from "./views/CompactAccountGrid";
import { CompactAccountTable } from "./views/CompactAccountTable";
import type { WorkbenchController } from "./useWorkbenchController";

export interface WorkbenchAccountsViewProps {
  readonly ctrl: WorkbenchController;
  readonly snapshot: PlatformSnapshot;
}

export const WorkbenchAccountsView: React.FC<WorkbenchAccountsViewProps> = ({ ctrl, snapshot }) => {
  useAppLocale();
  const {
    cleanPlatform,
    env,
    plugin,
    viewMode,
    visibleAccounts,
    visibleKeys,
    selectedKeySet,
    isSelectionMode,
    hasActiveFilter,
    canDragSort,
    tableRows,
    compactItems,
    activeRefreshKey,
    busySwitchKey,
    busyCheckinId,
    busyIds,
    activeAccountId,
    recommendedId,
    nowMs,
    privacy,
    groupNameMap,
    proxyNameMap,
    fpNameMap,
    usageSummaries,
    platformUsage,
    resetFilter,
    openDialog,
    toggleSelect,
    selectAll,
    clearSelection,
    copyText,
    openExternal,
    handleImportLocal,
    handleReorder,
    handleSwitch,
    handleRefreshOne,
    handleReauth,
    handleCheckinOne,
  } = ctrl;

  if (visibleAccounts.length === 0) {
    return (
      <AIEmptyState
        singlePlatform={cleanPlatform}
        defaultPlatform={cleanPlatform}
        hasActiveFilter={hasActiveFilter}
        onResetFilters={resetFilter}
        onOpenImportFile={(p) => openDialog({ kind: "import", platform: p, initialTab: "file" })}
        onOpenImportOAuth={(p) => openDialog({ kind: "import", platform: p, initialTab: "oauth" })}
        onImportLocal={() => void handleImportLocal()}
      />
    );
  }

  if (viewMode === "list") {
    const leadingListRow = plugin?.renderLeadingGridCard?.({
      variant: "list",
      snapshot,
      privacyMode: privacy,
      nowMs,
      onRefreshPlatform: async () => {
        await ctrl.toolbarCtx?.refresh();
      },
    });
    return (
      <CompactAccountTable
        singlePlatform={cleanPlatform}
        canDragSort={canDragSort}
        rows={tableRows}
        leadingRow={leadingListRow}
        selectedKeys={selectedKeySet}
        busyRefreshKey={activeRefreshKey}
        busySwitchKey={busySwitchKey}
        busyCheckinId={busyCheckinId}
        onReorder={(_p, orderedIds) => handleReorder(orderedIds)}
        onToggleSelect={(p, id) => toggleSelect(p, id)}
        onToggleSelectAll={() =>
          visibleKeys.every((key) => selectedKeySet.has(key))
            ? clearSelection(cleanPlatform)
            : selectAll(
                cleanPlatform,
                visibleAccounts.map((a) => a.id),
              )
        }
        onCopyIdentity={(id) => copyText(id, t("aiWorkbench:common.accountId"))}
        onOpenDetail={(p, id, initialTab) =>
          openDialog({ kind: "detail", platform: p, accountId: id, initialTab })
        }
        onSwitch={(_p, id) => void handleSwitch(id)}
        onOpenLaunchOptions={(p, id, label) =>
          openDialog({ kind: "launch", platform: p, accountId: id, accountLabel: label })
        }
        onExport={(p, id, label) =>
          openDialog({
            kind: "export",
            initialTab: "export",
            platform: p,
            accountIds: [id],
            singleAccountLabel: label,
          })
        }
        onEdit={(p, id) => openDialog({ kind: "meta", platform: p, accountId: id })}
        onRefresh={(_p, id) => void handleRefreshOne(id)}
        onCheckin={
          snapshot.descriptor.supportsCheckin ? (_p, id) => void handleCheckinOne(id) : undefined
        }
        onDelete={(p, id, label) =>
          openDialog({ kind: "delete_confirm", platform: p, ids: [id], label })
        }
      />
    );
  }

  if (viewMode === "compact") {
    const leadingCompactCard = plugin?.renderLeadingGridCard?.({
      variant: "compact",
      snapshot,
      privacyMode: privacy,
      nowMs,
      onRefreshPlatform: async () => {
        await ctrl.toolbarCtx?.refresh();
      },
    });
    return (
      <CompactAccountGrid
        singlePlatform={cleanPlatform}
        canDragSort={canDragSort}
        selectionMode={isSelectionMode}
        items={compactItems}
        leadingSlot={leadingCompactCard}
        selectedKeys={selectedKeySet}
        busyRefreshKey={activeRefreshKey}
        busySwitchKey={busySwitchKey}
        busyCheckinId={busyCheckinId}
        onReorder={(_p, orderedIds) => handleReorder(orderedIds)}
        onToggleSelect={(p, id) => toggleSelect(p, id)}
        onCopyIdentity={(id) => copyText(id, t("aiWorkbench:common.accountId"))}
        onOpenDetail={(p, id, initialTab) =>
          openDialog({ kind: "detail", platform: p, accountId: id, initialTab })
        }
        onSwitch={(_p, id) => void handleSwitch(id)}
        onOpenLaunchOptions={(p, id, label) =>
          openDialog({ kind: "launch", platform: p, accountId: id, accountLabel: label })
        }
        onRefresh={(_p, id) => void handleRefreshOne(id)}
        onCheckin={
          snapshot.descriptor.supportsCheckin ? (_p, id) => void handleCheckinOne(id) : undefined
        }
        onExport={(p, id, label) =>
          openDialog({
            kind: "export",
            initialTab: "export",
            platform: p,
            accountIds: [id],
            singleAccountLabel: label,
          })
        }
      />
    );
  }

  const leadingGridCard = plugin?.renderLeadingGridCard?.({
    variant: "grid",
    snapshot,
    privacyMode: privacy,
    nowMs,
    onRefreshPlatform: async () => {
      await ctrl.toolbarCtx?.refresh();
    },
  });

  return (
    <SortableAccountGrid
      items={visibleAccounts}
      leadingSlot={leadingGridCard}
      canDragSort={canDragSort}
      selectionMode={isSelectionMode}
      onToggleSelect={(id) => toggleSelect(cleanPlatform, id)}
      onOpenRiskTimeline={(id) =>
        openDialog({
          kind: "detail",
          platform: cleanPlatform,
          accountId: id,
          initialTab: "risk",
        })
      }
      onReorder={handleReorder}
      renderCard={(acc, sortable) => {
        const key = `${cleanPlatform}:${acc.id}`;
        const px = snapshot.accountProxies[acc.id];
        const proxyLabel =
          px?.mode === "profile" && px.profileId
            ? proxyNameMap.get(px.profileId)
            : px?.mode === "direct"
              ? t("aiWorkbench:common.direct")
              : undefined;
        const fpId = snapshot.accountFingerprints[acc.id];
        const fingerprintLabel = fpId ? fpNameMap.get(fpId) : undefined;
        const usageSummary =
          usageSummaries?.[acc.id] ??
          usageSummaries?.[acc.identity] ??
          usageSummaries?.[acc.identity.toLowerCase()];

        const ctx = {
          account: acc,
          descriptor: snapshot.descriptor,
          isActive: activeAccountId === acc.id,
          isRecommended: recommendedId === acc.id,
          isSelected: selectedKeySet.has(key),
          isBusy: Boolean(busyIds[acc.id]),
          busyRefresh: activeRefreshKey === key,
          busySwitch: busySwitchKey === key,
          busyCheckin: busyCheckinId === key || busyCheckinId === acc.id,
          sortable,
          nowMs,
          privacyMode: privacy,
          groupName: acc.groupId ? groupNameMap.get(acc.groupId) : undefined,
          proxyLabel,
          fingerprintLabel,
          usageSummary,
          usageCurrency: platformUsage.currencyByPlatform[cleanPlatform] ?? platformUsage.currency,
          usageFxRate: platformUsage.fxRateByPlatform[cleanPlatform] ?? platformUsage.fxRate,
          onToggleSelect: () => toggleSelect(cleanPlatform, acc.id),
          onCopyIdentity: (identity: string) => copyText(identity, t("aiWorkbench:common.accountId")),
          onSwitch: () => void handleSwitch(acc.id),
          onRefresh: () => void handleRefreshOne(acc.id),
          onReauth: () => handleReauth(acc.id),
          onDelete: (label?: string) =>
            openDialog({
              kind: "delete_confirm",
              platform: cleanPlatform,
              ids: [acc.id],
              label: label || acc.projection.title || acc.identity || acc.id,
            }),
          onOpenDetail: (initialTab?: "quota" | "risk" | "profile" | "local") =>
            openDialog({ kind: "detail", platform: cleanPlatform, accountId: acc.id, initialTab }),
          onOpenMeta: () => openDialog({ kind: "meta", platform: cleanPlatform, accountId: acc.id }),
          onOpenLaunch: (label?: string) =>
            openDialog({
              kind: "launch",
              platform: cleanPlatform,
              accountId: acc.id,
              accountLabel: label || acc.projection.title || acc.identity || acc.id,
            }),
          onExport: (label: string) =>
            openDialog({
              kind: "export",
              initialTab: "export",
              platform: cleanPlatform,
              accountIds: [acc.id],
              singleAccountLabel: label,
            }),
          onOpenUsage: snapshot.descriptor.supportsUsage
            ? (accountKey?: string) =>
                void openPlatformUsageWindow(env, cleanPlatform, accountKey || acc.identity || acc.id)
            : undefined,
          onCheckin: snapshot.descriptor.supportsCheckin
            ? () => void handleCheckinOne(acc.id)
            : undefined,
          onOpenExternal: openExternal,
          onCopyText: copyText,
        };

        if (plugin?.renderAccountCard) {
          return plugin.renderAccountCard(ctx);
        }
        return (
          <div
            key={acc.id}
            className="rounded-[14px] p-3 text-xs"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            {acc.projection.title || acc.identity || acc.id}
          </div>
        );
      }}
    />
  );
};
