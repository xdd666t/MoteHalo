import React from "react";
import { ExternalLink, KeyRound, Star, Trash2 } from "lucide-react";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloDialogFrame,
  MoteHaloInput,
  MoteHaloSelect,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import {
  formatDeadlineCountdown,
  type FeedSource,
  type OfferCategory,
  type OfferItem,
  type TrackStatus,
} from "../types";

const CAT_LABELS: Record<OfferCategory, string> = {
  daily: "每日可领",
  weekly: "每周可领",
  monthly: "每月可领",
  other: "新人/限免",
};

export const RadarOfferCard: React.FC<{
  readonly offer: OfferItem;
  readonly onToggleStar: (o: OfferItem) => void;
  readonly onCycleTrack: (o: OfferItem, next: TrackStatus) => void;
  readonly onDeleteCustom: (id: string) => void;
  readonly onCreateVaultKey: (o: OfferItem) => void;
  readonly onOpenExternal: (url: string) => void;
}> = ({ offer, onToggleStar, onCycleTrack, onDeleteCustom, onCreateVaultKey, onOpenExternal }) => {
  const countdown = formatDeadlineCountdown(offer.deadlineAt);
  return (
    <MoteHaloCard className="flex flex-col justify-between p-3.5">
      <div>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <MoteHaloBadge tone={offer.category === "daily" ? "accent" : "neutral"}>
                {CAT_LABELS[offer.category] ?? "其他"}
              </MoteHaloBadge>
              {offer.cnyValue > 0 && <MoteHaloBadge tone="success">≈¥{offer.cnyValue}</MoteHaloBadge>}
              {offer.diffStatus === "new" && <MoteHaloBadge tone="purple">新增</MoteHaloBadge>}
              {offer.diffStatus === "changed" && <MoteHaloBadge tone="warning">变动</MoteHaloBadge>}
              {offer.expiringSoon && countdown && <MoteHaloBadge tone="danger">{countdown}</MoteHaloBadge>}
            </div>
            <h3 className="mt-2 line-clamp-2 text-[13px] font-semibold leading-5" style={{ color: "var(--motehalo-text-primary)" }}>
              {offer.title}
            </h3>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {offer.provider} · {offer.valueText}
            </div>
          </div>
          <button
            type="button"
            aria-label={offer.starred ? "取消星标" : "星标收藏"}
            onClick={() => onToggleStar(offer)}
            className="shrink-0 cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: offer.starred ? "var(--motehalo-warning)" : "var(--motehalo-text-tertiary)" }}
          >
            <Star size={14} fill={offer.starred ? "currentColor" : "none"} />
          </button>
        </div>

        {offer.howToClaim && (
          <p className="mt-2 line-clamp-3 text-[11px] leading-[17px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {offer.howToClaim}
          </p>
        )}

        {(offer.thresholds ?? []).length > 0 && (
          <div className="mt-2 flex flex-wrap gap-1">
            {(offer.thresholds ?? []).slice(0, 4).map((th) => (
              <span
                key={th}
                className="rounded-md px-1.5 py-0.5 text-[10px]"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
              >
                {th}
              </span>
            ))}
          </div>
        )}
      </div>

      <div className="mt-3 flex flex-wrap items-center justify-between gap-1.5 border-t pt-2.5" style={{ borderColor: "var(--motehalo-border)" }}>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => onCycleTrack(offer, "claimed")}
            className="cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors"
            style={{
              backgroundColor: offer.trackStatus === "claimed" ? "var(--motehalo-success-soft)" : "var(--motehalo-surface-subtle)",
              color: offer.trackStatus === "claimed" ? "var(--motehalo-success)" : "var(--motehalo-text-secondary)",
            }}
          >
            {offer.trackStatus === "claimed" ? "已领" : "标已领"}
          </button>
          <button
            type="button"
            onClick={() => onCycleTrack(offer, "ignored")}
            className="cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            忽略
          </button>
          {offer.feedId === "manual" && (
            <button
              type="button"
              aria-label="删除自定义羊毛"
              onClick={() => onDeleteCustom(offer.id)}
              className="cursor-pointer rounded-md p-1 hover:bg-[var(--motehalo-danger-soft)]"
              style={{ color: "var(--motehalo-danger)" }}
            >
              <Trash2 size={12} />
            </button>
          )}
        </div>

        <div className="flex items-center gap-1">
          <MoteHaloButton size="sm" variant="ghost" className="h-7 px-2 text-[11px]" icon={<KeyRound size={12} />} onClick={() => onCreateVaultKey(offer)}>
            领并存 Key
          </MoteHaloButton>
          {offer.claimUrl && (
            <MoteHaloButton size="sm" variant="soft" className="h-7 px-2 text-[11px]" icon={<ExternalLink size={12} />} onClick={() => onOpenExternal(offer.claimUrl)}>
              去领
            </MoteHaloButton>
          )}
        </div>
      </div>
    </MoteHaloCard>
  );
};

