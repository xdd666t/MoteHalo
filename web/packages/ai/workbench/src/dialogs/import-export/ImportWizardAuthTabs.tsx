import React, { useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  ExternalLink,
  Globe,
  Loader2,
  XCircle,
} from "lucide-react";
import { MoteHaloButton, MoteHaloInput } from "@motehalo/core-design-system";
import { getAIPlatformPlugin, type OAuthSessionView } from "@motehalo/ai-sdk";

export interface StartOAuthOptions {
  readonly autoOpenBrowser?: boolean;
}

export interface ImportWizardOAuthTabProps {
  readonly open: boolean;
  readonly platform: string;
  readonly partitionKey: string;
  readonly onChangePartitionKey: (key: string) => void;
  readonly activeOAuth?: OAuthSessionView;
  readonly onStartOAuth: (
    platform: string,
    mode: string,
    extra?: Record<string, unknown>,
    options?: StartOAuthOptions,
  ) => Promise<OAuthSessionView | null>;
  readonly onSubmitOAuthCallback: (platform: string, loginId: string, callbackUrl: string) => Promise<boolean>;
  readonly onCancelOAuth: (loginId: string) => Promise<void>;
  readonly onOpenExternal: (url: string) => void;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onClose: () => void;
}

export const ImportWizardOAuthTab: React.FC<ImportWizardOAuthTabProps> = ({
  open,
  platform,
  partitionKey,
  onChangePartitionKey,
  activeOAuth,
  onStartOAuth,
  onSubmitOAuthCallback,
  onCancelOAuth,
  onOpenExternal,
  onCopyText,
  onClose,
}) => {
  // @ephemeral-state: 手动回调 URL 草稿输入，关闭弹窗即丢弃
  const [callbackUrl, setCallbackUrl] = useState("");
  // @ephemeral-state: 回调提交中加载瞬态
  const [submitting, setSubmitting] = useState(false);
  // @ephemeral-state: 平台内 OAuth 子模式选择瞬态
  const [oauthModeOverride, setOAuthModeOverride] = useState("");
  // @ephemeral-state: 平台内 OAuth 附加参数瞬态
  const [oauthExtra, setOAuthExtra] = useState<Record<string, unknown>>({});
  // @ephemeral-state: 发起 OAuth / 复制链接按钮防重复点击加载瞬态
  const [startingAction, setStartingAction] = useState<null | "open" | "copy">(null);
  const sessionConfigRef = useRef<{ loginId: string; configKey: string } | null>(null);

  const plugin = getAIPlatformPlugin(platform);
  const label = plugin?.displayName ?? platform;
  const effectiveMode = oauthModeOverride || "browser";
  const isQrMode = effectiveMode === "qr" || effectiveMode.endsWith("_qr");
  const configKey = JSON.stringify({
    platform,
    partitionKey,
    mode: effectiveMode,
    extra: oauthExtra,
  });

  useEffect(() => {
    if (!open) return;
    setCallbackUrl("");
    setOAuthModeOverride("");
    setOAuthExtra({});
    setStartingAction(null);
    sessionConfigRef.current = null;
  }, [open, platform]);

  useEffect(() => {
    if (!activeOAuth || activeOAuth.status !== "pending") {
      sessionConfigRef.current = null;
      return;
    }
    if (!sessionConfigRef.current || sessionConfigRef.current.loginId !== activeOAuth.loginId) {
      sessionConfigRef.current = { loginId: activeOAuth.loginId, configKey };
    }
  }, [activeOAuth, configKey]);

  const hasCopyableActiveUrl = Boolean(
    activeOAuth &&
      activeOAuth.status === "pending" &&
      activeOAuth.authUrl &&
      activeOAuth.mode !== "qr" &&
      !activeOAuth.authUrl.startsWith("data:image/"),
  );
  const canReusePending =
    hasCopyableActiveUrl &&
    (!sessionConfigRef.current ||
      sessionConfigRef.current.loginId !== activeOAuth!.loginId ||
      sessionConfigRef.current.configKey === configKey);

  const authExtras = plugin?.renderImportAuthExtras?.({
    platform,
    partitionKey,
    onChangePartitionKey,
    oauthMode: oauthModeOverride,
    oauthExtra,
    onChangeOAuthMode: setOAuthModeOverride,
    onChangeOAuthExtra: (patch) => setOAuthExtra((prev) => ({ ...prev, ...patch })),
    onDone: onClose,
  });

  const mergedExtra = (overrides?: Record<string, unknown>): Record<string, unknown> | undefined => {
    const out: Record<string, unknown> = { ...oauthExtra, ...overrides };
    if (partitionKey) {
      out.variant = partitionKey;
      out.channel = partitionKey;
    }
    return Object.keys(out).length > 0 ? out : undefined;
  };

  const handleOpenOAuth = async () => {
    if (startingAction !== null) return;
    if (canReusePending && activeOAuth?.authUrl && !activeOAuth.builtinWindow) {
      onOpenExternal(activeOAuth.authUrl);
      return;
    }
    setStartingAction("open");
    try {
      const sess = await onStartOAuth(platform, effectiveMode, mergedExtra(), { autoOpenBrowser: true });
      if (sess?.loginId) {
        sessionConfigRef.current = { loginId: sess.loginId, configKey };
      }
    } finally {
      setStartingAction(null);
    }
  };

  const handleCopyAuthLink = async () => {
    if (startingAction !== null) return;
    if (canReusePending && activeOAuth?.authUrl) {
      onCopyText(activeOAuth.authUrl, "授权链接");
      return;
    }
    setStartingAction("copy");
    try {
      const sess = await onStartOAuth(
        platform,
        effectiveMode,
        mergedExtra({ useBuiltinWindow: false }),
        { autoOpenBrowser: false },
      );
      if (sess?.loginId) {
        sessionConfigRef.current = { loginId: sess.loginId, configKey };
      }
      if (sess?.authUrl && sess.mode !== "qr" && !sess.authUrl.startsWith("data:image/")) {
        onCopyText(sess.authUrl, "授权链接");
      }
    } finally {
      setStartingAction(null);
    }
  };

  return (
    <div className="flex flex-col gap-3">
      {authExtras}

      <div className="flex flex-wrap items-center gap-2">
        <MoteHaloButton
          variant="primary"
          disabled={startingAction !== null}
          icon={startingAction === "open" ? <Loader2 size={14} className="animate-spin" /> : <Globe size={14} />}
          onClick={() => void handleOpenOAuth()}
        >
          {plugin?.oauthButtonLabel ?? `打开 ${label} 浏览器授权`}
        </MoteHaloButton>
        {!isQrMode && (
          <MoteHaloButton
            variant="secondary"
            data-testid="oauth-copy-link-btn"
            disabled={startingAction !== null}
            icon={startingAction === "copy" ? <Loader2 size={14} className="animate-spin" /> : <Copy size={14} />}
            onClick={() => void handleCopyAuthLink()}
          >
            复制授权链接
          </MoteHaloButton>
        )}
        {activeOAuth && activeOAuth.status === "pending" && (
          <MoteHaloButton variant="ghost" onClick={() => void onCancelOAuth(activeOAuth.loginId)}>
            取消授权
          </MoteHaloButton>
        )}
      </div>

      {activeOAuth ? (
        <div
          className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {activeOAuth.status === "pending" && <Loader2 size={13} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />}
              {activeOAuth.status === "completed" && !activeOAuth.warning && <CheckCircle2 size={13} style={{ color: "var(--motehalo-success)" }} />}
              {activeOAuth.status === "completed" && activeOAuth.warning && <AlertTriangle size={13} style={{ color: "var(--motehalo-warning)" }} />}
              {activeOAuth.status === "failed" && <XCircle size={13} style={{ color: "var(--motehalo-danger)" }} />}
              {activeOAuth.status === "pending"
                ? activeOAuth.builtinWindow
                  ? "等待内置授权窗口完成登录..."
                  : "等待浏览器完成授权..."
                : activeOAuth.status === "completed"
                  ? activeOAuth.warning
                    ? "授权已同步，但账号当前受限"
                    : "授权成功，账号已同步"
                  : activeOAuth.error || "授权失败"}
            </span>
          </div>
          {activeOAuth.status === "pending" && activeOAuth.authUrl?.startsWith("data:image/") && (
            <div className="flex flex-col items-center gap-2 py-1">
              <img
                src={activeOAuth.authUrl}
                alt="扫码登录二维码"
                className="h-44 w-44 rounded-[10px] bg-white p-2 shadow-sm"
              />
            </div>
          )}
          {activeOAuth.status === "completed" && activeOAuth.warning && (
            <div
              data-testid="oauth-completed-warning"
              className="flex flex-col gap-2 rounded-[9px] px-3 py-2 text-[11px] leading-4"
              style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
            >
              <span>{activeOAuth.warning}</span>
              {activeOAuth.validationUrl && (
                <div className="flex flex-wrap items-center gap-2">
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    icon={<ExternalLink size={12} />}
                    onClick={() => onOpenExternal(activeOAuth.validationUrl!)}
                  >
                    去验证
                  </MoteHaloButton>
                  <MoteHaloButton
                    size="sm"
                    variant="ghost"
                    icon={<Copy size={12} />}
                    onClick={() => onCopyText(activeOAuth.validationUrl!, "验证链接（可粘贴到其他浏览器打开）")}
                  >
                    复制验证链接
                  </MoteHaloButton>
                </div>
              )}
            </div>
          )}
          {activeOAuth.userCode && (
            <div
              className="flex items-center justify-between rounded-[9px] px-3 py-2"
              style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            >
              <div>
                <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>一次性设备授权码</div>
                <div className="font-mono text-lg font-bold tracking-widest" style={{ color: "var(--motehalo-accent)" }}>
                  {activeOAuth.userCode}
                </div>
              </div>
              <MoteHaloButton size="sm" variant="soft" icon={<Copy size={12} />} onClick={() => onCopyText(activeOAuth.userCode!, "设备码")}>
                复制设备码
              </MoteHaloButton>
            </div>
          )}
          {activeOAuth.callbackHint && (
            <p className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-secondary)" }}>
              {activeOAuth.callbackHint}
            </p>
          )}
          {activeOAuth.status === "pending" &&
            (activeOAuth.mode === "browser" || activeOAuth.mode === "callback" || activeOAuth.mode === "webview") &&
            plugin?.supportsManualOAuthCallback !== false && (
              <div className="flex items-center gap-2 pt-1">
                <MoteHaloInput
                  value={callbackUrl}
                  onChange={(e) => setCallbackUrl(e.target.value)}
                  placeholder="若未自动回调，粘贴浏览器或客户端回调链接"
                />
                <MoteHaloButton
                  variant="secondary"
                  disabled={submitting || !callbackUrl.trim()}
                  onClick={async () => {
                    setSubmitting(true);
                    try {
                      const ok = await onSubmitOAuthCallback(platform, activeOAuth.loginId, callbackUrl.trim());
                      if (ok) onClose();
                    } finally {
                      setSubmitting(false);
                    }
                  }}
                >
                  提交
                </MoteHaloButton>
              </div>
            )}
        </div>
      ) : (
        <div
          className="rounded-[12px] p-3.5 text-xs leading-5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
        >
          点击上方按钮可在系统默认浏览器打开官方登录页，或直接复制授权链接粘贴到任意浏览器 / 独立配置文件中完成登录；所有 Token 直接与官方服务器交换并经本机 AES-256-GCM 加密存储，不经过任何第三方中转。
          {plugin?.oauthNote ? `（${plugin.oauthNote}）` : ""}
        </div>
      )}
    </div>
  );
};

export {
  ImportWizardTokenTab,
  detectEncryptedEnvelopeText,
  type ImportWizardTokenTabProps,
  type TokenImportOptions,
} from "./ImportWizardTokenTab";
