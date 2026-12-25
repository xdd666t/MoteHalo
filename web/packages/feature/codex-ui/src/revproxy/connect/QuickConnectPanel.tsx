import "../../locales/zh-CN";
import React, { useState } from "react";
import { Check, Copy, KeyRound, Sparkles, Terminal } from "lucide-react";
import { useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSelect, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { CODEXTraceKeys } from "../../generated/traceKeys";
import type { CodexRevProxySnapshot } from "../types";
import { TOOL_RECIPES, resolveRecipeTool } from "./recipes";

export interface QuickConnectPanelProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly onRevealApiKey: (clientId?: string) => Promise<string | null>;
  readonly onCopyEndpoint: () => Promise<void>;
}

export const QuickConnectPanel: React.FC<QuickConnectPanelProps> = ({
  snapshot,
  onRevealApiKey,
  onCopyEndpoint,
}) => {
  useAppLocale();
  const [toolId, setToolId] = useTraceString(CODEXTraceKeys.codexRevproxyRecipeTool);
  // @ephemeral-state: 当前预览选用的客户端密钥 ID 与复制成功瞬态提示
  const [clientId, setClientId] = useState("default");
  const [copied, setCopied] = useState(false);

  const enabledClients = snapshot.config.clients.filter((c) => c.enabled);
  const activeClient = enabledClients.find((c) => c.id === clientId) ?? enabledClients[0];
  const recipe = resolveRecipeTool(toolId);
  const maskedKey = activeClient?.id === "default" ? snapshot.config.apiKeyMasked : `sk-motehalo-client-•••• (${activeClient?.name ?? t("codex:revproxy.connect.clientFallback")})`;
  const preview = recipe.buildSnippet(snapshot.baseUrl, maskedKey);

  const handleCopyWithRealKey = async () => {
    const key = await onRevealApiKey(activeClient?.id);
    if (!key) return;
    const text = recipe.buildSnippet(snapshot.baseUrl, key);
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      showMoteHaloToast(t("codex:revproxy.connect.copiedRecipe", { name: recipe.name }));
      setTimeout(() => setCopied(false), 1800);
    } catch {
      showMoteHaloToast(t("codex:revproxy.hook.copyFailed"));
    }
  };

  return (
    <section className="rp-panel flex flex-col gap-3">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <Sparkles size={14} className="text-accent-ink" />
          <h3>{t("codex:revproxy.connect.quickTitle")}</h3>
          <MoteHaloBadge tone="neutral">{t("codex:revproxy.connect.quickBadge")}</MoteHaloBadge>
        </div>
        <div className="flex items-center gap-2">
          <MoteHaloSelect
            compact
            aria-label={t("codex:revproxy.connect.selectKeyAria")}
            value={activeClient?.id ?? "default"}
            onValueChange={setClientId}
            style={{ backgroundColor: "var(--motehalo-surface)" }}
            className="h-[30px] w-auto min-w-[132px] max-w-44 rounded-[8px] pl-2.5 pr-2 text-xs"
          >
            {enabledClients.map((c) => (
              <option key={c.id} value={c.id}>
                {t("codex:revproxy.connect.keyPrefix", { name: c.name })}
              </option>
            ))}
          </MoteHaloSelect>
          <MoteHaloButton size="sm" variant="secondary" icon={<Copy size={11} />} onClick={() => void onCopyEndpoint()}>
            {t("codex:revproxy.connect.copyEndpoint")}
          </MoteHaloButton>
        </div>
      </div>

      <div className="flex flex-wrap gap-1.5">
        {TOOL_RECIPES.map((item) => {
          const active = item.id === recipe.id;
          return (
            <button
              key={item.id}
              type="button"
              aria-pressed={active}
              onClick={() => setToolId(item.id)}
              className="motehalo-focus-ring inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-[8px] px-2.5 text-xs font-medium transition-colors"
              style={
                active
                  ? {
                      backgroundColor: "var(--motehalo-accent-soft)",
                      color: "var(--motehalo-accent-text)",
                      border: "1px solid color-mix(in srgb, var(--motehalo-accent) 42%, transparent)",
                    }
                  : {
                      backgroundColor: "var(--motehalo-surface-subtle)",
                      color: "var(--motehalo-text-secondary)",
                      border: "1px solid var(--motehalo-border)",
                    }
              }
            >
              <span>{item.name}</span>
            </button>
          );
        })}
      </div>

      <div
        className="flex flex-col gap-2 rounded-[10px] p-3"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Terminal size={12} className="shrink-0 text-accent-ink" />
            {recipe.hint}
          </span>
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={copied ? <Check size={12} /> : <KeyRound size={12} />}
            onClick={() => void handleCopyWithRealKey()}
          >
            {copied ? t("codex:revproxy.connect.copiedReal") : t("codex:revproxy.connect.copyReal")}
          </MoteHaloButton>
        </div>
        <pre
          className="overflow-x-auto rounded-[8px] p-3 font-mono text-[11px] leading-relaxed select-text"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
            color: "var(--motehalo-text-primary)",
          }}
        >
          {preview}
        </pre>
      </div>
    </section>
  );
};
