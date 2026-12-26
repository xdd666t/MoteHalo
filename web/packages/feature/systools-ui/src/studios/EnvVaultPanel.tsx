import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, ShieldAlert, Trash2 } from "lucide-react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloConfirmDialog,
  MoteHaloIconButton,
  MoteHaloInput,
  MoteHaloSearchInput,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

interface EnvSnapshot {
  userPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  systemPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  userVariables: Array<{ key: string; value: string; scope?: string }>;
  systemVariables: Array<{ key: string; value: string; scope?: string }>;
  userDeadCount: number;
  systemDeadCount: number;
  variables: Array<{ key: string; value: string; scope?: string }>;
}

const systoolsLoadErrorToastId = (msg: string): string => `systools-load-error:${msg}`;

export const EnvVaultPanel: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [snap, setSnap] = useState<EnvSnapshot | null>(null);
  const [query, setQuery] = useTraceString(SysToolsTraceKeys.systoolsEnvQuery);
  const [newPath, setNewPath] = useState("");
  const [newKey, setNewKey] = useState("");
  const [newVal, setNewVal] = useState("");
  const [busyAction, setBusyAction] = useState<
    null | "clean_dead" | "add_path" | "remove_path" | "upsert_env" | "delete_env"
  >(null);
  const [deleteEnvKey, setDeleteEnvKey] = useState<string | null>(null);
  const [removePathTarget, setRemovePathTarget] = useState<{ index: number; path: string } | null>(null);
  const removePathBusyRef = useRef(false);
  const deleteEnvBusyRef = useRef(false);

  const load = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.inspectEnv", {});
      setSnap(res);
    } catch (err) {
      const msg = err instanceof Error ? err.message : t("systools:panels.envReadFailed");
      showMoteHaloToast(msg, { id: systoolsLoadErrorToastId(msg), tone: "error" });
    }
  }, [env]);

  useEffect(() => {
    void load();
  }, [load]);

  const filteredVars = useMemo(() => {
    const list = snap?.variables ?? [];
    const q = query.trim().toLowerCase();
    return q ? list.filter((v) => v.key.toLowerCase().includes(q) || v.value.toLowerCase().includes(q)) : list;
  }, [snap, query]);

  const handleConfirmRemovePath = async () => {
    if (!snap || !removePathTarget || removePathBusyRef.current) return;
    const target = removePathTarget;
    const prevEntries = snap.userPathEntries.map((x) => x.path);
    const nextEntries = snap.userPathEntries.filter((_, idx) => idx !== target.index).map((x) => x.path);
    removePathBusyRef.current = true;
    setBusyAction("remove_path");
    try {
      await env.backend.call("systools.saveUserPath", { entries: nextEntries });
      setRemovePathTarget(null);
      showMoteHaloToast(t("systools:panels.pathRemoved"), {
        action: {
          label: t("systools:panels.undo"),
          onClick: () => {
            void env.backend
              .call("systools.saveUserPath", { entries: prevEntries })
              .then(() => {
                showMoteHaloToast(t("systools:panels.pathRestored"));
                void load();
              })
              .catch((err) => {
                showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.pathRestoreFailed"), {
                  id: "systools-env-restore-error",
                  tone: "error",
                });
              });
          },
        },
      });
      void load();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.pathRemoveFailed"), {
        id: "systools-env-remove-error",
        tone: "error",
      });
    } finally {
      removePathBusyRef.current = false;
      setBusyAction((cur) => (cur === "remove_path" ? null : cur));
    }
  };

  const handleConfirmDeleteEnv = async () => {
    if (!deleteEnvKey || deleteEnvBusyRef.current) return;
    const targetKey = deleteEnvKey;
    deleteEnvBusyRef.current = true;
    setBusyAction("delete_env");
    try {
      await env.backend.call("systools.deleteUserEnv", { key: targetKey });
      setDeleteEnvKey(null);
      showMoteHaloToast(t("systools:panels.varDeleted", { key: targetKey }));
      void load();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.varDeleteFailed"), {
        id: "systools-env-delete-error",
        tone: "error",
      });
    } finally {
      deleteEnvBusyRef.current = false;
      setBusyAction((cur) => (cur === "delete_env" ? null : cur));
    }
  };

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col gap-3.5 overflow-y-auto p-4">
      <div className="grid min-w-0 gap-3.5 lg:grid-cols-2">
        <MoteHaloCard className="flex min-w-0 flex-col gap-2.5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 flex-1 truncate text-xs font-semibold" title={t("systools:panels.userPathTitle")}>{t("systools:panels.userPathTitle")}</span>
            {(snap?.userDeadCount ?? 0) > 0 && (
              <MoteHaloButton
                size="sm"
                variant="danger"
                className="shrink-0"
                icon={<ShieldAlert size={12} />}
                disabled={busyAction === "clean_dead"}
                onClick={async () => {
                  if (!snap) return;
                  setBusyAction("clean_dead");
                  try {
                    const alive = snap.userPathEntries.filter((e) => e.exists).map((e) => e.path);
                    await env.backend.call("systools.saveUserPath", { entries: alive });
                    showMoteHaloToast(t("systools:panels.deadCleaned"));
                    void load();
                  } catch (err) {
                    showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.deadCleanFailed"), { id: "systools-env-clean-error", tone: "error" });
                  } finally {
                    setBusyAction((cur) => (cur === "clean_dead" ? null : cur));
                  }
                }}
              >
                {t("systools:panels.cleanDeadBtn", { count: snap?.userDeadCount ?? 0 })}
              </MoteHaloButton>
            )}
          </div>
          <div className="flex min-w-0 gap-2">
            <MoteHaloInput value={newPath} onChange={(e) => setNewPath(e.target.value)} placeholder={t("systools:panels.addPathPlaceholder")} className="h-8 min-w-0 flex-1 text-xs" />
            <MoteHaloButton
              size="sm"
              variant="primary"
              className="shrink-0"
              disabled={!newPath.trim() || busyAction === "add_path"}
              onClick={async () => {
                if (!snap) return;
                setBusyAction("add_path");
                try {
                  await env.backend.call("systools.saveUserPath", { entries: [...snap.userPathEntries.map((e) => e.path), newPath.trim()] });
                  setNewPath("");
                  showMoteHaloToast(t("systools:panels.pathAdded"));
                  void load();
                } catch (err) {
                  showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.pathAddFailed"), { id: "systools-env-add-error", tone: "error" });
                } finally {
                  setBusyAction((cur) => (cur === "add_path" ? null : cur));
                }
              }}
            >
              {t("systools:panels.add")}
            </MoteHaloButton>
          </div>
          <div className="flex max-h-56 min-w-0 flex-col gap-1 overflow-y-auto">
            {(snap?.userPathEntries ?? []).map((e, i) => (
              <div key={e.path + i} className="flex min-w-0 items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-xs" style={{ backgroundColor: e.exists ? "var(--motehalo-surface-subtle)" : "var(--motehalo-danger-soft)" }}>
                <span className="min-w-0 flex-1 truncate font-mono" title={e.path}>{e.path}</span>
                <div className="flex shrink-0 items-center gap-1">
                  {!e.exists && <AlertTriangle size={11} style={{ color: "var(--motehalo-danger-text)" }} />}
                  <MoteHaloIconButton
                    size="sm"
                    variant="danger"
                    disabled={busyAction === "remove_path"}
                    title={t("systools:panels.removePathTitle", { path: e.path })}
                    onClick={() => setRemovePathTarget({ index: i, path: e.path })}
                  >
                    <Trash2 size={11} />
                  </MoteHaloIconButton>
                </div>
              </div>
            ))}
          </div>
        </MoteHaloCard>

        <MoteHaloCard className="flex min-w-0 flex-col gap-2.5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 flex-1 truncate text-xs font-semibold" title={t("systools:panels.sysPathTitle")}>{t("systools:panels.sysPathTitle")}</span>
            <MoteHaloBadge tone="accent" className="shrink-0 whitespace-nowrap">{t("systools:panels.entriesCount", { count: snap?.systemPathEntries?.length ?? 0 })}</MoteHaloBadge>
          </div>
          <div className="flex max-h-64 min-w-0 flex-col gap-1 overflow-y-auto">
            {(snap?.systemPathEntries ?? []).map((e, i) => (
              <div key={e.path + i} className="flex min-w-0 items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                <span className="min-w-0 flex-1 truncate font-mono" title={e.path}>{e.path}</span>
                <MoteHaloBadge tone={e.exists ? "success" : "warning"} className="shrink-0 whitespace-nowrap">{t(e.exists ? "systools:panels.valid" : "systools:panels.missing")}</MoteHaloBadge>
              </div>
            ))}
          </div>
        </MoteHaloCard>
      </div>

      <MoteHaloCard className="flex min-w-0 flex-col gap-2.5 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">{t("systools:panels.envVarsTitle", { count: filteredVars.length })}</span>
          <MoteHaloSearchInput value={query} onChange={setQuery} placeholder={t("systools:panels.filterVarsPlaceholder")} className="w-full max-w-[224px] sm:w-56" />
        </div>
        <div className="flex min-w-0 flex-wrap gap-2">
          <MoteHaloInput value={newKey} onChange={(e) => setNewKey(e.target.value)} placeholder={t("systools:panels.varKeyPlaceholder")} className="h-8 min-w-[140px] flex-1 font-mono text-xs sm:w-48 sm:flex-none" />
          <MoteHaloInput value={newVal} onChange={(e) => setNewVal(e.target.value)} placeholder={t("systools:panels.varValPlaceholder")} className="h-8 min-w-[160px] flex-1 font-mono text-xs" />
          <MoteHaloButton
            size="sm"
            variant="primary"
            className="shrink-0"
            disabled={!newKey.trim() || busyAction === "upsert_env"}
            onClick={async () => {
              if (busyAction === "upsert_env") return;
              setBusyAction("upsert_env");
              try {
                await env.backend.call("systools.upsertUserEnv", { key: newKey.trim(), value: newVal });
                setNewKey("");
                setNewVal("");
                void load();
                showMoteHaloToast(t("systools:panels.varSaved"));
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : t("systools:panels.varSaveFailed"), { id: "systools-env-upsert-error", tone: "error" });
              } finally {
                setBusyAction((cur) => (cur === "upsert_env" ? null : cur));
              }
            }}
          >
            {t("systools:panels.saveUserVar")}
          </MoteHaloButton>
        </div>
        <div className="max-h-64 min-w-0 overflow-auto rounded-[10px]" style={{ border: "1px solid var(--motehalo-border)" }}>
          <table className="w-full table-fixed text-left text-xs">
            <tbody>
              {filteredVars.length === 0 ? (
                <tr>
                  <td colSpan={4} className="px-3 py-8 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {t("systools:panels.noVarsMatch")}
                  </td>
                </tr>
              ) : (
                <>
                  {filteredVars.slice(0, 150).map((v) => (
                    <tr key={(v.scope ?? "") + v.key} style={{ borderBottom: "1px solid var(--motehalo-border)" }}>
                      <td className="w-[68px] px-2.5 py-1.5"><MoteHaloBadge tone={v.scope === "user" ? "accent" : "neutral"} className="whitespace-nowrap">{t(v.scope === "user" ? "systools:panels.scopeUser" : "systools:panels.scopeSystem")}</MoteHaloBadge></td>
                      <td className="w-[32%] min-w-0 break-all px-2.5 py-1.5 font-mono font-semibold" title={v.key}>{v.key}</td>
                      <td className="min-w-0 break-all px-2.5 py-1.5 font-mono" title={v.value} style={{ color: "var(--motehalo-text-secondary)" }}>{v.value}</td>
                      <td className="w-[40px] px-2 py-1.5 text-right">
                        {v.scope === "user" && (
                          <MoteHaloIconButton size="sm" variant="danger" disabled={busyAction === "delete_env"} title={t("systools:panels.deleteVarTitle", { key: v.key })} onClick={() => setDeleteEnvKey(v.key)}>
                            <Trash2 size={11} />
                          </MoteHaloIconButton>
                        )}
                      </td>
                    </tr>
                  ))}
                  {filteredVars.length > 150 && (
                    <tr>
                      <td colSpan={4} className="px-3 py-2 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {t("systools:panels.varsTruncated", { count: filteredVars.length })}
                      </td>
                    </tr>
                  )}
                </>
              )}
            </tbody>
          </table>
        </div>
      </MoteHaloCard>

      <MoteHaloConfirmDialog
        open={removePathTarget !== null}
        danger
        busy={busyAction === "remove_path"}
        title={t("systools:panels.confirmRemovePathTitle")}
        description={removePathTarget ? t("systools:panels.confirmRemovePathDesc", { path: removePathTarget.path }) : ""}
        confirmLabel={t("systools:panels.confirmRemovePathBtn")}
        onCancel={() => {
          if (!removePathBusyRef.current) setRemovePathTarget(null);
        }}
        onConfirm={() => void handleConfirmRemovePath()}
      />

      <MoteHaloConfirmDialog
        open={deleteEnvKey !== null}
        danger
        busy={busyAction === "delete_env"}
        title={t("systools:panels.confirmDelVarTitle")}
        description={deleteEnvKey ? t("systools:panels.confirmDelVarDesc", { key: deleteEnvKey }) : ""}
        confirmLabel={t("systools:panels.confirmDelVarBtn")}
        onCancel={() => {
          if (!deleteEnvBusyRef.current) setDeleteEnvKey(null);
        }}
        onConfirm={() => void handleConfirmDeleteEnv()}
      />
    </div>
  );
};
