import React, { useEffect, useMemo, useRef, useState } from "react";
import { Eye, EyeOff, Loader2, Lock, Sparkles } from "lucide-react";
import { MoteHaloButton, MoteHaloInlineFeedback, MoteHaloSelect, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskEmailsInText,
  type ImportCommitResult,
  type ImportPlatformPreview,
} from "@motehalo/ai-sdk";
import { TokenImportResultCard } from "./ImportWizardTokenResultCard";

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
  readonly privacyMode?: boolean;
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
  if (!trimmed.startsWith("{") || !trimmed.includes("motehalo-ai-encrypted-v2")) return false;
  try {
    const parsed = JSON.parse(trimmed) as { format?: unknown; ciphertext?: unknown };
    return (
      parsed?.format === "motehalo-ai-encrypted-v2" &&
      typeof parsed.ciphertext === "string" &&
      parsed.ciphertext.length > 0
    );
  } catch {
    return false;
  }
}

function buildPlatformSummaries(res: ImportCommitResult): readonly ImportPlatformPreview[] {
  if (Array.isArray(res.platformSummaries) && res.platformSummaries.length > 0) return res.platformSummaries;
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

function formatImportToast(res: ImportCommitResult, summaries: readonly ImportPlatformPreview[], privacyMode: boolean): { readonly message: string; readonly tone?: "warning" | "error" } {
  const total = (res.importedCount ?? 0) + (res.updatedCount ?? 0);
  const skipped = res.skippedCount ?? 0;
  const rawReason = skipped > 0 ? res.skippedReasons?.[0]?.reason : undefined;
  const firstReason = rawReason ? maskEmailsInText(rawReason, privacyMode) : undefined;
  if (total === 0 && skipped > 0) {
    const msg = t("aiWorkbench:tokenImport.allSkippedToast", { count: skipped });
    return { message: firstReason ? `${msg}: ${firstReason}` : msg, tone: "error" };
  }
  const skippedSuffix = skipped > 0 ? `${t("aiWorkbench:tokenImport.toastSkippedSuffix", { count: skipped })}${firstReason ? ` (${firstReason})` : ""}` : "";
  const tone = skipped > 0 ? "warning" : undefined;
  if (summaries.length === 1) {
    const s = summaries[0];
    const name = getAIPlatformPlugin(s.platform)?.displayName ?? s.label ?? s.platform;
    const parts: string[] = [];
    if (s.newCount > 0) parts.push(t("aiWorkbench:tokenImport.toastAdded", { count: s.newCount }));
    if (s.mergeCount > 0) parts.push(t("aiWorkbench:tokenImport.toastUpdated", { count: s.mergeCount }));
    const detail = parts.length > 0 ? parts.join(t("aiWorkbench:common.commaSep")) : t("aiWorkbench:tokenImport.toastSingleCount", { count: s.count || total });
    return { message: `${t("aiWorkbench:tokenImport.toastSingle", { name, detail })}${skippedSuffix}`, tone };
  }
  if (summaries.length > 1) {
    const names = summaries
      .map((s) => `${getAIPlatformPlugin(s.platform)?.displayName ?? s.label ?? s.platform} ${s.count}`)
      .join(t("aiWorkbench:common.listSep"));
    return { message: `${t("aiWorkbench:tokenImport.toastMulti", { platforms: summaries.length, total, names })}${skippedSuffix}`, tone };
  }
  return { message: `${t("aiWorkbench:tokenImport.toastFallback", { imported: res.importedCount ?? 0, updated: res.updatedCount ?? 0 })}${skippedSuffix}`, tone };
}

export const ImportWizardTokenTab: React.FC<ImportWizardTokenTabProps> = ({
  open,
  platform,
  catalogIds,
  partitionKey,
  privacyMode = false,
  onChangePartitionKey,
  onImportTokens,
  onClose,
}) => {
  useAppLocale();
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
      const id = requestAnimationFrame(() => passInputRef.current?.focus());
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
      setErrorText(t("aiWorkbench:tokenImport.needPassphraseErr"));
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
      const toastFeedback = formatImportToast(res, summaries, privacyMode);
      showMoteHaloToast(toastFeedback.message, toastFeedback.tone ? { tone: toastFeedback.tone } : undefined);
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : t("aiWorkbench:tokenImport.parseFailedErr"));
      if (!needsPassphrase) {
        setShowFallbackPicker(true);
        if (!fallbackPlatform && orderedPlugins[0]) setFallbackPlatform(orderedPlugins[0].id);
      }
    } finally {
      setSubmitting(false);
    }
  };

  const resultSummaries = useMemo(
    () => (importResult ? buildPlatformSummaries(importResult) : []),
    [importResult],
  );
  const resultTotal = importResult ? (importResult.importedCount ?? 0) + (importResult.updatedCount ?? 0) : 0;

  return (
    <div className="flex flex-col gap-3">
      {hasCustomTab && !importResult && (
        <div className="flex items-center gap-2">
          <MoteHaloButton size="sm" variant={subMode === "token" ? "soft" : "ghost"} onClick={() => setSubMode("token")}>
            {t("aiWorkbench:tokenImport.tabSmartDetect")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant={subMode === "custom" ? "soft" : "ghost"} onClick={() => setSubMode("custom")}>
            {t("aiWorkbench:tokenImport.tabCustomApiKey")}
          </MoteHaloButton>
        </div>
      )}

      {hasCustomTab && subMode === "custom" && contextPlugin?.renderImportTab && !importResult ? (
        <div className="motehalo-animate-fade">
          {contextPlugin.renderImportTab({ platform, onDone: onClose, onClose })}
        </div>
      ) : importResult ? (
        <TokenImportResultCard
          importResult={importResult}
          resultSummaries={resultSummaries}
          resultTotal={resultTotal}
          privacyMode={privacyMode}
          onResetForNext={handleResetForNext}
          onClose={onClose}
        />
      ) : (
        <div className="flex flex-col">
          <div className="flex items-center justify-between gap-3" data-testid="token-import-header-row">
            <span className="inline-flex min-w-0 items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <Sparkles size={12} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
              <span className="truncate">{t("aiWorkbench:tokenImport.autoDetectHint")}</span>
            </span>
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="token-import-submit-btn"
              disabled={submitting || !rawToken.trim() || (needsPassphrase && !passphrase.trim())}
              icon={submitting ? <Loader2 size={13} className="animate-spin" /> : needsPassphrase ? <Lock size={13} /> : <Sparkles size={13} />}
              onClick={() => void handleSubmit(showFallbackPicker && !needsPassphrase)}
            >
              {submitting
                ? needsPassphrase ? t("aiWorkbench:tokenImport.submittingDecrypt") : t("aiWorkbench:tokenImport.submittingDetect")
                : needsPassphrase ? t("aiWorkbench:tokenImport.submitDecrypt") : showFallbackPicker ? t("aiWorkbench:tokenImport.submitForced") : t("aiWorkbench:tokenImport.submitAuto")}
            </MoteHaloButton>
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
              if (!next.trim()) setPassphrase("");
            }}
            placeholder={t("aiWorkbench:tokenImport.textareaPlaceholder")}
            className={`motehalo-focus-ring mt-2.5 w-full resize-none rounded-[11px] p-3 font-mono text-xs leading-5 outline-none transition-colors duration-150 placeholder:font-sans ${
              hasCustomTab ? "h-[196px]" : "h-[236px]"
            }`}
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-primary)",
              border: needsPassphrase ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          />

          <div
            data-testid="token-encrypted-passphrase-box"
            className="mt-2.5 flex items-center gap-2.5 rounded-[11px] px-3 py-2 transition-colors duration-150"
            style={{
              backgroundColor: needsPassphrase ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              border: needsPassphrase ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            <span
              className="inline-flex shrink-0 items-center gap-1.5 text-xs font-medium"
              style={{ color: needsPassphrase ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)" }}
            >
              <Lock size={13} style={{ color: needsPassphrase ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }} />
              {t("aiWorkbench:tokenImport.passphraseLabel")}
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
                placeholder={needsPassphrase ? t("aiWorkbench:tokenImport.passphrasePlaceholderActive") : t("aiWorkbench:tokenImport.passphrasePlaceholderIdle")}
                className="motehalo-focus-ring h-8 w-full rounded-[9px] px-2.5 pr-8 text-xs transition-colors placeholder:text-[var(--motehalo-text-tertiary)]"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-primary)",
                  border: "1px solid var(--motehalo-border)",
                }}
              />
              <button
                type="button"
                data-testid="token-passphrase-toggle"
                aria-label={showPassphrase ? t("aiWorkbench:tokenImport.hidePassphraseAria") : t("aiWorkbench:tokenImport.showPassphraseAria")}
                onClick={() => setShowPassphrase((v) => !v)}
                className="motehalo-focus-ring absolute right-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                {showPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
              </button>
            </div>
          </div>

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
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
              >
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                    {t("aiWorkbench:tokenImport.fallbackHint")}
                  </span>
                  <div className="flex items-center gap-1.5">
                    <MoteHaloSelect
                      compact
                      data-testid="token-fallback-platform-select"
                      aria-label={t("aiWorkbench:tokenImport.fallbackHint")}
                      value={fallbackPlatform}
                      onValueChange={(next) => {
                        setFallbackPlatform(next);
                        onChangePartitionKey("");
                        setErrorText("");
                      }}
                      className="w-auto min-w-[140px]"
                      style={{ backgroundColor: "var(--motehalo-surface)" }}
                      options={orderedPlugins.map((p) => ({ value: p.id, label: p.displayName }))}
                    />
                    <MoteHaloButton size="sm" variant="ghost" onClick={() => { setShowFallbackPicker(false); setErrorText(""); }}>
                      {t("aiWorkbench:tokenImport.collapse")}
                    </MoteHaloButton>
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
            <MoteHaloInlineFeedback message={errorText} tone="danger" testId="token-import-error" />
          </div>
        </div>
      )}
    </div>
  );
};