export const RadarFeedsDialog: React.FC<{
  readonly open: boolean;
  readonly feeds: readonly FeedSource[];
  readonly newFeedName: string;
  readonly newFeedUrl: string;
  readonly newFeedKind: "custom_md" | "custom_json";
  readonly onClose: () => void;
  readonly onChangeName: (v: string) => void;
  readonly onChangeUrl: (v: string) => void;
  readonly onChangeKind: (v: "custom_md" | "custom_json") => void;
  readonly onToggleFeed: (f: FeedSource, enabled: boolean) => void;
  readonly onDeleteFeed: (id: string) => void;
  readonly onAddFeed: () => void;
}> = ({ open, feeds, newFeedName, newFeedUrl, newFeedKind, onClose, onChangeName, onChangeUrl, onChangeKind, onToggleFeed, onDeleteFeed, onAddFeed }) => (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title="情报订阅源管理"
    subtitle="内置官方源遵守 gzip + ETag 304 与 60 分钟防刷冷却，你也可以新增自定义 Markdown / JSON 羊毛清单"
    size="md"
    fixedHeight="380px"
  >
    <div className="flex flex-col gap-3">
      <div className="flex max-h-[148px] flex-col gap-2 overflow-y-auto pr-0.5">
        {feeds.map((f) => (
          <div key={f.id} className="flex items-center justify-between gap-2 rounded-[10px] p-2.5 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 font-semibold">
                <span className="truncate">{f.name}</span>
                {f.builtIn && <MoteHaloBadge tone="accent">内置</MoteHaloBadge>}
                <span className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{f.itemCount} 项</span>
              </div>
              <div className="mt-0.5 truncate font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{f.url}</div>
            </div>
            <div className="flex items-center gap-2">
              <MoteHaloSwitch checked={f.enabled} ariaLabel={`开关订阅源 ${f.name}`} onChange={(next) => onToggleFeed(f, next)} />
              {!f.builtIn && <MoteHaloButton size="sm" variant="danger" onClick={() => onDeleteFeed(f.id)}>删除</MoteHaloButton>}
            </div>
          </div>
        ))}
      </div>
      <div className="flex flex-col gap-2 rounded-[10px] p-3" style={{ border: "1px solid var(--motehalo-border)" }}>
        <div className="text-xs font-semibold">添加自定义订阅源</div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <MoteHaloInput value={newFeedName} onChange={(e) => onChangeName(e.target.value)} placeholder="订阅源名称（如 团队内部公益站清单）" />
          <MoteHaloSelect
            value={newFeedKind}
            onValueChange={(v) => onChangeKind(v as "custom_md" | "custom_json")}
            options={[
              { value: "custom_md", label: "Markdown 羊毛清单" },
              { value: "custom_json", label: "JSON 结构化清单" },
            ]}
          />
        </div>
        <div className="flex gap-2">
          <MoteHaloInput value={newFeedUrl} onChange={(e) => onChangeUrl(e.target.value)} placeholder="https://example.com/free-tokens.md" className="flex-1" />
          <MoteHaloButton variant="primary" size="sm" onClick={onAddFeed}>添加</MoteHaloButton>
        </div>
      </div>
    </div>
  </MoteHaloDialogFrame>
);

export const RadarCustomOfferDialog: React.FC<{
  readonly open: boolean;
  readonly offerTitle: string;
  readonly offerProvider: string;
  readonly offerCategory: OfferCategory;
  readonly offerValue: string;
  readonly offerUrl: string;
  readonly offerHow: string;
  readonly onClose: () => void;
  readonly onChangeTitle: (v: string) => void;
  readonly onChangeProvider: (v: string) => void;
  readonly onChangeCategory: (v: OfferCategory) => void;
  readonly onChangeValue: (v: string) => void;
  readonly onChangeUrl: (v: string) => void;
  readonly onChangeHow: (v: string) => void;
  readonly onSave: () => void;
}> = ({ open, offerTitle, offerProvider, offerCategory, offerValue, offerUrl, offerHow, onClose, onChangeTitle, onChangeProvider, onChangeCategory, onChangeValue, onChangeUrl, onChangeHow, onSave }) => (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title="手动收藏羊毛情报"
    size="md"
    footer={
      <>
        <MoteHaloButton size="sm" variant="secondary" onClick={onClose}>取消</MoteHaloButton>
        <MoteHaloButton size="sm" variant="primary" disabled={!offerTitle.trim()} onClick={onSave}>保存收藏</MoteHaloButton>
      </>
    }
  >
    <div className="flex flex-col gap-2.5">
      <MoteHaloInput value={offerTitle} onChange={(e) => onChangeTitle(e.target.value)} placeholder="羊毛标题（必填）" />
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={offerProvider} onChange={(e) => onChangeProvider(e.target.value)} placeholder="提供方 / 站点名" />
        <MoteHaloSelect
          value={offerCategory}
          onValueChange={(v) => onChangeCategory(v as OfferCategory)}
          options={[
            { value: "daily", label: "每日可领" },
            { value: "weekly", label: "每周可领" },
            { value: "monthly", label: "每月可领" },
            { value: "other", label: "新人/限免" },
          ]}
        />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={offerValue} onChange={(e) => onChangeValue(e.target.value)} placeholder="额度/折价（如 ≈¥5 / 每日 100 积分）" />
        <MoteHaloInput value={offerUrl} onChange={(e) => onChangeUrl(e.target.value)} placeholder="官方领取地址 https://..." />
      </div>
      <MoteHaloInput value={offerHow} onChange={(e) => onChangeHow(e.target.value)} placeholder="领取说明或备注" />
    </div>
  </MoteHaloDialogFrame>
);
