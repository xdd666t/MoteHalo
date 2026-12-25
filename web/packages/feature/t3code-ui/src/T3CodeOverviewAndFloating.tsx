import "./locales/zh-CN";
import React, { useState } from "react";
import { Layers, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  maskIdentity,
  planBadgeTone,
  type PlatformOverviewBodyContext,
  type PlatformToolbarRenderContext,
} from "@motehalo/ai-sdk";
import { T3CodeProviderBindingsModal } from "./T3CodeProviderBindingsPanel";
import type { T3CodePayload, T3CodeQuota, T3CodeSettings } from "./types";

export const ActiveT3CodeSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<T3CodePayload, T3CodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase();

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(p.name || p.email || account.identity, privacyMode)}
        </span>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {q?.totalProviders
          ? t("t3code:overview.providerBindingValue", { bound: q.boundProviders ?? 0, total: q.totalProviders })
          : t("t3code:overview.sessionReadyFull")}
      </div>
    </div>
  );
};

export const FloatingT3CodeBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<T3CodePayload, T3CodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase();

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.name || p.email || account.identity, privacyMode)}
          </span>
          {refreshing && (
            <Loader2 size={12} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {q?.totalProviders
          ? t("t3code:overview.floatingProviderValue", { bound: q.boundProviders ?? 0, total: q.totalProviders })
          : t("t3code:overview.sessionReady")}
      </div>
    </>
  );
};

export const T3CodeToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<T3CodePayload, T3CodeQuota, T3CodeSettings>;
}> = () => {
  useAppLocale();
  const [modalOpen, setModalOpen] = useState(false); // @ephemeral-state: Provider 绑定弹窗开关
  return (
    <>
      <MoteHaloButton
        size="sm"
        variant="secondary"
        data-testid="t3code-provider-bindings-btn"
        onClick={() => setModalOpen(true)}
      >
        <Layers size={13} />
        {t("t3code:overview.toolbarBtn")}
      </MoteHaloButton>
      <T3CodeProviderBindingsModal open={modalOpen} onClose={() => setModalOpen(false)} />
    </>
  );
};
