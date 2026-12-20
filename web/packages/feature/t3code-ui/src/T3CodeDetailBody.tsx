import "./locales/zh-CN";
import React from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  maskIdentity,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import type { T3CodePayload, T3CodeQuota } from "./types";

export const T3CodeDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<T3CodePayload, T3CodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div
        className="grid grid-cols-2 gap-2 rounded-[10px] p-3"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("t3code:detail.identity")}
          </div>
          <div className="mt-0.5 truncate font-mono">
            {maskIdentity(p.email || p.name || account.identity, privacyMode)}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            Clerk User ID
          </div>
          <div className="mt-0.5 truncate font-mono">{p.userId || "--"}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            Session ID
          </div>
          <div className="mt-0.5 truncate font-mono">{p.sessionId || "--"}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("t3code:detail.jwtExpires")}
          </div>
          <div className="mt-0.5 font-mono">{p.expiresAt ? formatShortDateTime(p.expiresAt) : t("t3code:detail.unknown")}</div>
        </div>
        <div className="col-span-2">
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("t3code:detail.providerSlots")}
          </div>
          <div className="mt-0.5 font-semibold">
            {q?.totalProviders ? `${q.boundProviders ?? 0} / ${q.totalProviders}` : t("t3code:detail.manageInToolbarHint")}
          </div>
        </div>
        {p.stateDir ? (
          <div className="col-span-2">
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("t3code:detail.dataDir")}
            </div>
            <div className="mt-0.5 break-all font-mono text-[11px]">{p.stateDir}</div>
          </div>
        ) : null}
      </div>
    </div>
  );
};
