import React from "react";
import { FolderInput, Globe, Upload } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { getAIPlatformPlugin, getAllAIPlatformPlugins } from "@motehalo/ai-sdk";

export interface AIEmptyStateProps {
  readonly singlePlatform: string | null;
  readonly defaultPlatform: string;
  readonly hasActiveFilter: boolean;
  readonly onResetFilters: () => void;
  readonly onOpenImportFile: (platform: string) => void;
  readonly onOpenImportOAuth: (platform: string) => void;
  readonly onImportLocal: () => void;
}

export const AIEmptyState: React.FC<AIEmptyStateProps> = ({
  singlePlatform,
  defaultPlatform,
  hasActiveFilter,
  onResetFilters,
  onOpenImportFile,
  onOpenImportOAuth,
  onImportLocal,
}) => {
  useAppLocale();
  const singleLabel = singlePlatform ? (getAIPlatformPlugin(singlePlatform)?.displayName ?? singlePlatform) : "";
  const registeredNames = getAllAIPlatformPlugins()
    .map((p) => p.displayName)
    .filter(Boolean)
    .join(" / ");
  const platformSummary = registeredNames ? ` ${registeredNames} ` : t("aiWorkbench:empty.multiPlatformsFallback");

  return (
    <div
      data-testid="aihub-empty"
      className="flex flex-1 flex-col items-center justify-center gap-3 rounded-[16px] px-6 py-12 text-center"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px dashed var(--motehalo-border-strong)" }}
    >
      <div className="text-[14px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {hasActiveFilter
          ? t("aiWorkbench:empty.noMatchTitle")
          : singlePlatform
            ? t("aiWorkbench:empty.noPlatformAccountTitle", { name: singleLabel })
            : t("aiWorkbench:empty.noAnyAccountTitle")}
      </div>
      <p className="max-w-[420px] text-xs leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {hasActiveFilter
          ? t("aiWorkbench:empty.noMatchDesc")
          : t("aiWorkbench:empty.emptyDesc", { platforms: platformSummary })}
      </p>
      <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
        {hasActiveFilter ? (
          <MoteHaloButton variant="secondary" onClick={onResetFilters}>
            {t("aiWorkbench:empty.resetFilters")}
          </MoteHaloButton>
        ) : (
          <>
            <MoteHaloButton variant="primary" icon={<Upload size={14} />} onClick={() => onOpenImportFile(defaultPlatform)}>
              {t("aiWorkbench:empty.importBackupBtn")}
            </MoteHaloButton>
            <MoteHaloButton variant="secondary" icon={<FolderInput size={14} />} onClick={onImportLocal}>
              {singlePlatform ? t("aiWorkbench:empty.importLocalPlatform", { name: singleLabel }) : t("aiWorkbench:empty.importLocalAll")}
            </MoteHaloButton>
            <MoteHaloButton variant="ghost" icon={<Globe size={14} />} onClick={() => onOpenImportOAuth(defaultPlatform)}>
              {t("aiWorkbench:empty.oauthLogin")}
            </MoteHaloButton>
          </>
        )}
      </div>
    </div>
  );
};
