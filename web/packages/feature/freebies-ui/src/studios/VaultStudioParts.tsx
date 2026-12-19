import React from "react";
import { Copy, Edit3, ExternalLink, MoreHorizontal, RefreshCw, Trash2, X } from "lucide-react";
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
  { label: string; tone: "neutral" | "success" | "warning" | "danger" }
> = {
  unknown: { label: "未探活", tone: "neutral" },
  healthy: { label: "可用", tone: "success" },
  expiring: { label: "即将到期", tone: "warning" },
  expired: { label: "已过期", tone: "danger" },
  error: { label: "异常", tone: "danger" },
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
}) => (
  <>
    {offerAssist && (
      <MoteHaloCard data-testid="freebies-offer-key-assist" className="flex flex-col gap-2.5 p-3.5" style={{ backgroundColor: "var(--motehalo-accent-soft)", borderColor: "var(--motehalo-accent)" }}>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="text-xs font-semibold">一步领并存 Key · {offerAssist.title}</div>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              已预设好厂商与额度信息，点右侧打开官网复制 Key 后粘到下方回车即可自动加密探活
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {offerAssist.claimUrl && (
              <MoteHaloButton size="sm" variant="secondary" icon={<ExternalLink size={12} />} onClick={() => onOpenExternal(offerAssist.claimUrl)}>
                打开官网领 Key
              </MoteHaloButton>
            )}
            <MoteHaloButton size="sm" variant="ghost" className="px-1.5" aria-label="关闭引导" onClick={onDismissOfferAssist}>
              <X size={13} />
            </MoteHaloButton>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <MoteHaloInput
            value={offerKeyInput}
            onChange={(e) => onChangeOfferKey(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); onCompleteOfferKey(); } }}
            placeholder="在此粘贴刚复制的 API Key，按回车自动入库探活..."
            className="h-8 flex-1 text-xs"
          />
          <MoteHaloButton size="sm" variant="primary" disabled={importingKey || !offerKeyInput.trim()} onClick={onCompleteOfferKey}>
            保存并探活
          </MoteHaloButton>
        </div>
      </MoteHaloCard>
    )}

    {pendingBaseUrlPick && (
      <MoteHaloCard data-testid="freebies-provider-pick-strip" className="flex flex-col gap-2.5 p-3.5" style={{ backgroundColor: "var(--motehalo-warning-soft)", borderColor: "var(--motehalo-warning)" }}>
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold">
            已识别到 Key ({pendingBaseUrlPick.keyMask})，请点一下它所属的平台或贴入网站地址：
          </span>
          <MoteHaloButton size="sm" variant="ghost" className="px-1.5" aria-label="取消补充平台" onClick={onDismissBaseUrlPick}>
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
            placeholder="若是自建/公益中转站，直接粘贴网址（如 https://relay.example.com）按回车..."
            className="h-8 flex-1 text-xs"
          />
          <MoteHaloButton size="sm" variant="primary" disabled={importingKey || !customBaseUrl.trim()} onClick={onCompleteCustomUrl}>
            完成收纳
          </MoteHaloButton>
        </div>
      </MoteHaloCard>
    )}
  </>
);

