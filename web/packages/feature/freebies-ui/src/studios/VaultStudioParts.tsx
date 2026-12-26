import "../locales/zh-CN";
import React from "react";
import { Copy, Edit3, ExternalLink, MoreHorizontal, RefreshCw, Trash2, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloDialogFrame,
  MoteHaloDropdownMenu,
  MoteHaloDropdownMenuContent,
  MoteHaloDropdownMenuItem,
  MoteHaloDropdownMenuSeparator,
  MoteHaloDropdownMenuTrigger,
  MoteHaloInput,
  MoteHaloSelect,
} from "@motehalo/core-design-system";
import {
  formatDeadlineCountdown,
  formatShortTime,
  type OfferItem,
  type VaultKeyView,
  type VaultProviderHint,
} from "../types";

const STATUS_BADGE: Record<
  VaultKeyView["status"],
  { labelKey: string; tone: "neutral" | "success" | "warning" | "danger" }
> = {
  unknown: { labelKey: "freebies:vault.statusUnknown", tone: "neutral" },
  healthy: { labelKey: "freebies:vault.statusHealthy", tone: "success" },
  expiring: { labelKey: "freebies:vault.statusExpiring", tone: "warning" },
  expired: { labelKey: "freebies:vault.statusExpired", tone: "danger" },
  error: { labelKey: "freebies:vault.statusError", tone: "danger" },
};

export interface VaultKeyFormState {
  editingId: string;
  name: string;
  provider: string;
  apiStyle: "openai" | "anthropic" | "gemini" | "custom";
  baseUrl: string;
  apiKey: string;
  modelsText: string;
  dailyLimitText: string;
  expiresDate: string;
  proxyId: string;
  probeUrl: string;
  notes: string;
}

export const VaultAssistStrips: React.FC<{
  readonly offerAssist: OfferItem | null;
  readonly offerKeyInput: string;
  readonly pendingBaseUrlPick: { raw: string; keyMask: string; providers: readonly VaultProviderHint[] } | null;
  readonly customBaseUrl: string;
  readonly importingKey: boolean;
  readonly onOpenExternal: (url: string) => void;
  readonly onChangeOfferKey: (v: string) => void;
  readonly onCompleteOfferKey: () => void;
  readonly onDismissOfferAssist: () => void;
  readonly onPickProvider: (hint: VaultProviderHint) => void;
  readonly onChangeCustomBaseUrl: (v: string) => void;
  readonly onCompleteCustomUrl: () => void;
  readonly onDismissBaseUrlPick: () => void;
}> = ({
  offerAssist,
  offerKeyInput,
  pendingBaseUrlPick,
  customBaseUrl,
  importingKey,
  onOpenExternal,
  onChangeOfferKey,
  onCompleteOfferKey,
  onDismissOfferAssist,
  onPickProvider,
  onChangeCustomBaseUrl,
  onCompleteCustomUrl,
  onDismissBaseUrlPick,
}) => {
  useAppLocale();
  return (
  <>
    {offerAssist && (
      <MoteHaloCard data-testid="freebies-offer-key-assist" className="flex flex-col gap-2.5 p-3.5" style={{ backgroundColor: "var(--motehalo-accent-soft)", borderColor: "var(--motehalo-accent)" }}>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="text-xs font-semibold">{t("freebies:vault.offerAssistTitle", { title: offerAssist.title })}</div>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("freebies:vault.offerAssistDesc")}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {offerAssist.claimUrl && (
              <MoteHaloButton size="sm" variant="secondary" icon={<ExternalLink size={12} />} onClick={() => onOpenExternal(offerAssist.claimUrl)}>
                {t("freebies:vault.openClaimSite")}
              </MoteHaloButton>
            )}
            <MoteHaloButton size="sm" variant="ghost" className="px-1.5" aria-label={t("freebies:vault.closeAssistAria")} onClick={onDismissOfferAssist}>
              <X size={13} />
            </MoteHaloButton>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <MoteHaloInput
            value={offerKeyInput}
            onChange={(e) => onChangeOfferKey(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); onCompleteOfferKey(); } }}
            placeholder={t("freebies:vault.offerKeyPlaceholder")}
            className="h-8 flex-1 text-xs"
          />
          <MoteHaloButton size="sm" variant="primary" disabled={importingKey || !offerKeyInput.trim()} onClick={onCompleteOfferKey}>
            {t("freebies:vault.saveAndProbe")}
          </MoteHaloButton>
        </div>
      </MoteHaloCard>
    )}

    {pendingBaseUrlPick && (
      <MoteHaloCard data-testid="freebies-provider-pick-strip" className="flex flex-col gap-2.5 p-3.5" style={{ backgroundColor: "var(--motehalo-warning-soft)", borderColor: "var(--motehalo-warning)" }}>
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold">
            {t("freebies:vault.pickProviderPrompt", { mask: pendingBaseUrlPick.keyMask })}
          </span>
          <MoteHaloButton size="sm" variant="ghost" className="px-1.5" aria-label={t("freebies:vault.cancelPickProviderAria")} onClick={onDismissBaseUrlPick}>
            <X size={13} />
          </MoteHaloButton>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {pendingBaseUrlPick.providers.map((hint) => (
            <MoteHaloButton key={hint.id} size="sm" variant="secondary" disabled={importingKey} onClick={() => onPickProvider(hint)}>
              {hint.name}
            </MoteHaloButton>
          ))}
        </div>
        <div className="flex items-center gap-2">
          <MoteHaloInput
            value={customBaseUrl}
            onChange={(e) => onChangeCustomBaseUrl(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); onCompleteCustomUrl(); } }}
            placeholder={t("freebies:vault.customBaseUrlPlaceholder")}
            className="h-8 flex-1 text-xs"
          />
          <MoteHaloButton size="sm" variant="primary" disabled={importingKey || !customBaseUrl.trim()} onClick={onCompleteCustomUrl}>
            {t("freebies:vault.finishImport")}
          </MoteHaloButton>
        </div>
      </MoteHaloCard>
    )}
  </>
  );
};

