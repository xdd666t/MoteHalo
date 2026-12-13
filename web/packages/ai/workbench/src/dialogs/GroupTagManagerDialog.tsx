import React, { useEffect, useMemo, useState } from "react";
import { Check, Edit3, FolderKanban, Plus, Tags, Trash2, X } from "lucide-react";
import type { AppEnvironment } from "@mote/app-desktop-ipc";
import {
  MoteButton,
  MoteDialogFrame,
  MoteIconButton,
  MoteInput,
  MoteSegmentedTabs,
} from "@mote/core-design-system";
import {
  AITraceKeys,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  type AccountGroup,
  type AccountTag,
} from "@mote/ai-sdk";

export type GroupTagManagerTab = "groups" | "tags";

export interface GroupTagManagerDialogProps {
  readonly open: boolean;
  readonly initialPlatform: string;
  readonly initialTab?: GroupTagManagerTab;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly groups: readonly AccountGroup[];
  readonly tags: readonly AccountTag[];
  readonly tagUsageCountsByPlatform: Readonly<Record<string, Readonly<Record<string, number>>>>;
  readonly onClose: () => void;
  readonly onUpsertGroup: (platform: string, name: string, id?: string) => Promise<boolean>;
  readonly onDeleteGroup: (platform: string, id: string) => Promise<void>;
  readonly onUpsertTag: (platform: string, name: string, id?: string) => Promise<string | null>;
  readonly onDeleteTag: (platform: string, id: string) => Promise<void>;
}

function normalizeTab(raw: string | undefined): GroupTagManagerTab {
  return raw === "tags" ? "tags" : "groups";
}

