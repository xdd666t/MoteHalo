import React from "react";
import { Activity, CheckCircle2, FolderOpen, Loader2, XCircle } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  DeviceFingerprintProfile,
  ProxyBindingConfig,
  ProxyProbeResult,
  ProxyProfileView,
} from "@motehalo/ai-sdk";

type ProxyMode = NonNullable<ProxyBindingConfig["mode"]>;

export interface InstanceEditorDraft {
  name: string;
  bindAccountId: string;
  launchMode: "app" | "cli";
  targetVariant: string;
  extensionsMode: "shared" | "isolated";
  syncEditorPrefs: boolean;
  workDir: string;
  extraArgs: string;
  fingerprintMode: "auto_isolated" | "bound_profile" | "system_default";
  fingerprintId: string;
  disableTelemetry: boolean;
  proxyMode: ProxyMode;
  proxyProfileId: string;
  customProxyUrl: string;
  expectedCountry: string;
  bypassList: string;
  failClosed: boolean;
  strictDnsGuard: boolean;
  webRtcLeakGuard: boolean;
}

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface-subtle)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

export interface InstanceBasicTabProps {
  readonly label: string;
  readonly draft: InstanceEditorDraft;
  readonly accountOptions: readonly { readonly id: string; readonly label: string }[];
  readonly supportsCli: boolean;
  readonly cliLabel: string;
  readonly supportsExtensions: boolean;
  readonly variantOptions: readonly { readonly value: string; readonly label: string }[];
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onPickDirectory: (title: string) => Promise<string | null>;
}

