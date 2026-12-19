import React, { useMemo, useRef, useState } from "react";
import { Ban, Check, Plus, Search, Tags, X } from "lucide-react";
import { MoteHaloAnchoredSurface } from "@motehalo/core-design-system";

export interface FilterTagSectionProps {
  readonly allTags: readonly string[];
  readonly tagCounts?: Readonly<Record<string, number>>;
  readonly includeTags: readonly string[];
  readonly excludeTags: readonly string[];
  readonly onToggleIncludeTag: (tag: string) => void;
  readonly onToggleExcludeTag?: (tag: string) => void;
  readonly onOpenTagManager?: () => void;
  readonly onClosePopover: () => void;
}

/**
 * 自定义标签筛选分区：
 * 主面板内直接展示已选「含 / 不含」标签胶囊与「+」添加按钮；
 * 点击「+」弹出悬浮标签选择弹窗，顶部提供「包含 / 排除」Tab 切换并支持一键组合筛选。
 */
export const FilterTagSection: React.FC<FilterTagSectionProps> = ({
  allTags,
  tagCounts,
  includeTags,
  excludeTags,
  onToggleIncludeTag,
  onToggleExcludeTag,
  onOpenTagManager,
  onClosePopover,
}) => {
  // @ephemeral-state: 标签选择悬浮窗开关与当前包含/排除模式游标，真实筛选列表由 OperationTrace 持久化
  const [pickerOpen, setPickerOpen] = useState(false);
  // @ephemeral-state: 标签选择悬浮窗内的包含/排除 Tab 游标
  const [mode, setMode] = useState<"include" | "exclude">(() =>
    onToggleExcludeTag && excludeTags.length > 0 && includeTags.length === 0 ? "exclude" : "include",
  );
  // @ephemeral-state: 多标签场景下的弹窗内临时搜索词
  const [tagSearch, setTagSearch] = useState("");
  const addButtonRef = useRef<HTMLButtonElement | null>(null);

  const effectiveMode: "include" | "exclude" = onToggleExcludeTag ? mode : "include";

  const includeSet = useMemo(
    () => new Set(includeTags.map((t) => t.trim().toLowerCase())),
    [includeTags],
  );
  const excludeSet = useMemo(
    () => new Set(excludeTags.map((t) => t.trim().toLowerCase())),
    [excludeTags],
  );

  const visibleTags = useMemo(() => {
    const q = tagSearch.trim().toLowerCase();
    if (!q) return allTags;
    return allTags.filter((t) => t.toLowerCase().includes(q));
  }, [allTags, tagSearch]);

  const hasAnyTagFilter = includeTags.length > 0 || excludeTags.length > 0;

  return (
    <div className="flex flex-col gap-2" data-testid="filter-tag-section">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <Tags size={12} style={{ color: "var(--motehalo-text-tertiary)" }} />
          <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
            自定义标签
          </span>
        </div>

        {onOpenTagManager && (
          <button
            type="button"
            data-testid="popover-open-tag-manager"
            onClick={() => {
              setPickerOpen(false);
              onClosePopover();
              onOpenTagManager();
            }}
            className="motehalo-focus-ring inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
            style={{ color: "var(--motehalo-accent)" }}
          >
            管理标签
          </button>
        )}
      </div>

      {allTags.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5" data-testid="filter-active-tag-summary">
          {includeTags.map((tag) => (
            <button
              key={`inc-${tag}`}
              type="button"
              data-testid={`filter-active-include-${tag}`}
              onClick={() => onToggleIncludeTag(tag)}
              title={`包含 #${tag}，点击移除`}
              className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--motehalo-accent-soft)",
                color: "var(--motehalo-accent)",
                border: "1px solid var(--motehalo-accent)",
              }}
            >
              <Check size={11} className="shrink-0" />
              <span>含 #{tag}</span>
              <X size={11} className="ml-0.5 shrink-0 opacity-75" />
            </button>
          ))}

          {excludeTags.map((tag) => (
            <button
              key={`exc-${tag}`}
              type="button"
              data-testid={`filter-active-exclude-${tag}`}
              onClick={() => onToggleExcludeTag?.(tag)}
              title={`排除 #${tag}，点击移除`}
              className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--motehalo-danger-soft)",
                color: "var(--motehalo-danger)",
                border: "1px solid var(--motehalo-danger)",
              }}
            >
              <Ban size={11} className="shrink-0" />
              <span>不含 #{tag}</span>
              <X size={11} className="ml-0.5 shrink-0 opacity-75" />
            </button>
          ))}

          <button
            ref={addButtonRef}
            type="button"
            data-testid="filter-tag-add-btn"
            aria-expanded={pickerOpen}
            aria-haspopup="dialog"
            aria-label="添加包含或排除标签"
            title="添加包含或排除标签"
            onClick={() => setPickerOpen((prev) => !prev)}
            className={`motehalo-focus-ring inline-flex h-7 items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:border-[var(--motehalo-accent)] hover:text-[var(--motehalo-accent)] ${
              hasAnyTagFilter ? "w-7" : "px-2.5"
            }`}
            style={{
              backgroundColor: pickerOpen ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: pickerOpen ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
              border: pickerOpen ? "1px solid var(--motehalo-accent)" : "1px dashed var(--motehalo-border)",
            }}
          >
            <Plus size={13} className="shrink-0" />
            {!hasAnyTagFilter && <span>添加标签</span>}
          </button>

          <MoteHaloAnchoredSurface
            open={pickerOpen}
            anchor={addButtonRef.current}
            onClose={() => setPickerOpen(false)}
            side="top"
            align="start"
            sideOffset={8}
            role="dialog"
            ariaLabel="选择包含或排除标签"
            testId="filter-tag-picker-popover"
            className="flex w-[320px] max-w-[90vw] flex-col overflow-hidden rounded-[14px]"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
              boxShadow: "var(--motehalo-shadow-float)",
            }}
          >
            {/* 弹窗顶栏：包含 / 排除 Tab 切换 + 关闭 */}
            <div
              className="flex items-center justify-between gap-2 px-3 py-2"
              style={{ borderBottom: "1px solid var(--motehalo-border)" }}
            >
              {onToggleExcludeTag ? (
                <div
                  role="tablist"
                  aria-label="标签筛选模式"
                  data-testid="filter-tag-mode-switch"
                  className="inline-flex h-7 items-center gap-0.5 rounded-[8px] p-0.5"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <button
                    type="button"
                    role="tab"
                    data-testid="filter-tag-mode-include"
                    aria-selected={effectiveMode === "include"}
                    onClick={() => setMode("include")}
                    className="motehalo-focus-ring inline-flex h-[22px] items-center gap-1 rounded-[6px] px-2.5 text-[11px] font-semibold cursor-pointer transition-colors"
                    style={
                      effectiveMode === "include"
                        ? {
                            backgroundColor: "var(--motehalo-accent-soft)",
                            color: "var(--motehalo-accent)",
                          }
                        : { color: "var(--motehalo-text-tertiary)" }
                    }
                  >
                    <Plus size={11} />
                    <span>包含</span>
                  </button>
                  <button
                    type="button"
                    role="tab"
                    data-testid="filter-tag-mode-exclude"
                    aria-selected={effectiveMode === "exclude"}
                    onClick={() => setMode("exclude")}
                    className="motehalo-focus-ring inline-flex h-[22px] items-center gap-1 rounded-[6px] px-2.5 text-[11px] font-semibold cursor-pointer transition-colors"
                    style={
                      effectiveMode === "exclude"
                        ? {
                            backgroundColor: "var(--motehalo-danger-soft)",
                            color: "var(--motehalo-danger)",
                          }
                        : { color: "var(--motehalo-text-tertiary)" }
                    }
                  >
                    <Ban size={11} />
                    <span>排除</span>
                  </button>
                </div>
              ) : (
                <span className="text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  选择包含标签
                </span>
              )}

              <button
                type="button"
                data-testid="filter-tag-picker-close"
                aria-label="关闭标签选择弹窗"
                onClick={() => setPickerOpen(false)}
                className="motehalo-focus-ring inline-flex h-6 w-6 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <X size={13} />
              </button>
            </div>

            {/* 模式引导与标签列表 */}
            <div className="flex flex-col gap-2 px-3 pt-2.5 pb-3">
              {onToggleExcludeTag && (
                <div className="text-[10.5px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {effectiveMode === "exclude"
                    ? "排除模式：点击标签隐藏带有该标签的账号"
                    : "包含模式：点击标签筛选带有任意所选标签的账号"}
                </div>
              )}

              {allTags.length > 6 && (
                <div
                  className="flex h-7 items-center gap-1.5 rounded-[8px] px-2"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <Search size={11} style={{ color: "var(--motehalo-text-tertiary)" }} />
                  <input
                    type="text"
                    value={tagSearch}
                    onChange={(e) => setTagSearch(e.target.value)}
                    placeholder="筛选标签名称..."
                    className="h-full min-w-0 flex-1 bg-transparent text-[11px] outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  />
                  {tagSearch && (
                    <button
                      type="button"
                      onClick={() => setTagSearch("")}
                      aria-label="清空标签搜索"
                      className="cursor-pointer opacity-70 hover:opacity-100"
                      style={{ color: "var(--motehalo-text-tertiary)" }}
                    >
                      <X size={11} />
                    </button>
                  )}
                </div>
              )}

              <div className="flex max-h-[210px] flex-wrap gap-1.5 overflow-y-auto py-0.5">
                {visibleTags.length > 0 ? (
                  visibleTags.map((tag) => {
                    const lower = tag.trim().toLowerCase();
                    const isInclude = includeSet.has(lower);
                    const isExclude = excludeSet.has(lower);
                    const count = tagCounts ? (tagCounts[tag] ?? 0) : undefined;
                    const chipState = isExclude ? "exclude" : isInclude ? "include" : "idle";
                    const title = isExclude
                      ? `已排除 #${tag}${effectiveMode === "exclude" ? "，点击取消排除" : "，点击改回包含"}`
                      : isInclude
                        ? `已包含 #${tag}${effectiveMode === "include" ? "，点击取消" : "，点击改为排除"}`
                        : effectiveMode === "exclude"
                          ? `点击排除含 #${tag} 的账号`
                          : `点击筛选含 #${tag} 的账号`;

                    return (
                      <button
                        key={tag}
                        type="button"
                        data-testid={`filter-tag-${tag}`}
                        data-filter-state={chipState}
                        aria-pressed={isInclude || isExclude}
                        title={title}
                        onClick={() => {
                          if (effectiveMode === "exclude" && onToggleExcludeTag) {
                            onToggleExcludeTag(tag);
                          } else {
                            onToggleIncludeTag(tag);
                          }
                        }}
                        className={`motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors ${
                          count !== undefined ? "pl-2.5 pr-1.5" : "px-2.5"
                        }`}
                        style={
                          isExclude
                            ? {
                                backgroundColor: "var(--motehalo-danger-soft)",
                                color: "var(--motehalo-danger)",
                                border: "1px solid var(--motehalo-danger)",
                              }
                            : isInclude
                              ? {
                                  backgroundColor: "var(--motehalo-accent-soft)",
                                  color: "var(--motehalo-accent)",
                                  border: "1px solid var(--motehalo-accent)",
                                }
                              : {
                                  backgroundColor: "var(--motehalo-surface-subtle)",
                                  color: "var(--motehalo-text-secondary)",
                                  border: "1px solid var(--motehalo-border)",
                                }
                        }
                      >
                        {isExclude && <Ban size={11} className="shrink-0" />}
                        {isInclude && <Check size={11} className="shrink-0" />}
                        <span>{isExclude ? `不含 #${tag}` : `#${tag}`}</span>
                        {count !== undefined && (
                          <span
                            data-testid={`filter-tag-${tag}-count`}
                            className="ml-0.5 inline-flex h-[16px] min-w-[16px] items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold leading-none tabular-nums"
                            style={{
                              backgroundColor: isExclude
                                ? "var(--motehalo-danger)"
                                : isInclude
                                  ? "var(--motehalo-accent)"
                                  : "var(--motehalo-surface)",
                              color:
                                isExclude || isInclude
                                  ? "#fff"
                                  : count > 0
                                    ? "var(--motehalo-text-secondary)"
                                    : "var(--motehalo-text-tertiary)",
                              border: isExclude || isInclude ? "1px solid transparent" : "1px solid var(--motehalo-border)",
                            }}
                          >
                            {count}
                          </span>
                        )}
                      </button>
                    );
                  })
                ) : (
                  <span className="py-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    未找到匹配「{tagSearch}」的标签
                  </span>
                )}
              </div>
            </div>
          </MoteHaloAnchoredSurface>
        </div>
      ) : (
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          暂无标签，点击右侧「管理标签」新建或直接通过降智检测打标
        </span>
      )}
    </div>
  );
};
