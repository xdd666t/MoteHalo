import React, { useState } from "react";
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
import { MoteHaloButton } from "@motehalo/core-design-system";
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
      className="flex shrink-0 flex-col gap-2 rounded-[12px] px-3.5 py-2.5"
      style={{
        backgroundColor: "var(--motehalo-accent-soft)",
        border: "1px solid var(--motehalo-accent)",
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-semibold" style={{ color: "var(--motehalo-accent)" }}>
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
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<RefreshCw size={12} />} onClick={onBatchRefresh}>
                {t("aiWorkbench:batch.batchRefresh")}
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<Tag size={12} />} onClick={() => setTagPanelOpen((v) => !v)}>
                {t("aiWorkbench:batch.batchTag")}
              </MoteHaloButton>
              {platformGroups.length > 0 && (
                <label className="inline-flex items-center gap-1">
                  <FolderKanban size={12} style={{ color: "var(--motehalo-text-secondary)" }} />
                  <select
                    aria-label={t("aiWorkbench:batch.assignGroupAria")}
                    defaultValue="__noop__"
                    disabled={busy}
                    onChange={(e) => {
                      const val = e.target.value;
                      if (val === "__noop__") return;
                      onBatchAssignGroup(val === "__clear__" ? "" : val);
                      e.target.value = "__noop__";
                    }}
                    className="h-7 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer outline-none"
                    style={{
                      backgroundColor: "var(--motehalo-surface)",
                      color: "var(--motehalo-text-primary)",
                      border: "1px solid var(--motehalo-border)",
                    }}
                  >
                    <option value="__noop__">{t("aiWorkbench:batch.moveIntoGroup")}</option>
                    {platformGroups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                    <option value="__clear__">{t("aiWorkbench:batch.removeFromGroup")}</option>
                  </select>
                </label>
              )}
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<Download size={12} />} onClick={onBatchExport}>
                {t("aiWorkbench:batch.exportSelected")}
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="danger" disabled={busy} icon={<Trash2 size={12} />} onClick={onBatchDelete}>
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
            <select
              aria-label={t("aiWorkbench:batch.tagModeAria")}
              value={tagMode}
              onChange={(e) => setTagMode(e.target.value as "add" | "remove" | "replace")}
              className="h-7 rounded-[7px] px-2 text-[11px] outline-none"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              <option value="add">{t("aiWorkbench:batch.tagModeAdd")}</option>
              <option value="remove">{t("aiWorkbench:batch.tagModeRemove")}</option>
              <option value="replace">{t("aiWorkbench:batch.tagModeReplace")}</option>
            </select>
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
