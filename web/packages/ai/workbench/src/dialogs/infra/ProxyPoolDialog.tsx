import React, { useMemo, useRef, useState } from "react";
import { Activity, Globe, Square } from "lucide-react";
import { MoteHaloButton, MoteHaloConfirmDialog, MoteHaloDialogFrame, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  getAIPlatformPlugin,
  type ProxyBindingConfig,
  type ProxyProbeResult,
  type ProxyProfileView,
} from "@motehalo/ai-sdk";
import { ProxyProfileEditorForm, ProxyProfileList, type ProxyPoolFormState } from "./ProxyPoolParts";

export interface ProxyProfileInput {
  readonly id?: string;
  readonly name: string;
  readonly rawUrl?: string;
  readonly scheme?: string;
  readonly host?: string;
  readonly port?: number;
  readonly username?: string;
  readonly password?: string;
  readonly clearPassword?: boolean;
  readonly expectedCountry?: string;
  readonly bypassList?: string;
  readonly notes?: string;
}

export interface ProxyPoolDialogProps {
  readonly open: boolean;
  readonly platform: string;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly platformDefaultProxy?: ProxyBindingConfig;
  readonly proxyInstanceCounts?: Readonly<Record<string, number>>;
  readonly proxyAccountCounts?: Readonly<Record<string, number>>;
  readonly onClose: () => void;
  readonly onUpsertProxy: (input: ProxyProfileInput) => Promise<ProxyProfileView | null>;
  readonly onDeleteProxy: (id: string) => Promise<boolean>;
  readonly onProbeProxy: (id: string) => Promise<ProxyProbeResult | null>;
  readonly onProbeAllProxies: () => Promise<Record<string, ProxyProbeResult> | null>;
  readonly onCancelProbeAll?: () => void;
  readonly onSetPlatformDefaultProxy: (platform: string, proxy: ProxyBindingConfig) => Promise<boolean>;
}

const EMPTY_FORM: ProxyPoolFormState = {
  editingId: undefined,
  editingHasPwd: false,
  name: "",
  rawUrl: "",
  scheme: "socks5h",
  host: "",
  port: "1080",
  username: "",
  password: "",
  clearPassword: false,
  expectedCountry: "",
  bypassList: "",
  notes: "",
};

