import "../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { AlertTriangle, Loader2, ShieldAlert } from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
  useAppLocale();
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
      title={t("codex:revproxy.risk.title")}
      subtitle={t("codex:revproxy.risk.subtitle")}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{
            backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 14%, transparent)",
            color: "var(--motehalo-danger-text)",
          }}
        >
          <ShieldAlert size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteHaloButton size="sm" variant="secondary" onClick={onCancel} disabled={busy}>
            {t("codex:revproxy.risk.cancel")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="danger"
            data-testid="codex-revproxy-risk-confirm"
            disabled={!acknowledged || busy}
            icon={busy ? <Loader2 size={12} className="animate-spin" /> : undefined}
            onClick={onConfirm}
          >
            {launchCodex ? t("codex:revproxy.risk.confirmLaunch") : t("codex:revproxy.risk.confirmOnly")}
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
          <AlertTriangle size={16} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-danger-text)" }} />
          <div style={{ color: "var(--motehalo-text-primary)" }}>
            <div className="font-semibold">{t("codex:revproxy.risk.disclaimerTitle")}</div>
            <p className="mt-1" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:revproxy.risk.disclaimerP1")}<strong>{poolHealthyCount}</strong>{t("codex:revproxy.risk.disclaimerP2")}{" "}
              <code>CLIProxyAPI</code>{t("codex:revproxy.risk.disclaimerP3")}<code>127.0.0.1:{port}</code>{t("codex:revproxy.risk.disclaimerP4")}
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
            <strong style={{ color: "var(--motehalo-text-primary)" }}>{t("codex:revproxy.risk.item1Title")}</strong>
            {t("codex:revproxy.risk.item1Body")}
          </li>
          {serviceOnly ? (
            <li>{t("codex:revproxy.risk.serviceOnlyItem")}</li>
          ) : (
            <li>
              <strong style={{ color: "var(--motehalo-text-primary)" }}>{t("codex:revproxy.risk.item2Title")}</strong>
              {t("codex:revproxy.risk.item2Pre")}<code>auth.json</code>{t("codex:revproxy.risk.item2Mid")}
              {boundOAuthEmail ? (
                <>
                  {t("codex:revproxy.risk.item2OpenParen")}<code>{maskIdentity(boundOAuthEmail, privacyMode)}</code>{t("codex:revproxy.risk.item2CloseParen")}
                </>
              ) : null}
              {t("codex:revproxy.risk.item2Sep")}<code>config.toml</code>{t("codex:revproxy.risk.item2Post")}
            </li>
          )}
          <li>
            <strong style={{ color: "var(--motehalo-text-primary)" }}>{t("codex:revproxy.risk.item3Title")}</strong>
            {t("codex:revproxy.risk.item3Body")}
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
            {t("codex:revproxy.risk.ackText")}
          </span>
        </label>
      </div>
    </MoteHaloDialogFrame>
  );
};
