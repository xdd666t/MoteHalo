import "../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { Zap } from "lucide-react";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useAIStore, type PlatformToolbarRenderContext } from "@motehalo/ai-sdk";
import { CodexWakeupDialog, isCodexWakeupEligible } from "./CodexWakeupDialog";
import { CodexDegradeToolbarButton } from "../degrade/CodexDegradeToolbarButton";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";

export const CodexWakeupToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<CodexPayload, CodexQuota, CodexSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const subTab = useAIStore((s) => s.platformSubTabs.codex ?? "accounts");
  const [dialogOpen, setDialogOpen] = useState(false);

  const eligibleCount = useMemo(
    () => ctx.snapshot.accounts.filter(isCodexWakeupEligible).length,
    [ctx.snapshot.accounts],
  );

  if (subTab !== "accounts") return null;

  const handleOpen = () => {
    if (eligibleCount <= 0) {
      showMoteHaloToast(t("codex:wakeup.noEligibleToast"));
      return;
    }
    setDialogOpen(true);
  };

  return (
    <>
      <button
        type="button"
        data-testid="codex-wakeup-toolbar-btn"
        title={t("codex:wakeup.toolbarTitle")}
        onClick={handleOpen}
        className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center gap-1 rounded-[9px] px-2.5 text-xs font-medium whitespace-nowrap cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          color: "var(--motehalo-text-secondary)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <Zap size={13} />
        <span>{t("codex:wakeup.toolbarBtn")}</span>
      </button>

      <CodexDegradeToolbarButton ctx={ctx} />

      <CodexWakeupDialog
        open={dialogOpen}
        onClose={() => setDialogOpen(false)}
        accounts={ctx.snapshot.accounts}
        visibleAccounts={ctx.visibleAccounts ?? ctx.snapshot.accounts}
        privacyMode={ctx.snapshot.globalSettings.privacyMode}
        onCompleted={ctx.refresh}
      />
    </>
  );
};
