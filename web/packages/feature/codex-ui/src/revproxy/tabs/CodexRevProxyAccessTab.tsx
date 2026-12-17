import React, { useState } from "react";
import { KeyRound, Plus, Shield, Trash2 } from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteInput, MoteProgressBar, showMoteToast } from "@mote/core-design-system";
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
      if (patch.action === "create") showMoteToast("已创建客户端专属密钥");
      else if (patch.action === "policy") showMoteToast("客户端策略已实时生效");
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
            <MoteBadge tone="neutral">{snapshot.config.clients.length} 个客户端</MoteBadge>
          </div>
          <MoteButton size="sm" variant="secondary" icon={<Plus size={12} />} disabled={busy} onClick={() => setDraft({ action: "create", name: "" })}>
            添加客户端
          </MoteButton>
        </div>

        <div className="flex flex-col divide-y divide-[var(--mote-border)]">
          {snapshot.config.clients.map((c) => {
            const hasLimits = Boolean(c.dailyCostLimitUsd || c.monthlyCostLimitUsd || c.dailyTokenLimit || c.allowedModels?.length || c.defaultReasoning || c.defaultServiceTier);
            const dayCostPct = c.dailyCostLimitUsd ? Math.min(100, ((c.dayCostUsd ?? 0) * 100) / c.dailyCostLimitUsd) : 0;
            const monthCostPct = c.monthlyCostLimitUsd ? Math.min(100, ((c.monthCostUsd ?? 0) * 100) / c.monthlyCostLimitUsd) : 0;
            return (
              <div key={c.id} className="flex flex-wrap items-center justify-between gap-3 py-2.5">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-xs font-semibold">{c.name}</span>
                    {!c.enabled && <MoteBadge tone="neutral">已停用</MoteBadge>}
                    {hasLimits && <MoteBadge tone="accent">已设策略</MoteBadge>}
                    {c.defaultServiceTier === "priority" && <MoteBadge tone="warning">Fast</MoteBadge>}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    <span>今日 {formatCompactTokens(c.dayTokens ?? 0)} Token · {formatUsd(c.dayCostUsd ?? 0)}</span>
                    {c.dailyCostLimitUsd ? <span>日上限 {formatUsd(c.dailyCostLimitUsd)}</span> : null}
                    {c.monthlyCostLimitUsd ? <span>月 {formatUsd(c.monthCostUsd ?? 0)}/{formatUsd(c.monthlyCostLimitUsd)}</span> : null}
                    {c.allowedModels?.length ? <span>模型限 {c.allowedModels.join(", ")}</span> : null}
                  </div>
                  {(c.dailyCostLimitUsd || c.monthlyCostLimitUsd) && (
                    <div className="mt-1.5 max-w-64">
                      <MoteProgressBar
                        percent={Math.max(dayCostPct, monthCostPct)}
                        tone={Math.max(dayCostPct, monthCostPct) >= 85 ? "danger" : "accent"}
                        height={3}
                      />
                    </div>
                  )}
                </div>

                <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                  <MoteButton size="sm" variant="secondary" disabled={busy || !c.enabled} onClick={() => void controller.copyApiKey(c.id)}>
                    复制密钥
                  </MoteButton>
                  {c.id !== "default" && (
                    <>
                      <MoteButton size="sm" variant="secondary" icon={<Shield size={11} />} disabled={busy} onClick={() => setPolicyClient(c)}>
                        策略
                      </MoteButton>
                      <MoteButton size="sm" variant="secondary" disabled={busy} onClick={() => setDraft({ action: "rename", id: c.id, name: c.name })}>
                        改名
                      </MoteButton>
                      <MoteButton size="sm" variant="secondary" disabled={busy} onClick={() => void submitClient({ action: "toggle", id: c.id, enabled: !c.enabled })}>
                        {c.enabled ? "停用" : "启用"}
                      </MoteButton>
                      <MoteButton size="sm" variant="danger" icon={<Trash2 size={11} />} disabled={busy} onClick={() => setDraft({ action: "remove", id: c.id, name: c.name })}>
                        移除
                      </MoteButton>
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

      <MoteDialogFrame
        size="sm"
        tier="confirm"
        title={draft?.action === "remove" ? "移除客户端密钥？" : draft?.action === "rename" ? "重命名客户端" : "新建客户端密钥"}
        open={Boolean(draft)}
        onClose={() => setDraft(null)}
        footer={
          <MoteButton
            size="sm"
            variant={draft?.action === "remove" ? "danger" : "primary"}
            disabled={busy || (draft?.action !== "remove" && !draft?.name?.trim())}
            onClick={() => draft && void submitClient(draft)}
          >
            确认
          </MoteButton>
        }
      >
        {draft?.action === "remove" ? (
          <p className="text-xs">移除后「{draft.name}」的密钥将立即失效，历史统计仍会保留。</p>
        ) : (
          <MoteInput
            placeholder="例如 OpenCode / Claude Code / Cursor"
            value={draft?.name ?? ""}
            onChange={(e) => draft && setDraft({ ...draft, name: e.target.value })}
          />
        )}
      </MoteDialogFrame>
    </div>
  );
};
