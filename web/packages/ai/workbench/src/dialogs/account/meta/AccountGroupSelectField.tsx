import React, { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, Edit3, FolderKanban, Plus, Trash2, X } from "lucide-react";
import {
  MoteHaloButton,
  MoteHaloIconButton,
  MoteHaloInput,
  MoteHaloPopover,
  useMoteHaloEscapeLayer,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountGroup } from "@motehalo/ai-sdk";

export interface AccountGroupSelectFieldProps {
  readonly platform: string;
  readonly groupId: string;
  readonly scopedGroups: readonly AccountGroup[];
  readonly groupCounts?: Readonly<Record<string, number>>;
  readonly disabled: boolean;
  readonly onChangeGroupId: (id: string) => void;
  readonly onCreateGroup?: (platform: string, name: string) => Promise<string | null>;
  readonly onRenameGroup?: (platform: string, id: string, name: string) => Promise<boolean>;
  readonly onDeleteGroup?: (platform: string, id: string) => Promise<boolean>;
  readonly onOpenGroupManager?: () => void;
}

const triggerBaseStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface-subtle)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

const GroupRowView: React.FC<{
  readonly group: AccountGroup;
  readonly selected: boolean;
  readonly count?: number;
  readonly disabled: boolean;
  readonly canRename: boolean;
  readonly canDelete: boolean;
  readonly onSelect: () => void;
  readonly onStartEdit: () => void;
  readonly onRequestDelete: () => void;
}> = ({
  group,
  selected,
  count,
  disabled,
  canRename,
  canDelete,
  onSelect,
  onStartEdit,
  onRequestDelete,
}) => (
  <div
    data-testid={`meta-group-row-${group.id}`}
    data-group-selected={selected ? "true" : undefined}
    className="group/row flex h-8 w-full shrink-0 items-center justify-between gap-1 rounded-[8px] pl-2 pr-1 transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
    style={{
      backgroundColor: selected ? "var(--motehalo-accent-soft)" : undefined,
      color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)",
    }}
  >
    <button
      type="button"
      disabled={disabled}
      data-testid={`meta-group-option-${group.id}`}
      onClick={onSelect}
      className="motehalo-focus-ring flex h-full min-w-0 flex-1 items-center gap-2 rounded-[6px] text-left cursor-pointer disabled:cursor-not-allowed disabled:opacity-50"
    >
      <span className="flex w-3.5 shrink-0 items-center justify-center">
        {selected && <Check size={12} />}
      </span>
      <span className="min-w-0 flex-1 truncate text-xs font-medium" title={group.name}>
        {group.name}
      </span>
      {count !== undefined && (
        <span
          data-testid={`meta-group-count-${group.id}`}
          className="shrink-0 rounded-full px-1.5 py-px font-mono text-[10px] font-medium tabular-nums"
          style={{
            backgroundColor: selected ? "var(--motehalo-surface)" : "var(--motehalo-surface-subtle)",
            color: count > 0 ? "var(--motehalo-text-secondary)" : "var(--motehalo-text-tertiary)",
          }}
        >
          {count}
        </span>
      )}
    </button>
    {(canRename || canDelete) && (
      <div className="flex shrink-0 items-center gap-0.5">
        {canRename && (
          <button
            type="button"
            disabled={disabled}
            data-testid={`meta-group-edit-${group.id}`}
            title={t("aiWorkbench:meta.groupRenameAria", { name: group.name })}
            aria-label={t("aiWorkbench:meta.groupRenameAria", { name: group.name })}
            onClick={(e) => {
              e.stopPropagation();
              onStartEdit();
            }}
            className="motehalo-focus-ring inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[6px] opacity-70 transition-all hover:bg-[var(--motehalo-accent-soft)] hover:text-[var(--motehalo-accent-text)] hover:opacity-100 focus-visible:opacity-100 group-hover/row:opacity-100 group-focus-within/row:opacity-100 disabled:pointer-events-none disabled:opacity-30"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <Edit3 size={12} />
          </button>
        )}
        {canDelete && (
          <button
            type="button"
            disabled={disabled}
            data-testid={`meta-group-delete-${group.id}`}
            title={t("aiWorkbench:meta.groupDeleteAria", { name: group.name })}
            aria-label={t("aiWorkbench:meta.groupDeleteAria", { name: group.name })}
            onClick={(e) => {
              e.stopPropagation();
              onRequestDelete();
            }}
            className="motehalo-focus-ring inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[6px] opacity-70 transition-all hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)] hover:opacity-100 focus-visible:opacity-100 group-hover/row:opacity-100 group-focus-within/row:opacity-100 disabled:pointer-events-none disabled:opacity-30"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <Trash2 size={12} />
          </button>
        )}
      </div>
    )}
  </div>
);

