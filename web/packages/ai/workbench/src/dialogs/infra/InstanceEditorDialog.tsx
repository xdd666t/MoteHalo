import React, { useEffect, useRef, useState } from "react";
import { Fingerprint, Globe, Sliders } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloSegmentedTabs } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
  getAIPlatformPlugin,
  type DeviceFingerprintProfile,
  type ManagedInstance,
  type ProxyBindingConfig,
  type ProxyProbeResult,
  type ProxyProfileView,
} from "@motehalo/ai-sdk";
import {
  InstanceBasicTab,
  InstanceFingerprintTab,
  InstanceProxyTab,
  type InstanceEditorDraft,
} from "./InstanceEditorTabs";

export interface InstanceAccountOption {
  readonly id: string;
  readonly label: string;
}

export interface ManagedInstanceForm {
  readonly id?: string;
  readonly platform: string;
  readonly name: string;
  readonly bindAccountId?: string;
  readonly launchMode: "app" | "cli";
  readonly targetVariant?: string;
  readonly extensionsMode?: "shared" | "isolated";
  readonly syncEditorPrefs?: boolean;
  readonly workDir?: string;
  readonly extraArgs?: string;
  readonly fingerprintMode?: "auto_isolated" | "bound_profile" | "system_default";
  readonly fingerprintId?: string;
  readonly disableTelemetry?: boolean;
  readonly proxy?: ProxyBindingConfig;
}

export interface InstanceEditorDialogProps {
  readonly open: boolean;
  readonly platform: string;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly editingInstance: ManagedInstance | null;
  readonly defaultName: string;
  readonly accountOptions: readonly InstanceAccountOption[];
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly onClose: () => void;
  readonly onSave: (form: ManagedInstanceForm) => Promise<ManagedInstance | null>;
  readonly onPickDirectory: (title: string) => Promise<string | null>;
  readonly onProbeProxyBinding: (
    platform: string,
    bindAccountId: string,
    proxy: ProxyBindingConfig,
  ) => Promise<ProxyProbeResult | null>;
  readonly onOpenProxyPool: () => void;
  readonly onOpenFingerprintVault: () => void;
}

type EditorTab = "basic" | "fingerprint" | "proxy";

function buildInitialDraft(
  editingInstance: ManagedInstance | null,
  defaultName: string,
  accountOptions: readonly InstanceAccountOption[],
  variantOptions: readonly { readonly value: string; readonly label: string }[],
  fingerprintProfiles: readonly DeviceFingerprintProfile[],
  proxyProfiles: readonly ProxyProfileView[],
): InstanceEditorDraft {
  if (!editingInstance) {
    return {
      name: defaultName,
      bindAccountId: accountOptions[0]?.id ?? "",
      launchMode: "app",
      targetVariant: variantOptions[0]?.value ?? "",
      extensionsMode: "shared",
      syncEditorPrefs: false,
      workDir: "",
      extraArgs: "",
      fingerprintMode: "auto_isolated",
      fingerprintId: fingerprintProfiles[0]?.id ?? "",
      disableTelemetry: true,
      proxyMode: "account",
      proxyProfileId: proxyProfiles[0]?.id ?? "",
      customProxyUrl: "",
      expectedCountry: "",
      bypassList: "",
      failClosed: false,
      strictDnsGuard: false,
      webRtcLeakGuard: true,
    };
  }
  const fm = editingInstance.fingerprintMode;
  const px = editingInstance.proxy;
  const pm = px?.mode;
  return {
    name: editingInstance.name,
    bindAccountId: editingInstance.bindAccountId ?? "",
    launchMode: editingInstance.launchMode === "cli" ? "cli" : "app",
    targetVariant: editingInstance.targetVariant ?? "",
    extensionsMode: editingInstance.extensionsMode === "isolated" ? "isolated" : "shared",
    syncEditorPrefs: Boolean(editingInstance.syncEditorPrefs),
    workDir: editingInstance.workDir ?? "",
    extraArgs: editingInstance.extraArgs ?? "",
    fingerprintMode: fm === "bound_profile" || fm === "system_default" ? fm : "auto_isolated",
    fingerprintId: editingInstance.fingerprintId ?? "",
    disableTelemetry: editingInstance.disableTelemetry !== false,
    proxyMode: pm === "inherit" || pm === "direct" || pm === "profile" || pm === "custom" ? pm : "account",
    proxyProfileId: px?.profileId ?? "",
    customProxyUrl: px?.customUrlRedacted || px?.customUrl || "",
    expectedCountry: px?.expectedCountry ?? "",
    bypassList: px?.bypassList ?? "",
    failClosed: Boolean(px?.failClosed),
    strictDnsGuard: Boolean(px?.strictDnsGuard),
    webRtcLeakGuard: px?.webrtcLeakGuard !== false,
  };
}