export const ProxyPoolDialog: React.FC<ProxyPoolDialogProps> = ({
  open,
  platform,
  proxyProfiles,
  platformDefaultProxy,
  proxyInstanceCounts,
  proxyAccountCounts,
  onClose,
  onUpsertProxy,
  onDeleteProxy,
  onProbeProxy,
  onProbeAllProxies,
  onCancelProbeAll,
  onSetPlatformDefaultProxy,
}) => {
  useAppLocale();
  const [form, setForm] = useState<ProxyPoolFormState>(EMPTY_FORM);
  const [saving, setSaving] = useState(false);
  const [probingId, setProbingId] = useState<string | null>(null);
  const [probingAll, setProbingAll] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<ProxyProfileView | null>(null);
  const [deleting, setDeleting] = useState(false);
  const deleteBusyRef = useRef(false);
  const saveBusyRef = useRef(false);
  const probeBusyRef = useRef(false);

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleteBusyRef.current) return;
    deleteBusyRef.current = true;
    setDeleting(true);
    try {
      const ok = await onDeleteProxy(deleteTarget.id);
      if (ok) setDeleteTarget(null);
    } finally {
      deleteBusyRef.current = false;
      setDeleting(false);
    }
  };

  const plugin = getAIPlatformPlugin(platform);
  const label = plugin?.displayName ?? platform;
  const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";

  const patchForm = (patch: Partial<ProxyPoolFormState>) => setForm((prev) => ({ ...prev, ...patch }));
  const resetForm = () => setForm(EMPTY_FORM);

  const loadForEdit = (p: ProxyProfileView) =>
    setForm({
      editingId: p.id,
      editingHasPwd: p.hasPassword,
      name: p.name,
      rawUrl: "",
      scheme: p.scheme || "socks5h",
      host: p.host,
      port: String(p.port || 1080),
      username: p.username ?? "",
      password: "",
      clearPassword: false,
      expectedCountry: p.expectedCountry ?? "",
      bypassList: p.bypassList ?? "",
      notes: p.notes ?? "",
    });

  const tryParseRawUrl = (val: string) => {
    const patch: Partial<ProxyPoolFormState> = { rawUrl: val };
    const trimmed = val.trim();
    if (trimmed.includes("://")) {
      try {
        const u = new URL(trimmed);
        const sc = u.protocol.replace(":", "").toLowerCase();
        if (["http", "https", "socks5", "socks5h"].includes(sc)) patch.scheme = sc;
        if (u.hostname) patch.host = u.hostname;
        if (u.port) patch.port = u.port;
        if (u.username) patch.username = decodeURIComponent(u.username);
        if (u.password) {
          patch.password = decodeURIComponent(u.password);
          patch.clearPassword = false;
        }
      } catch {
        // 允许用户输入中途不完整的 URL
      }
    }
    patchForm(patch);
  };

  const handleSave = async () => {
    if (saveBusyRef.current || !form.name.trim() || (!form.rawUrl.trim() && !form.host.trim())) return;
    saveBusyRef.current = true;
    setSaving(true);
    try {
      const saved = await onUpsertProxy({
        id: form.editingId,
        name: form.name.trim(),
        rawUrl: form.rawUrl.trim() || undefined,
        scheme: form.scheme,
        host: form.host.trim(),
        port: Number.parseInt(form.port, 10) || undefined,
        username: form.username.trim(),
        password: form.password || undefined,
        clearPassword: form.clearPassword,
        expectedCountry: form.expectedCountry.trim().toUpperCase(),
        bypassList: form.bypassList.trim(),
        notes: form.notes.trim(),
      });
      if (saved) resetForm();
    } finally {
      saveBusyRef.current = false;
      setSaving(false);
    }
  };

  const currentDefaultVal = useMemo(() => {
    if (!platformDefaultProxy?.mode || platformDefaultProxy.mode === "inherit") return "inherit";
    if (platformDefaultProxy.mode === "direct") return "direct";
    if (platformDefaultProxy.mode === "profile" && platformDefaultProxy.profileId) {
      return `profile:${platformDefaultProxy.profileId}`;
    }
    return "inherit";
  }, [platformDefaultProxy]);

  const handleChangePlatformDefault = async (val: string) => {
    if (val === "inherit") await onSetPlatformDefaultProxy(platform, { mode: "inherit" });
    else if (val === "direct") await onSetPlatformDefaultProxy(platform, { mode: "direct" });
    else if (val.startsWith("profile:")) {
      await onSetPlatformDefaultProxy(platform, { mode: "profile", profileId: val.slice("profile:".length) });
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:proxyPool.dialogTitle")}
      size="lg"
      fixedHeight="580px"
      footer={
        <>
          <MoteHaloButton
            variant="secondary"
            size="sm"
            disabled={!probingAll && (proxyProfiles.length === 0 || probingId !== null)}
            icon={probingAll ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <Activity size={12} />}
            onClick={async () => {
              if (probingAll) {
                onCancelProbeAll?.();
                return;
              }
              if (probeBusyRef.current || proxyProfiles.length === 0) return;
              probeBusyRef.current = true;
              setProbingAll(true);
              try {
                await onProbeAllProxies();
              } finally {
                probeBusyRef.current = false;
                setProbingAll(false);
              }
            }}
          >
            {probingAll ? t("aiWorkbench:proxyPool.stopProbe") : t("aiWorkbench:proxyPool.probeAll")}
          </MoteHaloButton>
          <MoteHaloButton variant="primary" size="sm" onClick={onClose}>{t("aiWorkbench:proxyPool.done")}</MoteHaloButton>
        </>
      }
    >
      <div className="flex h-full flex-col gap-3">
        <div
          className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Globe size={13} style={{ color: accent }} />
            <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:proxyPool.platformDefaultTitle", { label })}</span>
            <span>{t("aiWorkbench:proxyPool.platformDefaultDesc")}</span>
          </div>
          <MoteHaloSelect
            compact
            aria-label={t("aiWorkbench:proxyPool.platformDefaultTitle", { label })}
            value={currentDefaultVal}
            onValueChange={(val) => void handleChangePlatformDefault(val)}
            className="h-7 w-auto min-w-[148px] max-w-[260px] rounded-[7px] pl-2.5 pr-2 text-[11px]"
          >
            <option value="inherit">{t("aiWorkbench:proxyPool.inheritSystem")}</option>
            <option value="direct">{t("aiWorkbench:proxyPool.forceDirect")}</option>
            {proxyProfiles.map((p) => (
              <option key={p.id} value={`profile:${p.id}`}>
                {p.name} ({p.displayEndpoint})
              </option>
            ))}
          </MoteHaloSelect>
        </div>

        <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 md:grid-cols-12">
          <ProxyProfileList
            proxyProfiles={proxyProfiles}
            editingId={form.editingId}
            probingId={probingId}
            probingAll={probingAll}
            onProbe={(id) => {
              if (probeBusyRef.current) return;
              probeBusyRef.current = true;
              setProbingId(id);
              void onProbeProxy(id).finally(() => {
                probeBusyRef.current = false;
                setProbingId((cur) => (cur === id ? null : cur));
              });
            }}
            onEdit={loadForEdit}
            onDelete={(id) => {
              const hit = proxyProfiles.find((p) => p.id === id);
              if (hit) setDeleteTarget(hit);
            }}
          />
          <ProxyProfileEditorForm
            form={form}
            saving={saving}
            onPatch={patchForm}
            onRawUrlChange={tryParseRawUrl}
            onReset={resetForm}
            onSave={() => void handleSave()}
          />
        </div>
      </div>
      <MoteHaloConfirmDialog
        open={deleteTarget !== null}
        danger
        busy={deleting}
        title={t("aiWorkbench:proxyPool.deleteConfirmTitle")}
        description={
          deleteTarget
            ? t("aiWorkbench:proxyPool.deleteConfirmDesc", {
                name: deleteTarget.name,
                count: proxyInstanceCounts?.[deleteTarget.id] ?? 0,
                accountCount: proxyAccountCounts?.[deleteTarget.id] ?? 0,
                defaultNote:
                  platformDefaultProxy?.mode === "profile" && platformDefaultProxy.profileId === deleteTarget.id
                    ? platformDefaultProxy.failClosed
                      ? t("aiWorkbench:proxyPool.deleteDefaultFailClosedNote")
                      : t("aiWorkbench:proxyPool.deleteDefaultResetNote")
                    : "",
              })
            : ""
        }
        confirmLabel={t("aiWorkbench:proxyPool.deleteConfirmBtn")}
        onCancel={() => {
          if (!deleteBusyRef.current) setDeleteTarget(null);
        }}
        onConfirm={() => void handleConfirmDelete()}
      />
    </MoteHaloDialogFrame>
  );
};
