import React, { useEffect, useState } from "react";
import { useAppEnvironment, useRpcQuery, useTraceBool, useTraceString, type RpcMethodMap } from "@mote/app-desktop-ipc";
import { maskIdentity } from "@mote/ai-sdk";
import { MoteDialogFrame, showMoteToast } from "@mote/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { formatCompactTokens, type CodexRevProxySnapshot as Snapshot, type Routing } from "../types";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";

type Props = {
  snapshot: Snapshot;
  privacy: boolean;
  refresh: () => Promise<Snapshot | null>;
  update: (patch: RevProxyConfigPatch) => Promise<void>;
  children: React.ReactNode;
};
type Change = RpcMethodMap["codex.revproxyClient"]["req"];
const presets = [
  ["long", "长对话优先", "新会话轮询，同一会话尽量保持账号"],
  ["round-robin", "均衡分配", "在可用账号间依次分配请求"],
  ["fill-first", "集中使用", "优先使用首个可用账号"],
  ["weighted-round-robin", "自定义权重", "按账号设置的相对权重分配"],
] as const;
const params = [
  ["minutes", "会话保持（分钟）", 1, 1440],
  ["retries", "重试次数", 0, 5],
  ["wait", "最大等待（秒）", 0, 120],
  ["sse", "流式保活（秒）", 0, 120],
  ["keepAlive", "非流式保活（秒）", 0, 120],
  ["tls", "TLS 超时（秒）", 0, 120],
] as const;

function Strategy({ snapshot: s, privacy, update }: Props) {
  const c = s.config;
  const [advanced, toggle] = useTraceBool(K.codexRevproxyAdvanced);
  // @ephemeral-state: 尚未提交的参数与明确中断请求的二次确认
  const [draft, setDraft] = useState<Routing>(c.options);
  const [strategy, choose] = useState(c.routingStrategy);
  const [force, setForce] = useState(false);
  const saved = JSON.stringify(c.options);
  useEffect(() => {
    setDraft(JSON.parse(saved));
    choose(c.routingStrategy);
  }, [saved, c.routingStrategy]);
  const preset = draft.affinity && strategy === "round-robin" && c.advanced ? "long" : strategy;
  const title = presets.find(
    (p) => p[0] === (c.options.affinity && c.routingStrategy === "round-robin" && c.advanced ? "long" : c.routingStrategy),
  )?.[1];
  const apply = (confirmed = false) => {
    setForce(false);
    void update({ options: draft, routingStrategy: strategy, force: confirmed });
  };
  return (
    <div className="rp-content">
      <div className="rp-title">
        <h3>当前策略 · {title}</h3>
        <small>{c.advanced ? "引擎支持会话亲和及加权轮询" : "高级调度需托管版 v8.1.29 及以上的 v8 引擎"}</small>
      </div>
      <div className="rp-grid">
        {presets.map(([id, name, desc]) => (
          <button
            key={id}
            className="rp-panel text-left aria-pressed:!border-[var(--mote-accent)] aria-pressed:!bg-[var(--mote-accent-soft)]"
            aria-pressed={preset === id}
            disabled={!c.advanced && (id === "long" || id === "weighted-round-robin")}
            onClick={() => {
              choose(id === "long" ? "round-robin" : id);
              setDraft({ ...draft, affinity: id === "long" });
            }}
          >
            <b>{name}</b>
            <small className="mt-1 block">{desc}</small>
          </button>
        ))}
      </div>
      <div className="rp-title">
        <button className="rp-pill" aria-pressed={advanced} onClick={() => toggle(!advanced)}>
          高级参数
        </button>
        <small>{s.running ? "应用时等待空闲并重启服务" : "下次启动生效"}</small>
        <button
          className="rp-pill"
          disabled={saved === JSON.stringify(draft) && strategy === c.routingStrategy}
          onClick={() => (s.active.length ? setForce(true) : apply())}
        >
          应用配置
        </button>
      </div>
      {advanced && (
        <section className="rp-panel">
          <div className="rp-grid">
            {params.map(([k, label, min, max]) => (
              <label key={k} className="rp-title">
                {label}
                <input
                  type="number"
                  className="rp-input w-20"
                  min={min}
                  max={max}
                  disabled={k === "minutes" && !draft.affinity}
                  value={draft[k]}
                  onChange={(e) => setDraft({ ...draft, [k]: Number(e.target.value) })}
                />
              </label>
            ))}
          </div>
          {c.advanced && (
            <div className="mt-4 flex gap-5">
              <label>
                <input
                  type="checkbox"
                  checked={draft.affinity}
                  onChange={(e) => setDraft({ ...draft, affinity: e.target.checked })}
                />{" "}
                会话亲和
              </label>
              <label>
                <input
                  type="checkbox"
                  disabled={!draft.affinity}
                  checked={draft.inherit}
                  onChange={(e) => setDraft({ ...draft, inherit: e.target.checked })}
                />{" "}
                子会话继承
              </label>
            </div>
          )}
        </section>
      )}
      {c.advanced && (advanced || strategy === "weighted-round-robin") && (
        <section className="rp-panel">
          <h3>账号优先级与权重</h3>
          {s.poolAccounts
            .filter((a) => a.whitelisted)
            .map((a) => (
              <div className="rp-title mt-3" key={a.accountId}>
                <span className="truncate">{maskIdentity(a.email, privacy)}</span>
                {(["priorities", "weights"] as const).map((k) => (
                  <label key={k}>
                    {k === "weights" ? "权重" : "优先级"}　
                    <input
                      className="rp-input w-20"
                      type="number"
                      min={k === "weights" ? 1 : 0}
                      disabled={k === "weights" && strategy !== "weighted-round-robin"}
                      value={draft[k]?.[a.accountId] ?? (k === "weights" ? 1 : 0)}
                      onChange={(e) => setDraft({ ...draft, [k]: { ...draft[k], [a.accountId]: Number(e.target.value) } })}
                    />
                  </label>
                ))}
              </div>
            ))}
        </section>
      )}
      <MoteDialogFrame
        size="sm"
        tier="confirm"
        title="仍有请求或长连接"
        open={force}
        onClose={() => setForce(false)}
        footer={
          <button className="rp-pill" onClick={() => apply(true)}>
            中断并重启
          </button>
        }
      >
        可关闭提示，待请求结束后再应用。立即重启会断开所有工具。
      </MoteDialogFrame>
    </div>
  );
}

