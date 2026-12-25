import React, { useState } from "react";
import {
  Activity,
  CheckCircle2,
  Fingerprint,
  Globe,
  Loader2,
  Plus,
  Sparkles,
  XCircle,
} from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloSelect, MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  DeviceFingerprintProfile,
  ProxyBindingConfig,
  ProxyProbeResult,
  ProxyProfileView,
} from "@motehalo/ai-sdk";

type AccountProxyMode = "inherit" | "direct" | "profile" | "custom";

export interface AccountProxyDraft {
  readonly mode: AccountProxyMode;
  readonly profileId: string;
  readonly customUrl: string;
  readonly customUrlRedacted: string;
  readonly expectedCountry: string;
  readonly bypassList: string;
  readonly failClosed: boolean;
  readonly strictDnsGuard: boolean;
  readonly webrtcLeakGuard: boolean;
}

export function proxyDraftFromConfig(cfg?: ProxyBindingConfig): AccountProxyDraft {
  const mode: AccountProxyMode =
    cfg?.mode === "direct" || cfg?.mode === "profile" || cfg?.mode === "custom"
      ? cfg.mode
      : "inherit";
  return {
    mode,
    profileId: cfg?.profileId ?? "",
    customUrl: "",
    customUrlRedacted: cfg?.customUrlRedacted ?? "",
    expectedCountry: cfg?.expectedCountry ?? "",
    bypassList: cfg?.bypassList ?? "",
    failClosed: Boolean(cfg?.failClosed),
    strictDnsGuard: Boolean(cfg?.strictDnsGuard),
    webrtcLeakGuard: Boolean(cfg?.webrtcLeakGuard),
  };
}

export function proxyConfigFromDraft(draft: AccountProxyDraft): ProxyBindingConfig {
  if (draft.mode === "inherit" || draft.mode === "direct") {
    return { mode: draft.mode };
  }
  const base: ProxyBindingConfig = {
    mode: draft.mode,
    expectedCountry: draft.expectedCountry.trim().toUpperCase(),
    bypassList: draft.bypassList.trim(),
    failClosed: draft.failClosed,
    strictDnsGuard: draft.strictDnsGuard,
    webrtcLeakGuard: draft.webrtcLeakGuard,
  };
  if (draft.mode === "profile") {
    return { ...base, profileId: draft.profileId.trim() };
  }
  return {
    ...base,
    customUrl: draft.customUrl.trim(),
    customUrlRedacted: draft.customUrlRedacted || undefined,
  };
}

export function areProxyDraftsEqual(a: AccountProxyDraft, b: AccountProxyDraft): boolean {
  if (a.mode !== b.mode) return false;
  if (a.mode === "inherit" || a.mode === "direct") return true;
  if (a.mode === "profile" && a.profileId.trim() !== b.profileId.trim()) return false;
  if (a.mode === "custom" && a.customUrl.trim() !== b.customUrl.trim()) return false;
  return (
    a.expectedCountry.trim().toUpperCase() === b.expectedCountry.trim().toUpperCase() &&
    a.bypassList.trim() === b.bypassList.trim() &&
    a.failClosed === b.failClosed &&
    a.strictDnsGuard === b.strictDnsGuard &&
    a.webrtcLeakGuard === b.webrtcLeakGuard
  );
}

export function validateProxyDraft(draft: AccountProxyDraft): string | null {
  if (draft.mode === "profile" && !draft.profileId.trim()) {
    return t("aiWorkbench:meta.errSelectProxy");
  }
  if (draft.mode === "custom" && !draft.customUrl.trim() && !draft.customUrlRedacted) {
    return t("aiWorkbench:meta.errCustomProxy");
  }
  return null;
}

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

const fpSourceLabelKey: Readonly<Record<DeviceFingerprintProfile["source"], string>> = {
  generated: "aiWorkbench:meta.fpSourceGenerated",
  captured_host: "aiWorkbench:meta.fpSourceCaptured",
  manual: "aiWorkbench:meta.fpSourceManual",
};

export interface AccountMetaNetworkSectionProps {
  readonly accountLabel: string;
  readonly showProxy: boolean;
  readonly showFingerprint: boolean;
  readonly proxyDraft: AccountProxyDraft;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fingerprintSelect: string;
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly disabled: boolean;
  readonly onChangeProxyDraft: (next: AccountProxyDraft) => void;
  readonly onChangeFingerprintSelect: (id: string) => void;
  readonly onProbeProxy?: (binding: ProxyBindingConfig) => Promise<ProxyProbeResult | null>;
  readonly onGenerateFingerprint?: (name: string) => Promise<DeviceFingerprintProfile | null>;
  readonly onOpenProxyPool?: () => void;
  readonly onOpenFingerprintVault?: () => void;
}

