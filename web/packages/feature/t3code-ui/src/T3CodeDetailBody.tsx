import React from "react";
import {
  formatShortDateTime,
  maskIdentity,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import type { T3CodePayload, T3CodeQuota } from "./types";

export const T3CodeDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<T3CodePayload, T3CodeQuota>;
}> = ({ ctx }) => {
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
            账号标识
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
            JWT 过期时间
          </div>
          <div className="mt-0.5 font-mono">{p.expiresAt ? formatShortDateTime(p.expiresAt) : "未知"}</div>
        </div>
        <div className="col-span-2">
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            已绑定 Provider 槽位
          </div>
          <div className="mt-0.5 font-semibold">
            {q?.totalProviders ? `${q.boundProviders ?? 0} / ${q.totalProviders}` : "请在工具栏「Provider 绑定」中管理"}
          </div>
        </div>
        {p.stateDir ? (
          <div className="col-span-2">
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              数据目录
            </div>
            <div className="mt-0.5 break-all font-mono text-[11px]">{p.stateDir}</div>
          </div>
        ) : null}
      </div>
    </div>
  );
};
