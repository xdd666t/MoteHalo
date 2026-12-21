import type { LocalFileRef } from "@motehalo/core-foundation";
import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import type {
  BackendEventTopicMap,
  KnownBackendEventTopic,
  KnownRpcMethod,
  RpcMethodMap,
} from "./index";

export interface MyGoRuntimeBridge {
  call<T = unknown>(serviceMethod: string, ...args: unknown[]): Promise<T>;
  on?(eventName: string, handler: (payload: unknown) => void): () => void;
  window?: {
    startDragging?: () => void;
    minimize?: () => void;
    toggleMaximize?: () => void;
    close?: () => void;
  };
}

interface RPCResponseEnvelope<T> {
  readonly requestId?: string;
  readonly ok: boolean;
  readonly result?: T;
  readonly error?: {
    readonly code?: string;
    readonly message?: string;
  };
}

export class BackendRpcError extends Error {
  public readonly code: string;
  public constructor(code: string, message: string) {
    super(message);
    this.name = "BackendRpcError";
    this.code = code;
  }
}

declare global {
  interface Window {
    mygo?: MyGoRuntimeBridge;
  }
}

function resolveMyGoRuntime(): MyGoRuntimeBridge | null {
  if (typeof window === "undefined") return null;
  const candidate = window.mygo;
  if (candidate && typeof candidate.call === "function") {
    return candidate;
  }
  return null;
}

const PRIMARY_IPC_INVOKE = "MoteHalo.Invoke";
const LEGACY_IPC_INVOKE = "Mote.Invoke";
const PRIMARY_EVENT_NAME = "motehalo:event";
const LEGACY_EVENT_NAME = "mote:event";

function isMethodNotBoundError(err: unknown, serviceMethod: string): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? "");
  return msg.toLowerCase().includes(`method ${serviceMethod.toLowerCase()} is not bound`);
}

export class BackendClient {
  private readonly baseUrl: string;
  private httpBaseUrl = "";
  private sessionToken = "";
  private endpointHydratePromise: Promise<void> | null = null;
  private ipcServiceMethod = PRIMARY_IPC_INVOKE;
  private legacyHost = false;
  private legacyProbePromise: Promise<boolean> | null = null;
  private readonly legacyHostListeners = new Set<() => void>();
  private reqCounter = 0;
  private eventSource: EventSource | null = null;
  private mygoEventUnsubs: Array<() => void> = [];
  private closed = false;
  private readonly topicListeners = new Map<string, Set<(payload: unknown) => void>>();

  public constructor(opts?: { baseUrl?: string; sessionToken?: string }) {
    this.baseUrl = opts?.baseUrl ?? "";
    if (opts?.sessionToken) {
      this.setSessionToken(opts.sessionToken);
    }
  }

  public setHttpBaseUrl(url: string): void {
    const clean = url.trim().replace(/\/+$/, "");
    if (clean) this.httpBaseUrl = clean;
  }

  public getHttpBaseUrl(): string {
    if (this.httpBaseUrl) return this.httpBaseUrl;
    if (this.baseUrl) return this.baseUrl.replace(/\/+$/, "");
    return "";
  }

  public setSessionToken(token: string): void {
    const clean = token.trim();
    if (clean) this.sessionToken = clean;
  }

  public getSessionToken(): string {
    return this.sessionToken;
  }

  private async ensureHttpEndpointReady(): Promise<void> {
    if (!this.isUsingNativeIPC()) return;
    if (this.httpBaseUrl && this.sessionToken) return;
    if (!this.endpointHydratePromise) {
      this.endpointHydratePromise = this.call("host.windowStatus", {})
        .then((res) => {
          if (res?.httpBaseUrl) this.setHttpBaseUrl(res.httpBaseUrl);
          if (res?.sessionToken) this.setSessionToken(res.sessionToken);
        })
        .catch(() => {})
        .finally(() => {
          this.endpointHydratePromise = null;
        });
    }
    await this.endpointHydratePromise;
  }

  public isLegacyMoteHost(): boolean {
    return this.legacyHost;
  }

  public subscribeLegacyHost(listener: () => void): () => void {
    this.legacyHostListeners.add(listener);
    return () => {
      this.legacyHostListeners.delete(listener);
    };
  }

