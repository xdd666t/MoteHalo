import React, { useState } from "react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import type { PlatformSettingsRenderContext } from "@motehalo/ai-sdk";
import type { CodeBuddySettings } from "./types";

export const CodeBuddyLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<CodeBuddySettings>;
}> = ({ ctx }) => {
  const s = ctx.settings;
  const env = useAppEnvironment();
  const { data: status } = useRpcQuery("codebuddy.linkageStatus", {}, { staleTime: 30_000 });
  const { data: followStatus, refetch: refetchFollow } = useRpcQuery(
    "codebuddy.terminalFollowStatus",
    {},
    { staleTime: 15_000 },
  );
  const [followBusy, setFollowBusy] = useState(false); // @ephemeral-state: 终端跟随安装按钮瞬时忙碌态
  const installedJB = (status?.jetbrainsTargets ?? []).filter((t) => t.pluginInstalled);

  const handleToggleFollow = async (install: boolean) => {
    setFollowBusy(true);
    try {
      await env.backend.call(
        install ? "codebuddy.installTerminalFollow" : "codebuddy.uninstallTerminalFollow",
        {},
      );
      await refetchFollow();
      showMoteHaloToast(install ? "已安装 CodeBuddy 终端跟随钩子" : "已卸载 CodeBuddy 终端跟随钩子");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "操作终端跟随失败");
    } finally {
      setFollowBusy(false);
    }
  };

  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          CodeBuddy 多端凭据联动（CLI / VS Code / JetBrains）
        </div>
        <div className="flex flex-wrap items-center gap-1">
          <MoteHaloBadge tone={status?.cliAvailable || status?.cliAuthExists ? "success" : "neutral"}>
            CLI {status?.cliAvailable ? "已就绪" : status?.cliAuthExists ? "已登录" : "未检测到"}
          </MoteHaloBadge>
          {installedJB.length > 0 && (
            <MoteHaloBadge tone="accent">JetBrains {installedJB.length} 个</MoteHaloBadge>
          )}
        </div>
      </div>

      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号同步写入 CodeBuddy Code CLI (cbc)
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            保留 cbc 私有字段并自动清理登出标记，CN 与国际版自动匹配域名
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncCliOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncCliOnSwitch: v })}
          ariaLabel="切号同步写入 CodeBuddy Code CLI"
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号同步注入 VS Code CodeBuddy 扩展
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            加密写入 VS Code SecretStorage（Tencent-Cloud.coding-copilot）
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncVscodeExtOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncVscodeExtOnSwitch: v })}
          ariaLabel="切号同步注入 VS Code CodeBuddy 扩展"
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号同步注入 JetBrains IDE 插件
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {installedJB.length > 0
              ? `已发现插件：${installedJB.map((t) => t.name).join("、")}`
              : "支持 IntelliJ IDEA / PyCharm（仅写入已安装 coding-copilot 插件的配置目录）"}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncJetbrainsOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncJetbrainsOnSwitch: v })}
          ariaLabel="切号同步注入 JetBrains IDE 插件"
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号时共享本地历史会话
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            自动备份并同步 CodeBuddyExtension 正文、vscdb 索引与 5.0+ Catalog 目录至目标账号
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.shareSessionsOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, shareSessionsOnSwitch: v })}
          ariaLabel="CodeBuddy 切号时共享本地历史会话"
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="flex items-center gap-1.5 text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            <span>终端跟随模式（零明文凭据指针）</span>
            <MoteHaloBadge tone={followStatus?.installed ? "success" : "neutral"}>
              {followStatus?.installed ? "已安装" : "未安装"}
            </MoteHaloBadge>
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            在 PowerShell / zsh / bash Profile 写入幂等钩子，直接执行 codebuddy 自动跟随当前激活账号
          </div>
        </div>
        <MoteHaloButton
          size="sm"
          variant={followStatus?.installed ? "ghost" : "secondary"}
          disabled={followBusy}
          onClick={() => void handleToggleFollow(!followStatus?.installed)}
        >
          {followStatus?.installed ? "卸载钩子" : "安装钩子"}
        </MoteHaloButton>
      </div>
    </div>
  );
};
