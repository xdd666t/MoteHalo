import React, { useCallback, useEffect, useState } from "react";
import { ExternalLink, MousePointerClick, Wrench } from "lucide-react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloCard, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import type { ContextMenuStatus } from "../types";
import { FileUnlockerCore } from "./FileUnlockerCore";

export interface FileUnlockerStudioProps {
  readonly initialPath?: string;
}

export const FileUnlockerStudio: React.FC<FileUnlockerStudioProps> = ({ initialPath }) => {
  const env = useAppEnvironment();
  const [savedPath, setSavedPath] = useTraceString(SysToolsTraceKeys.systoolsUnlockerLastPath);
  const [ctxStatus, setCtxStatus] = useState<ContextMenuStatus | null>(null);
  const [togglingCtx, setTogglingCtx] = useState(false);

  const effectivePath = initialPath || savedPath;

  const loadContextMenu = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.contextMenuStatus", {});
      setCtxStatus(res);
    } catch {
      // ignore
    }
  }, [env]);

  useEffect(() => {
    void loadContextMenu();
  }, [loadContextMenu]);

  useEffect(() => {
    if (initialPath && initialPath !== savedPath) {
      setSavedPath(initialPath);
    }
  }, [initialPath, savedPath, setSavedPath]);

  const toggleContextMenu = async (enabled: boolean) => {
    setTogglingCtx(true);
    try {
      const res = await env.backend.call("systools.setContextMenu", { enabled });
      setCtxStatus(res);
      showMoteHaloToast(
        enabled
          ? "已免管理员写入当前用户文件/文件夹右键菜单（Win11 按 Shift+右键 或「显示更多选项」可见）"
          : "已彻底清理资源管理器右键菜单项",
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "更新右键菜单失败");
    } finally {
      setTogglingCtx(false);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3.5 overflow-hidden p-4">
      {/* 资源管理器零管理员右键菜单集成卡 */}
      <MoteHaloCard className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <div className="flex min-w-0 items-center gap-3">
          <div
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px]"
            style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
          >
            <MousePointerClick size={17} />
          </div>
          <div className="flex min-w-0 flex-col gap-0.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[13px] font-semibold">文件 / 文件夹右键菜单集成</span>
              {ctxStatus?.registered ? (
                ctxStatus.pathMatches ? (
                  <MoteHaloBadge tone="success">已注册 · 零管理员 HKCU</MoteHaloBadge>
                ) : (
                  <MoteHaloBadge tone="warning">程序路径已变更 · 建议一键修复</MoteHaloBadge>
                )
              ) : (
                <MoteHaloBadge tone="neutral">未开启</MoteHaloBadge>
              )}
            </div>
            <span className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {ctxStatus?.win11Hint || "无需管理员权限即可向当前用户文件与文件夹右键添加「使用 MoteHalo 解除占用 / 强制删除」"}
            </span>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-2.5">
          {ctxStatus?.registered && !ctxStatus.pathMatches && (
            <MoteHaloButton
              size="sm"
              variant="soft"
              icon={<Wrench size={12} />}
              disabled={togglingCtx}
              onClick={() => void toggleContextMenu(true)}
            >
              修复路径
            </MoteHaloButton>
          )}
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<ExternalLink size={12} />}
            onClick={() =>
              void env.backend
                .call("systools.openUnlockerWindow", { targetPath: effectivePath })
                .catch(() => {})
            }
          >
            独立小窗打开
          </MoteHaloButton>
          <MoteHaloSwitch
            checked={Boolean(ctxStatus?.registered)}
            disabled={togglingCtx || ctxStatus?.supported === false}
            ariaLabel="开启文件右键解除占用菜单"
            onChange={(checked) => void toggleContextMenu(checked)}
          />
        </div>
      </MoteHaloCard>

      {/* 共用高质感解锁主视图 */}
      <FileUnlockerCore
        targetPath={effectivePath}
        onTargetPathChange={setSavedPath}
        autoScanOnMount={Boolean(effectivePath)}
      />
    </div>
  );
};
