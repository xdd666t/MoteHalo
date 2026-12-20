import "../locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { useCallback, useEffect, useRef, useState } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import type { CodexModelCatalog, CodexModelOption } from "../types";

export const DEFAULT_CODEX_MODEL = "gpt-6.3-astra";

const FALLBACK_CODEX_MODELS: readonly CodexModelOption[] = [
  {
    id: "gpt-6.3-astra",
    get displayName() {
      return t("codex:cli.recommendedModel");
    },
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"],
    isDefault: true,
  },
  {
    id: "gpt-6.2-astra",
    displayName: "GPT-6.2 Astra",
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"],
  },
  {
    id: "gpt-6.2-sol",
    displayName: "GPT-6.2 Sol",
    defaultEffort: "low",
    supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"],
  },
  {
    id: "gpt-6.1-terra",
    displayName: "GPT-6.1 Terra",
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"],
  },
  {
    id: "gpt-6.1-sol",
    displayName: "GPT-6.1 Sol",
    defaultEffort: "low",
    supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"],
  },
  {
    id: "gpt-6-astra",
    displayName: "GPT-6 Astra",
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh"],
  },
  {
    id: "gpt-6-sol",
    displayName: "GPT-6 Sol",
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh"],
  },
  {
    id: "gpt-6-luna",
    displayName: "GPT-6 Luna",
    defaultEffort: "medium",
    supportedEfforts: ["low", "medium", "high", "xhigh"],
  },
];

const FALLBACK_CATALOG: CodexModelCatalog = {
  models: FALLBACK_CODEX_MODELS,
  defaultModel: DEFAULT_CODEX_MODEL,
  source: "fallback",
};

export interface CodexModelCatalogState {
  readonly models: readonly CodexModelOption[];
  readonly defaultModel: string;
  readonly source: string;
  readonly loading: boolean;
  readonly refresh: () => Promise<void>;
}

export function useCodexModelCatalog(enabled: boolean, preferredAccountId?: string): CodexModelCatalogState {
  const env = useAppEnvironment();
  const [catalog, setCatalog] = useState<CodexModelCatalog>(FALLBACK_CATALOG);
  const [loading, setLoading] = useState(false);
  const loadedRef = useRef(false);

  const fetchCatalog = useCallback(
    async (forceRefresh: boolean) => {
      setLoading(true);
      try {
        const res = await env.backend.call("codex.listModels", {
          accountId: preferredAccountId || undefined,
          forceRefresh,
        });
        if (res && Array.isArray(res.models) && res.models.length > 0) {
          setCatalog(res);
          loadedRef.current = true;
        }
      } catch {
        // 保持既有缓存或内置新一代默认模型兜底
      } finally {
        setLoading(false);
      }
    },
    [env.backend, preferredAccountId],
  );

  useEffect(() => {
    if (!enabled || loadedRef.current) return;
    void fetchCatalog(false);
  }, [enabled, fetchCatalog]);

  const refresh = useCallback(() => fetchCatalog(true), [fetchCatalog]);

  return {
    models: catalog.models.length > 0 ? catalog.models : FALLBACK_CODEX_MODELS,
    defaultModel: catalog.defaultModel || DEFAULT_CODEX_MODEL,
    source: catalog.source,
    loading,
    refresh,
  };
}
