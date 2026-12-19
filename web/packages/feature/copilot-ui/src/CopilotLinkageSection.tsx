import React from "react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
import type { PlatformSettingsRenderContext } from "@motehalo/ai-sdk";
import type { CopilotSettings } from "./types";

export const CopilotLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<CopilotSettings>;
}> = ({ ctx }) => {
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
        GitHub Copilot 外部工具联动
      </div>
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号同步写入 OpenCode (github-copilot)
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            切换账号后原子更新 OpenCode auth.json 中的 github-copilot 凭据
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncOpenCodeOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncOpenCodeOnSwitch: v })}
          ariaLabel="切号同步写入 OpenCode github-copilot"
        />
      </div>
    </div>
  );
};
