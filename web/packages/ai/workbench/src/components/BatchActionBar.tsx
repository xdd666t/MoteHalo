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
          <span className="font-mono tabular-nums">已选 {selectedCount} 项</span>
          {totalVisibleCount > 0 &&
            (selectedCount < totalVisibleCount ? (
              <button
                type="button"
                onClick={onSelectAllVisible}
                className="text-[11px] font-medium underline cursor-pointer"
              >
                全选当前 ({totalVisibleCount})
              </button>
            ) : (
              <button
                type="button"
                onClick={onClearSelection}
                className="text-[11px] font-medium underline cursor-pointer"
              >
                取消全选
              </button>
            ))}
          {onInvertSelection && totalVisibleCount > 1 && (
            <button
              type="button"
              onClick={onInvertSelection}
              className="text-[11px] font-medium underline cursor-pointer"
            >
              反选
            </button>
          )}
          <button
            type="button"
            onClick={onClearSelection}
            className="inline-flex items-center gap-0.5 text-[11px] font-medium cursor-pointer opacity-80 hover:opacity-100"
          >
            <X size={11} />
            取消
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
                      ? `仅选中当前筛选下的 ${invalidVisibleCount} 个失效/报错账号`
                      : "当前筛选下暂无失效/报错账号"
                  }
                  icon={
                    <AlertTriangle
                      size={12}
                      style={invalidVisibleCount > 0 ? { color: "var(--motehalo-danger)" } : undefined}
                    />
                  }
                  onClick={onSelectInvalidVisible}
                >
                  选中失效{invalidVisibleCount > 0 ? ` (${invalidVisibleCount})` : ""}
                </MoteHaloButton>
              )}
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<RefreshCw size={12} />} onClick={onBatchRefresh}>
                批量刷新
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<Tag size={12} />} onClick={() => setTagPanelOpen((v) => !v)}>
                批量标签
              </MoteHaloButton>
              {platformGroups.length > 0 && (
                <label className="inline-flex items-center gap-1">
                  <FolderKanban size={12} style={{ color: "var(--motehalo-text-secondary)" }} />
                  <select
                    aria-label="批量分配分组"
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
                    <option value="__noop__">移入分组...</option>
                    {platformGroups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                    <option value="__clear__">移出分组</option>
                  </select>
                </label>
              )}
              <MoteHaloButton size="sm" variant="secondary" disabled={busy} icon={<Download size={12} />} onClick={onBatchExport}>
                导出勾选
              </MoteHaloButton>
              <MoteHaloButton size="sm" variant="danger" disabled={busy} icon={<Trash2 size={12} />} onClick={onBatchDelete}>
                移入回收站
              </MoteHaloButton>
            </>
          ) : (
            <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              请切换到单个平台标签以执行批量刷新、标签、分组或回收操作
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
              aria-label="批量标签模式"
              value={tagMode}
              onChange={(e) => setTagMode(e.target.value as "add" | "remove" | "replace")}
              className="h-7 rounded-[7px] px-2 text-[11px] outline-none"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              <option value="add">追加标签</option>
              <option value="remove">移除标签</option>
              <option value="replace">替换全部标签</option>
            </select>
            <div className="flex items-center gap-1.5">
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="batch-tag-apply"
                disabled={busy || (selectedTags.length === 0 && tagMode !== "replace")}
                onClick={submitTags}
              >
                {tagMode === "replace" && selectedTags.length === 0 ? "清空全部标签" : "应用"}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="ghost"
                onClick={() => {
                  setSelectedTags([]);
                  setTagPanelOpen(false);
                }}
              >
                取消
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
            emptyHint={tagMode === "remove" ? "当前平台暂无可移除标签" : "暂无标签，可直接在下方新建"}
            placeholder="输入新标签名，回车新增并选中"
            testIdPrefix="batch-tag-selector"
          />
        </div>
      )}
    </div>
  );
};
