import "../../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Gauge, Plus, Sparkles, Trash2, Zap } from "lucide-react";
import { useTraceBool } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, MoteHaloSelect, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import type { CodexRevProxySnapshot as Snapshot, Routing } from "../types";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";

const STRATEGY_PRESETS = [
  ["long", "codex:revproxy.tabs.routing.sLongName", "codex:revproxy.tabs.routing.sLongDesc"],
  ["weighted-round-robin", "codex:revproxy.tabs.routing.sWeightedName", "codex:revproxy.tabs.routing.sWeightedDesc"],
  ["round-robin", "codex:revproxy.tabs.routing.sRoundName", "codex:revproxy.tabs.routing.sRoundDesc"],
  ["fill-first", "codex:revproxy.tabs.routing.sFillName", "codex:revproxy.tabs.routing.sFillDesc"],
] as const;

const CLAUDE_TO_CODEX_PRESET: Record<string, string> = {
  "claude-opus-*": "gpt-5.4-codex",
  "claude-sonnet-*": "gpt-5.3-codex",
  "claude-haiku-*": "gpt-5-mini",
};

const PROTOCOL_PARAMS = [
  ["minutes", "codex:revproxy.tabs.routing.pMinutes", 1, 1440],
  ["retries", "codex:revproxy.tabs.routing.pRetries", 0, 5],
  ["wait", "codex:revproxy.tabs.routing.pWait", 0, 120],
  ["sse", "codex:revproxy.tabs.routing.pSse", 0, 120],
  ["keepAlive", "codex:revproxy.tabs.routing.pKeepAlive", 0, 120],
  ["tls", "codex:revproxy.tabs.routing.pTls", 0, 120],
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
  useAppLocale();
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
      showMoteHaloToast(t("codex:revproxy.tabs.routing.aliasRequired"));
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
    showMoteHaloToast(t("codex:revproxy.tabs.routing.presetApplied"));
  };

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-routing">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <h3 className="text-[14px]">{t("codex:revproxy.tabs.routing.title")}</h3>
          <MoteHaloBadge tone={c.advanced ? "success" : "warning"}>
            {c.advanced ? t("codex:revproxy.tabs.routing.v8Badge") : t("codex:revproxy.tabs.routing.needV8Badge")}
          </MoteHaloBadge>
        </div>
        <div className="flex items-center gap-2">
          <small>{s.running ? t("codex:revproxy.tabs.routing.runningHint") : t("codex:revproxy.tabs.routing.stoppedHint")}</small>
          <MoteHaloButton
            size="sm"
            variant="primary"
            disabled={busy || !dirty}
            onClick={() => apply(false)}
          >
            {t("codex:revproxy.tabs.routing.applyBtn")}
          </MoteHaloButton>
        </div>
      </div>

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <h3>{t("codex:revproxy.tabs.routing.strategyTitle")}</h3>
          <small>{t("codex:revproxy.tabs.routing.strategyHint")}</small>
        </div>
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {STRATEGY_PRESETS.map(([id, nameKey, descKey]) => {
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
                <span className="text-xs font-semibold" style={{ color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}>
                  {t(nameKey)}
                </span>
                <span className="text-[11px] leading-snug" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {t(descKey)}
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
            <h3>{t("codex:revproxy.tabs.routing.quotaAwareTitle")}</h3>
          </div>
          <MoteHaloSwitch
            checked={draft.quotaAware}
            ariaLabel={t("codex:revproxy.tabs.routing.quotaAwareAria")}
            onChange={(v) => setDraft({ ...draft, quotaAware: v })}
          />
        </div>
        <p className="text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("codex:revproxy.tabs.routing.quotaAwareDesc")}
        </p>
        {draft.quotaAware && (
          <div
            className="grid grid-cols-1 gap-3 rounded-[10px] p-3 md:grid-cols-2"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium">{t("codex:revproxy.tabs.routing.lowThreshold")}</span>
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
              <small>{t("codex:revproxy.tabs.routing.lowThresholdHint")}</small>
            </div>
            <div className="flex items-center justify-between gap-3">
              <div>
                <div className="text-xs font-medium">{t("codex:revproxy.tabs.routing.hardProtectTitle")}</div>
                <small>
                  {draft.hardProtectLowQuota
                    ? t("codex:revproxy.tabs.routing.hardProtectOn")
                    : t("codex:revproxy.tabs.routing.hardProtectOff")}
                </small>
              </div>
              <MoteHaloSwitch
                checked={draft.hardProtectLowQuota}
                ariaLabel={t("codex:revproxy.tabs.routing.hardProtectAria")}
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
              <h3>{t("codex:revproxy.tabs.routing.aliasTitle")}</h3>
            </div>
            <MoteHaloButton size="sm" variant="secondary" onClick={applyClaudePreset}>
              {t("codex:revproxy.tabs.routing.claudePresetBtn")}
            </MoteHaloButton>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <MoteHaloInput
              placeholder={t("codex:revproxy.tabs.routing.aliasSrcPlaceholder")}
              value={aliasSrc}
              onChange={(e) => setAliasSrc(e.target.value)}
              className="min-w-[136px] flex-1 font-mono text-xs"
            />
            <span className="text-xs text-ink-muted">→</span>
            <MoteHaloInput
              placeholder={t("codex:revproxy.tabs.routing.aliasDstPlaceholder")}
              value={aliasDst}
              onChange={(e) => setAliasDst(e.target.value)}
              className="min-w-[136px] flex-1 font-mono text-xs"
            />
            <MoteHaloButton size="sm" variant="secondary" icon={<Plus size={12} />} onClick={addAlias}>
              {t("codex:revproxy.tabs.routing.addAlias")}
            </MoteHaloButton>
          </div>
          <div className="flex flex-col gap-1.5">
            {Object.entries(aliases).length === 0 ? (
              <div className="rounded-[9px] py-4 text-center text-xs text-ink-muted" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                {t("codex:revproxy.tabs.routing.emptyAliases")}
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
                    aria-label={t("codex:revproxy.tabs.routing.deleteAliasAria", { src })}
                    onClick={() => removeAlias(src)}
                    className="inline-flex h-6 w-6 items-center justify-center rounded-[6px] text-ink-muted hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger-text)]"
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
            <h3>{t("codex:revproxy.tabs.routing.reasoningTitle")}</h3>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <span className="text-[11.5px] font-medium">{t("codex:revproxy.tabs.routing.reasoningLabel")}</span>
              <MoteHaloSelect
                compact
                aria-label={t("codex:revproxy.tabs.routing.reasoningLabel")}
                value={draft.defaultReasoning ?? ""}
                onValueChange={(val) => setDraft({ ...draft, defaultReasoning: val })}
                style={{ backgroundColor: "var(--motehalo-surface)" }}
                className="rounded-[8px] pl-2.5 pr-2 text-xs"
              >
                <option value="">{t("codex:revproxy.tabs.routing.noOverride")}</option>
                <option value="none">{t("codex:revproxy.tabs.routing.rNone")}</option>
                <option value="low">{t("codex:revproxy.tabs.routing.rLow")}</option>
                <option value="medium">{t("codex:revproxy.tabs.routing.rMedium")}</option>
                <option value="high">{t("codex:revproxy.tabs.routing.rHigh")}</option>
                <option value="xhigh">{t("codex:revproxy.tabs.routing.rXhigh")}</option>
              </MoteHaloSelect>
              <div className="mt-1 flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>{t("codex:revproxy.tabs.routing.forceReasoning")}</span>
                <MoteHaloSwitch
                  checked={Boolean(draft.forceReasoning)}
                  ariaLabel={t("codex:revproxy.tabs.routing.forceReasoningAria")}
                  onChange={(v) => setDraft({ ...draft, forceReasoning: v })}
                />
              </div>
            </div>

            <div className="flex flex-col gap-1.5">
              <span className="text-[11.5px] font-medium">{t("codex:revproxy.tabs.routing.tierLabel")}</span>
              <MoteHaloSelect
                compact
                aria-label={t("codex:revproxy.tabs.routing.tierLabel")}
                value={draft.defaultServiceTier ?? ""}
                onValueChange={(val) => setDraft({ ...draft, defaultServiceTier: val })}
                style={{ backgroundColor: "var(--motehalo-surface)" }}
                className="rounded-[8px] pl-2.5 pr-2 text-xs"
              >
                <option value="">{t("codex:revproxy.tabs.routing.noOverride")}</option>
                <option value="auto">{t("codex:revproxy.tabs.routing.tAuto")}</option>
                <option value="default">{t("codex:revproxy.tabs.routing.tDefault")}</option>
                <option value="priority">{t("codex:revproxy.tabs.routing.tPriority")}</option>
              </MoteHaloSelect>
              <div className="mt-1 flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>{t("codex:revproxy.tabs.routing.forceTier")}</span>
                <MoteHaloSwitch
                  checked={Boolean(draft.forceServiceTier)}
                  ariaLabel={t("codex:revproxy.tabs.routing.forceTierAria")}
                  onChange={(v) => setDraft({ ...draft, forceServiceTier: v })}
                />
              </div>
            </div>
          </div>

          <div
            className="flex items-center justify-between gap-2 rounded-[9px] px-3 py-2"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div>
              <div className="text-xs font-medium">{t("codex:revproxy.tabs.routing.wsTitle")}</div>
              <small>{t("codex:revproxy.tabs.routing.wsHint")}</small>
            </div>
            <MoteHaloSwitch
              checked={Boolean(draft.upstreamWebSockets)}
              ariaLabel={t("codex:revproxy.tabs.routing.wsAria")}
              onChange={(v) => setDraft({ ...draft, upstreamWebSockets: v })}
            />
          </div>
        </section>
      </div>

      <section className="rp-panel flex flex-col gap-3">
        <div className="rp-title">
          <h3>{t("codex:revproxy.tabs.routing.advTitle")}</h3>
          <MoteHaloButton size="sm" variant="secondary" onClick={() => setAdvanced(!advanced)}>
            {advanced ? t("codex:revproxy.tabs.routing.advHide") : t("codex:revproxy.tabs.routing.advShow")}
          </MoteHaloButton>
        </div>
        {advanced && (
          <div className="flex flex-col gap-3">
            <div className="rp-grid">
              {PROTOCOL_PARAMS.map(([key, labelKey, min, max]) => (
                <label key={key} className="flex items-center justify-between gap-2 text-xs">
                  <span style={{ color: "var(--motehalo-text-secondary)" }}>{t(labelKey)}</span>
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
                  <span>{t("codex:revproxy.tabs.routing.stickySession")}</span>
                  <MoteHaloSwitch
                    checked={draft.affinity}
                    ariaLabel={t("codex:revproxy.tabs.routing.stickyAria")}
                    onChange={(v) => setDraft({ ...draft, affinity: v })}
                  />
                </div>
                <div className="flex items-center gap-2">
                  <span>{t("codex:revproxy.tabs.routing.inheritSession")}</span>
                  <MoteHaloSwitch
                    checked={draft.inherit}
                    ariaLabel={t("codex:revproxy.tabs.routing.inheritAria")}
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
        title={t("codex:revproxy.tabs.routing.confirmForceTitle")}
        open={confirmForce}
        onClose={() => setConfirmForce(false)}
        footer={
          <MoteHaloButton size="sm" variant="primary" onClick={() => apply(true)}>
            {t("codex:revproxy.tabs.routing.confirmForceBtn")}
          </MoteHaloButton>
        }
      >
        {t("codex:revproxy.tabs.routing.confirmForceDesc")}
      </MoteHaloDialogFrame>
    </div>
  );
};
