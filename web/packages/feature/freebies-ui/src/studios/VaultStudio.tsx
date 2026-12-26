import "../locales/zh-CN";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { Activity, Loader2, MoreHorizontal, SlidersHorizontal, Sparkles, Square } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloConfirmDialog,
  MoteHaloDropdownMenu,
  MoteHaloDropdownMenuContent,
  MoteHaloDropdownMenuItem,
  MoteHaloDropdownMenuTrigger,
  MoteHaloInput,
  MoteHaloToolbar,
} from "@motehalo/core-design-system";
import { FreebiesStoreContext } from "../store/freebiesStore";
import type { OfferItem, VaultKeyView, VaultProviderHint } from "../types";
import {
  VaultAssistStrips,
  VaultKeyCard,
  VaultKeyEditorDialog,
  type VaultKeyFormState,
} from "./VaultStudioParts";

export interface VaultStudioProps {
  readonly initialOffer: OfferItem | null;
  readonly onConsumeInitialOffer: () => void;
}

const EMPTY_FORM: VaultKeyFormState = {
  editingId: "",
  name: "",
  provider: "",
  apiStyle: "openai",
  baseUrl: "",
  apiKey: "",
  modelsText: "",
  dailyLimitText: "",
  expiresDate: "",
  proxyId: "",
  probeUrl: "",
  notes: "",
};

