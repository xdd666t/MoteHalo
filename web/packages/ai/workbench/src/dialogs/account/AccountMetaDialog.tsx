import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Eraser, FolderPlus, Plus, RotateCcw, Tags, X } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  maskIdentity,
  planBadgeTone,
  type AccountGroup,
  type AccountTag,
  type DeviceFingerprintProfile,
  type ProxyBindingConfig,
  type ProxyProbeResult,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { TagSelector } from "../../components/TagSelector";
import {
  AccountMetaNetworkSection,
  areProxyDraftsEqual,
  proxyConfigFromDraft,
  proxyDraftFromConfig,
  validateProxyDraft,
  type AccountProxyDraft,
} from "./meta/AccountMetaNetworkSection";

export interface AccountMetaDialogProps {
  readonly open?: boolean;
  readonly account: PublicAccountEnvelope | null | undefined;
  readonly groups: readonly AccountGroup[];
  readonly tags?: readonly AccountTag[];
  readonly fallbackTags?: readonly string[];
  readonly proxyProfiles?: readonly ProxyProfileView[];
  readonly fingerprintProfiles?: readonly DeviceFingerprintProfile[];
  readonly accountProxy?: ProxyBindingConfig;
  readonly accountFingerprintId?: string;
  readonly privacyMode?: boolean;
  readonly onClose: () => void;
  readonly onSaveMeta: (notes: string, tags: string[], groupId: string) => Promise<boolean>;
  readonly onSaveAccountProxy?: (
    platform: string,
    accountId: string,
    proxy: ProxyBindingConfig,
  ) => Promise<boolean>;
  readonly onSaveAccountFingerprint?: (
    platform: string,
    accountId: string,
    fingerprintId: string,
  ) => Promise<boolean>;
  readonly onCreateTag?: (platform: string, name: string) => Promise<string | null>;
  readonly onCreateGroup?: (platform: string, name: string) => Promise<string | null>;
  readonly onProbeProxy?: (binding: ProxyBindingConfig) => Promise<ProxyProbeResult | null>;
  readonly onGenerateFingerprint?: (name: string) => Promise<DeviceFingerprintProfile | null>;
  readonly onOpenTagManager?: () => void;
  readonly onOpenProxyPool?: () => void;
  readonly onOpenFingerprintVault?: () => void;
}

interface InitialSnapshot {
  readonly notes: string;
  readonly tags: readonly string[];
  readonly groupId: string;
  readonly proxy: AccountProxyDraft;
  readonly fingerprintId: string;
}

function areTagSetsEqual(a: readonly string[], b: readonly string[]): boolean {
  const norm = (list: readonly string[]) =>
    Array.from(new Set(list.map((t) => t.trim().toLowerCase()).filter(Boolean))).sort();
  const na = norm(a);
  const nb = norm(b);
  return na.length === nb.length && na.every((v, idx) => v === nb[idx]);
}

function reconcileTagsAfterRegistryChange(
  current: readonly string[],
  prev: readonly AccountTag[],
  next: readonly AccountTag[],
): string[] | null {
  if (prev.length === 0) return null;
  const nextById = new Map(next.map((t) => [t.id, t.name]));
  const renamed = new Map<string, string>();
  const deleted = new Set<string>();
  for (const oldTag of prev) {
    const nextName = nextById.get(oldTag.id);
    if (!nextName) deleted.add(oldTag.name.toLowerCase());
    else if (nextName !== oldTag.name) renamed.set(oldTag.name.toLowerCase(), nextName);
  }
  if (renamed.size === 0 && deleted.size === 0) return null;
  const out: string[] = [];
  const seen = new Set<string>();
  for (const item of current) {
    const lower = item.toLowerCase();
    if (deleted.has(lower)) continue;
    const mapped = renamed.get(lower) ?? item;
    const mk = mapped.toLowerCase();
    if (!seen.has(mk)) {
      seen.add(mk);
      out.push(mapped);
    }
  }
  return out;
}

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface-subtle)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

