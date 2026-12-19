import { QueryClient } from "@tanstack/react-query";

export function createMoteHaloQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 15_000,
        gcTime: 5 * 60_000,
        retry: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
      },
      mutations: {
        retry: false,
      },
    },
  });
}

export const MoteHaloQueryKeys = {
  rpcRoot: ["motehalo", "rpc"] as const,
  rpc: (method: string, params?: unknown) =>
    params === undefined
      ? (["motehalo", "rpc", method] as const)
      : (["motehalo", "rpc", method, params] as const),
} as const;
