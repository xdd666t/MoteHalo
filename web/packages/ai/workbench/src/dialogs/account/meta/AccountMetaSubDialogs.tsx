import React, { Suspense, useEffect, useState } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast, useRetainedPresence } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../../locales/zh-CN";
import {
  useAIStore,
  type AccountGroup,
  type AccountTag,
  type DeviceFingerprintProfile,
  type PlatformSnapshot,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import {
  AccountMetaDialog,
  FingerprintVaultDialog,
  GroupTagManagerDialog,
  ProxyPoolDialog,
} from "../../../lazyDialogs";
import { computeInfraBindingCounts, useInfraVaultHandlers } from "../../infra/useInfraVaultHandlers";

// @ephemeral-state: 弹窗内临时打开的二级管理浮层，仅在当前编辑会话内有效
type NestedMetaDialogKind = "groups" | "tags" | "proxies" | "fingerprints" | null;

export interface AccountMetaWithSubDialogsProps {
  readonly env: AppEnvironment;
  readonly open?: boolean;
  readonly account?: PublicAccountEnvelope;
  readonly snapshot?: PlatformSnapshot;
  readonly platformId: string;
  readonly privacy: boolean;
  readonly allGroups: readonly AccountGroup[];
  readonly allTags: readonly AccountTag[];
  readonly groupUsageCountsByPlatform?: Readonly<Record<string, Readonly<Record<string, number>>>>;
  readonly tagUsageCountsByPlatform: Readonly<Record<string, Readonly<Record<string, number>>>>;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fpProfiles: readonly DeviceFingerprintProfile[];
  readonly onRefreshProxies?: () => void;
  readonly onRefreshFingerprints?: () => void;
  readonly copyText: (text: string, label?: string) => void;
  readonly onClose: () => void;
}

export const AccountMetaWithSubDialogs: React.FC<AccountMetaWithSubDialogsProps> = ({
  env,
  open = true,
  account,
  snapshot,
  platformId,
  privacy,
  allGroups,
  allTags,
  groupUsageCountsByPlatform,
  tagUsageCountsByPlatform,
  proxyProfiles,
  fpProfiles,
  onRefreshProxies,
  onRefreshFingerprints,
  copyText,
  onClose,
}) => {
  useAppLocale();
  const [nestedKind, setNestedKind] = useState<NestedMetaDialogKind>(null);
  const nestedPresence = useRetainedPresence(nestedKind, "modal");
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const updateAccountMeta = useAIStore((s) => s.updateAccountMeta);
  const setAccountProxy = useAIStore((s) => s.setAccountProxy);
  const setAccountFingerprint = useAIStore((s) => s.setAccountFingerprint);
  const upsertGroup = useAIStore((s) => s.upsertGroup);
  const deleteGroup = useAIStore((s) => s.deleteGroup);
  const upsertTag = useAIStore((s) => s.upsertTag);
  const deleteTag = useAIStore((s) => s.deleteTag);

  useEffect(() => {
    setNestedKind(null);
  }, [account?.id, platformId]);

  const fallbackTags = platformId ? Object.keys(tagUsageCountsByPlatform[platformId] ?? {}) : [];
  const effectivePlatform = account?.platform ?? platformId;
  const effectiveProxies = snapshot?.proxyProfiles ?? proxyProfiles;
  const effectiveFingerprints = snapshot?.fingerprintProfiles ?? fpProfiles;

  const refreshProxiesAndPlatform = async () => {
    if (effectivePlatform) await loadPlatform(effectivePlatform);
    onRefreshProxies?.();
  };

  const refreshFingerprintsAndPlatform = async () => {
    if (effectivePlatform) await loadPlatform(effectivePlatform);
    onRefreshFingerprints?.();
  };

  const {
    proxyInstanceCounts,
    proxyAccountCounts,
    fingerprintInstanceCounts,
    fingerprintAccountCounts,
  } = computeInfraBindingCounts(snapshot);
  const { proxyHandlers, fingerprintHandlers } = useInfraVaultHandlers({
    env,
    onReloadProxies: refreshProxiesAndPlatform,
    onReloadFingerprints: refreshFingerprintsAndPlatform,
    onReloadPlatformDefault: refreshProxiesAndPlatform,
  });

  return (
    <>
      <AccountMetaDialog
        open={open}
        account={account}
        groups={snapshot?.groups ?? allGroups}
        groupCounts={effectivePlatform ? groupUsageCountsByPlatform?.[effectivePlatform] : undefined}
        tags={snapshot?.tags ?? allTags}
        fallbackTags={fallbackTags}
        proxyProfiles={effectiveProxies}
        fingerprintProfiles={effectiveFingerprints}
        accountProxy={account ? snapshot?.accountProxies?.[account.id] : undefined}
        accountFingerprintId={account ? snapshot?.accountFingerprints?.[account.id] : undefined}
        privacyMode={privacy}
        onClose={onClose}
        onSaveMeta={async (notes, tags, groupId) => {
          if (!account) return false;
          try {
            await updateAccountMeta(account.platform, account.id, { notes, tags, groupId });
            showMoteHaloToast(t("aiWorkbench:accountBridges.metaSaved"));
            return true;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveMetaFailed"));
            return false;
          }
        }}
        onSaveAccountProxy={async (plat, id, binding) => {
          try {
            await setAccountProxy(plat, id, binding);
            return true;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveProxyFailed"));
            return false;
          }
        }}
        onSaveAccountFingerprint={async (plat, id, fpId) => {
          try {
            await setAccountFingerprint(plat, id, fpId);
            return true;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveFpFailed"));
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
        onCreateGroup={async (plat, name) => {
          try {
            const nextSnap = await upsertGroup(plat, name);
            const target = name.trim().toLowerCase();
            const matched = nextSnap.groups.find((g) => g.name.trim().toLowerCase() === target);
            return matched?.id ?? null;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.createGroupFailed"));
            return null;
          }
        }}
        onRenameGroup={async (plat, id, name) => {
          try {
            await upsertGroup(plat, name, id);
            showMoteHaloToast(t("aiWorkbench:accountBridges.groupRenamed"));
            return true;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveGroupFailed"));
            return false;
          }
        }}
        onDeleteGroup={async (plat, id) => {
          try {
            await deleteGroup(plat, id);
            showMoteHaloToast(t("aiWorkbench:accountBridges.groupDeleted"));
            return true;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.deleteGroupFailed"));
            return false;
          }
        }}
        onProbeProxy={async (binding) => {
          try {
            return await env.backend.call("ai.probeProxyBinding", {
              platform: account?.platform ?? "",
              bindAccountId: account?.id ?? "",
              binding,
            });
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.probeProxyFailed"));
            return null;
          }
        }}
        onGenerateFingerprint={async (name) => {
          if (!account) return null;
          try {
            const created = await env.backend.call("ai.generateFingerprint", {
              name,
              platformHint: account.platform,
            });
            await refreshFingerprintsAndPlatform();
            showMoteHaloToast(t("aiWorkbench:accountBridges.fpGeneratedToast", { name: created.name }));
            return created;
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.generateFpFailed"));
            return null;
          }
        }}
        onOpenGroupManager={() => setNestedKind("groups")}
        onOpenTagManager={() => setNestedKind("tags")}
        onOpenProxyPool={() => setNestedKind("proxies")}
        onOpenFingerprintVault={() => setNestedKind("fingerprints")}
      />

      <Suspense fallback={null}>
        {nestedPresence.present && (nestedPresence.value === "groups" || nestedPresence.value === "tags") && (
          <GroupTagManagerDialog
            open={nestedPresence.open}
            initialPlatform={effectivePlatform}
            initialTab={nestedPresence.value}
            traceManager={env.traceManager}
            groups={allGroups}
            tags={allTags}
            groupUsageCountsByPlatform={groupUsageCountsByPlatform}
            tagUsageCountsByPlatform={tagUsageCountsByPlatform}
            onClose={() => setNestedKind(null)}
            onUpsertGroup={async (plat, name, id) => {
              try {
                await upsertGroup(plat, name, id);
                if (id) showMoteHaloToast(t("aiWorkbench:accountBridges.groupRenamed"));
                return true;
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveGroupFailed"));
                return false;
              }
            }}
            onDeleteGroup={async (plat, id) => {
              try {
                await deleteGroup(plat, id);
                showMoteHaloToast(t("aiWorkbench:accountBridges.groupDeleted"));
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.deleteGroupFailed"));
              }
            }}
            onUpsertTag={async (plat, name, id) => {
              try {
                await upsertTag(plat, name, id);
                return name;
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.saveTagFailed"));
                return null;
              }
            }}
            onDeleteTag={async (plat, id) => {
              try {
                await deleteTag(plat, id);
                showMoteHaloToast(t("aiWorkbench:accountBridges.tagDeleted"));
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:accountBridges.deleteTagFailed"));
              }
            }}
          />
        )}

        {nestedPresence.present && nestedPresence.value === "proxies" && (
          <ProxyPoolDialog
            open={nestedPresence.open}
            platform={effectivePlatform}
            proxyProfiles={effectiveProxies}
            platformDefaultProxy={snapshot?.platformProxy}
            proxyInstanceCounts={proxyInstanceCounts}
            proxyAccountCounts={proxyAccountCounts}
            onClose={() => setNestedKind(null)}
            {...proxyHandlers}
          />
        )}

        {nestedPresence.present && nestedPresence.value === "fingerprints" && (
          <FingerprintVaultDialog
            open={nestedPresence.open}
            platform={effectivePlatform}
            profiles={effectiveFingerprints}
            fingerprintInstanceCounts={fingerprintInstanceCounts}
            fingerprintAccountCounts={fingerprintAccountCounts}
            onClose={() => setNestedKind(null)}
            {...fingerprintHandlers}
            onCopyText={(t, lbl) => copyText(t, lbl)}
          />
        )}
      </Suspense>
    </>
  );
};
