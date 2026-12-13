import React, { useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  ExternalLink,
  Globe,
  KeyRound,
  Loader2,
  XCircle,
} from "lucide-react";
import { MoteButton, MoteInput } from "@mote/core-design-system";
import { getAIPlatformPlugin, type OAuthSessionView } from "@mote/ai-sdk";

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
  const [callbackUrl, setCallbackUrl] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [oauthModeOverride, setOAuthModeOverride] = useState("");
  const [oauthExtra, setOAuthExtra] = useState<Record<string, unknown>>({});

  const plugin = getAIPlatformPlugin(platform);
  const label = plugin?.displayName ?? platform;

  useEffect(() => {
    if (!open) return;
    setCallbackUrl("");
    setOAuthModeOverride("");
    setOAuthExtra({});
  }, [open, platform]);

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

  const mergedExtra = (): Record<string, unknown> | undefined => {
    const out: Record<string, unknown> = { ...oauthExtra };
    if (partitionKey) {
      out.variant = partitionKey;
      out.channel = partitionKey;
    }
    return Object.keys(out).length > 0 ? out : undefined;
  };

  return (
    <div className="flex flex-col gap-3">
      {authExtras}

      <div className="flex flex-wrap items-center gap-2">
        <MoteButton
          variant="primary"
          icon={<Globe size={14} />}
          onClick={() => {
            void onStartOAuth(platform, oauthModeOverride || "browser", mergedExtra());
          }}
        >
          {plugin?.oauthButtonLabel ?? `打开 ${label} 浏览器授权`}
        </MoteButton>
        {plugin?.supportsDeviceOAuth && (
          <MoteButton
            variant="secondary"
            icon={<KeyRound size={14} />}
            onClick={() => {
              void onStartOAuth(platform, "device", mergedExtra());
            }}
          >
            使用设备码登录
          </MoteButton>
        )}
        {activeOAuth && activeOAuth.status === "pending" && (
          <MoteButton variant="ghost" onClick={() => void onCancelOAuth(activeOAuth.loginId)}>
            取消授权
          </MoteButton>
        )}
      </div>

      {activeOAuth ? (
        <div
          className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
          style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              {activeOAuth.status === "pending" && <Loader2 size={13} className="animate-spin" style={{ color: "var(--mote-accent)" }} />}
              {activeOAuth.status === "completed" && !activeOAuth.warning && <CheckCircle2 size={13} style={{ color: "var(--mote-success)" }} />}
              {activeOAuth.status === "completed" && activeOAuth.warning && <AlertTriangle size={13} style={{ color: "var(--mote-warning)" }} />}
              {activeOAuth.status === "failed" && <XCircle size={13} style={{ color: "var(--mote-danger)" }} />}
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
            {activeOAuth.status !== "completed" && activeOAuth.authUrl && !activeOAuth.authUrl.startsWith("data:image/") && (
              <div className="flex items-center gap-1.5">
                <MoteButton size="sm" variant="ghost" icon={<ExternalLink size={12} />} onClick={() => onOpenExternal(activeOAuth.authUrl)}>
                  {activeOAuth.builtinWindow ? "外部浏览器打开" : "重开链接"}
                </MoteButton>
                <MoteButton size="sm" variant="ghost" icon={<Copy size={12} />} onClick={() => onCopyText(activeOAuth.authUrl, "授权链接")}>
                  复制
                </MoteButton>
              </div>
            )}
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
              style={{ backgroundColor: "var(--mote-warning-soft)", color: "var(--mote-warning)" }}
            >
              <span>{activeOAuth.warning}</span>
              {activeOAuth.validationUrl && (
                <div className="flex flex-wrap items-center gap-2">
                  <MoteButton
                    size="sm"
                    variant="secondary"
                    icon={<ExternalLink size={12} />}
                    onClick={() => onOpenExternal(activeOAuth.validationUrl!)}
                  >
                    去验证
                  </MoteButton>
                  <MoteButton
                    size="sm"
                    variant="ghost"
                    icon={<Copy size={12} />}
                    onClick={() => onCopyText(activeOAuth.validationUrl!, "验证链接（可粘贴到其他浏览器打开）")}
                  >
                    复制验证链接
                  </MoteButton>
                </div>
              )}
            </div>
          )}
          {activeOAuth.userCode && (
            <div
              className="flex items-center justify-between rounded-[9px] px-3 py-2"
              style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
            >
              <div>
                <div className="text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>一次性设备授权码</div>
                <div className="font-mono text-lg font-bold tracking-widest" style={{ color: "var(--mote-accent)" }}>
                  {activeOAuth.userCode}
                </div>
              </div>
              <MoteButton size="sm" variant="soft" icon={<Copy size={12} />} onClick={() => onCopyText(activeOAuth.userCode!, "设备码")}>
                复制设备码
              </MoteButton>
            </div>
          )}
          {activeOAuth.callbackHint && (
            <p className="text-[11px] leading-4" style={{ color: "var(--mote-text-secondary)" }}>
              {activeOAuth.callbackHint}
            </p>
          )}
          {activeOAuth.status === "pending" &&
            (activeOAuth.mode === "browser" || activeOAuth.mode === "callback" || activeOAuth.mode === "webview") &&
            plugin?.supportsManualOAuthCallback !== false && (
              <div className="flex items-center gap-2 pt-1">
                <MoteInput
                  value={callbackUrl}
                  onChange={(e) => setCallbackUrl(e.target.value)}
                  placeholder="若未自动回调，粘贴浏览器或客户端回调链接"
                />
                <MoteButton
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
                </MoteButton>
              </div>
            )}
        </div>
      ) : (
        <div
          className="rounded-[12px] p-3.5 text-xs leading-5"
          style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-secondary)" }}
        >
          点击上方按钮将在系统默认浏览器打开官方登录页，所有 Token 直接与官方服务器交换并经本机 AES-256-GCM 加密存储，不经过任何第三方中转。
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