const GroupRowEdit: React.FC<{
  readonly group: AccountGroup;
  readonly draftName: string;
  readonly error: string | null;
  readonly busy: boolean;
  readonly onChangeDraft: (next: string) => void;
  readonly onSubmit: () => void;
  readonly onCancel: () => void;
}> = ({ group, draftName, error, busy, onChangeDraft, onSubmit, onCancel }) => {
  const rowRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
    if (typeof rowRef.current?.scrollIntoView === "function") {
      rowRef.current.scrollIntoView({ block: "nearest" });
    }
  }, []);

  useEffect(() => {
    if (error && typeof rowRef.current?.scrollIntoView === "function") {
      rowRef.current.scrollIntoView({ block: "nearest" });
    }
  }, [error]);

  return (
    <div
      ref={rowRef}
      data-testid={`meta-group-edit-row-${group.id}`}
      className="flex shrink-0 flex-col gap-1 rounded-[8px] px-2 py-1"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: error ? "1px solid var(--motehalo-danger)" : "1px solid var(--motehalo-accent)",
      }}
    >
      <div className="flex h-6 items-center gap-1">
        <input
          ref={inputRef}
          type="text"
          value={draftName}
          disabled={busy}
          aria-label={t("aiWorkbench:meta.groupRenameAria", { name: group.name })}
          data-testid={`meta-group-rename-input-${group.id}`}
          onChange={(e) => onChangeDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.nativeEvent.isComposing) {
              e.preventDefault();
              e.stopPropagation();
              onSubmit();
            }
          }}
          className="h-6 min-w-0 flex-1 bg-transparent px-0.5 text-xs font-medium outline-none"
          style={{ color: "var(--motehalo-text-primary)" }}
        />
        <MoteHaloIconButton
          size="sm"
          disabled={busy || !draftName.trim()}
          data-testid={`meta-group-rename-confirm-${group.id}`}
          title={t("aiWorkbench:meta.groupRenameConfirmAria")}
          aria-label={t("aiWorkbench:meta.groupRenameConfirmAria")}
          style={{ color: !draftName.trim() ? "var(--motehalo-text-tertiary)" : "var(--motehalo-accent-text)" }}
          onClick={onSubmit}
        >
          <Check size={12} />
        </MoteHaloIconButton>
        <MoteHaloIconButton
          size="sm"
          disabled={busy}
          data-testid={`meta-group-rename-cancel-${group.id}`}
          title={t("aiWorkbench:meta.groupRenameCancelAria")}
          aria-label={t("aiWorkbench:meta.groupRenameCancelAria")}
          onClick={onCancel}
        >
          <X size={12} />
        </MoteHaloIconButton>
      </div>
      {error && (
        <div
          data-testid={`meta-group-rename-error-${group.id}`}
          className="px-0.5 pb-0.5 text-[10.5px] font-medium leading-4"
          style={{ color: "var(--motehalo-danger)" }}
        >
          {error}
        </div>
      )}
    </div>
  );
};

