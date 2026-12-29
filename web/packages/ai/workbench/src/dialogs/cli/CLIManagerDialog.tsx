import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowUpCircle, CheckCircle2, RefreshCw, TerminalSquare } from "lucide-react";
import { AITraceKeys, type CLIStatusItem } from "@motehalo/ai-sdk";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { CLIManagerCard } from "./CLIManagerCard";
import { isCliBusy, needsCliAction, parseExpandedCliIds } from "./cliManagerHelpers";

export interface CLIManagerDialogProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly onUpdateCountChange: (count: number) => void;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenExternal: (url: string) => void;
  readonly onPickClientExe: (label: string) => Promise<string | null>;
}

const LoadingSkeleton: React.FC = () => (
  <div className="flex flex-col gap-3" data-testid="cli-manager-skeleton">
    {[0, 1].map((idx) => (
      <div
        key={idx}
        className="flex animate-pulse flex-col gap-3 rounded-[14px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-3">
          <div className="h-10 w-10 rounded-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          <div className="flex flex-1 flex-col gap-1.5">
            <div className="h-3.5 w-32 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
            <div className="h-3 w-56 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          </div>
          <div className="h-5 w-16 rounded-full" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
        </div>
        <div className="h-9 w-full rounded-[10px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
      </div>
    ))}
  </div>
);

