import { useCallback, useEffect } from "react";
import {
  keepPreviousData,
  QueryClient,
  QueryClientProvider,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type QueryKey,
  type UseMutationOptions,
  type UseMutationResult,
  type UseQueryOptions,
  type UseQueryResult,
} from "@tanstack/react-query";
import { useAppEnvironment } from "./AppEnvironmentProvider";
import type { KnownBackendEventTopic, KnownRpcMethod, RpcMethodMap } from "./index";
import { MoteHaloQueryKeys } from "./queryClient";

export {
  keepPreviousData,
  QueryClient,
  QueryClientProvider,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
};
export type { QueryKey, UseMutationOptions, UseMutationResult, UseQueryOptions, UseQueryResult };

export type RpcQueryOptions<TResp, TData = TResp> = Omit<
  UseQueryOptions<TResp, Error, TData, QueryKey>,
  "queryKey" | "queryFn"
> & {
  readonly queryKey?: QueryKey;
};

export type RpcMutationOptions<M extends KnownRpcMethod> = Omit<
  UseMutationOptions<RpcMethodMap[M]["resp"], Error, RpcMethodMap[M]["req"]>,
  "mutationFn"
> & {
  readonly invalidateMethods?: readonly KnownRpcMethod[];
};

/**
 * 面向「按需拉取 / 可轮询 / 远端网络读查询」的强类型 RPC Query Hook。
 * 高频后端推送快照（ai.platform.updated 等）继续保留在 Zustand Vanilla Store 中。
 */
export function useRpcQuery<
  M extends KnownRpcMethod,
  TData = RpcMethodMap[M]["resp"],
>(
  method: M,
  params?: RpcMethodMap[M]["req"],
  options?: RpcQueryOptions<RpcMethodMap[M]["resp"], TData>,
): UseQueryResult<TData, Error> {
  const env = useAppEnvironment();
  const { queryKey, ...rest } = options ?? {};
  return useQuery<RpcMethodMap[M]["resp"], Error, TData, QueryKey>({
    queryKey: queryKey ?? MoteHaloQueryKeys.rpc(method, params),
    queryFn: () => env.backend.call(method, params),
    ...rest,
  });
}

/**
 * 强类型 RPC Mutation Hook：写操作成功后可自动失效关联的 RPC Query 缓存。
 */
export function useRpcMutation<M extends KnownRpcMethod>(
  method: M,
  options?: RpcMutationOptions<M>,
): UseMutationResult<RpcMethodMap[M]["resp"], Error, RpcMethodMap[M]["req"]> {
  const env = useAppEnvironment();
  const queryClient = useQueryClient();
  const { invalidateMethods, onSuccess, ...rest } = options ?? {};
  return useMutation<RpcMethodMap[M]["resp"], Error, RpcMethodMap[M]["req"]>({
    mutationFn: (params) => env.backend.call(method, params),
    onSuccess: async (data, variables, onMutateResult, context) => {
      if (invalidateMethods && invalidateMethods.length > 0) {
        await Promise.all(
          invalidateMethods.map((m) =>
            queryClient.invalidateQueries({ queryKey: MoteHaloQueryKeys.rpc(m) }),
          ),
        );
      }
      await onSuccess?.(data, variables, onMutateResult, context);
    },
    ...rest,
  });
}

/**
 * 返回按 RPC 方法前缀精准失效 TanStack Query 缓存的工具函数。
 */
export function useRpcInvalidator() {
  const queryClient = useQueryClient();
  const invalidateMethod = useCallback(
    (method: KnownRpcMethod) => queryClient.invalidateQueries({ queryKey: MoteHaloQueryKeys.rpc(method) }),
    [queryClient],
  );
  const invalidateMethods = useCallback(
    (methods: readonly KnownRpcMethod[]) =>
      Promise.all(methods.map((m) => queryClient.invalidateQueries({ queryKey: MoteHaloQueryKeys.rpc(m) }))),
    [queryClient],
  );
  return { invalidateMethod, invalidateMethods };
}

/**
 * 监听后端事件主题并自动失效关联的 RPC Query 缓存，实现事件驱动数据一致性。
 */
export function useBackendEventInvalidation(
  topic: KnownBackendEventTopic,
  methods: readonly KnownRpcMethod[],
  enabled = true,
): void {
  const env = useAppEnvironment();
  const queryClient = useQueryClient();
  const methodKey = methods.join("|");
  useEffect(() => {
    if (!enabled || !methodKey || typeof env.backend?.subscribe !== "function") return;
    const list = methodKey.split("|");
    return env.backend.subscribe(topic, () => {
      for (const m of list) {
        void queryClient.invalidateQueries({ queryKey: MoteHaloQueryKeys.rpc(m) });
      }
    });
  }, [enabled, env.backend, methodKey, queryClient, topic]);
}