const MetaDialogHeader: React.FC<{
  readonly title: string;
  readonly account: PublicAccountEnvelope;
  readonly privacyMode: boolean;
  readonly onClose: () => void;
}> = ({ title, account, privacyMode, onClose }) => {
  const plugin = getAIPlatformPlugin(account.platform);
  const rawIdentity = account.projection.title || account.identity || account.id;
  const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
  return (
    <div
      className="flex items-center justify-between gap-3 px-5 py-3.5"
      style={{ borderBottom: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex min-w-0 flex-1 items-center gap-3">
        <span
          className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: softBg, color: accent }}
        >
          <PlatformBrandIcon platformId={account.platform} size={18} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <h2 className="text-[14.5px] font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
              {title}
            </h2>
            {account.projection.planLabel && (
              <MoteHaloBadge tone={planBadgeTone(account.projection.planLabel)}>
                {account.projection.planLabel}
              </MoteHaloBadge>
            )}
          </div>
          <div className="mt-0.5 truncate text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {maskIdentity(rawIdentity, privacyMode)}
          </div>
        </div>
      </div>
      <button
        type="button"
        onClick={onClose}
        aria-label={t("aiWorkbench:meta.closeAria")}
        data-testid="meta-dialog-close"
        className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] transition-colors cursor-pointer"
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <X size={16} />
      </button>
    </div>
  );
};

const GroupField: React.FC<{
  readonly platform: string;
  readonly groupId: string;
  readonly scopedGroups: readonly AccountGroup[];
  readonly disabled: boolean;
  readonly onChangeGroupId: (id: string) => void;
  readonly onCreateGroup?: (platform: string, name: string) => Promise<string | null>;
}> = ({ platform, groupId, scopedGroups, disabled, onChangeGroupId, onCreateGroup }) => {
  const [adding, setAdding] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [creating, setCreating] = useState(false);

  const handleCreate = async () => {
    const clean = draftName.trim();
    if (!onCreateGroup || !clean || creating) return;
    setCreating(true);
    try {
      const createdId = await onCreateGroup(platform, clean);
      if (createdId) {
        onChangeGroupId(createdId);
        setDraftName("");
        setAdding(false);
      }
    } finally {
      setCreating(false);
    }
  };

  return (
    <div>
      <div className="mb-1 flex items-center justify-between gap-2">
        <label htmlFor="meta-group-select" className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:meta.groupLabel")}
        </label>
        {onCreateGroup && (
          <button
            type="button"
            data-testid="meta-toggle-new-group"
            disabled={disabled}
            onClick={() => setAdding((v) => !v)}
            className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline disabled:opacity-50"
            style={{ color: "var(--motehalo-accent)" }}
          >
            <FolderPlus size={11} />
            <span>{adding ? t("aiWorkbench:meta.collapse") : t("aiWorkbench:meta.newGroup")}</span>
          </button>
        )}
      </div>
      <select
        id="meta-group-select"
        aria-label={t("aiWorkbench:meta.groupLabel")}
        disabled={disabled}
        value={groupId}
        onChange={(e) => onChangeGroupId(e.target.value)}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="">{t("aiWorkbench:meta.ungrouped")}</option>
        {scopedGroups.map((g) => (
          <option key={g.id} value={g.id}>
            {g.name}
          </option>
        ))}
      </select>
      {adding && onCreateGroup && (
        <div className="mt-1.5 flex items-center gap-1.5">
          <div className="min-w-0 flex-1">
            <MoteHaloInput
              autoFocus
              data-testid="meta-new-group-input"
              value={draftName}
              disabled={disabled || creating}
              placeholder={t("aiWorkbench:meta.newGroupPlaceholder")}
              onChange={(e) => setDraftName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.stopPropagation();
                  setAdding(false);
                  return;
                }
                if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  e.stopPropagation();
                  void handleCreate();
                }
              }}
            />
          </div>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            data-testid="meta-create-group-btn"
            disabled={disabled || creating || !draftName.trim()}
            icon={<Plus size={12} />}
            onClick={() => void handleCreate()}
          >
            {t("aiWorkbench:meta.createBtn")}
          </MoteHaloButton>
        </div>
      )}
    </div>
  );
};

