import "../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { MoreHorizontal, Plus, RefreshCw, Rss, Square, X } from "lucide-react";
import { useAppEnvironment, useTraceState } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloDropdownMenu,
  MoteHaloDropdownMenuContent,
  MoteHaloDropdownMenuItem,
  MoteHaloDropdownMenuSeparator,
  MoteHaloDropdownMenuTrigger,
  MoteHaloFilterPills,
  MoteHaloInput,
  MoteHaloToolbar,
} from "@motehalo/core-design-system";
import { FreebiesTraceKeys } from "../generated/traceKeys";
import { FreebiesStoreContext } from "../store/freebiesStore";
import { formatShortTime, type OfferCategory, type OfferItem, type TrackStatus } from "../types";
import { RadarCustomOfferDialog, RadarFeedsDialog, RadarOfferCard } from "./RadarStudioParts";

export interface RadarStudioProps {
  readonly onCreateVaultKeyFromOffer: (offer: OfferItem) => void;
}

type CategoryFilter = "all" | OfferCategory;

const normalizeCat = (raw: string): CategoryFilter =>
  raw === "daily" || raw === "weekly" || raw === "monthly" || raw === "other" ? raw : "all";

export const RadarStudio: React.FC<RadarStudioProps> = ({ onCreateVaultKeyFromOffer }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const snapshot = FreebiesStoreContext.useSelector((s) => s.snapshot);
  const refreshingFeeds = FreebiesStoreContext.useSelector((s) => s.refreshingFeeds);
  const refreshFeeds = FreebiesStoreContext.useSelector((s) => s.refreshFeeds);
  const cancelTask = FreebiesStoreContext.useSelector((s) => s.cancelTask);
  const upsertFeed = FreebiesStoreContext.useSelector((s) => s.upsertFeed);
  const deleteFeed = FreebiesStoreContext.useSelector((s) => s.deleteFeed);
  const setOfferState = FreebiesStoreContext.useSelector((s) => s.setOfferState);
  const upsertCustomOffer = FreebiesStoreContext.useSelector((s) => s.upsertCustomOffer);
  const deleteCustomOffer = FreebiesStoreContext.useSelector((s) => s.deleteCustomOffer);

  const [category, setCategory] = useTraceState<CategoryFilter>(FreebiesTraceKeys.freebiesRadarCategory, normalizeCat);
  const [query, setQuery] = useTraceState<string>(FreebiesTraceKeys.freebiesRadarQuery, (v) => v);
  const [onlyDiffStr, setOnlyDiffStr] = useTraceState<string>(
    FreebiesTraceKeys.freebiesRadarOnlyDiff,
    (v) => (v === "true" ? "true" : "false"),
  );
  const onlyDiff = onlyDiffStr === "true";

  const [hideIgnoredStr, setHideIgnoredStr] = useTraceState<string>(
    FreebiesTraceKeys.freebiesRadarHideIgnored,
    (v) => (v === "false" ? "false" : "true"),
  );
  const hideIgnored = hideIgnoredStr !== "false";
  const setHideIgnored = (next: boolean | ((prev: boolean) => boolean)) => {
    setHideIgnoredStr((prev) => {
      const cur = prev !== "false";
      return (typeof next === "function" ? next(cur) : next) ? "true" : "false";
    });
  };
  const [feedsDialogOpen, setFeedsDialogOpen] = useState(false);
  const [customOfferOpen, setCustomOfferOpen] = useState(false);
  const [newFeedName, setNewFeedName] = useState("");
  const [newFeedUrl, setNewFeedUrl] = useState("");
  const [newFeedKind, setNewFeedKind] = useState<"custom_md" | "custom_json">("custom_md");

  const [offerTitle, setOfferTitle] = useState("");
  const [offerProvider, setOfferProvider] = useState("");
  const [offerCategory, setOfferCategory] = useState<OfferCategory>("daily");
  const [offerValue, setOfferValue] = useState("");
  const [offerUrl, setOfferUrl] = useState("");
  const [offerHow, setOfferHow] = useState("");

  const activeOffers = useMemo(() => (snapshot?.offers ?? []).filter((o) => !o.removedAt), [snapshot?.offers]);
  const counts = useMemo(() => {
    const c = { all: 0, daily: 0, weekly: 0, monthly: 0, other: 0 };
    for (const o of activeOffers) {
      if (hideIgnored && o.trackStatus === "ignored") continue;
      c.all++;
      c[o.category] = (c[o.category] ?? 0) + 1;
    }
    return c;
  }, [activeOffers, hideIgnored]);

  const filteredOffers = useMemo(() => {
    const q = query.trim().toLowerCase();
    return activeOffers.filter((o) => {
      if (hideIgnored && o.trackStatus === "ignored") return false;
      if (category !== "all" && o.category !== category) return false;
      if (onlyDiff && o.diffStatus !== "new" && o.diffStatus !== "changed" && !o.expiringSoon) return false;
      if (!q) return true;
      return `${o.title} ${o.provider} ${o.valueText} ${o.usableModels} ${o.howToClaim} ${(o.thresholds ?? []).join(" ")}`.toLowerCase().includes(q);
    });
  }, [activeOffers, hideIgnored, category, onlyDiff, query]);

  const primaryFeed = snapshot?.feeds?.find((f) => f.builtIn) ?? snapshot?.feeds?.[0];
  const handleOpenExternal = (url: string) => { if (url) void env.backend.call("host.openExternal", { url }); };

  const handleAddFeed = async () => {
    if (!newFeedName.trim() || !newFeedUrl.trim()) return;
    await upsertFeed({ name: newFeedName.trim(), url: newFeedUrl.trim(), kind: newFeedKind, enabled: true, cooldownMin: 60 });
    setNewFeedName("");
    setNewFeedUrl("");
  };

  const handleAddCustomOffer = async () => {
    if (!offerTitle.trim()) return;
    await upsertCustomOffer({
      title: offerTitle.trim(),
      provider: offerProvider.trim() || t("freebies:radar.customProviderFallback"),
      category: offerCategory,
      valueText: offerValue.trim() || t("freebies:radar.freeFallback"),
      claimUrl: offerUrl.trim(),
      howToClaim: offerHow.trim(),
    });
    setOfferTitle("");
    setOfferProvider("");
    setOfferValue("");
    setOfferUrl("");
    setOfferHow("");
    setCustomOfferOpen(false);
  };

  const cycleTrack = (o: OfferItem, next: TrackStatus) => {
    void setOfferState(o.id, { trackStatus: o.trackStatus === next ? "none" : next, starred: o.starred, note: o.note });
  };

  return (
    <div className="flex flex-col gap-3.5 p-4" data-testid="freebies-radar-studio">
      <MoteHaloToolbar className="flex-col items-stretch gap-2">
        <div className="flex w-full min-w-0 items-center justify-between gap-2">
          <div className="relative min-w-0 max-w-[360px] flex-1">
            <MoteHaloInput value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("freebies:radar.searchPlaceholder")} className="h-8 pr-7 text-xs" />
            {query && (
              <button type="button" aria-label={t("freebies:radar.clearSearch")} onClick={() => setQuery("")} className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer" style={{ color: "var(--motehalo-text-tertiary)" }}>
                <X size={13} />
              </button>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={refreshingFeeds ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <RefreshCw size={13} />}
              data-testid="radar-refresh-btn"
              onClick={() => (refreshingFeeds ? void cancelTask("refresh_feeds") : void refreshFeeds("", true))}
            >
              {refreshingFeeds ? t("freebies:radar.stopSync") : t("freebies:radar.syncNow")}
            </MoteHaloButton>
            <MoteHaloDropdownMenu>
              <MoteHaloDropdownMenuTrigger asChild>
                <MoteHaloButton size="sm" variant="secondary" aria-label={t("freebies:radar.moreActions")}><MoreHorizontal size={14} /></MoteHaloButton>
              </MoteHaloDropdownMenuTrigger>
              <MoteHaloDropdownMenuContent align="end">
                <MoteHaloDropdownMenuItem onSelect={() => setOnlyDiffStr(onlyDiff ? "false" : "true")}>
                  <span>{t(onlyDiff ? "freebies:radar.showAll" : "freebies:radar.onlyDiff")}</span>
                </MoteHaloDropdownMenuItem>
                <MoteHaloDropdownMenuItem onSelect={() => setHideIgnored((v) => !v)}>
                  <span>{t(hideIgnored ? "freebies:radar.showIgnored" : "freebies:radar.hideIgnored")}</span>
                </MoteHaloDropdownMenuItem>
                <MoteHaloDropdownMenuSeparator />
                <MoteHaloDropdownMenuItem onSelect={() => setCustomOfferOpen(true)}>
                  <span className="inline-flex items-center gap-1.5"><Plus size={12} /> {t("freebies:radar.addCustomOffer")}</span>
                </MoteHaloDropdownMenuItem>
                <MoteHaloDropdownMenuItem onSelect={() => setFeedsDialogOpen(true)}>
                  <span className="inline-flex items-center gap-1.5"><Rss size={12} /> {t("freebies:radar.manageFeeds", { count: snapshot?.feeds?.length ?? 0 })}</span>
                </MoteHaloDropdownMenuItem>
              </MoteHaloDropdownMenuContent>
            </MoteHaloDropdownMenu>
          </div>
        </div>
        <div className="flex w-full flex-wrap items-center gap-1.5">
          <MoteHaloFilterPills
            value={category}
            onChange={setCategory}
            className="max-w-full flex-wrap gap-1 [&_button]:px-2.5"
            items={[
              { id: "all", label: t("freebies:radar.filterAll"), count: counts.all },
              { id: "daily", label: t("freebies:radar.filterDaily"), count: counts.daily },
              { id: "weekly", label: t("freebies:radar.filterWeekly"), count: counts.weekly },
              { id: "monthly", label: t("freebies:radar.filterMonthly"), count: counts.monthly },
              { id: "other", label: t("freebies:radar.filterOther"), count: counts.other },
            ]}
          />
        </div>
      </MoteHaloToolbar>

      {filteredOffers.length === 0 ? (
        <MoteHaloCard className="flex flex-col items-center justify-center gap-3 py-14 text-center">
          <div className="text-sm font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t(activeOffers.length === 0 ? "freebies:radar.emptyTitleNoData" : "freebies:radar.emptyTitleFiltered")}
          </div>
          <p className="max-w-md text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("freebies:radar.emptyDesc")}
          </p>
          {activeOffers.length === 0 && (
            <MoteHaloButton variant="primary" size="sm" disabled={refreshingFeeds} icon={<RefreshCw size={13} />} onClick={() => void refreshFeeds("", true)}>
              {t("freebies:radar.syncNowEmpty")}
            </MoteHaloButton>
          )}
        </MoteHaloCard>
      ) : (
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(308px, 1fr))", gap: "12px" }}>
          {filteredOffers.map((offer) => (
            <RadarOfferCard
              key={offer.id}
              offer={offer}
              onToggleStar={(o) => void setOfferState(o.id, { trackStatus: o.trackStatus, starred: !o.starred, note: o.note })}
              onCycleTrack={cycleTrack}
              onDeleteCustom={(id) => void deleteCustomOffer(id)}
              onCreateVaultKey={onCreateVaultKeyFromOffer}
              onOpenExternal={handleOpenExternal}
            />
          ))}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 px-1 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span>
          {t("freebies:radar.sourceAttribution")}
          <button type="button" className="cursor-pointer underline hover:opacity-80" onClick={() => handleOpenExternal(primaryFeed?.attributionUrl || "https://aihot.news/free-tokens")}>
            {primaryFeed?.name || t("freebies:radar.primaryFeedFallback")}
          </button>
          {primaryFeed?.sourceUpdated ? t("freebies:radar.sourceUpdated", { date: primaryFeed.sourceUpdated }) : ""}
        </span>
        <span>
          {t("freebies:radar.lastLocalCheck", { time: formatShortTime(primaryFeed?.lastFetchedAt) })}
          {primaryFeed?.lastError ? t("freebies:radar.feedError", { error: primaryFeed.lastError }) : ""}
        </span>
      </div>

      <RadarFeedsDialog
        open={feedsDialogOpen}
        feeds={snapshot?.feeds ?? []}
        newFeedName={newFeedName}
        newFeedUrl={newFeedUrl}
        newFeedKind={newFeedKind}
        onClose={() => setFeedsDialogOpen(false)}
        onChangeName={setNewFeedName}
        onChangeUrl={setNewFeedUrl}
        onChangeKind={setNewFeedKind}
        onToggleFeed={(f, enabled) => void upsertFeed({ ...f, enabled })}
        onDeleteFeed={(id) => void deleteFeed(id)}
        onAddFeed={() => void handleAddFeed()}
      />

      <RadarCustomOfferDialog
        open={customOfferOpen}
        offerTitle={offerTitle}
        offerProvider={offerProvider}
        offerCategory={offerCategory}
        offerValue={offerValue}
        offerUrl={offerUrl}
        offerHow={offerHow}
        onClose={() => setCustomOfferOpen(false)}
        onChangeTitle={setOfferTitle}
        onChangeProvider={setOfferProvider}
        onChangeCategory={setOfferCategory}
        onChangeValue={setOfferValue}
        onChangeUrl={setOfferUrl}
        onChangeHow={setOfferHow}
        onSave={() => void handleAddCustomOffer()}
      />
    </div>
  );
};
