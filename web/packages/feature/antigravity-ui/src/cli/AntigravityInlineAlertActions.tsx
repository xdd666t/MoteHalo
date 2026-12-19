import React from "react";
import { Copy, ExternalLink } from "lucide-react";
import type { PlatformRowAdapterContext } from "@motehalo/ai-sdk";
import { AntigravityCliActionButton } from "./AntigravityCliActionButton";
import { isAntigravityCliSignInError, resolveAntigravityAlertAction, type AntigravityEnvelope } from "../antigravityHelpers";
import { useOptionalAgyCliController } from "./useAgyCliInstaller";

export interface AntigravityInlineAlertActionsProps {
  readonly account: AntigravityEnvelope;
  readonly ctx: PlatformRowAdapterContext;
  readonly testIdPrefix: string;
}

/**
 * 在 Antigravity 紧凑视图与表格视图告警行内渲染内联恢复操作（去验证 / 复制链接 / 安装 agy CLI / 重新授权）。
 */
export const AntigravityInlineAlertActions: React.FC<AntigravityInlineAlertActionsProps> = ({
  account,
  ctx,
  testIdPrefix,
}) => {
  const agyCli = useOptionalAgyCliController();
  const validationUrl = isAntigravityCliSignInError(account) ? "" : (account.payload?.validationUrl ?? "").trim();
  const alertAction = resolveAntigravityAlertAction(account, {
    agyCliReady: agyCli?.ready ?? false,
    agyCliInstalling: agyCli?.busy ?? false,
    hasInstallHandler: Boolean(agyCli || ctx.onInstallCli),
  });

  const hasValidationActions = Boolean(validationUrl && (ctx.onCopyText || ctx.onOpenExternal));
  const hasCliAction = Boolean(
    alertAction &&
      ((alertAction.kind === "install_cli" && (agyCli || ctx.onInstallCli)) ||
        (alertAction.kind === "refresh" && ctx.onRefresh)),
  );
  const hasReauthAction = Boolean(alertAction?.kind === "reauth" && ctx.onReauth);

  if (!hasValidationActions && !hasCliAction && !hasReauthAction) {
    return null;
  }

  return (
    <span className="inline-flex shrink-0 items-center gap-1.5" onPointerDown={(e) => e.stopPropagation()}>
      {validationUrl && ctx.onCopyText && (
        <button
          type="button"
          data-testid={`${testIdPrefix}-copy-validation-${account.id}`}
          title="复制验证链接，可粘贴到其他浏览器打开"
          onClick={() => ctx.onCopyText?.(validationUrl, "验证链接（可粘贴到其他浏览器打开）")}
          className="inline-flex items-center gap-0.5 font-semibold underline cursor-pointer"
        >
          <Copy size={9.5} />
          复制链接
        </button>
      )}
      {validationUrl && ctx.onOpenExternal && (
        <button
          type="button"
          data-testid={`${testIdPrefix}-verify-${account.id}`}
          onClick={() => ctx.onOpenExternal?.(validationUrl)}
          className="inline-flex items-center gap-0.5 font-semibold underline cursor-pointer"
        >
          去验证
          <ExternalLink size={9.5} />
        </button>
      )}
      {alertAction &&
        (alertAction.kind === "install_cli" || alertAction.kind === "refresh") && (
          <AntigravityCliActionButton
            action={alertAction}
            testIdPrefix={testIdPrefix}
            accountId={account.id}
            isRefreshing={ctx.refreshing}
            onInstall={
              agyCli ? () => void agyCli.installOrReveal() : ctx.onInstallCli
            }
            onRefresh={() => ctx.onRefresh?.(account.id)}
          />
        )}
      {alertAction?.kind === "reauth" && ctx.onReauth && (
        <button
          type="button"
          data-testid={`${testIdPrefix}-reauth-${account.id}`}
          onClick={() => ctx.onReauth?.(account.id)}
          className="font-semibold underline cursor-pointer"
        >
          {alertAction.label}
        </button>
      )}
    </span>
  );
};
