import React, { useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckSquare,
  Download,
  FolderKanban,
  RefreshCw,
  Tag,
  Trash2,
  X,
} from "lucide-react";
import type { AccountGroup } from "@motehalo/ai-sdk";
import { MoteHaloButton, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { TagSelector } from "./TagSelector";

export interface BatchActionBarProps {
  readonly selectedCount: number;
  readonly totalVisibleCount: number;
  readonly invalidVisibleCount?: number;
  readonly singlePlatform: string | null;
  readonly groups: readonly AccountGroup[];
  readonly availableTags?: readonly string[];
  readonly busy: boolean;
  readonly onSelectAllVisible: () => void;
  readonly onSelectInvalidVisible?: () => void;
  readonly onInvertSelection?: () => void;
  readonly onClearSelection: () => void;
  readonly onBatchRefresh: () => void;
  readonly onBatchUpdateTags: (mode: "add" | "replace" | "remove", tags: string[]) => void;
  readonly onCreateTag?: (name: string) => Promise<string | null>;
  readonly onOpenTagManager?: () => void;
  readonly onBatchAssignGroup: (groupId: string) => void;
  readonly onBatchExport: () => void;
  readonly onBatchDelete: () => void;
}

export const BatchActionBar: React.FC<BatchActionBarProps> = ({
  selectedCount,
  totalVisibleCount,
  invalidVisibleCount = 0,
  singlePlatform,
  groups,
  availableTags = [],
  busy,
  onSelectAllVisible,
  onSelectInvalidVisible,
  onInvertSelection,
  onClearSelection,
  onBatchRefresh,
  onBatchUpdateTags,
  onCreateTag,
  onOpenTagManager,
  onBatchAssignGroup,
  onBatchExport,
  onBatchDelete,
}) => {
  useAppLocale();
  const [tagPanelOpen, setTagPanelOpen] = useState(false);
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [tagMode, setTagMode] = useState<"add" | "remove" | "replace">("add");
  const [groupSelectKey, setGroupSelectKey] = useState(0);

  useEffect(() => {
    if (selectedCount === 0) {
      setTagPanelOpen(false);
      setSelectedTags([]);
    }
  }, [selectedCount]);

  useEffect(() => {
    if (selectedCount === 0 || typeof window === "undefined") return;
    const isEditable = (el: EventTarget | null): boolean => {
      if (!(el instanceof HTMLElement)) return false;
      return (
        el.tagName === "INPUT" ||
        el.tagName === "TEXTAREA" ||
        el.tagName === "SELECT" ||
        el.isContentEditable
      );
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || e.keyCode === 229) return;
      // 同时检查事件源与当前焦点：空搜索框在 React 合成事件内先行 blur 后，document.activeElement 已回退到 body
      if (isEditable(e.target) || isEditable(document.activeElement)) {
        return;
      }
      e.preventDefault();
      if (tagPanelOpen) {
        setSelectedTags([]);
        setTagPanelOpen(false);
        return;
      }
      onClearSelection();
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [selectedCount, tagPanelOpen, onClearSelection]);

  if (selectedCount === 0) return null;

  const platformGroups = singlePlatform ? groups.filter((g) => g.platform === singlePlatform) : [];

  const submitTags = () => {
    if (selectedTags.length === 0 && tagMode !== "replace") return;
    onBatchUpdateTags(tagMode, selectedTags);
    setSelectedTags([]);
    setTagPanelOpen(false);
  };

  return (
    <div
      data-testid="aihub-batch-bar"
      className="flex shrink-0 flex-col gap-1.5 rounded-[12px] px-3 py-1.5"
      style={{
        backgroundColor: "var(--motehalo-accent-soft)",
        border: "1px solid var(--motehalo-accent)",
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs font-semibold" style={{ color: "var(--motehalo-accent-text)" }}>
          <CheckSquare size={14} />
          <span className="font-mono tabular-nums">{t("aiWorkbench:batch.selectedCount", { count: selectedCount })}</span>
          {totalVisibleCount > 0 &&
            (selectedCount < totalVisibleCount ? (
              <button
                type="button"
                onClick={onSelectAllVisible}
                className="text-[11px] font-medium underline cursor-pointer"
              >
                {t("aiWorkbench:batch.selectAllVisible", { count: totalVisibleCount })}
              </button>
            ) : (
              <button
                type="button"
                onClick={onClearSelection}
                className="text-[11px] font-medium underline cursor-pointer"
              >
                {t("aiWorkbench:batch.unselectAll")}
              </button>
            ))}
          {onInvertSelection && totalVisibleCount > 1 && (
            <button
              type="button"
              onClick={onInvertSelection}
              className="text-[11px] font-medium underline cursor-pointer"
            >
              {t("aiWorkbench:batch.invertSelection")}
            </button>
          )}
          <button
            type="button"
            onClick={onClearSelection}
            className="inline-flex items-center gap-0.5 text-[11px] font-medium cursor-pointer opacity-80 hover:opacity-100"
          >
            <X size={11} />
            {t("aiWorkbench:batch.cancel")}
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {singlePlatform ? (
            <>
              {onSelectInvalidVisible && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  className="h-7 px-2 text-[11px]"
                  disabled={busy || invalidVisibleCount === 0}
                  data-testid="batch-select-invalid"
                  title={
                    invalidVisibleCount > 0
                      ? t("aiWorkbench:batch.selectInvalidTitleActive", { count: invalidVisibleCount })
                      : t("aiWorkbench:batch.selectInvalidTitleEmpty")
                  }
                  icon={
                    <AlertTriangle
                      size={12}
                      style={invalidVisibleCount > 0 ? { color: "var(--motehalo-danger)" } : undefined}
                    />
                  }
                  onClick={onSelectInvalidVisible}
                >
                  {t("aiWorkbench:batch.selectInvalidBtn")}{invalidVisibleCount > 0 ? ` (${invalidVisibleCount})` : ""}
                </MoteHaloButton>
              )}
              <MoteHaloButton size="sm" variant="secondary" className="h-7 px-2 text-[11px]" disabled={busy} icon={<RefreshCw size={12} />} onClick={onBatchRefresh}>
                {t("aiWorkbench:batch.batchRefresh")}
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="secondary" className="h-7 px-2 text-[11px]" disabled={busy} icon={<Tag size={12} />} onClick={() => setTagPanelOpen((v) => !v)}>
                {t("aiWorkbench:batch.batchTag")}
              </MoteHaloButton>
              {platformGroups.length > 0 && (
                <div className="inline-flex items-center gap-1">
                  <FolderKanban size={12} className="shrink-0" style={{ color: "var(--motehalo-text-secondary)" }} />
                  <MoteHaloSelect
                    key={groupSelectKey}
                    compact
                    aria-label={t("aiWorkbench:batch.assignGroupAria")}
                    data-testid="batch-assign-group-select"
                    placeholder={t("aiWorkbench:batch.moveIntoGroup")}
                    disabled={busy}
                    className="h-7 w-auto min-w-[116px] max-w-[180px] rounded-[8px] px-2 text-[11px]"
                    style={{ backgroundColor: "var(--motehalo-surface)" }}
                    onValueChange={(val) => {
                      if (!val) return;
                      onBatchAssignGroup(val === "__clear__" ? "" : val);
                      setGroupSelectKey((k) => k + 1);
                    }}
                    options={[
                      ...platformGroups.map((g) => ({
                        value: g.id,
                        label: (
                          <span className="block max-w-[160px] truncate" title={g.name}>
                            {g.name}
                          </span>
                        ),
                      })),
                      {
                        value: "__clear__",
                        label: t("aiWorkbench:batch.removeFromGroup"),
                      },
                    ]}
                  />
                </div>
              )}
              <MoteHaloButton size="sm" variant="secondary" className="h-7 px-2 text-[11px]" disabled={busy} icon={<Download size={12} />} onClick={onBatchExport}>
                {t("aiWorkbench:batch.exportSelected")}
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="danger" className="h-7 px-2 text-[11px]" disabled={busy} icon={<Trash2 size={12} />} onClick={onBatchDelete}>
                {t("aiWorkbench:batch.moveToRecycle")}
              </MoteHaloButton>
            </>
          ) : (
            <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:batch.singlePlatformHint")}
            </span>
          )}
        </div>
      </div>

      {tagPanelOpen && singlePlatform && (
        <div
          data-testid="batch-tag-panel"
          className="flex flex-col gap-2 rounded-[9px] px-2.5 py-2"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <MoteHaloSelect
              compact
              aria-label={t("aiWorkbench:batch.tagModeAria")}
              value={tagMode}
              onValueChange={(v) => setTagMode(v as "add" | "remove" | "replace")}
              className="h-7 w-[136px] rounded-[7px] px-2 text-[11px]"
              options={[
                { value: "add", label: t("aiWorkbench:batch.tagModeAdd") },
                { value: "remove", label: t("aiWorkbench:batch.tagModeRemove") },
                { value: "replace", label: t("aiWorkbench:batch.tagModeReplace") },
              ]}
            />
            <div className="flex items-center gap-1.5">
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="batch-tag-apply"
                disabled={busy || (selectedTags.length === 0 && tagMode !== "replace")}
                onClick={submitTags}
              >
                {tagMode === "replace" && selectedTags.length === 0 ? t("aiWorkbench:batch.clearAllTags") : t("aiWorkbench:batch.apply")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="ghost"
                onClick={() => {
                  setSelectedTags([]);
                  setTagPanelOpen(false);
                }}
              >
                {t("aiWorkbench:batch.cancel")}
              </MoteHaloButton>
            </div>
          </div>
          <TagSelector
            compact
            availableTags={availableTags}
            selectedTags={selectedTags}
            onChangeSelected={setSelectedTags}
            onCreateTag={onCreateTag}
            onOpenTagManager={onOpenTagManager}
            allowCreate={tagMode !== "remove"}
            disabled={busy}
            emptyHint={tagMode === "remove" ? t("aiWorkbench:batch.emptyRemoveTags") : t("aiWorkbench:batch.emptyAddTags")}
            placeholder={t("aiWorkbench:batch.newTagPlaceholder")}
            testIdPrefix="batch-tag-selector"
          />
        </div>
      )}
    </div>
  );
};