export const VaultKeyCard: React.FC<{
  readonly item: VaultKeyView;
  readonly busy: boolean;
  readonly onProbe: (id: string) => void;
  readonly onCopySnippet: (id: string, kind: "env" | "claude_code" | "curl" | "raw_key") => void;
  readonly onEdit: (item: VaultKeyView) => void;
  readonly onDelete: (id: string) => void;
}> = ({ item: k, busy, onProbe, onCopySnippet, onEdit, onDelete }) => {
  const sb = STATUS_BADGE[k.status] ?? STATUS_BADGE.unknown;
  const expText = formatDeadlineCountdown(k.expiresAt);
  return (
    <MoteHaloCard className="flex flex-col justify-between p-3.5">
      <div>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="truncate text-[13px] font-semibold">{k.name}</span>
              <MoteHaloBadge tone={sb.tone} dot>{sb.label}</MoteHaloBadge>
              {expText && <MoteHaloBadge tone={k.expiringSoon ? "warning" : "neutral"}>{expText}</MoteHaloBadge>}
            </div>
            <div className="mt-1 truncate font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{k.baseUrl}</div>
          </div>
          <span className="shrink-0 font-mono text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {k.keyMask || "无 Key"}
          </span>
        </div>

        <div className="mt-2.5 flex flex-wrap items-center gap-2 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {k.lastBalanceText && <MoteHaloBadge tone="accent">{k.lastBalanceText}</MoteHaloBadge>}
          {(k.lastModelsCount ?? 0) > 0 && <span>可用模型 {k.lastModelsCount} 个</span>}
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

        {k.lastError && <div className="mt-2 truncate text-[11px]" style={{ color: "var(--motehalo-danger)" }}>{k.lastError}</div>}
      </div>

      <div className="mt-3 flex items-center justify-between gap-2 border-t pt-2.5" style={{ borderColor: "var(--motehalo-border)" }}>
        <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>探活：{formatShortTime(k.lastProbeAt)}</span>
        <div className="flex items-center gap-1">
          <MoteHaloButton size="sm" variant="ghost" className="h-7 px-2 text-[11px]" disabled={busy} icon={<RefreshCw size={12} className={busy ? "animate-spin" : ""} />} onClick={() => onProbe(k.id)}>
            探活
          </MoteHaloButton>
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="soft" className="h-7 px-2 text-[11px]" icon={<Copy size={12} />}>复制接入</MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "env")}>复制 .env 环境变量</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "claude_code")}>复制 Claude Code 配置</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "curl")}>复制 curl 连通测试命令</MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => onCopySnippet(k.id, "raw_key")}>仅复制明文 API Key</MoteHaloDropdownMenuItem>
            </MoteHaloDropdownMenuContent>
          </MoteHaloDropdownMenu>
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="ghost" className="h-7 px-1.5" aria-label="更多操作"><MoreHorizontal size={13} /></MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => onEdit(k)}>
                <span className="inline-flex items-center gap-1.5"><Edit3 size={12} /> 编辑详情</span>
              </MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuSeparator />
              <MoteHaloDropdownMenuItem danger onSelect={() => onDelete(k.id)}>
                <span className="inline-flex items-center gap-1.5"><Trash2 size={12} /> 删除条目</span>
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
}> = ({ open, form, proxyOptions, onPatch, onClose, onSave }) => (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={form.editingId ? "编辑 API Key 详情" : "高级手动收纳 API Key"}
    subtitle="API Key 经系统密钥库 + AES-256-GCM 密文落盘"
    size="md"
    footer={
      <>
        <MoteHaloButton size="sm" variant="secondary" onClick={onClose}>取消</MoteHaloButton>
        <MoteHaloButton size="sm" variant="primary" disabled={!form.name.trim() || !form.baseUrl.trim()} onClick={onSave}>加密保存</MoteHaloButton>
      </>
    }
  >
    <div className="flex flex-col gap-2.5 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={form.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder="名称（如 OpenRouter 免费档）" />
        <MoteHaloInput value={form.provider} onChange={(e) => onPatch({ provider: e.target.value })} placeholder="厂商 / 平台名" />
      </div>
      <div className="grid grid-cols-3 gap-2">
        <MoteHaloSelect
          value={form.apiStyle}
          onValueChange={(v) => onPatch({ apiStyle: v as VaultKeyFormState["apiStyle"] })}
          options={[
            { value: "openai", label: "OpenAI 兼容" },
            { value: "anthropic", label: "Anthropic" },
            { value: "gemini", label: "Gemini" },
            { value: "custom", label: "自定义" },
          ]}
        />
        <div className="col-span-2">
          <MoteHaloInput value={form.baseUrl} onChange={(e) => onPatch({ baseUrl: e.target.value })} placeholder="Base URL（如 https://openrouter.ai/api/v1）" />
        </div>
      </div>
      <MoteHaloInput
        type="password"
        value={form.apiKey}
        onChange={(e) => onPatch({ apiKey: e.target.value })}
        placeholder={form.editingId ? "留空保持既有密文 Key 不变，输入新值则覆盖" : "输入 API Key（自动加密存储）"}
      />
      <MoteHaloInput value={form.modelsText} onChange={(e) => onPatch({ modelsText: e.target.value })} placeholder="可用免费模型（留空则探活时自动填充）" />
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={form.dailyLimitText} onChange={(e) => onPatch({ dailyLimitText: e.target.value })} placeholder="限额说明（如 每日 50 次）" />
        <MoteHaloInput type="date" value={form.expiresDate} onChange={(e) => onPatch({ expiresDate: e.target.value })} />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloSelect value={form.proxyId} onValueChange={(v) => onPatch({ proxyId: v })} options={proxyOptions} />
        <MoteHaloInput value={form.probeUrl} onChange={(e) => onPatch({ probeUrl: e.target.value })} placeholder="可选自定义探活 URL" />
      </div>
      <MoteHaloInput value={form.notes} onChange={(e) => onPatch({ notes: e.target.value })} placeholder="备注" />
    </div>
  </MoteHaloDialogFrame>
);
