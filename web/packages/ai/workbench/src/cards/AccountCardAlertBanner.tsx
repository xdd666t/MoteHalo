import React from "react";
import { AlertTriangle, Ban } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import { CardSelectionContext } from "./CardSelectionSupport";

export interface AccountCardAlertBannerProps {
  readonly message: string;
  readonly detail?: string;
  readonly variant?: "alert" | "banned";
  readonly tone?: "danger" | "warning";
  readonly actions?: React.ReactNode;
  readonly testId?: string;
  readonly onOpenRiskTimeline?: () => void;
}

/**
 * 账号卡片内联风控/异常报错条：悬停展示完整诊断原文，点击文案直达风控时间线，右侧保留独立恢复操作按钮。
 */
export const AccountCardAlertBanner: React.FC<AccountCardAlertBannerProps> = ({
  message,
  detail,
  variant = "alert",
  tone = "danger",
  actions,
  testId,
  onOpenRiskTimeline,
}) => {
  useAppLocale();
  const cardCtx = React.useContext(CardSelectionContext);
  const handleOpen = onOpenRiskTimeline ?? cardCtx.onOpenRiskTimeline;
  const Icon = variant === "banned" ? Ban : AlertTriangle;
  const isWarning = variant !== "banned" && tone === "warning";
  const fgColor = isWarning ? "var(--motehalo-warning-text)" : "var(--motehalo-danger-text)";
  const bgColor = isWarning ? "var(--motehalo-warning-soft)" : "var(--motehalo-danger-soft)";
  const tooltipDetail = detail && detail.trim() ? detail : message;

  const tooltipContent = (
    <div className="flex max-w-[320px] flex-col gap-1">
      <div
        className="flex items-center gap-1.5 text-[11px] font-semibold leading-4"
        style={{ color: fgColor }}
      >
        <span
          className="h-1.5 w-1.5 shrink-0 rounded-full"
          style={{ backgroundColor: fgColor }}
        />
        <span>{variant === "banned" ? t("aiWorkbench:cards.bannedDetailTitle") : t("aiWorkbench:cards.riskDetailTitle")}</span>
      </div>
      <div
        className="text-[11.5px] leading-[1.45] break-words whitespace-pre-wrap"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        {tooltipDetail}
      </div>
      {handleOpen && (
        <div className="pt-0.5 text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:cards.openRiskTimelineHint")}
        </div>
      )}
    </div>
  );

  return (
    <div
      data-testid={testId}
      data-tone={isWarning ? "warning" : "danger"}
      className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-1.5 text-[11px]"
      style={{ backgroundColor: bgColor, color: fgColor }}
    >
      <MoteHaloTooltip
        variant="card"
        side="top"
        delayMs={140}
        maxWidth="min(340px, calc(100vw - 16px))"
        content={tooltipContent}
      >
        <button
          type="button"
          data-testid={testId ? `${testId}-trigger` : undefined}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={
            handleOpen
              ? (e) => {
                  e.stopPropagation();
                  handleOpen();
                }
              : undefined
          }
          className={`flex min-w-0 flex-1 items-center gap-1.5 truncate text-left ${
            handleOpen ? "cursor-pointer hover:underline" : "cursor-default"
          }`}
          style={{ color: fgColor }}
        >
          <Icon size={12} className="shrink-0" />
          <span className="truncate">{message}</span>
        </button>
      </MoteHaloTooltip>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
};
