import "./locales/zh-CN";
import React, { useCallback, useEffect, useState } from "react";
import { Layers, Loader2, RefreshCw, Unlink } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { getAIPlatformPlugin } from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloSelect, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  T3CodeProviderInstanceView,
  T3CodeProviderWorkspaceView,
  T3CodeUsageSummaryResponse,
} from "./types";

const KNOWN_DRIVER_LABELS: Readonly<Record<string, string>> = {
  codex: "Codex",
  antigravity: "Antigravity",
};

function formatDriverLabel(driver: string): string {
  const pluginName = getAIPlatformPlugin(driver)?.displayName;
  if (pluginName) return pluginName;
  const normalized = driver.trim().toLowerCase();
  if (!normalized) return driver;
  return KNOWN_DRIVER_LABELS[normalized] ?? normalized.charAt(0).toUpperCase() + normalized.slice(1);
}

export const T3CodeProviderBindingsModal: React.FC<{
  readonly open: boolean;
  readonly onClose: () => void;
}> = ({ open, onClose }) => {
  const locale = useAppLocale();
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
      showMoteHaloToast(
        t("t3code:modal.loadFailed", { err: err instanceof Error ? err.message : String(err) }),
      );
    } finally {
      setLoading(false);
    }
  }, [env.backend]);

  useEffect(() => {
    if (open) {
      void loadData();
    }
  }, [open, locale, loadData]);

  const handleBind = async (prov: T3CodeProviderInstanceView) => {
    const accountId = selectedAccounts[prov.instanceId];
    if (!accountId) {
      showMoteHaloToast(t("t3code:modal.selectAccountFirst"));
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
      showMoteHaloToast(t("t3code:modal.bindSuccess", { name: prov.displayName }));
    } catch (err) {
      showMoteHaloToast(t("t3code:modal.bindFailed", { err: err instanceof Error ? err.message : String(err) }));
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
      showMoteHaloToast(t("t3code:modal.unbindSuccess", { name: prov.displayName }));
    } catch (err) {
      showMoteHaloToast(t("t3code:modal.unbindFailed", { err: err instanceof Error ? err.message : String(err) }));
    } finally {
      setBusyId(null);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("t3code:modal.title")}
      subtitle={t("t3code:modal.subtitle")}
      maxWidth="min(580px, 94vw)"
      fixedHeight="450px"
    >
      <div className="flex min-h-full flex-col gap-4">
        <div className="flex items-center justify-between gap-2 text-xs">
          <div
            title={t("t3code:modal.stateDir", { dir: workspace?.stateDir || "--" })}
            className="truncate font-mono"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {t("t3code:modal.stateDir", { dir: workspace?.stateDir || "--" })}
          </div>
          <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={() => void loadData()}>
            {loading ? <Loader2 size={13} className="animate-spin" /> : <RefreshCw size={13} />}
            {t("t3code:modal.refresh")}
          </MoteHaloButton>
        </div>

        {loading && !workspace ? (
          <div
            className="flex flex-1 items-center justify-center gap-2 rounded-[10px] border p-6 text-xs"
            style={{
              borderColor: "var(--motehalo-border)",
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-secondary)",
            }}
          >
            <Loader2 size={14} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            <span>{t("t3code:modal.loading")}</span>
          </div>
        ) : (
        <>

        <div className="flex flex-col gap-2.5">
          {(workspace?.providers ?? []).map((prov) => {
            const options = (workspace?.bindableAccounts ?? []).filter((a) => a.platform === prov.driver);
            const busy = busyId === prov.instanceId;
            const driverLabel = formatDriverLabel(prov.driver);
            return (
              <div
                key={prov.instanceId}
                className="flex flex-col gap-2 rounded-[10px] border p-3"
                style={{
                  borderColor: "var(--motehalo-border)",
                  backgroundColor: "var(--motehalo-surface-subtle)",
                }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Layers size={14} style={{ color: "var(--motehalo-accent-text)" }} />
                    <span className="text-xs font-semibold">{prov.displayName}</span>
                    <MoteHaloBadge tone="neutral">{driverLabel}</MoteHaloBadge>
                    {prov.boundAccountId ? (
                      <MoteHaloBadge tone="success">{t("t3code:modal.boundBadge", { name: prov.boundAccountName || prov.boundAccountId })}</MoteHaloBadge>
                    ) : (
                      <MoteHaloBadge tone="warning">{t("t3code:modal.unboundBadge")}</MoteHaloBadge>
                    )}
                  </div>
                  {prov.boundAccountId ? (
                    <MoteHaloButton
                      size="sm"
                      variant="ghost"
                      disabled={busy}
                      onClick={() => void handleRemove(prov)}
                    >
                      <Unlink size={12} />
                      {t("t3code:modal.unbind")}
                    </MoteHaloButton>
                  ) : null}
                </div>

                <div className="flex items-center gap-2">
                  <MoteHaloSelect
                    compact
                    aria-label={t("t3code:modal.selectAria", { name: prov.displayName })}
                    value={selectedAccounts[prov.instanceId] ?? ""}
                    onValueChange={(val) =>
                      setSelectedAccounts((prev) => ({ ...prev, [prov.instanceId]: val }))
                    }
                    className="h-8 min-w-0 flex-1 rounded-[8px] px-2.5 text-xs"
                    style={{
                      borderColor: "var(--motehalo-border)",
                      backgroundColor: "var(--motehalo-surface)",
                      color: "var(--motehalo-text-primary)",
                    }}
                  >
                    <option value="">
                      {options.length > 0
                        ? t("t3code:modal.selectPlaceholder", { driver: driverLabel })
                        : t("t3code:modal.addAccountFirst", { driver: driverLabel })}
                    </option>
                    {options.map((acc) => (
                      <option key={acc.accountId} value={acc.accountId}>
                        {acc.title}
                        {acc.planLabel ? ` [${acc.planLabel}]` : ""}
                        {typeof acc.remainingPct === "number" ? ` · ${t("t3code:modal.remainingPct", { pct: acc.remainingPct })}` : ""}
                      </option>
                    ))}
                  </MoteHaloSelect>
                  <MoteHaloButton
                    size="sm"
                    variant="primary"
                    disabled={busy || !selectedAccounts[prov.instanceId]}
                    onClick={() => void handleBind(prov)}
                  >
                    {busy ? <Loader2 size={12} className="animate-spin" /> : null}
                    {t("t3code:modal.applyBind")}
                  </MoteHaloButton>
                </div>
              </div>
            );
          })}
        </div>

        <div
          className="flex flex-col gap-1.5 rounded-[10px] border p-3 text-xs"
          style={{ borderColor: "var(--motehalo-border)", backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          <div className="flex items-center justify-between">
            <span className="font-semibold">{t("t3code:modal.usageTitle")}</span>
            {usage?.fromCache ? <MoteHaloBadge tone="neutral">{t("t3code:modal.offlineCache")}</MoteHaloBadge> : null}
          </div>
          {usage?.summary?.providers && usage.summary.providers.length > 0 ? (
            <div className="flex flex-col gap-1 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <div>
                {t("t3code:modal.usageSummary", {
                  providers: usage.summary.providerCount ?? usage.summary.providers.length,
                  models: usage.summary.totalModels ?? 0,
                })}
              </div>
              {usage.summary.providers.map((item, idx) => (
                <div key={`${item.instanceId ?? idx}`} className="flex items-center justify-between font-mono text-[10px]">
                  <span>
                    {item.displayName || item.instanceId} ({formatDriverLabel(item.driver ?? "")})
                  </span>
                  <span>
                    {item.status || "unknown"} · {item.modelCount ?? 0} models
                  </span>
                </div>
              ))}
            </div>
          ) : (
            <div
              data-testid="t3code-usage-empty-hint"
              className="text-[11px]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              {usage?.errorCode === "no_local_usage_snapshot"
                ? t("t3code:modal.noLocalUsageSnapshot")
                : usage?.error || t("t3code:modal.noUsageCache")}
            </div>
          )}
        </div>
        </>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
