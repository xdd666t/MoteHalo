import React, { useEffect, useState } from "react";
import { RotateCcw, Trash2 } from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteIconButton, showMoteToast } from "@mote/core-design-system";
import {
  AITraceKeys,
  PlatformBrandIcon,
  formatShortDateTime,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskIdentity,
  useAIStore,
  type RecycledAccountView,
} from "@mote/ai-sdk";

export interface RecycleBinDialogProps {
  readonly open: boolean;
  readonly initialPlatform?: string;
  readonly privacyMode: boolean;
  readonly onClose: () => void;
}

export const RecycleBinDialog: React.FC<RecycleBinDialogProps> = ({
  open,
  initialPlatform,
  privacyMode,
  onClose,
}) => {
  const env = useAppEnvironment();
  const loadOverview = useAIStore((s) => s.loadOverview);
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const plugins = getAllAIPlatformPlugins();

  const resolveInitialFilter = () => {
    if (initialPlatform && initialPlatform !== "all") return initialPlatform;
    const saved = env.traceManager?.get(AITraceKeys.aiRecycleBinPlatform)?.trim().toLowerCase();
    return saved || "all";
  };
  // @ephemeral-state: synced with OperationTrace(ai.recycle_bin_platform)
  const [filter, setFilterState] = useState<string>(resolveInitialFilter);
  const setFilter = (next: string) => {
    setFilterState(next);
    env.traceManager?.set(AITraceKeys.aiRecycleBinPlatform, next);
  };
  const [entries, setEntries] = useState<readonly RecycledAccountView[]>([]);
  const [loading, setLoading] = useState(false);
  const [confirmEmpty, setConfirmEmpty] = useState(false);

  const reload = async (plat: string = filter) => {
    setLoading(true);
    try {
      const list = (await env.backend.call("ai.listRecycled", {
        platform: plat === "all" ? undefined : plat,
      })) as unknown as RecycledAccountView[];
      setEntries(Array.isArray(list) ? list : []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    setConfirmEmpty(false);
    void reload(filter);
  }, [open, filter]);

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title="加密回收站"
      maxWidth="min(540px, 94vw)"
      fixedHeight="430px"
      footer={
        entries.length > 0 ? (
          <div className="flex w-full items-center justify-end gap-2">
            {confirmEmpty ? (
              <MoteButton
                size="sm"
                variant="danger"
                onClick={async () => {
                  await env.backend.call("ai.emptyRecycleBin", {
                    platform: filter === "all" ? undefined : filter,
                  });
                  setConfirmEmpty(false);
                  await Promise.all([reload(filter), loadOverview()]);
                  showMoteToast("已清空回收站");
                }}
              >
                确认永久清空 ({entries.length})
              </MoteButton>
            ) : (
              <MoteButton size="sm" variant="ghost" onClick={() => setConfirmEmpty(true)}>
                清空回收站
              </MoteButton>
            )}
          </div>
        ) : undefined
      }
    >
      <div className="flex min-h-full flex-col gap-3">
        <div className="flex flex-wrap items-center gap-1.5">
          {["all", ...plugins.map((p) => p.id)].map((p) => (
            <button
              key={p}
              type="button"
              onClick={() => setFilter(p)}
              className="h-6 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
              style={{
                backgroundColor: filter === p ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                color: filter === p ? "var(--mote-accent)" : "var(--mote-text-secondary)",
              }}
            >
              {p === "all" ? "全部平台" : (getAIPlatformPlugin(p)?.displayName ?? p)}
            </button>
          ))}
        </div>

        {loading ? (
          <div className="flex flex-1 items-center justify-center py-8 text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            正在加载回收站...
          </div>
        ) : entries.length === 0 ? (
          <div
            data-testid="recycle-bin-empty"
            className="flex flex-1 items-center justify-center rounded-[11px] py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px dashed var(--mote-border)",
              color: "var(--mote-text-tertiary)",
            }}
          >
            回收站为空
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {entries.map((item) => {
              const plugin = getAIPlatformPlugin(item.platform);
              const softBg = plugin?.brandSoftBg ?? "var(--mote-accent-soft)";
              const accent = plugin?.brandColorLight ?? "var(--mote-accent)";
              return (
                <div
                  key={item.recycleId}
                  data-testid={`recycle-item-${item.accountId}`}
                  className="flex items-center justify-between gap-2 rounded-[11px] px-3 py-2.5"
                  style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span
                      className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
                      style={{ backgroundColor: softBg, color: accent }}
                    >
                      <PlatformBrandIcon platformId={item.platform} size={14} />
                    </span>
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                          {maskIdentity(item.label, privacyMode)}
                        </span>
                        {item.planLabel && <MoteBadge tone="neutral">{item.planLabel}</MoteBadge>}
                      </div>
                      <div className="font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                        {plugin?.displayName ?? item.platform} · 移入于 {formatShortDateTime(item.deletedAt)}
                      </div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <MoteButton
                      size="sm"
                      variant="secondary"
                      icon={<RotateCcw size={11} />}
                      onClick={async () => {
                        await env.backend.call("ai.restoreRecycled", { recycleId: item.recycleId });
                        await Promise.all([reload(filter), loadOverview(), loadPlatform(item.platform)]);
                        showMoteToast("已恢复账号");
                      }}
                    >
                      恢复
                    </MoteButton>
                    <MoteIconButton
                      size="sm"
                      variant="danger"
                      title="永久销毁"
                      aria-label="永久销毁"
                      onClick={async () => {
                        await env.backend.call("ai.purgeRecycled", { recycleIds: [item.recycleId] });
                        await Promise.all([reload(filter), loadOverview()]);
                        showMoteToast("已永久销毁");
                      }}
                    >
                      <Trash2 size={12} />
                    </MoteIconButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </MoteDialogFrame>
  );
};
