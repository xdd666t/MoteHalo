import React, { useEffect, useState } from "react";
import { Shield } from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput } from "@motehalo/core-design-system";
import type { RevProxyClient, RevProxyClientPatch } from "../types";

export interface ClientPolicyModalProps {
  readonly client: RevProxyClient | null;
  readonly busy: boolean;
  readonly onClose: () => void;
  readonly onSave: (patch: RevProxyClientPatch) => Promise<void>;
}

export const ClientPolicyModal: React.FC<ClientPolicyModalProps> = ({ client, busy, onClose, onSave }) => {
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
      title={`客户端策略管控 · ${client?.name ?? ""}`}
      subtitle="在本地网关层 O(1) 实时生效，无需重启引擎，防止单一工具刷爆整池"
      icon={<Shield size={16} className="text-accent-ink" />}
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={onClose}>
            取消
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="primary" disabled={busy} onClick={() => void handleSubmit()}>
            保存策略
          </MoteHaloButton>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs">
        <div className="grid grid-cols-3 gap-2.5">
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              日费用上限 ($)
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="0.5"
              placeholder="0 不限"
              value={dailyCost}
              onChange={(e) => setDailyCost(e.target.value)}
              className="font-mono"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              月费用上限 ($)
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="1"
              placeholder="0 不限"
              value={monthlyCost}
              onChange={(e) => setMonthlyCost(e.target.value)}
              className="font-mono"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              日 Token 上限
            </span>
            <MoteHaloInput
              type="number"
              min={0}
              step="10000"
              placeholder="0 不限"
              value={dailyTokens}
              onChange={(e) => setDailyTokens(e.target.value)}
              className="font-mono"
            />
          </label>
        </div>

        <label className="flex flex-col gap-1">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            允许模型白名单（逗号分隔，支持前缀通配如 gpt-5*，留空不限）
          </span>
          <MoteHaloInput
            placeholder="例如 gpt-5*, o3-mini"
            value={allowedModels}
            onChange={(e) => setAllowedModels(e.target.value)}
            className="font-mono"
          />
        </label>

        <div className="grid grid-cols-2 gap-2.5">
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              专属推理强度覆写
            </span>
            <select className="rp-select w-full" value={reasoning} onChange={(e) => setReasoning(e.target.value)}>
              <option value="">继承全局设置</option>
              <option value="none">none（关闭推理）</option>
              <option value="low">low（快速）</option>
              <option value="medium">medium（均衡）</option>
              <option value="high">high（深度）</option>
              <option value="xhigh">xhigh（极深）</option>
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              专属服务层级（Fast Mode）
            </span>
            <select className="rp-select w-full" value={tier} onChange={(e) => setTier(e.target.value)}>
              <option value="">继承全局设置</option>
              <option value="auto">auto（自动）</option>
              <option value="default">default（标准）</option>
              <option value="priority">priority（Fast Mode）</option>
            </select>
          </label>
        </div>
      </div>
    </MoteHaloDialogFrame>
  );
};
