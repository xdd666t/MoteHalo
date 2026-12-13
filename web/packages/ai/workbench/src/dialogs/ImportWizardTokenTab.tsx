import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  Eye,
  EyeOff,
  Loader2,
  Lock,
  RotateCcw,
  Sparkles,
} from "lucide-react";
import { MoteBadge, MoteButton, MoteInlineFeedback, showMoteToast } from "@mote/core-design-system";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  type ImportCommitResult,
  type ImportPlatformPreview,
} from "@mote/ai-sdk";

export interface TokenImportOptions {
  readonly partitionKey?: string;
  readonly passphrase?: string;
  readonly forcePlatform?: boolean;
}

export interface ImportWizardTokenTabProps {
  readonly open: boolean;
  readonly platform: string;
  readonly catalogIds?: readonly string[];
  readonly partitionKey: string;
  readonly onChangePartitionKey: (key: string) => void;
  readonly onImportTokens: (
    platform: string,
    raw: string,
    opts?: TokenImportOptions,
  ) => Promise<ImportCommitResult>;
  readonly onClose: () => void;
}

export function detectEncryptedEnvelopeText(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed.startsWith("{") || !trimmed.includes("mote-ai-encrypted-v2")) {
    return false;
  }
  try {
    const parsed = JSON.parse(trimmed) as { format?: unknown; ciphertext?: unknown };
    return (
      parsed?.format === "mote-ai-encrypted-v2" &&
      typeof parsed.ciphertext === "string" &&
      parsed.ciphertext.length > 0
    );
  } catch {
    return false;
  }
}

function buildPlatformSummaries(res: ImportCommitResult): readonly ImportPlatformPreview[] {
  if (Array.isArray(res.platformSummaries) && res.platformSummaries.length > 0) {
    return res.platformSummaries;
  }
  const platforms = Array.isArray(res.platforms) ? res.platforms : [];
  if (platforms.length === 0) return [];
  const total = (res.importedCount ?? 0) + (res.updatedCount ?? 0);
  return platforms.map((pid, idx) => {
    const plugin = getAIPlatformPlugin(pid);
    return {
      platform: pid,
      label: plugin?.displayName ?? pid,
      count: idx === 0 && platforms.length === 1 ? total : 0,
      newCount: idx === 0 && platforms.length === 1 ? (res.importedCount ?? 0) : 0,
      mergeCount: idx === 0 && platforms.length === 1 ? (res.updatedCount ?? 0) : 0,
    };
  });
}

function formatImportToast(res: ImportCommitResult, summaries: readonly ImportPlatformPreview[]): string {
  const total = (res.importedCount ?? 0) + (res.updatedCount ?? 0);
  if (summaries.length === 1) {
    const s = summaries[0];
    const name = getAIPlatformPlugin(s.platform)?.displayName ?? s.label ?? s.platform;
    const parts: string[] = [];
    if (s.newCount > 0) parts.push(`新增 ${s.newCount}`);
    if (s.mergeCount > 0) parts.push(`更新 ${s.mergeCount}`);
    const detail = parts.length > 0 ? `（${parts.join("，")}）` : `（${s.count || total} 个账号）`;
    return `已识别并导入 ${name}${detail}`;
  }
  if (summaries.length > 1) {
    const names = summaries
      .map((s) => `${getAIPlatformPlugin(s.platform)?.displayName ?? s.label ?? s.platform} ${s.count}`)
      .join("、");
    return `已识别并导入 ${summaries.length} 个平台共 ${total} 个账号（${names}）`;
  }
  return `导入完成：新增 ${res.importedCount ?? 0}，更新 ${res.updatedCount ?? 0}`;
}