export const VaultKeyCard: React.FC<{
  readonly item: VaultKeyView;
  readonly busy: boolean;
  readonly onProbe: (id: string) => void;
  readonly onCopySnippet: (id: string, kind: "env" | "claude_code" | "curl" | "raw_key") => void;
  readonly onEdit: (item: VaultKeyView) => void;
  readonly onDelete: (item: VaultKeyView) => void;
}> = ({ item: k, busy, onProbe, onCopySnippet, onEdit, onDelete }) => {
  useAppLocale();
  const sb = STATUS_BADGE[k.status] ?? STATUS_BADGE.unknown;
  const expText = formatDeadlineCountdown(k.expiresAt);
  return (
    <MoteHaloCard className="flex flex-col justify-between p-3.5">
      <div>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-center gap-1.5">
              <span className="min-w-0 flex-1 truncate text-[13px] font-semibold" title={k.name}>{k.name}</span>
              <MoteHaloBadge tone={sb.tone} dot className="shrink-0 whitespace-nowrap">{t(sb.labelKey)}</MoteHaloBadge>
            </div>
            <div className="mt-1 truncate font-mono text-[11px]" title={k.baseUrl} style={{ color: "var(--motehalo-text-tertiary)" }}>{k.baseUrl}</div>
          </div>
          <span className="shrink-0 font-mono text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {k.keyMask || t("freebies:vault.noKey")}
          </span>
        </div>

        <div className="mt-2.5 flex flex-wrap items-center gap-2 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {expText && <MoteHaloBadge tone={k.expiringSoon ? "warning" : "neutral"} className="shrink-0 whitespace-nowrap">{expText}</MoteHaloBadge>}
          {k.lastBalanceText && <MoteHaloBadge tone="accent">{k.lastBalanceText}</MoteHaloBadge>}
          {(k.lastModelsCount ?? 0) > 0 && <span>{t("freebies:vault.modelsCount", { count: k.lastModelsCount ?? 0 })}</span>}
          {(k.lastLatencyMs ?? 0) > 0 && <span className="font-mono">{k.lastLatencyMs}ms</span>}
          {k.dailyLimitText && <span>{k.dailyLimitText}</span>}
        </div>

        {(k.freeModels ?? []).length > 0 && (
          <div className="mt-2 flex flex-wrap gap-1">
            {(k.freeModels ?? []).slice(0, 5).map((m) => (
              <span key={m} className="rounded px-1.5 py-0.5 font-mono text-[10px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}>
                {m}
              </span>
            ))}
          </div>
        )}

        {k.lastError && <div className="mt-2 truncate text-[11px]" style={{ color: "var(--motehalo-danger-text)" }}>{k.lastError}</div>}
      </div>

      <div className="mt-3 flex items-center justify-between gap-2 border-t pt-2.5" style={{ borderColor: "var(--motehalo-border)" }}>
        <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{t("freebies:vault.lastProbe", { time: formatShortTime(k.lastProbeAt) })}</span>
        <div className="flex items-center gap-1">
          <MoteHaloButton size="sm" variant="ghost" className="h-7 px-2 text-[11px]" disabled={busy} icon={<RefreshCw size={12} className={busy ? "animate-spin" : ""} />} onClick={() => onProbe(k.id)}>
            {t("freebies:vault.probe")}
          </MoteHaloButton>
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="soft" className="h-7 px-2 text-[11px]" icon={<Copy size={12} />}>{t("freebies:vault.copySnippet")}</MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "env")}>{t("freebies:vault.copyEnv")}</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "claude_code")}>{t("freebies:vault.copyClaudeCode")}</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "curl")}>{t("freebies:vault.copyCurl")}</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "raw_key")}>{t("freebies:vault.copyRawKey")}</MoteHaloDropdownMenuItem>
            </MoteHaloDropdownMenuContent>
          </MoteHaloDropdownMenu>
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="ghost" className="h-7 px-1.5" aria-label={t("freebies:vault.moreActions")}><MoreHorizontal size={13} /></MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => onEdit(k)}>
                <span className="inline-flex items-center gap-1.5"><Edit3 size={12} /> {t("freebies:vault.editDetails")}</span>
              </MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuSeparator />
              <MoteHaloDropdownMenuItem danger onSelect={() => onDelete(k)}>
                <span className="inline-flex items-center gap-1.5"><Trash2 size={12} /> {t("freebies:vault.deleteEntry")}</span>
              </MoteHaloDropdownMenuItem>
            </MoteHaloDropdownMenuContent>
          </MoteHaloDropdownMenu>
        </div>
      </div>
    </MoteHaloCard>
  );
};

