import React, { useState } from "react";
import { Check, Copy, KeyRound, Sparkles, Terminal } from "lucide-react";
import { useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, showMoteHaloToast } from "@motehalo/core-design-system";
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
  const [toolId, setToolId] = useTraceString(CODEXTraceKeys.codexRevproxyRecipeTool);
  // @ephemeral-state: 当前预览选用的客户端密钥 ID 与复制成功瞬态提示
  const [clientId, setClientId] = useState("default");
  const [copied, setCopied] = useState(false);

  const enabledClients = snapshot.config.clients.filter((c) => c.enabled);
  const activeClient = enabledClients.find((c) => c.id === clientId) ?? enabledClients[0];
  const recipe = resolveRecipeTool(toolId);
  const maskedKey = activeClient?.id === "default" ? snapshot.config.apiKeyMasked : `sk-motehalo-client-•••• (${activeClient?.name ?? "客户端"})`;
  const preview = recipe.buildSnippet(snapshot.baseUrl, maskedKey);

  const handleCopyWithRealKey = async () => {
    const key = await onRevealApiKey(activeClient?.id);
    if (!key) return;
    const text = recipe.buildSnippet(snapshot.baseUrl, key);
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      showMoteHaloToast(`已复制 ${recipe.name} 完整接入配置（已填入真实密钥）`);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      showMoteHaloToast("复制失败，请检查剪贴板权限");
    }
  };

  return (
    <section className="rp-panel flex flex-col gap-3">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <Sparkles size={14} className="text-accent-ink" />
          <h3>主流工具一键接入配方</h3>
          <MoteHaloBadge tone="neutral">只读生成 · 零磁盘修改</MoteHaloBadge>
        </div>
        <div className="flex items-center gap-2">
          <select
            aria-label="选择接入客户端密钥"
            value={activeClient?.id ?? "default"}
            onChange={(e) => setClientId(e.target.value)}
            className="rp-select max-w-44"
          >
            {enabledClients.map((c) => (
              <option key={c.id} value={c.id}>
                密钥：{c.name}
              </option>
            ))}
          </select>
          <MoteHaloButton size="sm" variant="secondary" icon={<Copy size={11} />} onClick={() => void onCopyEndpoint()}>
            复制端点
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
                      color: "var(--motehalo-accent)",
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
            {copied ? "已复制真实配置" : "带真实密钥一键复制"}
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
