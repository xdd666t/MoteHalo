import React from "react";
import { Toaster, toast, type ExternalToast } from "sonner";
import { useOptionalMoteHaloTheme } from "../theme";
import { MOTEHALO_OVERLAY_RANK } from "./overlayStack";

export type MoteHaloToastTone = "info" | "success" | "warning" | "error";

export interface MoteHaloToastAction {
  readonly label: string;
  readonly onClick: () => void;
}

export interface MoteHaloToastOptions {
  readonly id?: string | number;
  readonly description?: string;
  readonly duration?: number;
  readonly action?: MoteHaloToastAction;
}

function toExternalToast(opts?: MoteHaloToastOptions): ExternalToast | undefined {
  if (!opts) return undefined;
  return {
    id: opts.id,
    description: opts.description,
    duration: opts.duration,
    action: opts.action
      ? {
          label: opts.action.label,
          onClick: () => opts.action?.onClick(),
        }
      : undefined,
  };
}

/**
 * 全仓唯一轻提示命令式门面（底层由 Sonner 驱动）：
 * - 支持在 Zustand Vanilla Store / Action 等非 React 语境直接调用
 * - 原生支持语义分级、操作按钮（撤销 / 打开目录）、堆叠展开与 Promise 进度联动
 */
export const motehaloToast = {
  message(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast(message, toExternalToast(opts));
  },
  info(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast.info(message, toExternalToast(opts));
  },
  success(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast.success(message, toExternalToast(opts));
  },
  warning(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast.warning(message, toExternalToast(opts));
  },
  error(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast.error(message, toExternalToast(opts));
  },
  loading(message: string, opts?: MoteHaloToastOptions): string | number {
    return toast.loading(message, toExternalToast(opts));
  },
  promise<T>(
    promise: Promise<T> | (() => Promise<T>),
    messages: {
      readonly loading: string;
      readonly success: string | ((data: T) => string);
      readonly error: string | ((error: unknown) => string);
    },
  ):
    | (string & { unwrap: () => Promise<T> })
    | (number & { unwrap: () => Promise<T> })
    | { unwrap: () => Promise<T> } {
    return toast.promise(promise, messages);
  },
  dismiss(id?: string | number): void {
    toast.dismiss(id);
  },
};

/**
 * 简洁轻提示入口（兼容既有调用点，并支持传入 tone/action/duration 等增强配置）。
 */
export function showMoteHaloToast(
  message: string,
  opts?: MoteHaloToastOptions & { readonly tone?: MoteHaloToastTone },
): string | number {
  const tone = opts?.tone;
  if (tone === "success") return motehaloToast.success(message, opts);
  if (tone === "warning") return motehaloToast.warning(message, opts);
  if (tone === "error") return motehaloToast.error(message, opts);
  if (tone === "info") return motehaloToast.info(message, opts);
  return motehaloToast.message(message, opts);
}

/**
 * 应用根唯一轻提示宿主（由 MoteHaloOverlayProvider 统一挂载，始终位于 z=5340）。
 */
export const MoteHaloToaster: React.FC = () => {
  const theme = useOptionalMoteHaloTheme();
  const resolvedDark = theme?.resolvedDark ?? false;

  return (
    <Toaster
      position="bottom-right"
      offset={16}
      visibleToasts={4}
      closeButton
      theme={resolvedDark ? "dark" : "light"}
      style={{ zIndex: MOTEHALO_OVERLAY_RANK.toast }}
      toastOptions={{
        duration: 3200,
        style: {
          background: "var(--motehalo-surface)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border-strong)",
          boxShadow: "var(--motehalo-shadow-float)",
          borderRadius: "12px",
          fontSize: "12.5px",
        },
        classNames: {
          toast: "motehalo-sonner-toast font-medium",
          description: "!text-[var(--motehalo-text-secondary)]",
          actionButton:
            "!bg-[var(--motehalo-accent)] !text-[var(--motehalo-on-accent)] !font-semibold !rounded-[7px] !px-2.5 !py-1",
          cancelButton:
            "!bg-[var(--motehalo-surface-subtle)] !text-[var(--motehalo-text-secondary)] !rounded-[7px]",
          closeButton:
            "!border-0 !bg-transparent !text-[var(--motehalo-text-tertiary)] hover:!bg-[var(--motehalo-surface-hover)] hover:!text-[var(--motehalo-text-primary)]",
        },
      }}
    />
  );
};