  private async probeLegacyMoteHost(mygo: MyGoRuntimeBridge): Promise<boolean> {
    if (this.legacyHost) return true;
    if (!this.legacyProbePromise) {
      this.legacyProbePromise = mygo
        .call(LEGACY_IPC_INVOKE, "host.windowStatus", {})
        .then(() => {
          this.ipcServiceMethod = LEGACY_IPC_INVOKE;
          this.legacyHost = true;
          this.ensureEventStream();
          for (const listener of this.legacyHostListeners) {
            try {
              listener();
            } catch {
              // 单个监听器异常不影响其余订阅者
            }
          }
          return true;
        })
        .catch(() => false)
        .finally(() => {
          this.legacyProbePromise = null;
        });
    }
    return this.legacyProbePromise;
  }

  private buildAuthHeaders(extra?: HeadersInit): Headers {
    const headers = new Headers(extra);
    const tokenHeader = this.legacyHost ? "X-Mote-Token" : "X-MoteHalo-Token";
    if (this.sessionToken && !headers.has(tokenHeader)) {
      headers.set(tokenHeader, this.sessionToken);
    }
    return headers;
  }

  public resolveStreamUrl(refOrToken: string | LocalFileRef): string {
    if (typeof refOrToken !== "string") {
      if (refOrToken.streamUrl.startsWith("http://") || refOrToken.streamUrl.startsWith("https://")) {
        return refOrToken.streamUrl;
      }
      return `${this.getHttpBaseUrl()}/api/local-file/${refOrToken.token}`;
    }
    if (refOrToken.startsWith("http://") || refOrToken.startsWith("https://")) return refOrToken;
    return `${this.getHttpBaseUrl()}/api/local-file/${refOrToken}`;
  }

  /**
   * 将前端拖入或剪贴板粘贴的 File 对象安全流式暂存至本地后端，返回带绝对路径与 Range 流 URL 的 LocalFileRef。
   */
  public async stageFile(file: File): Promise<LocalFileRef> {
    await this.ensureHttpEndpointReady();
    const endpoint = `${this.getHttpBaseUrl()}/api/stage-file?name=${encodeURIComponent(file.name || "pasted.bin")}`;
    const resp = await fetch(endpoint, {
      method: "POST",
      headers: this.buildAuthHeaders({
        "Content-Type": file.type || "application/octet-stream",
      }),
      body: file,
    });
    const parsed = (await resp.json().catch(() => null)) as { ok?: boolean; file?: LocalFileRef; error?: string } | null;
    if (!resp.ok || !parsed?.ok || !parsed.file) {
      throw new BackendRpcError(`HTTP_${resp.status}`, parsed?.error ?? t("desktopIpc:errors.stageFileFailed", { name: file.name }));
    }
    const f = parsed.file;
    return {
      ...f,
      name: f.name || file.name,
      streamUrl: this.resolveStreamUrl(f),
    };
  }

  public resolveApiUrl(apiPath: string): string {
    const clean = apiPath.startsWith("/") ? apiPath : `/${apiPath}`;
    return `${this.getHttpBaseUrl()}${clean}`;
  }

  public async fetchBinaryResponse(
    apiPath: string,
    init?: RequestInit,
  ): Promise<Response> {
    await this.ensureHttpEndpointReady();
    const headers = this.buildAuthHeaders(init?.headers);
    return fetch(this.resolveApiUrl(apiPath), {
      ...init,
      headers,
    });
  }

  public async stageFiles(files: FileList | readonly File[]): Promise<LocalFileRef[]> {
    const list = Array.from(files);
    const out: LocalFileRef[] = [];
    for (const file of list) {
      out.push(await this.stageFile(file));
    }
    return out;
  }

  public async registerLocalFiles(paths: readonly string[]): Promise<LocalFileRef[]> {
    const cleaned = paths.map((p) => p.trim()).filter(Boolean);
    if (cleaned.length === 0) return [];
    const res = await this.call("host.registerLocalFiles", { paths: cleaned });
    const raw = (res.files ?? []) as LocalFileRef[];
    return raw.map((f) => ({ ...f, streamUrl: this.resolveStreamUrl(f) }));
  }

  public isUsingNativeIPC(): boolean {
    return resolveMyGoRuntime() !== null;
  }

  public startWindowDrag(): void {
    resolveMyGoRuntime()?.window?.startDragging?.();
  }