const GroupRowDeleteConfirm: React.FC<{
  readonly group: AccountGroup;
  readonly count?: number;
  readonly busy: boolean;
  readonly onConfirm: () => void;
  readonly onCancel: () => void;
}> = ({ group, count, busy, onConfirm, onCancel }) => {
  const confirmRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (typeof confirmRef.current?.scrollIntoView === "function") {
      confirmRef.current.scrollIntoView({ block: "nearest" });
    }
  }, []);

  const message =
    count && count > 0
      ? t("aiWorkbench:meta.groupDeleteConfirmWithCount", { name: group.name, count })
      : t("aiWorkbench:meta.groupDeleteConfirmEmpty", { name: group.name });

  return (
    <div
      ref={confirmRef}
      data-testid={`meta-group-delete-confirm-${group.id}`}
      className="flex min-h-8 shrink-0 items-center justify-between gap-2 rounded-[8px] px-2 py-1"
      style={{
        backgroundColor: "var(--motehalo-danger-soft)",
        border: "1px solid color-mix(in srgb, var(--motehalo-danger) 28%, transparent)",
      }}
    >
      <span
        className="min-w-0 flex-1 truncate text-[11px] font-medium"
        title={message}
        style={{ color: "var(--motehalo-danger)" }}
      >
        {message}
      </span>
      <div className="flex shrink-0 items-center gap-1">
        <button
          type="button"
          disabled={busy}
          data-testid={`meta-group-delete-yes-${group.id}`}
          onClick={onConfirm}
          className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-2 text-[11px] font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
          style={{
            backgroundColor: "var(--motehalo-danger)",
            color: "#FFFFFF",
          }}
        >
          {t("aiWorkbench:meta.groupDeleteConfirmBtn")}
        </button>
        <button
          type="button"
          disabled={busy}
          data-testid={`meta-group-delete-cancel-${group.id}`}
          onClick={onCancel}
          className="motehalo-focus-ring inline-flex h-6 cursor-pointer items-center rounded-[6px] px-1.5 text-[11px] font-medium transition-colors hover:bg-[var(--motehalo-surface)] disabled:opacity-50"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {t("aiWorkbench:meta.groupCancelBtn")}
        </button>
      </div>
    </div>
  );
};

