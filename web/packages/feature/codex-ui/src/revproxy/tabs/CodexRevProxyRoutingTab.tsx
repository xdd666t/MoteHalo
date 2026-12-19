import React, { useEffect, useState } from "react";
import { Gauge, Plus, Sparkles, Trash2, Zap } from "lucide-react";
import { useTraceBool } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import type { CodexRevProxySnapshot as Snapshot, Routing } from "../types";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";

const STRATEGY_PRESETS = [
  ["long", "长对话优先", "新会话均衡分发，同一对话保持原账号最大化缓存命中"],
  ["weighted-round-robin", "配额加权均衡", "结合 5h/7d 实时余量或自定义权重平滑分配流量"],
  ["round-robin", "均匀轮询", "在全部健康可用账号间依次循环分发请求"],
  ["fill-first", "单号集中消耗", "优先用完首个健康账号，耗尽或限流再自动切下一号"],
] as const;

const CLAUDE_TO_CODEX_PRESET: Record<string, string> = {
  "claude-opus-*": "gpt-5.4-codex",
  "claude-sonnet-*": "gpt-5.3-codex",
  "claude-haiku-*": "gpt-5-mini",
};

const PROTOCOL_PARAMS = [
  ["minutes", "会话亲和时长（分钟）", 1, 1440],
  ["retries", "失败自动重试（次）", 0, 5],
  ["wait", "最大重试退避（秒）", 0, 120],
  ["sse", "流式 SSE 保活（秒）", 0, 120],
  ["keepAlive", "非流式保活（秒）", 0, 120],
  ["tls", "TLS 握手超时（秒）", 0, 120],
] as const;

export interface CodexRevProxyRoutingTabProps {
  readonly snapshot: Snapshot;
  readonly busy: boolean;
  readonly onUpdateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
}

