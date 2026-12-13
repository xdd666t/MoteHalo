import React, { useMemo, useState } from "react";
import {
  ExternalLink,
  KeyRound,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Rss,
  Square,
  Star,
  Trash2,
  X,
} from "lucide-react";
import { useAppEnvironment, useTraceState } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteCard,
  MoteDialogFrame,
  MoteDropdownMenu,
  MoteDropdownMenuContent,
  MoteDropdownMenuItem,
  MoteDropdownMenuSeparator,
  MoteDropdownMenuTrigger,
  MoteFilterPills,
  MoteInput,
  MoteSelect,
  MoteSwitch,
  MoteToolbar,
} from "@mote/core-design-system";
import { FreebiesTraceKeys } from "../generated/traceKeys";
import { FreebiesStoreContext } from "../store/freebiesStore";
import {
  formatDeadlineCountdown,
  formatShortTime,
  type OfferCategory,
  type OfferItem,
  type TrackStatus,
} from "../types";

export interface RadarStudioProps {
  readonly onCreateVaultKeyFromOffer: (offer: OfferItem) => void;
}

type CategoryFilter = "all" | OfferCategory;

const normalizeCat = (raw: string): CategoryFilter => {
  if (raw === "daily" || raw === "weekly" || raw === "monthly" || raw === "other") return raw;
  return "all";
};

const CAT_LABELS: Record<OfferCategory, string> = {
  daily: "每日可领",
  weekly: "每周可领",
  monthly: "每月可领",
  other: "新人/限免",
};

