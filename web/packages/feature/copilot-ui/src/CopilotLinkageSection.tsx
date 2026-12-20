import "./locales/zh-CN";
import React from "react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { PlatformSettingsRenderContext } from "@motehalo/ai-sdk";
import type { CopilotSettings } from "./types";

export const CopilotLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<CopilotSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const s = ctx.settings;
  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("copilot:linkage.title")}
      </div>
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("copilot:linkage.syncOpenCodeTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("copilot:linkage.syncOpenCodeDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncOpenCodeOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncOpenCodeOnSwitch: v })}
          ariaLabel={t("copilot:linkage.syncOpenCodeAria")}
        />
      </div>
    </div>
  );
};