function Clients({ snapshot: s, refresh }: Props) {
  const { backend } = useAppEnvironment();
  const day = new Date(s.updatedAtMs).setHours(0, 0, 0, 0);
  const { data: r, refetch } = useRpcQuery("codex.revproxyReport", { from: day });
  useEffect(() => {
    void refetch();
  }, [refetch, s.updatedAtMs]);
  // @ephemeral-state: 编辑、删除确认、本次连接检查结果和待测试模型
  const [draft, setDraft] = useState<Change | null>(null);
  const [model, setModel] = useState("");
  const [probe, setProbe] = useState("");
  const [models, setModels] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      showMoteToast(e instanceof Error ? e.message : "操作失败");
    } finally {
      setBusy(false);
    }
  };
  const change = (p: Change) =>
    void run(async () => {
      await backend.call("codex.revproxyClient", p);
      setDraft(null);
      await refresh();
    });
  const copy = (id: string) =>
    void run(async () => {
      const key = await backend.call("codex.revproxyRevealKey", { id });
      await navigator.clipboard.writeText(key.apiKey);
      showMoteToast("已复制该客户端的接入密钥");
    });
  const check = (model?: string) =>
    void run(async () => {
      setProbe("正在检查…");
      try {
        const v = await backend.call("codex.revproxyCheck", { model });
        if (!model) setModels(v.models);
        setProbe(`${model ? "模型响应正常" : v.models.length + " 个模型"} · ${v.latency} ms`);
      } catch (e) {
        setProbe(e instanceof Error ? e.message : "连接失败");
      }
    });
  return (
    <div className="rp-content">
      <section className="rp-panel">
        <div className="rp-title">
          <h3>本机接入</h3>
          <button className="rp-pill" disabled={busy} onClick={() => setDraft({ action: "create", name: "" })}>
            ＋ 添加客户端
          </button>
        </div>
        <div className="mt-2 text-ink-muted">
          Codex 可直接点击「接入 Codex」。OpenCode 和兼容工具选择 OpenAI 兼容接口，分别填入下方地址和该工具的密钥。
        </div>
        <button
          className="rp-pill my-3 font-mono"
          onClick={() =>
            void run(async () => {
              await navigator.clipboard.writeText(s.baseUrl);
              showMoteToast("已复制端点");
            })
          }
        >
          {s.baseUrl}　复制
        </button>
        {s.config.clients.map((c) => {
          const stat = r?.clients?.[c.id];
          return (
            <div key={c.id} className="rp-title border-t border-[var(--mote-border)] py-3">
              <div className="min-w-0 flex-1">
                <b className="block truncate">
                  {c.name}　{!c.enabled && "已停用"}
                </b>
                <small>
                  今日 {stat?.n ?? 0} 次 · {formatCompactTokens(stat?.tokens ?? 0)} Token　
                  {stat?.last ? new Date(stat.last).toLocaleTimeString() : ""}
                </small>
              </div>
              <button className="rp-pill" disabled={busy || !c.enabled} onClick={() => copy(c.id)}>
                复制密钥
              </button>
              {c.id !== "default" && (
                <>
                  <button
                    className="rp-pill"
                    disabled={busy}
                    onClick={() => setDraft({ action: "rename", id: c.id, name: c.name })}
                  >
                    改名
                  </button>
                  <button
                    className="rp-pill"
                    disabled={busy}
                    onClick={() => change({ action: "toggle", id: c.id, enabled: !c.enabled })}
                  >
                    {c.enabled ? "停用" : "启用"}
                  </button>
                  <button
                    className="rp-pill"
                    disabled={busy}
                    onClick={() => setDraft({ action: "remove", id: c.id, name: c.name })}
                  >
                    移除
                  </button>
                </>
              )}
            </div>
          );
        })}
      </section>
      <section className="rp-panel">
        <div className="rp-title">
          <h3>运行检查</h3>
          <button disabled={!s.running || busy} className="rp-pill" onClick={() => check()}>
            检查连接与模型
          </button>
        </div>
        <p className="my-2">
          引擎 {s.engine.version || s.engine.source}　·　{s.running ? "服务运行中" : "未启动"}　·　可用账号{" "}
          {s.poolQuota.healthyCount}　·　{s.meterError ? "计量异常" : "本机计量"}
        </p>
        <small>{probe}</small>
        {models.length > 0 && (
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <select className="rp-input" aria-label="测试模型" value={model} onChange={(e) => setModel(e.target.value)}>
              <option value="">选择模型</option>
              {models.map((id) => (
                <option key={id}>{id}</option>
              ))}
            </select>
            <button disabled={!model || busy} className="rp-pill" onClick={() => check(model)}>
              发送测试请求
            </button>
            <small>会消耗模型额度</small>
          </div>
        )}
      </section>
      <MoteDialogFrame
        size="sm"
        tier="confirm"
        title={draft?.action === "remove" ? "移除客户端？" : "客户端名称"}
        open={!!draft}
        onClose={() => setDraft(null)}
        footer={
          <button className="rp-pill" disabled={busy || !draft?.name?.trim()} onClick={() => draft && change(draft)}>
            确认
          </button>
        }
      >
        {draft?.action === "remove" ? (
          `${draft.name} 将无法继续接入，保留历史统计。`
        ) : (
          <input
            className="rp-input w-full"
            placeholder="例如 OpenCode"
            value={draft?.name ?? ""}
            onChange={(e) => draft && setDraft({ ...draft, name: e.target.value })}
          />
        )}
      </MoteDialogFrame>
    </div>
  );
}

export function Access(props: Props) {
  const [tab, setTab] = useTraceString(K.codexRevproxyAccessTab);
  return (
    <>
      <div className="flex gap-2">
        {Object.entries({ clients: "客户端", route: "路由策略", engine: "网关与引擎" }).map(([k, label]) => (
          <button key={k} className="rp-pill" aria-pressed={tab === k} onClick={() => setTab(k)}>
            {label}
          </button>
        ))}
      </div>
      {tab === "clients" ? (
        <Clients {...props} />
      ) : tab === "route" ? (
        <Strategy {...props} />
      ) : (
        <div className="rp-content">{props.children}</div>
      )}
    </>
  );
}
