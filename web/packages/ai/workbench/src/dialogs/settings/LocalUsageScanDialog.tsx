import React, { useEffect, useMemo, useState } from "react";
import { RefreshCw, Sparkles } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloInlineFeedback,
  MoteHaloProgressBar,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import {
  maskIdentity,
  type PlatformRecoveryRunResult,
  type ProgressEvent,
  type UsageRecoveryRunResult,
  type UsageRecoveryStatus,
} from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { UsageScanProbeView, UsageScanResultView } from "./LocalUsageScanViews";

export interface LocalUsageScanDialogProps {
  readonly open: boolean;
  readonly scope?: string;
  readonly privacyMode?: boolean;
  readonly onClose: () => void;
  readonly onCompleted?: (result: UsageRecoveryRunResult) => void;
}

export const LocalUsageScanDialog: React.FC<LocalUsageScanDialogProps> = ({
  open,
  scope = "all",
  privacyMode = false,
  onClose,
  onCompleted,
}) => {
  const env = useAppEnvironment();
  useAppLocale();
  const [status, setStatus] = useState<UsageRecoveryStatus | null>(null);
  const [loadingStatus, setLoadingStatus] = useState(false);
  const [forceReparse, setForceReparse] = useState(false);
  const [running, setRunning] = useState(false);
  const [progress, setProgress] = useState<ProgressEvent | null>(null);
  const [result, setResult] = useState<UsageRecoveryRunResult | null>(null);
  const [errorText, setErrorText] = useState("");
  const [assignTargets, setAssignTargets] = useState<Record<string, string>>({});
  const [assigningPlat, setAssigningPlat] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setResult(null);
    setErrorText("");
    setProgress(null);
    setForceReparse(false);
    setLoadingStatus(true);
    let cancelled = false;
    void env.backend
      .call("ai.getUsageRecoveryStatus", { scope })
      .then((res) => {
        if (cancelled) return;
        setStatus(res);
        const defaults: Record<string, string> = {};
        for (const p of res?.platforms ?? []) {
          if (p.availableAccountKeys?.length) defaults[p.platform] = p.availableAccountKeys[0]!;
        }
        setAssignTargets(defaults);
      })
      .catch((err) => {
        if (!cancelled) setErrorText(err instanceof Error ? err.message : t("aiWorkbench:usageScan.probeFailed"));
      })
      .finally(() => {
        if (!cancelled) setLoadingStatus(false);
      });
    return () => {
      cancelled = true;
    };
  }, [env, open, scope]);

  useEffect(() => {
    if (!open || !running || typeof env.backend?.subscribe !== "function") return;
    return env.backend.subscribe("ai.progress", (ev) => {
      if (ev && ev.kind === "usage_recovery") setProgress(ev);
    });
  }, [env, open, running]);

  const handleStartScan = async () => {
    setRunning(true);
    setErrorText("");
    setProgress(null);
    try {
      const res = await env.backend.call("ai.runUsageRecoveryScan", {
        scope,
        mode: forceReparse ? "full" : "incremental",
        forceReparse,
      });
      if (res?.cancelled) {
        showMoteHaloToast(t("aiWorkbench:usageScan.scanCancelled"));
        return;
      }
      setResult(res);
      setAssignTargets((prev) => {
        const next = { ...prev };
        for (const item of res?.platforms ?? []) {
          if (!next[item.platform] && item.availableAccountKeys?.length) {
            next[item.platform] = item.availableAccountKeys[0]!;
          }
        }
        return next;
      });
      onCompleted?.(res);
      showMoteHaloToast(t("aiWorkbench:usageScan.scanDoneToast", { events: res.totalEvents, calibrated: res.totalCalibrated }));
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : t("aiWorkbench:usageScan.scanFailed"));
    } finally {
      setRunning(false);
    }
  };

  const handleAssignUnattributed = async (platItem: PlatformRecoveryRunResult) => {
    const targetAcc = assignTargets[platItem.platform] || platItem.availableAccountKeys?.[0] || "";
    if (!targetAcc) return;
    setAssigningPlat(platItem.platform);
    setErrorText("");
    try {
      const updated = await env.backend.call("ai.assignUnattributedUsage", {
        platform: platItem.platform,
        targetAccountKey: targetAcc,
      });
      setResult((prev) => {
        if (!prev) return updated;
        const nextOne = updated?.platforms?.[0];
        if (!nextOne) return updated;
        const nextPlatforms = prev.platforms.map((p) => (p.platform === nextOne.platform ? nextOne : p));
        return {
          ...prev,
          totalEvents: nextPlatforms.reduce((s, p) => s + p.parsedEvents, 0),
          totalAttributed: nextPlatforms.reduce((s, p) => s + p.attributedEvents, 0),
          totalUnattributed: nextPlatforms.reduce((s, p) => s + p.unattributedEvents, 0),
          totalCalibrated: nextPlatforms.reduce((s, p) => s + p.calibratedAccounts, 0),
          platforms: nextPlatforms,
        };
      });
      onCompleted?.(updated);
      showMoteHaloToast(t("aiWorkbench:usageScan.assignDoneToast", { name: platItem.displayName, account: maskIdentity(targetAcc, privacyMode) }));
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : t("aiWorkbench:usageScan.assignFailed"));
    } finally {
      setAssigningPlat(null);
    }
  };

  const progressPct = useMemo(() => {
    if (!progress || !progress.total || progress.total <= 0) return running ? 18 : 0;
    return Math.max(8, Math.min(100, Math.round(((progress.completed ?? 0) / progress.total) * 100)));
  }, [progress, running]);

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={() => { if (!running) onClose(); }}
      title={result ? t("aiWorkbench:usageScan.titleDone") : t("aiWorkbench:usageScan.titleIdle")}
      maxWidth="min(560px, calc(100vw - 32px))"
      fixedHeight="430px"
      dismissible={!running}
      testId="local-usage-scan-dialog"
      footer={
        result ? (
          <div className="flex w-full items-center justify-between gap-3">
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className="shrink-0"
              disabled={running}
              icon={<RefreshCw size={13} />}
              onClick={() => {
                setResult(null);
                setForceReparse(true);
              }}
            >
              {t("aiWorkbench:usageScan.rescanFull")}
            </MoteHaloButton>
            <MoteHaloInlineFeedback message={errorText} tone="danger" testId="usage-recovery-error" />
            <MoteHaloButton size="sm" variant="primary" className="shrink-0" data-testid="usage-recovery-done-btn" onClick={onClose}>
              {t("aiWorkbench:usageScan.done")}
            </MoteHaloButton>
          </div>
        ) : (
          <div className="flex w-full items-center justify-between gap-3">
            <MoteHaloInlineFeedback message={errorText} tone="danger" testId="usage-recovery-error" />
            <div className="flex shrink-0 items-center gap-2">
              <MoteHaloButton
                size="sm"
                variant="secondary"
                data-testid="usage-recovery-dismiss-btn"
                onClick={running ? () => void env.backend.call("ai.cancelTask", { taskId: "usage_recovery" }).catch(() => {}) : onClose}
              >
                {running ? t("aiWorkbench:usageScan.stopScan") : t("aiWorkbench:usageScan.cancel")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="usage-recovery-start-btn"
                disabled={running || loadingStatus}
                icon={<Sparkles size={13} />}
                onClick={() => void handleStartScan()}
              >
                {running ? t("aiWorkbench:usageScan.scanning") : t("aiWorkbench:usageScan.startScan")}
              </MoteHaloButton>
            </div>
          </div>
        )
      }
    >
      <div className="flex min-h-full flex-col gap-3.5 text-xs">
        {running ? (
          <div
            data-testid="usage-recovery-running"
            className="my-auto flex flex-col gap-2.5 rounded-[12px] p-4"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-2 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                <RefreshCw size={14} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
                <span>{progress?.message || t("aiWorkbench:usageScan.runningFallback")}</span>
              </span>
              <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                {progressPct}%
              </span>
            </div>
            <MoteHaloProgressBar percent={progressPct} tone="accent" height={6} />
          </div>
        ) : result ? (
          <UsageScanResultView
            result={result}
            privacyMode={privacyMode}
            assignTargets={assignTargets}
            assigningPlat={assigningPlat}
            onChangeAssignTarget={(plat, val) => setAssignTargets((prev) => ({ ...prev, [plat]: val }))}
            onAssignUnattributed={(item) => void handleAssignUnattributed(item)}
          />
        ) : (
          <UsageScanProbeView
            loadingStatus={loadingStatus}
            status={status}
            forceReparse={forceReparse}
            onChangeForceReparse={setForceReparse}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
