import React, { useState } from "react";
import { KeyRound, Plus, Shield, Trash2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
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
  // @ephemeral-state: 新建/改名/移除弹窗与客户端策略弹窗的临时状态
  const [draft, setDraft] = useState<RevProxyClientPatch | null>(null);
  const [policyClient, setPolicyClient] = useState<RevProxyClient | null>(null);
  const busy = controller.busyAction !== null;

  const submitClient = async (patch: RevProxyClientPatch) => {
    const res = await controller.updateClient(patch);
    if (res) {
      setDraft(null);
      if (patch.action === "create") showMoteHaloToast("已创建客户端专属密钥");
      else if (patch.action === "policy") showMoteHaloToast("客户端策略已实时生效");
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
            <h3>客户端密钥与预算管控</h3>
            <MoteHaloBadge tone="neutral">{snapshot.config.clients.length} 个客户端</MoteHaloBadge>
          </div>
          <MoteHaloButton size="sm" variant="secondary" icon={<Plus size={12} />} disabled={busy} onClick={() => setDraft({ action: "create", name: "" })}>
            添加客户端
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
                    {!c.enabled && <MoteHaloBadge tone="neutral">已停用</MoteHaloBadge>}
                    {hasLimits && <MoteHaloBadge tone="accent">已设策略</MoteHaloBadge>}
                    {c.defaultServiceTier === "priority" && <MoteHaloBadge tone="warning">Fast</MoteHaloBadge>}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    <span>今日 {formatCompactTokens(c.dayTokens ?? 0)} Token · {formatUsd(c.dayCostUsd ?? 0)}</span>
                    {c.dailyCostLimitUsd ? <span>日上限 {formatUsd(c.dailyCostLimitUsd)}</span> : null}
                    {c.monthlyCostLimitUsd ? <span>月 {formatUsd(c.monthCostUsd ?? 0)}/{formatUsd(c.monthlyCostLimitUsd)}</span> : null}
                    {c.allowedModels?.length ? <span>模型限 {c.allowedModels.join(", ")}</span> : null}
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
                    复制密钥
                  </MoteHaloButton>
                  {c.id !== "default" && (
                    <>
                      <MoteHaloButton size="sm" variant="secondary" icon={<Shield size={11} />} disabled={busy} onClick={() => setPolicyClient(c)}>
                        策略
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={() => setDraft({ action: "rename", id: c.id, name: c.name })}>
                        改名
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={() => void submitClient({ action: "toggle", id: c.id, enabled: !c.enabled })}>
                        {c.enabled ? "停用" : "启用"}
                      </MoteHaloButton>
                      <MoteHaloButton size="sm" variant="danger" icon={<Trash2 size={11} />} disabled={busy} onClick={() => setDraft({ action: "remove", id: c.id, name: c.name })}>
                        移除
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
        title={draft?.action === "remove" ? "移除客户端密钥？" : draft?.action === "rename" ? "重命名客户端" : "新建客户端密钥"}
        open={Boolean(draft)}
        onClose={() => setDraft(null)}
        footer={
          <MoteHaloButton
            size="sm"
            variant={draft?.action === "remove" ? "danger" : "primary"}
            disabled={busy || (draft?.action !== "remove" && !draft?.name?.trim())}
            onClick={() => draft && void submitClient(draft)}
          >
            确认
          </MoteHaloButton>
        }
      >
        {draft?.action === "remove" ? (
          <p className="text-xs">移除后「{draft.name}」的密钥将立即失效，历史统计仍会保留。</p>
        ) : (
          <MoteHaloInput
            placeholder="例如 OpenCode / Claude Code / Cursor"
            value={draft?.name ?? ""}
            onChange={(e) => draft && setDraft({ ...draft, name: e.target.value })}
          />
        )}
      </MoteHaloDialogFrame>
    </div>
  );
};
