import React, { useEffect, useMemo, useState } from "react";
import { Pin, PinOff, Search, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { ensurePinyinLoaded, toPinyinTokensSync } from "./lazyPinyin";
import "./locales/zh-CN";
import {
  getRegisteredToolboxExtensions,
  useFeatureRegistryRevision,
  type MainRouteId,
  type RouteMeta,
} from "@motehalo/core-navigation";
import { RouteGlyph } from "./sidebar/NavIcons";
import { getToolboxRouteMetas, ShellTestTags } from "./ShellContracts";

function buildRouteSearchableText(route: RouteMeta): string {
  const { full: pyFull, initials: pyInitial } = toPinyinTokensSync(route.label);
  return `${route.label} ${route.shortLabel} ${route.description} ${route.keywords.join(" ")} ${pyFull} ${pyInitial}`.toLowerCase();
}

export function filterToolboxRoutes(
  keyword: string,
  routes: readonly RouteMeta[] = getToolboxRouteMetas(),
): RouteMeta[] {
  const normalized = keyword.trim().toLowerCase();
  if (!normalized) return [...routes];
  return routes.filter((route) => buildRouteSearchableText(route).includes(normalized));
}

export interface ToolboxPageProps {
  readonly pinnedRouteIds: readonly MainRouteId[];
  readonly searchQuery: string;
  readonly onSearchQueryChange: (value: string) => void;
  readonly onTogglePin: (routeId: MainRouteId) => void;
  readonly onOpenRoute: (routeId: MainRouteId) => void;
}

const ToolboxCard: React.FC<{
  readonly route: RouteMeta;
  readonly pinned: boolean;
  readonly onTogglePin: () => void;
  readonly onOpen: () => void;
}> = ({ route, pinned, onTogglePin, onOpen }) => {
  const [cardHovered, setCardHovered] = useState(false);
  const [btnHovered, setBtnHovered] = useState(false);

  return (
    <div
      data-testid={ShellTestTags.toolboxCard(route.id)}
      role="button"
      tabIndex={0}
      onMouseEnter={() => setCardHovered(true)}
      onMouseLeave={() => setCardHovered(false)}
      onClick={onOpen}
      onKeyDown={(e) => {
        if (e.target !== e.currentTarget) return;
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onOpen();
        }
      }}
      className="motehalo-focus-ring flex flex-col justify-between rounded-[12px] p-4 cursor-pointer transition-all duration-150"
      style={{
        minHeight: "144px",
        backgroundColor: "var(--motehalo-surface)",
        border: `1px solid ${cardHovered ? "var(--motehalo-accent-ring)" : "var(--motehalo-border)"}`,
        boxShadow: cardHovered ? "var(--motehalo-shadow-card-hover)" : "var(--motehalo-shadow-card)",
      }}
    >
      <div>
        <div className="flex items-center gap-2.5">
          <span
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px]"
            style={{
              backgroundColor: "var(--motehalo-accent-soft)",
              color: "var(--motehalo-accent)",
            }}
          >
            <RouteGlyph routeId={route.id} size={17} strokeWidth={1.8} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span
                className="truncate text-[15px] font-semibold"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {route.label}
              </span>
              {route.sourceBadge && (
                <span
                  className="shrink-0 rounded-full px-1.5 py-0.5 text-[10px] font-medium"
                  style={{
                    backgroundColor: "var(--motehalo-accent-soft)",
                    color: "var(--motehalo-accent)",
                  }}
                >
                  {route.sourceBadge}
                </span>
              )}
            </div>
          </div>
        </div>

        <p
          className="mt-2.5 text-[12px] leading-[18px]"
          style={{
            color: "var(--motehalo-text-secondary)",
            overflow: "hidden",
            display: "-webkit-box",
            WebkitLineClamp: 2,
            WebkitBoxOrient: "vertical",
          }}
        >
          {route.description}
        </p>
      </div>

      <div className="mt-3.5 flex items-center justify-between gap-2">
        <span
          className="text-[11px] font-medium"
          style={{ color: pinned ? "var(--motehalo-accent)" : "var(--motehalo-text-tertiary)" }}
        >
          {pinned ? t("shell:toolbox.pinned") : t("shell:toolbox.unpinned")}
        </span>

        <button
          type="button"
          data-testid={ShellTestTags.toolboxPinAction(route.id)}
          aria-pressed={pinned}
          onMouseEnter={() => setBtnHovered(true)}
          onMouseLeave={() => setBtnHovered(false)}
          onClick={(e) => {
            e.stopPropagation();
            onTogglePin();
          }}
          onKeyDown={(e) => {
            e.stopPropagation();
          }}
          className="motehalo-focus-ring inline-flex h-7 items-center gap-1.5 rounded-[8px] px-2.5 text-[12px] font-medium cursor-pointer transition-colors duration-150"
          style={
            pinned
              ? {
                  border: `1px solid ${btnHovered ? "var(--motehalo-danger)" : "var(--motehalo-border-strong)"}`,
                  backgroundColor: btnHovered ? "var(--motehalo-danger-soft)" : "transparent",
                  color: btnHovered ? "var(--motehalo-danger)" : "var(--motehalo-text-secondary)",
                }
              : {
                  border: "1px solid transparent",
                  backgroundColor: btnHovered ? "var(--motehalo-accent-hover)" : "var(--motehalo-accent)",
                  color: "var(--motehalo-on-accent)",
                }
          }
        >
          {pinned ? <PinOff size={12} strokeWidth={2} /> : <Pin size={12} strokeWidth={2} />}
          <span>{pinned ? t("shell:toolbox.remove") : t("shell:toolbox.addToSidebar")}</span>
        </button>
      </div>
    </div>
  );
};