export const VaultStudio: React.FC<VaultStudioProps> = ({ initialOffer, onConsumeInitialOffer }) => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const snapshot = FreebiesStoreContext.useSelector((s) => s.snapshot);
  const runningBatch = FreebiesStoreContext.useSelector((s) => s.runningBatch);
  const importingKey = FreebiesStoreContext.useSelector((s) => s.importingKey);
  const busyKeyIds = FreebiesStoreContext.useSelector((s) => s.busyKeyIds);
  const upsertVaultKey = FreebiesStoreContext.useSelector((s) => s.upsertVaultKey);
  const smartImportVaultKey = FreebiesStoreContext.useSelector((s) => s.smartImportVaultKey);
  const deleteVaultKey = FreebiesStoreContext.useSelector((s) => s.deleteVaultKey);
  const probeVaultKey = FreebiesStoreContext.useSelector((s) => s.probeVaultKey);
  const probeAllVaultKeys = FreebiesStoreContext.useSelector((s) => s.probeAllVaultKeys);
  const cancelTask = FreebiesStoreContext.useSelector((s) => s.cancelTask);
  const copyVaultSnippet = FreebiesStoreContext.useSelector((s) => s.copyVaultSnippet);

  const [pasteInput, setPasteInput] = useState("");
  const [pendingBaseUrlPick, setPendingBaseUrlPick] = useState<{
    raw: string;
    keyMask: string;
    providers: readonly VaultProviderHint[];
  } | null>(null);
  const [customBaseUrl, setCustomBaseUrl] = useState("");
  const [offerAssist, setOfferAssist] = useState<OfferItem | null>(null);
  const [offerKeyInput, setOfferKeyInput] = useState("");
  const [dialogOpen, setDialogOpen] = useState(false);
  const [form, setForm] = useState<VaultKeyFormState>(EMPTY_FORM);
  const [deleteKeyTarget, setDeleteKeyTarget] = useState<VaultKeyView | null>(null);
  const [deletingKey, setDeletingKey] = useState(false);
  const deleteKeyBusyRef = useRef(false);

  const handleConfirmDeleteKey = async () => {
    if (!deleteKeyTarget || deleteKeyBusyRef.current) return;
    const targetId = deleteKeyTarget.id;
    deleteKeyBusyRef.current = true;
    setDeletingKey(true);
    try {
      await deleteVaultKey(targetId);
      setDeleteKeyTarget(null);
    } finally {
      deleteKeyBusyRef.current = false;
      setDeletingKey(false);
    }
  };

  useEffect(() => {
    if (!initialOffer) return;
    setOfferAssist(initialOffer);
    setOfferKeyInput("");
    onConsumeInitialOffer();
  }, [initialOffer, onConsumeInitialOffer]);

  const keys = snapshot?.vaultKeys ?? [];
  const proxyOptions = useMemo(
    () => [
      { value: "", label: t("freebies:vault.followSystemProxy") },
      { value: "direct", label: t("freebies:vault.forceDirect") },
      ...(snapshot?.proxies ?? []).map((p) => ({ value: p.id, label: `${p.name} (${p.scheme}://${p.host}:${p.port})` })),
    ],
    [snapshot?.proxies, locale],
  );

  const clearSmartPaste = () => {
    setPasteInput("");
    setPendingBaseUrlPick(null);
    setCustomBaseUrl("");
  };

  const handleSmartImport = async () => {
    const raw = pasteInput.trim();
    if (!raw || importingKey) return;
    const res = await smartImportVaultKey({ raw });
    if (!res) return;
    if (res.status === "saved") clearSmartPaste();
    else if (res.status === "needs_base_url") {
      setPendingBaseUrlPick({ raw, keyMask: res.detectedKeyMask || "sk-••••", providers: res.suggestedProviders ?? [] });
    }
  };

  const handleCompleteWithProvider = async (hint: VaultProviderHint) => {
    if (!pendingBaseUrlPick) return;
    const res = await smartImportVaultKey({
      raw: pendingBaseUrlPick.raw,
      overrideBaseUrl: hint.baseUrl,
      overrideName: hint.name,
      overrideProvider: hint.name,
      overrideApiStyle: hint.apiStyle,
    });
    if (res?.status === "saved") clearSmartPaste();
  };

  const handleCompleteWithCustomUrl = async () => {
    if (!pendingBaseUrlPick || !customBaseUrl.trim()) return;
    const res = await smartImportVaultKey({ raw: pendingBaseUrlPick.raw, overrideBaseUrl: customBaseUrl.trim() });
    if (res?.status === "saved") clearSmartPaste();
  };

  const handleCompleteOfferKey = async () => {
    if (!offerAssist || !offerKeyInput.trim()) return;
    let fallbackBase = "";
    try {
      if (offerAssist.claimUrl.startsWith("http")) fallbackBase = new URL(offerAssist.claimUrl).origin + "/v1";
    } catch {
      fallbackBase = "";
    }
    const res = await smartImportVaultKey({
      raw: offerKeyInput.trim(),
      overrideBaseUrl: fallbackBase || undefined,
      overrideName: offerAssist.title,
      overrideProvider: offerAssist.provider,
      linkedOfferId: offerAssist.id,
      dailyLimitText: offerAssist.valueText,
      expiresAt: offerAssist.deadlineAt || 0,
      notes: offerAssist.howToClaim,
    });
    if (res?.status === "saved") {
      setOfferAssist(null);
      setOfferKeyInput("");
    } else if (res?.status === "needs_base_url") {
      setOfferAssist(null);
      setPendingBaseUrlPick({ raw: offerKeyInput.trim(), keyMask: res.detectedKeyMask || "sk-••••", providers: res.suggestedProviders ?? [] });
    }
  };

  const openEdit = (k: VaultKeyView) => {
    setForm({
      editingId: k.id,
      name: k.name,
      provider: k.provider,
      apiStyle: k.apiStyle,
      baseUrl: k.baseUrl,
      apiKey: "",
      modelsText: (k.freeModels ?? []).join(", "),
      dailyLimitText: k.dailyLimitText || "",
      expiresDate: k.expiresAt && Number.isFinite(k.expiresAt) ? new Date(k.expiresAt).toISOString().slice(0, 10) : "",
      proxyId: k.proxyId || "",
      probeUrl: k.probeUrl || "",
      notes: k.notes || "",
    });
    setDialogOpen(true);
  };

  const handleSaveDialog = async () => {
    const expiresAt = form.expiresDate ? new Date(`${form.expiresDate}T23:59:59+08:00`).getTime() : 0;
    const freeModels = form.modelsText.split(/[,，\n]/).map((s) => s.trim()).filter(Boolean);
    const ok = await upsertVaultKey({
      id: form.editingId || undefined,
      name: form.name.trim(),
      provider: form.provider.trim(),
      apiStyle: form.apiStyle,
      baseUrl: form.baseUrl.trim(),
      apiKey: form.apiKey.trim() || undefined,
      freeModels,
      dailyLimitText: form.dailyLimitText.trim(),
      expiresAt: Number.isFinite(expiresAt) ? expiresAt : 0,
      proxyId: form.proxyId,
      probeUrl: form.probeUrl.trim(),
      notes: form.notes.trim(),
    });
    if (ok) setDialogOpen(false);
  };

  return (
    <div className="flex flex-col gap-3.5 p-4" data-testid="freebies-vault-studio">
      <MoteHaloToolbar className="flex-wrap">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <MoteHaloInput
            data-testid="freebies-smart-key-input"
            value={pasteInput}
            onChange={(e) => setPasteInput(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); void handleSmartImport(); } }}
            placeholder={t("freebies:vault.smartPlaceholder")}
            className="h-8 min-w-[200px] flex-1 text-xs"
          />
          <MoteHaloButton
            data-testid="freebies-smart-key-submit"
            size="sm"
            variant="primary"
            className="shrink-0 whitespace-nowrap"
            disabled={importingKey || !pasteInput.trim()}
            icon={importingKey ? <Loader2 size={13} className="animate-spin" /> : <Sparkles size={13} />}
            onClick={() => void handleSmartImport()}
          >
            {t(importingKey ? "freebies:vault.importing" : "freebies:vault.smartImport")}
          </MoteHaloButton>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {keys.length > 0 && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={runningBatch ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <Activity size={13} />}
              data-testid="vault-probe-all-btn"
              onClick={() => (runningBatch ? void cancelTask("probe_all_vault_keys") : void probeAllVaultKeys())}
            >
              {t(runningBatch ? "freebies:vault.stopProbeAll" : "freebies:vault.probeAll")}
            </MoteHaloButton>
          )}
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="secondary" aria-label={t("freebies:vault.moreActions")}><MoreHorizontal size={14} /></MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => { setForm(EMPTY_FORM); setDialogOpen(true); }}>
                <span className="inline-flex items-center gap-1.5"><SlidersHorizontal size={12} /> {t("freebies:vault.advancedForm")}</span>
              </MoteHaloDropdownMenuItem>
            </MoteHaloDropdownMenuContent>
          </MoteHaloDropdownMenu>
        </div>
      </MoteHaloToolbar>

      <VaultAssistStrips
        offerAssist={offerAssist}
        offerKeyInput={offerKeyInput}
        pendingBaseUrlPick={pendingBaseUrlPick}
        customBaseUrl={customBaseUrl}
        importingKey={importingKey}
        onOpenExternal={(url) => void env.backend.call("host.openExternal", { url })}
        onChangeOfferKey={setOfferKeyInput}
        onCompleteOfferKey={() => void handleCompleteOfferKey()}
        onDismissOfferAssist={() => setOfferAssist(null)}
        onPickProvider={(hint) => void handleCompleteWithProvider(hint)}
        onChangeCustomBaseUrl={setCustomBaseUrl}
        onCompleteCustomUrl={() => void handleCompleteWithCustomUrl()}
        onDismissBaseUrlPick={() => setPendingBaseUrlPick(null)}
      />

      {keys.length === 0 ? (
        <MoteHaloCard className="flex flex-col items-center justify-center gap-2 py-12 text-center">
          <div className="text-sm font-medium">{t("freebies:vault.emptyTitle")}</div>
          <p className="max-w-md text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("freebies:vault.emptyDesc")}
          </p>
        </MoteHaloCard>
      ) : (
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))", gap: "12px" }}>
          {keys.map((k) => (
            <VaultKeyCard
              key={k.id}
              item={k}
              busy={Boolean(busyKeyIds[k.id])}
              onProbe={(id) => void probeVaultKey(id)}
              onCopySnippet={(id, kind) => void copyVaultSnippet(id, kind)}
              onEdit={openEdit}
              onDelete={(item) => setDeleteKeyTarget(item)}
            />
          ))}
        </div>
      )}

      <VaultKeyEditorDialog
        open={dialogOpen}
        form={form}
        proxyOptions={proxyOptions}
        onPatch={(patch) => setForm((prev) => ({ ...prev, ...patch }))}
        onClose={() => setDialogOpen(false)}
        onSave={() => void handleSaveDialog()}
      />
      <MoteHaloConfirmDialog
        open={deleteKeyTarget !== null}
        danger
        busy={deletingKey}
        title={t("freebies:vault.confirmDeleteKeyTitle")}
        description={
          deleteKeyTarget
            ? t("freebies:vault.confirmDeleteKeyDesc", {
                name: deleteKeyTarget.name,
                mask: deleteKeyTarget.keyMask || t("freebies:vault.noKey"),
              })
            : ""
        }
        confirmLabel={t("freebies:vault.confirmDeleteKeyBtn")}
        onCancel={() => {
          if (!deleteKeyBusyRef.current) setDeleteKeyTarget(null);
        }}
        onConfirm={() => void handleConfirmDeleteKey()}
      />
    </div>
  );
};
