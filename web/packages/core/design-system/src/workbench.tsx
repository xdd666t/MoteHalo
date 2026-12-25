import React from "react";

/**
 * 全铺满 100vh 桌面工作台双栏骨架：
 * 固定顶栏 + 左侧独立纵滚参数/导航栏 + 右侧 >=75% 沉浸主画布（消灭居中卡片留白与整页挤压）。
 */
export const SplitWorkbenchLayout: React.FC<{
  readonly header?: React.ReactNode;
  readonly sidebar?: React.ReactNode;
  readonly mobileNav?: React.ReactNode;
  readonly sidebarWidthClass?: string;
  readonly children: React.ReactNode;
  readonly footer?: React.ReactNode;
}> = ({ header, sidebar, mobileNav, sidebarWidthClass = "w-[280px] xl:w-[310px]", children, footer }) => (
  <div className="flex h-full w-full flex-col overflow-hidden">
    {header && (
      <div
        className="flex shrink-0 items-center justify-between gap-2.5 px-4 py-2"
        style={{
          backgroundColor: "var(--motehalo-surface)",
          borderBottom: "1px solid var(--motehalo-border)",
        }}
      >
        {header}
      </div>
    )}
    {mobileNav && (
      <nav
        data-testid="split-workbench-mobile-nav"
        className="flex shrink-0 items-center gap-1 overflow-x-auto px-3 py-1.5 after:block after:w-1.5 after:shrink-0 after:content-[''] lg:hidden"
        style={{
          backgroundColor: "var(--motehalo-rail-bg)",
          borderBottom: "1px solid var(--motehalo-border)",
        }}
      >
        {mobileNav}
      </nav>
    )}
    <div className="flex min-h-0 flex-1 overflow-hidden">
      {sidebar && (
        <aside
          className={`${mobileNav ? "hidden lg:flex" : "flex"} h-full shrink-0 flex-col overflow-y-auto ${sidebarWidthClass}`}
          style={{
            backgroundColor: "var(--motehalo-rail-bg)",
            borderRight: "1px solid var(--motehalo-border)",
          }}
        >
          {sidebar}
        </aside>
      )}
      <section className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>
        {footer && (
          <div
            className="shrink-0 px-4 py-2.5"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              borderTop: "1px solid var(--motehalo-border)",
            }}
          >
            {footer}
          </div>
        )}
      </section>
    </div>
  </div>
);