export const ImportWizardTokenTab: React.FC<ImportWizardTokenTabProps> = ({
  open,
  platform,
  catalogIds,
  partitionKey,
  onChangePartitionKey,
  onImportTokens,
  onClose,
}) => {
  const [rawToken, setRawToken] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [serverNeedsPassphrase, setServerNeedsPassphrase] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorText, setErrorText] = useState("");
  const [showFallbackPicker, setShowFallbackPicker] = useState(false);
  // @ephemeral-state: 弹窗单次导入识别失败时的临时手动指定平台，关闭弹窗即重置
  const [fallbackPlatform, setFallbackPlatform] = useState(platform);
  // @ephemeral-state: 弹窗内切换自定义 API Key 表单的瞬态开关，不持久化
  const [subMode, setSubMode] = useState<"token" | "custom">("token");
  const [importResult, setImportResult] = useState<ImportCommitResult | null>(null);
  const passInputRef = useRef<HTMLInputElement | null>(null);

  const plugins = getAllAIPlatformPlugins();
  const orderedPlugins = useMemo(() => {
    if (!catalogIds || catalogIds.length === 0) return plugins;
    const rank = new Map<string, number>();
    catalogIds.forEach((id, idx) => rank.set(id, idx));
    return [...plugins].sort((a, b) => (rank.get(a.id) ?? 999) - (rank.get(b.id) ?? 999));
  }, [catalogIds, plugins]);

  const contextPlugin = getAIPlatformPlugin(platform);
  const hasCustomTab = Boolean(contextPlugin?.renderImportTab);
  const fallbackPlugin = getAIPlatformPlugin(fallbackPlatform || platform);

  const isEncryptedText = useMemo(() => detectEncryptedEnvelopeText(rawToken), [rawToken]);
  const needsPassphrase = isEncryptedText || serverNeedsPassphrase;

  useEffect(() => {
    if (!open) return;
    setRawToken("");
    setPassphrase("");
    setShowPassphrase(false);
    setServerNeedsPassphrase(false);
    setErrorText("");
    setShowFallbackPicker(false);
    setFallbackPlatform(platform || orderedPlugins[0]?.id || "");
    setSubMode("token");
    setImportResult(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, platform]);

  useEffect(() => {
    if (needsPassphrase && !importResult) {
      const id = requestAnimationFrame(() => {
        passInputRef.current?.focus();
      });
      return () => cancelAnimationFrame(id);
    }
    return undefined;
  }, [needsPassphrase, importResult]);

  const handleResetForNext = () => {
    setRawToken("");
    setPassphrase("");
    setShowPassphrase(false);
    setServerNeedsPassphrase(false);
    setErrorText("");
    setShowFallbackPicker(false);
    setImportResult(null);
    onChangePartitionKey("");
  };

  const handleSubmit = async (forceFallback: boolean) => {
    const trimmed = rawToken.trim();
    if (!trimmed) return;
    if (needsPassphrase && !passphrase.trim()) {
      setErrorText("请输入导出时设置的主密码以解密授权内容");
      passInputRef.current?.focus();
      return;
    }

    setSubmitting(true);
    setErrorText("");
    try {
      const targetPlatform = forceFallback ? fallbackPlatform || platform : platform;
      const res = await onImportTokens(targetPlatform, trimmed, {
        partitionKey: forceFallback ? partitionKey || undefined : undefined,
        passphrase: passphrase.trim() || undefined,
        forcePlatform: forceFallback,
      });
      if (res.needsPassphrase) {
        setServerNeedsPassphrase(true);
        return;
      }
      const summaries = buildPlatformSummaries(res);
      setImportResult(res);
      setShowFallbackPicker(false);
      showMoteToast(formatImportToast(res, summaries));
    } catch (err) {
      const msg = err instanceof Error ? err.message : "解析导入失败";
      setErrorText(msg);
      if (!needsPassphrase) {
        setShowFallbackPicker(true);
        if (!fallbackPlatform && orderedPlugins[0]) {
          setFallbackPlatform(orderedPlugins[0].id);
        }
      }
    } finally {
      setSubmitting(false);
    }
  };

  const resultSummaries = useMemo(
    () => (importResult ? buildPlatformSummaries(importResult) : []),
    [importResult],
  );
  const resultTotal = importResult
    ? (importResult.importedCount ?? 0) + (importResult.updatedCount ?? 0)
    : 0;

  return (
    <div className="flex flex-col gap-3">
      {hasCustomTab && !importResult && (
        <div className="flex items-center gap-2">
          <MoteButton
            size="sm"
            variant={subMode === "token" ? "soft" : "ghost"}
            onClick={() => setSubMode("token")}
          >
            智能识别（Token / 加密授权）
          </MoteButton>
          <MoteButton
            size="sm"
            variant={subMode === "custom" ? "soft" : "ghost"}
            onClick={() => setSubMode("custom")}
          >
            添加 API Key / 自定义凭据
          </MoteButton>
        </div>
      )}

      {hasCustomTab && subMode === "custom" && contextPlugin?.renderImportTab && !importResult ? (
        <div className="mote-animate-fade">
          {contextPlugin.renderImportTab({ platform, onDone: onClose, onClose })}
        </div>
      ) : importResult ? (
        <div
          data-testid="token-import-result-card"
          className="mote-animate-panel flex flex-col gap-3.5 rounded-[12px] p-4"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <div className="flex items-start justify-between gap-3">
            <div className="flex items-start gap-2.5">
              <span
                className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full"
                style={{
                  backgroundColor: "var(--mote-success-soft)",
                  color: "var(--mote-success)",
                }}
              >
                <CheckCircle2 size={16} />
              </span>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                    识别并导入完成
                  </span>
                  <MoteBadge tone={importResult.encrypted ? "accent" : "neutral"}>
                    {importResult.encrypted ? "Mote 加密授权" : "自动识别"}
                  </MoteBadge>
                </div>
                <div className="mt-0.5 font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                  新增 {importResult.importedCount} · 更新 {importResult.updatedCount}
                  {importResult.groupCount > 0 ? ` · 同步 ${importResult.groupCount} 个分组` : ""}
                </div>
              </div>
            </div>
            <MoteBadge tone="success">共 {resultTotal} 账号</MoteBadge>
          </div>

          {resultSummaries.length > 0 && (
            <div
              className={
                resultSummaries.length === 1
                  ? "grid grid-cols-1 gap-2"
                  : resultSummaries.length === 2
                    ? "grid grid-cols-2 gap-2"
                    : "grid grid-cols-2 gap-2 sm:grid-cols-3"
              }
            >
              {resultSummaries.map((p) => {
                const pPlugin = getAIPlatformPlugin(p.platform);
                const softBg = pPlugin?.brandSoftBg ?? "var(--mote-accent-soft)";
                const accent = pPlugin?.brandColorLight ?? "var(--mote-accent)";
                return (
                  <div
                    key={p.platform}
                    data-testid={`token-result-platform-${p.platform}`}
                    className="flex flex-col gap-1.5 rounded-[10px] p-3 transition-colors"
                    style={{
                      backgroundColor: "var(--mote-surface)",
                      border: "1px solid var(--mote-border)",
                    }}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span
                          className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                          style={{ backgroundColor: softBg, color: accent }}
                        >
                          <PlatformBrandIcon platformId={p.platform} size={13} />
                        </span>
                        <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                          {pPlugin?.displayName ?? p.label ?? p.platform}
                        </span>
                      </div>
                      <MoteBadge tone="accent">{p.count} 账号</MoteBadge>
                    </div>
                    <div className="font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                      新增 {p.newCount} · 更新 {p.mergeCount}
                    </div>
                    {p.samples && p.samples.length > 0 && (
                      <div className="flex flex-wrap gap-1 pt-0.5">
                        {p.samples.map((sample) => (
                          <span
                            key={sample}
                            className="max-w-full truncate rounded-[6px] px-1.5 py-0.5 font-mono text-[10px]"
                            style={{
                              backgroundColor: "var(--mote-surface-subtle)",
                              color: "var(--mote-text-tertiary)",
                            }}
                          >
                            {sample}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
            <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
              后台已自动同步刷新导入账号的配额状态
            </span>
            <div className="flex items-center gap-2">
              <MoteButton
                size="sm"
                variant="secondary"
                data-testid="token-import-more-btn"
                icon={<RotateCcw size={12} />}
                onClick={handleResetForNext}
              >
                继续导入
              </MoteButton>
              <MoteButton
                size="sm"
                variant="primary"
                data-testid="token-import-done-btn"
                onClick={onClose}
              >
                完成
              </MoteButton>
            </div>
          </div>
        </div>
      ) : (
        <div className="flex flex-col">
          <div className="flex items-center justify-between gap-3" data-testid="token-import-header-row">
            <span className="inline-flex min-w-0 items-center gap-1.5 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
              <Sparkles size={12} className="shrink-0" style={{ color: "var(--mote-accent)" }} />
              <span className="truncate">无需手动选择平台，粘贴内容后将自动识别所属 AI 平台</span>
            </span>
            <MoteButton
              size="sm"
              variant="primary"
              data-testid="token-import-submit-btn"
              disabled={submitting || !rawToken.trim() || (needsPassphrase && !passphrase.trim())}
              icon={
                submitting ? (
                  <Loader2 size={13} className="animate-spin" />
                ) : needsPassphrase ? (
                  <Lock size={13} />
                ) : (
                  <Sparkles size={13} />
                )
              }
              onClick={() => void handleSubmit(showFallbackPicker && !needsPassphrase)}
            >
              {submitting
                ? needsPassphrase
                  ? "正在解密并导入..."
                  : "正在识别并导入..."
                : needsPassphrase
                  ? "解密并导入账号"
                  : showFallbackPicker
                    ? "按指定平台导入"
                    : "自动识别并导入"}
            </MoteButton>
          </div>

          <textarea
            data-testid="token-import-textarea"
            value={rawToken}
            onChange={(e) => {
              const next = e.target.value;
              setRawToken(next);
              setErrorText("");
              setServerNeedsPassphrase(false);
              setShowFallbackPicker(false);
              if (!next.trim()) {
                setPassphrase("");
              }
            }}
            placeholder="粘贴任意平台 Token / 账号 JSON，或 Mote 加密授权文本（支持批量粘贴，自动识别平台）..."
            className={`mote-focus-ring mt-2.5 w-full resize-none rounded-[11px] p-3 font-mono text-xs leading-5 outline-none transition-colors duration-150 ${
              hasCustomTab ? "h-[196px]" : "h-[236px]"
            }`}
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-primary)",
              border: needsPassphrase ? "1.5px solid var(--mote-accent)" : "1px solid var(--mote-border)",
            }}
          />

          {/* 加密授权主密码直接常驻输入框（固定高度，避免主输入框随识别态跳动） */}
          <div
            data-testid="token-encrypted-passphrase-box"
            className="mt-2.5 flex items-center gap-2.5 rounded-[11px] px-3 py-2 transition-colors duration-150"
            style={{
              backgroundColor: needsPassphrase ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
              border: needsPassphrase ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
            }}
          >
            <span
              className="inline-flex shrink-0 items-center gap-1.5 text-xs font-medium"
              style={{ color: needsPassphrase ? "var(--mote-text-primary)" : "var(--mote-text-secondary)" }}
            >
              <Lock size={13} style={{ color: needsPassphrase ? "var(--mote-accent)" : "var(--mote-text-tertiary)" }} />
              加密主密码
            </span>
            <div className="relative min-w-0 flex-1">
              <input
                ref={passInputRef}
                data-testid="token-passphrase-input"
                type={showPassphrase ? "text" : "password"}
                value={passphrase}
                onChange={(e) => {
                  setPassphrase(e.target.value);
                  if (errorText) setErrorText("");
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !submitting && passphrase.trim() && rawToken.trim()) {
                    e.preventDefault();
                    void handleSubmit(false);
                  }
                }}
                placeholder={
                  needsPassphrase
                    ? "已识别加密授权，请输入导出时设置的主密码解密"
                    : "仅 Mote 加密授权文本需要（普通 Token 可留空）"
                }
                className="mote-focus-ring h-8 w-full rounded-[9px] px-2.5 pr-8 text-xs transition-colors placeholder:text-[var(--mote-text-tertiary)]"
                style={{
                  backgroundColor: "var(--mote-surface)",
                  color: "var(--mote-text-primary)",
                  border: "1px solid var(--mote-border)",
                }}
              />
              <button
                type="button"
                data-testid="token-passphrase-toggle"
                aria-label={showPassphrase ? "隐藏主密码" : "显示主密码"}
                onClick={() => setShowPassphrase((v) => !v)}
                className="mote-focus-ring absolute right-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)]"
                style={{ color: "var(--mote-text-tertiary)" }}
              >
                {showPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
              </button>
            </div>
          </div>

          {/* 识别失败或需选国内/国际区时的按需轻量兜底区（折叠态零占位） */}
          <div
            className={`grid transition-all duration-200 ease-out ${
              showFallbackPicker && !needsPassphrase
                ? "mt-2.5 grid-rows-[1fr] opacity-100"
                : "mt-0 grid-rows-[0fr] opacity-0 pointer-events-none"
            }`}
          >
            <div className="overflow-hidden">
              <div
                data-testid="token-fallback-picker"
                className="flex flex-col gap-2.5 rounded-[11px] p-3"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  border: "1px solid var(--mote-border)",
                }}
              >
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
                    未能自动识别或需指定分区？手动选择目标平台重试：
                  </span>
                  <div className="flex items-center gap-1.5">
                    <select
                      data-testid="token-fallback-platform-select"
                      value={fallbackPlatform}
                      onChange={(e) => {
                        setFallbackPlatform(e.target.value);
                        onChangePartitionKey("");
                        setErrorText("");
                      }}
                      className="h-7 rounded-[8px] px-2.5 text-xs outline-none cursor-pointer"
                      style={{
                        backgroundColor: "var(--mote-surface)",
                        color: "var(--mote-text-primary)",
                        border: "1px solid var(--mote-border)",
                      }}
                    >
                      {orderedPlugins.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.displayName}
                        </option>
                      ))}
                    </select>
                    <MoteButton
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setShowFallbackPicker(false);
                        setErrorText("");
                      }}
                    >
                      收起
                    </MoteButton>
                  </div>
                </div>
                {fallbackPlugin?.renderImportTokenExtras?.({
                  platform: fallbackPlatform,
                  partitionKey,
                  onChangePartitionKey,
                  onDone: onClose,
                })}
              </div>
            </div>
          </div>

          <div className="mt-2 flex items-center gap-2.5" data-testid="token-import-action-row">
            <MoteInlineFeedback
              message={errorText}
              tone="danger"
              testId="token-import-error"
            />
          </div>
        </div>
      )}
    </div>
  );
};
