import "../locales/zh-CN";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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

const RECOMMENDED_MODEL_LABELS = new Set([
  // @i18n-ignore: 匹配历史缓存或后端返回的双语默认推荐模型名，按当前语种实时归一化
  "GPT-6.3 Astra（推荐）",
  "GPT-6.3 Astra (Recommended)",
]);

function localizeCodexModelOption(option: CodexModelOption): CodexModelOption {
  if (option.id === DEFAULT_CODEX_MODEL && (!option.displayName || RECOMMENDED_MODEL_LABELS.has(option.displayName.trim()))) {
    return { ...option, displayName: t("codex:cli.recommendedModel") };
  }
  return option;
}

export function useCodexModelCatalog(enabled: boolean, preferredAccountId?: string): CodexModelCatalogState {
  const locale = useAppLocale();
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

  // 随界面语言热切换实时本地化默认推荐模型标签，无需重新请求后端
  const localizedModels = useMemo(() => {
    const base = catalog.models.length > 0 ? catalog.models : FALLBACK_CODEX_MODELS;
    return base.map(localizeCodexModelOption);
  }, [catalog.models, locale]);

  return {
    models: localizedModels,
    defaultModel: catalog.defaultModel || DEFAULT_CODEX_MODEL,
    source: catalog.source,
    loading,
    refresh,
  };
}
