import React from "react";
import { Loader2, ShieldCheck } from "lucide-react";
import { useAIStore, type PlatformToolbarRenderContext } from "@motehalo/ai-sdk";
import { isCodexDegradeRunning, type CodexPayload, type CodexQuota, type CodexSettings } from "../types";
import { openDegradeFromToolbar, useCodexDegradeStore } from "./useCodexDegradeStore";

const EMPTY_SELECTED_IDS: readonly string[] = [];

export const CodexDegradeToolbarButton: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<CodexPayload, CodexQuota, CodexSettings>;
}> = ({ ctx }) => {
  const pageSelectedIds = useAIStore((s) => s.selectedIds.codex ?? EMPTY_SELECTED_IDS);
  const active = useCodexDegradeStore((s) => s.active);
  const running = isCodexDegradeRunning(active);

  const handleOpen = () => {
    const visibleSet = new Set((ctx.visibleAccounts ?? ctx.snapshot.accounts).map((a) => a.id));
    const preselected = pageSelectedIds.filter((id) => visibleSet.has(id));
    openDegradeFromToolbar(preselected.length > 0 ? preselected : undefined);
  };

  return (
    <button
      type="button"
      data-testid="codex-degrade-toolbar-btn"
      title="降智检测（纯本机官方 Codex CLI 只读沙盒隔离 · 融合 Magpie 指纹与 Cockpit 基准）"
      onClick={handleOpen}
      className="motehalo-focus-ring inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-[9px] px-2.5 text-xs font-medium whitespace-nowrap transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{
        backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
        color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
        border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
      }}
    >
      {running ? <Loader2 size={13} className="animate-spin" /> : <ShieldCheck size={13} />}
      <span>降智检测</span>
    </button>
  );
};
