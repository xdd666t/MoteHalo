import {
  DefaultOperationTraceValues,
  OperationTraceKeys,
  type CoreOperationTraceKey,
  type CoreOperationTraceKeyMap,
} from "./OperationTraceKeys";

export interface OperationTraceKeyMap extends CoreOperationTraceKeyMap {}
export type OperationTraceKey = keyof OperationTraceKeyMap;

export {
  DefaultOperationTraceValues,
  OperationTraceKeys,
  type CoreOperationTraceKey,
  type CoreOperationTraceKeyMap,
};

export interface TraceBackendTransport {
  call<T = unknown>(method: string, params?: unknown, opts?: { readonly keepalive?: boolean }): Promise<T>;
}

export type TraceMigrationFn = (
  raw: Readonly<Record<string, string>>,
  values: Record<string, string>,
) => void;

export interface TraceNamespaceRegistration {
  readonly prefix: string;
  readonly defaults: Readonly<Record<string, string>>;
  readonly migrate?: TraceMigrationFn;
}

const LOCAL_STORAGE_KEY = "motehalo.operation_trace.v1";
const LEGACY_LOCAL_STORAGE_KEY = "mote.operation_trace.v1";
const VALID_TRACE_KEY_RE = /^[a-z0-9_]+\.[a-z0-9_-]+$/;

const registeredDefaults: Record<string, string> = { ...DefaultOperationTraceValues };
const registeredMigrations = new Map<string, TraceMigrationFn>();
const activeManagers = new Set<OperationTraceManager>();

/**
 * 供各自治功能模块注册专属 OperationTrace 命名空间默认值（与可选历史旧键迁移器）。
 * 支持懒加载模块在主壳启动之后按需注册，已存活的 OperationTraceManager 会立即补齐默认值并执行迁移。
 */
export function registerTraceNamespace(reg: TraceNamespaceRegistration): void {
  const prefix = reg.prefix.trim();
  if (!prefix) return;
  for (const [k, v] of Object.entries(reg.defaults)) {
    registeredDefaults[k] = v;
  }
  if (reg.migrate) {
    registeredMigrations.set(prefix, reg.migrate);
  }
  for (const mgr of activeManagers) {
    mgr.applyNamespaceRegistration(prefix, reg.defaults, reg.migrate);
  }
}

/**
 * 为已声明命名空间附加幂等历史旧键迁移器（与自动生成的 traceKeys.ts 解耦）。
 */
export function registerTraceMigration(prefix: string, migrate: TraceMigrationFn): void {
  const clean = prefix.trim();
  if (!clean) return;
  registeredMigrations.set(clean, migrate);
  for (const mgr of activeManagers) {
    mgr.applyNamespaceMigration(migrate);
  }
}

export function getTraceDefaultValue(key: string): string {
  return registeredDefaults[key] ?? "";
}

/**
 * 现场记忆管理器：即时落盘本地缓存 + 异步防抖同步至 Go SQLite，保障零闪烁首屏恢复。
 */
export class OperationTraceManager {
  private readonly backend: TraceBackendTransport;
  private readonly values: Record<string, string> = { ...registeredDefaults };
  private readonly rawLocalCache: Record<string, string> = {};
  private readonly listeners = new Set<() => void>();
  private readonly keyListeners = new Map<string, Set<() => void>>();
  private readonly prefixListeners = new Map<string, Set<() => void>>();
  private pending: Record<string, string> = {};
  private flushTimer: ReturnType<typeof setTimeout> | null = null;
  private detachLifecycle: (() => void) | null = null;

  public constructor(opts: { backend: TraceBackendTransport }) {
    this.backend = opts.backend;
    this.hydrateFromLocalCache();
    this.attachLifecycleFlush();
    activeManagers.add(this);
  }

