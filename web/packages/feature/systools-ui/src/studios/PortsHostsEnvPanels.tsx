import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Layers,
  Plus,
  RefreshCw,
  Save,
  ShieldAlert,
  Trash2,
  Zap,
} from "lucide-react";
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

interface PortEntry {
  protocol: string;
  localAddr: string;
  port: number;
  state: string;
  pid: number;
  processName: string;
  memoryKb?: number;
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

interface EnvSnapshot {
  userPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  systemPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  userVariables: Array<{ key: string; value: string; scope?: string }>;
  systemVariables: Array<{ key: string; value: string; scope?: string }>;
  userDeadCount: number;
  systemDeadCount: number;
  variables: Array<{ key: string; value: string; scope?: string }>;
}

const normalizeProto = (raw: string): "ALL" | "TCP" | "UDP" =>
  raw === "TCP" || raw === "UDP" ? raw : "ALL";

const EMPTY_PORTS: PortEntry[] = [];

export const PortsPanel: React.FC = () => {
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
      showMoteHaloToast(
        portsQuery.error instanceof Error ? portsQuery.error.message : String(portsQuery.error),
      );
    }
  }, [portsQuery.error, portsQuery.errorUpdatedAt]);

  const loadPorts = useCallback(async () => {
    await portsQuery.refetch();
  }, [portsQuery]);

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
      showMoteHaloToast(`已终止进程 ${target.processName} (PID ${target.pid})`);
      void loadPorts();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <MoteHaloSearchInput value={query} onChange={setQuery} placeholder="搜索端口、进程名或 PID..." className="w-[240px]" />
          <MoteHaloFilterPills
            value={proto}
            onChange={setProto}
            items={[
              { id: "ALL", label: "全部" },
              { id: "TCP", label: "TCP" },
              { id: "UDP", label: "UDP" },
            ]}
          />
          <MoteHaloBadge tone="neutral">{filtered.length} 项监听</MoteHaloBadge>
        </div>
        <div className="flex items-center gap-3 text-xs">
          <label className="flex items-center gap-1.5">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>3.5s 自动刷新</span>
            <MoteHaloSwitch checked={autoRefresh} onChange={setAutoRefresh} ariaLabel="自动刷新端口" />
          </label>
          <MoteHaloIconButton title="立即刷新" disabled={loading} onClick={() => void loadPorts()}>
            <RefreshCw size={14} className={loading ? "animate-spin" : ""} />
          </MoteHaloIconButton>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-auto rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
        <table className="w-full text-left text-xs">
          <thead className="sticky top-0 z-10" style={{ backgroundColor: "var(--motehalo-surface-subtle)", borderBottom: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}>
            <tr>
              <th className="px-3.5 py-2.5">协议</th>
              <th className="px-3 py-2.5">端口</th>
              <th className="px-3 py-2.5">监听地址</th>
              <th className="px-3 py-2.5">进程名</th>
              <th className="px-3 py-2.5">PID</th>
              <th className="px-3 py-2.5 text-right">内存</th>
              <th className="px-3.5 py-2.5 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            {loading && ports.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  正在采集本机 TCP/UDP 监听端口与进程信息...
                </td>
              </tr>
            ) : filtered.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {query.trim() || proto !== "ALL" ? "未找到匹配的监听端口或进程" : "当前未检测到监听中的端口"}
                </td>
              </tr>
            ) : (
              <>
                {filtered.slice(0, 200).map((e, idx) => (
                  <tr key={`${e.protocol}-${e.localAddr}-${e.pid}-${idx}`} className="hover:bg-[var(--motehalo-surface-subtle)]" style={{ borderBottom: "1px solid var(--motehalo-border)" }}>
                    <td className="px-3.5 py-2"><MoteHaloBadge tone={e.protocol === "TCP" ? "accent" : "neutral"}>{e.protocol}</MoteHaloBadge></td>
                    <td className="px-3 py-2 font-mono font-bold tabular-nums">{e.port}</td>
                    <td className="px-3 py-2 font-mono" style={{ color: "var(--motehalo-text-secondary)" }}>{e.localAddr}</td>
                    <td className="px-3 py-2 font-medium">{e.processName || "-"}</td>
                    <td className="px-3 py-2 font-mono tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>{e.pid}</td>
                    <td className="px-3 py-2 text-right font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {e.memoryKb ? `${(e.memoryKb / 1024).toFixed(1)} MB` : "-"}
                    </td>
                    <td className="px-3.5 py-2 text-right">
                      {e.pid > 4 && (
                        <button
                          type="button"
                          onClick={() => setKillTarget(e)}
                          className="rounded-[7px] px-2.5 py-1 text-[11px] font-semibold cursor-pointer"
                          style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger)" }}
                        >
                          结束
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
                {filtered.length > 200 && (
                  <tr>
                    <td colSpan={7} className="px-4 py-2.5 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      已展示前 200 条（共 {filtered.length} 条），请输入端口、进程名或 PID 缩小范围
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
        title="确认终止本地进程？"
        description={killTarget ? `强制结束占用端口 ${killTarget.port} 的进程「${killTarget.processName}」(PID ${killTarget.pid})。` : ""}
        confirmLabel="强制结束"
        onCancel={() => setKillTarget(null)}
        onConfirm={() => void confirmKill()}
      />
    </div>
  );
};

export const HostsPanel: React.FC = () => {
  const env = useAppEnvironment();
  const [snap, setSnap] = useState<HostsSnapshot | null>(null);
  const [editor, setEditor] = useState("");
  const [newName, setNewName] = useState("");
  const [busyAction, setBusyAction] = useState<null | "save_profile" | "apply_hosts">(null);
  const [deleteTarget, setDeleteTarget] = useState<HostsProfile | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.hostsSnapshot", {});
      setSnap(res);
      setEditor(res.systemContent ?? "");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : String(err));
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
      showMoteHaloToast(err instanceof Error ? err.message : "更新方案状态失败");
    }
  };

  const composeEnabled = async () => {
    try {
      const res = await env.backend.call("systools.composeHosts", {});
      setEditor(res.content);
      showMoteHaloToast("已将所有启用方案叠加合成为待写 Hosts（点击「写入系统」立即生效）");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "合成 Hosts 失败");
    }
  };

  const flushDns = async () => {
    try {
      await env.backend.call("systools.flushDNS", {});
      showMoteHaloToast("已刷新 Windows DNS 解析缓存");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "刷新 DNS 失败");
    }
  };

  return (
    <div className="grid h-full min-h-0 grid-cols-1 gap-3.5 overflow-y-auto p-4 lg:grid-cols-12">
      <MoteHaloCard className="flex flex-col gap-3 p-4 lg:col-span-4">
        <div className="flex items-center justify-between">
          <span className="text-[13px] font-semibold">可组合 Hosts 方案库</span>
          <MoteHaloButton size="sm" variant="soft" icon={<Layers size={12} />} onClick={() => void composeEnabled()}>
            合成启用项
          </MoteHaloButton>
        </div>
        <div className="flex gap-2">
          <MoteHaloInput value={newName} onChange={(e) => setNewName(e.target.value)} placeholder="将当前编辑区存为新方案..." className="h-8 text-xs" />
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
                showMoteHaloToast("方案已保存");
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : "保存方案失败");
              } finally {
                setBusyAction((cur) => (cur === "save_profile" ? null : cur));
              }
            }}
          >
            保存
          </MoteHaloButton>
        </div>
        <div className="flex flex-col gap-1.5">
          {(snap?.profiles ?? []).length === 0 ? (
            <div className="rounded-[9px] px-3 py-6 text-center text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}>
              暂无已保存方案，可将右侧内容存为新方案
            </div>
          ) : (
            (snap?.profiles ?? []).map((p) => (
              <div key={p.id} className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                <button type="button" onClick={() => setEditor(p.content)} className="min-w-0 flex-1 truncate text-left font-medium cursor-pointer">
                  {p.name}
                </button>
                <MoteHaloSwitch checked={p.enabled} onChange={(v) => void toggleProfile(p, v)} ariaLabel={`启用 ${p.name}`} />
                <MoteHaloIconButton
                  size="sm"
                  variant="danger"
                  title={`删除方案 ${p.name}`}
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
        title="确认删除 Hosts 方案？"
        description={deleteTarget ? `删除方案「${deleteTarget.name}」（不会改动当前系统 Hosts 文件）。` : ""}
        confirmLabel="删除方案"
        onCancel={() => setDeleteTarget(null)}
        onConfirm={async () => {
          const target = deleteTarget;
          setDeleteTarget(null);
          if (!target) return;
          try {
            const res = await env.backend.call("systools.deleteHostsProfile", { id: target.id });
            setSnap(res);
            showMoteHaloToast(`已删除方案「${target.name}」`);
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : "删除方案失败");
          }
        }}
      />

      <MoteHaloCard className="flex flex-col gap-3 p-4 lg:col-span-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="truncate font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{snap?.systemPath || "加载中..."}</span>
          <div className="flex items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" icon={<Zap size={12} />} onClick={() => void flushDns()}>
              刷新 DNS 缓存
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<Save size={12} />}
              disabled={busyAction === "apply_hosts"}
              onClick={async () => {
                setBusyAction("apply_hosts");
                try {
                  const res = await env.backend.call("systools.applyHosts", { content: editor });
                  showMoteHaloToast(res.message || "已写入系统 Hosts");
                  void load();
                } catch (err) {
                  showMoteHaloToast(err instanceof Error ? err.message : String(err));
                } finally {
                  setBusyAction((cur) => (cur === "apply_hosts" ? null : cur));
                }
              }}
            >
              写入系统 Hosts（自动备份 + UAC）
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

export const EnvVaultPanel: React.FC = () => {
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

  const load = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.inspectEnv", {});
      setSnap(res);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "读取环境变量失败");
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

  return (
    <div className="flex h-full min-h-0 flex-col gap-3.5 overflow-y-auto p-4">
      <div className="grid gap-3.5 lg:grid-cols-2">
        <MoteHaloCard className="flex flex-col gap-2.5 p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold">用户级 PATH (HKCU 可编辑 · 绝不污染系统 PATH)</span>
            {(snap?.userDeadCount ?? 0) > 0 && (
              <MoteHaloButton
                size="sm"
                variant="danger"
                icon={<ShieldAlert size={12} />}
                disabled={busyAction === "clean_dead"}
                onClick={async () => {
                  if (!snap) return;
                  setBusyAction("clean_dead");
                  try {
                    const alive = snap.userPathEntries.filter((e) => e.exists).map((e) => e.path);
                    await env.backend.call("systools.saveUserPath", { entries: alive });
                    showMoteHaloToast("已清理用户级死链并广播 WM_SETTINGCHANGE");
                    void load();
                  } catch (err) {
                    showMoteHaloToast(err instanceof Error ? err.message : "清理死链失败");
                  } finally {
                    setBusyAction((cur) => (cur === "clean_dead" ? null : cur));
                  }
                }}
              >
                清理 {snap?.userDeadCount} 条死链
              </MoteHaloButton>
            )}
          </div>
          <div className="flex gap-2">
            <MoteHaloInput value={newPath} onChange={(e) => setNewPath(e.target.value)} placeholder="追加用户 PATH 目录..." className="h-8 text-xs" />
            <MoteHaloButton
              size="sm"
              variant="primary"
              disabled={!newPath.trim() || busyAction === "add_path"}
              onClick={async () => {
                if (!snap) return;
                setBusyAction("add_path");
                try {
                  await env.backend.call("systools.saveUserPath", { entries: [...snap.userPathEntries.map((e) => e.path), newPath.trim()] });
                  setNewPath("");
                  showMoteHaloToast("已追加用户级 PATH 并自动备份");
                  void load();
                } catch (err) {
                  showMoteHaloToast(err instanceof Error ? err.message : "追加用户 PATH 失败");
                } finally {
                  setBusyAction((cur) => (cur === "add_path" ? null : cur));
                }
              }}
            >
              添加
            </MoteHaloButton>
          </div>
          <div className="flex max-h-56 flex-col gap-1 overflow-y-auto">
            {(snap?.userPathEntries ?? []).map((e, i) => (
              <div key={e.path + i} className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-xs" style={{ backgroundColor: e.exists ? "var(--motehalo-surface-subtle)" : "var(--motehalo-danger-soft)" }}>
                <span className="truncate font-mono">{e.path}</span>
                <div className="flex shrink-0 items-center gap-1">
                  {!e.exists && <AlertTriangle size={11} className="text-red-500" />}
                  <MoteHaloIconButton
                    size="sm"
                    variant="danger"
                    disabled={busyAction === "remove_path"}
                    title={`移除 PATH 项 ${e.path}`}
                    onClick={async () => {
                      if (!snap || busyAction === "remove_path") return;
                      setBusyAction("remove_path");
                      try {
                        await env.backend.call("systools.saveUserPath", {
                          entries: snap.userPathEntries.filter((_, idx) => idx !== i).map((x) => x.path),
                        });
                        showMoteHaloToast("已移除该用户 PATH 项并自动备份");
                        void load();
                      } catch (err) {
                        showMoteHaloToast(err instanceof Error ? err.message : "移除 PATH 项失败");
                      } finally {
                        setBusyAction((cur) => (cur === "remove_path" ? null : cur));
                      }
                    }}
                  >
                    <Trash2 size={11} />
                  </MoteHaloIconButton>
                </div>
              </div>
            ))}
          </div>
        </MoteHaloCard>

        <MoteHaloCard className="flex flex-col gap-2.5 p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold">系统级 PATH (HKLM 隔离只读)</span>
            <MoteHaloBadge tone="accent">{snap?.systemPathEntries?.length ?? 0} 条</MoteHaloBadge>
          </div>
          <div className="flex max-h-64 flex-col gap-1 overflow-y-auto">
            {(snap?.systemPathEntries ?? []).map((e, i) => (
              <div key={e.path + i} className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                <span className="truncate font-mono">{e.path}</span>
                <MoteHaloBadge tone={e.exists ? "success" : "warning"}>{e.exists ? "有效" : "缺失"}</MoteHaloBadge>
              </div>
            ))}
          </div>
        </MoteHaloCard>
      </div>

      <MoteHaloCard className="flex flex-col gap-2.5 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">用户 / 系统环境变量 ({filteredVars.length})</span>
          <MoteHaloSearchInput value={query} onChange={setQuery} placeholder="筛选变量..." className="w-56" />
        </div>
        <div className="flex flex-wrap gap-2">
          <MoteHaloInput value={newKey} onChange={(e) => setNewKey(e.target.value)} placeholder="变量名 (HKCU)" className="h-8 w-48 font-mono text-xs" />
          <MoteHaloInput value={newVal} onChange={(e) => setNewVal(e.target.value)} placeholder="变量值" className="h-8 flex-1 font-mono text-xs" />
          <MoteHaloButton
            size="sm"
            variant="primary"
            disabled={!newKey.trim() || busyAction === "upsert_env"}
            onClick={async () => {
              if (busyAction === "upsert_env") return;
              setBusyAction("upsert_env");
              try {
                await env.backend.call("systools.upsertUserEnv", { key: newKey.trim(), value: newVal });
                setNewKey("");
                setNewVal("");
                void load();
                showMoteHaloToast("已写入用户环境变量");
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : "写入用户环境变量失败");
              } finally {
                setBusyAction((cur) => (cur === "upsert_env" ? null : cur));
              }
            }}
          >
            写入用户变量
          </MoteHaloButton>
        </div>
        <div className="max-h-64 overflow-y-auto rounded-[10px]" style={{ border: "1px solid var(--motehalo-border)" }}>
          <table className="w-full text-left text-xs">
            <tbody>
              {filteredVars.length === 0 ? (
                <tr>
                  <td colSpan={4} className="px-3 py-8 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    未找到匹配的环境变量
                  </td>
                </tr>
              ) : (
                <>
                  {filteredVars.slice(0, 150).map((v) => (
                    <tr key={(v.scope ?? "") + v.key} style={{ borderBottom: "1px solid var(--motehalo-border)" }}>
                      <td className="w-16 px-2.5 py-1.5"><MoteHaloBadge tone={v.scope === "user" ? "accent" : "neutral"}>{v.scope === "user" ? "用户" : "系统"}</MoteHaloBadge></td>
                      <td className="w-48 px-2.5 py-1.5 font-mono font-semibold">{v.key}</td>
                      <td className="break-all px-2.5 py-1.5 font-mono" style={{ color: "var(--motehalo-text-secondary)" }}>{v.value}</td>
                      <td className="w-10 px-2 py-1.5 text-right">
                        {v.scope === "user" && (
                          <MoteHaloIconButton size="sm" variant="danger" disabled={busyAction === "delete_env"} title={`删除用户变量 ${v.key}`} onClick={() => setDeleteEnvKey(v.key)}>
                            <Trash2 size={11} />
                          </MoteHaloIconButton>
                        )}
                      </td>
                    </tr>
                  ))}
                  {filteredVars.length > 150 && (
                    <tr>
                      <td colSpan={4} className="px-3 py-2 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        已展示前 150 条（共 {filteredVars.length} 条），请输入关键词筛选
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
        open={deleteEnvKey !== null}
        danger
        title="确认删除用户环境变量？"
        description={deleteEnvKey ? `将从 HKCU\\Environment 删除变量「${deleteEnvKey}」（删除前会自动留存快照备份）。` : ""}
        confirmLabel="确认删除"
        onCancel={() => setDeleteEnvKey(null)}
        onConfirm={async () => {
          const targetKey = deleteEnvKey;
          setDeleteEnvKey(null);
          if (!targetKey) return;
          setBusyAction("delete_env");
          try {
            await env.backend.call("systools.deleteUserEnv", { key: targetKey });
            showMoteHaloToast(`已删除用户环境变量「${targetKey}」`);
            void load();
          } catch (err) {
            showMoteHaloToast(err instanceof Error ? err.message : "删除环境变量失败");
          } finally {
            setBusyAction((cur) => (cur === "delete_env" ? null : cur));
          }
        }}
      />
    </div>
  );
};
