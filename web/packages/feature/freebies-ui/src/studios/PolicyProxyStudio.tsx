import "../locales/zh-CN";
import React, { useEffect, useRef, useState } from "react";
import { Activity, Pencil, Plus, Save, Trash2 } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloConfirmDialog,
  MoteHaloDialogFrame,
  MoteHaloInput,
  MoteHaloSelect,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { FreebiesStoreContext } from "../store/freebiesStore";
import { formatShortTime, type PolicyConfig, type ProxyView } from "../types";

export const PolicyProxyStudio: React.FC = () => {
  useAppLocale();
  const snapshot = FreebiesStoreContext.useSelector((s) => s.snapshot);
  const busyProxyIds = FreebiesStoreContext.useSelector((s) => s.busyProxyIds);
  const updatePolicy = FreebiesStoreContext.useSelector((s) => s.updatePolicy);
  const upsertProxy = FreebiesStoreContext.useSelector((s) => s.upsertProxy);
  const deleteProxy = FreebiesStoreContext.useSelector((s) => s.deleteProxy);
  const testProxy = FreebiesStoreContext.useSelector((s) => s.testProxy);

  const [policy, setPolicy] = useState<PolicyConfig | null>(snapshot?.policy ?? null);
  const [hoursDraft, setHoursDraft] = useState(() => String(snapshot?.policy?.autoRefreshFeedHours ?? 6));
  const [proxyDialogOpen, setProxyDialogOpen] = useState(false);
  const [editingProxy, setEditingProxy] = useState<ProxyView | null>(null);
  const [pName, setPName] = useState("");
  const [pScheme, setPScheme] = useState<"http" | "https" | "socks5" | "socks5h">("http");
  const [pHost, setPHost] = useState("127.0.0.1");
  const [pPort, setPPort] = useState("7890");
  const [pUser, setPUser] = useState("");
  const [pPass, setPPass] = useState("");
  const [pEnabled, setPEnabled] = useState(true);
  const [deleteProxyTarget, setDeleteProxyTarget] = useState<ProxyView | null>(null);
  const [deletingProxy, setDeletingProxy] = useState(false);
  const deleteProxyBusyRef = useRef(false);

  const boundKeysCount = deleteProxyTarget
    ? (snapshot?.vaultKeys ?? []).filter((k) => k.proxyId === deleteProxyTarget.id).length
    : 0;

  const handleConfirmDeleteProxy = async () => {
    if (!deleteProxyTarget || deleteProxyBusyRef.current) return;
    const targetId = deleteProxyTarget.id;
    deleteProxyBusyRef.current = true;
    setDeletingProxy(true);
    try {
      await deleteProxy(targetId);
      setDeleteProxyTarget(null);
    } finally {
      deleteProxyBusyRef.current = false;
      setDeletingProxy(false);
    }
  };

  useEffect(() => {
    if (snapshot?.policy) {
      setPolicy(snapshot.policy);
      setHoursDraft(String(snapshot.policy.autoRefreshFeedHours));
    }
  }, [snapshot?.policy]);

  const resolveClampedHours = (raw: string, fallback = 6): number => {
    if (raw.trim() === "") return fallback;
    const parsed = Number(raw);
    if (!Number.isFinite(parsed)) return fallback;
    return Math.max(1, Math.min(72, Math.round(parsed)));
  };

  const openCreateProxy = () => {
    setEditingProxy(null);
    setPName("");
    setPScheme("http");
    setPHost("127.0.0.1");
    setPPort("7890");
    setPUser("");
    setPPass("");
    setPEnabled(true);
    setProxyDialogOpen(true);
  };

  const openEditProxy = (proxy: ProxyView) => {
    setEditingProxy(proxy);
    setPName(proxy.name);
    setPScheme(proxy.scheme || "http");
    setPHost(proxy.host);
    setPPort(String(proxy.port));
    setPUser(proxy.username ?? "");
    setPPass("");
    setPEnabled(proxy.enabled);
    setProxyDialogOpen(true);
  };

  const handleSaveProxy = async () => {
    const ok = await upsertProxy({
      id: editingProxy?.id,
      name: pName.trim(),
      scheme: pScheme,
      host: pHost.trim(),
      port: Number(pPort) || 0,
      username: pUser.trim(),
      password: pPass || undefined,
      enabled: pEnabled,
    });
    if (ok) setProxyDialogOpen(false);
  };

  return (
    <div className="flex flex-col gap-3.5 p-4" data-testid="freebies-policy-studio">
      {/* 情报源自动同步策略 */}
      {policy && (
        <MoteHaloCard className="p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 className="text-[14px] font-semibold">{t("freebies:policy.autoSyncTitle")}</h3>
              <p className="mt-0.5 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("freebies:policy.autoSyncDesc")}
              </p>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("freebies:policy.intervalLabel")}
              </span>
              <MoteHaloInput
                type="number"
                min={1}
                max={72}
                aria-label={t("freebies:policy.intervalLabel")}
                value={hoursDraft}
                onChange={(e) => setHoursDraft(e.target.value)}
                onBlur={() => {
                  const clamped = resolveClampedHours(hoursDraft, policy.autoRefreshFeedHours || 6);
                  setHoursDraft(String(clamped));
                  setPolicy({ ...policy, autoRefreshFeedHours: clamped });
                }}
                className="h-8 w-20 text-center font-mono"
              />
              <MoteHaloButton
                size="sm"
                variant="primary"
                icon={<Save size={13} />}
                onClick={() => {
                  const clamped = resolveClampedHours(hoursDraft, policy.autoRefreshFeedHours || 6);
                  const nextPolicy = { ...policy, autoRefreshFeedHours: clamped };
                  setHoursDraft(String(clamped));
                  setPolicy(nextPolicy);
                  void updatePolicy(nextPolicy);
                }}
              >
                {t("freebies:policy.save")}
              </MoteHaloButton>
            </div>
          </div>
        </MoteHaloCard>
      )}

      {/* 独立代理池（用于免费 Key 探活与情报源拉取） */}
      <MoteHaloCard className="p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-[14px] font-semibold">{t("freebies:policy.proxyPoolTitle")}</h3>
            <p className="mt-0.5 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("freebies:policy.proxyPoolDesc")}
            </p>
          </div>
          <MoteHaloButton size="sm" variant="primary" icon={<Plus size={13} />} onClick={openCreateProxy}>
            {t("freebies:policy.addProxy")}
          </MoteHaloButton>
        </div>

        {(snapshot?.proxies?.length ?? 0) === 0 ? (
          <div
            className="mt-3 rounded-[10px] py-6 text-center text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            {t("freebies:policy.noProxies")}
          </div>
        ) : (
          <div className="mt-3 flex flex-col gap-2">
            {(snapshot?.proxies ?? []).map((p) => {
              const busy = Boolean(busyProxyIds[p.id]);
              const endpoint = `${p.host}:${p.port}`;
              return (
                <div
                  key={p.id}
                  data-testid={`freebies-proxy-row-${p.id}`}
                  data-disabled={p.enabled ? undefined : "true"}
                  className={`flex flex-wrap items-start justify-between gap-2.5 rounded-[10px] px-3 py-2.5 text-xs ${p.enabled ? "" : "opacity-65"}`}
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="min-w-0 truncate font-semibold" title={p.name}>
                        {p.name}
                      </span>
                      <MoteHaloBadge tone="neutral" className="shrink-0 whitespace-nowrap">
                        {(p.scheme || "http").toUpperCase()}
                      </MoteHaloBadge>
                      {!p.enabled && (
                        <MoteHaloBadge tone="neutral" className="shrink-0 whitespace-nowrap">
                          {t("freebies:policy.disabledBadge")}
                        </MoteHaloBadge>
                      )}
                      {p.hasPassword && (
                        <MoteHaloBadge tone="accent" className="shrink-0 whitespace-nowrap">
                          {t("freebies:policy.authEncrypted")}
                        </MoteHaloBadge>
                      )}
                      {(p.lastLatencyMs ?? 0) > 0 && !p.lastError && (
                        <MoteHaloBadge tone="success" className="shrink-0 whitespace-nowrap">
                          {p.lastLatencyMs}ms
                        </MoteHaloBadge>
                      )}
                    </div>
                    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px]">
                      <span
                        className="min-w-0 truncate font-mono"
                        title={endpoint}
                        style={{ color: "var(--motehalo-text-secondary)" }}
                      >
                        {endpoint}
                      </span>
                      <span className="shrink-0 whitespace-nowrap" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {t("freebies:policy.lastTested", { time: formatShortTime(p.lastTestAt) })}
                      </span>
                    </div>
                    {p.lastError && (
                      <div
                        data-testid={`freebies-proxy-error-${p.id}`}
                        title={p.lastError}
                        className="line-clamp-2 w-full min-w-0 break-words rounded-[7px] px-2 py-1 text-[11px] leading-4"
                        style={{
                          backgroundColor: "var(--motehalo-danger-soft)",
                          color: "var(--motehalo-danger-text)",
                        }}
                      >
                        {p.lastError}
                      </div>
                    )}
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <MoteHaloButton
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      icon={<Activity size={12} />}
                      onClick={() => void testProxy(p.id)}
                    >
                      {busy ? t("freebies:policy.testing") : t("freebies:policy.test")}
                    </MoteHaloButton>
                    <MoteHaloButton
                      size="sm"
                      variant="ghost"
                      className="px-2"
                      aria-label={t("freebies:policy.editProxyAria", { name: p.name })}
                      title={t("freebies:policy.editProxy")}
                      onClick={() => openEditProxy(p)}
                    >
                      <Pencil size={13} />
                    </MoteHaloButton>
                    <MoteHaloButton
                      size="sm"
                      variant="ghost"
                      className="px-2"
                      aria-label={t("freebies:policy.deleteProxyAria", { name: p.name })}
                      style={{ color: "var(--motehalo-danger-text)" }}
                      onClick={() => setDeleteProxyTarget(p)}
                    >
                      <Trash2 size={13} />
                    </MoteHaloButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </MoteHaloCard>

      <MoteHaloDialogFrame
        open={proxyDialogOpen}
        onClose={() => setProxyDialogOpen(false)}
        title={t(editingProxy ? "freebies:policy.editDialogTitle" : "freebies:policy.dialogTitle")}
        size="sm"
        footer={
          <>
            <MoteHaloButton size="sm" variant="secondary" onClick={() => setProxyDialogOpen(false)}>
              {t("freebies:policy.cancel")}
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="primary" disabled={!pName.trim() || !pHost.trim()} onClick={() => void handleSaveProxy()}>
              {t("freebies:policy.saveProxy")}
            </MoteHaloButton>
          </>
        }
      >
        <div className="flex flex-col gap-2.5 text-xs">
          <MoteHaloInput value={pName} onChange={(e) => setPName(e.target.value)} placeholder={t("freebies:policy.namePlaceholder")} />
          <div className="grid grid-cols-3 gap-2">
            <MoteHaloSelect
              value={pScheme}
              onValueChange={(v) => setPScheme(v as "http" | "https" | "socks5" | "socks5h")}
              options={[
                { value: "http", label: "HTTP" },
                { value: "https", label: "HTTPS" },
                { value: "socks5", label: "SOCKS5" },
                { value: "socks5h", label: "SOCKS5H" },
              ]}
            />
            <MoteHaloInput value={pHost} onChange={(e) => setPHost(e.target.value)} placeholder="127.0.0.1" />
            <MoteHaloInput type="number" value={pPort} onChange={(e) => setPPort(e.target.value)} placeholder="7890" />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <MoteHaloInput value={pUser} onChange={(e) => setPUser(e.target.value)} placeholder={t("freebies:policy.userPlaceholder")} />
            <MoteHaloInput type="password" value={pPass} onChange={(e) => setPPass(e.target.value)} placeholder={t("freebies:policy.passPlaceholder")} />
          </div>
          {editingProxy && (
            <div className="flex items-center justify-between pt-1">
              <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("freebies:policy.enabledLabel")}</span>
              <MoteHaloSwitch
                checked={pEnabled}
                ariaLabel={t("freebies:policy.enabledLabel")}
                onChange={setPEnabled}
              />
            </div>
          )}
        </div>
      </MoteHaloDialogFrame>
      <MoteHaloConfirmDialog
        open={deleteProxyTarget !== null}
        danger
        busy={deletingProxy}
        title={t("freebies:policy.confirmDeleteProxyTitle")}
        description={
          deleteProxyTarget
            ? boundKeysCount > 0
              ? t("freebies:policy.confirmDeleteProxyBoundDesc", {
                  name: deleteProxyTarget.name,
                  count: boundKeysCount,
                })
              : t("freebies:policy.confirmDeleteProxyDesc", {
                  name: deleteProxyTarget.name,
                })
            : ""
        }
        confirmLabel={t("freebies:policy.confirmDeleteProxyBtn")}
        onCancel={() => {
          if (!deleteProxyBusyRef.current) setDeleteProxyTarget(null);
        }}
        onConfirm={() => void handleConfirmDeleteProxy()}
      />
    </div>
  );
};
