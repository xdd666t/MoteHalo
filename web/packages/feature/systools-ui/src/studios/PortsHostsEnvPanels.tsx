import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Layers,
  Plus,
  RefreshCw,
  Save,
  Shield,
  Trash2,
  Zap,
} from "lucide-react";
export { EnvVaultPanel } from "./EnvVaultPanel";
import {
  useAppEnvironment,
  useRpcQuery,
  useTraceBool,
  useTraceState,
  useTraceString,
} from "@motehalo/app-desktop-ipc";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloConfirmDialog,
  MoteHaloFilterPills,
  MoteHaloIconButton,
  MoteHaloInput,
  MoteHaloSearchInput,
  MoteHaloSwitch,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

interface PortEntry {
  protocol: string;
  localAddr: string;
  port: number;
  state: string;
  pid: number;
  processName: string;
  memoryKb?: number;
  protected?: boolean;
}

interface HostsProfile {
  id: string;
  name: string;
  content: string;
  enabled: boolean;
  updatedAt: number;
}

interface HostsSnapshot {
  systemPath: string;
  systemContent: string;
  profiles: HostsProfile[];
}

const normalizeProto = (raw: string): "ALL" | "TCP" | "UDP" =>
  raw === "TCP" || raw === "UDP" ? raw : "ALL";

const EMPTY_PORTS: PortEntry[] = [];
const systoolsLoadErrorToastId = (msg: string): string => `systools-load-error:${msg}`;

