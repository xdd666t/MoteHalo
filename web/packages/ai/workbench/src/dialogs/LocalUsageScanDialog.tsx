import React, { useEffect, useMemo, useState } from "react";
import { CheckCircle2, Database, FolderSearch, RefreshCw, Sparkles, UserCheck } from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteDialogFrame,
  MoteInlineFeedback,
  MoteProgressBar,
  MoteSelect,
  showMoteToast,
} from "@mote/core-design-system";
import {
  maskIdentity,
  type PlatformRecoveryRunResult,
  type ProgressEvent,
  type UsageRecoveryRunResult,
  type UsageRecoveryStatus,
} from "@mote/ai-sdk";

export interface LocalUsageScanDialogProps {
  readonly open: boolean;
  readonly scope?: string;
  readonly privacyMode?: boolean;
  readonly onClose: () => void;
  readonly onCompleted?: (result: UsageRecoveryRunResult) => void;
}

function formatBytesShort(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes >= 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${Math.round(bytes)} B`;
}

export const LocalUsageScanDialog: React.FC<LocalUsageScanDialogProps> = ({
  open,
  scope = "all",
  privacyMode = false,
  onClose,
  onCompleted,
}) => {
  const env = useAppEnvironment();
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
        const parsed = res as unknown as UsageRecoveryStatus;
        setStatus(parsed);
        const defaults: Record<string, string> = {};
        for (const p of parsed?.platforms ?? []) {
          if (p.availableAccountKeys?.length) {
            defaults[p.platform] = p.availableAccountKeys[0]!;
          }
        }
        setAssignTargets(defaults);
      })
      .catch((err) => {
        if (!cancelled) setErrorText(err instanceof Error ? err.message : "探测本地记录失败");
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
    return env.backend.subscribe("ai.progress", (payload) => {
      const ev = payload as unknown as ProgressEvent;
      if (ev && ev.kind === "usage_recovery") {
        setProgress(ev);
      }
    });
  }, [env, open, running]);

  const handleCancelScan = () => {
    void env.backend.call("ai.cancelTask", { taskId: "usage_recovery" }).catch(() => {});
  };

  const handleStartScan = async () => {
    setRunning(true);
    setErrorText("");
    setProgress(null);
    try {
      const res = (await env.backend.call("ai.runUsageRecoveryScan", {
        scope,
        mode: forceReparse ? "full" : "incremental",
        forceReparse,
      })) as unknown as UsageRecoveryRunResult;
      if (res?.cancelled) {
        showMoteToast("已终止扫描");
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
      showMoteToast(`扫描与校准完成：解析 ${res.totalEvents} 条记录，校准 ${res.totalCalibrated} 个账号`);
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : "扫描本地记录失败");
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
      const updated = (await env.backend.call("ai.assignUnattributedUsage", {
        platform: platItem.platform,
        targetAccountKey: targetAcc,
      })) as unknown as UsageRecoveryRunResult;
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
      showMoteToast(`已将 ${platItem.displayName} 未归属历史记录归并至 ${maskIdentity(targetAcc, privacyMode)}`);
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : "归并历史记录失败");
    } finally {
      setAssigningPlat(null);
    }
  };

  const progressPct = useMemo(() => {
    if (!progress || !progress.total || progress.total <= 0) return running ? 18 : 0;
    return Math.max(8, Math.min(100, Math.round(((progress.completed ?? 0) / progress.total) * 100)));
  }, [progress, running]);

  const title = result ? "本地记录扫描与额度校准完成" : "扫描本地记录与校准周额度";

  return (
    <MoteDialogFrame
      open={open}
      onClose={() => {
        if (!running) onClose();
      }}
      title={title}
      maxWidth="min(560px, calc(100vw - 32px))"
      fixedHeight="430px"
      dismissible={!running}
      testId="local-usage-scan-dialog"
      footer={
        result ? (
          <div className="flex w-full items-center justify-between gap-3">
            <MoteButton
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
              重新全量扫描
            </MoteButton>
            <MoteInlineFeedback
              message={errorText}
              tone="danger"
              testId="usage-recovery-error"
            />
            <MoteButton
              size="sm"
              variant="primary"
              className="shrink-0"
              data-testid="usage-recovery-done-btn"
              onClick={onClose}
            >
              完成
            </MoteButton>
          </div>
        ) : (
          <div className="flex w-full items-center justify-between gap-3">
            <MoteInlineFeedback
              message={errorText}
              tone="danger"
              testId="usage-recovery-error"
            />
            <div className="flex shrink-0 items-center gap-2">
              <MoteButton
                size="sm"
                variant="secondary"
                data-testid="usage-recovery-dismiss-btn"
                onClick={running ? handleCancelScan : onClose}
              >
                {running ? "终止扫描" : "取消"}
              </MoteButton>
              <MoteButton
                size="sm"
                variant="primary"
                data-testid="usage-recovery-start-btn"
                disabled={running || loadingStatus}
                icon={<Sparkles size={13} />}
                onClick={() => void handleStartScan()}
              >
                {running ? "正在扫描校准..." : "立即扫描并校准"}
              </MoteButton>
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
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-2 font-medium" style={{ color: "var(--mote-text-primary)" }}>
                <RefreshCw size={14} className="animate-spin" style={{ color: "var(--mote-accent)" }} />
                <span>{progress?.message || "正在读取本地历史记录并重建账号归属与周额校准..."}</span>
              </span>
              <span className="font-mono tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                {progressPct}%
              </span>
            </div>
            <MoteProgressBar percent={progressPct} tone="accent" height={6} />
          </div>
        ) : result ? (
          <div data-testid="usage-recovery-result" className="flex flex-col gap-3">
            <div className="grid grid-cols-3 gap-2">
              <StatTile label="已解析请求" value={String(result.totalEvents)} />
              <StatTile label="已精确归属" value={String(result.totalAttributed)} tone="success" />
              <StatTile label="已校准账号" value={String(result.totalCalibrated)} tone="accent" />
            </div>

            <div className="flex max-h-[280px] flex-col gap-2 overflow-y-auto pr-0.5">
              {result.platforms.map((item) => {
                const attr = item.attribution;
                const evidences: string[] = [];
                if (attr?.instanceBoundDirs) evidences.push(`多开实例 ${attr.instanceBoundDirs} 目录`);
                if (attr?.logAnchors) evidences.push(`客户端日志 ${attr.logAnchors} 条`);
                if (attr?.windowAnchors) evidences.push(`窗口指纹 ${attr.windowAnchors} 处`);
                if (attr?.credMtimeAnchors) evidences.push("本机凭据时间锚点");

                return (
                  <div
                    key={item.platform}
                    data-testid={`usage-recovery-result-${item.platform}`}
                    className="flex flex-col gap-2 rounded-[12px] p-3"
                    style={{
                      backgroundColor: "var(--mote-surface-subtle)",
                      border: "1px solid var(--mote-border)",
                    }}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        <CheckCircle2 size={13} style={{ color: "var(--mote-success)" }} />
                        <span>{item.displayName}</span>
                      </span>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <MoteBadge tone="neutral">{item.parsedEvents} 条记录</MoteBadge>
                        <MoteBadge tone="success">已归属 {item.attributedEvents}</MoteBadge>
                        {item.gapAccounts > 0 && <MoteBadge tone="warning">断层补算 {item.gapAccounts} 号</MoteBadge>}
                      </div>
                    </div>

                    {evidences.length > 0 && (
                      <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                        归属依据：{evidences.join(" · ")}
                      </div>
                    )}

                    {item.unattributedEvents > 0 && (item.availableAccountKeys?.length ?? 0) > 0 && (
                      <div
                        className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-2.5 py-2"
                        style={{
                          backgroundColor: "var(--mote-surface)",
                          border: "1px solid var(--mote-border)",
                        }}
                      >
                        <span className="inline-flex items-center gap-1.5 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
                          <UserCheck size={12} style={{ color: "var(--mote-warning)" }} />
                          <span>仍有 {item.unattributedEvents} 条重装前未归属记录，可归并至：</span>
                        </span>
                        <div className="flex items-center gap-1.5">
                          <MoteSelect
                            compact
                            aria-label={`选择 ${item.displayName} 归并目标账号`}
                            data-testid={`usage-recovery-assign-select-${item.platform}`}
                            value={assignTargets[item.platform] ?? item.availableAccountKeys![0]!}
                            onValueChange={(v) =>
                              setAssignTargets((prev) => ({ ...prev, [item.platform]: v }))
                            }
                            className="h-7 max-w-[180px] text-[11px]"
                          >
                            {item.availableAccountKeys!.map((k) => (
                              <option key={k} value={k}>
                                {maskIdentity(k, privacyMode)}
                              </option>
                            ))}
                          </MoteSelect>
                          <MoteButton
                            size="sm"
                            variant="secondary"
                            data-testid={`usage-recovery-assign-btn-${item.platform}`}
                            disabled={assigningPlat === item.platform}
                            onClick={() => void handleAssignUnattributed(item)}
                          >
                            {assigningPlat === item.platform ? "归并中..." : "一键归并"}
                          </MoteButton>
                        </div>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        ) : (
          <>
            {loadingStatus ? (
              <div
                className="flex flex-1 items-center justify-center gap-2 rounded-[12px] p-4"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  border: "1px solid var(--mote-border)",
                  color: "var(--mote-text-secondary)",
                }}
              >
                <FolderSearch size={15} className="animate-pulse" />
                <span>正在轻量探测本机历史会话文件...</span>
              </div>
            ) : (
              <div className="flex max-h-[168px] flex-col gap-2 overflow-y-auto pr-0.5">
                {(status?.platforms ?? []).map((p) => (
                  <div
                    key={p.platform}
                    data-testid={`usage-recovery-probe-${p.platform}`}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-[11px] px-3 py-2.5"
                    style={{
                      backgroundColor: "var(--mote-surface-subtle)",
                      border: "1px solid var(--mote-border)",
                    }}
                  >
                    <div className="flex min-w-0 flex-col gap-0.5">
                      <div className="flex items-center gap-1.5">
                        <Database size={12} style={{ color: "var(--mote-accent)" }} />
                        <span className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                          {p.displayName}
                        </span>
                        <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                          {p.sourceLabel}
                        </span>
                      </div>
                      <span className="text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                        发现 {p.candidateFiles} 个本地记录文件（{formatBytesShort(p.totalBytes)}）
                        {p.instanceDirs > 0 ? ` · 含 ${p.instanceDirs} 个隔离多开目录` : ""}
                        {(p.lastScanAt ?? 0) > 0 ? ` · 已索引 ${p.totalParsedEvents} 条记录` : ""}
                      </span>
                    </div>
                    <div className="flex items-center gap-1.5">
                      {p.gapAccountCount > 0 && (
                        <MoteBadge tone="warning">待补算断层 {p.gapAccountCount} 号</MoteBadge>
                      )}
                      {p.unattributedCount > 0 && (
                        <MoteBadge tone="neutral">未归属 {p.unattributedCount} 条</MoteBadge>
                      )}
                      {p.gapAccountCount === 0 && p.unattributedCount === 0 && (
                        <MoteBadge tone={p.candidateFiles > 0 ? "accent" : "neutral"}>
                          {p.candidateFiles > 0 ? `${p.accountCount} 个账号` : "暂无本地文件"}
                        </MoteBadge>
                      )}
                    </div>
                  </div>
                ))}
                {(status?.platforms ?? []).length === 0 && (
                  <div className="py-6 text-center" style={{ color: "var(--mote-text-tertiary)" }}>
                    当前作用域暂未发现支持本地历史扫描的平台。
                  </div>
                )}
              </div>
            )}

            <div
              className="flex flex-col gap-2 rounded-[11px] p-3"
              style={{
                backgroundColor: "var(--mote-surface-subtle)",
                border: "1px solid var(--mote-border)",
              }}
            >
              <span className="text-[11.5px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
                扫描模式
              </span>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  type="button"
                  onClick={() => setForceReparse(false)}
                  className="flex flex-col gap-0.5 rounded-[9px] p-2.5 text-left cursor-pointer transition-colors"
                  style={{
                    backgroundColor: !forceReparse ? "var(--mote-surface)" : "transparent",
                    border: !forceReparse
                      ? "1px solid var(--mote-accent)"
                      : "1px solid var(--mote-border)",
                  }}
                >
                  <span className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
                    增量扫描与断层补算（推荐）
                  </span>
                  <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    复用已缓存索引，秒级补齐归属与周额校准
                  </span>
                </button>
                <button
                  type="button"
                  onClick={() => setForceReparse(true)}
                  className="flex flex-col gap-0.5 rounded-[9px] p-2.5 text-left cursor-pointer transition-colors"
                  style={{
                    backgroundColor: forceReparse ? "var(--mote-surface)" : "transparent",
                    border: forceReparse
                      ? "1px solid var(--mote-accent)"
                      : "1px solid var(--mote-border)",
                  }}
                >
                  <span className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
                    全量重建索引与校准
                  </span>
                  <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    强制重新解析全部历史文件并重算所有检查点
                  </span>
                </button>
              </div>
            </div>
          </>
        )}
      </div>
    </MoteDialogFrame>
  );
};

const StatTile: React.FC<{
  readonly label: string;
  readonly value: string;
  readonly tone?: "neutral" | "success" | "accent";
}> = ({ label, value, tone = "neutral" }) => {
  const color =
    tone === "success"
      ? "var(--mote-success)"
      : tone === "accent"
        ? "var(--mote-accent)"
        : "var(--mote-text-primary)";
  return (
    <div
      className="flex flex-col gap-0.5 rounded-[10px] px-3 py-2"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid var(--mote-border)",
      }}
    >
      <span className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {label}
      </span>
      <span className="font-mono text-base font-bold tabular-nums" style={{ color }}>
        {value}
      </span>
    </div>
  );
};
