import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { FreebiesStoreContext, createFreebiesStore } from "../store/freebiesStore";
import { PolicyProxyStudio } from "../studios/PolicyProxyStudio";
import { VaultStudio } from "../studios/VaultStudio";
import type { FreebiesSnapshot } from "../types";

const SNAP: FreebiesSnapshot = {
  overview: {
    date: "2026-12-26",
    aiPlatforms: [],
    totalAllAccounts: 0,
    doneAllToday: 0,
    pendingAllToday: 0,
    activeOffersCount: 0,
    newOffersCount: 0,
    expiringOffersCount: 0,
    totalCnyValue: 0,
    vaultKeysCount: 2,
    vaultHealthyCount: 2,
    vaultExpiringCount: 0,
  },
  policy: { autoRefreshFeedHours: 6 },
  feeds: [],
  offers: [],
  vaultKeys: [
    {
      id: "k1", name: "Key One", provider: "Test", apiStyle: "openai",
      baseUrl: "https://a.example/v1", keyMask: "sk-11••••aaaa", hasKey: true,
      freeModels: [], expiringSoon: false, proxyId: "px1", status: "healthy",
      createdAt: 1, updatedAt: 1,
    },
    {
      id: "k2", name: "Key Two", provider: "Test", apiStyle: "openai",
      baseUrl: "https://b.example/v1", keyMask: "sk-22••••bbbb", hasKey: true,
      freeModels: [], expiringSoon: false, proxyId: "px1", status: "healthy",
      createdAt: 1, updatedAt: 1,
    },
  ],
  proxies: [
    {
      id: "px1", name: "日本节点", scheme: "http", host: "127.0.0.1", port: 7890,
      hasPassword: false, enabled: true, createdAt: 1, updatedAt: 1,
    },
  ],
  updatedAtMs: 1,
};

beforeEach(() => {
  const store = new Map<string, string>();
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    value: {
      get length() { return store.size; },
      clear: () => store.clear(),
      getItem: (k: string) => store.get(k) ?? null,
      key: (i: number) => Array.from(store.keys())[i] ?? null,
      removeItem: (k: string) => { store.delete(k); },
      setItem: (k: string, v: string) => { store.set(k, String(v)); },
    },
  });
});

afterEach(() => {
  cleanup();
});

function renderWithStore(callSpy: ReturnType<typeof vi.fn>, node: React.ReactNode) {
  const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
  const env: AppEnvironment = { backend, traceManager: new OperationTraceManager({ backend }) };
  const store = createFreebiesStore(env);
  store.setState({ snapshot: SNAP });
  return render(
    <AppEnvironmentProvider value={env}>
      <MoteHaloOverlayProvider>
        <FreebiesStoreContext.Provider store={store}>{node}</FreebiesStoreContext.Provider>
      </MoteHaloOverlayProvider>
    </AppEnvironmentProvider>,
  );
}

describe("Freebies Round 2 delete confirmations", () => {
  it("shows bound key count when deleting proxy, cancels safely, and blocks double-click confirm", async () => {
    let resolveDel: ((v: unknown) => void) | undefined;
    const callSpy = vi.fn((method: string) => {
      if (method === "freebies.deleteProxy") {
        return new Promise((resolve) => { resolveDel = resolve; });
      }
      if (method === "freebies.snapshot") return Promise.resolve(SNAP);
      return Promise.resolve({});
    });

    renderWithStore(callSpy, <PolicyProxyStudio />);
    const delBtn = await screen.findByRole("button", { name: "删除代理 日本节点" });
    fireEvent.click(delBtn);
    await waitFor(() => {
      expect(screen.getByText(/当前有 2 把 API Key 绑定此代理/)).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(callSpy.mock.calls.filter((c) => c[0] === "freebies.deleteProxy")).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "删除代理 日本节点" }));
    const confirmBtn = await screen.findByRole("button", { name: "删除代理" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(callSpy.mock.calls.filter((c) => c[0] === "freebies.deleteProxy")).toHaveLength(1);
    await act(async () => {
      resolveDel?.({});
    });
  });

  it("shows key name and masked secret before deleting API key", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "freebies.deleteVaultKey") return { ok: true };
      if (method === "freebies.snapshot") return SNAP;
      return {};
    });

    renderWithStore(callSpy, <VaultStudio initialOffer={null} onConsumeInitialOffer={vi.fn()} />);
    const moreBtns = screen.getAllByRole("button", { name: "更多操作" });
    // 第 1 个是工具栏更多操作，第 2 个是 Key One 卡片的更多操作
    fireEvent.pointerDown(moreBtns[1], { button: 0, pointerType: "mouse" });
    fireEvent.pointerUp(moreBtns[1], { button: 0, pointerType: "mouse" });
    const delItem1 = screen.getByRole("menuitem", { name: "删除条目" });
    fireEvent.click(delItem1);
    const dlg1 = await screen.findByRole("dialog");
    expect(dlg1.textContent).toContain("Key One");
    expect(dlg1.textContent).toContain("sk-11••••aaaa");
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(callSpy.mock.calls.filter((c) => c[0] === "freebies.deleteVaultKey")).toHaveLength(0);
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });

    const moreBtnsAfter = screen.getAllByRole("button", { name: "更多操作" });
    fireEvent.pointerDown(moreBtnsAfter[1], { button: 0, pointerType: "mouse" });
    fireEvent.pointerUp(moreBtnsAfter[1], { button: 0, pointerType: "mouse" });
    const delItem2 = await screen.findByRole("menuitem", { name: "删除条目" });
    fireEvent.click(delItem2);
    await screen.findByRole("dialog");
    fireEvent.click(await screen.findByRole("button", { name: "确认删除" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("freebies.deleteVaultKey", { id: "k1" });
    });
  });
});