export const PortsPanel: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [autoRefresh, setAutoRefresh] = useTraceBool(SysToolsTraceKeys.systoolsPortsAutoRefresh);
  const [query, setQuery] = useTraceString(SysToolsTraceKeys.systoolsPortsQuery);
  const [proto, setProto] = useTraceState<"ALL" | "TCP" | "UDP">(
    SysToolsTraceKeys.systoolsPortsProto,
    normalizeProto,
  );
  const [killTarget, setKillTarget] = useState<PortEntry | null>(null);

  const portsQuery = useRpcQuery(
    "systools.listPorts",
    {},
    {
      refetchInterval: autoRefresh ? 3500 : false,
      staleTime: 2_000,
      select: (res) => (res.ports ?? []) as PortEntry[],
    },
  );
  const ports = portsQuery.data ?? EMPTY_PORTS;
  const loading = portsQuery.isFetching;

  useEffect(() => {
    if (portsQuery.error) {
      const msg = portsQuery.error instanceof Error ? portsQuery.error.message : String(portsQuery.error);
      showMoteHaloToast(msg, { id: systoolsLoadErrorToastId(msg), tone: "error" });
    }
  }, [portsQuery.error, portsQuery.errorUpdatedAt]);

  const loadPorts = useCallback(async () => {
    await portsQuery.refetch();
  }, [portsQuery]);

  const errorMessage = portsQuery.error
    ? portsQuery.error instanceof Error
      ? portsQuery.error.message
      : String(portsQuery.error)
    : "";

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return ports.filter((p) => {
      if (proto !== "ALL" && p.protocol !== proto) return false;
      if (!q) return true;
      return (
        String(p.port).includes(q) ||
        String(p.pid).includes(q) ||
        (p.processName || "").toLowerCase().includes(q) ||
        (p.localAddr || "").toLowerCase().includes(q)
      );
    });
  }, [ports, query, proto]);

  const confirmKill = async () => {
    if (!killTarget) return;
    const target = killTarget;
    setKillTarget(null);
    try {
      await env.backend.call("systools.killProcess", { pid: target.pid });
      showMoteHaloToast(t("systools:panels.killedProc", { name: target.processName, pid: target.pid }));
      void loadPorts();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : String(err), { id: "systools-ports-kill-error", tone: "error" });
    }
  };

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col gap-2.5 p-3.5 sm:p-4">
      <div className="flex flex-wrap items-center gap-2" data-testid="ports-toolbar">
        <MoteHaloSearchInput value={query} onChange={setQuery} placeholder={t("systools:panels.portsSearchPlaceholder")} className="order-1 h-8 min-w-[160px] flex-1 max-w-[260px]" />
        <div className="order-2 ml-auto flex h-8 shrink-0 items-center gap-2 text-xs xl:order-3">
          <label className="flex h-8 shrink-0 items-center gap-1.5 whitespace-nowrap leading-none">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:panels.autoRefreshPorts")}</span>
            <MoteHaloSwitch checked={autoRefresh} onChange={setAutoRefresh} ariaLabel={t("systools:panels.autoRefreshAria")} />
          </label>
          <MoteHaloIconButton title={t("systools:panels.refreshNow")} disabled={loading} onClick={() => void loadPorts()}>
            <RefreshCw size={14} className={loading ? "animate-spin" : ""} />
          </MoteHaloIconButton>
        </div>
        <div className="order-3 flex w-full flex-wrap items-center gap-2 xl:order-2 xl:w-auto">
          <MoteHaloFilterPills
            value={proto}
            onChange={setProto}
            items={[
              { id: "ALL", label: t("systools:panels.filterAll") },
              { id: "TCP", label: "TCP" },
              { id: "UDP", label: "UDP" },
            ]}
          />
          <MoteHaloBadge tone="neutral" className="inline-flex h-6 shrink-0 items-center whitespace-nowrap">{t("systools:panels.portsCount", { count: filtered.length })}</MoteHaloBadge>
        </div>
      </div>

      {errorMessage && ports.length > 0 && (
        <div
          data-testid="ports-error-banner"
          className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-xs"
          style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)" }}
        >
          <span className="min-w-0 truncate" title={errorMessage}>{t("systools:panels.portsLoadErrorTitle")}: {errorMessage}</span>
          <MoteHaloButton size="sm" variant="secondary" className="h-6 shrink-0 px-2 text-[11px]" onClick={() => void loadPorts()}>
            {t("systools:panels.portsLoadErrorRetry")}
          </MoteHaloButton>
        </div>
      )}

      <div className="min-h-0 min-w-0 flex-1 overflow-auto rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
        <table className="w-full text-left text-xs">
          <thead className="sticky top-0 z-10" style={{ backgroundColor: "var(--motehalo-surface-subtle)", borderBottom: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}>
            <tr>
              <th className="whitespace-nowrap px-2.5 py-2.5 xl:px-3.5">{t("systools:panels.colProtocol")}</th>
              <th className="whitespace-nowrap px-2 py-2.5 xl:px-3">{t("systools:panels.colPort")}</th>
              <th className="hidden max-w-[130px] truncate whitespace-nowrap px-2 py-2.5 md:table-cell xl:max-w-[180px] xl:px-3">{t("systools:panels.colAddr")}</th>
              <th className="max-w-[120px] truncate whitespace-nowrap px-2 py-2.5 xl:max-w-[180px] xl:px-3">{t("systools:panels.colProc")}</th>
              <th className="hidden whitespace-nowrap px-2 py-2.5 md:table-cell xl:px-3">PID</th>
              <th className="hidden whitespace-nowrap px-2 py-2.5 text-right md:table-cell xl:px-3">{t("systools:panels.colMem")}</th>
              <th className="sticky right-0 whitespace-nowrap px-2.5 py-2.5 text-right xl:px-3.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>{t("systools:panels.colAction")}</th>
            </tr>
          </thead>
          <tbody>
            {loading && ports.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t("systools:panels.portsLoading")}
                </td>
              </tr>
            ) : errorMessage && ports.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-10">
                  <div
                    data-testid="ports-error-state"
                    className="mx-auto flex max-w-[400px] flex-col items-center gap-2.5 rounded-[12px] p-5 text-center"
                    style={{ backgroundColor: "var(--motehalo-danger-soft)", border: "1px solid color-mix(in srgb, var(--motehalo-danger) 28%, transparent)" }}
                  >
                    <AlertTriangle size={20} style={{ color: "var(--motehalo-danger-text)" }} />
                    <div className="text-xs font-semibold" style={{ color: "var(--motehalo-danger-text)" }}>
                      {t("systools:panels.portsLoadErrorTitle")}
                    </div>
                    <div className="break-words text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {errorMessage}
                    </div>
                    <MoteHaloButton
                      size="sm"
                      variant="secondary"
                      data-testid="ports-retry-btn"
                      icon={<RefreshCw size={12} />}
                      onClick={() => void loadPorts()}
                    >
                      {t("systools:panels.portsLoadErrorRetry")}
                    </MoteHaloButton>
                  </div>
                </td>
              </tr>
            ) : filtered.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t(query.trim() || proto !== "ALL" ? "systools:panels.portsNoMatch" : "systools:panels.portsEmpty")}
                </td>
              </tr>
            ) : (
              <>
                {filtered.slice(0, 200).map((e, idx) => {
                  const isProtected = Boolean(e.protected) || e.pid <= 4;
                  return (
                  <tr key={`${e.protocol}-${e.localAddr}-${e.pid}-${idx}`} className="group hover:bg-[var(--motehalo-surface-subtle)]" style={{ borderBottom: "1px solid var(--motehalo-border)" }}>
                    <td className="whitespace-nowrap px-2.5 py-2 xl:px-3.5"><MoteHaloBadge tone={e.protocol === "TCP" ? "accent" : "neutral"}>{e.protocol}</MoteHaloBadge></td>
                    <td className="whitespace-nowrap px-2 py-2 font-mono font-bold tabular-nums xl:px-3">{e.port}</td>
                    <td className="hidden max-w-[130px] truncate px-2 py-2 font-mono md:table-cell xl:max-w-[180px] xl:px-3" style={{ color: "var(--motehalo-text-secondary)" }} title={e.localAddr}>
                      <span className="block max-w-[130px] truncate xl:max-w-[180px]">{e.localAddr}</span>
                    </td>
                    <td className="max-w-[120px] truncate px-2 py-2 font-medium xl:max-w-[180px] xl:px-3" title={e.processName || "-"}>
                      <span className="block max-w-[120px] truncate xl:max-w-[180px]">{e.processName || "-"}</span>
                    </td>
                    <td className="hidden whitespace-nowrap px-2 py-2 font-mono tabular-nums md:table-cell xl:px-3" style={{ color: "var(--motehalo-text-secondary)" }}>{e.pid}</td>
                    <td className="hidden whitespace-nowrap px-2 py-2 text-right font-mono tabular-nums md:table-cell xl:px-3" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {e.memoryKb ? `${(e.memoryKb / 1024).toFixed(1)} MB` : "-"}
                    </td>
                    <td className="sticky right-0 whitespace-nowrap px-2.5 py-2 text-right group-hover:bg-[var(--motehalo-surface-subtle)] xl:px-3.5" style={{ backgroundColor: "var(--motehalo-surface)" }}>
                      {isProtected ? (
                        <span
                          data-testid={`port-protected-${e.pid}`}
                          title={t("systools:popover.protectedProc")}
                          className="inline-flex items-center gap-1 rounded-[7px] px-2 py-1 text-[11px] font-medium whitespace-nowrap"
                          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
                        >
                          <Shield size={11} className="shrink-0" />
                          <span>{t("systools:panels.systemProtected")}</span>
                        </span>
                      ) : (
                        <button
                          type="button"
                          onClick={() => setKillTarget(e)}
                          className="rounded-[7px] px-2.5 py-1 text-[11px] font-semibold cursor-pointer"
                          style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)" }}
                        >
                          {t("systools:panels.kill")}
                        </button>
                      )}
                    </td>
                  </tr>
                  );
                })}
                {filtered.length > 200 && (
                  <tr>
                    <td colSpan={7} className="px-4 py-2.5 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {t("systools:panels.portsTruncated", { count: filtered.length })}
                    </td>
                  </tr>
                )}
              </>
            )}
          </tbody>
        </table>
      </div>

      <MoteHaloConfirmDialog
        open={killTarget !== null}
        danger
        solidDanger
        title={t("systools:panels.confirmKillTitle")}
        description={killTarget ? t("systools:panels.confirmKillDesc", { port: killTarget.port, name: killTarget.processName, pid: killTarget.pid }) : ""}
        confirmLabel={t("systools:panels.confirmKillBtn")}
        onCancel={() => setKillTarget(null)}
        onConfirm={() => void confirmKill()}
      />
    </div>
  );
};