  private attachLifecycleFlush(): void {
    if (typeof window === "undefined") return;
    const onHide = () => {
      this.flush({ keepalive: true });
    };
    const onVisChange = () => {
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        this.flush({ keepalive: true });
      }
    };
    window.addEventListener("pagehide", onHide);
    window.addEventListener("beforeunload", onHide);
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", onVisChange);
    }
    this.detachLifecycle = () => {
      window.removeEventListener("pagehide", onHide);
      window.removeEventListener("beforeunload", onHide);
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisChange);
      }
    };
  }

  private hydrateFromLocalCache(): void {
    try {
      let raw = window.localStorage?.getItem(LOCAL_STORAGE_KEY);
      if (!raw) {
        const legacy = window.localStorage?.getItem(LEGACY_LOCAL_STORAGE_KEY);
        if (legacy) {
          raw = legacy;
          window.localStorage?.setItem(LOCAL_STORAGE_KEY, legacy);
        }
      }
      if (!raw) return;
      const parsed = JSON.parse(raw) as Record<string, unknown>;
      for (const [key, val] of Object.entries(parsed)) {
        if (typeof val !== "string" || !VALID_TRACE_KEY_RE.test(key)) continue;
        this.rawLocalCache[key] = val;
        this.values[key] = val;
      }
      for (const migrate of registeredMigrations.values()) {
        migrate(this.rawLocalCache, this.values);
      }
    } catch {
      // 忽略损坏缓存，由后端快照兜底
    }
  }

  /** @internal */
  public applyNamespaceRegistration(
    _prefix: string,
    defaults: Readonly<Record<string, string>>,
    migrate?: TraceMigrationFn,
  ): void {
    let changed = false;
    for (const [k, defVal] of Object.entries(defaults)) {
      if (!(k in this.values)) {
        this.values[k] = this.rawLocalCache[k] ?? defVal;
        changed = true;
      }
    }
    if (migrate && Object.keys(this.rawLocalCache).length > 0) {
      const before = JSON.stringify(this.values);
      migrate(this.rawLocalCache, this.values);
      if (JSON.stringify(this.values) !== before) {
        changed = true;
      }
    }
    if (changed) {
      this.emit();
    }
  }

  /** @internal */
  public applyNamespaceMigration(migrate: TraceMigrationFn): void {
    if (Object.keys(this.rawLocalCache).length === 0) return;
    const before = JSON.stringify(this.values);
    migrate(this.rawLocalCache, this.values);
    if (JSON.stringify(this.values) !== before) {
      this.emit();
    }
  }

  private saveLocalCache(): void {
    try {
      window.localStorage?.setItem(LOCAL_STORAGE_KEY, JSON.stringify(this.values));
    } catch {
      // 忽略无存储环境
    }
  }

  public subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** 按单一 Key 细粒度订阅，避免无关输入框按键触发全应用所有 useTraceState 重渲染。 */
  public subscribeKey(key: OperationTraceKey, listener: () => void): () => void {
    let set = this.keyListeners.get(key);
    if (!set) {
      set = new Set();
      this.keyListeners.set(key, set);
    }
    set.add(listener);
    return () => {
      set?.delete(listener);
      if (set && set.size === 0) {
        this.keyListeners.delete(key);
      }
    };
  }

  /** 按命名空间前缀订阅（如 "ai."），避免非本域按键触发无关域全量水合。 */
  public subscribePrefix(prefix: string, listener: () => void): () => void {
    let set = this.prefixListeners.get(prefix);
    if (!set) {
      set = new Set();
      this.prefixListeners.set(prefix, set);
    }
    set.add(listener);
    return () => {
      set?.delete(listener);
      if (set && set.size === 0) {
        this.prefixListeners.delete(prefix);
      }
    };
  }

  private emit(changedKeys?: readonly string[]): void {
    for (const listener of this.listeners) {
      listener();
    }
    if (!changedKeys || changedKeys.length === 0) {
      for (const set of this.keyListeners.values()) {
        for (const listener of set) {
          listener();
        }
      }
      for (const set of this.prefixListeners.values()) {
        for (const listener of set) {
          listener();
        }
      }
      return;
    }
    const notified = new Set<() => void>();
    for (const k of changedKeys) {
      const kSet = this.keyListeners.get(k);
      if (kSet) {
        for (const listener of kSet) {
          if (!notified.has(listener)) {
            notified.add(listener);
            listener();
          }
        }
      }
      for (const [prefix, pSet] of this.prefixListeners) {
        if (!k.startsWith(prefix)) continue;
        for (const listener of pSet) {
          if (!notified.has(listener)) {
            notified.add(listener);
            listener();
          }
        }
      }
    }
  }

  public get(key: OperationTraceKey): string {
    return this.values[key] ?? getTraceDefaultValue(key);
  }

  public set(key: OperationTraceKey, value: string): void {
    if (this.values[key] === value) return;
    this.values[key] = value;
    this.rawLocalCache[key] = value;
    this.pending[key] = value;
    this.saveLocalCache();
    this.emit([key]);
    this.scheduleFlush();
  }

  public setBatch(updates: Partial<Record<OperationTraceKey, string>>): void {
    const changedKeys: string[] = [];
    for (const [k, v] of Object.entries(updates)) {
      if (typeof v !== "string") continue;
      if (this.values[k] === v) continue;
      this.values[k] = v;
      this.rawLocalCache[k] = v;
      this.pending[k] = v;
      changedKeys.push(k);
    }
    if (changedKeys.length === 0) return;
    this.saveLocalCache();
    this.emit(changedKeys);
    this.scheduleFlush();
  }

  public applyRemoteUpdates(
    updates: Readonly<Record<string, string>>,
    opts?: { readonly replace?: boolean },
  ): boolean {
    if (!updates || typeof updates !== "object") return false;
    let changed = false;
    if (opts?.replace) {
      const nextValues: Record<string, string> = { ...registeredDefaults };
      const nextRaw: Record<string, string> = {};
      for (const [key, val] of Object.entries(updates)) {
        if (typeof val !== "string" || !VALID_TRACE_KEY_RE.test(key)) continue;
        nextRaw[key] = val;
        nextValues[key] = val;
      }
      this.pending = {};
      if (JSON.stringify(this.values) !== JSON.stringify(nextValues)) {
        changed = true;
      }
      for (const k of Object.keys(this.values)) {
        delete this.values[k];
      }
      Object.assign(this.values, nextValues);
      for (const k of Object.keys(this.rawLocalCache)) {
        delete this.rawLocalCache[k];
      }
      Object.assign(this.rawLocalCache, nextRaw);
      if (changed) {
        this.saveLocalCache();
        this.emit();
      } else {
        this.saveLocalCache();
      }
      return changed;
    }
    const changedKeys: string[] = [];
    for (const [key, val] of Object.entries(updates)) {
      if (typeof val !== "string" || !VALID_TRACE_KEY_RE.test(key)) continue;
      this.rawLocalCache[key] = val;
      delete this.pending[key];
      if (this.values[key] !== val) {
        this.values[key] = val;
        changedKeys.push(key);
      }
    }
    if (changedKeys.length > 0) {
      this.saveLocalCache();
      this.emit(changedKeys);
    }
    return changedKeys.length > 0;
  }

  public async hydrateFromBackend(): Promise<void> {
    try {
      const remote = await this.backend.call<Record<string, string>>("trace.snapshot", {});
      if (!remote || typeof remote !== "object") return;
      let changed = false;
      for (const [key, val] of Object.entries(remote)) {
        if (typeof val !== "string" || !VALID_TRACE_KEY_RE.test(key)) continue;
        this.rawLocalCache[key] = val;
        if (!(key in this.pending) && this.values[key] !== val) {
          this.values[key] = val;
          changed = true;
        }
      }
      for (const key of Object.keys(this.values)) {
        if (key in this.pending || key in remote) continue;
        if (key in registeredDefaults) {
          const defVal = registeredDefaults[key] ?? "";
          if (this.values[key] !== defVal) {
            this.values[key] = defVal;
            changed = true;
          }
        } else {
          delete this.values[key];
          delete this.rawLocalCache[key];
          changed = true;
        }
      }
      if (changed) {
        this.saveLocalCache();
        this.emit();
      }
    } catch {
      // 静默降级使用本地缓存
    }
  }

  public flush(opts?: { readonly keepalive?: boolean }): void {
    if (this.flushTimer !== null) {
      clearTimeout(this.flushTimer);
      this.flushTimer = null;
    }
    const batch = { ...this.pending };
    this.pending = {};
    if (Object.keys(batch).length === 0) return;
    const req = opts?.keepalive
      ? this.backend.call("trace.writeBatch", { updates: batch }, { keepalive: true })
      : this.backend.call("trace.writeBatch", { updates: batch });
    void req.catch(() => {
      // 若窗口销毁或离线导致失败，合并回 pending 并在本地缓存中保留最新值
      this.pending = { ...batch, ...this.pending };
    });
  }

  public dispose(): void {
    this.flush();
    activeManagers.delete(this);
    this.detachLifecycle?.();
    this.detachLifecycle = null;
  }

  private scheduleFlush(): void {
    if (this.flushTimer !== null) {
      clearTimeout(this.flushTimer);
    }
    this.flushTimer = setTimeout(() => {
      this.flushTimer = null;
      this.flush();
    }, 80);
  }
}
