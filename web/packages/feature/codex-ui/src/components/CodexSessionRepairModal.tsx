import "../locales/zh-CN";
import React, { useCallback, useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Loader2, RefreshCw, Wrench } from "lucide-react";
import { useAppEnvironment, type RpcMethodMap } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

type SessionRepairResult = RpcMethodMap["codex.repairSessionProviders"]["resp"];

const OPEN_REPAIR_EVENT = "motehalo:codex-session-repair-open";

export function dispatchOpenCodexSessionRepair(): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent(OPEN_REPAIR_EVENT));
}

function formatProviderLabel(provider: string): string {
  const trimmed = provider.trim();
  if (!trimmed) return t("codex:repair.providerEmpty");
  if (trimmed === "openai") return t("codex:repair.providerOpenai");
  if (trimmed === "motehalo_custom") return t("codex:repair.providerCustom");
  return trimmed;
}

export const CodexSessionRepairModal: React.FC<{
  readonly open: boolean;
  readonly onClose: () => void;
}> = ({ open, onClose }) => {
  useAppLocale();
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 历史对话修复弹窗的扫描预览、执行进度与当次修复结果，禁止持久化
  const [loading, setLoading] = useState(false);
  const [applying, setApplying] = useState(false);
  const [preview, setPreview] = useState<SessionRepairResult | null>(null);
  const [lastResult, setLastResult] = useState<SessionRepairResult | null>(null);
  const [errorText, setErrorText] = useState<string | null>(null);

  const loadPreview = useCallback(async () => {
    setLoading(true);
    setErrorText(null);
    try {
      const res = await backend.call("codex.repairSessionProviders", { dryRun: true });
      setPreview(res);
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [backend]);

  useEffect(() => {
    if (!open) {
      setLastResult(null);
      setErrorText(null);
      return;
    }
    void loadPreview();
  }, [open, loadPreview]);

  const mismatchedTotal =
    (preview?.mismatchedThreads ?? 0) +
    (preview?.mismatchedCatalog ?? 0) +
    (preview?.mismatchedRollouts ?? 0);
  const needsRepair = mismatchedTotal > 0;
  const busy = loading || applying;

  const handleApply = async () => {
    if (!preview) return;
    setApplying(true);
    setErrorText(null);
    try {
      const res = await backend.call("codex.repairSessionProviders", {
        dryRun: false,
        closeClient: preview.clientRunning,
      });
      setLastResult(res);
      const changed = res.updatedThreads > 0 || res.updatedCatalog > 0 || res.updatedRollouts > 0;
      showMoteHaloToast(
        changed
          ? t("codex:repair.alignedToast", {
              threads: res.updatedThreads,
              rollouts: res.updatedRollouts,
              restarted: res.clientRestarted ? t("codex:repair.restartedSuffix") : "",
            })
          : t("codex:repair.noChangeToast"),
      );
      await loadPreview();
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : String(err));
    } finally {
      setApplying(false);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={busy ? () => {} : onClose}
      tier="confirm"
      size="sm"
      maxWidth="480px"
      testId="codex-session-repair-modal"
      title={t("codex:repair.title")}
      subtitle={t("codex:repair.subtitle")}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
        >
          <Wrench size={16} />
        </span>
      }
      footer={
        <div className="flex items-center justify-between gap-2">
          <MoteHaloButton
            size="sm"
            variant="ghost"
            disabled={busy}
            icon={<RefreshCw size={12} className={loading ? "animate-spin" : undefined} />}
            onClick={() => void loadPreview()}
          >
            {t("codex:repair.rescan")}
          </MoteHaloButton>
          <div className="flex items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={onClose}>
              {t("codex:repair.close")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="codex-session-repair-apply-btn"
              disabled={busy || !needsRepair}
              icon={applying ? <Loader2 size={12} className="animate-spin" /> : <Wrench size={12} />}
              onClick={() => void handleApply()}
            >
              {applying
                ? t("codex:repair.repairing")
                : preview?.clientRunning
                  ? t("codex:repair.closeAndRepair")
                  : t("codex:repair.repairNow")}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs leading-relaxed" style={{ color: "var(--motehalo-text-secondary)" }}>
        {loading && !preview ? (
          <div className="flex items-center gap-2 py-4 justify-center" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Loader2 size={14} className="animate-spin" />
            <span>{t("codex:repair.scanning")}</span>
          </div>
        ) : preview ? (
          <>
            <div
              className="flex flex-col gap-2 rounded-[10px] p-3"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
            >
              <div className="flex items-center justify-between gap-2">
                <span>{t("codex:repair.targetProvider")}</span>
                <MoteHaloBadge tone="accent">{formatProviderLabel(preview.targetProvider)}</MoteHaloBadge>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span>{t("codex:repair.mismatchLabel")}</span>
                <span
                  data-testid="codex-session-repair-mismatch"
                  className="font-mono font-semibold"
                  style={{ color: needsRepair ? "var(--motehalo-warning)" : "var(--motehalo-success)" }}
                >
                  {needsRepair
                    ? t("codex:repair.mismatchCount", {
                        threads: preview.mismatchedThreads,
                        catalog: preview.mismatchedCatalog,
                        rollouts: preview.mismatchedRollouts,
                      })
                    : t("codex:repair.allAligned")}
                </span>
              </div>
              {preview.providerCounts.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5 pt-1">
                  {preview.providerCounts.map((item) => (
                    <MoteHaloBadge
                      key={item.provider || "__empty__"}
                      tone={item.provider === preview.targetProvider ? "success" : "warning"}
                    >
                      {`${item.provider || t("codex:repair.emptyTag")} · ${item.count}`}
                    </MoteHaloBadge>
                  ))}
                </div>
              )}
            </div>

            {preview.clientRunning && needsRepair && (
              <div
                className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
                style={{
                  backgroundColor: "var(--motehalo-warning-soft)",
                  color: "var(--motehalo-warning)",
                  border: "1px solid color-mix(in srgb, var(--motehalo-warning) 30%, transparent)",
                }}
              >
                <AlertTriangle size={14} className="mt-0.5 shrink-0" />
                <span>{t("codex:repair.clientRunningWarn")}</span>
              </div>
            )}

            {preview.encryptedContentWarning && needsRepair && (
              <div
                data-testid="codex-session-repair-encrypted-warn"
                className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: "var(--motehalo-text-secondary)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                <AlertTriangle size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-warning)" }} />
                <span>{preview.encryptedContentWarning}</span>
              </div>
            )}

            {lastResult &&
              (lastResult.updatedThreads > 0 ||
                lastResult.updatedCatalog > 0 ||
                lastResult.updatedRollouts > 0) && (
              <div
                data-testid="codex-session-repair-result"
                className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
                style={{
                  backgroundColor: "color-mix(in srgb, var(--motehalo-success) 10%, var(--motehalo-surface))",
                  color: "var(--motehalo-success)",
                  border: "1px solid color-mix(in srgb, var(--motehalo-success) 30%, transparent)",
                }}
              >
                <CheckCircle2 size={14} className="mt-0.5 shrink-0" />
                <div className="flex flex-col gap-0.5">
                  <span>
                    {t("codex:repair.resultSummary", {
                      threads: lastResult.updatedThreads,
                      catalog: lastResult.updatedCatalog,
                      rollouts: lastResult.updatedRollouts,
                      restarted: lastResult.clientRestarted
                        ? t("codex:repair.resultRestarted")
                        : t("codex:repair.resultPeriod"),
                    })}
                  </span>
                  {lastResult.backupDir && (
                    <span className="font-mono text-[10px] opacity-80 break-all">
                      {t("codex:repair.backupPrefix", { dir: lastResult.backupDir })}
                    </span>
                  )}
                  {lastResult.warning && <span style={{ color: "var(--motehalo-warning)" }}>{lastResult.warning}</span>}
                </div>
              </div>
            )}
          </>
        ) : null}

        {errorText && (
          <div
            className="rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))",
              color: "var(--motehalo-danger)",
              border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)",
            }}
          >
            {errorText}
          </div>
        )}

        <p className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:repair.safetyNote")}
        </p>
      </div>
    </MoteHaloDialogFrame>
  );
};

export const CodexSessionRepairHost: React.FC = () => {
  // @ephemeral-state: 历史对话修复弹窗的当前开合状态
  const [open, setOpen] = useState(false);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const listener = () => setOpen(true);
    window.addEventListener(OPEN_REPAIR_EVENT, listener);
    return () => window.removeEventListener(OPEN_REPAIR_EVENT, listener);
  }, []);

  return <CodexSessionRepairModal open={open} onClose={() => setOpen(false)} />;
};
