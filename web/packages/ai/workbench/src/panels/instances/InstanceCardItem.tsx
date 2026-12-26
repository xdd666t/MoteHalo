import React from "react";
import {
  AlertTriangle,
  AppWindow,
  CopyPlus,
  Edit3,
  Fingerprint,
  FolderOpen,
  Globe,
  Loader2,
  Play,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Square,
  Terminal,
  Trash2,
  ZapOff,
} from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton } from "@motehalo/core-design-system";
import type { ManagedInstance } from "@motehalo/ai-sdk";

export type InstanceBusyAction = "start" | "stop" | "preflight" | "clone" | "delete" | "reset";

export interface InstanceCardItemProps {
  readonly inst: ManagedInstance;
  readonly instBusyAction: InstanceBusyAction | null;
  readonly boundLabel: string;
  readonly variantLabel: string | null;
  readonly supportsLocalStateBootstrap: boolean;
  readonly onOpenProfileDir: (dir: string) => void;
  readonly onFocus: (id: string) => void;
  readonly onStart: (id: string, unboundBootstrap: boolean) => void;
  readonly onStop: (id: string, force: boolean) => void;
  readonly onPreflight: (inst: ManagedInstance) => void;
  readonly onClone: (inst: ManagedInstance) => void;
  readonly onRequestReset: (inst: ManagedInstance) => void;
  readonly onEdit: (inst: ManagedInstance) => void;
  readonly onDelete: (inst: ManagedInstance) => void;
}

