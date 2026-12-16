import React, { useEffect, useState } from "react";
import { Copy, Edit3, RefreshCw } from "lucide-react";
import { MoteButton, MoteDialogFrame, showMoteToast } from "@mote/core-design-system";
import { useRpcMutation, useRpcQuery } from "@mote/app-desktop-ipc";
import {
  type AccountDetailTab,
  type AccountDetailView,
  type AccountRiskEventKind,
  type DeviceFingerprintProfile,
  type ProxyBindingConfig,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";
import { DetailHeaderBar } from "./detail/DetailHeaderBar";
import { DetailLocalActivityTab } from "./detail/DetailLocalActivityTab";
import { DetailProfileEnvTab } from "./detail/DetailProfileEnvTab";
import { DetailQuotaTab } from "./detail/DetailQuotaTab";
import { DetailRiskTimelineTab } from "./detail/DetailRiskTimelineTab";

export interface AccountDetailDialogProps {
  readonly open?: boolean;
  readonly account: PublicAccountEnvelope | null | undefined;
  readonly section?: "all" | "models";
  readonly initialTab?: AccountDetailTab;
  readonly groupName?: string;
  readonly proxyBinding?: ProxyBindingConfig;
  readonly proxyProfiles?: readonly ProxyProfileView[];
  readonly fingerprintId?: string;
  readonly fingerprintProfiles?: readonly DeviceFingerprintProfile[];
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly busyRefresh?: boolean;
  readonly onClose: () => void;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenExternal: (url: string) => void;
  readonly onOpenEdit: () => void;
  readonly onRefreshAccount?: () => Promise<void>;
}

export const AccountDetailDialog: React.FC<AccountDetailDialogProps> = ({
  open,
  account,
  section = "all",
  initialTab = "quota",
  groupName,
  proxyBinding,
  proxyProfiles = [],
  fingerprintId,
  fingerprintProfiles = [],
  privacyMode,
  nowMs,
  busyRefresh = false,
  onClose,
  onCopyText,
  onOpenExternal,
  onOpenEdit,
  onRefreshAccount,
}) => {
  const isOpen = Boolean((open ?? Boolean(account)) && account);
  // @ephemeral-state: 弹窗打开时的分页由点击入口（普通详情或卡片风控区）决定，关闭后不持久化
  const [activeTab, setActiveTab] = useState<AccountDetailTab>(initialTab);
  const [detailOverride, setDetailOverride] = useState<AccountDetailView | null>(null);
  const [localRefreshing, setLocalRefreshing] = useState(false);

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
  const refreshing = busyRefresh || localRefreshing;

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
      showMoteToast("风控时间线节点已添加");
      return true;
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "添加记录失败");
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
      showMoteToast("备注已更新");
      return true;
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "更新备注失败");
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
      showMoteToast("已删除手动记录");
      return true;
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "删除记录失败");
      return false;
    }
  };

  const handleRefreshNow = async () => {
    if (!onRefreshAccount || refreshing) return;
    setLocalRefreshing(true);
    try {
      await onRefreshAccount();
      await detailQuery.refetch();
    } finally {
      setLocalRefreshing(false);
    }
  };

  return (
    <MoteDialogFrame
      open={isOpen}
      onClose={onClose}
      title={identity ? `${identity} 账号详情` : "账号详情"}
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
      footer={
        <>
          <MoteButton
            variant="secondary"
            icon={<Copy size={13} />}
            onClick={() => onCopyText(identity, "账号标识")}
          >
            复制账号
          </MoteButton>
          {onRefreshAccount && (
            <MoteButton
              variant="secondary"
              disabled={refreshing}
              data-testid="account-detail-refresh"
              icon={<RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />}
              onClick={() => void handleRefreshNow()}
            >
              {refreshing ? "刷新中..." : "立即刷新"}
            </MoteButton>
          )}
          <MoteButton variant="primary" icon={<Edit3 size={13} />} onClick={onOpenEdit}>
            编辑资料
          </MoteButton>
        </>
      }
    >
      <div
        className="min-h-0 flex-1 overflow-y-auto px-5 py-4"
        style={{ scrollbarGutter: "stable" }}
      >
        {account && activeTab === "quota" && (
          <DetailQuotaTab
            account={account}
            section={section}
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
            activity={detail?.localActivity}
          />
        )}
      </div>
    </MoteDialogFrame>
  );
};
