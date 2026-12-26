import React, { useEffect, useState } from "react";
import { MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import { useRpcMutation, useRpcQuery } from "@motehalo/app-desktop-ipc";
import {
  type AccountDetailTab,
  type AccountDetailView,
  type AccountRiskEventKind,
  type DeviceFingerprintProfile,
  type ProxyBindingConfig,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { DetailHeaderBar } from "./detail/DetailHeaderBar";
import { DetailLocalActivityTab } from "./detail/DetailLocalActivityTab";
import { DetailProfileEnvTab } from "./detail/DetailProfileEnvTab";
import { DetailQuotaTab } from "./detail/DetailQuotaTab";
import { DetailRiskTimelineTab } from "./detail/DetailRiskTimelineTab";

export interface AccountDetailDialogProps {
  readonly open?: boolean;
  readonly account: PublicAccountEnvelope | null | undefined;
  readonly initialTab?: AccountDetailTab;
  readonly groupName?: string;
  readonly proxyBinding?: ProxyBindingConfig;
  readonly proxyProfiles?: readonly ProxyProfileView[];
  readonly fingerprintId?: string;
  readonly fingerprintProfiles?: readonly DeviceFingerprintProfile[];
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onClose: () => void;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenExternal: (url: string) => void;
  readonly onOpenEdit: () => void;
}

export const AccountDetailDialog: React.FC<AccountDetailDialogProps> = ({
  open,
  account,
  initialTab = "quota",
  groupName,
  proxyBinding,
  proxyProfiles = [],
  fingerprintId,
  fingerprintProfiles = [],
  privacyMode,
  nowMs,
  onClose,
  onCopyText,
  onOpenExternal,
  onOpenEdit,
}) => {
  useAppLocale();
  const isOpen = Boolean((open ?? Boolean(account)) && account);
  // @ephemeral-state: 弹窗打开时的分页由点击入口（普通详情或卡片风控区）决定，关闭后不持久化
  const [activeTab, setActiveTab] = useState<AccountDetailTab>(initialTab);
  const [detailOverride, setDetailOverride] = useState<AccountDetailView | null>(null);

  const accountKey = account ? `${account.platform}:${account.id}` : "";
  const refreshSig = account
    ? `${account.lastRefreshedAt}:${account.status ?? ""}:${account.requiresReauth ? 1 : 0}:${account.quotaError ?? ""}`
    : "";

  useEffect(() => {
    if (!isOpen) return;
    setActiveTab(initialTab);
    setDetailOverride(null);
  }, [isOpen, accountKey, initialTab]);

  const detailQuery = useRpcQuery(
    "ai.getAccountDetail",
    account ? { platform: account.platform, accountId: account.id } : undefined,
    {
      enabled: isOpen && Boolean(account),
      queryKey: ["ai.getAccountDetail", accountKey, refreshSig],
      staleTime: 0,
    },
  );

  useEffect(() => {
    if (detailQuery.data) {
      setDetailOverride(detailQuery.data);
    }
  }, [detailQuery.data]);

  const addManualMut = useRpcMutation("ai.addAccountRiskEvent");
  const updateNoteMut = useRpcMutation("ai.updateAccountRiskEventNote");
  const deleteManualMut = useRpcMutation("ai.deleteAccountRiskEvent");

  const detail = detailOverride ?? detailQuery.data;
  const identity = account ? account.projection.title || account.identity || account.id : "";
  const mutating = addManualMut.isPending || updateNoteMut.isPending || deleteManualMut.isPending;

  const handleAddManual = async (input: {
    readonly kind: AccountRiskEventKind;
    readonly summary: string;
    readonly note?: string;
  }): Promise<boolean> => {
    if (!account) return false;
    try {
      const next = await addManualMut.mutateAsync({
        platform: account.platform,
        accountId: account.id,
        kind: input.kind,
        summary: input.summary,
        note: input.note,
      });
      setDetailOverride(next);
      showMoteHaloToast(t("aiWorkbench:detail.riskAddedToast"));
      return true;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:detail.addRecordFailed"), { tone: "error" });
      return false;
    }
  };

  const handleUpdateNote = async (eventId: string, note: string): Promise<boolean> => {
    if (!account) return false;
    try {
      const next = await updateNoteMut.mutateAsync({
        platform: account.platform,
        accountId: account.id,
        eventId,
        note,
      });
      setDetailOverride(next);
      showMoteHaloToast(t("aiWorkbench:detail.noteUpdatedToast"));
      return true;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:detail.updateNoteFailed"), { tone: "error" });
      return false;
    }
  };

  const handleDeleteManual = async (eventId: string): Promise<boolean> => {
    if (!account) return false;
    try {
      const next = await deleteManualMut.mutateAsync({
        platform: account.platform,
        accountId: account.id,
        eventId,
      });
      setDetailOverride(next);
      showMoteHaloToast(t("aiWorkbench:detail.manualDeletedToast"));
      return true;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:detail.deleteRecordFailed"), { tone: "error" });
      return false;
    }
  };

  return (
    <MoteHaloDialogFrame
      open={isOpen}
      onClose={onClose}
      title={identity ? t("aiWorkbench:detail.dialogTitleWithId", { id: identity }) : t("aiWorkbench:detail.dialogTitle")}
      maxWidth="min(800px, 94vw)"
      fixedHeight="min(620px, 88vh)"
      surfaceStyle={{ width: "min(800px, 94vw)" }}
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden p-0"
      testId="account-detail-dialog"
      customHeader={
        account ? (
          <DetailHeaderBar
            account={account}
            groupName={groupName}
            privacyMode={privacyMode}
            nowMs={nowMs}
            activeTab={activeTab}
            riskSummary={detail?.riskSummary}
            riskCount={detail?.riskTimeline.length ?? 0}
            onChangeTab={setActiveTab}
            onClose={onClose}
          />
        ) : undefined
      }
    >
      <div
        className="min-h-0 flex-1 overflow-y-auto px-5 py-4"
        style={{ scrollbarGutter: "stable" }}
      >
        {account && activeTab === "quota" && (
          <DetailQuotaTab
            account={account}
            privacyMode={privacyMode}
            nowMs={nowMs}
            onCopyText={onCopyText}
            onOpenExternal={onOpenExternal}
            onJumpToRiskTimeline={() => setActiveTab("risk")}
          />
        )}
        {account && activeTab === "risk" && (
          <DetailRiskTimelineTab
            loading={detailQuery.isLoading}
            isError={detailQuery.isError}
            errorMessage={detailQuery.error instanceof Error ? detailQuery.error.message : undefined}
            onRetry={() => void detailQuery.refetch()}
            summary={detail?.riskSummary}
            events={detail?.riskTimeline ?? []}
            nowMs={nowMs}
            mutating={mutating}
            onCopyText={onCopyText}
            onAddManualEvent={handleAddManual}
            onUpdateNote={handleUpdateNote}
            onDeleteManualEvent={handleDeleteManual}
          />
        )}
        {account && activeTab === "profile" && (
          <DetailProfileEnvTab
            account={account}
            groupName={groupName}
            privacyMode={privacyMode}
            proxyBinding={proxyBinding}
            proxyProfiles={proxyProfiles}
            fingerprintId={fingerprintId}
            fingerprintProfiles={fingerprintProfiles}
            onCopyText={onCopyText}
            onOpenEdit={onOpenEdit}
          />
        )}
        {account && activeTab === "local" && (
          <DetailLocalActivityTab
            loading={detailQuery.isLoading}
            isError={detailQuery.isError}
            errorMessage={detailQuery.error instanceof Error ? detailQuery.error.message : undefined}
            onRetry={() => void detailQuery.refetch()}
            activity={detail?.localActivity}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
