import "../locales/zh-CN";
import React from "react";
import { Loader2 } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AntigravityAlertAction } from "../antigravityHelpers";

export interface AntigravityCliActionButtonProps {
  readonly action: Extract<AntigravityAlertAction, { readonly kind: "install_cli" | "refresh" }>;
  readonly testIdPrefix: string;
  readonly accountId: string;
  readonly isRefreshing?: boolean;
  readonly onInstall?: () => void;
  readonly onRefresh: () => void;
}

/**
 * 在 Antigravity 卡片/紧凑格/表格告警行内渲染统一的 CLI 安装、升级或刷新按钮。
 */
export const AntigravityCliActionButton: React.FC<AntigravityCliActionButtonProps> = ({
  action,
  testIdPrefix,
  accountId,
  isRefreshing = false,
  onInstall,
  onRefresh,
}) => {
  useAppLocale();
  if (action.kind === "install_cli") {
    return (
      <button
        type="button"
        data-testid={`${testIdPrefix}-install-cli-${accountId}`}
        title={action.title}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={onInstall}
        className="inline-flex shrink-0 items-center gap-1 font-semibold underline cursor-pointer"
      >
        {action.busy && <Loader2 size={10} className="animate-spin" />}
        {action.label}
      </button>
    );
  }
  return (
    <button
      type="button"
      data-testid={`${testIdPrefix}-cli-refresh-${accountId}`}
      title={action.title}
      disabled={isRefreshing}
      onPointerDown={(e) => e.stopPropagation()}
      onClick={onRefresh}
      className="shrink-0 font-semibold underline cursor-pointer disabled:opacity-50"
    >
      {isRefreshing ? t("antigravity:cli.refreshing") : action.label}
    </button>
  );
};