export const ToolboxPage: React.FC<ToolboxPageProps> = ({
  pinnedRouteIds,
  searchQuery,
  onSearchQueryChange,
  onTogglePin,
  onOpenRoute,
}) => {
  const locale = useAppLocale();
  const registryRev = useFeatureRegistryRevision();
  const [pinyinReady, setPinyinReady] = useState(false);
  useEffect(() => {
    if (pinyinReady) return;
    let alive = true;
    void ensurePinyinLoaded().then((ok) => {
      if (alive && ok) setPinyinReady(true);
    });
    return () => {
      alive = false;
    };
  }, [pinyinReady]);
  const visibleRoutes = useMemo(
    () => filterToolboxRoutes(searchQuery, getToolboxRouteMetas()),
    [searchQuery, registryRev, pinyinReady, locale],
  );
  const toolboxExtensions = useMemo(() => getRegisteredToolboxExtensions(), [registryRev]);
  const pinnedSet = useMemo(() => new Set<MainRouteId>(pinnedRouteIds), [pinnedRouteIds]);

  return (
    <div
      data-testid={ShellTestTags.toolbox}
      className="flex h-full w-full flex-col overflow-hidden px-5 py-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 shrink-0 pb-4">
        <div className="min-w-0">
          <h1
            className="text-[20px] font-bold tracking-tight"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {t("shell:toolbox.title")}
          </h1>
          <p className="mt-0.5 text-[12px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("shell:toolbox.subtitle")}
          </p>
        </div>

        <div
          className="flex h-9 w-[240px] max-w-full items-center gap-2 rounded-[9px] px-3"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <Search size={14} style={{ color: "var(--motehalo-text-tertiary)" }} className="shrink-0" />
          <input
            data-testid={ShellTestTags.toolboxSearch}
            type="text"
            value={searchQuery}
            onChange={(e) => onSearchQueryChange(e.target.value)}
            placeholder={t("shell:toolbox.searchPlaceholder")}
            aria-label={t("shell:toolbox.searchAria")}
            className="min-w-0 flex-1 bg-transparent text-[13px] outline-none"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
          {searchQuery && (
            <button
              type="button"
              aria-label={t("shell:toolbox.clearSearchAria")}
              onClick={() => onSearchQueryChange("")}
              className="inline-flex h-5 w-5 items-center justify-center rounded cursor-pointer hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <X size={12} />
            </button>
          )}
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto pb-4">
        {toolboxExtensions.length > 0 && (
          <div className="mb-2.5 flex flex-col gap-2">
            {toolboxExtensions.map((ext) => (
              <React.Fragment key={ext.id}>{ext.render()}</React.Fragment>
            ))}
          </div>
        )}
        {visibleRoutes.length === 0 ? (
          <div
            data-testid="toolbox-empty-search"
            className="flex h-48 items-center justify-center text-[13px]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {t("shell:toolbox.empty")}
          </div>
        ) : (
          <div
            data-testid="toolbox-grid"
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fill, minmax(268px, 1fr))",
              gap: "12px",
            }}
          >
            {visibleRoutes.map((route) => (
              <ToolboxCard
                key={route.id}
                route={route}
                pinned={pinnedSet.has(route.id)}
                onTogglePin={() => onTogglePin(route.id)}
                onOpen={() => onOpenRoute(route.id)}
              />
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