export const HostsPanel: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [snap, setSnap] = useState<HostsSnapshot | null>(null);
  const [editor, setEditor] = useState("");
  // @ephemeral-state: 编辑器基线仅用于瞬态计算未应用草稿脏态，不持久化
  const [baseline, setBaseline] = useState("");
  const [newName, setNewName] = useState("");
  const [busyAction, setBusyAction] = useState<null | "save_profile" | "apply_hosts">(null);
  const [deleteTarget, setDeleteTarget] = useState<HostsProfile | null>(null);
  const [pendingSwitch, setPendingSwitch] = useState<
    null | { kind: "profile"; profile: HostsProfile } | { kind: "compose" }
  >(null);
  const isDirty = editor !== baseline;

  const load = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.hostsSnapshot", {});
      const content = res.systemContent ?? "";
      setSnap(res);
      setEditor(content);
      setBaseline(content);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      showMoteHaloToast(msg, { id: systoolsLoadErrorToastId(msg), tone: "error" });
    }
  }, [env]);

  useEffect(() => {
    void load();
  }, [load]);

  const toggleProfile = async (prof: HostsProfile, enabled: boolean) => {
    try {
      const next = await env.backend.call("systools.upsertHostsProfile", {
        ...prof,
        enabled,
      });
      setSnap(next);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.hostsToggleFailed"), { id: "systools-hosts-toggle-error", tone: "error" });
    }
  };

  const applyComposeEnabled = async () => {
    try {
      const res = await env.backend.call("systools.composeHosts", {});
      setEditor(res.content);
      setBaseline(res.content);
      showMoteHaloToast(t("systools:panels.hostsComposed"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.hostsComposeFailed"), { id: "systools-hosts-compose-error", tone: "error" });
    }
  };

  const requestComposeEnabled = () => {
    if (isDirty) {
      setPendingSwitch({ kind: "compose" });
      return;
    }
    void applyComposeEnabled();
  };

  const requestSwitchProfile = (prof: HostsProfile) => {
    if (isDirty) {
      setPendingSwitch({ kind: "profile", profile: prof });
      return;
    }
    setEditor(prof.content);
    setBaseline(prof.content);
  };

  const confirmPendingSwitch = () => {
    const action = pendingSwitch;
    setPendingSwitch(null);
    if (!action) return;
    if (action.kind === "profile") {
      setEditor(action.profile.content);
      setBaseline(action.profile.content);
    } else {
      void applyComposeEnabled();
    }
  };

  const applyHostsBusyRef = useRef(false);

  const flushDns = async () => {
    try {
      await env.backend.call("systools.flushDNS", {});
      showMoteHaloToast(t("systools:panels.hostsDnsFlushed"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.hostsDnsFailed"), { id: "systools-hosts-dns-error", tone: "error" });
    }
  };

  return (
    <div className="grid h-full min-h-0 min-w-0 grid-cols-1 gap-3.5 overflow-y-auto p-4 lg:grid-cols-12">
      <MoteHaloCard className="flex min-w-0 flex-col gap-3 p-4 lg:col-span-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-[13px] font-semibold">{t("systools:panels.hostsLibraryTitle")}</span>
          <MoteHaloButton size="sm" variant="soft" icon={<Layers size={12} />} onClick={requestComposeEnabled}>
            {t("systools:panels.composeEnabled")}
          </MoteHaloButton>
        </div>
        <div className="flex gap-2">
          <MoteHaloInput value={newName} onChange={(e) => setNewName(e.target.value)} placeholder={t("systools:panels.newProfilePlaceholder")} className="h-8 text-xs" />
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={<Plus size={12} />}
            disabled={!newName.trim() || busyAction === "save_profile"}
            onClick={async () => {
              setBusyAction("save_profile");
              try {
                const res = await env.backend.call("systools.upsertHostsProfile", {
                  name: newName.trim(),
                  content: editor,
                  enabled: true,
                });
                setSnap(res);
                setNewName("");
                showMoteHaloToast(t("systools:panels.profileSaved"));
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.profileSaveFailed"));
              } finally {
                setBusyAction((cur) => (cur === "save_profile" ? null : cur));
              }
            }}
          >
            {t("systools:panels.save")}
          </MoteHaloButton>
        </div>
        <div className="flex flex-col gap-1.5">
          {(snap?.profiles ?? []).length === 0 ? (
            <div className="rounded-[9px] px-3 py-6 text-center text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}>
              {t("systools:panels.noProfiles")}
            </div>
          ) : (
            (snap?.profiles ?? []).map((p) => (
              <div key={p.id} className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                <button type="button" onClick={() => requestSwitchProfile(p)} className="min-w-0 flex-1 truncate text-left font-medium cursor-pointer">
                  {p.name}
                </button>
                <MoteHaloSwitch checked={p.enabled} onChange={(v) => void toggleProfile(p, v)} ariaLabel={t("systools:panels.enableProfileAria", { name: p.name })} />
                <MoteHaloIconButton
                  size="sm"
                  variant="danger"
                  title={t("systools:panels.deleteProfileTitle", { name: p.name })}
                  onClick={() => setDeleteTarget(p)}
                >
                  <Trash2 size={11} />
                </MoteHaloIconButton>
              </div>
            ))
          )}
        </div>
      </MoteHaloCard>

      <MoteHaloConfirmDialog
        open={deleteTarget !== null}
        danger
        title={t("systools:panels.confirmDelProfileTitle")}
        description={deleteTarget ? t("systools:panels.confirmDelProfileDesc", { name: deleteTarget.name }) : ""}
        confirmLabel={t("systools:panels.confirmDelProfileBtn")}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={async () => {
          const target = deleteTarget;
          setDeleteTarget(null);
          if (!target) return;
          try {
            const res = await env.backend.call("systools.deleteHostsProfile", { id: target.id });
            setSnap(res);
            showMoteHaloToast(t("systools:panels.profileDeleted", { name: target.name }));
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.profileDeleteFailed"), { id: "systools-hosts-delete-error", tone: "error" });
          }
        }}
      />

      <MoteHaloConfirmDialog
        open={pendingSwitch !== null}
        danger
        title={t("systools:panels.confirmDiscardHostsTitle")}
        description={
          pendingSwitch?.kind === "profile"
            ? t("systools:panels.confirmDiscardHostsProfileDesc", { name: pendingSwitch.profile.name })
            : t("systools:panels.confirmDiscardHostsComposeDesc")
        }
        confirmLabel={t("systools:panels.confirmDiscardHostsBtn")}
        onCancel={() => setPendingSwitch(null)}
        onConfirm={confirmPendingSwitch}
      />

      <MoteHaloCard className="flex min-w-0 flex-col gap-3 p-4 lg:col-span-8">
        <div className="flex min-w-0 flex-col items-stretch gap-2 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
          <div className="flex min-w-0 w-full items-center gap-2 sm:w-auto sm:min-w-[160px] sm:flex-1">
            <span className="min-w-0 truncate font-mono text-[11px]" title={snap?.systemPath || undefined} style={{ color: "var(--motehalo-text-tertiary)" }}>{snap?.systemPath || t("systools:panels.loading")}</span>
            {isDirty && (
              <span
                data-testid="hosts-dirty-badge"
                className="shrink-0 whitespace-nowrap rounded-full px-2 py-0.5 text-[11px] font-medium"
                style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }}
              >
                {t("systools:panels.hostsDirtyBadge")}
              </span>
            )}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" icon={<Zap size={12} />} onClick={() => void flushDns()}>
              {t("systools:panels.flushDnsBtn")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<Save size={12} />}
              disabled={busyAction === "apply_hosts"}
              onClick={async () => {
                if (applyHostsBusyRef.current) return;
                applyHostsBusyRef.current = true;
                setBusyAction("apply_hosts");
                try {
                  const res = await env.backend.call("systools.applyHosts", { content: editor });
                  setBaseline(editor);
                  showMoteHaloToast(res.message || t("systools:panels.hostsApplied"));
                  void load();
                } catch (err) {
                  showMoteHaloToast(err instanceof Error ? err.message : String(err), { id: "systools-hosts-apply-error", tone: "error" });
                } finally {
                  applyHostsBusyRef.current = false;
                  setBusyAction((cur) => (cur === "apply_hosts" ? null : cur));
                }
              }}
            >
              {t("systools:panels.applyHostsBtn")}
            </MoteHaloButton>
          </div>
        </div>
        <textarea
          value={editor}
          onChange={(e) => setEditor(e.target.value)}
          className="min-h-[380px] flex-1 rounded-[11px] p-3.5 font-mono text-xs leading-6 outline-none"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        />
      </MoteHaloCard>
    </div>
  );
};
