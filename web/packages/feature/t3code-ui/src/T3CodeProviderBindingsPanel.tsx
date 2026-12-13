import React, { useCallback, useEffect, useState } from "react";
import { Layers, Loader2, RefreshCw, Unlink } from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import { MoteBadge, MoteButton, MoteDialogFrame, showMoteToast } from "@mote/core-design-system";
import type {
  T3CodeProviderInstanceView,
  T3CodeProviderWorkspaceView,
  T3CodeUsageSummaryResponse,
} from "./types";

export const T3CodeProviderBindingsModal: React.FC<{
  readonly open: boolean;
  readonly onClose: () => void;
}> = ({ open, onClose }) => {
  const env = useAppEnvironment();
  const [workspace, setWorkspace] = useState<T3CodeProviderWorkspaceView | null>(null); // @ephemeral-state: 弹窗实时加载数据
  const [usage, setUsage] = useState<T3CodeUsageSummaryResponse | null>(null); // @ephemeral-state: 弹窗只读快照
  const [loading, setLoading] = useState(false); // @ephemeral-state: 加载中指示
  const [busyId, setBusyId] = useState<string | null>(null); // @ephemeral-state: 单个绑定动作忙态
  const [selectedAccounts, setSelectedAccounts] = useState<Record<string, string>>({}); // @ephemeral-state: 弹窗表单草稿选择

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [ws, us] = await Promise.all([
        env.backend.call("t3code.listProviders", { t3InstanceId: "__default__" }),
        env.backend.call("t3code.usageSummary", { instanceId: "__default__", rangeDays: 30 }),
      ]);
      setWorkspace(ws);
      setUsage(us);
      const nextDraft: Record<string, string> = {};
      for (const p of ws.providers) {
        if (p.boundAccountId) {
          nextDraft[p.instanceId] = p.boundAccountId;
        }
      }
      setSelectedAccounts(nextDraft);
    } catch (err) {
      showMoteToast(
        `读取 T3 Code Provider 工作区失败：${err instanceof Error ? err.message : String(err)}`,
      );
    } finally {
      setLoading(false);
    }
  }, [env.backend]);

  useEffect(() => {
    if (open) {
      void loadData();
    }
  }, [open, loadData]);

  const handleBind = async (prov: T3CodeProviderInstanceView) => {
    const accountId = selectedAccounts[prov.instanceId];
    if (!accountId) {
      showMoteToast("请先选择要绑定的账号");
      return;
    }
    setBusyId(prov.instanceId);
    try {
      const ws = await env.backend.call("t3code.bindProvider", {
        t3InstanceId: "__default__",
        providerInstanceId: prov.instanceId,
        driver: prov.driver,
        displayName: prov.displayName,
        accountId,
      });
      setWorkspace(ws);
      showMoteToast(`已绑定 ${prov.displayName} Provider 凭据`);
    } catch (err) {
      showMoteToast(`绑定 Provider 失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleRemove = async (prov: T3CodeProviderInstanceView) => {
    setBusyId(prov.instanceId);
    try {
      const ws = await env.backend.call("t3code.removeProvider", {
        t3InstanceId: "__default__",
        providerInstanceId: prov.instanceId,
      });
      setWorkspace(ws);
      showMoteToast(`已解除 ${prov.displayName} 绑定`);
    } catch (err) {
      showMoteToast(`解除绑定失败：${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title="T3 Code Provider 绑定与只读用量"
      subtitle="将 Mote 中的 Codex / Antigravity 账号一键落盘绑定到 T3 Code 的 settings.json 与独立 shadow/acp 目录。"
      maxWidth="min(580px, 94vw)"
      fixedHeight="450px"
    >
      <div className="flex min-h-full flex-col gap-4">
        <div className="flex items-center justify-between gap-2 text-xs">
          <div className="truncate font-mono" style={{ color: "var(--mote-text-tertiary)" }}>
            状态目录：{workspace?.stateDir || "--"}
          </div>
          <MoteButton size="sm" variant="secondary" disabled={loading} onClick={() => void loadData()}>
            {loading ? <Loader2 size={13} className="animate-spin" /> : <RefreshCw size={13} />}
            刷新
          </MoteButton>
        </div>

        {loading && !workspace ? (
          <div
            className="flex flex-1 items-center justify-center gap-2 rounded-[10px] border p-6 text-xs"
            style={{
              borderColor: "var(--mote-border)",
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-secondary)",
            }}
          >
            <Loader2 size={14} className="animate-spin" style={{ color: "var(--mote-accent)" }} />
            <span>正在加载 T3 Code Provider 工作区...</span>
          </div>
        ) : (
        <>

        <div className="flex flex-col gap-2.5">
          {(workspace?.providers ?? []).map((prov) => {
            const options = (workspace?.bindableAccounts ?? []).filter((a) => a.platform === prov.driver);
            const busy = busyId === prov.instanceId;
            return (
              <div
                key={prov.instanceId}
                className="flex flex-col gap-2 rounded-[10px] border p-3"
                style={{
                  borderColor: "var(--mote-border)",
                  backgroundColor: "var(--mote-surface-subtle)",
                }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Layers size={14} style={{ color: "var(--mote-accent)" }} />
                    <span className="text-xs font-semibold">{prov.displayName}</span>
                    <MoteBadge tone="neutral">{prov.driver}</MoteBadge>
                    {prov.boundAccountId ? (
                      <MoteBadge tone="success">已绑定：{prov.boundAccountName || prov.boundAccountId}</MoteBadge>
                    ) : (
                      <MoteBadge tone="warning">未绑定</MoteBadge>
                    )}
                  </div>
                  {prov.boundAccountId ? (
                    <MoteButton
                      size="sm"
                      variant="ghost"
                      disabled={busy}
                      onClick={() => void handleRemove(prov)}
                    >
                      <Unlink size={12} />
                      解绑
                    </MoteButton>
                  ) : null}
                </div>

                <div className="flex items-center gap-2">
                  <select
                    aria-label={`选择 ${prov.displayName} 绑定账号`}
                    value={selectedAccounts[prov.instanceId] ?? ""}
                    onChange={(e) =>
                      setSelectedAccounts((prev) => ({ ...prev, [prov.instanceId]: e.target.value }))
                    }
                    className="h-8 flex-1 rounded-[8px] border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: "var(--mote-border)",
                      backgroundColor: "var(--mote-surface)",
                      color: "var(--mote-text-primary)",
                    }}
                  >
                    <option value="">
                      {options.length > 0 ? `选择 ${prov.driver} 账号...` : `请先在 ${prov.driver} 页面添加账号`}
                    </option>
                    {options.map((acc) => (
                      <option key={acc.accountId} value={acc.accountId}>
                        {acc.title}
                        {acc.planLabel ? ` [${acc.planLabel}]` : ""}
                        {typeof acc.remainingPct === "number" ? ` · 剩余 ${acc.remainingPct}%` : ""}
                      </option>
                    ))}
                  </select>
                  <MoteButton
                    size="sm"
                    variant="primary"
                    disabled={busy || !selectedAccounts[prov.instanceId]}
                    onClick={() => void handleBind(prov)}
                  >
                    {busy ? <Loader2 size={12} className="animate-spin" /> : null}
                    应用绑定
                  </MoteButton>
                </div>
              </div>
            );
          })}
        </div>

        <div
          className="flex flex-col gap-1.5 rounded-[10px] border p-3 text-xs"
          style={{ borderColor: "var(--mote-border)", backgroundColor: "var(--mote-surface-subtle)" }}
        >
          <div className="flex items-center justify-between">
            <span className="font-semibold">只读本地用量与模型快照</span>
            {usage?.fromCache ? <MoteBadge tone="neutral">离线缓存</MoteBadge> : null}
          </div>
          {usage?.summary?.providers && usage.summary.providers.length > 0 ? (
            <div className="flex flex-col gap-1 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
              <div>
                已探测 {usage.summary.providerCount ?? usage.summary.providers.length} 个 Provider · 共{" "}
                {usage.summary.totalModels ?? 0} 个可用模型
              </div>
              {usage.summary.providers.map((item, idx) => (
                <div key={`${item.instanceId ?? idx}`} className="flex items-center justify-between font-mono text-[10px]">
                  <span>
                    {item.displayName || item.instanceId} ({item.driver})
                  </span>
                  <span>
                    {item.status || "unknown"} · {item.modelCount ?? 0} models
                  </span>
                </div>
              ))}
            </div>
          ) : (
            <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
              {usage?.error || "暂无本地 T3 Code 用量缓存"}
            </div>
          )}
        </div>
        </>
        )}
      </div>
    </MoteDialogFrame>
  );
};