export const AccountGroupSelectField: React.FC<AccountGroupSelectFieldProps> = ({
  platform,
  groupId,
  scopedGroups,
  groupCounts,
  disabled,
  onChangeGroupId,
  onCreateGroup,
  onRenameGroup,
  onDeleteGroup,
  onOpenGroupManager,
}) => {
  useAppLocale();
  const [open, setOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState("");
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const [rowError, setRowError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const listRef = useRef<HTMLDivElement | null>(null);

  const clearRowState = () => {
    setEditingId(null);
    setEditingName("");
    setPendingDeleteId(null);
    setRowError(null);
  };

  // 子态（重命名 / 删除确认）优先响应 Esc，不连带关闭下拉框或父弹窗
  useMoteHaloEscapeLayer(open && Boolean(editingId || pendingDeleteId), () => {
    clearRowState();
  });

  useEffect(() => {
    if (!open) {
      clearRowState();
      setNewName("");
      return;
    }
    const raf = requestAnimationFrame(() => {
      const target = listRef.current?.querySelector<HTMLElement>('[data-group-selected="true"]');
      if (target && typeof target.scrollIntoView === "function") {
        target.scrollIntoView({ block: "nearest" });
      }
    });
    return () => cancelAnimationFrame(raf);
  }, [open]);

  const selectedGroup = groupId ? scopedGroups.find((g) => g.id === groupId) : undefined;
  const selectedCount = selectedGroup && groupCounts ? groupCounts[selectedGroup.id] : undefined;

  const handleCreate = async () => {
    const clean = newName.trim();
    if (!onCreateGroup || !clean || busy || disabled) return;
    const existing = scopedGroups.find((g) => g.name.trim().toLowerCase() === clean.toLowerCase());
    if (existing) {
      onChangeGroupId(existing.id);
      setNewName("");
      setOpen(false);
      return;
    }
    setBusy(true);
    try {
      const createdId = await onCreateGroup(platform, clean);
      if (createdId) {
        onChangeGroupId(createdId);
        setNewName("");
        setOpen(false);
      }
    } finally {
      setBusy(false);
    }
  };

  const handleRenameSubmit = async (group: AccountGroup) => {
    const clean = editingName.trim();
    if (!onRenameGroup || !clean || busy || disabled) return;
    if (clean === group.name) {
      clearRowState();
      return;
    }
    const lower = clean.toLowerCase();
    const hasDup = scopedGroups.some((g) => g.id !== group.id && g.name.trim().toLowerCase() === lower);
    if (hasDup) {
      setRowError(t("aiWorkbench:meta.groupRenameDuplicate", { name: clean }));
      return;
    }
    setBusy(true);
    setRowError(null);
    try {
      const ok = await onRenameGroup(platform, group.id, clean);
      if (ok) clearRowState();
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteConfirm = async (id: string) => {
    if (!onDeleteGroup || busy || disabled) return;
    setBusy(true);
    try {
      const ok = await onDeleteGroup(platform, id);
      if (ok) setPendingDeleteId(null);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div className="mb-1 flex items-center justify-between gap-2">
        <label htmlFor="meta-group-select" className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:meta.groupLabel")}
        </label>
        {onOpenGroupManager && (
          <button
            type="button"
            data-testid="meta-open-group-manager"
            disabled={disabled}
            onClick={() => {
              setOpen(false);
              onOpenGroupManager();
            }}
            className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline disabled:opacity-50"
            style={{ color: "var(--motehalo-accent-text)" }}
          >
            <FolderKanban size={11} />
            <span>{t("aiWorkbench:meta.manageGroups")}</span>
          </button>
        )}
      </div>

      <MoteHaloPopover
        open={open && !disabled}
        onOpenChange={setOpen}
        side="bottom"
        align="start"
        sideOffset={5}
        collisionPadding={10}
        ariaLabel={t("aiWorkbench:meta.groupLabel")}
        testId="meta-group-popover"
        contentClassName="flex flex-col overflow-hidden rounded-[12px] p-0"
        contentStyle={{
          width: "var(--radix-popover-trigger-width)",
          minWidth: "280px",
          maxWidth: "min(440px, 92vw)",
          backgroundColor: "var(--motehalo-surface)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border)",
          boxShadow: "var(--motehalo-shadow-float)",
        }}
        trigger={
          <button
            id="meta-group-select"
            type="button"
            aria-label={t("aiWorkbench:meta.groupLabel")}
            aria-expanded={open}
            aria-haspopup="dialog"
            disabled={disabled}
            data-testid="meta-group-select"
            data-group-id={groupId}
            className="motehalo-focus-ring inline-flex h-8 w-full items-center justify-between gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium transition-colors cursor-pointer hover:border-[var(--motehalo-border-strong)] disabled:cursor-not-allowed disabled:opacity-50"
            style={triggerBaseStyle}
          >
            <span className="flex min-w-0 flex-1 items-center gap-1.5">
              <span className="min-w-0 truncate">
                {selectedGroup ? selectedGroup.name : t("aiWorkbench:meta.ungrouped")}
              </span>
              {selectedCount !== undefined && (
                <span
                  className="shrink-0 rounded-full px-1.5 py-px font-mono text-[10px] font-medium tabular-nums"
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    color: "var(--motehalo-text-tertiary)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  {selectedCount}
                </span>
              )}
            </span>
            <ChevronDown
              size={13}
              className={`shrink-0 transition-transform duration-150 ${open ? "rotate-180" : ""}`}
              style={{ color: "var(--motehalo-text-tertiary)" }}
            />
          </button>
        }
      >
        <div
          ref={listRef}
          className="motehalo-scroll-stable flex max-h-[min(274px,44vh)] scroll-py-2 flex-col gap-0.5 overflow-y-auto px-1 pt-1 pb-2.5"
        >
          <button
            type="button"
            disabled={busy}
            data-testid="meta-group-option-__ungrouped__"
            onClick={() => {
              onChangeGroupId("");
              setOpen(false);
            }}
            className="motehalo-focus-ring flex h-8 w-full shrink-0 cursor-pointer items-center gap-2 rounded-[8px] px-2 text-left text-xs font-medium transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-50"
            style={{
              backgroundColor: !selectedGroup ? "var(--motehalo-accent-soft)" : undefined,
              color: !selectedGroup ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            }}
          >
            <span className="flex w-3.5 shrink-0 items-center justify-center">
              {!selectedGroup && <Check size={12} />}
            </span>
            <span className="truncate">{t("aiWorkbench:meta.ungrouped")}</span>
          </button>

          <div className="my-0.5 h-px shrink-0" style={{ backgroundColor: "var(--motehalo-border)" }} />

          {scopedGroups.length === 0 ? (
            <div
              className="rounded-[8px] px-3 py-3 text-center text-[11px] leading-4"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-tertiary)",
                border: "1px dashed var(--motehalo-border)",
              }}
            >
              {t("aiWorkbench:meta.emptyGroupsInline")}
            </div>
          ) : (
            scopedGroups.map((g) => {
              const count = groupCounts ? (groupCounts[g.id] ?? 0) : undefined;
              if (editingId === g.id) {
                return (
                  <GroupRowEdit
                    key={g.id}
                    group={g}
                    draftName={editingName}
                    error={rowError}
                    busy={busy}
                    onChangeDraft={(v) => {
                      setEditingName(v);
                      if (rowError) setRowError(null);
                    }}
                    onSubmit={() => void handleRenameSubmit(g)}
                    onCancel={clearRowState}
                  />
                );
              }
              if (pendingDeleteId === g.id) {
                return (
                  <GroupRowDeleteConfirm
                    key={g.id}
                    group={g}
                    count={count}
                    busy={busy}
                    onConfirm={() => void handleDeleteConfirm(g.id)}
                    onCancel={clearRowState}
                  />
                );
              }
              return (
                <GroupRowView
                  key={g.id}
                  group={g}
                  selected={groupId === g.id}
                  count={count}
                  disabled={disabled || busy}
                  canRename={Boolean(onRenameGroup)}
                  canDelete={Boolean(onDeleteGroup)}
                  onSelect={() => {
                    onChangeGroupId(g.id);
                    setOpen(false);
                  }}
                  onStartEdit={() => {
                    setPendingDeleteId(null);
                    setRowError(null);
                    setEditingId(g.id);
                    setEditingName(g.name);
                  }}
                  onRequestDelete={() => {
                    setEditingId(null);
                    setRowError(null);
                    setPendingDeleteId(g.id);
                  }}
                />
              );
            })
          )}
        </div>

        {onCreateGroup && (
          <div
            className="flex items-center gap-1.5 px-2 py-2"
            style={{
              borderTop: "1px solid var(--motehalo-border)",
              backgroundColor: "var(--motehalo-app-bg)",
            }}
          >
            <div className="min-w-0 flex-1">
              <MoteHaloInput
                data-testid="meta-new-group-input"
                className="h-8 text-xs"
                value={newName}
                disabled={disabled || busy}
                placeholder={t("aiWorkbench:meta.newGroupPlaceholder")}
                onChange={(e) => setNewName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                    e.preventDefault();
                    e.stopPropagation();
                    void handleCreate();
                  }
                }}
              />
            </div>
            <MoteHaloButton
              size="sm"
              variant="secondary"
              data-testid="meta-create-group-btn"
              disabled={disabled || busy || !newName.trim()}
              icon={<Plus size={12} />}
              onClick={() => void handleCreate()}
            >
              {t("aiWorkbench:meta.createBtn")}
            </MoteHaloButton>
          </div>
        )}
      </MoteHaloPopover>
    </div>
  );
};