export const InstanceEditorDialog: React.FC<InstanceEditorDialogProps> = ({
  open,
  platform,
  traceManager,
  editingInstance,
  defaultName,
  accountOptions,
  proxyProfiles,
  fingerprintProfiles,
  onClose,
  onSave,
  onPickDirectory,
  onProbeProxyBinding,
  onOpenProxyPool,
  onOpenFingerprintVault,
}) => {
  useAppLocale();
  const plugin = getAIPlatformPlugin(platform);
  const label = plugin?.displayName ?? platform;
  const supportsCli = Boolean(plugin?.supportsCliInstance);
  const cliLabel = plugin?.cliInstanceLabel ?? t("aiWorkbench:instanceEditor.defaultCliLabel", { label });
  const supportsExtensions = plugin?.supportsExtensionsIsolation !== false;
  const variantOptions = plugin?.instanceVariantOptions ?? [];

  const normalizeEditorTab = (raw: string | undefined): EditorTab =>
    raw === "fingerprint" || raw === "proxy" ? raw : "basic";

  const [tab, setTabState] = useState<EditorTab>(() =>
    normalizeEditorTab(traceManager?.get(AITraceKeys.aiInstanceEditorActiveTab)),
  );
  const setTab = (next: EditorTab) => {
    setTabState(next);
    traceManager?.set(AITraceKeys.aiInstanceEditorActiveTab, next);
  };
  const [draft, setDraft] = useState<InstanceEditorDraft>(() =>
    buildInitialDraft(editingInstance, defaultName, accountOptions, variantOptions, fingerprintProfiles, proxyProfiles),
  );
  const [saving, setSaving] = useState(false);
  const [probing, setProbing] = useState(false);
  const [probeResult, setProbeResult] = useState<ProxyProbeResult | null>(null);
  const probeBusyRef = useRef(false);

  useEffect(() => {
    if (!open) return;
    setTabState(normalizeEditorTab(traceManager?.get(AITraceKeys.aiInstanceEditorActiveTab)));
    setProbeResult(null);
    setDraft(
      buildInitialDraft(editingInstance, defaultName, accountOptions, variantOptions, fingerprintProfiles, proxyProfiles),
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, editingInstance, defaultName, platform]);

  const patchDraft = (patch: Partial<InstanceEditorDraft>) => setDraft((prev) => ({ ...prev, ...patch }));

  const buildProxyPayload = (): ProxyBindingConfig => ({
    mode: draft.proxyMode,
    profileId: draft.proxyMode === "profile" ? draft.proxyProfileId : undefined,
    customUrl: draft.proxyMode === "custom" ? draft.customProxyUrl.trim() : undefined,
    expectedCountry: draft.expectedCountry.trim().toUpperCase(),
    bypassList: draft.bypassList.trim(),
    failClosed: draft.failClosed,
    strictDnsGuard: draft.strictDnsGuard,
    webrtcLeakGuard: draft.webRtcLeakGuard,
  });

  const handleSave = async () => {
    if (!draft.name.trim()) return;
    setSaving(true);
    try {
      const saved = await onSave({
        id: editingInstance?.id,
        platform,
        name: draft.name.trim(),
        bindAccountId: draft.bindAccountId,
        launchMode: supportsCli ? draft.launchMode : "app",
        targetVariant: draft.launchMode === "cli" ? "" : draft.targetVariant,
        extensionsMode: supportsExtensions && draft.launchMode !== "cli" ? draft.extensionsMode : "shared",
        syncEditorPrefs: supportsExtensions && draft.launchMode !== "cli" ? draft.syncEditorPrefs : false,
        workDir: draft.workDir.trim(),
        extraArgs: draft.extraArgs.trim(),
        fingerprintMode: draft.fingerprintMode,
        fingerprintId: draft.fingerprintMode === "bound_profile" ? draft.fingerprintId : "",
        disableTelemetry: draft.disableTelemetry,
        proxy: buildProxyPayload(),
      });
      if (saved) onClose();
    } finally {
      setSaving(false);
    }
  };

  const handleProbe = async () => {
    if (probeBusyRef.current) return;
    probeBusyRef.current = true;
    setProbing(true);
    setProbeResult(null);
    try {
      const res = await onProbeProxyBinding(platform, draft.bindAccountId, buildProxyPayload());
      if (res) setProbeResult(res);
    } finally {
      probeBusyRef.current = false;
      setProbing(false);
    }
  };

  const selectedFP =
    draft.fingerprintMode === "bound_profile"
      ? fingerprintProfiles.find((f) => f.id === draft.fingerprintId)
      : draft.fingerprintMode === "auto_isolated"
        ? editingInstance?.inlineFingerprint
        : undefined;

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:instanceEditor.dialogTitle", { label })}
      size="md"
      fixedHeight="580px"
      scrollResetKey={tab}
      headerExtra={
        <MoteHaloSegmentedTabs<EditorTab>
          variant="subtle"
          size="sm"
          value={tab}
          onChange={setTab}
          items={[
            { id: "basic", label: t("aiWorkbench:instanceEditor.tabBasic"), icon: <Sliders size={12} />, testId: "inst-tab-basic" },
            { id: "fingerprint", label: t("aiWorkbench:instanceEditor.tabFingerprint"), icon: <Fingerprint size={12} />, testId: "inst-tab-fp" },
            { id: "proxy", label: t("aiWorkbench:instanceEditor.tabProxy"), icon: <Globe size={12} />, testId: "inst-tab-proxy" },
          ]}
        />
      }
      footer={
        <>
          <MoteHaloButton variant="secondary" onClick={onClose}>{t("aiWorkbench:instanceEditor.cancel")}</MoteHaloButton>
          <MoteHaloButton
            variant="primary"
            disabled={saving || !draft.name.trim()}
            data-testid="instance-editor-save-btn"
            onClick={() => void handleSave()}
          >
            {t("aiWorkbench:instanceEditor.saveConfig")}
          </MoteHaloButton>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {tab === "basic" && (
          <InstanceBasicTab
            label={label}
            draft={draft}
            accountOptions={accountOptions}
            supportsCli={supportsCli}
            cliLabel={cliLabel}
            supportsExtensions={supportsExtensions}
            variantOptions={variantOptions}
            onPatch={patchDraft}
            onPickDirectory={onPickDirectory}
          />
        )}
        {tab === "fingerprint" && (
          <InstanceFingerprintTab
            draft={draft}
            fingerprintProfiles={fingerprintProfiles}
            selectedFP={selectedFP}
            onPatch={patchDraft}
            onOpenFingerprintVault={onOpenFingerprintVault}
          />
        )}
        {tab === "proxy" && (
          <InstanceProxyTab
            draft={draft}
            proxyProfiles={proxyProfiles}
            probing={probing}
            probeResult={probeResult}
            onPatch={patchDraft}
            onOpenProxyPool={onOpenProxyPool}
            onProbe={() => void handleProbe()}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
