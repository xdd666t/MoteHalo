import React from "react";
import { ArrowRight, FileUp, Loader2, ShieldCheck } from "lucide-react";
import { formatBytes, type LocalFileRef } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { analyzeDroppedFiles, useFeatureRegistryRevision, type DropActionSuggestion } from "@motehalo/core-navigation";
import "./locales/zh-CN";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloOverlayPortal,
  useRetainedPresence,
} from "@motehalo/core-design-system";

export const GlobalDropOverlay: React.FC<{
  readonly dragActive: boolean;
  readonly staging: boolean;
  readonly droppedFiles: readonly LocalFileRef[];
  readonly onClear: () => void;
  readonly onPickAction: (action: DropActionSuggestion, files: readonly LocalFileRef[]) => void;
}> = ({ dragActive, staging, droppedFiles, onClear, onPickAction }) => {
  useAppLocale();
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
      ? `${files.slice(0, 3).map((f) => f.name).join(", ")}${files.length > 3 ? t("shell:dropOverlay.moreFiles", { count: files.length }) : ""}`
      : "";

  return (
    <>
      <MoteHaloOverlayPortal
        open={dragPresence.open}
        onClose={() => {}}
        ariaLabel={isStaging ? t("shell:dropOverlay.stagingAria") : t("shell:dropOverlay.dragAria")}
        tier="modal"
        motion="modal"
        passive
        backdropClassName="backdrop-blur-[6px]"
        containerClassName="items-center justify-center p-6"
        testId="global-drag-overlay"
      >
        <div
          className="motehalo-overlay-surface relative z-[1] flex flex-col items-center gap-3 rounded-[16px] px-12 py-10 text-center"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "2px dashed var(--motehalo-accent)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
        >
          <div
            className="flex h-14 w-14 items-center justify-center rounded-2xl"
            style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
          >
            {isStaging ? <Loader2 size={28} className="animate-spin" /> : <FileUp size={28} strokeWidth={1.8} />}
          </div>
          <div className="text-[16px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {isStaging ? t("shell:dropOverlay.stagingTitle") : t("shell:dropOverlay.dragTitle")}
          </div>
          <div className="flex items-center gap-1.5 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
            <ShieldCheck size={14} />
            {t("shell:dropOverlay.subtitle")}
          </div>
        </div>
      </MoteHaloOverlayPortal>

      <MoteHaloDialogFrame
        open={dialogPresence.open}
        onClose={onClear}
        size="md"
        maxWidth="560px"
        title={analysis ? t("shell:dropOverlay.dialogTitleWithSummary", { summary: analysis.summary }) : t("shell:dropOverlay.dialogTitleDefault")}
        subtitle={analysis ? `${formatBytes(totalBytes)} · ${filePreviewText}` : undefined}
        footer={
          <div className="flex w-full items-center justify-between text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span>{t("shell:dropOverlay.footerHint")}</span>
            <MoteHaloButton size="sm" variant="ghost" onClick={onClear}>
              {t("shell:dropOverlay.cancel")}
            </MoteHaloButton>
          </div>
        }
      >
        <div className="flex flex-col gap-2">
          {analysis?.suggestions.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onPickAction(item, files)}
              className="motehalo-focus-ring group flex w-full items-center justify-between gap-3 rounded-[10px] px-3.5 py-3 text-left cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ border: "1px solid var(--motehalo-border)" }}
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                    {item.title}
                  </span>
                  <MoteHaloBadge tone="accent">{item.badge}</MoteHaloBadge>
                </div>
                <div className="mt-1 truncate text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {item.subtitle}
                </div>
              </div>
              <ArrowRight
                size={15}
                className="shrink-0 transition-transform group-hover:translate-x-0.5"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              />
            </button>
          ))}
        </div>
      </MoteHaloDialogFrame>
    </>
  );
};
