import { afterEach, describe, expect, it, vi } from "vitest";
import { BackendClient } from "../BackendClient";

describe("BackendClient desktop binary HTTP endpoint hydration and auth", () => {
  const originalFetch = globalThis.fetch;

  afterEach(() => {
    globalThis.fetch = originalFetch;
    delete (window as unknown as { mygo?: unknown }).mygo;
    vi.restoreAllMocks();
  });

  it("lazily hydrates httpBaseUrl and X-MoteHalo-Token once under concurrent native binary fetches", async () => {
    const mygoCall = vi.fn(async (_serviceMethod: string, rpcMethod: string) => {
      if (rpcMethod === "host.windowStatus") {
        return {
          attached: true,
          nativeReady: true,
          appVersion: "0.1.11",
          platformKey: "windows/amd64",
          httpBaseUrl: "http://127.0.0.1:18180",
          sessionToken: "sess-token-xyz",
        };
      }
      return {};
    });
    (window as unknown as { mygo: { call: typeof mygoCall } }).mygo = { call: mygoCall };

    const fetchSpy = vi.fn(async () => new Response(new Uint8Array([1, 2, 3]), { status: 200 }));
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const client = new BackendClient();
    await Promise.all([
      client.fetchBinaryResponse("/api/vision/online-binary?token=tok_1"),
      client.fetchBinaryResponse("/api/vision/online-binary?token=tok_2"),
    ]);

    expect(mygoCall).toHaveBeenCalledTimes(1);
    expect(mygoCall).toHaveBeenCalledWith("MoteHalo.Invoke", "host.windowStatus", {});
    expect(fetchSpy).toHaveBeenCalledTimes(2);

    const [firstUrl, firstInit] = fetchSpy.mock.calls[0] as unknown as [string, RequestInit];
    expect(firstUrl).toBe("http://127.0.0.1:18180/api/vision/online-binary?token=tok_1");
    expect(new Headers(firstInit.headers).get("X-MoteHalo-Token")).toBe("sess-token-xyz");
  });

  it("attaches X-MoteHalo-Token when staging files in native desktop mode", async () => {
    const mygoCall = vi.fn(async () => ({
      attached: true,
      nativeReady: true,
      appVersion: "0.1.11",
      platformKey: "windows/amd64",
      httpBaseUrl: "http://127.0.0.1:18180",
      sessionToken: "sess-stage-999",
    }));
    (window as unknown as { mygo: { call: typeof mygoCall } }).mygo = { call: mygoCall };

    const fetchSpy = vi.fn(async () =>
      new Response(
        JSON.stringify({
          ok: true,
          file: {
            token: "f1",
            path: "C:\\temp\\a.png",
            name: "记录%20+ 最终.png",
            ext: "png",
            sizeBytes: 3,
            mimeType: "image/png",
            streamUrl: "http://127.0.0.1:18180/api/local-file/f1",
            addedAt: 1,
          },
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const client = new BackendClient();
    const name = "记录%20+ 最终.png";
    const ref = await client.stageFile(new File([new Uint8Array([1, 2, 3])], name, { type: "image/png" }));
    expect(ref.name).toBe(name);

    expect(ref.path).toBe("C:\\temp\\a.png");
    const [url, init] = fetchSpy.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(`http://127.0.0.1:18180/api/stage-file?name=${encodeURIComponent(name)}`);
    expect(new Headers(init.headers).get("X-MoteHalo-Token")).toBe("sess-stage-999");
  });

  it("falls back to legacy Mote.Invoke, mote:event, and X-Mote-Token when running under legacy Mote host", async () => {
    const eventHandlers = new Map<string, (payload: unknown) => void>();
    const mygoCall = vi.fn(async (serviceMethod: string, rpcMethod: string) => {
      if (serviceMethod === "MoteHalo.Invoke") {
        throw new Error("method MoteHalo.Invoke is not bound");
      }
      if (rpcMethod === "host.windowStatus") {
        return {
          appVersion: "0.2.53",
          httpBaseUrl: "http://127.0.0.1:18180",
          sessionToken: "legacy-tok",
        };
      }
      if (rpcMethod === "ai.getPlatformSnapshot") {
        return { platform: "codex" };
      }
      return {};
    });
    const mygoOn = vi.fn((eventName: string, handler: (payload: unknown) => void) => {
      eventHandlers.set(eventName, handler);
      return () => {
        eventHandlers.delete(eventName);
      };
    });
    (window as unknown as { mygo: { call: typeof mygoCall; on: typeof mygoOn } }).mygo = {
      call: mygoCall,
      on: mygoOn,
    };
    const fetchSpy = vi.fn(async () => new Response(new Uint8Array([1]), { status: 200 }));
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const client = new BackendClient();
    const legacySpy = vi.fn();
    client.subscribeLegacyHost(legacySpy);
    const topicSpy = vi.fn();
    client.subscribe("trace.updated", topicSpy);

    const [status, snap] = await Promise.all([
      client.call("host.windowStatus", {}),
      client.call<{ platform: string }>("ai.getPlatformSnapshot", { platform: "codex" }),
    ]);

    expect(status.appVersion).toBe("0.2.53");
    expect(snap.platform).toBe("codex");
    expect(client.isLegacyMoteHost()).toBe(true);
    expect(legacySpy).toHaveBeenCalledTimes(1);

    eventHandlers.get("mote:event")?.({ topic: "trace.updated", payload: { updates: { a: "1" } } });
    expect(topicSpy).toHaveBeenCalledWith({ updates: { a: "1" } });

    await client.fetchBinaryResponse("/api/vision/online-binary?token=tok_legacy");
    const [, reqInit] = fetchSpy.mock.calls[0] as unknown as [string, RequestInit];
    const reqHeaders = new Headers(reqInit.headers);
    expect(reqHeaders.get("X-Mote-Token")).toBe("legacy-tok");
    expect(reqHeaders.get("X-MoteHalo-Token")).toBeNull();
  });

  it("does not fall back to legacy host for unrelated RPC errors", async () => {
    const mygoCall = vi.fn(async () => {
      throw new Error("internal database error");
    });
    (window as unknown as { mygo: { call: typeof mygoCall } }).mygo = { call: mygoCall };

    const client = new BackendClient();
    await expect(client.call("host.windowStatus", {})).rejects.toThrow("internal database error");
    expect(client.isLegacyMoteHost()).toBe(false);
    expect(mygoCall).toHaveBeenCalledTimes(1);
  });
});