  public call<M extends KnownRpcMethod>(
    method: M,
    params?: RpcMethodMap[M]["req"],
    opts?: { readonly keepalive?: boolean },
  ): Promise<RpcMethodMap[M]["resp"]>;
  public call<T = unknown>(
    method: string,
    params?: unknown,
    opts?: { readonly keepalive?: boolean },
  ): Promise<T>;
  public async call<T = unknown>(
    method: string,
    params?: unknown,
    opts?: { readonly keepalive?: boolean },
  ): Promise<T> {
    const mygo = resolveMyGoRuntime();
    if (mygo) {
      if (this.ipcServiceMethod === PRIMARY_IPC_INVOKE) {
        try {
          return await mygo.call<T>(PRIMARY_IPC_INVOKE, method, params ?? {});
        } catch (err) {
          if (isMethodNotBoundError(err, PRIMARY_IPC_INVOKE) && (await this.probeLegacyMoteHost(mygo))) {
            return mygo.call<T>(LEGACY_IPC_INVOKE, method, params ?? {});
          }
          throw err;
        }
      }
      return mygo.call<T>(this.ipcServiceMethod, method, params ?? {});
    }

    this.reqCounter += 1;
    const requestId = `req-${Date.now()}-${this.reqCounter}`;
    const response = await fetch(`${this.baseUrl}/api/rpc`, {
      method: "POST",
      headers: this.buildAuthHeaders({ "Content-Type": "application/json" }),
      keepalive: opts?.keepalive === true ? true : undefined,
      body: JSON.stringify({
        requestId,
        method,
        params: params ?? {},
      }),
    });

    const envelope = (await response.json().catch(() => null)) as RPCResponseEnvelope<T> | null;
    if (!response.ok || !envelope?.ok) {
      throw new BackendRpcError(
        envelope?.error?.code ?? `HTTP_${response.status}`,
        envelope?.error?.message ?? t("desktopIpc:errors.rpcCallFailed", { method }),
      );
    }
    return envelope.result as T;
  }

  public subscribe<K extends KnownBackendEventTopic>(
    topic: K,
    listener: (payload: BackendEventTopicMap[K]) => void,
  ): () => void {
    this.ensureEventStream();
    let bucket = this.topicListeners.get(topic);
    if (!bucket) {
      bucket = new Set();
      this.topicListeners.set(topic, bucket);
    }
    const wrapped = listener as (payload: unknown) => void;
    bucket.add(wrapped);
    return () => {
      bucket?.delete(wrapped);
    };
  }

  private ensureEventStream(): void {
    if (this.closed || this.mygoEventUnsubs.length > 0 || this.eventSource || typeof window === "undefined") {
      return;
    }
    const mygo = resolveMyGoRuntime();
    if (mygo?.on) {
      const handleRaw = (raw: unknown) => {
        if (!raw || typeof raw !== "object") return;
        const ev = raw as { topic?: string; payload?: unknown };
        if (typeof ev.topic === "string") {
          this.dispatchEvent(ev.topic, ev.payload);
        }
      };
      this.mygoEventUnsubs = [
        mygo.on(PRIMARY_EVENT_NAME, handleRaw),
        mygo.on(LEGACY_EVENT_NAME, handleRaw),
      ];
      return;
    }
    if (typeof EventSource === "function") {
      const es = new EventSource(`${this.baseUrl}/api/events`);
      es.onmessage = (msg) => {
        try {
          const parsed = JSON.parse(msg.data) as { topic?: string; payload?: unknown };
          if (typeof parsed.topic === "string") {
            this.dispatchEvent(parsed.topic, parsed.payload);
          }
        } catch {
          // 忽略非 JSON 心跳
        }
      };
      this.eventSource = es;
    }
  }

  private dispatchEvent(topic: string, payload: unknown): void {
    const bucket = this.topicListeners.get(topic);
    if (!bucket) return;
    for (const fn of bucket) {
      try {
        fn(payload);
      } catch {
        // 单个监听器异常不影响其余订阅者
      }
    }
  }

  public close(): void {
    this.closed = true;
    for (const unsub of this.mygoEventUnsubs) {
      unsub();
    }
    this.mygoEventUnsubs = [];
    this.eventSource?.close();
    this.eventSource = null;
    this.topicListeners.clear();
    this.legacyHostListeners.clear();
  }
}
