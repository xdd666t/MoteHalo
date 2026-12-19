import React, { useEffect, useState } from "react";
import { Activity, Plus, Save, Trash2 } from "lucide-react";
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
              <h3 className="text-[14px] font-semibold">全网羊毛情报自动同步</h3>
              <p className="mt-0.5 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
                后台遵守 gzip 与 ETag 304 增量校验低占用拉取最新免费大模型额度，不会重复消耗流量
              </p>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
                同步周期（小时）
              </span>
              <MoteHaloInput
                type="number"
                min={1}
                max={72}
                aria-label="同步周期（小时）"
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
                保存
              </MoteHaloButton>
            </div>
          </div>
        </MoteHaloCard>
      )}

      {/* 独立代理池（用于免费 Key 探活与情报源拉取） */}
      <MoteHaloCard className="p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-[14px] font-semibold">独立代理池（支持免费 API Key 探活独立绑定）</h3>
            <p className="mt-0.5 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
              支持 HTTP / HTTPS / SOCKS5 / SOCKS5H（远端 DNS），代理认证密码经系统密钥库加密落盘
            </p>
          </div>
          <MoteHaloButton size="sm" variant="primary" icon={<Plus size={13} />} onClick={openCreateProxy}>
            新增代理节点
          </MoteHaloButton>
        </div>

        {(snapshot?.proxies?.length ?? 0) === 0 ? (
          <div
            className="mt-3 rounded-[10px] py-6 text-center text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            尚未配置独立代理节点，当前所有免费 Key 探活默认跟随系统代理或直连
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
                      {p.hasPassword && <MoteHaloBadge tone="accent">已加密鉴权</MoteHaloBadge>}
                      {(p.lastLatencyMs ?? 0) > 0 && !p.lastError && (
                        <MoteHaloBadge tone="success">{p.lastLatencyMs}ms</MoteHaloBadge>
                      )}
                      {p.lastError && <MoteHaloBadge tone="danger">{p.lastError}</MoteHaloBadge>}
                    </div>
                    <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      上次测速：{formatShortTime(p.lastTestAt)}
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
                      {busy ? "测速中..." : "测速"}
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
        title="新增独立代理节点"
        size="sm"
        footer={
          <>
            <MoteHaloButton size="sm" variant="secondary" onClick={() => setProxyDialogOpen(false)}>
              取消
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="primary" disabled={!pName.trim() || !pHost.trim()} onClick={() => void handleSaveProxy()}>
              保存代理
            </MoteHaloButton>
          </>
        }
      >
        <div className="flex flex-col gap-2.5 text-xs">
          <MoteHaloInput value={pName} onChange={(e) => setPName(e.target.value)} placeholder="代理名称（如 本地 Clash / 日本住宅节点）" />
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
            <MoteHaloInput value={pUser} onChange={(e) => setPUser(e.target.value)} placeholder="可选用户名" />
            <MoteHaloInput type="password" value={pPass} onChange={(e) => setPPass(e.target.value)} placeholder="可选密码（系统密钥加密）" />
          </div>
        </div>
      </MoteHaloDialogFrame>
    </div>
  );
};
