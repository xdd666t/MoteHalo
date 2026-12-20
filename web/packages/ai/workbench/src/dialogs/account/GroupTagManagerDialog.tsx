import React, { useEffect, useMemo, useState } from "react";
import { FolderKanban, Tags } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloDialogFrame, MoteHaloSegmentedTabs } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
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
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const clearEditState = () => {
    setEditingId(null);
    setEditingName("");
    setPendingDeleteId(null);
  };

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
      fixedHeight="420px"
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
        className="flex min-h-full flex-col gap-3.5"
        data-testid={tab === "tags" ? "tag-manager-dialog" : "group-manager-dialog"}
      >
        <div className="flex flex-wrap gap-1.5">
          {plugins.map((p) => (
            <button
              key={p.id}
              type="button"
              data-testid={tab === "tags" ? `tag-manager-platform-${p.id}` : `group-manager-platform-${p.id}`}
              onClick={() => setPlatform(p.id)}
              className="h-7 rounded-[8px] px-2.5 text-xs font-semibold cursor-pointer transition-colors"
              style={{
                backgroundColor: platform === p.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: platform === p.id ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                border: platform === p.id ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              {p.displayName}
            </button>
          ))}
        </div>

        {tab === "groups" ? (
          <GroupsManagerTab
            activeLabel={activeLabel}
            scopedGroups={scopedGroups}
            newName={newName}
            editingId={editingId}
            editingName={editingName}
            saving={saving}
            onChangeNewName={setNewName}
            onChangeEditingName={setEditingName}
            onCreateGroup={() => {
              const trimmed = newName.trim();
              if (!trimmed || !platform) return;
              void withSaving(async () => {
                if (await onUpsertGroup(platform, trimmed)) setNewName("");
              });
            }}
            onStartEdit={(id, name) => {
              setEditingId(id);
              setEditingName(name);
            }}
            onCancelEdit={clearEditState}
            onRenameGroup={(id) => {
              const trimmed = editingName.trim();
              if (!trimmed || !platform) return;
              void withSaving(async () => {
                if (await onUpsertGroup(platform, trimmed, id)) clearEditState();
              });
            }}
            onDeleteGroup={(id) => void onDeleteGroup(platform, id)}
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
