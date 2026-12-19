const CHUNK_RELOAD_MARKER_PREFIX = "__motehalo_chunk_reload_at__:";
const DEFAULT_CHUNK_RELOAD_COOLDOWN_MS = 15_000;

const DYNAMIC_IMPORT_ERROR_PATTERNS = [
  "failed to fetch dynamically imported module",
  "importing a module script failed",
  "error loading dynamically imported module",
  "unable to preload css",
  "loading chunk",
  "loading css chunk",
  "chunkloaderror",
];

/**
 * 判断异常是否属于 Vite/ESM 动态导入或样式 chunk 拉取失败。
 * React.lazy 对单次失败的 Promise 会永久缓存拒绝态，不能靠局部重置 state 恢复，必须触发页面级重载。
 */
export function isDynamicImportError(error: unknown): boolean {
  if (!error) return false;
  const parts: string[] = [];
  if (typeof error === "string") {
    parts.push(error);
  } else if (typeof error === "object") {
    const record = error as { name?: unknown; message?: unknown };
    if (typeof record.name === "string") parts.push(record.name);
    if (typeof record.message === "string") parts.push(record.message);
  }
  const combined = parts.join(" ").toLowerCase();
  if (!combined) return false;
  return DYNAMIC_IMPORT_ERROR_PATTERNS.some((pattern) => combined.includes(pattern));
}

export interface ChunkLoadRecoveryOptions {
  readonly now?: () => number;
  readonly reload?: () => void;
  readonly cooldownMs?: number;
}

function readLastChunkReloadAt(): number {
  if (typeof window === "undefined") return 0;
  try {
    const raw = window.name ?? "";
    const idx = raw.indexOf(CHUNK_RELOAD_MARKER_PREFIX);
    if (idx < 0) return 0;
    const tail = raw.slice(idx + CHUNK_RELOAD_MARKER_PREFIX.length);
    const end = tail.indexOf(";");
    const tsRaw = end >= 0 ? tail.slice(0, end) : tail;
    const ts = Number(tsRaw);
    return Number.isFinite(ts) && ts > 0 ? ts : 0;
  } catch {
    return 0;
  }
}

function writeLastChunkReloadAt(ts: number): void {
  if (typeof window === "undefined") return;
  try {
    const raw = window.name ?? "";
    const marker = `${CHUNK_RELOAD_MARKER_PREFIX}${ts}`;
    const idx = raw.indexOf(CHUNK_RELOAD_MARKER_PREFIX);
    if (idx < 0) {
      window.name = raw ? `${raw};${marker}` : marker;
      return;
    }
    const before = raw.slice(0, idx);
    const tail = raw.slice(idx + CHUNK_RELOAD_MARKER_PREFIX.length);
    const end = tail.indexOf(";");
    const after = end >= 0 ? tail.slice(end) : "";
    window.name = `${before}${marker}${after}`;
  } catch {
    // 忽略受限宿主环境下的 window.name 写异常
  }
}

/**
 * 在冷却窗口内仅触发一次整窗重载，利用 window.name 跨同源重载保留冷却时间戳，
 * 既避免依赖受禁用的浏览器 Storage，又彻底杜绝静态资源持续缺失时的无限刷新死循环。
 */
export function reloadWindowForChunkRecovery(options?: ChunkLoadRecoveryOptions): boolean {
  if (typeof window === "undefined") return false;
  const now = options?.now ? options.now() : Date.now();
  const cooldownMs = options?.cooldownMs ?? DEFAULT_CHUNK_RELOAD_COOLDOWN_MS;
  const lastAt = readLastChunkReloadAt();
  if (lastAt > 0 && now - lastAt < cooldownMs) {
    return false;
  }
  writeLastChunkReloadAt(now);
  if (options?.reload) {
    options.reload();
  } else {
    window.location.reload();
  }
  return true;
}

/**
 * 监听 Vite 派发的 vite:preloadError 事件，在动态 chunk 偶发失效时自动执行单次有冷却保护的重载自愈。
 */
export function installChunkLoadRecovery(options?: ChunkLoadRecoveryOptions): () => void {
  if (typeof window === "undefined") return () => {};
  const onPreloadError = (event: Event) => {
    if (reloadWindowForChunkRecovery(options)) {
      event.preventDefault();
    }
  };
  window.addEventListener("vite:preloadError", onPreloadError);
  return () => {
    window.removeEventListener("vite:preloadError", onPreloadError);
  };
}
