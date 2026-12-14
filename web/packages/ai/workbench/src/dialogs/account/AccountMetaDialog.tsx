import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Tags } from "lucide-react";
import { MoteButton, MoteDialogFrame, MoteInput } from "@mote/core-design-system";
import {
  getAIPlatformPlugin,
  type AccountGroup,
  type AccountTag,
  type DeviceFingerprintProfile,
  type ProxyBindingConfig,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";
import { TagSelector } from "../../components/TagSelector";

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
  readonly onOpenTagManager?: () => void;
}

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
  onClose,
  onSaveMeta,
  onSaveAccountProxy,
  onSaveAccountFingerprint,
  onCreateTag,
  onOpenTagManager,
}) => {
  const [notes, setNotes] = useState("");
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [groupId, setGroupId] = useState("");
  const [proxySelect, setProxySelect] = useState("inherit");
  const [fingerprintSelect, setFingerprintSelect] = useState("");
  const [saving, setSaving] = useState(false);
  const prevScopedTagsRef = useRef<readonly AccountTag[]>([]);
  const extraSubmitRef = useRef<(() => Promise<boolean>) | null>(null);

  const registerSubmit = useCallback((fn: (() => Promise<boolean>) | null) => {
    extraSubmitRef.current = fn;
  }, []);

  const plugin = account ? getAIPlatformPlugin(account.platform) : undefined;
  const customTitle = account ? plugin?.getAccountMetaTitle?.(account) : undefined;
  const extraNode = account
    ? plugin?.renderAccountMetaExtra?.({ account, notes, registerSubmit })
    : null;
  const hasExtra = Boolean(extraNode);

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
    const registered = scopedRegisteredTags.map((t) => t.name);
    const out: string[] = [];
    const seen = new Set<string>();
    for (const t of [...registered, ...fallbackTags]) {
      const lower = t.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      out.push(t);
    }
    return out;
  }, [account, scopedRegisteredTags, fallbackTags]);

  useEffect(() => {
    if (!open || !account) return;
    setNotes(account.notes ?? "");
    setSelectedTags([...(account.tags ?? [])]);
    setGroupId(account.groupId ?? "");
    if (accountProxy?.mode === "direct") {
      setProxySelect("direct");
    } else if (accountProxy?.mode === "profile" && accountProxy.profileId) {
      setProxySelect(`profile:${accountProxy.profileId}`);
    } else {
      setProxySelect("inherit");
    }
    setFingerprintSelect(accountFingerprintId || "");
    prevScopedTagsRef.current = scopedRegisteredTags;
    extraSubmitRef.current = null;
  }, [open, account?.id, account?.platform, accountProxy, accountFingerprintId]);

  useEffect(() => {
    if (!account) return;
    const prev = prevScopedTagsRef.current;
    prevScopedTagsRef.current = scopedRegisteredTags;
    if (prev.length === 0) return;
    const nextById = new Map(scopedRegisteredTags.map((t) => [t.id, t.name]));
    const renamed = new Map<string, string>();
    const deleted = new Set<string>();
    for (const oldTag of prev) {
      const nextName = nextById.get(oldTag.id);
      if (!nextName) {
        deleted.add(oldTag.name.toLowerCase());
      } else if (nextName !== oldTag.name) {
        renamed.set(oldTag.name.toLowerCase(), nextName);
      }
    }
    if (renamed.size === 0 && deleted.size === 0) return;
    setSelectedTags((cur) => {
      const out: string[] = [];
      const seen = new Set<string>();
      for (const item of cur) {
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
    });
  }, [account, scopedRegisteredTags]);

  const handleSubmit = async () => {
    if (!account) return;
    setSaving(true);
    try {
      let ok = true;
      if (extraSubmitRef.current) {
        ok = await extraSubmitRef.current();
      }
      if (ok) {
        ok = await onSaveMeta(notes.trim(), selectedTags, groupId);
      }
      if (ok && onSaveAccountProxy) {
        const nextProxy: ProxyBindingConfig =
          proxySelect === "direct"
            ? { mode: "direct" }
            : proxySelect.startsWith("profile:")
              ? { mode: "profile", profileId: proxySelect.slice("profile:".length) }
              : { mode: "inherit" };
        ok = await onSaveAccountProxy(account.platform, account.id, nextProxy);
      }
      if (ok && onSaveAccountFingerprint) {
        ok = await onSaveAccountFingerprint(account.platform, account.id, fingerprintSelect);
      }
      if (ok) onClose();
    } finally {
      setSaving(false);
    }
  };

  const isOpen = open ?? Boolean(account);
  const label = account ? account.projection.title || account.identity || account.id : undefined;

  return (
    <MoteDialogFrame
      open={Boolean(isOpen && account)}
      onClose={onClose}
      title={customTitle || "编辑账号备注、标签与分组"}
      subtitle={label}
      size="sm"
      fixedHeight={hasExtra ? "590px" : onSaveAccountProxy ? "530px" : "430px"}
      footer={
        <>
          <MoteButton variant="secondary" onClick={onClose}>
            取消
          </MoteButton>
          <MoteButton variant="primary" disabled={saving} onClick={() => void handleSubmit()}>
            保存
          </MoteButton>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {extraNode}
        <div>
          <label
            className="mb-1 block text-[11px] font-medium"
            style={{ color: "var(--mote-text-secondary)" }}
          >
            所属分组
          </label>
          <select
            value={groupId}
            onChange={(e) => setGroupId(e.target.value)}
            className="mote-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-primary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <option value="">未分组</option>
            {scopedGroups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label
            className="mb-1 block text-[11px] font-medium"
            style={{ color: "var(--mote-text-secondary)" }}
          >
            备注
          </label>
          <MoteInput
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            placeholder="如：主力工作号 / 备用号"
          />
        </div>
        <div>
          <div className="mb-1.5 flex items-center justify-between gap-2">
            <label
              className="text-[11px] font-medium"
              style={{ color: "var(--mote-text-secondary)" }}
            >
              自定义标签（直接点选或新建）
            </label>
            {onOpenTagManager && (
              <button
                type="button"
                data-testid="meta-open-tag-manager"
                onClick={onOpenTagManager}
                className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
                style={{ color: "var(--mote-accent)" }}
              >
                <Tags size={11} />
                管理标签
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
        {(onSaveAccountProxy || onSaveAccountFingerprint) && (
          <div
            className="flex flex-col gap-2 rounded-[10px] p-2.5"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <div className="text-[11px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              同源代理与粘性设备指纹（后台刷新 / 查额 / 多开默认）
            </div>
            {onSaveAccountProxy && (
              <div>
                <label
                  className="mb-1 block text-[10px]"
                  style={{ color: "var(--mote-text-secondary)" }}
                >
                  账号绑定代理
                </label>
                <select
                  aria-label="账号绑定代理"
                  value={proxySelect}
                  onChange={(e) => setProxySelect(e.target.value)}
                  className="mote-focus-ring h-7 w-full rounded-[7px] px-2 text-[11px] outline-none"
                  style={{
                    backgroundColor: "var(--mote-surface)",
                    color: "var(--mote-text-primary)",
                    border: "1px solid var(--mote-border)",
                  }}
                >
                  <option value="inherit">跟随平台默认 / 系统代理</option>
                  <option value="direct">强制直连</option>
                  {proxyProfiles.map((p) => (
                    <option key={p.id} value={`profile:${p.id}`}>
                      {p.name} ({p.displayEndpoint})
                    </option>
                  ))}
                </select>
              </div>
            )}
            {onSaveAccountFingerprint && (
              <div>
                <label
                  className="mb-1 block text-[10px]"
                  style={{ color: "var(--mote-text-secondary)" }}
                >
                  账号绑定设备指纹
                </label>
                <select
                  aria-label="账号绑定设备指纹"
                  value={fingerprintSelect}
                  onChange={(e) => setFingerprintSelect(e.target.value)}
                  className="mote-focus-ring h-7 w-full rounded-[7px] px-2 text-[11px] outline-none"
                  style={{
                    backgroundColor: "var(--mote-surface)",
                    color: "var(--mote-text-primary)",
                    border: "1px solid var(--mote-border)",
                  }}
                >
                  <option value="">默认（按多开实例各自自动隔离）</option>
                  {fingerprintProfiles.map((fp) => (
                    <option key={fp.id} value={fp.id}>
                      {fp.name} ({fp.machineId.slice(0, 8)}…)
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>
        )}
      </div>
    </MoteDialogFrame>
  );
};
