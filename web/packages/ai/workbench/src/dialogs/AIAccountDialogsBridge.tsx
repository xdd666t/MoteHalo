import React from "react";
import type { AppEnvironment } from "@mote/app-desktop-ipc";
import { MoteConfirmDialog, showMoteToast } from "@mote/core-design-system";
import {
  getAIPlatformPlugin,
  maskIdentity,
  useAIStore,
  type AccountGroup,
  type AccountTag,
  type AIDialogRequest,
  type DeviceFingerprintProfile,
  type GlobalAISettings,
  type PlatformDescriptor,
  type PlatformSnapshot,
  type ProxyProfileView,
} from "@mote/ai-sdk";
import {
  AccountDetailDialog,
  AccountLaunchDialog,
  AccountMetaDialog,
  BackupExportDialog,
  GroupTagManagerDialog,
  ImportWizardDialog,
  RecycleBinDialog,
  SwitchHistoryDialog,
} from "../lazyDialogs";

export interface DialogBridgeCommonProps {
  readonly env: AppEnvironment;
  readonly activeDialog: AIDialogRequest;
  readonly snapshot?: PlatformSnapshot;
  readonly globalSettings: GlobalAISettings;
  readonly privacy: boolean;
  readonly catalog: readonly PlatformDescriptor[];
  readonly nowMs: number;
  readonly allGroups: readonly AccountGroup[];
  readonly allTags: readonly AccountTag[];
  readonly tagUsageCountsByPlatform: Readonly<Record<string, Readonly<Record<string, number>>>>;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fpProfiles: readonly DeviceFingerprintProfile[];
  readonly copyText: (text: string, label?: string) => void;
  readonly openExternal: (url: string) => void;
  readonly pickClientExe: (label: string) => Promise<string | null>;
  readonly pickDirectory: (title: string) => Promise<string | null>;
}

