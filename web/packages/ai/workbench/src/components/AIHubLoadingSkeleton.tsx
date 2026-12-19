import React from "react";

export const AIHubLoadingSkeleton: React.FC = () => (
  <div data-testid="aihub-loading-skeleton" className="flex flex-col gap-3 animate-pulse">
    <div
      className="h-10 rounded-[12px]"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
    />
    <div className="grid gap-3" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(308px, 1fr))" }}>
      {[0, 1, 2].map((idx) => (
        <div
          key={idx}
          className="flex h-[268px] flex-col justify-between gap-3 rounded-[15px] p-4"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-2.5">
            <div className="h-8 w-8 rounded-[10px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
            <div className="flex flex-1 flex-col gap-1.5">
              <div className="h-3.5 w-24 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
              <div className="h-3 w-16 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
            </div>
          </div>
          <div className="h-24 rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          <div className="h-14 rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          <div className="h-6 rounded-[8px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
        </div>
      ))}
    </div>
  </div>
);
