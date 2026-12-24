import React, { useEffect, useMemo, useState } from "react";
import { FolderKanban, Tags } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloDialogFrame, MoteHaloSegmentedTabs, MoteHaloSelect, useMoteHaloEscapeLayer } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
  PlatformBrandIcon,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  type AccountGroup,
  type AccountTag,
} from "@motehalo/ai-sdk";
import { GroupsManagerTab, TagsManagerTab } from "./GroupTagManagerTabs";

export type GroupTagManagerTab = "groups" | "tags";

export interface GroupTagManagerDialogProps {
  readonly open: boolean;
  readonly initialPlatform: string;
  readonly initialTab?: GroupTagManagerTab;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly groups: readonly AccountGroup[];
  readonly tags: readonly AccountTag[];
  readonly groupUsageCountsByPlatform?: Readonly<Record<string, Readonly<Record<string, number>>>>;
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
  groupUsageCountsByPlatform,
  tagUsageCountsByPlatform,
  onClose,
  onUpsertGroup,
  onDeleteGroup,
  onUpsertTag,
  onDeleteTag,
}) => {
  useAppLocale();
  const plugins = getAllAIPlatformPlugins();

  const resolvePlatform = () => {
    const saved = traceManager?.get(AITraceKeys.aiGroupTagManagerPlatform)?.trim().toLowerCase() ?? "";
    if (initialPlatform && plugins.some((p) => p.id === initialPlatform)) return initialPlatform;
    if (saved && plugins.some((p) => p.id === saved)) return saved;
    return plugins[0]?.id || "";
  };

  const resolveTab = (): GroupTagManagerTab =>
    initialTab ?? normalizeTab(traceManager?.get(AITraceKeys.aiGroupTagManagerTab));

  const [tab, setTabState] = useState<GroupTagManagerTab>(resolveTab);
  const [platform, setPlatformState] = useState<string>(resolvePlatform);
  const [newName, setNewName] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState("");
  const [editingError, setEditingError] = useState<string | null>(null);
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const clearEditState = () => {
    setEditingId(null);
    setEditingName("");
    setEditingError(null);
    setPendingDeleteId(null);
  };

  // 行内重命名 / 删除确认优先响应 Esc，不连带关闭整个管理弹窗
  useMoteHaloEscapeLayer(open && Boolean(editingId || pendingDeleteId), () => {
    clearEditState();
  });

  const setTab = (next: GroupTagManagerTab) => {
    setTabState(next);
    traceManager?.set(AITraceKeys.aiGroupTagManagerTab, next);
    setNewName("");
    clearEditState();
  };

  const setPlatform = (next: string) => {
    setPlatformState(next);
    if (next) traceManager?.set(AITraceKeys.aiGroupTagManagerPlatform, next);
    clearEditState();
  };

  useEffect(() => {
    if (!open) return;
    setTabState(resolveTab());
    setPlatformState(resolvePlatform());
    setNewName("");
    clearEditState();
  }, [open, initialPlatform, initialTab]);

  const scopedGroups = useMemo(() => groups.filter((g) => g.platform === platform), [groups, platform]);
  const scopedTags = useMemo(
    () =>
      tags
        .filter((t) => t.platform === platform)
        .slice()
        .sort((a, b) => a.order - b.order || a.createdAt - b.createdAt),
    [tags, platform],
  );

  const groupCounts = groupUsageCountsByPlatform?.[platform];
  const tagCounts = tagUsageCountsByPlatform[platform] ?? {};
  const activeLabel = getAIPlatformPlugin(platform)?.displayName ?? platform;

  const withSaving = async (fn: () => Promise<void>) => {
    setSaving(true);
    try {
      await fn();
    } finally {
      setSaving(false);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:groupTags.dialogTitle")}
      maxWidth="min(480px, 94vw)"
      fixedHeight="min(500px, 84vh)"
      surfaceStyle={{ minHeight: "min(500px, 84vh)", maxHeight: "min(500px, 84vh)" }}
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden px-5 pt-3.5 pb-2.5"
      scrollResetKey={tab}
      testId="group-tag-manager-dialog"
      headerExtra={
        <MoteHaloSegmentedTabs<GroupTagManagerTab>
          variant="subtle"
          size="sm"
          value={tab}
          onChange={setTab}
          items={[
            { id: "groups", label: t("aiWorkbench:groupTags.tabGroups"), icon: <FolderKanban size={12} />, testId: "group-tag-tab-groups" },
            { id: "tags", label: t("aiWorkbench:groupTags.tabTags"), icon: <Tags size={12} />, testId: "group-tag-tab-tags" },
          ]}
        />
      }
    >
      <div
        className="flex min-h-0 flex-1 flex-col gap-3"
        data-testid={tab === "tags" ? "tag-manager-dialog" : "group-manager-dialog"}
      >
        <div className="flex shrink-0 items-center gap-2">
          <span
            className="shrink-0 text-[11px] font-medium"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {t("aiWorkbench:groupTags.platformLabel")}
          </span>
          <div className="min-w-0 flex-1">
            <MoteHaloSelect
              compact
              value={platform}
              onValueChange={setPlatform}
              aria-label={t("aiWorkbench:groupTags.platformSelectAria")}
              data-testid={tab === "tags" ? "tag-manager-platform-select" : "group-manager-platform-select"}
              className="h-8 rounded-[8px] text-xs font-medium"
              options={plugins.map((p) => ({
                value: p.id,
                label: (
                  <span className="inline-flex min-w-0 items-center gap-2">
                    <PlatformBrandIcon platformId={p.id} size={13} />
                    <span className="truncate">{p.displayName}</span>
                  </span>
                ),
              }))}
            />
          </div>
        </div>

        {tab === "groups" ? (
          <GroupsManagerTab
            activeLabel={activeLabel}
            scopedGroups={scopedGroups}
            groupCounts={groupCounts}
            newName={newName}
            editingId={editingId}
            editingName={editingName}
            editingError={editingError}
            pendingDeleteId={pendingDeleteId}
            saving={saving}
            onChangeNewName={setNewName}
            onChangeEditingName={(v) => {
              setEditingName(v);
              if (editingError) setEditingError(null);
            }}
            onCreateGroup={() => {
              const trimmed = newName.trim();
              if (!trimmed || !platform) return;
              void withSaving(async () => {
                if (await onUpsertGroup(platform, trimmed)) setNewName("");
              });
            }}
            onStartEdit={(id, name) => {
              setPendingDeleteId(null);
              setEditingError(null);
              setEditingId(id);
              setEditingName(name);
            }}
            onCancelEdit={clearEditState}
            onRenameGroup={(id) => {
              const trimmed = editingName.trim();
              if (!trimmed || !platform) return;
              const current = scopedGroups.find((g) => g.id === id);
              if (current && current.name === trimmed) {
                clearEditState();
                return;
              }
              const lower = trimmed.toLowerCase();
              const hasDup = scopedGroups.some((g) => g.id !== id && g.name.trim().toLowerCase() === lower);
              if (hasDup) {
                setEditingError(t("aiWorkbench:groupTags.renameGroupDuplicate", { name: trimmed }));
                return;
              }
              void withSaving(async () => {
                if (await onUpsertGroup(platform, trimmed, id)) clearEditState();
              });
            }}
            onRequestDelete={(id) => {
              if (id) {
                setEditingId(null);
                setEditingError(null);
              }
              setPendingDeleteId(id);
            }}
            onConfirmDeleteGroup={(id) => {
              if (!platform) return;
              void withSaving(async () => {
                await onDeleteGroup(platform, id);
                setPendingDeleteId(null);
              });
            }}
          />
        ) : (
          <TagsManagerTab
            activeLabel={activeLabel}
            scopedTags={scopedTags}
            tagCounts={tagCounts}
            newName={newName}
            editingId={editingId}
            editingName={editingName}
            pendingDeleteId={pendingDeleteId}
            saving={saving}
            onChangeNewName={setNewName}
            onChangeEditingName={setEditingName}
            onCreateTag={() => {
              const trimmed = newName.trim().replace(/^#+/, "").trim();
              if (!trimmed || !platform) return;
              void withSaving(async () => {
                if (await onUpsertTag(platform, trimmed)) setNewName("");
              });
            }}
            onStartEdit={(id, name) => {
              setPendingDeleteId(null);
              setEditingId(id);
              setEditingName(name);
            }}
            onCancelEdit={clearEditState}
            onRenameTag={(id) => {
              const trimmed = editingName.trim().replace(/^#+/, "").trim();
              if (!trimmed || !platform) return;
              void withSaving(async () => {
                if (await onUpsertTag(platform, trimmed, id)) clearEditState();
              });
            }}
            onRequestDelete={(id) => {
              if (id) setEditingId(null);
              setPendingDeleteId(id);
            }}
            onConfirmDeleteTag={(id) => {
              if (!platform) return;
              void withSaving(async () => {
                await onDeleteTag(platform, id);
                setPendingDeleteId(null);
              });
            }}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