export const AIAccountDialogsBridge: React.FC<DialogBridgeCommonProps> = ({
  env,
  activeDialog,
  snapshot,
  globalSettings,
  privacy,
  catalog,
  nowMs,
  allGroups,
  allTags,
  tagUsageCountsByPlatform,
  proxyProfiles,
  fpProfiles,
  copyText,
  openExternal,
  pickClientExe,
  pickDirectory,
}) => {
  const closeDialog = useAIStore((s) => s.closeDialog);
  const openDialog = useAIStore((s) => s.openDialog);
  const busySwitchKey = useAIStore((s) => s.busySwitchKey);
  const busyRefreshKey = useAIStore((s) => s.busyRefreshKey);
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const switchAccount = useAIStore((s) => s.switchAccount);
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const deleteAccounts = useAIStore((s) => s.deleteAccounts);
  const updateAccountMeta = useAIStore((s) => s.updateAccountMeta);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const setAccountProxy = useAIStore((s) => s.setAccountProxy);
  const setAccountFingerprint = useAIStore((s) => s.setAccountFingerprint);
  const upsertGroup = useAIStore((s) => s.upsertGroup);
  const deleteGroup = useAIStore((s) => s.deleteGroup);
  const upsertTag = useAIStore((s) => s.upsertTag);
  const deleteTag = useAIStore((s) => s.deleteTag);

  const platformId = "platform" in activeDialog ? activeDialog.platform : undefined;
  const accountId = "accountId" in activeDialog ? activeDialog.accountId : undefined;
  const account = snapshot && accountId ? snapshot.accounts.find((a) => a.id === accountId) : undefined;

  switch (activeDialog.kind) {
    case "import":
      return (
        <ImportWizardDialog
          open
          platform={activeDialog.platform}
          initialTab={activeDialog.initialTab}
          snapshot={snapshot}
          onClose={closeDialog}
        />
      );
    case "export":
      return (
        <BackupExportDialog
          open
          initialTab={activeDialog.initialTab}
          platform={activeDialog.platform}
          accountIds={activeDialog.accountIds}
          singleAccountLabel={activeDialog.singleAccountLabel}
          onClose={closeDialog}
        />
      );
    case "detail": {
      const groupName = account?.groupId ? snapshot?.groups.find((g) => g.id === account.groupId)?.name : undefined;
      const acctKey = account ? `${account.platform}:${account.id}` : "";
      return (
        <AccountDetailDialog
          open
          account={account}
          section={activeDialog.section ?? "all"}
          initialTab={activeDialog.initialTab ?? "quota"}
          groupName={groupName}
          proxyBinding={account ? snapshot?.accountProxies?.[account.id] : undefined}
          proxyProfiles={snapshot?.proxyProfiles ?? proxyProfiles}
          fingerprintId={account ? snapshot?.accountFingerprints?.[account.id] : undefined}
          fingerprintProfiles={snapshot?.fingerprintProfiles ?? fpProfiles}
          privacyMode={privacy}
          nowMs={nowMs}
          busyRefresh={Boolean(acctKey && busyRefreshKey === acctKey)}
          onClose={closeDialog}
          onCopyText={copyText}
          onOpenExternal={openExternal}
          onOpenEdit={() => {
            if (account) openDialog({ kind: "meta", platform: account.platform, accountId: account.id });
          }}
          onRefreshAccount={
            account && account.projection.canRefresh
              ? async () => {
                  try {
                    await refreshAccount(account.platform, account.id, true);
                    showMoteToast("账号状态与配额已刷新");
                  } catch (err) {
                    showMoteToast(err instanceof Error ? err.message : "刷新失败");
                  }
                }
              : undefined
          }
        />
      );
    }
    case "meta": {
      const fallbackTags = platformId ? Object.keys(tagUsageCountsByPlatform[platformId] ?? {}) : [];
      return (
        <AccountMetaDialog
          open
          account={account}
          groups={snapshot?.groups ?? allGroups}
          tags={snapshot?.tags ?? allTags}
          fallbackTags={fallbackTags}
          proxyProfiles={snapshot?.proxyProfiles ?? proxyProfiles}
          fingerprintProfiles={snapshot?.fingerprintProfiles ?? fpProfiles}
          accountProxy={account ? snapshot?.accountProxies?.[account.id] : undefined}
          accountFingerprintId={account ? snapshot?.accountFingerprints?.[account.id] : undefined}
          onClose={closeDialog}
          onSaveMeta={async (notes, tags, groupId) => {
            if (!account) return false;
            try {
              await updateAccountMeta(account.platform, account.id, { notes, tags, groupId });
              showMoteToast("账号资料已保存");
              return true;
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "保存资料失败");
              return false;
            }
          }}
          onSaveAccountProxy={async (plat, id, binding) => {
            try {
              await setAccountProxy(plat, id, binding);
              return true;
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "保存代理绑定失败");
              return false;
            }
          }}
          onSaveAccountFingerprint={async (plat, id, fpId) => {
            try {
              await setAccountFingerprint(plat, id, fpId);
              return true;
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "保存设备指纹绑定失败");
              return false;
            }
          }}
          onCreateTag={async (plat, name) => {
            try {
              await upsertTag(plat, name);
              return name;
            } catch {
              return null;
            }
          }}
          onOpenTagManager={() =>
            openDialog({
              kind: "group_tags",
              platform: account?.platform ?? catalog[0]?.id ?? "",
              initialTab: "tags",
            })
          }
        />
      );
    }
    case "launch":
      return (
        <AccountLaunchDialog
          target={{
            platform: activeDialog.platform,
            accountId: activeDialog.accountId,
            accountLabel:
              activeDialog.accountLabel || account?.projection.title || account?.identity || activeDialog.accountId,
            partitionKey: account?.partitionKey,
          }}
          traceManager={env.traceManager}
          client={snapshot?.client}
          settings={globalSettings}
          platformSettings={snapshot?.platformSettings}
          busy={busySwitchKey === `${activeDialog.platform}:${activeDialog.accountId}`}
          onClose={closeDialog}
          onExecuteSwitch={async (opts) => {
            try {
              const res = await switchAccount(opts);
              const baseMsg = res.message || `已切换至 ${res.accountLabel}`;
              const text = res.restartWarn ? `${baseMsg}（${res.restartWarn}）` : baseMsg;
              if (res.restartWarn && res.restartWarn.includes("路径")) {
                showMoteToast(text, {
                  tone: "warning",
                  duration: 8000,
                  action: {
                    label: "去指定路径",
                    onClick: () => openDialog({ kind: "settings", initialTab: "general" }),
                  },
                });
              } else {
                showMoteToast(text);
              }
              return true;
            } catch (err) {
              const msg = err instanceof Error ? err.message : "切号失败";
              if (msg.includes("路径") && msg.includes("AI 中心设置")) {
                showMoteToast(msg, {
                  tone: "warning",
                  duration: 8000,
                  action: {
                    label: "去指定路径",
                    onClick: () => openDialog({ kind: "settings", initialTab: "general" }),
                  },
                });
              } else {
                showMoteToast(msg);
              }
              return false;
            }
          }}
          onPickClientExe={pickClientExe}
          onPickDirectory={pickDirectory}
          onSaveCustomPath={async (pathKey, exePath) => {
            await updateGlobalSettings({
              ...globalSettings,
              customClientPaths: { ...(globalSettings.customClientPaths ?? {}), [pathKey]: exePath },
            });
            await loadPlatform(activeDialog.platform);
          }}
          onCopyText={(t, lbl) => copyText(t, lbl)}
        />
      );
    case "delete_confirm": {
      const platLabel = getAIPlatformPlugin(activeDialog.platform)?.displayName ?? activeDialog.platform;
      return (
        <MoteConfirmDialog
          open
          title="移入加密回收站"
          description={`确定将 ${platLabel}「${maskIdentity(activeDialog.label, privacy)}」移入加密回收站吗？凭据副本将被保留，可随时在回收站无损恢复，不会影响本机官方客户端登录文件。`}
          confirmLabel="移入回收站"
          danger
          onCancel={closeDialog}
          onConfirm={() => {
            closeDialog();
            void deleteAccounts(activeDialog.platform, activeDialog.ids)
              .then(() => showMoteToast("已移入加密回收站"))
              .catch((err) => showMoteToast(err instanceof Error ? err.message : "移入回收站失败"));
          }}
        />
      );
    }
    case "group_tags":
      return (
        <GroupTagManagerDialog
          open
          initialPlatform={activeDialog.platform}
          initialTab={activeDialog.initialTab}
          traceManager={env.traceManager}
          groups={allGroups}
          tags={allTags}
          tagUsageCountsByPlatform={tagUsageCountsByPlatform}
          onClose={closeDialog}
          onUpsertGroup={async (plat, name, id) => {
            try {
              await upsertGroup(plat, name, id);
              return true;
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "保存分组失败");
              return false;
            }
          }}
          onDeleteGroup={async (plat, id) => {
            try {
              await deleteGroup(plat, id);
              showMoteToast("分组已删除");
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "删除分组失败");
            }
          }}
          onUpsertTag={async (plat, name, id) => {
            try {
              await upsertTag(plat, name, id);
              return name;
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "保存标签失败");
              return null;
            }
          }}
          onDeleteTag={async (plat, id) => {
            try {
              await deleteTag(plat, id);
              showMoteToast("标签已删除");
            } catch (err) {
              showMoteToast(err instanceof Error ? err.message : "删除标签失败");
            }
          }}
        />
      );
    case "recycle":
      return (
        <RecycleBinDialog
          open
          initialPlatform={activeDialog.platform}
          privacyMode={privacy}
          onClose={closeDialog}
        />
      );
    case "history":
      return (
        <SwitchHistoryDialog
          open
          initialPlatform={activeDialog.platform}
          privacyMode={privacy}
          onClose={closeDialog}
        />
      );
    default:
      return null;
  }
};