export const AccountMetaDialog: React.FC<AccountMetaDialogProps> = ({
  open,
  account,
  groups,
  tags = [],
  fallbackTags = [],
  proxyProfiles = [],
  fingerprintProfiles = [],
  accountProxy,
  accountFingerprintId = "",
  privacyMode = false,
  onClose,
  onSaveMeta,
  onSaveAccountProxy,
  onSaveAccountFingerprint,
  onCreateTag,
  onCreateGroup,
  onProbeProxy,
  onGenerateFingerprint,
  onOpenTagManager,
  onOpenProxyPool,
  onOpenFingerprintVault,
}) => {
  useAppLocale();
  const isOpen = Boolean((open ?? Boolean(account)) && account);
  const accountKey = account ? `${account.platform}:${account.id}` : "";
  const [notes, setNotes] = useState("");
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [groupId, setGroupId] = useState("");
  const [proxyDraft, setProxyDraft] = useState<AccountProxyDraft>(() => proxyDraftFromConfig(accountProxy));
  const [fingerprintSelect, setFingerprintSelect] = useState("");
  const [initial, setInitial] = useState<InitialSnapshot>(() => ({
    notes: "",
    tags: [],
    groupId: "",
    proxy: proxyDraftFromConfig(accountProxy),
    fingerprintId: "",
  }));
  const [saving, setSaving] = useState(false);
  const prevScopedTagsRef = useRef<readonly AccountTag[]>([]);
  const extraSubmitRef = useRef<(() => Promise<boolean>) | null>(null);
  const wasOpenKeyRef = useRef("");

  const registerSubmit = useCallback((fn: (() => Promise<boolean>) | null) => {
    extraSubmitRef.current = fn;
  }, []);

  const plugin = account ? getAIPlatformPlugin(account.platform) : undefined;
  const customTitle = account ? plugin?.getAccountMetaTitle?.(account) : undefined;
  const extraNode = account
    ? plugin?.renderAccountMetaExtra?.({ account, notes, registerSubmit })
    : null;
  const hasExtra = Boolean(extraNode);
  const hasNetworkSection = Boolean(onSaveAccountProxy || onSaveAccountFingerprint);

  const scopedGroups = account ? groups.filter((g) => g.platform === account.platform) : [];
  const scopedRegisteredTags = useMemo(
    () =>
      account
        ? tags
            .filter((t) => t.platform === account.platform)
            .slice()
            .sort((a, b) => a.order - b.order || a.createdAt - b.createdAt)
        : [],
    [account, tags],
  );
  const availableTags = useMemo(() => {
    if (!account) return [];
    const out: string[] = [];
    const seen = new Set<string>();
    for (const t of [...scopedRegisteredTags.map((x) => x.name), ...fallbackTags]) {
      const lower = t.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      out.push(t);
    }
    return out;
  }, [account, scopedRegisteredTags, fallbackTags]);

  useEffect(() => {
    if (!isOpen || !account) {
      wasOpenKeyRef.current = "";
      return;
    }
    if (wasOpenKeyRef.current === accountKey) return;
    wasOpenKeyRef.current = accountKey;
    const snap: InitialSnapshot = {
      notes: account.notes ?? "",
      tags: [...(account.tags ?? [])],
      groupId: account.groupId ?? "",
      proxy: proxyDraftFromConfig(accountProxy),
      fingerprintId: accountFingerprintId || "",
    };
    setInitial(snap);
    setNotes(snap.notes);
    setSelectedTags([...snap.tags]);
    setGroupId(snap.groupId);
    setProxyDraft(snap.proxy);
    setFingerprintSelect(snap.fingerprintId);
    prevScopedTagsRef.current = scopedRegisteredTags;
    extraSubmitRef.current = null;
  }, [isOpen, accountKey, account, accountProxy, accountFingerprintId, scopedRegisteredTags]);

  useEffect(() => {
    if (!account) return;
    const prev = prevScopedTagsRef.current;
    prevScopedTagsRef.current = scopedRegisteredTags;
    setSelectedTags((cur) => reconcileTagsAfterRegistryChange(cur, prev, scopedRegisteredTags) ?? cur);
  }, [account, scopedRegisteredTags]);

  const metaDirty =
    notes.trim() !== initial.notes.trim() ||
    groupId !== initial.groupId ||
    !areTagSetsEqual(selectedTags, initial.tags);
  const proxyDirty = Boolean(onSaveAccountProxy && !areProxyDraftsEqual(proxyDraft, initial.proxy));
  const fpDirty = Boolean(onSaveAccountFingerprint && fingerprintSelect !== initial.fingerprintId);
  const dirtyCount = (metaDirty ? 1 : 0) + (proxyDirty ? 1 : 0) + (fpDirty ? 1 : 0);
  const proxyValidationError = proxyDirty ? validateProxyDraft(proxyDraft) : null;
  const canSubmit = !saving && !proxyValidationError && (dirtyCount > 0 || hasExtra);

  const handleReset = () => {
    setNotes(initial.notes);
    setSelectedTags([...initial.tags]);
    setGroupId(initial.groupId);
    setProxyDraft(initial.proxy);
    setFingerprintSelect(initial.fingerprintId);
  };

  const handleSubmit = async () => {
    if (!account || saving) return;
    if (proxyValidationError) {
      showMoteHaloToast(proxyValidationError);
      return;
    }
    if (dirtyCount === 0 && !hasExtra) return;
    setSaving(true);
    try {
      let ok = true;
      if (extraSubmitRef.current) ok = await extraSubmitRef.current();
      if (ok && (metaDirty || !hasNetworkSection)) {
        ok = await onSaveMeta(notes.trim(), selectedTags, groupId);
      }
      if (ok && proxyDirty && onSaveAccountProxy) {
        ok = await onSaveAccountProxy(account.platform, account.id, proxyConfigFromDraft(proxyDraft));
      }
      if (ok && fpDirty && onSaveAccountFingerprint) {
        ok = await onSaveAccountFingerprint(account.platform, account.id, fingerprintSelect);
      }
      if (ok) onClose();
    } finally {
      setSaving(false);
    }
  };

  const title = customTitle || t("aiWorkbench:meta.defaultTitle");
  const label = account ? account.projection.title || account.identity || account.id : "";

  return (
    <MoteHaloDialogFrame
      open={isOpen}
      onClose={onClose}
      title={title}
      size={hasNetworkSection ? undefined : "sm"}
      maxWidth={hasNetworkSection ? "min(820px, 94vw)" : undefined}
      surfaceStyle={hasNetworkSection ? { width: "min(820px, 94vw)" } : undefined}
      scrollable={!hasNetworkSection}
      bodyClassName={hasNetworkSection ? "flex min-h-0 flex-1 flex-col overflow-hidden px-5 py-3.5" : undefined}
      fixedHeight={
        hasNetworkSection
          ? hasExtra
            ? "min(660px, 90vh)"
            : "min(640px, 90vh)"
          : hasExtra
            ? "520px"
            : "420px"
      }
      testId="account-meta-dialog"
      customHeader={
        account ? (
          <MetaDialogHeader
            title={title}
            account={account}
            privacyMode={privacyMode}
            onClose={onClose}
          />
        ) : undefined
      }
      footer={
        <div className="flex w-full items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span data-testid="meta-dirty-hint">
              {dirtyCount > 0 ? t("aiWorkbench:meta.dirtyHint", { count: dirtyCount }) : t("aiWorkbench:meta.cleanHint")}
            </span>
            {dirtyCount > 0 && (
              <button
                type="button"
                data-testid="meta-reset-btn"
                disabled={saving}
                onClick={handleReset}
                className="inline-flex items-center gap-1 font-medium cursor-pointer hover:underline disabled:opacity-50"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                <RotateCcw size={11} />
                <span>{t("aiWorkbench:meta.resetBtn")}</span>
              </button>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <MoteHaloButton variant="secondary" onClick={onClose}>
              {t("aiWorkbench:meta.cancel")}
            </MoteHaloButton>
            <MoteHaloButton
              variant="primary"
              data-testid="meta-save-btn"
              disabled={!canSubmit}
              onClick={() => void handleSubmit()}
            >
              {t("aiWorkbench:meta.saveBtn")}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div
        className={
          hasNetworkSection
            ? "grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-y-auto md:grid-cols-12 md:overflow-hidden"
            : "flex flex-col gap-3"
        }
        onKeyDown={(e) => {
          if ((e.ctrlKey || e.metaKey) && e.key === "Enter" && canSubmit) {
            e.preventDefault();
            void handleSubmit();
          }
        }}
      >
        <div
          className={
            hasNetworkSection
              ? "flex min-h-0 flex-col gap-3 md:col-span-6 md:overflow-y-auto md:pr-1"
              : "flex flex-col gap-3"
          }
        >
          {extraNode}
          {account && (
            <GroupField
              platform={account.platform}
              groupId={groupId}
              scopedGroups={scopedGroups}
              disabled={saving}
              onChangeGroupId={setGroupId}
              onCreateGroup={onCreateGroup}
            />
          )}
          <div>
            <div className="mb-1 flex items-center justify-between gap-2">
              <label htmlFor="meta-notes-input" className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:meta.notesLabel")}
              </label>
              {notes && (
                <button
                  type="button"
                  data-testid="meta-clear-notes-btn"
                  disabled={saving}
                  onClick={() => setNotes("")}
                  className="inline-flex items-center gap-1 text-[10.5px] cursor-pointer hover:underline disabled:opacity-50"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  <Eraser size={10} />
                  <span>{t("aiWorkbench:meta.clearBtn")}</span>
                </button>
              )}
            </div>
            <textarea
              id="meta-notes-input"
              aria-label={t("aiWorkbench:meta.notesLabel")}
              data-testid="meta-notes-input"
              rows={3}
              disabled={saving}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder={t("aiWorkbench:meta.notesPlaceholder")}
              className="motehalo-focus-ring w-full resize-none rounded-[8px] px-2.5 py-2 text-xs leading-5 outline-none"
              style={selectStyle}
            />
          </div>
          <div>
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <label className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:meta.tagsLabel")}
              </label>
              {onOpenTagManager && (
                <button
                  type="button"
                  data-testid="meta-open-tag-manager"
                  onClick={onOpenTagManager}
                  className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
                  style={{ color: "var(--motehalo-accent)" }}
                >
                  <Tags size={11} />
                  <span>{t("aiWorkbench:meta.manageTags")}</span>
                </button>
              )}
            </div>
            <TagSelector
              availableTags={availableTags}
              selectedTags={selectedTags}
              onChangeSelected={setSelectedTags}
              onCreateTag={
                account && onCreateTag ? (tagName) => onCreateTag(account.platform, tagName) : undefined
              }
              disabled={saving}
              testIdPrefix="meta-tag-selector"
            />
          </div>
        </div>

        {hasNetworkSection && (
          <div className="min-h-0 md:col-span-6 md:overflow-y-auto md:pr-1">
            <AccountMetaNetworkSection
              accountLabel={label}
              showProxy={Boolean(onSaveAccountProxy)}
              showFingerprint={Boolean(onSaveAccountFingerprint)}
              proxyDraft={proxyDraft}
              proxyProfiles={proxyProfiles}
              fingerprintSelect={fingerprintSelect}
              fingerprintProfiles={fingerprintProfiles}
              disabled={saving}
              onChangeProxyDraft={setProxyDraft}
              onChangeFingerprintSelect={setFingerprintSelect}
              onProbeProxy={onProbeProxy}
              onGenerateFingerprint={onGenerateFingerprint}
              onOpenProxyPool={onOpenProxyPool}
              onOpenFingerprintVault={onOpenFingerprintVault}
            />
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