export const GroupTagManagerDialog: React.FC<GroupTagManagerDialogProps> = ({
  open,
  initialPlatform,
  initialTab,
  traceManager,
  groups,
  tags,
  tagUsageCountsByPlatform,
  onClose,
  onUpsertGroup,
  onDeleteGroup,
  onUpsertTag,
  onDeleteTag,
}) => {
  const plugins = getAllAIPlatformPlugins();

  const resolvePlatform = () => {
    const saved =
      traceManager?.get(AITraceKeys.aiGroupTagManagerPlatform)?.trim().toLowerCase() ?? "";
    if (initialPlatform && plugins.some((p) => p.id === initialPlatform)) {
      return initialPlatform;
    }
    if (saved && plugins.some((p) => p.id === saved)) return saved;
    return plugins[0]?.id || "";
  };

  const resolveTab = (): GroupTagManagerTab =>
    initialTab ?? normalizeTab(traceManager?.get(AITraceKeys.aiGroupTagManagerTab));

  const [tab, setTabState] = useState<GroupTagManagerTab>(resolveTab);
  const setTab = (next: GroupTagManagerTab) => {
    setTabState(next);
    traceManager?.set(AITraceKeys.aiGroupTagManagerTab, next);
    setNewName("");
    setEditingId(null);
    setEditingName("");
    setPendingDeleteId(null);
  };

  const [platform, setPlatformState] = useState<string>(resolvePlatform);
  const setPlatform = (next: string) => {
    setPlatformState(next);
    if (next) traceManager?.set(AITraceKeys.aiGroupTagManagerPlatform, next);
    setEditingId(null);
    setEditingName("");
    setPendingDeleteId(null);
  };

  const [newName, setNewName] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState("");
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setTabState(resolveTab());
    setPlatformState(resolvePlatform());
    setNewName("");
    setEditingId(null);
    setEditingName("");
    setPendingDeleteId(null);
  }, [open, initialPlatform, initialTab]);

  const scopedGroups = useMemo(
    () => groups.filter((g) => g.platform === platform),
    [groups, platform],
  );

  const scopedTags = useMemo(
    () =>
      tags
        .filter((t) => t.platform === platform)
        .slice()
        .sort((a, b) => a.order - b.order || a.createdAt - b.createdAt),
    [tags, platform],
  );

  const tagCounts = tagUsageCountsByPlatform[platform] ?? {};
  const activeLabel = getAIPlatformPlugin(platform)?.displayName ?? platform;

  const handleCreateGroup = async () => {
    const trimmed = newName.trim();
    if (!trimmed || !platform) return;
    setSaving(true);
    try {
      const ok = await onUpsertGroup(platform, trimmed);
      if (ok) setNewName("");
    } finally {
      setSaving(false);
    }
  };

  const handleRenameGroup = async (id: string) => {
    const trimmed = editingName.trim();
    if (!trimmed || !platform) return;
    setSaving(true);
    try {
      const ok = await onUpsertGroup(platform, trimmed, id);
      if (ok) {
        setEditingId(null);
        setEditingName("");
      }
    } finally {
      setSaving(false);
    }
  };

  const handleCreateTag = async () => {
    const trimmed = newName.trim().replace(/^#+/, "").trim();
    if (!trimmed || !platform) return;
    setSaving(true);
    try {
      const created = await onUpsertTag(platform, trimmed);
      if (created) setNewName("");
    } finally {
      setSaving(false);
    }
  };

  const handleRenameTag = async (id: string) => {
    const trimmed = editingName.trim().replace(/^#+/, "").trim();
    if (!trimmed || !platform) return;
    setSaving(true);
    try {
      const saved = await onUpsertTag(platform, trimmed, id);
      if (saved) {
        setEditingId(null);
        setEditingName("");
      }
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmDeleteTag = async (id: string) => {
    if (!platform) return;
    setSaving(true);
    try {
      await onDeleteTag(platform, id);
      setPendingDeleteId(null);
    } finally {
      setSaving(false);
    }
  };

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title="分组与标签"
      maxWidth="min(480px, 94vw)"
      fixedHeight="420px"
      scrollResetKey={tab}
      testId="group-tag-manager-dialog"
      headerExtra={
        <MoteSegmentedTabs<GroupTagManagerTab>
          variant="subtle"
          size="sm"
          value={tab}
          onChange={setTab}
          items={[
            {
              id: "groups",
              label: "账号分组",
              icon: <FolderKanban size={12} />,
              testId: "group-tag-tab-groups",
            },
            {
              id: "tags",
              label: "自定义标签",
              icon: <Tags size={12} />,
              testId: "group-tag-tab-tags",
            },
          ]}
        />
      }
    >
      <div
        className="flex min-h-full flex-col gap-3.5"
        data-testid={tab === "tags" ? "tag-manager-dialog" : "group-manager-dialog"}
      >
        <div className="flex flex-wrap gap-1.5">
          {plugins.map((p) => (
            <button
              key={p.id}
              type="button"
              data-testid={
                tab === "tags" ? `tag-manager-platform-${p.id}` : `group-manager-platform-${p.id}`
              }
              onClick={() => setPlatform(p.id)}
              className="h-7 rounded-[8px] px-2.5 text-xs font-semibold cursor-pointer transition-colors"
              style={{
                backgroundColor:
                  platform === p.id ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                color: platform === p.id ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                border:
                  platform === p.id
                    ? "1px solid var(--mote-accent)"
                    : "1px solid var(--mote-border)",
              }}
            >
              {p.displayName}
            </button>
          ))}
        </div>

        {tab === "groups" ? (
          <>
            <div className="flex items-center gap-2">
              <div className="flex-1">
                <MoteInput
                  data-testid="group-manager-create-input"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                      e.preventDefault();
                      void handleCreateGroup();
                    }
                  }}
                  placeholder={`新建 ${activeLabel} 分组名称`}
                />
              </div>
              <MoteButton
                variant="primary"
                size="sm"
                data-testid="group-manager-create-btn"
                disabled={saving || !newName.trim()}
                icon={<Plus size={13} />}
                onClick={() => void handleCreateGroup()}
              >
                新建
              </MoteButton>
            </div>

            {scopedGroups.length === 0 ? (
              <div
                className="flex flex-1 items-center justify-center rounded-[10px] px-5 py-6 text-center text-xs leading-5"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  border: "1px dashed var(--mote-border)",
                  color: "var(--mote-text-tertiary)",
                }}
              >
                该平台暂无分组，可在上方新建或导入备份自动同步（删除分组不会移除账号）。
              </div>
            ) : (
              <div className="flex flex-col gap-1.5">
                {scopedGroups.map((g) => (
                  <div
                    key={g.id}
                    data-testid={`group-manager-row-${g.id}`}
                    className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2"
                    style={{
                      backgroundColor: "var(--mote-surface-subtle)",
                      border: "1px solid var(--mote-border)",
                    }}
                  >
                    {editingId === g.id ? (
                      <div className="flex flex-1 items-center gap-1.5">
                        <MoteInput
                          data-testid={`group-manager-rename-input-${g.id}`}
                          value={editingName}
                          onChange={(e) => setEditingName(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                              e.preventDefault();
                              void handleRenameGroup(g.id);
                            } else if (e.key === "Escape") {
                              setEditingId(null);
                              setEditingName("");
                            }
                          }}
                        />
                        <MoteIconButton
                          size="sm"
                          title="确认重命名"
                          aria-label="确认重命名"
                          onClick={() => void handleRenameGroup(g.id)}
                        >
                          <Check size={13} />
                        </MoteIconButton>
                        <MoteIconButton
                          size="sm"
                          title="取消重命名"
                          aria-label="取消重命名"
                          onClick={() => {
                            setEditingId(null);
                            setEditingName("");
                          }}
                        >
                          <X size={13} />
                        </MoteIconButton>
                      </div>
                    ) : (
                      <>
                        <span
                          className="truncate text-xs font-semibold"
                          style={{ color: "var(--mote-text-primary)" }}
                        >
                          {g.name}
                        </span>
                        <div className="flex shrink-0 items-center gap-1">
                          <MoteIconButton
                            size="sm"
                            title="重命名"
                            aria-label="重命名"
                            onClick={() => {
                              setEditingId(g.id);
                              setEditingName(g.name);
                            }}
                          >
                            <Edit3 size={12} />
                          </MoteIconButton>
                          <MoteIconButton
                            size="sm"
                            variant="danger"
                            title="删除分组"
                            aria-label="删除分组"
                            onClick={() => void onDeleteGroup(platform, g.id)}
                          >
                            <Trash2 size={12} />
                          </MoteIconButton>
                        </div>
                      </>
                    )}
                  </div>
                ))}
              </div>
            )}
          </>
        ) : (
          <>
            <div className="flex items-center gap-2">
              <div className="flex-1">
                <MoteInput
                  data-testid="tag-manager-create-input"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                      e.preventDefault();
                      void handleCreateTag();
                    }
                  }}
                  placeholder={`新建 ${activeLabel} 标签名称`}
                />
              </div>
              <MoteButton
                variant="primary"
                size="sm"
                data-testid="tag-manager-create-btn"
                disabled={saving || !newName.trim().replace(/^#+/, "").trim()}
                icon={<Plus size={13} />}
                onClick={() => void handleCreateTag()}
              >
                新建
              </MoteButton>
            </div>

            {scopedTags.length === 0 ? (
              <div
                className="flex flex-1 items-center justify-center rounded-[10px] px-5 py-6 text-center text-xs leading-5"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  border: "1px dashed var(--mote-border)",
                  color: "var(--mote-text-tertiary)",
                }}
              >
                该平台暂无自定义标签，可在上方新建后用于账号编辑、批量打标与筛选。
              </div>
            ) : (
              <div className="flex flex-col gap-1.5">
                {scopedTags.map((tag) => {
                  const count = tagCounts[tag.name] ?? 0;
                  const isConfirming = pendingDeleteId === tag.id;
                  return (
                    <div
                      key={tag.id}
                      data-testid={`tag-manager-row-${tag.id}`}
                      className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2"
                      style={{
                        backgroundColor: "var(--mote-surface-subtle)",
                        border: "1px solid var(--mote-border)",
                      }}
                    >
                      {editingId === tag.id ? (
                        <div className="flex flex-1 items-center gap-1.5">
                          <MoteInput
                            data-testid={`tag-manager-rename-input-${tag.id}`}
                            value={editingName}
                            onChange={(e) => setEditingName(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                                e.preventDefault();
                                void handleRenameTag(tag.id);
                              } else if (e.key === "Escape") {
                                setEditingId(null);
                                setEditingName("");
                              }
                            }}
                          />
                          <MoteIconButton
                            size="sm"
                            title="确认重命名"
                            aria-label="确认重命名"
                            data-testid={`tag-manager-rename-confirm-${tag.id}`}
                            onClick={() => void handleRenameTag(tag.id)}
                          >
                            <Check size={13} />
                          </MoteIconButton>
                          <MoteIconButton
                            size="sm"
                            title="取消重命名"
                            aria-label="取消重命名"
                            onClick={() => {
                              setEditingId(null);
                              setEditingName("");
                            }}
                          >
                            <X size={13} />
                          </MoteIconButton>
                        </div>
                      ) : isConfirming ? (
                        <div
                          className="flex flex-1 items-center justify-between gap-2"
                          data-testid={`tag-manager-delete-confirm-${tag.id}`}
                        >
                          <span
                            className="truncate text-[11px] font-medium"
                            style={{ color: "var(--mote-danger)" }}
                          >
                            删除 #{tag.name} 并从 {count} 个账号移除？
                          </span>
                          <div className="flex shrink-0 items-center gap-1">
                            <MoteButton
                              size="sm"
                              variant="danger"
                              disabled={saving}
                              data-testid={`tag-manager-delete-yes-${tag.id}`}
                              onClick={() => void handleConfirmDeleteTag(tag.id)}
                            >
                              确认删除
                            </MoteButton>
                            <MoteButton
                              size="sm"
                              variant="ghost"
                              disabled={saving}
                              onClick={() => setPendingDeleteId(null)}
                            >
                              取消
                            </MoteButton>
                          </div>
                        </div>
                      ) : (
                        <>
                          <div className="flex min-w-0 items-center gap-2">
                            <span
                              className="truncate text-xs font-semibold"
                              style={{ color: "var(--mote-text-primary)" }}
                            >
                              #{tag.name}
                            </span>
                            <span
                              data-testid={`tag-manager-count-${tag.id}`}
                              className="shrink-0 rounded-full px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums"
                              style={{
                                backgroundColor: "var(--mote-surface)",
                                color:
                                  count > 0
                                    ? "var(--mote-text-secondary)"
                                    : "var(--mote-text-tertiary)",
                                border: "1px solid var(--mote-border)",
                              }}
                            >
                              {count > 0 ? `${count} 个账号` : "未使用"}
                            </span>
                          </div>
                          <div className="flex shrink-0 items-center gap-1">
                            <MoteIconButton
                              size="sm"
                              title="重命名标签"
                              aria-label="重命名标签"
                              data-testid={`tag-manager-edit-${tag.id}`}
                              onClick={() => {
                                setPendingDeleteId(null);
                                setEditingId(tag.id);
                                setEditingName(tag.name);
                              }}
                            >
                              <Edit3 size={12} />
                            </MoteIconButton>
                            <MoteIconButton
                              size="sm"
                              variant="danger"
                              title="删除标签"
                              aria-label="删除标签"
                              data-testid={`tag-manager-delete-${tag.id}`}
                              onClick={() => {
                                setEditingId(null);
                                setPendingDeleteId(tag.id);
                              }}
                            >
                              <Trash2 size={12} />
                            </MoteIconButton>
                          </div>
                        </>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
    </MoteDialogFrame>
  );
};