export const CLIManagerDialog: React.FC<CLIManagerDialogProps> = ({
  open,
  onClose,
  onUpdateCountChange,
  onCopyText,
  onOpenExternal,
  onPickClientExe,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [expandedRaw, setExpandedRaw] = useTraceString(AITraceKeys.aiCliManagerExpandedIds);
  const expandedIds = useMemo(() => new Set(parseExpandedCliIds(expandedRaw)), [expandedRaw]);

  const [items, setItems] = useState<readonly CLIStatusItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [checkingAll, setCheckingAll] = useState(false);
  const [checkingId, setCheckingId] = useState<string | null>(null);
  const seqRef = useRef(0);
  const busyPrevRef = useRef<Set<string>>(new Set());

  const fetchItems = useCallback(
    async (checkRemote: boolean, forceRemote: boolean, silent = false) => {
      const seq = ++seqRef.current;
      if (!silent) {
        setLoading((prev) => (items.length === 0 ? true : prev));
        if (checkRemote) setCheckingAll(true);
      }
      try {
        const res = await env.backend.call("ai.listManagedCLIs", { checkRemote, forceRemote });
        if (seq !== seqRef.current) return;
        const next = Array.isArray(res?.items) ? res.items : [];
        setItems(next);
        onUpdateCountChange(next.filter((x) => Boolean(x.available && x.updateAvailable)).length);
        const nowBusy = new Set(next.filter(isCliBusy).map((x) => x.id));
        for (const prevId of busyPrevRef.current) {
          if (nowBusy.has(prevId)) continue;
          const finished = next.find((x) => x.id === prevId);
          if (finished && finished.installPhase === "installed") {
            showMoteHaloToast(
              t("aiWorkbench:cliManager.upgradeDoneToast", {
                name: finished.displayName,
                version: finished.version ? ` v${finished.version}` : "",
              }),
            );
          }
        }
        busyPrevRef.current = nowBusy;
      } catch (err) {
        if (seq === seqRef.current && !silent) {
          showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:cliManager.loadFailed"));
        }
      } finally {
        if (seq === seqRef.current && !silent) {
          setLoading(false);
          setCheckingAll(false);
        }
      }
    },
    [env.backend, items.length, onUpdateCountChange],
  );

  useEffect(() => {
    if (!open) return;
    void fetchItems(true, false);
  }, [open]);

  const anyBusy = useMemo(() => items.some(isCliBusy), [items]);
  useEffect(() => {
    if (!open || !anyBusy) return;
    const timer = setInterval(() => {
      void fetchItems(false, false, true);
    }, 650);
    return () => clearInterval(timer);
  }, [open, anyBusy, fetchItems]);

  const handleToggleExpand = (id: string) => {
    const next = new Set(expandedIds);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setExpandedRaw(JSON.stringify([...next]));
  };

  const replaceItem = (updated: CLIStatusItem) => {
    setItems((prev) => {
      const next = prev.map((it) => (it.id === updated.id ? updated : it));
      onUpdateCountChange(next.filter((x) => Boolean(x.available && x.updateAvailable)).length);
      return next;
    });
  };

  const handleUpgrade = async (item: CLIStatusItem, preferManaged = false) => {
    try {
      const updated = await env.backend.call("ai.startCLIUpgrade", { id: item.id, preferManaged });
      busyPrevRef.current.add(item.id);
      replaceItem(updated);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:cliManager.startUpgradeFailed"));
    }
  };

  const handleCancel = async (item: CLIStatusItem) => {
    try {
      const updated = await env.backend.call("ai.cancelCLIUpgrade", { id: item.id });
      replaceItem(updated);
    } catch {
      // 取消失败静默交由轮询状态对齐
    }
  };

  const handleCheckOne = async (id: string) => {
    setCheckingId(id);
    try {
      await fetchItems(true, true, true);
    } finally {
      setCheckingId(null);
    }
  };

  const handleUpgradeAll = async () => {
    const targets = items.filter((it) => it.canUpgrade && needsCliAction(it) && !isCliBusy(it));
    for (const target of targets) {
      await handleUpgrade(target, false);
    }
  };

  const handlePickCustomPath = async (item: CLIStatusItem) => {
    const picked = await onPickClientExe(item.displayName);
    if (!picked) return;
    try {
      const updated = await env.backend.call("ai.setCLICustomPath", { id: item.id, path: picked });
      replaceItem(updated);
      showMoteHaloToast(t("aiWorkbench:cliManager.customPathSaved", { name: item.displayName }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:cliManager.customPathFailed"));
    }
  };

  const handleResetCustomPath = async (item: CLIStatusItem) => {
    try {
      const updated = await env.backend.call("ai.setCLICustomPath", { id: item.id, path: "" });
      replaceItem(updated);
      showMoteHaloToast(t("aiWorkbench:cliManager.customPathReset", { name: item.displayName }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:cliManager.customPathFailed"));
    }
  };

  const handleOpenDir = async (binaryPath: string) => {
    try {
      await env.backend.call("ai.openCLIDirectory", { path: binaryPath });
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.openPathFailed"));
    }
  };

  const readyCount = items.filter((it) => it.available && it.compatible).length;
  const actionableCount = items.filter((it) => it.canUpgrade && needsCliAction(it) && !isCliBusy(it)).length;
  const updateCount = items.filter((it) => Boolean(it.available && it.updateAvailable)).length;

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:cliManager.title")}
      subtitle={t("aiWorkbench:cliManager.subtitle")}
      icon={<TerminalSquare size={18} style={{ color: "var(--motehalo-accent-text)" }} />}
      maxWidth="700px"
      fixedHeight="min(580px, calc(100vh - 64px))"
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col p-0"
      testId="cli-manager-dialog"
    >
      {/* 顶部紧凑控制台摘要头 */}
      <div
        className="flex shrink-0 flex-wrap items-center justify-between gap-2 px-4 py-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          borderBottom: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex flex-wrap items-center gap-3 text-[12px]">
          <SummaryPill label={t("aiWorkbench:cliManager.statManaged")} value={String(items.length)} />
          <SummaryPill label={t("aiWorkbench:cliManager.statReady")} value={String(readyCount)} tone={readyCount === items.length && items.length > 0 ? "success" : "neutral"} />
          {updateCount > 0 ? (
            <MoteHaloBadge tone="accent">
              <span className="inline-flex items-center gap-1 tabular-nums">
                <ArrowUpCircle size={11} />
                {t("aiWorkbench:cliManager.statUpdatable", { count: updateCount })}
              </span>
            </MoteHaloBadge>
          ) : items.length > 0 && readyCount === items.length && !checkingAll ? (
            <MoteHaloBadge tone="success">
              <span className="inline-flex items-center gap-1">
                <CheckCircle2 size={11} />
                {t("aiWorkbench:cliManager.statAllLatest")}
              </span>
            </MoteHaloBadge>
          ) : null}
        </div>

        <div className="flex shrink-0 items-center gap-2">
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={checkingAll || loading}
            data-testid="cli-check-all-btn"
            icon={<RefreshCw size={12} className={checkingAll ? "animate-spin" : ""} />}
            onClick={() => void fetchItems(true, true)}
          >
            {checkingAll ? t("aiWorkbench:cliManager.checking") : t("aiWorkbench:cliManager.checkAll")}
          </MoteHaloButton>
          {actionableCount > 0 && (
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="cli-upgrade-all-btn"
              icon={<ArrowUpCircle size={13} />}
              onClick={() => void handleUpgradeAll()}
            >
              {t("aiWorkbench:cliManager.upgradeAll", { count: actionableCount })}
            </MoteHaloButton>
          )}
        </div>
      </div>

      {/* CLI 卡片列表独立滚动区 */}
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3.5">
        {loading && items.length === 0 ? (
          <LoadingSkeleton />
        ) : items.length === 0 ? (
          <div
            data-testid="cli-manager-empty"
            className="flex flex-1 flex-col items-center justify-center gap-2 rounded-[14px] px-4 py-12 text-center"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px dashed var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            <TerminalSquare size={26} className="opacity-50" />
            <p className="text-[13px] font-medium">{t("aiWorkbench:cliManager.empty")}</p>
          </div>
        ) : (
          items.map((item) => (
            <CLIManagerCard
              key={item.id}
              item={item}
              expanded={expandedIds.has(item.id)}
              checking={checkingAll || checkingId === item.id}
              onToggleExpand={() => handleToggleExpand(item.id)}
              onRefresh={() => void handleCheckOne(item.id)}
              onUpgrade={(preferManaged) => void handleUpgrade(item, preferManaged)}
              onCancel={() => void handleCancel(item)}
              onCopyText={onCopyText}
              onOpenDir={(p) => void handleOpenDir(p)}
              onOpenRelease={onOpenExternal}
              onPickCustomPath={() => void handlePickCustomPath(item)}
              onResetCustomPath={() => void handleResetCustomPath(item)}
            />
          ))
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};

const SummaryPill: React.FC<{
  readonly label: string;
  readonly value: string;
  readonly tone?: "neutral" | "success";
}> = ({ label, value, tone = "neutral" }) => (
  <div className="inline-flex items-baseline gap-1.5 whitespace-nowrap">
    <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
      {label}
    </span>
    <span
      className="font-mono text-[13px] font-bold tabular-nums"
      style={{ color: tone === "success" ? "var(--motehalo-success-text)" : "var(--motehalo-text-primary)" }}
    >
      {value}
    </span>
  </div>
);
