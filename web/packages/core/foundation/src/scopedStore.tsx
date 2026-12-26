import React, { createContext, useContext, useEffect, useRef } from "react";
import { useStore } from "zustand";
import { useShallow } from "zustand/react/shallow";
import { createStore, type StateCreator, type StoreApi } from "zustand/vanilla";

export { createStore, useStore, useShallow };
export type { StateCreator, StoreApi };

export interface DisposableStoreApi<T> extends StoreApi<T> {
  readonly activate?: () => (() => void) | void;
  readonly dispose?: () => void;
}

/**
 * 挂载与组件生命周期绑定的 Zustand Vanilla Store 实例：
 * - 单测与多窗口（主窗 / 悬浮卡 / 任务栏弹窗）天然隔离，绝不共享全局可变单例
 * - 若 store 提供 activate()，仅在 commit 后 useEffect 中激活并在 cleanup 释放，
 *   彻底避免 Suspense 重试/丢弃渲染或 StrictMode 双重渲染导致的订阅与 RPC 泄漏
 */
export function useScopedStore<TStore extends object>(
  factory: () => TStore,
): TStore {
  const ref = useRef<TStore | null>(null);
  if (ref.current === null) {
    ref.current = factory();
  }
  useEffect(() => {
    const store = ref.current as
      | ({ readonly activate?: () => (() => void) | void; readonly dispose?: () => void } & TStore)
      | null;
    if (typeof store?.activate === "function") {
      const deactivate = store.activate();
      return () => {
        if (typeof deactivate === "function") {
          deactivate();
        }
      };
    }
    return () => {
      store?.dispose?.();
    };
  }, []);
  return ref.current;
}

export interface ScopedStoreContextBundle<TState, TStore extends StoreApi<TState> = StoreApi<TState>> {
  readonly Provider: React.FC<{
    readonly store: TStore;
    readonly children: React.ReactNode;
  }>;
  readonly useStoreApi: () => TStore;
  readonly useOptionalStoreApi: () => TStore | null;
  readonly useSelector: <U>(selector: (state: TState) => U) => U;
  readonly useShallowSelector: <U>(selector: (state: TState) => U) => U;
}

/**
 * 为自治功能模块生成类型安全的 Store Context 与细粒度订阅 Hook：
 * Context 仅持有永不变更的 StoreApi 引用，绝不因状态变更触发整棵子树重渲染。
 */
export function createScopedStoreContext<
  TState,
  TStore extends StoreApi<TState> = StoreApi<TState>,
>(displayName: string): ScopedStoreContextBundle<TState, TStore> {
  const StoreContext = createContext<TStore | null>(null);
  StoreContext.displayName = displayName;

  const Provider: React.FC<{
    readonly store: TStore;
    readonly children: React.ReactNode;
  }> = ({ store, children }) => (
    <StoreContext.Provider value={store}>{children}</StoreContext.Provider>
  );

  function useOptionalStoreApi(): TStore | null {
    return useContext(StoreContext);
  }

  function useStoreApi(): TStore {
    const store = useContext(StoreContext);
    if (!store) {
      throw new Error(`${displayName} must be used inside its Provider`);
    }
    return store;
  }

  function useSelector<U>(selector: (state: TState) => U): U {
    return useStore(useStoreApi(), selector);
  }

  function useShallowSelector<U>(selector: (state: TState) => U): U {
    return useStore(useStoreApi(), useShallow(selector));
  }

  return {
    Provider,
    useStoreApi,
    useOptionalStoreApi,
    useSelector,
    useShallowSelector,
  };
}
