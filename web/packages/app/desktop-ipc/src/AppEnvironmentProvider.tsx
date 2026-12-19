import React, { createContext, useContext, useMemo } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import type { BackendClient } from "./BackendClient";
import { createMoteHaloQueryClient } from "./queryClient";

export interface AppEnvironment {
  readonly backend: BackendClient;
  readonly traceManager: OperationTraceManager;
  readonly queryClient?: QueryClient;
}

const AppEnvironmentContext = createContext<AppEnvironment | null>(null);

export const AppEnvironmentProvider: React.FC<{
  readonly value: AppEnvironment;
  readonly children: React.ReactNode;
}> = ({ value, children }) => {
  const effectiveQueryClient = useMemo(
    () => value.queryClient ?? createMoteHaloQueryClient(),
    [value.queryClient],
  );
  const mergedEnv = useMemo<AppEnvironment>(
    () =>
      value.queryClient === effectiveQueryClient
        ? value
        : { ...value, queryClient: effectiveQueryClient },
    [value, effectiveQueryClient],
  );

  return (
    <QueryClientProvider client={effectiveQueryClient}>
      <AppEnvironmentContext.Provider value={mergedEnv}>{children}</AppEnvironmentContext.Provider>
    </QueryClientProvider>
  );
};

export function useAppEnvironment(): AppEnvironment {
  const env = useContext(AppEnvironmentContext);
  if (!env) {
    throw new Error("useAppEnvironment must be used inside AppEnvironmentProvider");
  }
  return env;
}