export const InstanceCardItem: React.FC<InstanceCardItemProps> = ({
  inst,
  instBusyAction,
  boundLabel,
  variantLabel,
  supportsLocalStateBootstrap,
  onOpenProfileDir,
  onFocus,
  onStart,
  onStop,
  onPreflight,
  onClone,
  onRequestReset,
  onEdit,
  onDelete,
}) => {
  useAppLocale();
  const busyLifecycle =
    instBusyAction === "start" ||
    instBusyAction === "stop" ||
    instBusyAction === "delete" ||
    instBusyAction === "reset";
  const hasWarnings = (inst.isolationWarnings?.length ?? 0) > 0;
  const needsBootstrap = supportsLocalStateBootstrap && !inst.localStateReady && !inst.running;

  return (
    <div
      data-testid={`instance-card-${inst.id}`}
      className="flex flex-col justify-between gap-2.5 rounded-[13px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: inst.running ? "1.5px solid var(--motehalo-success)" : "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {inst.name}
            </span>
            {inst.launchMode === "cli" && (
              <MoteHaloBadge tone="purple">
                <Terminal size={10} className="mr-0.5 inline" />
                CLI
              </MoteHaloBadge>
            )}
            {variantLabel && <MoteHaloBadge tone="neutral">{variantLabel}</MoteHaloBadge>}
            {supportsLocalStateBootstrap && (
              <MoteHaloBadge tone={inst.localStateReady ? "success" : "warning"}>
                {inst.localStateReady ? t("aiWorkbench:instances.localReady") : t("aiWorkbench:instances.localPending")}
              </MoteHaloBadge>
            )}
          </div>
          <div className="mt-1 truncate text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("aiWorkbench:instances.boundAccountPrefix", { label: boundLabel })}
          </div>
        </div>
        <MoteHaloBadge tone={inst.running ? "success" : "neutral"} dot>
          {inst.running ? (inst.lastPid ? `PID ${inst.lastPid}` : t("aiWorkbench:instances.running")) : t("aiWorkbench:instances.stopped")}
        </MoteHaloBadge>
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
        <MoteHaloBadge tone={inst.fingerprintMode === "system_default" ? "neutral" : "accent"}>
          <Fingerprint size={10} className="mr-0.5 inline" />
          {inst.fingerprintLabel || t("aiWorkbench:instances.defaultFpLabel")}
          {inst.fingerprintShort ? ` · ${inst.fingerprintShort}` : ""}
        </MoteHaloBadge>
        <MoteHaloBadge tone={inst.proxy?.failClosed ? "success" : "neutral"}>
          <Globe size={10} className="mr-0.5 inline" />
          {inst.effectiveProxyLabel || t("aiWorkbench:instances.defaultProxyLabel")}
          {inst.lastExitCountry ? ` [${inst.lastExitCountry}]` : ""}
        </MoteHaloBadge>
        {inst.proxy?.failClosed && (
          <MoteHaloBadge tone="purple">
            <ShieldCheck size={10} className="mr-0.5 inline" />
            Fail-Closed
          </MoteHaloBadge>
        )}
        {inst.extensionsMode === "isolated" && <MoteHaloBadge tone="neutral">{t("aiWorkbench:instances.isolatedExtBadge")}</MoteHaloBadge>}
        {inst.lastExitIp && (
          <span className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:instances.exitIpLabel", { ip: inst.lastExitIp })}
          </span>
        )}
      </div>

      {hasWarnings && (
        <div
          className="flex flex-col gap-0.5 rounded-[8px] px-2.5 py-1.5 text-[10px]"
          style={{
            backgroundColor: "color-mix(in srgb, var(--motehalo-warning) 10%, transparent)",
            border: "1px solid color-mix(in srgb, var(--motehalo-warning) 35%, transparent)",
            color: "var(--motehalo-warning-text)",
          }}
        >
          {inst.isolationWarnings!.map((w, idx) => (
            <div key={idx} className="flex items-start gap-1">
              <AlertTriangle size={11} className="mt-0.5 shrink-0" />
              <span>{w}</span>
            </div>
          ))}
        </div>
      )}

      <div
        className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 font-mono text-[10px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
      >
        <span className="truncate" title={inst.profileDir}>
          {inst.profileDir}
        </span>
        <button
          type="button"
          title={t("aiWorkbench:instances.openDirTitle")}
          onClick={() => onOpenProfileDir(inst.profileDir)}
          className="shrink-0 cursor-pointer hover:text-[var(--motehalo-accent-text)]"
        >
          <FolderOpen size={12} />
        </button>
      </div>

      <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <div className="flex flex-wrap items-center gap-1.5">
          {inst.running ? (
            <>
              {inst.launchMode !== "cli" && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  icon={<AppWindow size={11} />}
                  onClick={() => onFocus(inst.id)}
                >
                  {t("aiWorkbench:instances.focusBtn")}
                </MoteHaloButton>
              )}
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={busyLifecycle}
                icon={instBusyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                onClick={() => onStop(inst.id, false)}
              >
                {t("aiWorkbench:instances.stopBtn")}
              </MoteHaloButton>
              <MoteHaloIconButton
                size="sm"
                variant="danger"
                title={t("aiWorkbench:instances.forceStopTitle")}
                aria-label={t("aiWorkbench:instances.forceStopAria")}
                disabled={busyLifecycle}
                onClick={() => onStop(inst.id, true)}
              >
                <ZapOff size={12} />
              </MoteHaloIconButton>
            </>
          ) : (
            <>
              {needsBootstrap ? (
                <MoteHaloButton
                  size="sm"
                  variant="primary"
                  disabled={busyLifecycle}
                  icon={instBusyAction === "start" ? <Loader2 size={11} className="animate-spin" /> : <Sparkles size={11} />}
                  onClick={() => onStart(inst.id, true)}
                >
                  {t("aiWorkbench:instances.bootstrapBtn")}
                </MoteHaloButton>
              ) : (
                <MoteHaloButton
                  size="sm"
                  variant="primary"
                  disabled={busyLifecycle}
                  icon={instBusyAction === "start" ? <Loader2 size={11} className="animate-spin" /> : <Play size={11} />}
                  onClick={() => onStart(inst.id, false)}
                >
                  {t("aiWorkbench:instances.startBtn")}
                </MoteHaloButton>
              )}
              <MoteHaloIconButton
                size="sm"
                title={t("aiWorkbench:instances.preflightTip")}
                aria-label={t("aiWorkbench:instances.preflightAria", { name: inst.name })}
                disabled={instBusyAction === "preflight"}
                onClick={() => onPreflight(inst)}
              >
                {instBusyAction === "preflight" ? <Loader2 size={12} className="animate-spin" /> : <ShieldAlert size={12} />}
              </MoteHaloIconButton>
            </>
          )}
        </div>
        <div className="flex items-center gap-1">
          <MoteHaloIconButton
            size="sm"
            title={t("aiWorkbench:instances.cloneTip")}
            aria-label={t("aiWorkbench:instances.cloneAria", { name: inst.name })}
            disabled={instBusyAction === "clone"}
            onClick={() => onClone(inst)}
          >
            {instBusyAction === "clone" ? <Loader2 size={12} className="animate-spin" /> : <CopyPlus size={12} />}
          </MoteHaloIconButton>
          <MoteHaloIconButton
            size="sm"
            title={t("aiWorkbench:instances.resetTip")}
            aria-label={t("aiWorkbench:instances.resetAria", { name: inst.name })}
            disabled={busyLifecycle || inst.running}
            onClick={() => onRequestReset(inst)}
          >
            <RotateCcw size={12} />
          </MoteHaloIconButton>
          <MoteHaloIconButton
            size="sm"
            title={t("aiWorkbench:instances.editTip")}
            aria-label={t("aiWorkbench:instances.editTip")}
            disabled={busyLifecycle || inst.running}
            onClick={() => onEdit(inst)}
          >
            <Edit3 size={12} />
          </MoteHaloIconButton>
          {!inst.isDefault && (
            <MoteHaloIconButton
              size="sm"
              variant="danger"
              title={t("aiWorkbench:instances.deleteTip")}
              aria-label={t("aiWorkbench:instances.deleteTip")}
              disabled={busyLifecycle || inst.running}
              onClick={() => onDelete(inst)}
            >
              <Trash2 size={12} />
            </MoteHaloIconButton>
          )}
        </div>
      </div>
    </div>
  );
};
