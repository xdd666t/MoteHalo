import React, { useEffect, useState } from "react";
import { AlertTriangle, Loader2, ShieldAlert } from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame } from "@motehalo/core-design-system";
import { maskIdentity } from "@motehalo/ai-sdk";

export interface CodexRevProxyRiskModalProps {
  readonly open: boolean;
  readonly serviceOnly?: boolean;
  readonly launchCodex: boolean;
  readonly poolHealthyCount: number;
  readonly port: number;
  readonly boundOAuthEmail?: string;
  readonly privacyMode?: boolean;
  readonly busy: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}

export const CodexRevProxyRiskModal: React.FC<CodexRevProxyRiskModalProps> = ({
  open,
  launchCodex,
  serviceOnly,
  poolHealthyCount,
  port,
  boundOAuthEmail,
  privacyMode = false,
  busy,
  onCancel,
  onConfirm,
}) => {
  // @ephemeral-state: 危险操作二次确认勾选，禁止持久化
  const [acknowledged, setAcknowledged] = useState(false);

  useEffect(() => {
    if (!open) {
      setAcknowledged(false);
    }
  }, [open]);

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onCancel}
      tier="confirm"
      size="sm"
      maxWidth="500px"
      testId="codex-revproxy-risk-modal"
      title="开启 Codex 本地反代风险告知"
      subtitle="第三方开源反代转发存在账号风控风险，请仔细阅读后再决定"
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{
            backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 14%, transparent)",
            color: "var(--motehalo-danger)",
          }}
        >
          <ShieldAlert size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteHaloButton size="sm" variant="secondary" onClick={onCancel} disabled={busy}>
            暂不开启
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="danger"
            data-testid="codex-revproxy-risk-confirm"
            disabled={!acknowledged || busy}
            icon={busy ? <Loader2 size={12} className="animate-spin" /> : undefined}
            onClick={onConfirm}
          >
            {launchCodex ? "我已知晓后果，启动并打开 Codex" : "我已知晓后果，确认开启反代"}
          </MoteHaloButton>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs leading-relaxed">
        <div
          className="flex items-start gap-2.5 rounded-[12px] p-3"
          style={{
            backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 8%, var(--motehalo-surface-subtle))",
            border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, var(--motehalo-border))",
          }}
        >
          <AlertTriangle size={16} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-danger)" }} />
          <div style={{ color: "var(--motehalo-text-primary)" }}>
            <div className="font-semibold">免责声明与风险边界（后果自负）</div>
            <p className="mt-1" style={{ color: "var(--motehalo-text-secondary)" }}>
              本次将仅使用你在白名单中手动勾选的 <strong>{poolHealthyCount}</strong> 个健康 Codex 账号，通过独立开源子进程{" "}
              <code>CLIProxyAPI</code> 监听本机回环 <code>127.0.0.1:{port}</code> 进行转发。
            </p>
          </div>
        </div>

        <ul
          className="flex flex-col gap-2 rounded-[12px] p-3.5"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          <li>
            <strong style={{ color: "var(--motehalo-text-primary)" }}>1. 账号风控与封禁风险：</strong>
            反代聚合属于非官方客户端直连行为，高频调度、多号切换或上游风控升级可能触发限流（429）、模型降智、授权撤销甚至封号。
          </li>
          {serviceOnly ? (
            <li>仅启动本地服务，保留 Codex 当前登录与连接方式。</li>
          ) : (
            <li>
              <strong style={{ color: "var(--motehalo-text-primary)" }}>2. 双轨配置与 OAuth 绑定：</strong>
              开启后会自动留存加密快照，<code>auth.json</code> 保留绑定 OAuth 身份
              {boundOAuthEmail ? (
                <>
                  （<code>{maskIdentity(boundOAuthEmail, privacyMode)}</code>）
                </>
              ) : null}
              ，<code>config.toml</code> 将推理路由指向本地反代端口；停止反代或切回普通单号时会自动恢复官方直连。
            </li>
          )}
          <li>
            <strong style={{ color: "var(--motehalo-text-primary)" }}>3. 责任归属：</strong>
            MoteHalo 仅做本地受管进程与配置联动，不对上游服务稳定性或账号处罚承担责任，开启即表示由你本人自行承担全部风险与后果。
          </li>
        </ul>

        <label
          data-testid="codex-revproxy-risk-checkbox-label"
          className="flex cursor-pointer items-start gap-2.5 rounded-[10px] px-3 py-2.5 transition-colors select-none"
          style={{
            backgroundColor: acknowledged
              ? "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))"
              : "var(--motehalo-surface)",
            border: acknowledged
              ? "1px solid color-mix(in srgb, var(--motehalo-danger) 45%, var(--motehalo-border))"
              : "1px solid var(--motehalo-border)",
          }}
        >
          <input
            type="checkbox"
            data-testid="codex-revproxy-risk-checkbox"
            checked={acknowledged}
            onChange={(e) => setAcknowledged(e.target.checked)}
            className="mt-0.5 h-3.5 w-3.5 shrink-0 cursor-pointer accent-[var(--motehalo-danger)]"
          />
          <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            我已完整阅读并理解上述风险，确认仅使用自选白名单账号开启本地反代，一切后果自负。
          </span>
        </label>
      </div>
    </MoteHaloDialogFrame>
  );
};