export const RadarStudio: React.FC<RadarStudioProps> = ({
  onCreateVaultKeyFromOffer,
}) => {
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

  const [category, setCategory] = useTraceState<CategoryFilter>(
    FreebiesTraceKeys.freebiesRadarCategory,
    normalizeCat,
  );
  const [query, setQuery] = useTraceState<string>(
    FreebiesTraceKeys.freebiesRadarQuery,
    (v) => v,
  );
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
      const resolved = typeof next === "function" ? next(cur) : next;
      return resolved ? "true" : "false";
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

  const activeOffers = useMemo(
    () => (snapshot?.offers ?? []).filter((o) => !o.removedAt),
    [snapshot?.offers],
  );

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
      if (onlyDiff && o.diffStatus !== "new" && o.diffStatus !== "changed" && !o.expiringSoon) {
        return false;
      }
      if (!q) return true;
      const hay = `${o.title} ${o.provider} ${o.valueText} ${o.usableModels} ${o.howToClaim} ${(o.thresholds ?? []).join(" ")}`.toLowerCase();
      return hay.includes(q);
    });
  }, [activeOffers, hideIgnored, category, onlyDiff, query]);

  const primaryFeed = snapshot?.feeds?.find((f) => f.builtIn) ?? snapshot?.feeds?.[0];

  const handleOpenExternal = (url: string) => {
    if (!url) return;
    void env.backend.call("host.openExternal", { url });
  };

  const handleAddFeed = async () => {
    if (!newFeedName.trim() || !newFeedUrl.trim()) return;
    await upsertFeed({
      name: newFeedName.trim(),
      url: newFeedUrl.trim(),
      kind: newFeedKind,
      enabled: true,
      cooldownMin: 60,
    });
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
    void setOfferState(o.id, {
      trackStatus: o.trackStatus === next ? "none" : next,
      starred: o.starred,
      note: o.note,
    });
  };

  return (
    <div className="flex flex-col gap-3.5 p-4" data-testid="freebies-radar-studio">
      {/* 单行极简工具栏（唯一搜索框 + 周期分段 + 同步 + ···收纳） */}
      <MoteToolbar>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <div className="relative min-w-[180px] max-w-[300px] flex-1">
            <MoteInput
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索模型、厂商、额度或门槛..."
              className="h-8 pr-7 text-xs"
            />
            {query && (
              <button
                type="button"
                aria-label="清空搜索"
                onClick={() => setQuery("")}
                className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer"
                style={{ color: "var(--mote-text-tertiary)" }}
              >
                <X size={13} />
              </button>
            )}
          </div>
          <MoteFilterPills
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
          <MoteButton
            size="sm"
            variant="primary"
            icon={refreshingFeeds ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <RefreshCw size={13} />}
            data-testid="radar-refresh-btn"
            onClick={() => (refreshingFeeds ? void cancelTask("refresh_feeds") : void refreshFeeds("", true))}
          >
            {refreshingFeeds ? "终止同步" : "同步情报"}
          </MoteButton>
          <MoteDropdownMenu>
            <MoteDropdownMenuTrigger asChild>
              <MoteButton size="sm" variant="secondary" aria-label="更多操作">
                <MoreHorizontal size={14} />
              </MoteButton>
            </MoteDropdownMenuTrigger>
            <MoteDropdownMenuContent align="end">
              <MoteDropdownMenuItem onSelect={() => setOnlyDiffStr(onlyDiff ? "false" : "true")}>
                <span>{onlyDiff ? "显示全部羊毛" : "仅看新增 / 临期 / 变动"}</span>
              </MoteDropdownMenuItem>
              <MoteDropdownMenuItem onSelect={() => setHideIgnored((v) => !v)}>
                <span>{hideIgnored ? "显示已忽略条目" : "隐藏已忽略条目"}</span>
              </MoteDropdownMenuItem>
              <MoteDropdownMenuSeparator />
              <MoteDropdownMenuItem onSelect={() => setCustomOfferOpen(true)}>
                <span className="inline-flex items-center gap-1.5">
                  <Plus size={12} /> 手动收藏一条羊毛
                </span>
              </MoteDropdownMenuItem>
              <MoteDropdownMenuItem onSelect={() => setFeedsDialogOpen(true)}>
                <span className="inline-flex items-center gap-1.5">
                  <Rss size={12} /> 管理情报订阅源 ({snapshot?.feeds?.length ?? 0})
                </span>
              </MoteDropdownMenuItem>
            </MoteDropdownMenuContent>
          </MoteDropdownMenu>
        </div>
      </MoteToolbar>

      {/* 空态引导 */}
      {filteredOffers.length === 0 ? (
        <MoteCard className="flex flex-col items-center justify-center gap-3 py-14 text-center">
          <div className="text-sm font-medium" style={{ color: "var(--mote-text-primary)" }}>
            {activeOffers.length === 0 ? "尚未拉取全网免费额度清单" : "当前筛选条件下暂无匹配羊毛"}
          </div>
          <p className="max-w-md text-xs" style={{ color: "var(--mote-text-secondary)" }}>
            点击「同步情报」即刻从 aihot.news/free-tokens.md 拉取最新每日可领、新人赠金与限时免费 API（支持 ETag 增量更新）
          </p>
          {activeOffers.length === 0 && (
            <MoteButton
              variant="primary"
              size="sm"
              disabled={refreshingFeeds}
              icon={<RefreshCw size={13} />}
              onClick={() => void refreshFeeds("", true)}
            >
              立即同步全网羊毛
            </MoteButton>
          )}
        </MoteCard>
      ) : (
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(auto-fill, minmax(308px, 1fr))",
            gap: "12px",
          }}
        >
          {filteredOffers.map((offer) => {
            const countdown = formatDeadlineCountdown(offer.deadlineAt);
            return (
              <MoteCard key={offer.id} className="flex flex-col justify-between p-3.5">
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <MoteBadge tone={offer.category === "daily" ? "accent" : "neutral"}>
                          {CAT_LABELS[offer.category] ?? "其他"}
                        </MoteBadge>
                        {offer.cnyValue > 0 && (
                          <MoteBadge tone="success">≈¥{offer.cnyValue}</MoteBadge>
                        )}
                        {offer.diffStatus === "new" && <MoteBadge tone="purple">新增</MoteBadge>}
                        {offer.diffStatus === "changed" && <MoteBadge tone="warning">变动</MoteBadge>}
                        {offer.expiringSoon && countdown && (
                          <MoteBadge tone="danger">{countdown}</MoteBadge>
                        )}
                      </div>
                      <h3
                        className="mt-2 line-clamp-2 text-[13px] font-semibold leading-5"
                        style={{ color: "var(--mote-text-primary)" }}
                      >
                        {offer.title}
                      </h3>
                      <div className="mt-0.5 text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                        {offer.provider} · {offer.valueText}
                      </div>
                    </div>
                    <button
                      type="button"
                      aria-label={offer.starred ? "取消星标" : "星标收藏"}
                      onClick={() =>
                        void setOfferState(offer.id, {
                          trackStatus: offer.trackStatus,
                          starred: !offer.starred,
                          note: offer.note,
                        })
                      }
                      className="shrink-0 cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--mote-surface-subtle)]"
                      style={{ color: offer.starred ? "var(--mote-warning)" : "var(--mote-text-tertiary)" }}
                    >
                      <Star size={14} fill={offer.starred ? "currentColor" : "none"} />
                    </button>
                  </div>

                  {offer.howToClaim && (
                    <p
                      className="mt-2 line-clamp-3 text-[11px] leading-[17px]"
                      style={{ color: "var(--mote-text-secondary)" }}
                    >
                      {offer.howToClaim}
                    </p>
                  )}

                  {(offer.thresholds ?? []).length > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1">
                      {(offer.thresholds ?? []).slice(0, 4).map((th) => (
                        <span
                          key={th}
                          className="rounded-md px-1.5 py-0.5 text-[10px]"
                          style={{
                            backgroundColor: "var(--mote-surface-subtle)",
                            color: "var(--mote-text-secondary)",
                          }}
                        >
                          {th}
                        </span>
                      ))}
                    </div>
                  )}
                </div>

                <div
                  className="mt-3 flex flex-wrap items-center justify-between gap-1.5 border-t pt-2.5"
                  style={{ borderColor: "var(--mote-border)" }}
                >
                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      onClick={() => cycleTrack(offer, "claimed")}
                      className="cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors"
                      style={{
                        backgroundColor:
                          offer.trackStatus === "claimed"
                            ? "var(--mote-success-soft)"
                            : "var(--mote-surface-subtle)",
                        color:
                          offer.trackStatus === "claimed"
                            ? "var(--mote-success)"
                            : "var(--mote-text-secondary)",
                      }}
                    >
                      {offer.trackStatus === "claimed" ? "已领" : "标已领"}
                    </button>
                    <button
                      type="button"
                      onClick={() => cycleTrack(offer, "ignored")}
                      className="cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors hover:bg-[var(--mote-surface-subtle)]"
                      style={{ color: "var(--mote-text-tertiary)" }}
                    >
                      忽略
                    </button>
                    {offer.feedId === "manual" && (
                      <button
                        type="button"
                        aria-label="删除自定义羊毛"
                        onClick={() => void deleteCustomOffer(offer.id)}
                        className="cursor-pointer rounded-md p-1 hover:bg-[var(--mote-danger-soft)]"
                        style={{ color: "var(--mote-danger)" }}
                      >
                        <Trash2 size={12} />
                      </button>
                    )}
                  </div>

                  <div className="flex items-center gap-1">
                    <MoteButton
                      size="sm"
                      variant="ghost"
                      className="h-7 px-2 text-[11px]"
                      icon={<KeyRound size={12} />}
                      onClick={() => onCreateVaultKeyFromOffer(offer)}
                    >
                      领并存 Key
                    </MoteButton>
                    {offer.claimUrl && (
                      <MoteButton
                        size="sm"
                        variant="soft"
                        className="h-7 px-2 text-[11px]"
                        icon={<ExternalLink size={12} />}
                        onClick={() => handleOpenExternal(offer.claimUrl)}
                      >
                        去领
                      </MoteButton>
                    )}
                  </div>
                </div>
              </MoteCard>
            );
          })}
        </div>
      )}

      {/* 归属与上次校验页脚 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 px-1 text-[11px]"
        style={{ color: "var(--mote-text-tertiary)" }}
      >
        <span>
          情报源归属：
          <button
            type="button"
            className="cursor-pointer underline hover:opacity-80"
            onClick={() => handleOpenExternal(primaryFeed?.attributionUrl || "https://aihot.news/free-tokens")}
          >
            {primaryFeed?.name || "AIHOT · Token 羊毛清单"}
          </button>
          {primaryFeed?.sourceUpdated ? `（源站更新：${primaryFeed.sourceUpdated}）` : ""}
        </span>
        <span>
          上次本地校验：{formatShortTime(primaryFeed?.lastFetchedAt)}
          {primaryFeed?.lastError ? ` · 异常：${primaryFeed.lastError}` : ""}
        </span>
      </div>

      {/* 管理订阅源弹窗 */}
      <MoteDialogFrame
        open={feedsDialogOpen}
        onClose={() => setFeedsDialogOpen(false)}
        title="情报订阅源管理"
        subtitle="内置官方源遵守 gzip + ETag 304 与 60 分钟防刷冷却，你也可以新增自定义 Markdown / JSON 羊毛清单"
        size="md"
        fixedHeight="380px"
      >
        <div className="flex flex-col gap-3">
          <div className="flex max-h-[148px] flex-col gap-2 overflow-y-auto pr-0.5">
          {(snapshot?.feeds ?? []).map((f) => (
            <div
              key={f.id}
              className="flex items-center justify-between gap-2 rounded-[10px] p-2.5 text-xs"
              style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5 font-semibold">
                  <span className="truncate">{f.name}</span>
                  {f.builtIn && <MoteBadge tone="accent">内置</MoteBadge>}
                  <span className="font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    {f.itemCount} 项
                  </span>
                </div>
                <div className="mt-0.5 truncate font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                  {f.url}
                </div>
              </div>
              <div className="flex items-center gap-2">
                <MoteSwitch
                  checked={f.enabled}
                  ariaLabel={`开关订阅源 ${f.name}`}
                  onChange={(next) => void upsertFeed({ ...f, enabled: next })}
                />
                {!f.builtIn && (
                  <MoteButton size="sm" variant="danger" onClick={() => void deleteFeed(f.id)}>
                    删除
                  </MoteButton>
                )}
              </div>
            </div>
          ))}
          </div>
          <div className="flex flex-col gap-2 rounded-[10px] p-3" style={{ border: "1px solid var(--mote-border)" }}>
            <div className="text-xs font-semibold">添加自定义订阅源</div>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <MoteInput
                value={newFeedName}
                onChange={(e) => setNewFeedName(e.target.value)}
                placeholder="订阅源名称（如 团队内部公益站清单）"
              />
              <MoteSelect
                value={newFeedKind}
                onValueChange={(v) => setNewFeedKind(v as "custom_md" | "custom_json")}
                options={[
                  { value: "custom_md", label: "Markdown 羊毛清单" },
                  { value: "custom_json", label: "JSON 结构化清单" },
                ]}
              />
            </div>
            <div className="flex gap-2">
              <MoteInput
                value={newFeedUrl}
                onChange={(e) => setNewFeedUrl(e.target.value)}
                placeholder="https://example.com/free-tokens.md"
                className="flex-1"
              />
              <MoteButton variant="primary" size="sm" onClick={() => void handleAddFeed()}>
                添加
              </MoteButton>
            </div>
          </div>
        </div>
      </MoteDialogFrame>

      {/* 手动收藏一条羊毛弹窗 */}
      <MoteDialogFrame
        open={customOfferOpen}
        onClose={() => setCustomOfferOpen(false)}
        title="手动收藏羊毛情报"
        size="md"
        footer={
          <>
            <MoteButton size="sm" variant="secondary" onClick={() => setCustomOfferOpen(false)}>
              取消
            </MoteButton>
            <MoteButton size="sm" variant="primary" disabled={!offerTitle.trim()} onClick={() => void handleAddCustomOffer()}>
              保存收藏
            </MoteButton>
          </>
        }
      >
        <div className="flex flex-col gap-2.5">
          <MoteInput value={offerTitle} onChange={(e) => setOfferTitle(e.target.value)} placeholder="羊毛标题（必填）" />
          <div className="grid grid-cols-2 gap-2">
            <MoteInput value={offerProvider} onChange={(e) => setOfferProvider(e.target.value)} placeholder="提供方 / 站点名" />
            <MoteSelect
              value={offerCategory}
              onValueChange={(v) => setOfferCategory(v as OfferCategory)}
              options={[
                { value: "daily", label: "每日可领" },
                { value: "weekly", label: "每周可领" },
                { value: "monthly", label: "每月可领" },
                { value: "other", label: "新人/限免" },
              ]}
            />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <MoteInput value={offerValue} onChange={(e) => setOfferValue(e.target.value)} placeholder="额度/折价（如 ≈¥5 / 每日 100 积分）" />
            <MoteInput value={offerUrl} onChange={(e) => setOfferUrl(e.target.value)} placeholder="官方领取地址 https://..." />
          </div>
          <MoteInput value={offerHow} onChange={(e) => setOfferHow(e.target.value)} placeholder="领取说明或备注" />
        </div>
      </MoteDialogFrame>
    </div>
  );
};
