import React from "react";
import { ArrowRight, FileUp, Loader2, ShieldCheck } from "lucide-react";
import { formatBytes, type LocalFileRef } from "@mote/core-foundation";
import { analyzeDroppedFiles, useFeatureRegistryRevision, type DropActionSuggestion } from "@mote/core-navigation";
import {
  MoteBadge,
  MoteButton,
  MoteDialogFrame,
  MoteOverlayPortal,
  useRetainedPresence,
} from "@mote/core-design-system";

export const GlobalDropOverlay: React.FC<{
  readonly dragActive: boolean;
  readonly staging: boolean;
  readonly droppedFiles: readonly LocalFileRef[];
  readonly onClear: () => void;
  readonly onPickAction: (action: DropActionSuggestion, files: readonly LocalFileRef[]) => void;
}> = ({ dragActive, staging, droppedFiles, onClear, onPickAction }) => {
  useFeatureRegistryRevision();
  const dragPresence = useRetainedPresence(
    dragActive || staging ? (staging ? "staging" : "drag") : null,
    "modal",
  );
  const dialogPresence = useRetainedPresence(
    droppedFiles.length > 0 ? droppedFiles : null,
    "modal",
  );

  const isStaging = dragPresence.value === "staging";
  const files = dialogPresence.value ?? [];
  const analysis = files.length > 0 ? analyzeDroppedFiles(files.map((f) => f.name)) : null;
  const totalBytes = files.reduce((acc, f) => acc + f.sizeBytes, 0);
  const filePreviewText =
    files.length > 0
      ? `${files.slice(0, 3).map((f) => f.name).join("、")}${files.length > 3 ? ` 等 ${files.length} 项` : ""}`
      : "";

  return (
    <>
      <MoteOverlayPortal
        open={dragPresence.open}
        onClose={() => {}}
        ariaLabel={isStaging ? "正在安全暂存到本地文件总线" : "拖拽投递文件"}
        tier="modal"
        motion="modal"
        passive
        backdropClassName="backdrop-blur-[6px]"
        containerClassName="items-center justify-center p-6"
        testId="global-drag-overlay"
      >
        <div
          className="mote-overlay-surface relative z-[1] flex flex-col items-center gap-3 rounded-[16px] px-12 py-10 text-center"
          style={{
            backgroundColor: "var(--mote-surface)",
            border: "2px dashed var(--mote-accent)",
            boxShadow: "var(--mote-shadow-float)",
          }}
        >
          <div
            className="flex h-14 w-14 items-center justify-center rounded-2xl"
            style={{ backgroundColor: "var(--mote-accent-soft)", color: "var(--mote-accent)" }}
          >
            {isStaging ? <Loader2 size={28} className="animate-spin" /> : <FileUp size={28} strokeWidth={1.8} />}
          </div>
          <div className="text-[16px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            {isStaging ? "正在安全暂存到本地文件总线..." : "松手即投入 Mote 万能本地处理台"}
          </div>
          <div className="flex items-center gap-1.5 text-xs" style={{ color: "var(--mote-text-secondary)" }}>
            <ShieldCheck size={14} />
            100% 本机磁盘流式暂存并直接送入目标功能，绝不上传云端
          </div>
        </div>
      </MoteOverlayPortal>

      <MoteDialogFrame
        open={dialogPresence.open}
        onClose={onClear}
        size="md"
        maxWidth="560px"
        title={analysis ? `已装载 ${analysis.summary}` : "万能文件投递路由"}
        subtitle={analysis ? `${formatBytes(totalBytes)} · ${filePreviewText}` : undefined}
        footer={
          <div className="flex w-full items-center justify-between text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            <span>文件仅在本地流式处理，绝不上传云端</span>
            <MoteButton size="sm" variant="ghost" onClick={onClear}>
              取消
            </MoteButton>
          </div>
        }
      >
        <div className="flex flex-col gap-2">
          {analysis?.suggestions.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onPickAction(item, files)}
              className="mote-focus-ring group flex w-full items-center justify-between gap-3 rounded-[10px] px-3.5 py-3 text-left cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)]"
              style={{ border: "1px solid var(--mote-border)" }}
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                    {item.title}
                  </span>
                  <MoteBadge tone="accent">{item.badge}</MoteBadge>
                </div>
                <div className="mt-1 truncate text-xs" style={{ color: "var(--mote-text-secondary)" }}>
                  {item.subtitle}
                </div>
              </div>
              <ArrowRight
                size={15}
                className="shrink-0 transition-transform group-hover:translate-x-0.5"
                style={{ color: "var(--mote-text-tertiary)" }}
              />
            </button>
          ))}
        </div>
      </MoteDialogFrame>
    </>
  );
};
