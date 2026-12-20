import "../../locales/zh-CN";
import React, { useState } from "react";
import { KeyRound, Plus, Shield, Trash2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { ClientPolicyModal } from "../connect/ClientPolicyModal";
import { DoctorPanel } from "../connect/DoctorPanel";
import { QuickConnectPanel } from "../connect/QuickConnectPanel";
import {
  formatCompactTokens,
  formatUsd,
  type CodexRevProxySnapshot,
  type RevProxyClient,
  type RevProxyClientPatch,
} from "../types";
import type { CodexRevProxyController } from "../useCodexRevProxy";
import { CodexRevProxySettingsTab } from "./CodexRevProxySettingsTab";

export interface CodexRevProxyAccessTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly controller: CodexRevProxyController;
  readonly onOpenOAuthBind: () => void;
}

export const CodexRevProxyAccessTab: React.FC<CodexRevProxyAccessTabProps> = ({
  snapshot,
  privacyMode,
  controller,
  onOpenOAuthBind,
}) => {
  useAppLocale();
  // @ephemeral-state: 新建/改名/移除弹窗与客户端策略弹窗的临时状态
  const [draft, setDraft] = useState<RevProxyClientPatch | null>(null);
  const [policyClient, setPolicyClient] = useState<RevProxyClient | null>(null);
  const busy = controller.busyAction !== null;

  const submitClient = async (patch: RevProxyClientPatch) => {
    const res = await controller.updateClient(patch);
    if (res) {
      setDraft(null);
      if (patch.action === "create") showMoteHaloToast(t("codex:revproxy.tabs.access.created"));
      else if (patch.action === "policy") showMoteHaloToast(t("codex:revproxy.tabs.access.policyApplied"));
    }
  };

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-access">
      <QuickConnectPanel
        snapshot={snapshot}
        onRevealApiKey={controller.revealApiKey}
        onCopyEndpoint={controller.copyEndpoint}
      />

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <div className="flex items-center gap-2">
            <KeyRound size={14} className="text-accent-ink" />
            <h3>{t("codex:revproxy.tabs.access.title")}</h3>
            <MoteHaloBadge tone="neutral">{t("codex:revproxy.tabs.access.count", { count: snapshot.config.clients.length })}</MoteHaloBadge>
          </div>
          <MoteHaloButton size="sm" variant="secondary" icon={<Plus size={12} />} disabled={busy} onClick={() => setDraft({ action: "create", name: "" })}>
            {t("codex:revproxy.tabs.access.addClient")}
          </MoteHaloButton>
        </div>

        <div className="flex flex-col divide-y divide-[var(--motehalo-border)]">
          {snapshot.config.clients.map((c) => {
            const hasLimits = Boolean(c.dailyCostLimitUsd || c.monthlyCostLimitUsd || c.dailyTokenLimit || c.allowedModels?.length || c.defaultReasoning || c.defaultServiceTier);
            const dayCostPct = c.dailyCostLimitUsd ? Math.min(100, ((c.dayCostUsd ?? 0) * 100) / c.dailyCostLimitUsd) : 0;
            const monthCostPct = c.monthlyCostLimitUsd ? Math.min(100, ((c.monthCostUsd ?? 0) * 100) / c.monthlyCostLimitUsd) : 0;
            return (
              <div key={c.id} className="flex flex-wrap items-center justify-between gap-3 py-2.5">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-xs font-semibold">{c.name}</span>
                    {!c.enabled && <MoteHaloBadge tone="neutral">{t("codex:revproxy.tabs.access.disabled")}</MoteHaloBadge>}
                    {hasLimits && <MoteHaloBadge tone="accent">{t("codex:revproxy.tabs.access.hasLimits")}</MoteHaloBadge>}
                    {c.defaultServiceTier === "priority" && <MoteHaloBadge tone="warning">Fast</MoteHaloBadge>}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    <span>{t("codex:revproxy.tabs.access.todayStats", { tokens: formatCompactTokens(c.dayTokens ?? 0), cost: formatUsd(c.dayCostUsd ?? 0) })}</span>
                    {c.dailyCostLimitUsd ? <span>{t("codex:revproxy.tabs.access.dayLimit", { cost: formatUsd(c.dailyCostLimitUsd) })}</span> : null}
                    {c.monthlyCostLimitUsd ? <span>{t("codex:revproxy.tabs.access.monthLimit", { used: formatUsd(c.monthCostUsd ?? 0), limit: formatUsd(c.monthlyCostLimitUsd) })}</span> : null}
                    {c.allowedModels?.length ? <span>{t("codex:revproxy.tabs.access.modelLimit", { models: c.allowedModels.join(", ") })}</span> : null}
                  </div>
                  {(c.dailyCostLimitUsd || c.monthlyCostLimitUsd) && (
                    <div className="mt-1.5 max-w-64">
                      <MoteHaloProgressBar
                        percent={Math.max(dayCostPct, monthCostPct)}
                        tone={Math.max(dayCostPct, monthCostPct) >= 85 ? "danger" : "accent"}
                        height={3}
                      />
                    </div>
                  )}
                </div>

                <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                  <MoteHaloButton size="sm" variant="secondary" disabled={busy || !c.enabled} onClick={() => void controller.copyApiKey(c.id)}>
                    {t("codex:revproxy.tabs.access.copyKey")}
                  </MoteHaloButton>
                  {c.id !== "default" && (
                    <>
                      <MoteHaloButton size="sm" variant="secondary" icon={<Shield size={11} />} disabled={busy} onClick={() => setPolicyClient(c)}>
                        {t("codex:revproxy.tabs.access.policy")}
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={() => setDraft({ action: "rename", id: c.id, name: c.name })}>
                        {t("codex:revproxy.tabs.access.rename")}
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={() => void submitClient({ action: "toggle", id: c.id, enabled: !c.enabled })}>
                        {c.enabled ? t("codex:revproxy.tabs.access.disable") : t("codex:revproxy.tabs.access.enable")}
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="danger" icon={<Trash2 size={11} />} disabled={busy} onClick={() => setDraft({ action: "remove", id: c.id, name: c.name })}>
                        {t("codex:revproxy.tabs.access.remove")}
                      </MoteHaloButton>
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      </section>

      <DoctorPanel
        snapshot={snapshot}
        busyAction={controller.busyAction}
        onRunDoctor={controller.runDoctor}
        onReloadEngine={controller.reloadEngine}
      />

      <CodexRevProxySettingsTab
        snapshot={snapshot}
        privacyMode={privacyMode}
        busyAction={controller.busyAction}
        onUpdateConfig={controller.updateConfig}
        onOpenOAuthBind={onOpenOAuthBind}
        onQuickRebindOAuth={controller.bindOAuth}
        onCheckEngine={controller.checkEngine}
        onDownloadEngine={controller.downloadEngine}
        onUninstallEngine={controller.uninstallEngine}
        onCopyEndpoint={controller.copyEndpoint}
        onCopyApiKey={() => controller.copyApiKey()}
      />

      <ClientPolicyModal
        client={policyClient}
        busy={busy}
        onClose={() => setPolicyClient(null)}
        onSave={submitClient}
      />

      <MoteHaloDialogFrame
        size="sm"
        tier="confirm"
        title={draft?.action === "remove" ? t("codex:revproxy.tabs.access.removeTitle") : draft?.action === "rename" ? t("codex:revproxy.tabs.access.renameTitle") : t("codex:revproxy.tabs.access.createTitle")}
        open={Boolean(draft)}
        onClose={() => setDraft(null)}
        footer={
          <MoteHaloButton
            size="sm"
            variant={draft?.action === "remove" ? "danger" : "primary"}
            disabled={busy || (draft?.action !== "remove" && !draft?.name?.trim())}
            onClick={() => draft && void submitClient(draft)}
          >
            {t("codex:revproxy.tabs.access.confirm")}
          </MoteHaloButton>
        }
      >
        {draft?.action === "remove" ? (
          <p className="text-xs">{t("codex:revproxy.tabs.access.removeDesc", { name: draft.name ?? "" })}</p>
        ) : (
          <MoteHaloInput
            placeholder={t("codex:revproxy.tabs.access.namePlaceholder")}
            value={draft?.name ?? ""}
            onChange={(e) => draft && setDraft({ ...draft, name: e.target.value })}
          />
        )}
      </MoteHaloDialogFrame>
    </div>
  );
};
