import { useCallback, useEffect, useRef, useState } from "react";
import { t } from "@motehalo/core-i18n";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import type { PlatformQuotaStrategyEntry } from "@motehalo/ai-sdk";

type SaveStatus = "saving" | "saved";
type Draft = {
  readonly platform: string;
  readonly entry: PlatformQuotaStrategyEntry;
  readonly recompute: boolean;
};

export function useQuotaStrategyAutosave(
  save: (platform: string, entry: PlatformQuotaStrategyEntry) => Promise<PlatformQuotaStrategyEntry | void>,
  recompute?: (platform: string) => void,
) {
  const [drafts, setDrafts] = useState<Readonly<Record<string, PlatformQuotaStrategyEntry>>>({});
  const [statuses, setStatuses] = useState<Readonly<Record<string, SaveStatus | undefined>>>({});
  const current = useRef({ save, recompute });
  current.current = { save, recompute };
  const mounted = useRef(false);
  const pending = useRef<Draft | undefined>(undefined);
  const debounceTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const statusTimers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const latest = useRef(new Map<string, Draft>());
  const queue = useRef(Promise.resolve());

  const setStatus = useCallback((platform: string, status: SaveStatus | undefined) => {
    if (mounted.current) setStatuses((prev) => ({ ...prev, [platform]: status }));
  }, []);

  const enqueue = useCallback((draft: Draft) => {
    const { platform, entry } = draft;
    clearTimeout(statusTimers.current.get(platform));
    statusTimers.current.delete(platform);
    setStatus(platform, "saving");
    const callbacks = current.current;
    queue.current = queue.current.then(async () => {
      try {
        const saved = await callbacks.save(platform, entry);
        if (draft.recompute) callbacks.recompute?.(platform);
        if (latest.current.get(platform) !== draft) return;
        latest.current.delete(platform);
        if (mounted.current) {
          if (saved) setDrafts((prev) => ({ ...prev, [platform]: saved }));
          setStatus(platform, "saved");
          statusTimers.current.set(platform, setTimeout(() => {
            statusTimers.current.delete(platform);
            setStatus(platform, undefined);
          }, 1800));
        }
      } catch {
        if (latest.current.get(platform) === draft) {
          latest.current.delete(platform);
          setStatus(platform, undefined);
        }
        showMoteHaloToast(t("aiWorkbench:refreshStrategy.saveFailedToast"), { tone: "error" });
      }
    });
  }, [setStatus]);

  const flush = useCallback(() => {
    clearTimeout(debounceTimer.current);
    const draft = pending.current;
    pending.current = undefined;
    if (draft) enqueue(draft);
    return queue.current;
  }, [enqueue]);

  const change = useCallback((platform: string, entry: PlatformQuotaStrategyEntry, recompute: boolean, debounce: boolean) => {
    if (pending.current && pending.current.platform !== platform) void flush();
    const draft = { platform, entry, recompute: recompute || !!pending.current?.recompute };
    latest.current.set(platform, draft);
    setDrafts((prev) => ({ ...prev, [platform]: entry }));
    pending.current = draft;
    clearTimeout(debounceTimer.current);
    if (debounce) {
      debounceTimer.current = setTimeout(() => {
        void flush();
      }, 400);
    } else {
      void flush();
    }
  }, [flush]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      void flush();
      for (const timer of statusTimers.current.values()) clearTimeout(timer);
      statusTimers.current.clear();
    };
  }, [flush]);

  const reset = useCallback(() => {
    setDrafts(Object.fromEntries([...latest.current].map(([platform, draft]) => [platform, draft.entry])));
    setStatuses({});
  }, []);

  return { drafts, statuses, change, flush, reset };
}
