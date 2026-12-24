import "../../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Shield } from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { RevProxyClient, RevProxyClientPatch } from "../types";

export interface ClientPolicyModalProps {
  readonly client: RevProxyClient | null;
  readonly busy: boolean;
  readonly onClose: () => void;
  readonly onSave: (patch: RevProxyClientPatch) => Promise<void>;
}

export const ClientPolicyModal: React.FC<ClientPolicyModalProps> = ({ client, busy, onClose, onSave }) => {
  useAppLocale();
  // @ephemeral-state: 弹窗内待提交的客户端配额与模型管控草稿
  const [dailyCost, setDailyCost] = useState("");
  const [monthlyCost, setMonthlyCost] = useState("");
  const [dailyTokens, setDailyTokens] = useState("");
  const [allowedModels, setAllowedModels] = useState("");
  const [reasoning, setReasoning] = useState("");
  const [tier, setTier] = useState("");

  useEffect(() => {
    if (!client) return;
    setDailyCost(client.dailyCostLimitUsd ? String(client.dailyCostLimitUsd) : "");
    setMonthlyCost(client.monthlyCostLimitUsd ? String(client.monthlyCostLimitUsd) : "");
    setDailyTokens(client.dailyTokenLimit ? String(client.dailyTokenLimit) : "");
    setAllowedModels((client.allowedModels ?? []).join(", "));
    setReasoning(client.defaultReasoning ?? "");
    setTier(client.defaultServiceTier ?? "");
  }, [client]);

  const handleSubmit = async () => {
    if (!client) return;
    const models = allowedModels
      .split(/[,，\n]/)
      .map((s) => s.trim())
      .filter(Boolean);
    await onSave({
      action: "policy",
      id: client.id,
      dailyCostLimitUsd: Math.max(0, Number(dailyCost) || 0),
      monthlyCostLimitUsd: Math.max(0, Number(monthlyCost) || 0),
      dailyTokenLimit: Math.max(0, Math.floor(Number(dailyTokens) || 0)),
      allowedModels: models,
      modelAliases: client.modelAliases,
      defaultReasoning: reasoning,
      defaultServiceTier: tier,
    });
    onClose();
  };

  return (
    <MoteHaloDialogFrame
      open={Boolean(client)}
      onClose={onClose}
      size="sm"
      maxWidth="500px"
      title={t("codex:revproxy.connect.policyTitle", { name: client?.name ?? "" })}
      subtitle={t("codex:revproxy.connect.policySubtitle")}
      icon={<Shield size={16} className="text-accent-ink" />}
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={onClose}>
            {t("codex:revproxy.connect.cancel")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="primary" disabled={busy} onClick={() => void handleSubmit()}>
            {t("codex:revproxy.connect.savePolicy")}
          </MoteHaloButton>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs">
        <div className="grid grid-cols-3 gap-2.5">
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.connect.dailyCost")}
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="0.5"
              placeholder={t("codex:revproxy.connect.unlimitedPlaceholder")}
              value={dailyCost}
              onChange={(e) => setDailyCost(e.target.value)}
              className="font-mono"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.connect.monthlyCost")}
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="1"
              placeholder={t("codex:revproxy.connect.unlimitedPlaceholder")}
              value={monthlyCost}
              onChange={(e) => setMonthlyCost(e.target.value)}
              className="font-mono"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.connect.dailyTokens")}
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="10000"
              placeholder={t("codex:revproxy.connect.unlimitedPlaceholder")}
              value={dailyTokens}
              onChange={(e) => setDailyTokens(e.target.value)}
              className="font-mono"
            />
          </label>
        </div>

        <label className="flex flex-col gap-1">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:revproxy.connect.allowedModels")}
          </span>
          <MoteHaloInput
            placeholder={t("codex:revproxy.connect.allowedModelsPlaceholder")}
            value={allowedModels}
            onChange={(e) => setAllowedModels(e.target.value)}
            className="font-mono"
          />
        </label>

        <div className="grid grid-cols-2 gap-2.5">
          <div className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.connect.reasoningOverride")}
            </span>
            <MoteHaloSelect
              compact
              aria-label={t("codex:revproxy.connect.reasoningOverride")}
              value={reasoning}
              onValueChange={setReasoning}
              style={{ backgroundColor: "var(--motehalo-surface)" }}
              className="rounded-[8px] pl-2.5 pr-2 text-xs"
            >
              <option value="">{t("codex:revproxy.connect.inheritGlobal")}</option>
              <option value="none">{t("codex:revproxy.connect.rNone")}</option>
              <option value="low">{t("codex:revproxy.connect.rLow")}</option>
              <option value="medium">{t("codex:revproxy.connect.rMedium")}</option>
              <option value="high">{t("codex:revproxy.connect.rHigh")}</option>
              <option value="xhigh">{t("codex:revproxy.connect.rXhigh")}</option>
            </MoteHaloSelect>
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.connect.tierOverride")}
            </span>
            <MoteHaloSelect
              compact
              aria-label={t("codex:revproxy.connect.tierOverride")}
              value={tier}
              onValueChange={setTier}
              style={{ backgroundColor: "var(--motehalo-surface)" }}
              className="rounded-[8px] pl-2.5 pr-2 text-xs"
            >
              <option value="">{t("codex:revproxy.connect.inheritGlobal")}</option>
              <option value="auto">{t("codex:revproxy.connect.tAuto")}</option>
              <option value="default">{t("codex:revproxy.connect.tDefault")}</option>
              <option value="priority">{t("codex:revproxy.connect.tPriority")}</option>
            </MoteHaloSelect>
          </div>
        </div>
      </div>
    </MoteHaloDialogFrame>
  );
};
