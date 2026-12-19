import React, { useMemo, useState } from "react";
import { MoreHorizontal, Plus, RefreshCw, Rss, Square, X } from "lucide-react";
import { useAppEnvironment, useTraceState } from "@motehalo/app-desktop-ipc";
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
      provider: offerProvider.trim() || "自定义",
      category: offerCategory,
      valueText: offerValue.trim() || "免费",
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
      <MoteHaloToolbar>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <div className="relative min-w-[180px] max-w-[300px] flex-1">
            <MoteHaloInput value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索模型、厂商、额度或门槛..." className="h-8 pr-7 text-xs" />
            {query && (
              <button type="button" aria-label="清空搜索" onClick={() => setQuery("")} className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer" style={{ color: "var(--motehalo-text-tertiary)" }}>
                <X size={13} />
              </button>
            )}
          </div>
          <MoteHaloFilterPills
            value={category}
            onChange={setCategory}
            items={[
              { id: "all", label: "全部", count: counts.all },
              { id: "daily", label: "每日", count: counts.daily },
              { id: "weekly", label: "每周", count: counts.weekly },
              { id: "monthly", label: "每月", count: counts.monthly },
              { id: "other", label: "其他", count: counts.other },
            ]}
          />
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={refreshingFeeds ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <RefreshCw size={13} />}
            data-testid="radar-refresh-btn"
            onClick={() => (refreshingFeeds ? void cancelTask("refresh_feeds") : void refreshFeeds("", true))}
          >
            {refreshingFeeds ? "终止同步" : "同步情报"}
          </MoteHaloButton>
          <MoteHaloDropdownMenu>
            <MoteHaloDropdownMenuTrigger asChild>
              <MoteHaloButton size="sm" variant="secondary" aria-label="更多操作"><MoreHorizontal size={14} /></MoteHaloButton>
            </MoteHaloDropdownMenuTrigger>
            <MoteHaloDropdownMenuContent align="end">
              <MoteHaloDropdownMenuItem onSelect={() => setOnlyDiffStr(onlyDiff ? "false" : "true")}>
                <span>{onlyDiff ? "显示全部羊毛" : "仅看新增 / 临期 / 变动"}</span>
              </MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => setHideIgnored((v) => !v)}>
                <span>{hideIgnored ? "显示已忽略条目" : "隐藏已忽略条目"}</span>
              </MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuSeparator />
              <MoteHaloDropdownMenuItem onSelect={() => setCustomOfferOpen(true)}>
                <span className="inline-flex items-center gap-1.5"><Plus size={12} /> 手动收藏一条羊毛</span>
              </MoteHaloDropdownMenuItem>
              <MoteHaloDropdownMenuItem onSelect={() => setFeedsDialogOpen(true)}>
                <span className="inline-flex items-center gap-1.5"><Rss size={12} /> 管理情报订阅源 ({snapshot?.feeds?.length ?? 0})</span>
              </MoteHaloDropdownMenuItem>
            </MoteHaloDropdownMenuContent>
          </MoteHaloDropdownMenu>
        </div>
      </MoteHaloToolbar>

      {filteredOffers.length === 0 ? (
        <MoteHaloCard className="flex flex-col items-center justify-center gap-3 py-14 text-center">
          <div className="text-sm font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {activeOffers.length === 0 ? "尚未拉取全网免费额度清单" : "当前筛选条件下暂无匹配羊毛"}
          </div>
          <p className="max-w-md text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
            点击「同步情报」即刻从 aihot.news/free-tokens.md 拉取最新每日可领、新人赠金与限时免费 API（支持 ETag 增量更新）
          </p>
          {activeOffers.length === 0 && (
            <MoteHaloButton variant="primary" size="sm" disabled={refreshingFeeds} icon={<RefreshCw size={13} />} onClick={() => void refreshFeeds("", true)}>
              立即同步全网羊毛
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
          情报源归属：
          <button type="button" className="cursor-pointer underline hover:opacity-80" onClick={() => handleOpenExternal(primaryFeed?.attributionUrl || "https://aihot.news/free-tokens")}>
            {primaryFeed?.name || "AIHOT · Token 羊毛清单"}
          </button>
          {primaryFeed?.sourceUpdated ? `（源站更新：${primaryFeed.sourceUpdated}）` : ""}
        </span>
        <span>
          上次本地校验：{formatShortTime(primaryFeed?.lastFetchedAt)}
          {primaryFeed?.lastError ? ` · 异常：${primaryFeed.lastError}` : ""}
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
