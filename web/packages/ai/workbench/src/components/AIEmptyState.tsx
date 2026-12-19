import React from "react";
import { FolderInput, Globe, Upload } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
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
  const singleLabel = singlePlatform ? (getAIPlatformPlugin(singlePlatform)?.displayName ?? singlePlatform) : "";
  const registeredNames = getAllAIPlatformPlugins()
    .map((p) => p.displayName)
    .filter(Boolean)
    .join(" / ");
  const platformSummary = registeredNames ? ` ${registeredNames} ` : "多 AI 编程平台";

  return (
    <div
      data-testid="aihub-empty"
      className="flex flex-1 flex-col items-center justify-center gap-3 rounded-[16px] px-6 py-12 text-center"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px dashed var(--motehalo-border-strong)" }}
    >
      <div className="text-[14px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {hasActiveFilter
          ? "未找到符合筛选条件的账号"
          : singlePlatform
            ? `尚未添加 ${singleLabel} 账号`
            : "尚未导入 AI 平台账号"}
      </div>
      <p className="max-w-[420px] text-xs leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {hasActiveFilter
          ? "尝试清空搜索关键字或重置筛选条件。"
          : `支持直接导入 cockpit-tools 全量 ZIP/JSON 备份、读取本机客户端登录态，或通过浏览器 OAuth 同步${platformSummary}真实配额。`}
      </p>
      <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
        {hasActiveFilter ? (
          <MoteHaloButton variant="secondary" onClick={onResetFilters}>
            重置筛选条件
          </MoteHaloButton>
        ) : (
          <>
            <MoteHaloButton variant="primary" icon={<Upload size={14} />} onClick={() => onOpenImportFile(defaultPlatform)}>
              导入 cockpit-tools 备份 (.zip / .json)
            </MoteHaloButton>
            <MoteHaloButton variant="secondary" icon={<FolderInput size={14} />} onClick={onImportLocal}>
              {singlePlatform ? `读取本机 ${singleLabel}` : "一键读取本机客户端"}
            </MoteHaloButton>
            <MoteHaloButton variant="ghost" icon={<Globe size={14} />} onClick={() => onOpenImportOAuth(defaultPlatform)}>
              OAuth 登录
            </MoteHaloButton>
          </>
        )}
      </div>
    </div>
  );
};
