import React from "react";
import { Check, Edit3, Plus, Trash2, X } from "lucide-react";
import { MoteHaloButton, MoteHaloIconButton, MoteHaloInput } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountGroup, AccountTag } from "@motehalo/ai-sdk";

export interface GroupsManagerTabProps {
  readonly activeLabel: string;
  readonly scopedGroups: readonly AccountGroup[];
  readonly groupCounts?: Readonly<Record<string, number>>;
  readonly newName: string;
  readonly editingId: string | null;
  readonly editingName: string;
  readonly editingError?: string | null;
  readonly pendingDeleteId: string | null;
  readonly saving: boolean;
  readonly onChangeNewName: (v: string) => void;
  readonly onChangeEditingName: (v: string) => void;
  readonly onCreateGroup: () => void;
  readonly onStartEdit: (id: string, name: string) => void;
  readonly onCancelEdit: () => void;
  readonly onRenameGroup: (id: string) => void;
  readonly onRequestDelete: (id: string | null) => void;
  readonly onConfirmDeleteGroup: (id: string) => void;
}

export const GroupsManagerTab: React.FC<GroupsManagerTabProps> = ({
  activeLabel,
  scopedGroups,
  groupCounts,
  newName,
  editingId,
  editingName,
  editingError,
  pendingDeleteId,
  saving,
  onChangeNewName,
  onChangeEditingName,
  onCreateGroup,
  onStartEdit,
  onCancelEdit,
  onRenameGroup,
  onRequestDelete,
  onConfirmDeleteGroup,
}) => {
  useAppLocale();
  return (
  <>
    <div className="flex shrink-0 items-center gap-2">
      <div className="flex-1">
        <MoteHaloInput
          data-testid="group-manager-create-input"
          className="h-8 text-xs"
          value={newName}
          onChange={(e) => onChangeNewName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.nativeEvent.isComposing) {
              e.preventDefault();
              onCreateGroup();
            }
          }}
          placeholder={t("aiWorkbench:groupTags.newGroupPlaceholder", { label: activeLabel })}
        />
      </div>
      <MoteHaloButton
        variant="primary"
        size="sm"
        data-testid="group-manager-create-btn"
        disabled={saving || !newName.trim()}
        icon={<Plus size={13} />}
        onClick={onCreateGroup}
      >
        {t("aiWorkbench:groupTags.createBtn")}
      </MoteHaloButton>
    </div>

    {scopedGroups.length === 0 ? (
      <div
        className="flex flex-1 items-center justify-center rounded-[10px] px-5 py-6 text-center text-xs leading-5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px dashed var(--motehalo-border)",
          color: "var(--motehalo-text-tertiary)",
        }}
      >
        {t("aiWorkbench:groupTags.emptyGroups")}
      </div>
    ) : (
      <div className="motehalo-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto pr-1 pb-3">
        {scopedGroups.map((g) => {
          const count = groupCounts ? (groupCounts[g.id] ?? 0) : undefined;
          const isConfirming = pendingDeleteId === g.id;
          const deleteConfirmText =
            count && count > 0
              ? t("aiWorkbench:groupTags.deleteGroupConfirmWithCount", { name: g.name, count })
              : t("aiWorkbench:groupTags.deleteGroupConfirmEmpty", { name: g.name });

          return (
            <div
              key={g.id}
              data-testid={`group-manager-row-${g.id}`}
              className="flex min-h-[46px] shrink-0 flex-col justify-center gap-1 rounded-[10px] px-3 py-1.5"
              style={{
                backgroundColor: isConfirming ? "var(--motehalo-danger-soft)" : "var(--motehalo-surface-subtle)",
                border: isConfirming
                  ? "1px solid color-mix(in srgb, var(--motehalo-danger) 28%, transparent)"
                  : editingId === g.id && editingError
                    ? "1px solid var(--motehalo-danger)"
                    : "1px solid var(--motehalo-border)",
              }}
            >
              {editingId === g.id ? (
                <>
                  <div className="flex items-center gap-1.5">
                    <MoteHaloInput
                      autoFocus
                      className="h-8 text-xs"
                      data-testid={`group-manager-rename-input-${g.id}`}
                      value={editingName}
                      onFocus={(e) => e.currentTarget.select()}
                      onChange={(e) => onChangeEditingName(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                          e.preventDefault();
                          onRenameGroup(g.id);
                        }
                      }}
                    />
                    <MoteHaloIconButton
                      size="sm"
                      disabled={saving || !editingName.trim()}
                      title={t("aiWorkbench:groupTags.confirmRename")}
                      aria-label={t("aiWorkbench:groupTags.confirmRename")}
                      data-testid={`group-manager-rename-confirm-${g.id}`}
                      onClick={() => onRenameGroup(g.id)}
                    >
                      <Check size={13} />
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      disabled={saving}
                      title={t("aiWorkbench:groupTags.cancelRename")}
                      aria-label={t("aiWorkbench:groupTags.cancelRename")}
                      data-testid={`group-manager-rename-cancel-${g.id}`}
                      onClick={onCancelEdit}
                    >
                      <X size={13} />
                    </MoteHaloIconButton>
                  </div>
                  {editingError && (
                    <span
                      data-testid={`group-manager-rename-error-${g.id}`}
                      className="text-[10.5px] leading-4"
                      style={{ color: "var(--motehalo-danger)" }}
                    >
                      {editingError}
                    </span>
                  )}
                </>
              ) : isConfirming ? (
                <div
                  className="flex items-center justify-between gap-2"
                  data-testid={`group-manager-delete-confirm-${g.id}`}
                >
                  <span
                    className="min-w-0 flex-1 truncate text-[11px] font-medium"
                    title={deleteConfirmText}
                    style={{ color: "var(--motehalo-danger)" }}
                  >
                    {deleteConfirmText}
                  </span>
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      disabled={saving}
                      data-testid={`group-manager-delete-yes-${g.id}`}
                      onClick={() => onConfirmDeleteGroup(g.id)}
                      className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-2.5 text-[11px] font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
                      style={{
                        backgroundColor: "var(--motehalo-danger)",
                        color: "#FFFFFF",
                      }}
                    >
                      {t("aiWorkbench:meta.groupDeleteConfirmBtn")}
                    </button>
                    <button
                      type="button"
                      disabled={saving}
                      onClick={() => onRequestDelete(null)}
                      className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-2 text-[11px] font-medium transition-colors hover:bg-[var(--motehalo-surface)] disabled:opacity-50"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      {t("aiWorkbench:groupTags.cancel")}
                    </button>
                  </div>
                </div>
              ) : (
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                      {g.name}
                    </span>
                    {count !== undefined && (
                      <span
                        data-testid={`group-manager-count-${g.id}`}
                        className="shrink-0 rounded-full px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums"
                        style={{
                          backgroundColor: "var(--motehalo-surface)",
                          color: count > 0 ? "var(--motehalo-text-secondary)" : "var(--motehalo-text-tertiary)",
                          border: "1px solid var(--motehalo-border)",
                        }}
                      >
                        {count > 0 ? t("aiWorkbench:groupTags.groupCount", { count }) : t("aiWorkbench:groupTags.groupUnused")}
                      </span>
                    )}
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <MoteHaloIconButton
                      size="sm"
                      title={t("aiWorkbench:groupTags.rename")}
                      aria-label={t("aiWorkbench:groupTags.rename")}
                      data-testid={`group-manager-edit-${g.id}`}
                      onClick={() => onStartEdit(g.id, g.name)}
                    >
                      <Edit3 size={12} />
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      variant="danger"
                      title={t("aiWorkbench:groupTags.deleteGroup")}
                      aria-label={t("aiWorkbench:groupTags.deleteGroup")}
                      data-testid={`group-manager-delete-${g.id}`}
                      onClick={() => onRequestDelete(g.id)}
                    >
                      <Trash2 size={12} />
                    </MoteHaloIconButton>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    )}
  </>
  );
};

export interface TagsManagerTabProps {
  readonly activeLabel: string;
  readonly scopedTags: readonly AccountTag[];
  readonly tagCounts: Readonly<Record<string, number>>;
  readonly newName: string;
  readonly editingId: string | null;
  readonly editingName: string;
  readonly pendingDeleteId: string | null;
  readonly saving: boolean;
  readonly onChangeNewName: (v: string) => void;
  readonly onChangeEditingName: (v: string) => void;
  readonly onCreateTag: () => void;
  readonly onStartEdit: (id: string, name: string) => void;
  readonly onCancelEdit: () => void;
  readonly onRenameTag: (id: string) => void;
  readonly onRequestDelete: (id: string | null) => void;
  readonly onConfirmDeleteTag: (id: string) => void;
}

export const TagsManagerTab: React.FC<TagsManagerTabProps> = ({
  activeLabel,
  scopedTags,
  tagCounts,
  newName,
  editingId,
  editingName,
  pendingDeleteId,
  saving,
  onChangeNewName,
  onChangeEditingName,
  onCreateTag,
  onStartEdit,
  onCancelEdit,
  onRenameTag,
  onRequestDelete,
  onConfirmDeleteTag,
}) => {
  useAppLocale();
  return (
  <>
    <div className="flex shrink-0 items-center gap-2">
      <div className="flex-1">
        <MoteHaloInput
          data-testid="tag-manager-create-input"
          className="h-8 text-xs"
          value={newName}
          onChange={(e) => onChangeNewName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.nativeEvent.isComposing) {
              e.preventDefault();
              onCreateTag();
            }
          }}
          placeholder={t("aiWorkbench:groupTags.newTagPlaceholder", { label: activeLabel })}
        />
      </div>
      <MoteHaloButton
        variant="primary"
        size="sm"
        data-testid="tag-manager-create-btn"
        disabled={saving || !newName.trim().replace(/^#+/, "").trim()}
        icon={<Plus size={13} />}
        onClick={onCreateTag}
      >
        {t("aiWorkbench:groupTags.createBtn")}
      </MoteHaloButton>
    </div>

    {scopedTags.length === 0 ? (
      <div
        className="flex flex-1 items-center justify-center rounded-[10px] px-5 py-6 text-center text-xs leading-5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px dashed var(--motehalo-border)",
          color: "var(--motehalo-text-tertiary)",
        }}
      >
        {t("aiWorkbench:groupTags.emptyTags")}
      </div>
    ) : (
      <div className="motehalo-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto pr-1 pb-3">
        {scopedTags.map((tag) => {
          const count = tagCounts[tag.name] ?? 0;
          const isConfirming = pendingDeleteId === tag.id;
          return (
            <div
              key={tag.id}
              data-testid={`tag-manager-row-${tag.id}`}
              className="flex min-h-[46px] shrink-0 items-center justify-between gap-2 rounded-[10px] px-3 py-1.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
            >
              {editingId === tag.id ? (
                <div className="flex flex-1 items-center gap-1.5">
                  <MoteHaloInput
                    className="h-8 text-xs"
                    data-testid={`tag-manager-rename-input-${tag.id}`}
                    value={editingName}
                    onChange={(e) => onChangeEditingName(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                        e.preventDefault();
                        onRenameTag(tag.id);
                      } else if (e.key === "Escape") {
                        onCancelEdit();
                      }
                    }}
                  />
                  <MoteHaloIconButton
                    size="sm"
                    title={t("aiWorkbench:groupTags.confirmRename")}
                    aria-label={t("aiWorkbench:groupTags.confirmRename")}
                    data-testid={`tag-manager-rename-confirm-${tag.id}`}
                    onClick={() => onRenameTag(tag.id)}
                  >
                    <Check size={13} />
                  </MoteHaloIconButton>
                  <MoteHaloIconButton size="sm" title={t("aiWorkbench:groupTags.cancelRename")} aria-label={t("aiWorkbench:groupTags.cancelRename")} onClick={onCancelEdit}>
                    <X size={13} />
                  </MoteHaloIconButton>
                </div>
              ) : isConfirming ? (
                <div
                  className="flex flex-1 items-center justify-between gap-2"
                  data-testid={`tag-manager-delete-confirm-${tag.id}`}
                >
                  <span className="truncate text-[11px] font-medium" style={{ color: "var(--motehalo-danger)" }}>
                    {t("aiWorkbench:groupTags.deleteTagConfirm", { name: tag.name, count })}
                  </span>
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      disabled={saving}
                      data-testid={`tag-manager-delete-yes-${tag.id}`}
                      onClick={() => onConfirmDeleteTag(tag.id)}
                      className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-2.5 text-[11px] font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
                      style={{
                        backgroundColor: "var(--motehalo-danger)",
                        color: "#FFFFFF",
                      }}
                    >
                      {t("aiWorkbench:meta.groupDeleteConfirmBtn")}
                    </button>
                    <button
                      type="button"
                      disabled={saving}
                      onClick={() => onRequestDelete(null)}
                      className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-2 text-[11px] font-medium transition-colors hover:bg-[var(--motehalo-surface)] disabled:opacity-50"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      {t("aiWorkbench:groupTags.cancel")}
                    </button>
                  </div>
                </div>
              ) : (
                <>
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                      #{tag.name}
                    </span>
                    <span
                      data-testid={`tag-manager-count-${tag.id}`}
                      className="shrink-0 rounded-full px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums"
                      style={{
                        backgroundColor: "var(--motehalo-surface)",
                        color: count > 0 ? "var(--motehalo-text-secondary)" : "var(--motehalo-text-tertiary)",
                        border: "1px solid var(--motehalo-border)",
                      }}
                    >
                      {count > 0 ? t("aiWorkbench:groupTags.tagCount", { count }) : t("aiWorkbench:groupTags.tagUnused")}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <MoteHaloIconButton
                      size="sm"
                      title={t("aiWorkbench:groupTags.renameTag")}
                      aria-label={t("aiWorkbench:groupTags.renameTag")}
                      data-testid={`tag-manager-edit-${tag.id}`}
                      onClick={() => onStartEdit(tag.id, tag.name)}
                    >
                      <Edit3 size={12} />
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      variant="danger"
                      title={t("aiWorkbench:groupTags.deleteTag")}
                      aria-label={t("aiWorkbench:groupTags.deleteTag")}
                      data-testid={`tag-manager-delete-${tag.id}`}
                      onClick={() => onRequestDelete(tag.id)}
                    >
                      <Trash2 size={12} />
                    </MoteHaloIconButton>
                  </div>
                </>
              )}
            </div>
          );
        })}
      </div>
    )}
  </>
  );
};
