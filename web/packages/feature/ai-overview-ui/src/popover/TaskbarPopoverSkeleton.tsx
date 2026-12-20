import React from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";

const METER_SLOTS = [
  { labelW: 54, pctW: 26, hintW: "72%", delay: "80ms" },
  { labelW: 62, pctW: 26, hintW: "68%", delay: "110ms" },
  { labelW: 52, pctW: 30, hintW: "40%", delay: "140ms" },
  { labelW: 64, pctW: 30, hintW: "42%", delay: "170ms" },
] as const;

const ACCOUNT_ROW_SLOTS = [
  { nameW: 104, badgeW: 34, accentBadge: true, quotaW: 74, opacity: 1, delay: "260ms" },
  { nameW: 92, badgeW: 46, accentBadge: false, quotaW: 70, opacity: 0.78, delay: "290ms" },
] as const;

export const TaskbarPopoverSkeleton: React.FC = () => {
  useAppLocale();
  return (
  <div
    data-testid="popover-loading-skeleton"
    role="status"
    aria-busy="true"
    aria-label={t("aiOverview:popover.skeletonAria")}
    className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-hidden p-3"
  >
    {/* 当前活跃账号配额大卡骨架 */}
    <div
      className="flex flex-col gap-2 rounded-[12px] p-2.5"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <span
          className="motehalo-shimmer h-[14px] w-[136px] rounded-[5px]"
          style={{ animationDelay: "50ms" }}
        />
        <span
          className="motehalo-shimmer-accent h-[20px] w-[44px] rounded-full"
          style={{ animationDelay: "50ms" }}
        />
      </div>

      <div className="grid grid-cols-2 gap-1.5">
        {METER_SLOTS.map((slot, idx) => (
          <div
            key={idx}
            className="flex flex-col gap-1.5 rounded-[7px] px-2 py-[7px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
          >
            <div className="flex items-center justify-between gap-1.5">
              <span
                className="motehalo-shimmer h-[10px] rounded-[4px]"
                style={{ width: slot.labelW, animationDelay: slot.delay }}
              />
              <span
                className="motehalo-shimmer h-[10px] rounded-[4px]"
                style={{ width: slot.pctW, animationDelay: slot.delay }}
              />
            </div>
            <span
              className="motehalo-shimmer h-[4px] w-full rounded-full"
              style={{ animationDelay: slot.delay }}
            />
            <span
              className="motehalo-shimmer h-[8px] rounded-[4px]"
              style={{ width: slot.hintW, animationDelay: slot.delay }}
            />
          </div>
        ))}
      </div>

      <div
        className="flex h-[28px] items-center justify-between rounded-[8px] px-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <span
          className="motehalo-shimmer h-[10px] w-[94px] rounded-[4px]"
          style={{ animationDelay: "190ms" }}
        />
        <span
          className="motehalo-shimmer h-[10px] w-[76px] rounded-[4px]"
          style={{ animationDelay: "190ms" }}
        />
      </div>
    </div>

    {/* 推荐切换卡片骨架 */}
    <div
      className="flex items-center justify-between gap-2.5 rounded-[10px] px-2.5 py-[9px]"
      style={{
        backgroundColor: "var(--motehalo-accent-soft)",
        border: "1px solid var(--motehalo-accent-ring, var(--motehalo-accent))",
      }}
    >
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <span
          className="motehalo-shimmer-accent h-[10px] w-[82px] rounded-[4px]"
          style={{ animationDelay: "210ms" }}
        />
        <span
          className="motehalo-shimmer h-[12px] w-[142px] rounded-[4px]"
          style={{ animationDelay: "210ms" }}
        />
        <span
          className="motehalo-shimmer h-[9px] w-[108px] rounded-[4px]"
          style={{ animationDelay: "210ms" }}
        />
      </div>
      <span
        className="motehalo-shimmer-accent h-[28px] w-[60px] shrink-0 rounded-[8px]"
        style={{ animationDelay: "210ms" }}
      />
    </div>

    {/* 快捷账号列表骨架 */}
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between px-0.5">
        <span
          className="motehalo-shimmer h-[10px] w-[96px] rounded-[4px]"
          style={{ animationDelay: "240ms" }}
        />
        <span
          className="motehalo-shimmer h-[10px] w-[24px] rounded-[4px]"
          style={{ animationDelay: "240ms" }}
        />
      </div>
      {ACCOUNT_ROW_SLOTS.map((row, idx) => (
        <div
          key={idx}
          className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-2"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
            opacity: row.opacity,
          }}
        >
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <span
              className="motehalo-shimmer h-4 w-4 shrink-0 rounded-full"
              style={{ animationDelay: row.delay }}
            />
            <span
              className="motehalo-shimmer h-[11px] rounded-[4px]"
              style={{ width: row.nameW, animationDelay: row.delay }}
            />
            <span
              className={`${row.accentBadge ? "motehalo-shimmer-accent" : "motehalo-shimmer"} h-[16px] rounded-full`}
              style={{ width: row.badgeW, animationDelay: row.delay }}
            />
          </div>
          <span
            className="motehalo-shimmer h-[11px] shrink-0 rounded-[4px]"
            style={{ width: row.quotaW, animationDelay: row.delay }}
          />
        </div>
      ))}
    </div>
  </div>
  );
};
