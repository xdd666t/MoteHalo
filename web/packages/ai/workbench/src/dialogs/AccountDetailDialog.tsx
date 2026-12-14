import React from "react";
import { Copy, Edit3 } from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame } from "@mote/core-design-system";
import {
  formatShortDateTime,
  getAIPlatformPlugin,
  maskIdentity,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";

import { DetailMetaRow } from "../cards/DetailMetaRow";
export { DetailMetaRow };

export interface AccountDetailDialogProps {
  readonly open?: boolean;
  readonly account: PublicAccountEnvelope | null | undefined;
  readonly section?: "all" | "models";
  readonly groupName?: string;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onClose: () => void;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenExternal: (url: string) => void;
  readonly onOpenEdit: () => void;
}

function renderFallbackDetailBody(account: PublicAccountEnvelope, privacyMode: boolean): React.ReactNode {
  const proj = account.projection;
  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            {maskIdentity(proj.title || account.identity || account.id, privacyMode)}
          </span>
          {proj.planLabel && <MoteBadge tone="accent">{proj.planLabel}</MoteBadge>}
        </div>
        {proj.subtitle && (
          <div className="text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
            {maskIdentity(proj.subtitle, privacyMode)}
          </div>
        )}
        {(proj.quotaChips?.length ?? 0) > 0 && (
          <div className="grid grid-cols-2 gap-2 pt-1">
            {(proj.quotaChips ?? []).map((m, idx) => (
              <div
                key={m.key ?? `${m.label}-${idx}`}
                className="flex flex-col gap-1 rounded-[10px] px-2.5 py-2"
                style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
              >
                <div className="flex items-center justify-between text-[11px]">
                  <span style={{ color: "var(--mote-text-secondary)" }}>{m.label}</span>
                  <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
                    {m.valueText || `${Math.round(m.percentage)}%`}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full" style={{ backgroundColor: "var(--mote-border)" }}>
                  <div
                    className="h-full rounded-full"
                    style={{
                      width: `${Math.max(0, Math.min(100, m.percentage))}%`,
                      backgroundColor:
                        m.tone === "danger"
                          ? "var(--mote-danger)"
                          : m.tone === "warning"
                            ? "var(--mote-warning)"
                            : "var(--mote-success)",
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {proj.statusWarning && (
        <div
          className="rounded-[10px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--mote-warning-soft)",
            color: "var(--mote-warning)",
            border: "1px solid var(--mote-warning)",
          }}
        >
          {proj.statusWarning}
        </div>
      )}

      {account.notes && (
        <div
          className="rounded-[10px] px-3 py-2 text-[11px]"
          style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-secondary)" }}
        >
          备注：{account.notes}
        </div>
      )}

      {(account.tags?.length ?? 0) > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {(account.tags ?? []).map((t) => (
            <MoteBadge key={t} tone="neutral">
              #{t}
            </MoteBadge>
          ))}
        </div>
      )}

      <div className="text-[11px] font-mono" style={{ color: "var(--mote-text-tertiary)" }}>
        更新于 {formatShortDateTime(account.lastRefreshedAt || account.lastUsedAt || account.createdAt)}
      </div>
    </div>
  );
}

export const AccountDetailDialog: React.FC<AccountDetailDialogProps> = ({
  open,
  account,
  section = "all",
  groupName,
  privacyMode,
  nowMs,
  onClose,
  onCopyText,
  onOpenExternal,
  onOpenEdit,
}) => {
  const isOpen = open ?? Boolean(account);
  const plugin = account ? getAIPlatformPlugin(account.platform) : undefined;
  const title = account
    ? plugin?.getDetailTitle
      ? plugin.getDetailTitle(section)
      : `${plugin?.displayName ?? account.platform} 账号详情`
    : "账号详情";

  const identity = account ? account.projection.title || account.identity || account.id : "";

  return (
    <MoteDialogFrame
      open={Boolean(isOpen && account)}
      onClose={onClose}
      title={title}
      subtitle={
        account
          ? `${maskIdentity(identity, privacyMode)}${groupName ? ` · ${groupName}` : ""}`
          : undefined
      }
      size="md"
      fixedHeight="520px"
      footer={
        <>
          <MoteButton
            variant="secondary"
            icon={<Copy size={13} />}
            onClick={() => onCopyText(identity, "账号标识")}
          >
            复制账号
          </MoteButton>
          <MoteButton variant="primary" icon={<Edit3 size={13} />} onClick={onOpenEdit}>
            编辑资料
          </MoteButton>
        </>
      }
    >
      {account
        ? plugin?.renderDetailBody
          ? plugin.renderDetailBody({
              account,
              section,
              privacyMode,
              nowMs,
              onCopyText,
              onOpenExternal,
            })
          : plugin?.renderDetailSections
            ? plugin.renderDetailSections(account)
            : renderFallbackDetailBody(account, privacyMode)
        : null}
    </MoteDialogFrame>
  );
};
