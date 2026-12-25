import React, { useMemo, useRef, useState } from "react";
import { Ban, Check, Plus, Search, Tags, X } from "lucide-react";
import { MoteHaloAnchoredSurface } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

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
  useAppLocale();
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
            {t("aiWorkbench:filter.tagSectionTitle")}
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
            style={{ color: "var(--motehalo-accent-text)" }}
          >
            {t("aiWorkbench:filter.manageTags")}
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
              title={t("aiWorkbench:filter.includeTitle", { tag })}
              className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--motehalo-accent-soft)",
                color: "var(--motehalo-accent-text)",
                border: "1px solid var(--motehalo-accent)",
              }}
            >
              <Check size={11} className="shrink-0" />
              <span>{t("aiWorkbench:filter.includeLabel", { tag })}</span>
              <X size={11} className="ml-0.5 shrink-0 opacity-75" />
            </button>
          ))}

          {excludeTags.map((tag) => (
            <button
              key={`exc-${tag}`}
              type="button"
              data-testid={`filter-active-exclude-${tag}`}
              onClick={() => onToggleExcludeTag?.(tag)}
              title={t("aiWorkbench:filter.excludeTitle", { tag })}
              className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--motehalo-danger-soft)",
                color: "var(--motehalo-danger)",
                border: "1px solid var(--motehalo-danger)",
              }}
            >
              <Ban size={11} className="shrink-0" />
              <span>{t("aiWorkbench:filter.excludeLabel", { tag })}</span>
              <X size={11} className="ml-0.5 shrink-0 opacity-75" />
            </button>
          ))}

          <button
            ref={addButtonRef}
            type="button"
            data-testid="filter-tag-add-btn"
            aria-expanded={pickerOpen}
            aria-haspopup="dialog"
            aria-label={t("aiWorkbench:filter.addTagAria")}
            title={t("aiWorkbench:filter.addTagAria")}
            onClick={() => setPickerOpen((prev) => !prev)}
            className={`motehalo-focus-ring inline-flex h-7 items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:border-[var(--motehalo-accent)] hover:text-[var(--motehalo-accent-text)] ${
              hasAnyTagFilter ? "w-7" : "px-2.5"
            }`}
            style={{
              backgroundColor: pickerOpen ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: pickerOpen ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: pickerOpen ? "1px solid var(--motehalo-accent)" : "1px dashed var(--motehalo-border)",
            }}
          >
            <Plus size={13} className="shrink-0" />
            {!hasAnyTagFilter && <span>{t("aiWorkbench:filter.addTagBtn")}</span>}
          </button>

          <MoteHaloAnchoredSurface
            open={pickerOpen}
            anchor={addButtonRef.current}
            onClose={() => setPickerOpen(false)}
            side="top"
            align="start"
            sideOffset={8}
            role="dialog"
            ariaLabel={t("aiWorkbench:filter.tagPickerAria")}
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
                  aria-label={t("aiWorkbench:filter.tagModeAria")}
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
                            color: "var(--motehalo-accent-text)",
                          }
                        : { color: "var(--motehalo-text-tertiary)" }
                    }
                  >
                    <Plus size={11} />
                    <span>{t("aiWorkbench:filter.tagInclude")}</span>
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
                    <span>{t("aiWorkbench:filter.tagExclude")}</span>
                  </button>
                </div>
              ) : (
                <span className="text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  {t("aiWorkbench:filter.tagSelectIncludeTitle")}
                </span>
              )}

              <button
                type="button"
                data-testid="filter-tag-picker-close"
                aria-label={t("aiWorkbench:filter.tagPickerCloseAria")}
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
                    ? t("aiWorkbench:filter.tagExcludeHint")
                    : t("aiWorkbench:filter.tagIncludeHint")}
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
                    placeholder={t("aiWorkbench:filter.tagSearchPlaceholder")}
                    className="h-full min-w-0 flex-1 bg-transparent text-[11px] outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  />
                  {tagSearch && (
                    <button
                      type="button"
                      onClick={() => setTagSearch("")}
                      aria-label={t("aiWorkbench:filter.clearTagSearchAria")}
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
                      ? effectiveMode === "exclude"
                        ? t("aiWorkbench:filter.tagTipExcludeRemove", { tag })
                        : t("aiWorkbench:filter.tagTipExcludeToInclude", { tag })
                      : isInclude
                        ? effectiveMode === "include"
                          ? t("aiWorkbench:filter.tagTipIncludeRemove", { tag })
                          : t("aiWorkbench:filter.tagTipIncludeToExclude", { tag })
                        : effectiveMode === "exclude"
                          ? t("aiWorkbench:filter.tagTipClickExclude", { tag })
                          : t("aiWorkbench:filter.tagTipClickInclude", { tag });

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
                                  color: "var(--motehalo-accent-text)",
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
                        <span>{isExclude ? t("aiWorkbench:filter.excludeLabel", { tag }) : `#${tag}`}</span>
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
                    {t("aiWorkbench:filter.tagNotFound", { query: tagSearch })}
                  </span>
                )}
              </div>
            </div>
          </MoteHaloAnchoredSurface>
        </div>
      ) : (
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:filter.tagEmptyHint")}
        </span>
      )}
    </div>
  );
};
