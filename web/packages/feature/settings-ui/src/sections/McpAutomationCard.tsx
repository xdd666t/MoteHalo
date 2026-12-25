import React from "react";
import { Copy, Terminal } from "lucide-react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  showMoteHaloToast,
} from "@motehalo/core-design-system";

const EMPTY_PARAMS = {} as const;
const DEFAULT_MCP_JSON = JSON.stringify(
  {
    mcpServers: {
      motehalo: {
        command: "motehalo-cli",
        args: ["mcp", "serve"],
      },
    },
  },
  null,
  2,
);

export const McpAutomationCard: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const infoQuery = useRpcQuery("host.automationInfo", EMPTY_PARAMS, {
    staleTime: 30_000,
  });

  const data = infoQuery.data;
  const cliDetected = Boolean(data?.cliDetected);
  const cliPath = data?.cliPath || "motehalo-cli";
  const mcpConfigJson = data?.mcpConfigJson || DEFAULT_MCP_JSON;
  const doctorCommand = data?.doctorCommand || "motehalo-cli doctor --json";

  const copyText = async (text: string, label: string) => {
    try {
      await env.backend.call("host.writeClipboard", { text });
      showMoteHaloToast(t("settings:mcp.copied", { label }));
      return;
    } catch {
      try {
        await navigator.clipboard.writeText(text);
        showMoteHaloToast(t("settings:mcp.copied", { label }));
        return;
      } catch {
        showMoteHaloToast(t("settings:mcp.copyFailed", { label }));
      }
    }
  };

  return (
    <MoteHaloCard className="flex flex-col gap-3 p-5" data-testid="settings-mcp-card">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Terminal size={15} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">{t("settings:mcp.title")}</span>
          <MoteHaloBadge tone={cliDetected ? "success" : "neutral"} dot={cliDetected}>
            {cliDetected ? t("settings:mcp.readyBadge") : t("settings:mcp.standaloneBadge")}
          </MoteHaloBadge>
        </div>
        <div className="flex items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="secondary"
            data-testid="settings-copy-doctor-btn"
            icon={<Copy size={12} />}
            onClick={() => void copyText(doctorCommand, t("settings:mcp.copyDoctorLabel"))}
          >
            {t("settings:mcp.copyDoctorBtn")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="primary"
            data-testid="settings-copy-mcp-btn"
            icon={<Copy size={12} />}
            onClick={() => void copyText(mcpConfigJson, t("settings:mcp.copyMcpLabel"))}
          >
            {t("settings:mcp.copyMcpBtn")}
          </MoteHaloButton>
        </div>
      </div>

      <div className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("settings:mcp.descPrefix")}
        <span className="font-mono">check_connection</span> /{" "}
        <span className="font-mono">list_platforms</span> /{" "}
        <span className="font-mono">list_accounts</span> /{" "}
        <span className="font-mono">get_quota</span> /{" "}
        <span className="font-mono">switch_account</span>
        {t("settings:mcp.descSuffix")}
      </div>

      <div className="flex flex-wrap items-center gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span>{t("settings:mcp.cliPathLabel")}</span>
        <span className="truncate font-mono select-text" title={cliPath} style={{ color: "var(--motehalo-text-secondary)" }}>
          {cliPath}
        </span>
      </div>

      <pre
        data-testid="settings-mcp-config-json"
        className="max-h-44 overflow-auto select-text rounded-[10px] p-3 font-mono text-[11px] leading-5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
          color: "var(--motehalo-text-primary)",
        }}
      >
        {mcpConfigJson}
      </pre>

      <div
        className="flex flex-col gap-2 rounded-[10px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:mcp.addToPathTitle")}
        </div>
        {[
          {
            id: "win",
            label: "Windows (PowerShell)",
            cmd: `[Environment]::SetEnvironmentVariable("Path", $env:Path + ";${cliPath.replace(/\\[^\\]+$/, "")}", "User")`,
          },
          {
            id: "mac",
            label: "macOS (zsh)",
            cmd: `sudo ln -sf "/Applications/MoteHalo.app/Contents/MacOS/motehalo-cli" /usr/local/bin/motehalo-cli`,
          },
          {
            id: "linux",
            label: "Linux (bash/zsh)",
            cmd: `sudo ln -sf "/opt/motehalo/motehalo-cli" /usr/local/bin/motehalo-cli`,
          },
        ].map((item) => (
          <div key={item.id} className="flex items-center justify-between gap-2 text-[11px]">
            <div className="min-w-0 flex-1">
              <span className="mr-1.5 font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {item.label}:
              </span>
              <code className="break-all font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {item.cmd}
              </code>
            </div>
            <MoteHaloButton
              size="sm"
              variant="ghost"
              data-testid={`settings-copy-path-${item.id}`}
              onClick={() => void copyText(item.cmd, t("settings:mcp.pathCommandLabel", { label: item.label }))}
            >
              <Copy size={11} />
              {t("settings:mcp.copyBtn")}
            </MoteHaloButton>
          </div>
        ))}
      </div>
    </MoteHaloCard>
  );
};