export const VaultKeyEditorDialog: React.FC<{
  readonly open: boolean;
  readonly form: VaultKeyFormState;
  readonly proxyOptions: readonly { readonly value: string; readonly label: string }[];
  readonly onPatch: (patch: Partial<VaultKeyFormState>) => void;
  readonly onClose: () => void;
  readonly onSave: () => void;
}> = ({ open, form, proxyOptions, onPatch, onClose, onSave }) => {
  useAppLocale();
  return (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={t(form.editingId ? "freebies:vault.dialogTitleEdit" : "freebies:vault.dialogTitleCreate")}
    subtitle={t("freebies:vault.dialogSubtitle")}
    size="md"
    footer={
      <>
        <MoteHaloButton size="sm" variant="secondary" onClick={onClose}>{t("freebies:vault.cancel")}</MoteHaloButton>
        <MoteHaloButton size="sm" variant="primary" disabled={!form.name.trim() || !form.baseUrl.trim()} onClick={onSave}>{t("freebies:vault.saveEncrypted")}</MoteHaloButton>
      </>
    }
  >
    <div className="flex flex-col gap-2.5 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={form.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder={t("freebies:vault.namePlaceholder")} />
        <MoteHaloInput value={form.provider} onChange={(e) => onPatch({ provider: e.target.value })} placeholder={t("freebies:vault.providerPlaceholder")} />
      </div>
      <div className="grid grid-cols-3 gap-2">
        <MoteHaloSelect
          value={form.apiStyle}
          onValueChange={(v) => onPatch({ apiStyle: v as VaultKeyFormState["apiStyle"] })}
          options={[
            { value: "openai", label: t("freebies:vault.styleOpenAI") },
            { value: "anthropic", label: "Anthropic" },
            { value: "gemini", label: "Gemini" },
            { value: "custom", label: t("freebies:vault.styleCustom") },
          ]}
        />
        <div className="col-span-2">
          <MoteHaloInput value={form.baseUrl} onChange={(e) => onPatch({ baseUrl: e.target.value })} placeholder={t("freebies:vault.baseUrlPlaceholder")} />
        </div>
      </div>
      <MoteHaloInput
        type="password"
        value={form.apiKey}
        onChange={(e) => onPatch({ apiKey: e.target.value })}
        placeholder={t(form.editingId ? "freebies:vault.apiKeyEditPlaceholder" : "freebies:vault.apiKeyNewPlaceholder")}
      />
      <MoteHaloInput value={form.modelsText} onChange={(e) => onPatch({ modelsText: e.target.value })} placeholder={t("freebies:vault.modelsPlaceholder")} />
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={form.dailyLimitText} onChange={(e) => onPatch({ dailyLimitText: e.target.value })} placeholder={t("freebies:vault.limitPlaceholder")} />
        <MoteHaloInput type="date" value={form.expiresDate} onChange={(e) => onPatch({ expiresDate: e.target.value })} />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloSelect value={form.proxyId} onValueChange={(v) => onPatch({ proxyId: v })} options={proxyOptions} />
        <MoteHaloInput value={form.probeUrl} onChange={(e) => onPatch({ probeUrl: e.target.value })} placeholder={t("freebies:vault.probeUrlPlaceholder")} />
      </div>
      <MoteHaloInput value={form.notes} onChange={(e) => onPatch({ notes: e.target.value })} placeholder={t("freebies:vault.notesPlaceholder")} />
    </div>
  </MoteHaloDialogFrame>
  );
};