export const InstanceBasicTab: React.FC<InstanceBasicTabProps> = ({
  label,
  draft,
  accountOptions,
  supportsCli,
  cliLabel,
  supportsExtensions,
  variantOptions,
  onPatch,
  onPickDirectory,
}) => {
  useAppLocale();
  return (
  <div className="flex flex-col gap-3">
    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:instanceEditor.nameLabel")}
      </label>
      <MoteHaloInput value={draft.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder={t("aiWorkbench:instanceEditor.namePlaceholder", { label })} />
    </div>

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:instanceEditor.bindAccountLabel")}
      </label>
      <select
        aria-label={t("aiWorkbench:instanceEditor.bindAccountLabel")}
        value={draft.bindAccountId}
        onChange={(e) => onPatch({ bindAccountId: e.target.value })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="">{t("aiWorkbench:instanceEditor.bindAccountNone")}</option>
        {accountOptions.map((o) => (
          <option key={o.id} value={o.id}>{o.label}</option>
        ))}
      </select>
    </div>

    {supportsCli && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:instanceEditor.launchTargetLabel")}
        </label>
        <div className="flex items-center gap-2">
          {(["app", "cli"] as const).map((m) => (
            <MoteHaloButton
              key={m}
              size="sm"
              variant={draft.launchMode === m ? "primary" : "secondary"}
              onClick={() => onPatch({ launchMode: m })}
            >
              {m === "app" ? t("aiWorkbench:instanceEditor.launchDesktop") : cliLabel}
            </MoteHaloButton>
          ))}
        </div>
      </div>
    )}

    {draft.launchMode !== "cli" && variantOptions.length > 0 && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:instanceEditor.variantLabel")}
        </label>
        <select
          aria-label={t("aiWorkbench:instanceEditor.variantAria")}
          value={draft.targetVariant}
          onChange={(e) => onPatch({ targetVariant: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          {variantOptions.map((opt) => (
            <option key={opt.value} value={opt.value}>{opt.label}</option>
          ))}
        </select>
      </div>
    )}

    {supportsExtensions && draft.launchMode !== "cli" && (
      <div
        className="flex flex-col gap-2 rounded-[10px] p-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <div>
            <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:instanceEditor.extPolicyTitle")}</div>
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:instanceEditor.extPolicyDesc")}
            </div>
          </div>
          <select
            aria-label={t("aiWorkbench:instanceEditor.extModeAria")}
            value={draft.extensionsMode}
            onChange={(e) => onPatch({ extensionsMode: e.target.value === "isolated" ? "isolated" : "shared" })}
            className="motehalo-focus-ring h-7 shrink-0 rounded-[7px] px-2 text-[11px] outline-none"
            style={selectStyle}
          >
            <option value="shared">{t("aiWorkbench:instanceEditor.extShared")}</option>
            <option value="isolated">{t("aiWorkbench:instanceEditor.extIsolated")}</option>
          </select>
        </div>
        <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
          <div>
            <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:instanceEditor.syncPrefsTitle")}</div>
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:instanceEditor.syncPrefsDesc")}
            </div>
          </div>
          <MoteHaloSwitch checked={draft.syncEditorPrefs} onChange={(v) => onPatch({ syncEditorPrefs: v })} ariaLabel={t("aiWorkbench:instanceEditor.syncPrefsTitle")} />
        </div>
      </div>
    )}

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:instanceEditor.workDirLabel")}
      </label>
      <div className="flex items-center gap-1.5">
        <MoteHaloInput value={draft.workDir} onChange={(e) => onPatch({ workDir: e.target.value })} placeholder={t("aiWorkbench:instanceEditor.workDirPlaceholder")} />
        <MoteHaloButton
          size="sm"
          variant="secondary"
          icon={<FolderOpen size={12} />}
          onClick={async () => {
            const dir = await onPickDirectory(t("aiWorkbench:instanceEditor.pickWorkDirTitle"));
            if (dir) onPatch({ workDir: dir });
          }}
        >
          {t("aiWorkbench:instanceEditor.browse")}
        </MoteHaloButton>
      </div>
    </div>

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:instanceEditor.extraArgsLabel")}
      </label>
      <MoteHaloInput value={draft.extraArgs} onChange={(e) => onPatch({ extraArgs: e.target.value })} placeholder={t("aiWorkbench:instanceEditor.extraArgsPlaceholder")} />
    </div>
  </div>
  );
};

export interface InstanceFingerprintTabProps {
  readonly draft: InstanceEditorDraft;
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly selectedFP?: DeviceFingerprintProfile;
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onOpenFingerprintVault: () => void;
}

export const InstanceFingerprintTab: React.FC<InstanceFingerprintTabProps> = ({
  draft,
  fingerprintProfiles,
  selectedFP,
  onPatch,
  onOpenFingerprintVault,
}) => {
  useAppLocale();
  return (
  <div className="flex flex-col gap-3">
    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:instanceEditor.fpPolicyLabel")}
      </label>
      <select
        aria-label={t("aiWorkbench:instanceEditor.fpPolicyLabel")}
        value={draft.fingerprintMode}
        onChange={(e) => onPatch({ fingerprintMode: e.target.value as InstanceEditorDraft["fingerprintMode"] })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="auto_isolated">{t("aiWorkbench:instanceEditor.fpAutoIsolated")}</option>
        <option value="bound_profile">{t("aiWorkbench:instanceEditor.fpBoundProfile")}</option>
        <option value="system_default">{t("aiWorkbench:instanceEditor.fpSystemDefault")}</option>
      </select>
    </div>

    {draft.fingerprintMode === "bound_profile" && (
      <div>
        <div className="mb-1 flex items-center justify-between">
          <label className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:instanceEditor.selectFpLabel")}</label>
          <button
            type="button"
            onClick={onOpenFingerprintVault}
            className="cursor-pointer text-[11px] hover:underline"
            style={{ color: "var(--motehalo-accent)" }}
          >
            {t("aiWorkbench:instanceEditor.manageFpVault")}
          </button>
        </div>
        <select
          aria-label={t("aiWorkbench:instanceEditor.selectFpLabel")}
          value={draft.fingerprintId}
          onChange={(e) => onPatch({ fingerprintId: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          <option value="">{t("aiWorkbench:instanceEditor.selectFpPlaceholder")}</option>
          {fingerprintProfiles.map((fp) => (
            <option key={fp.id} value={fp.id}>{fp.name} ({fp.machineId.slice(0, 8)}…)</option>
          ))}
        </select>
      </div>
    )}

    <div
      className="flex items-center justify-between gap-2 rounded-[10px] p-2.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div>
        <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiWorkbench:instanceEditor.disableTelemetryTitle")}
        </div>
        <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:instanceEditor.disableTelemetryDesc")}
        </div>
      </div>
      <MoteHaloSwitch checked={draft.disableTelemetry} onChange={(v) => onPatch({ disableTelemetry: v })} ariaLabel={t("aiWorkbench:instanceEditor.disableTelemetryAria")} />
    </div>

    {selectedFP && (
      <div
        className="flex flex-col gap-1 rounded-[10px] p-2.5 font-mono text-[10px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
      >
        <div className="font-sans text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {draft.fingerprintMode === "auto_isolated" ? t("aiWorkbench:instanceEditor.fpPreviewAuto") : t("aiWorkbench:instanceEditor.fpPreviewBound")}
        </div>
        <div className="truncate">machineId: {selectedFP.machineId}</div>
        <div className="truncate">devDeviceId: {selectedFP.devDeviceId}</div>
        <div className="truncate">sqmId: {selectedFP.sqmId}</div>
        <div className="truncate">serviceMachineId: {selectedFP.serviceMachineId}</div>
      </div>
    )}
  </div>
  );
};

export interface InstanceProxyTabProps {
  readonly draft: InstanceEditorDraft;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly probing: boolean;
  readonly probeResult: ProxyProbeResult | null;
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onOpenProxyPool: () => void;
  readonly onProbe: () => void;
}

export const InstanceProxyTab: React.FC<InstanceProxyTabProps> = ({
  draft,
  proxyProfiles,
  probing,
  probeResult,
  onPatch,
  onOpenProxyPool,
  onProbe,
}) => {
  useAppLocale();
  return (
  <div className="flex flex-col gap-3">
    <div>
      <div className="mb-1 flex items-center justify-between">
        <label className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:instanceEditor.proxyPolicyLabel")}</label>
        <button
          type="button"
          onClick={onOpenProxyPool}
          className="cursor-pointer text-[11px] hover:underline"
          style={{ color: "var(--motehalo-accent)" }}
        >
          {t("aiWorkbench:instanceEditor.manageProxyPool")}
        </button>
      </div>
      <select
        aria-label={t("aiWorkbench:instanceEditor.proxyPolicyLabel")}
        value={draft.proxyMode}
        onChange={(e) => onPatch({ proxyMode: e.target.value as ProxyMode })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="account">{t("aiWorkbench:instanceEditor.proxyAccount")}</option>
        <option value="inherit">{t("aiWorkbench:instanceEditor.proxyInherit")}</option>
        <option value="direct">{t("aiWorkbench:instanceEditor.proxyDirect")}</option>
        <option value="profile">{t("aiWorkbench:instanceEditor.proxyProfile")}</option>
        <option value="custom">{t("aiWorkbench:instanceEditor.proxyCustom")}</option>
      </select>
    </div>

    {draft.proxyMode === "profile" && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:instanceEditor.proxyProfileLabel")}</label>
        <select
          aria-label={t("aiWorkbench:instanceEditor.proxyProfileLabel")}
          value={draft.proxyProfileId}
          onChange={(e) => onPatch({ proxyProfileId: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          <option value="">{t("aiWorkbench:instanceEditor.proxyProfilePlaceholder")}</option>
          {proxyProfiles.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} — {p.displayEndpoint}{p.expectedCountry ? ` [${p.expectedCountry}]` : ""}
            </option>
          ))}
        </select>
      </div>
    )}

    {draft.proxyMode === "custom" && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:instanceEditor.customProxyLabel")}
        </label>
        <MoteHaloInput
          value={draft.customProxyUrl}
          onChange={(e) => onPatch({ customProxyUrl: e.target.value })}
          placeholder="socks5h://user:pass@1.2.3.4:1080"
        />
      </div>
    )}

    <div className="grid grid-cols-12 gap-2">
      <div className="col-span-4">
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:instanceEditor.expectedCountryLabel")}</label>
        <MoteHaloInput
          value={draft.expectedCountry}
          onChange={(e) => onPatch({ expectedCountry: e.target.value.toUpperCase() })}
          placeholder="US / JP / SG"
          maxLength={2}
        />
      </div>
      <div className="col-span-8">
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:instanceEditor.bypassListLabel")}
        </label>
        <MoteHaloInput
          value={draft.bypassList}
          onChange={(e) => onPatch({ bypassList: e.target.value })}
          placeholder="localhost,127.0.0.1,::1,.local"
        />
      </div>
    </div>

    <div
      className="flex flex-col gap-2 rounded-[10px] p-2.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between gap-2">
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiWorkbench:instanceEditor.failClosedTitle")}
          </div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:instanceEditor.failClosedDesc")}
          </div>
        </div>
        <MoteHaloSwitch checked={draft.failClosed} onChange={(v) => onPatch({ failClosed: v })} ariaLabel={t("aiWorkbench:instanceEditor.failClosedAria")} />
      </div>
      <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:instanceEditor.webrtcTitle")}</div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:instanceEditor.webrtcDesc")}
          </div>
        </div>
        <MoteHaloSwitch checked={draft.webRtcLeakGuard} onChange={(v) => onPatch({ webRtcLeakGuard: v })} ariaLabel={t("aiWorkbench:instanceEditor.webrtcAria")} />
      </div>
      <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:instanceEditor.strictDnsTitle")}</div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:instanceEditor.strictDnsDesc")}
          </div>
        </div>
        <MoteHaloSwitch checked={draft.strictDnsGuard} onChange={(v) => onPatch({ strictDnsGuard: v })} ariaLabel={t("aiWorkbench:instanceEditor.strictDnsAria")} />
      </div>
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2">
      <MoteHaloButton
        size="sm"
        variant="secondary"
        disabled={probing}
        icon={probing ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
        data-testid="instance-probe-proxy-btn"
        onClick={onProbe}
      >
        {t("aiWorkbench:instanceEditor.probeBtn")}
      </MoteHaloButton>
      {probeResult &&
        (probeResult.reachable ? (
          <MoteHaloBadge tone={probeResult.countryMatched ? "success" : "warning"}>
            <CheckCircle2 size={11} className="mr-1 inline" />
            {probeResult.exitIp} {probeResult.countryCode ? `· ${probeResult.countryCode}` : ""} · {probeResult.latencyMs}ms
            {!probeResult.countryMatched ? t("aiWorkbench:instanceEditor.countryMismatch") : ""}
          </MoteHaloBadge>
        ) : (
          <MoteHaloBadge tone="danger">
            <XCircle size={11} className="mr-1 inline" />
            {probeResult.error || t("aiWorkbench:instanceEditor.probeFailed")}
          </MoteHaloBadge>
        ))}
    </div>
  </div>
  );
};