export const AccountMetaNetworkSection: React.FC<AccountMetaNetworkSectionProps> = ({
  accountLabel,
  showProxy,
  showFingerprint,
  proxyDraft,
  proxyProfiles,
  fingerprintSelect,
  fingerprintProfiles,
  disabled,
  onChangeProxyDraft,
  onChangeFingerprintSelect,
  onProbeProxy,
  onGenerateFingerprint,
  onOpenProxyPool,
  onOpenFingerprintVault,
}) => {
  useAppLocale();
  const [probing, setProbing] = useState(false);
  const [probeResult, setProbeResult] = useState<ProxyProbeResult | null>(null);
  const [generatingFp, setGeneratingFp] = useState(false);

  const patchProxy = (patch: Partial<AccountProxyDraft>) => {
    setProbeResult(null);
    onChangeProxyDraft({ ...proxyDraft, ...patch });
  };

  const handleModeChange = (mode: AccountProxyMode) => {
    const nextProfileId =
      mode === "profile" && !proxyDraft.profileId && proxyProfiles.length > 0
        ? proxyProfiles[0]!.id
        : proxyDraft.profileId;
    patchProxy({ mode, profileId: nextProfileId });
  };

  const handleProbe = async () => {
    if (!onProbeProxy || probing) return;
    setProbing(true);
    setProbeResult(null);
    try {
      const res = await onProbeProxy(proxyConfigFromDraft(proxyDraft));
      if (res) setProbeResult(res);
    } finally {
      setProbing(false);
    }
  };

  const handleGenerateFp = async () => {
    if (!onGenerateFingerprint || generatingFp) return;
    setGeneratingFp(true);
    try {
      const base = accountLabel.trim() ? accountLabel.split("@")[0]?.slice(0, 18) : t("aiWorkbench:meta.fpFallbackAccount");
      const created = await onGenerateFingerprint(t("aiWorkbench:meta.fpCustomName", { base: base || t("aiWorkbench:meta.fpFallbackAccount") }));
      if (created?.id) onChangeFingerprintSelect(created.id);
    } finally {
      setGeneratingFp(false);
    }
  };

  const proxyError = validateProxyDraft(proxyDraft);
  const selectedFp = fingerprintSelect
    ? fingerprintProfiles.find((fp) => fp.id === fingerprintSelect)
    : undefined;
  const selectedProxy = proxyDraft.profileId
    ? proxyProfiles.find((p) => p.id === proxyDraft.profileId)
    : undefined;
  const formatProxyLabel = (p: ProxyProfileView) => {
    const latency = p.lastProbe?.reachable ? ` · ${p.lastProbe.latencyMs}ms` : "";
    const country = p.expectedCountry ? ` [${p.expectedCountry}]` : "";
    return `${p.name}${country}${latency} — ${p.displayEndpoint}`;
  };
  const showProxyAdvanced = proxyDraft.mode === "profile" || proxyDraft.mode === "custom";

  return (
    <div className="flex flex-col gap-2.5">
      {showProxy && (
        <section
          className="flex flex-col gap-2 rounded-[11px] p-2.5"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <Globe size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
              <span>{t("aiWorkbench:meta.proxySectionTitle")}</span>
            </div>
            {onOpenProxyPool && (
              <button
                type="button"
                data-testid="meta-open-proxy-pool"
                onClick={onOpenProxyPool}
                className="text-[11px] font-medium cursor-pointer hover:underline"
                style={{ color: "var(--motehalo-accent-text)" }}
              >
                {t("aiWorkbench:meta.manageProxyPool")}
              </button>
            )}
          </div>

          <div>
            <label htmlFor="meta-proxy-mode" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:meta.proxyModeLabel")}
            </label>
            <MoteHaloSelect
              compact
              id="meta-proxy-mode"
              aria-label={t("aiWorkbench:meta.proxyModeLabel")}
              disabled={disabled}
              value={proxyDraft.mode}
              onValueChange={(v) => handleModeChange(v as AccountProxyMode)}
              className="h-8 rounded-[8px] px-2.5 text-[11.5px]"
              style={selectStyle}
              options={[
                { value: "inherit", label: t("aiWorkbench:meta.proxyInherit") },
                { value: "direct", label: t("aiWorkbench:meta.proxyDirect") },
                { value: "profile", label: t("aiWorkbench:meta.proxyProfile") },
                { value: "custom", label: t("aiWorkbench:meta.proxyCustom") },
              ]}
            />
          </div>

          {proxyDraft.mode === "profile" && (
            <div>
              <label htmlFor="meta-proxy-profile" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:meta.selectProxyLabel")}
              </label>
              <MoteHaloSelect
                compact
                id="meta-proxy-profile"
                aria-label={t("aiWorkbench:meta.selectProxyLabel")}
                title={selectedProxy ? formatProxyLabel(selectedProxy) : undefined}
                disabled={disabled}
                value={proxyDraft.profileId}
                onValueChange={(v) => patchProxy({ profileId: v })}
                className="h-8 rounded-[8px] px-2.5 text-[11.5px]"
                style={selectStyle}
                options={[
                  {
                    value: "",
                    label: proxyProfiles.length === 0 ? t("aiWorkbench:meta.proxyEmptyOption") : t("aiWorkbench:meta.proxySelectOption"),
                  },
                  ...proxyProfiles.map((p) => {
                    const fullText = formatProxyLabel(p);
                    return {
                      value: p.id,
                      label: (
                        <span className="block min-w-0 truncate" title={fullText}>
                          {fullText}
                        </span>
                      ),
                    };
                  }),
                ]}
              />
            </div>
          )}

          {proxyDraft.mode === "custom" && (
            <div>
              <label htmlFor="meta-proxy-custom-url" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:meta.customProxyLabel")}
              </label>
              <MoteHaloInput
                id="meta-proxy-custom-url"
                data-testid="meta-proxy-custom-url"
                disabled={disabled}
                value={proxyDraft.customUrl}
                onChange={(e) => patchProxy({ customUrl: e.target.value })}
                placeholder={
                  proxyDraft.customUrlRedacted
                    ? t("aiWorkbench:meta.customProxyKeepPlaceholder", { redacted: proxyDraft.customUrlRedacted })
                    : "socks5h://user:pass@1.2.3.4:1080"
                }
              />
            </div>
          )}

          {showProxyAdvanced && (
            <>
              <div className="grid grid-cols-12 gap-2">
                <div className="col-span-4">
                  <label htmlFor="meta-proxy-country" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {t("aiWorkbench:meta.expectedCountryLabel")}
                  </label>
                  <MoteHaloInput
                    id="meta-proxy-country"
                    data-testid="meta-proxy-country"
                    disabled={disabled}
                    value={proxyDraft.expectedCountry}
                    onChange={(e) => patchProxy({ expectedCountry: e.target.value.toUpperCase() })}
                    placeholder="US / JP"
                    maxLength={2}
                  />
                </div>
                <div className="col-span-8">
                  <label htmlFor="meta-proxy-bypass" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {t("aiWorkbench:meta.bypassLabel")}
                  </label>
                  <MoteHaloInput
                    id="meta-proxy-bypass"
                    data-testid="meta-proxy-bypass"
                    disabled={disabled}
                    value={proxyDraft.bypassList}
                    onChange={(e) => patchProxy({ bypassList: e.target.value })}
                    placeholder="localhost,127.0.0.1,::1"
                  />
                </div>
              </div>

              <div
                className="flex flex-col gap-1.5 rounded-[9px] px-2.5 py-1.5"
                style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
                    {t("aiWorkbench:meta.failClosedLabel")}
                  </span>
                  <MoteHaloSwitch
                    checked={proxyDraft.failClosed}
                    disabled={disabled}
                    onChange={(v) => patchProxy({ failClosed: v })}
                    ariaLabel={t("aiWorkbench:meta.failClosedAria")}
                  />
                </div>
                <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
                  <span className="text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
                    {t("aiWorkbench:meta.strictDnsLabel")}
                  </span>
                  <MoteHaloSwitch
                    checked={proxyDraft.strictDnsGuard}
                    disabled={disabled}
                    onChange={(v) => patchProxy({ strictDnsGuard: v })}
                    ariaLabel={t("aiWorkbench:meta.strictDnsLabel")}
                  />
                </div>
                <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
                  <span className="text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
                    {t("aiWorkbench:meta.webrtcLabel")}
                  </span>
                  <MoteHaloSwitch
                    checked={proxyDraft.webrtcLeakGuard}
                    disabled={disabled}
                    onChange={(v) => patchProxy({ webrtcLeakGuard: v })}
                    ariaLabel={t("aiWorkbench:meta.webrtcLabel")}
                  />
                </div>
              </div>
            </>
          )}

          {proxyError && (
            <div className="text-[10.5px]" style={{ color: "var(--motehalo-danger)" }}>
              {proxyError}
            </div>
          )}

          {onProbeProxy && (
            <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={disabled || probing || Boolean(proxyError)}
                data-testid="meta-probe-proxy-btn"
                icon={probing ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
                onClick={() => void handleProbe()}
              >
                {t("aiWorkbench:meta.probeBtn")}
              </MoteHaloButton>
              {probeResult && <ProbeResultBadge result={probeResult} />}
            </div>
          )}
        </section>
      )}

      {showFingerprint && (
        <section
          className="flex flex-col gap-2 rounded-[11px] p-2.5"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-1.5 text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <Fingerprint size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
              <span className="truncate">{t("aiWorkbench:meta.fpSectionTitle")}</span>
            </div>
            <div className="flex shrink-0 items-center gap-3 whitespace-nowrap">
              {onGenerateFingerprint && (
                <button
                  type="button"
                  data-testid="meta-generate-fp-btn"
                  disabled={disabled || generatingFp}
                  onClick={() => void handleGenerateFp()}
                  className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline disabled:opacity-50"
                  style={{ color: "var(--motehalo-accent-text)" }}
                >
                  {generatingFp ? <Loader2 size={11} className="animate-spin" /> : <Plus size={11} />}
                  <span>{t("aiWorkbench:meta.generateFpBtn")}</span>
                </button>
              )}
              {onOpenFingerprintVault && (
                <button
                  type="button"
                  data-testid="meta-open-fp-vault"
                  onClick={onOpenFingerprintVault}
                  className="text-[11px] font-medium cursor-pointer hover:underline"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  {t("aiWorkbench:meta.fpVaultLink")}
                </button>
              )}
            </div>
          </div>

          <div>
            <label htmlFor="meta-fingerprint-select" className="mb-1 block text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:meta.fpSelectLabel")}
            </label>
            <MoteHaloSelect
              compact
              id="meta-fingerprint-select"
              aria-label={t("aiWorkbench:meta.fpSelectLabel")}
              title={selectedFp ? `${selectedFp.name} (${selectedFp.machineId})` : undefined}
              disabled={disabled}
              value={fingerprintSelect}
              onValueChange={onChangeFingerprintSelect}
              className="h-8 rounded-[8px] px-2.5 text-[11.5px]"
              style={selectStyle}
              options={[
                { value: "", label: t("aiWorkbench:meta.fpDefaultOption") },
                ...fingerprintProfiles.map((fp) => {
                  const fpLabel = `${fp.name} (${fp.machineId.slice(0, 8)}…)`;
                  return {
                    value: fp.id,
                    label: (
                      <span className="block min-w-0 truncate" title={`${fp.name} (${fp.machineId})`}>
                        {fpLabel}
                      </span>
                    ),
                  };
                }),
              ]}
            />
          </div>

          {selectedFp ? (
            <div
              data-testid="meta-fp-preview"
              className="flex flex-col gap-0.5 rounded-[9px] px-2.5 py-1.5 font-mono text-[10px] leading-4"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                border: "1px solid var(--motehalo-border)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              <div className="flex items-center justify-between gap-2 font-sans">
                <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  <Sparkles size={10} style={{ color: "var(--motehalo-accent-text)" }} />
                  {selectedFp.name}
                </span>
                <MoteHaloBadge tone="neutral">{fpSourceLabelKey[selectedFp.source] ? t(fpSourceLabelKey[selectedFp.source]) : selectedFp.source}</MoteHaloBadge>
              </div>
              <div className="truncate">machineId: {selectedFp.machineId}</div>
              <div className="truncate">devDeviceId: {selectedFp.devDeviceId}</div>
              <div className="truncate">sqmId: {selectedFp.sqmId}</div>
            </div>
          ) : (
            <div className="text-[10.5px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:meta.fpEmptyHint")}
            </div>
          )}
        </section>
      )}
    </div>
  );
};

const ProbeResultBadge: React.FC<{ readonly result: ProxyProbeResult }> = ({ result }) => {
  if (!result.reachable) {
    return (
      <span data-testid="meta-proxy-probe-result">
        <MoteHaloBadge tone="danger">
          <XCircle size={11} className="mr-1 inline" />
          {result.error || t("aiWorkbench:meta.probeFailed")}
        </MoteHaloBadge>
      </span>
    );
  }
  return (
    <span data-testid="meta-proxy-probe-result">
      <MoteHaloBadge tone={result.countryMatched ? "success" : "warning"}>
        <CheckCircle2 size={11} className="mr-1 inline" />
        {result.exitIp}
        {result.countryCode ? ` · ${result.countryCode}` : ""}
        {` · ${result.latencyMs}ms`}
        {!result.countryMatched ? t("aiWorkbench:meta.countryMismatch") : ""}
      </MoteHaloBadge>
    </span>
  );
};
