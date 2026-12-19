import React from "react";
import { Copy, Edit3, Fingerprint, Globe, KeyRound, Tag } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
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
    return { modeText: "继承平台 / 全局设置", detailText: "未单独覆写", guardText: "--" };
  }
  if (binding.mode === "direct") {
    return { modeText: "强制直连（绕过代理）", detailText: "直连本机网络", guardText: "--" };
  }
  const guards = [
    binding.failClosed ? "Fail-Closed" : "",
    binding.strictDnsGuard ? "DNS 防泄漏" : "",
    binding.webrtcLeakGuard ? "WebRTC 防护" : "",
  ].filter(Boolean);
  if (binding.mode === "profile") {
    const matched = profiles.find((p) => p.id === binding.profileId);
    const detail = matched
      ? `${matched.name} (${matched.scheme}://${matched.host}:${matched.port})`
      : binding.profileId || "未指定配置";
    return {
      modeText: "独立代理配置",
      detailText: binding.expectedCountry ? `${detail} · 预期 ${binding.expectedCountry}` : detail,
      guardText: guards.length > 0 ? guards.join(" / ") : "默认",
    };
  }
  return {
    modeText: "自定义代理地址",
    detailText: binding.customUrlRedacted || binding.customUrl || "已配置",
    guardText: guards.length > 0 ? guards.join(" / ") : "默认",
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
            <span>账号档案与归属</span>
          </div>
          <div className="flex items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<Copy size={12} />}
              onClick={() => onCopyText(account.id, "内部账号 ID")}
            >
              复制 ID
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="secondary" icon={<Edit3 size={12} />} onClick={onOpenEdit}>
              编辑资料
            </MoteHaloButton>
          </div>
        </div>
        <div className="flex flex-col gap-1.5">
          <DetailMetaRow label="账号标识" value={maskIdentity(rawIdentity, privacyMode)} />
          <DetailMetaRow label="显示名称" value={account.displayName ? maskIdentity(account.displayName, privacyMode) : undefined} />
          <DetailMetaRow label="内部 ID" value={account.id} />
          <DetailMetaRow label="账号分组" value={groupName || "未分组"} />
          <DetailMetaRow label="分区" value={account.projection.partitionLabel || account.partitionKey} />
          <DetailMetaRow label="账号状态" value={account.status || "active"} />
          <DetailMetaRow label="排序优先级" value={String(account.priority)} />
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
          {account.notes ? account.notes : "暂无备注（点击右上角「编辑资料」补充购买渠道、用途或风控说明）"}
        </div>
      </section>

      {/* 网络代理与设备指纹隔离 */}
      <section
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          <Globe size={13} />
          <span>代理与设备指纹隔离</span>
        </div>
        <div className="flex flex-col gap-1.5">
          <DetailMetaRow label="代理模式" value={proxyInfo.modeText} />
          <DetailMetaRow label="绑定节点" value={proxyInfo.detailText} />
          <DetailMetaRow label="隔离防护" value={proxyInfo.guardText} />
          <DetailMetaRow
            label="设备指纹"
            value={fpProfile ? fpProfile.name : fingerprintId ? fingerprintId : "未绑定（使用宿主默认指纹）"}
          />
          <DetailMetaRow
            label="本地凭据"
            value={account.hasCredentials ? "已 AES-256-GCM 加密存储" : "缺失（需重新登录或导入）"}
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
          <span>生命周期时间戳</span>
        </div>
        <div className="grid grid-cols-2 gap-x-6 gap-y-1.5">
          <DetailMetaRow label="首次导入" value={formatFullDateTime(account.createdAt)} />
          <DetailMetaRow label="最近刷新" value={formatFullDateTime(account.lastRefreshedAt)} />
          <DetailMetaRow label="最近切号" value={formatFullDateTime(account.lastSwitchedAt)} />
          <DetailMetaRow label="最近使用" value={formatFullDateTime(account.lastUsedAt)} />
        </div>
        {fpProfile?.machineId && (
          <div className="flex items-center gap-1.5 pt-1 font-mono text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Fingerprint size={11} />
            <span className="truncate">Machine ID: {fpProfile.machineId}</span>
          </div>
        )}
      </section>
    </div>
  );
};