export const CodexRevProxyRoutingTab: React.FC<CodexRevProxyRoutingTabProps> = ({
  snapshot: s,
  busy,
  onUpdateConfig,
}) => {
  const c = s.config;
  const [advanced, setAdvanced] = useTraceBool(K.codexRevproxyAdvanced);
  // @ephemeral-state: 调度表单未提交草稿与别名行输入
  const [draft, setDraft] = useState<Routing>(c.options);
  const [strategy, setStrategy] = useState(c.routingStrategy);
  const [aliasSrc, setAliasSrc] = useState("");
  const [aliasDst, setAliasDst] = useState("");
  const [confirmForce, setConfirmForce] = useState(false);

  const savedJson = JSON.stringify(c.options);
  useEffect(() => {
    setDraft(JSON.parse(savedJson));
    setStrategy(c.routingStrategy);
  }, [savedJson, c.routingStrategy]);

  const activePreset =
    draft.affinity && strategy === "round-robin" && c.advanced ? "long" : strategy;
  const dirty = savedJson !== JSON.stringify(draft) || strategy !== c.routingStrategy;

  const apply = (force = false) => {
    setConfirmForce(false);
    void onUpdateConfig({ options: draft, routingStrategy: strategy, force });
  };

  const aliases = draft.modelAliases ?? {};
  const addAlias = () => {
    const src = aliasSrc.trim();
    const dst = aliasDst.trim();
    if (!src || !dst) {
      showMoteHaloToast("请输入源模型名（支持 * 后缀通配）和目标模型名");
      return;
    }
    setDraft({ ...draft, modelAliases: { ...aliases, [src]: dst } });
    setAliasSrc("");
    setAliasDst("");
  };

  const removeAlias = (k: string) => {
    const next = { ...aliases };
    delete next[k];
    setDraft({ ...draft, modelAliases: next });
  };

  const applyClaudePreset = () => {
    setDraft({ ...draft, modelAliases: { ...aliases, ...CLAUDE_TO_CODEX_PRESET } });
    showMoteHaloToast("已填入 Claude → Codex 映射预设，点击右上角「应用调度配置」即刻热生效");
  };

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-routing">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <h3 className="text-[14px]">智能调度与模型改写</h3>
          <MoteHaloBadge tone={c.advanced ? "success" : "warning"}>
            {c.advanced ? "v8 蓝绿热切支持" : "需托管 v8.1.29+ 引擎"}
          </MoteHaloBadge>
        </div>
        <div className="flex items-center gap-2">
          <small>{s.running ? "模型改写与配额调权 0 断流生效；策略切换走蓝绿热切" : "配置将在下次启动生效"}</small>
          <MoteHaloButton
            size="sm"
            variant="primary"
            disabled={busy || !dirty}
            onClick={() => apply(false)}
          >
            应用调度配置
          </MoteHaloButton>
        </div>
      </div>

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <h3>路由分配策略</h3>
          <small>选择「配额加权均衡」可充分发挥下方实时 5h/7d 配额感知优势</small>
        </div>
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {STRATEGY_PRESETS.map(([id, name, desc]) => {
            const selected = activePreset === id;
            const disabled = !c.advanced && (id === "long" || id === "weighted-round-robin");
            return (
              <button
                key={id}
                type="button"
                aria-pressed={selected}
                disabled={disabled}
                onClick={() => {
                  if (id === "long") {
                    setStrategy("round-robin");
                    setDraft({ ...draft, affinity: true });
                  } else {
                    setStrategy(id);
                    setDraft({ ...draft, affinity: id === "weighted-round-robin" ? draft.affinity : false });
                  }
                }}
                className="flex flex-col gap-1 rounded-[11px] p-3 text-left transition-all"
                style={
                  selected
                    ? {
                        backgroundColor: "var(--motehalo-accent-soft)",
                        border: "1px solid color-mix(in srgb, var(--motehalo-accent) 48%, transparent)",
                      }
                    : {
                        backgroundColor: "var(--motehalo-surface-subtle)",
                        border: "1px solid var(--motehalo-border)",
                      }
                }
              >
                <span className="text-xs font-semibold" style={{ color: selected ? "var(--motehalo-accent)" : "var(--motehalo-text-primary)" }}>
                  {name}
                </span>
                <span className="text-[11px] leading-snug" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {desc}
                </span>
              </button>
            );
          })}
        </div>
      </section>

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <div className="flex items-center gap-2">
            <Gauge size={14} className="text-accent-ink" />
            <h3>配额感知智能调度（Quota-Aware）</h3>
          </div>
          <MoteHaloSwitch
            checked={draft.quotaAware}
            ariaLabel="开启配额感知智能调度"
            onChange={(v) => setDraft({ ...draft, quotaAware: v })}
          />
        </div>
        <p className="text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          自动按各号实时 5h（70%）与 7d（30%）有效余量动态重算路由权重并热写引擎，越满的账号自动分流越多请求，告别盲撞 429。
        </p>
        {draft.quotaAware && (
          <div
            className="grid grid-cols-1 gap-3 rounded-[10px] p-3 md:grid-cols-2"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium">低余量保护阈值</span>
                <span className="font-mono font-semibold text-accent-ink">{draft.lowQuotaThreshold}%</span>
              </div>
              <input
                type="range"
                min={0}
                max={50}
                step={5}
                value={draft.lowQuotaThreshold}
                onChange={(e) => setDraft({ ...draft, lowQuotaThreshold: Number(e.target.value) })}
                className="w-full cursor-pointer"
              />
              <small>任一窗口余量低于此值即触发低额保护（0% 为关闭）</small>
            </div>
            <div className="flex items-center justify-between gap-3">
              <div>
                <div className="text-xs font-medium">低额硬保护（暂停路由保留保底额度）</div>
                <small>
                  {draft.hardProtectLowQuota
                    ? "已开启：低于阈值时移出热路由，等窗口重置自动归队"
                    : "默认关闭（软降权垫底）：优先分配给健康号，极端兜底仍可用"}
                </small>
              </div>
              <MoteHaloSwitch
                checked={draft.hardProtectLowQuota}
                ariaLabel="低于阈值硬保护停用"
                onChange={(v) => setDraft({ ...draft, hardProtectLowQuota: v })}
              />
            </div>
          </div>
        )}
      </section>

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <section className="rp-panel flex flex-col gap-3">
          <div className="rp-title">
            <div className="flex items-center gap-1.5">
              <Sparkles size={14} className="text-accent-ink" />
              <h3>模型别名映射</h3>
            </div>
            <MoteHaloButton size="sm" variant="secondary" onClick={applyClaudePreset}>
              一键预设 Claude → Codex
            </MoteHaloButton>
          </div>
          <div className="flex items-center gap-2">
            <MoteHaloInput
              placeholder="源模型名（支持 claude-*）"
              value={aliasSrc}
              onChange={(e) => setAliasSrc(e.target.value)}
              className="flex-1 font-mono text-xs"
            />
            <span className="text-xs text-ink-muted">→</span>
            <MoteHaloInput
              placeholder="目标模型（如 gpt-5.3-codex）"
              value={aliasDst}
              onChange={(e) => setAliasDst(e.target.value)}
              className="flex-1 font-mono text-xs"
            />
            <MoteHaloButton size="sm" variant="secondary" icon={<Plus size={12} />} onClick={addAlias}>
              添加
            </MoteHaloButton>
          </div>
          <div className="flex flex-col gap-1.5">
            {Object.entries(aliases).length === 0 ? (
              <div className="rounded-[9px] py-4 text-center text-xs text-ink-muted" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                暂无模型别名规则（无规则时网关零拷贝直通）
              </div>
            ) : (
              Object.entries(aliases).map(([src, dst]) => (
                <div
                  key={src}
                  className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 font-mono text-xs"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <span className="truncate">
                    <b>{src}</b> <span className="text-ink-muted">→</span> <span className="text-accent-ink">{dst}</span>
                  </span>
                  <button
                    type="button"
                    aria-label={`删除别名 ${src}`}
                    onClick={() => removeAlias(src)}
                    className="inline-flex h-6 w-6 items-center justify-center rounded-[6px] text-ink-muted hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]"
                  >
                    <Trash2 size={12} />
                  </button>
                </div>
              ))
            )}
          </div>
        </section>

        <section className="rp-panel flex flex-col gap-3">
          <div className="flex items-center gap-1.5">
            <Zap size={14} className="text-accent-ink" />
            <h3>全局推理强度与 Fast Mode</h3>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="flex flex-col gap-1.5">
              <span className="text-[11.5px] font-medium">推理强度（reasoning.effort）</span>
              <select
                className="rp-select w-full"
                value={draft.defaultReasoning ?? ""}
                onChange={(e) => setDraft({ ...draft, defaultReasoning: e.target.value })}
              >
                <option value="">不干预（按客户端原样）</option>
                <option value="none">none（关闭推理）</option>
                <option value="low">low（快速响应）</option>
                <option value="medium">medium（均衡）</option>
                <option value="high">high（深度推理）</option>
                <option value="xhigh">xhigh（极深推理）</option>
              </select>
              <div className="mt-1 flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>强制覆盖客户端自带值</span>
                <MoteHaloSwitch
                  checked={Boolean(draft.forceReasoning)}
                  ariaLabel="强制覆盖推理强度"
                  onChange={(v) => setDraft({ ...draft, forceReasoning: v })}
                />
              </div>
            </label>

            <label className="flex flex-col gap-1.5">
              <span className="text-[11.5px] font-medium">服务层级（service_tier）</span>
              <select
                className="rp-select w-full"
                value={draft.defaultServiceTier ?? ""}
                onChange={(e) => setDraft({ ...draft, defaultServiceTier: e.target.value })}
              >
                <option value="">不干预（按客户端原样）</option>
                <option value="auto">auto（自动）</option>
                <option value="default">default（标准）</option>
                <option value="priority">priority（Fast Mode 加速）</option>
              </select>
              <div className="mt-1 flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>强制覆盖客户端层级</span>
                <MoteHaloSwitch
                  checked={Boolean(draft.forceServiceTier)}
                  ariaLabel="强制覆盖服务层级"
                  onChange={(v) => setDraft({ ...draft, forceServiceTier: v })}
                />
              </div>
            </label>
          </div>

          <div
            className="flex items-center justify-between gap-2 rounded-[9px] px-3 py-2"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div>
              <div className="text-xs font-medium">上游 WebSocket 持久连接加速</div>
              <small>减少多轮工具调用握手开销，大体积图文包由引擎自动回退 SSE</small>
            </div>
            <MoteHaloSwitch
              checked={Boolean(draft.upstreamWebSockets)}
              ariaLabel="启用上游 WebSocket 加速"
              onChange={(v) => setDraft({ ...draft, upstreamWebSockets: v })}
            />
          </div>
        </section>
      </div>

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <h3>连接保活与会话亲和高级参数</h3>
          <MoteHaloButton size="sm" variant="secondary" onClick={() => setAdvanced(!advanced)}>
            {advanced ? "收起高级参数" : "展开高级参数"}
          </MoteHaloButton>
        </div>
        {advanced && (
          <div className="flex flex-col gap-3">
            <div className="rp-grid">
              {PROTOCOL_PARAMS.map(([key, label, min, max]) => (
                <label key={key} className="flex items-center justify-between gap-2 text-xs">
                  <span style={{ color: "var(--motehalo-text-secondary)" }}>{label}</span>
                  <MoteHaloInput
                    type="number"
                    min={min}
                    max={max}
                    disabled={key === "minutes" && !draft.affinity}
                    value={String(draft[key])}
                    onChange={(e) => setDraft({ ...draft, [key]: Number(e.target.value) })}
                    className="w-20 font-mono"
                  />
                </label>
              ))}
            </div>
            {c.advanced && (
              <div className="flex flex-wrap items-center gap-6 pt-1 text-xs">
                <div className="flex items-center gap-2">
                  <span>会话亲和（Sticky Session）</span>
                  <MoteHaloSwitch
                    checked={draft.affinity}
                    ariaLabel="会话亲和"
                    onChange={(v) => setDraft({ ...draft, affinity: v })}
                  />
                </div>
                <div className="flex items-center gap-2">
                  <span>子代理继承主会话账号</span>
                  <MoteHaloSwitch
                    checked={draft.inherit}
                    ariaLabel="子会话继承"
                    onChange={(v) => setDraft({ ...draft, inherit: v })}
                  />
                </div>
              </div>
            )}
          </div>
        )}
      </section>

      <MoteHaloDialogFrame
        size="sm"
        tier="confirm"
        title="确认立即应用配置"
        open={confirmForce}
        onClose={() => setConfirmForce(false)}
        footer={
          <MoteHaloButton size="sm" variant="primary" onClick={() => apply(true)}>
            立即应用
          </MoteHaloButton>
        }
      >
        将通过蓝绿热切应用新配置，外部监听端口保持在线。
      </MoteHaloDialogFrame>
    </div>
  );
};
