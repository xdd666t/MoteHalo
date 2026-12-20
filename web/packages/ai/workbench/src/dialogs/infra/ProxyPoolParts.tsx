import React from "react";
import { Activity, CheckCircle2, Edit3, Loader2, Plus, ShieldCheck, Trash2, XCircle } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloInput } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { ProxyProfileView } from "@motehalo/ai-sdk";

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface-subtle)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

export interface ProxyPoolFormState {
  editingId?: string;
  editingHasPwd: boolean;
  name: string;
  rawUrl: string;
  scheme: string;
  host: string;
  port: string;
  username: string;
  password: string;
  clearPassword: boolean;
  expectedCountry: string;
  bypassList: string;
  notes: string;
}

export interface ProxyProfileListProps {
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly editingId?: string;
  readonly probingId: string | null;
  readonly onProbe: (id: string) => void;
  readonly onEdit: (p: ProxyProfileView) => void;
  readonly onDelete: (id: string) => void;
}

export const ProxyProfileList: React.FC<ProxyProfileListProps> = ({
  proxyProfiles,
  editingId,
  probingId,
  onProbe,
  onEdit,
  onDelete,
}) => {
  useAppLocale();
  return (
  <div className="flex min-h-0 flex-col gap-2 overflow-y-auto pr-1 md:col-span-7">
    {proxyProfiles.length === 0 ? (
      <div
        className="flex flex-1 flex-col items-center justify-center gap-1.5 rounded-[12px] p-6 text-center"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px dashed var(--motehalo-border-strong)" }}
      >
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>{t("aiWorkbench:proxyPool.emptyTitle")}</div>
        <p className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:proxyPool.emptyDesc")}
        </p>
      </div>
    ) : (
      proxyProfiles.map((p) => {
        const probe = p.lastProbe;
        const isEditing = editingId === p.id;
        const probing = probingId === p.id;
        return (
          <div
            key={p.id}
            data-testid={`proxy-profile-item-${p.id}`}
            className="flex flex-col gap-1.5 rounded-[11px] p-2.5"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              border: isEditing ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>{p.name}</span>
                  <MoteHaloBadge tone="accent">{p.scheme.toUpperCase()}</MoteHaloBadge>
                  {p.expectedCountry && <MoteHaloBadge tone="neutral">{t("aiWorkbench:proxyPool.expectedBadge", { country: p.expectedCountry })}</MoteHaloBadge>}
                  {p.hasPassword && <MoteHaloBadge tone="purple">{t("aiWorkbench:proxyPool.encryptedAuthBadge")}</MoteHaloBadge>}
                </div>
                <div className="mt-0.5 truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {p.displayEndpoint}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1">
                <MoteHaloIconButton size="sm" title={t("aiWorkbench:proxyPool.probeTitle")} aria-label={t("aiWorkbench:proxyPool.probeAria", { name: p.name })} disabled={probing} onClick={() => onProbe(p.id)}>
                  {probing ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
                </MoteHaloIconButton>
                <MoteHaloIconButton size="sm" title={t("aiWorkbench:proxyPool.editTitle")} aria-label={t("aiWorkbench:proxyPool.editAria", { name: p.name })} onClick={() => onEdit(p)}>
                  <Edit3 size={12} />
                </MoteHaloIconButton>
                <MoteHaloIconButton size="sm" variant="danger" title={t("aiWorkbench:proxyPool.deleteTitle")} aria-label={t("aiWorkbench:proxyPool.deleteAria", { name: p.name })} onClick={() => onDelete(p.id)}>
                  <Trash2 size={12} />
                </MoteHaloIconButton>
              </div>
            </div>

            {probe && (
              <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
                {probe.reachable ? (
                  <>
                    <MoteHaloBadge tone={probe.countryMatched ? "success" : "warning"}>
                      <CheckCircle2 size={10} className="mr-0.5 inline" />
                      {probe.exitIp} {probe.countryCode ? `· ${probe.countryCode}` : ""} ({probe.latencyMs}ms)
                    </MoteHaloBadge>
                    {!probe.countryMatched && p.expectedCountry && (
                      <span style={{ color: "var(--motehalo-warning)" }}>{t("aiWorkbench:proxyPool.countryMismatchDesc", { country: p.expectedCountry })}</span>
                    )}
                    {probe.isp && (
                      <span className="truncate" style={{ color: "var(--motehalo-text-tertiary)" }}>{probe.isp}</span>
                    )}
                  </>
                ) : (
                  <MoteHaloBadge tone="danger">
                    <XCircle size={10} className="mr-0.5 inline" />
                    {t("aiWorkbench:proxyPool.unreachable", { err: probe.error || t("aiWorkbench:proxyPool.connectFailed") })}
                  </MoteHaloBadge>
                )}
              </div>
            )}
          </div>
        );
      })
    )}
  </div>
  );
};

export interface ProxyProfileEditorFormProps {
  readonly form: ProxyPoolFormState;
  readonly saving: boolean;
  readonly onPatch: (patch: Partial<ProxyPoolFormState>) => void;
  readonly onRawUrlChange: (val: string) => void;
  readonly onReset: () => void;
  readonly onSave: () => void;
}

export const ProxyProfileEditorForm: React.FC<ProxyProfileEditorFormProps> = ({
  form,
  saving,
  onPatch,
  onRawUrlChange,
  onReset,
  onSave,
}) => {
  useAppLocale();
  return (
  <div
    className="flex flex-col gap-2 overflow-y-auto rounded-[12px] p-3 md:col-span-5"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-center justify-between">
      <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {form.editingId ? t("aiWorkbench:proxyPool.formEditTitle") : t("aiWorkbench:proxyPool.formCreateTitle")}
      </span>
      {form.editingId && (
        <button type="button" onClick={onReset} className="cursor-pointer text-[11px] hover:underline" style={{ color: "var(--motehalo-accent)" }}>
          {t("aiWorkbench:proxyPool.switchToCreate")}
        </button>
      )}
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.nameLabel")}</label>
      <MoteHaloInput value={form.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder={t("aiWorkbench:proxyPool.namePlaceholder")} />
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.rawUrlLabel")}</label>
      <MoteHaloInput value={form.rawUrl} onChange={(e) => onRawUrlChange(e.target.value)} placeholder="socks5h://user:pass@1.2.3.4:1080" />
    </div>

    <div className="grid grid-cols-12 gap-1.5">
      <div className="col-span-4">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.schemeLabel")}</label>
        <select
          aria-label={t("aiWorkbench:proxyPool.schemeAria")}
          value={form.scheme}
          onChange={(e) => onPatch({ scheme: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2 text-xs outline-none"
          style={selectStyle}
        >
          <option value="socks5h">socks5h</option>
          <option value="socks5">socks5</option>
          <option value="http">http</option>
          <option value="https">https</option>
        </select>
      </div>
      <div className="col-span-5">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.hostLabel")}</label>
        <MoteHaloInput value={form.host} onChange={(e) => onPatch({ host: e.target.value })} placeholder="127.0.0.1" />
      </div>
      <div className="col-span-3">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.portLabel")}</label>
        <MoteHaloInput value={form.port} onChange={(e) => onPatch({ port: e.target.value })} placeholder="1080" />
      </div>
    </div>

    <div className="grid grid-cols-2 gap-1.5">
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.usernameLabel")}</label>
        <MoteHaloInput value={form.username} onChange={(e) => onPatch({ username: e.target.value })} placeholder={t("aiWorkbench:proxyPool.usernamePlaceholder")} />
      </div>
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:proxyPool.passwordLabel")}{form.editingId && form.editingHasPwd ? t("aiWorkbench:proxyPool.passwordKeepHint") : t("aiWorkbench:proxyPool.passwordOptionalHint")}
        </label>
        <MoteHaloInput
          type="password"
          value={form.password}
          onChange={(e) => onPatch({ password: e.target.value, ...(e.target.value ? { clearPassword: false } : {}) })}
          placeholder={form.editingId && form.editingHasPwd ? "••••••••" : t("aiWorkbench:proxyPool.passwordPlaceholderEncrypted")}
        />
      </div>
    </div>

    {form.editingId && form.editingHasPwd && (
      <label className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        <input type="checkbox" checked={form.clearPassword} onChange={(e) => onPatch({ clearPassword: e.target.checked })} />
        {t("aiWorkbench:proxyPool.clearPassword")}
      </label>
    )}

    <div className="grid grid-cols-2 gap-1.5">
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.expectedCountryLabel")}</label>
        <MoteHaloInput
          value={form.expectedCountry}
          onChange={(e) => onPatch({ expectedCountry: e.target.value.toUpperCase() })}
          placeholder={t("aiWorkbench:proxyPool.expectedCountryPlaceholder")}
          maxLength={2}
        />
      </div>
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.notesLabel")}</label>
        <MoteHaloInput value={form.notes} onChange={(e) => onPatch({ notes: e.target.value })} placeholder={t("aiWorkbench:proxyPool.notesPlaceholder")} />
      </div>
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:proxyPool.bypassLabel")}</label>
      <MoteHaloInput value={form.bypassList} onChange={(e) => onPatch({ bypassList: e.target.value })} placeholder="localhost,127.0.0.1,::1,.local" />
    </div>

    <div className="mt-auto flex items-center justify-between gap-2 pt-2">
      <span className="flex items-center gap-1 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <ShieldCheck size={12} /> {t("aiWorkbench:proxyPool.securityHint")}
      </span>
      <MoteHaloButton
        size="sm"
        variant="primary"
        disabled={saving || !form.name.trim() || (!form.rawUrl.trim() && !form.host.trim())}
        icon={form.editingId ? undefined : <Plus size={12} />}
        data-testid="proxy-save-btn"
        onClick={onSave}
      >
        {form.editingId ? t("aiWorkbench:proxyPool.saveChanges") : t("aiWorkbench:proxyPool.addToPool")}
      </MoteHaloButton>
    </div>
  </div>
  );
};
