import React, { useEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, Globe, Layers, Search } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { setAppLocale, t, useAppLocale, type AppLocale } from "@motehalo/core-i18n";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { normalizeSettingsSnapshot } from "@motehalo/domain";
import { ensurePinyinLoaded, toPinyinTokensSync } from "./lazyPinyin";
import "./locales/zh-CN";
import {
  getRegisteredCommandEntries,
  getRegisteredRoutes,
  useFeatureRegistryRevision,
  type MainRouteId,
} from "@motehalo/core-navigation";
import { MoteHaloBadge, MoteHaloOverlayPortal, showMoteHaloToast } from "@motehalo/core-design-system";
import { RouteGlyph } from "./sidebar/NavIcons";

interface PaletteItem {
  readonly id: string;
  readonly routeId?: MainRouteId;
  readonly label: string;
  readonly description: string;
  readonly category: string;
  readonly searchable: string;
  readonly run: () => void;
}

function buildSearchableText(label: string, desc: string, keywords: readonly string[]): string {
  const { full: pyFull, initials: pyInitial } = toPinyinTokensSync(label);
  return `${label} ${desc} ${keywords.join(" ")} ${pyFull} ${pyInitial}`.toLowerCase();
}

export const CommandPaletteDialog: React.FC<{
  readonly open: boolean;
  readonly onClose: () => void;
  readonly onNavigate: (route: MainRouteId) => void;
  readonly onRunCommandEntry?: (route: MainRouteId, subTab?: string) => void;
}> = ({ open, onClose, onNavigate, onRunCommandEntry }) => {
  const env = useAppEnvironment();
  const locale = useAppLocale();
  const [query, setQuery] = useState("");
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [pinyinReady, setPinyinReady] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);

  const registryRev = useFeatureRegistryRevision();

  useEffect(() => {
    if (!open || pinyinReady) return;
    let alive = true;
    void ensurePinyinLoaded().then((ok) => {
      if (alive && ok) setPinyinReady(true);
    });
    return () => {
      alive = false;
    };
  }, [open, pinyinReady]);

  const allItems = useMemo<PaletteItem[]>(() => {
    if (!open) return [];
    const routeItems: PaletteItem[] = getRegisteredRoutes().map((r) => ({
      id: `route:${r.id}`,
      routeId: r.id,
      label: r.label,
      description: r.description,
      category: t("shell:common.featureCategory"),
      searchable: buildSearchableText(r.label, r.description, r.keywords),
      run: () => {
        onNavigate(r.id);
        onClose();
      },
    }));

    const featureCommandItems: PaletteItem[] = getRegisteredCommandEntries().map((entry) => ({
      id: `cmd:${entry.id}`,
      routeId: entry.targetRoute,
      label: entry.label,
      description: entry.description,
      category: entry.category,
      searchable: buildSearchableText(
        entry.shortLabel ? `${entry.label} ${entry.shortLabel}` : entry.label,
        entry.description,
        entry.keywords,
      ),
      run: () => {
        if (entry.subTab && onRunCommandEntry) {
          onRunCommandEntry(entry.targetRoute, entry.subTab);
        } else {
          onNavigate(entry.targetRoute);
        }
        onClose();
      },
    }));

    const nextLocale: AppLocale = locale === "en-US" ? "zh-CN" : "en-US";
    const switchLocaleItem: PaletteItem = {
      id: "cmd:switch-language",
      label: nextLocale === "en-US" ? t("shell:commandPalette.switchToEnLabel") : t("shell:commandPalette.switchToZhLabel"),
      description: nextLocale === "en-US" ? t("shell:commandPalette.switchToEnDesc") : t("shell:commandPalette.switchToZhDesc"),
      category: t("shell:commandPalette.switchLanguageCategory"),
      // @i18n-ignore: bilingual search keywords
      searchable: "language locale switch english chinese 切换语言 中文 英文 简体中文 yuyan qiehuanyuyan",
      run: () => {
        void env.backend
          .call("settings.snapshot", {})
          .then((raw) => {
            const norm = normalizeSettingsSnapshot(raw);
            return env.backend.call("settings.update", {
              ...norm.settings,
              locale: nextLocale,
            });
          })
          .then(() => {
            env.traceManager.set(OperationTraceKeys.settingsLocale, nextLocale);
            void setAppLocale(nextLocale);
          })
          .catch((err) => {
            showMoteHaloToast(
              err instanceof Error ? err.message : t("shell:commandPalette.localeSaveFailed"),
              { tone: "error" },
            );
          });
        onClose();
      },
    };

    return [...routeItems, ...featureCommandItems, switchLocaleItem];
  }, [open, onNavigate, onRunCommandEntry, onClose, registryRev, pinyinReady, locale, env]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return allItems;
    return allItems.filter((item) => item.searchable.includes(q));
  }, [allItems, query]);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setSelectedIndex(0);
  }, [open]);

  useEffect(() => {
    setSelectedIndex(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const activeEl = listRef.current?.querySelector<HTMLElement>('[data-palette-active="true"]');
    activeEl?.scrollIntoView({ block: "nearest" });
  }, [open, selectedIndex, filtered.length]);

  return (
    <MoteHaloOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={t("shell:commandPalette.ariaLabel")}
      tier="commandPalette"
      motion="palette"
      containerClassName="items-start justify-center pt-[12vh] px-4"
      testId="command-palette-dialog"
      onKeyDown={(e) => {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          setSelectedIndex((i) => (filtered.length > 0 ? (i + 1) % filtered.length : 0));
        } else if (e.key === "ArrowUp") {
          e.preventDefault();
          setSelectedIndex((i) => (filtered.length > 0 ? (i - 1 + filtered.length) % filtered.length : 0));
        } else if (e.key === "Enter" && filtered[selectedIndex]) {
          e.preventDefault();
          filtered[selectedIndex].run();
        }
      }}
    >
      <div
        data-modal-surface="true"
        className="motehalo-overlay-surface relative z-[1] flex w-full max-w-[560px] flex-col overflow-hidden rounded-[16px]"
        style={{
          backgroundColor: "var(--motehalo-surface)",
          border: "1px solid var(--motehalo-border)",
          boxShadow: "var(--motehalo-shadow-float)",
          maxHeight: "min(480px, 72vh)",
        }}
      >
        <div
          className="flex h-12 items-center gap-2.5 px-4 shrink-0"
          style={{ borderBottom: "1px solid var(--motehalo-border)" }}
        >
          <Search size={16} style={{ color: "var(--motehalo-text-tertiary)" }} />
          <input
            ref={inputRef}
            data-autofocus="true"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("shell:commandPalette.placeholder")}
            className="h-full flex-1 bg-transparent text-[14px] outline-none"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
          <kbd
            className="rounded px-1.5 py-0.5 text-[11px] font-mono"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            ESC
          </kbd>
        </div>

        <div ref={listRef} className="flex-1 overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-[13px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("shell:commandPalette.empty")}
            </div>
          ) : (
            filtered.map((item, idx) => {
              const active = idx === selectedIndex;
              return (
                <button
                  key={item.id}
                  type="button"
                  data-palette-active={active ? "true" : undefined}
                  onMouseEnter={() => setSelectedIndex(idx)}
                  onClick={item.run}
                  className="flex w-full items-center justify-between gap-3 rounded-[8px] px-3 py-2.5 text-left cursor-pointer transition-colors"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
                  }}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span
                      className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[7px]"
                      style={{
                        backgroundColor: active ? "var(--motehalo-accent)" : "var(--motehalo-surface-subtle)",
                        color: active ? "var(--motehalo-on-accent)" : "var(--motehalo-text-secondary)",
                      }}
                    >
                      {item.routeId ? (
                        <RouteGlyph routeId={item.routeId} size={14} strokeWidth={1.8} />
                      ) : item.id === "cmd:switch-language" ? (
                        <Globe size={14} />
                      ) : (
                        <Layers size={14} />
                      )}
                    </span>
                    <div className="min-w-0">
                      <div className="truncate text-[13px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                        {item.label}
                      </div>
                      <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {item.description}
                      </div>
                    </div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <MoteHaloBadge tone="accent">{item.category}</MoteHaloBadge>
                    {active && <ArrowRight size={14} style={{ color: "var(--motehalo-accent-text)" }} />}
                  </div>
                </button>
              );
            })
          )}
        </div>
      </div>
    </MoteHaloOverlayPortal>
  );
};
