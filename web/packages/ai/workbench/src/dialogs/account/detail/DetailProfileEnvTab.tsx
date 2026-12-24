import React from "react";
import { Copy, Edit3, Fingerprint, Globe, KeyRound, Tag } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  maskIdentity,
  type DeviceFingerprintProfile,
  type ProxyBindingConfig,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "../../../cards/DetailMetaRow";
import { formatFullDateTime } from "./riskHelpers";

export interface DetailProfileEnvTabProps {
  readonly account: PublicAccountEnvelope;
  readonly groupName?: string;
  readonly privacyMode: boolean;
  readonly proxyBinding?: ProxyBindingConfig;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fingerprintId?: string;
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenEdit: () => void;
}

function describeProxyBinding(
  binding: ProxyBindingConfig | undefined,
  profiles: readonly ProxyProfileView[],
): { readonly modeText: string; readonly detailText: string; readonly guardText: string } {
  if (!binding || !binding.mode || binding.mode === "inherit") {
    return {
      modeText: t("aiWorkbench:detail.proxyModeInherit"),
      detailText: t("aiWorkbench:detail.proxyDetailInherit"),
      guardText: "--",
    };
  }
  if (binding.mode === "direct") {
    return {
      modeText: t("aiWorkbench:detail.proxyModeDirect"),
      detailText: t("aiWorkbench:detail.proxyDetailDirect"),
      guardText: "--",
    };
  }
  const guards = [
    binding.failClosed ? "Fail-Closed" : "",
    binding.strictDnsGuard ? t("aiWorkbench:detail.proxyGuardDns") : "",
    binding.webrtcLeakGuard ? t("aiWorkbench:detail.proxyGuardWebRtc") : "",
  ].filter(Boolean);
  if (binding.mode === "profile") {
    const matched = profiles.find((p) => p.id === binding.profileId);
    const detail = matched
      ? `${matched.name} (${matched.scheme}://${matched.host}:${matched.port})`
      : binding.profileId || t("aiWorkbench:detail.proxyUnsetProfile");
    return {
      modeText: t("aiWorkbench:detail.proxyModeProfile"),
      detailText: binding.expectedCountry
        ? `${detail}${t("aiWorkbench:detail.proxyExpectedSuffix", { country: binding.expectedCountry })}`
        : detail,
      guardText: guards.length > 0 ? guards.join(" / ") : t("aiWorkbench:detail.proxyGuardDefault"),
    };
  }
  return {
    modeText: t("aiWorkbench:detail.proxyModeCustom"),
    detailText: binding.customUrlRedacted || binding.customUrl || t("aiWorkbench:detail.proxyConfiguredFallback"),
    guardText: guards.length > 0 ? guards.join(" / ") : t("aiWorkbench:detail.proxyGuardDefault"),
  };
}

export const DetailProfileEnvTab: React.FC<DetailProfileEnvTabProps> = ({
  account,
  groupName,
  privacyMode,
  proxyBinding,
  proxyProfiles,
  fingerprintId,
  fingerprintProfiles,
  onCopyText,
  onOpenEdit,
}) => {
  useAppLocale();
  const rawIdentity = account.identity || account.projection.title || account.id;
  const proxyInfo = describeProxyBinding(proxyBinding, proxyProfiles);
  const fpProfile = fingerprintId
    ? fingerprintProfiles.find((f) => f.id === fingerprintId)
    : undefined;

  return (
    <div className="flex flex-col gap-3.5" data-testid="account-detail-panel-profile">
      {/* 账号归属与资料 */}
      <section
        className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <Tag size={13} />
            <span>{t("aiWorkbench:detail.profileSectionTitle")}</span>
          </div>
          <div className="flex items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<Copy size={12} />}
              onClick={() => onCopyText(account.id, t("aiWorkbench:detail.copyIdLabel"))}
            >
              {t("aiWorkbench:detail.copyIdBtn")}
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="secondary" icon={<Edit3 size={12} />} onClick={onOpenEdit}>
              {t("aiWorkbench:detail.editProfileBtn")}
            </MoteHaloButton>
          </div>
        </div>
        <div className="flex flex-col gap-1.5">
          <DetailMetaRow label={t("aiWorkbench:detail.rowIdentity")} value={maskIdentity(rawIdentity, privacyMode)} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowDisplayName")} value={account.displayName ? maskIdentity(account.displayName, privacyMode) : undefined} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowInternalId")} value={account.id} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowGroup")} value={groupName || t("aiWorkbench:detail.ungrouped")} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowPartition")} value={account.projection.partitionLabel || account.partitionKey} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowStatus")} value={account.status || "active"} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowPriority")} value={String(account.priority)} />
        </div>
        {(account.tags?.length ?? 0) > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 pt-1">
            {(account.tags ?? []).map((t) => (
              <MoteHaloBadge key={t} tone="neutral">
                #{t}
              </MoteHaloBadge>
            ))}
          </div>
        )}
        <div
          className="rounded-[9px] px-3 py-2 text-xs leading-5"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            color: account.notes ? "var(--motehalo-text-primary)" : "var(--motehalo-text-tertiary)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          {account.notes ? account.notes : t("aiWorkbench:detail.notesEmpty")}
        </div>
      </section>

      {/* 网络代理与设备指纹隔离 */}
      <section
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          <Globe size={13} />
          <span>{t("aiWorkbench:detail.netSectionTitle")}</span>
        </div>
        <div className="flex flex-col gap-1.5">
          <DetailMetaRow label={t("aiWorkbench:detail.rowProxyMode")} value={proxyInfo.modeText} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowProxyNode")} value={proxyInfo.detailText} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowGuards")} value={proxyInfo.guardText} />
          <DetailMetaRow
            label={t("aiWorkbench:detail.rowFp")}
            value={fpProfile ? fpProfile.name : fingerprintId ? fingerprintId : t("aiWorkbench:detail.fpUnbound")}
          />
          <DetailMetaRow
            label={t("aiWorkbench:detail.rowLocalCred")}
            value={account.hasCredentials ? t("aiWorkbench:detail.credEncrypted") : t("aiWorkbench:detail.credMissing")}
          />
        </div>
      </section>

      {/* 生命周期时间戳 */}
      <section
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          <KeyRound size={13} />
          <span>{t("aiWorkbench:detail.lifecycleTitle")}</span>
        </div>
        <div className="grid grid-cols-2 gap-x-6 gap-y-1.5">
          <DetailMetaRow label={t("aiWorkbench:detail.rowCreatedAt")} value={formatFullDateTime(account.createdAt)} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowLastRefreshed")} value={formatFullDateTime(account.lastRefreshedAt)} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowLastSwitched")} value={formatFullDateTime(account.lastSwitchedAt)} />
          <DetailMetaRow label={t("aiWorkbench:detail.rowLastUsed")} value={formatFullDateTime(account.lastUsedAt)} />
        </div>
        {fpProfile?.machineId && (
          <div className="flex items-center gap-1.5 pt-1 font-mono text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Fingerprint size={11} />
            <span className="truncate">Machine ID: {fpProfile.machineId}</span>
          </div>
        )}
      </section>
    </div>
  );
};
