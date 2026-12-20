import "../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Activity, Plus, Save, Trash2 } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloDialogFrame,
  MoteHaloInput,
  MoteHaloSelect,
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
      enabled: true,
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
              return (
                <div
                  key={p.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2.5 text-xs"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{p.name}</span>
                      <MoteHaloBadge tone="neutral">{(p.scheme || "http").toUpperCase()}</MoteHaloBadge>
                      <span className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                        {p.host}:{p.port}
                      </span>
                      {p.hasPassword && <MoteHaloBadge tone="accent">{t("freebies:policy.authEncrypted")}</MoteHaloBadge>}
                      {(p.lastLatencyMs ?? 0) > 0 && !p.lastError && (
                        <MoteHaloBadge tone="success">{p.lastLatencyMs}ms</MoteHaloBadge>
                      )}
                      {p.lastError && <MoteHaloBadge tone="danger">{p.lastError}</MoteHaloBadge>}
                    </div>
                    <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {t("freebies:policy.lastTested", { time: formatShortTime(p.lastTestAt) })}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5">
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
                      style={{ color: "var(--motehalo-danger)" }}
                      onClick={() => void deleteProxy(p.id)}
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
        title={t("freebies:policy.dialogTitle")}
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
        </div>
      </MoteHaloDialogFrame>
    </div>
  );
};
