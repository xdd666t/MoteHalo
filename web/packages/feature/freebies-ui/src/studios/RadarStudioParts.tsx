import "../locales/zh-CN";
import React from "react";
import { ExternalLink, KeyRound, Star, Trash2 } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
  formatCnyValue,
  formatDeadlineCountdown,
  type FeedSource,
  type OfferCategory,
  type OfferItem,
  type TrackStatus,
} from "../types";

const CAT_LABEL_KEYS: Record<OfferCategory, string> = {
  daily: "freebies:radar.catDaily",
  weekly: "freebies:radar.catWeekly",
  monthly: "freebies:radar.catMonthly",
  other: "freebies:radar.catOther",
};

export const RadarOfferCard: React.FC<{
  readonly offer: OfferItem;
  readonly onToggleStar: (o: OfferItem) => void;
  readonly onCycleTrack: (o: OfferItem, next: TrackStatus) => void;
  readonly onDeleteCustom: (id: string) => void;
  readonly onCreateVaultKey: (o: OfferItem) => void;
  readonly onOpenExternal: (url: string) => void;
}> = ({ offer, onToggleStar, onCycleTrack, onDeleteCustom, onCreateVaultKey, onOpenExternal }) => {
  useAppLocale();
  const countdown = formatDeadlineCountdown(offer.deadlineAt);
  return (
    <MoteHaloCard className="flex flex-col justify-between p-3.5">
      <div>
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <MoteHaloBadge tone={offer.category === "daily" ? "accent" : "neutral"}>
                {t(CAT_LABEL_KEYS[offer.category] ?? "freebies:radar.catFallback")}
              </MoteHaloBadge>
              {offer.cnyValue > 0 && <MoteHaloBadge tone="success">≈¥{formatCnyValue(offer.cnyValue)}</MoteHaloBadge>}
              {offer.diffStatus === "new" && <MoteHaloBadge tone="purple">{t("freebies:radar.diffNew")}</MoteHaloBadge>}
              {offer.diffStatus === "changed" && <MoteHaloBadge tone="warning">{t("freebies:radar.diffChanged")}</MoteHaloBadge>}
              {offer.expiringSoon && countdown && <MoteHaloBadge tone="danger">{countdown}</MoteHaloBadge>}
            </div>
            <h3
              title={offer.title}
              className="mt-2 line-clamp-2 break-words text-[13px] font-semibold leading-5 [overflow-wrap:anywhere]"
              style={{ color: "var(--motehalo-text-primary)" }}
            >
              {offer.title}
            </h3>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {offer.provider} · {offer.valueText}
            </div>
          </div>
          <button
            type="button"
            aria-label={t(offer.starred ? "freebies:radar.unstarAria" : "freebies:radar.starAria")}
            onClick={() => onToggleStar(offer)}
            className="shrink-0 cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: offer.starred ? "var(--motehalo-warning-text)" : "var(--motehalo-text-tertiary)" }}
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
            className="inline-flex h-6 cursor-pointer items-center justify-center rounded-md px-2 text-[11px] font-medium whitespace-nowrap transition-colors"
            style={{
              backgroundColor: offer.trackStatus === "claimed" ? "var(--motehalo-success-soft)" : "var(--motehalo-surface-subtle)",
              color: offer.trackStatus === "claimed" ? "var(--motehalo-success-text)" : "var(--motehalo-text-secondary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {t(offer.trackStatus === "claimed" ? "freebies:radar.claimed" : "freebies:radar.markClaimed")}
          </button>
          <button
            type="button"
            onClick={() => onCycleTrack(offer, "ignored")}
            className="inline-flex h-6 cursor-pointer items-center justify-center rounded-md px-2 text-[11px] font-medium whitespace-nowrap transition-colors hover:bg-[var(--motehalo-surface-hover)]"
            style={{
              backgroundColor: offer.trackStatus === "ignored" ? "var(--motehalo-surface-hover)" : "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-secondary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {t("freebies:radar.ignore")}
          </button>
          {offer.feedId === "manual" && (
            <button
              type="button"
              aria-label={t("freebies:radar.deleteCustomAria")}
              onClick={() => onDeleteCustom(offer.id)}
              className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-md hover:bg-[var(--motehalo-danger-soft)]"
              style={{ color: "var(--motehalo-danger-text)" }}
            >
              <Trash2 size={12} />
            </button>
          )}
        </div>

        <div className="flex items-center gap-1">
          <MoteHaloButton size="sm" variant="secondary" className="h-6 px-2 text-[11px]" icon={<KeyRound size={12} />} onClick={() => onCreateVaultKey(offer)}>
            {t("freebies:radar.claimAndSave")}
          </MoteHaloButton>
          {offer.claimUrl && (
            <MoteHaloButton size="sm" variant="soft" className="h-6 px-2 text-[11px]" icon={<ExternalLink size={12} />} onClick={() => onOpenExternal(offer.claimUrl)}>
              {t("freebies:radar.openClaim")}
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
}> = ({ open, feeds, newFeedName, newFeedUrl, newFeedKind, onClose, onChangeName, onChangeUrl, onChangeKind, onToggleFeed, onDeleteFeed, onAddFeed }) => {
  useAppLocale();
  return (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={t("freebies:radar.feedsTitle")}
    subtitle={t("freebies:radar.feedsSubtitle")}
    size="md"
    fixedHeight="380px"
  >
    <div className="flex flex-col gap-3">
      <div className="flex max-h-[148px] flex-col gap-2 overflow-y-auto pr-0.5">
        {feeds.map((f) => (
          <div key={f.id} className="flex items-center justify-between gap-2 rounded-[10px] p-2.5 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            <div className="min-w-0 flex-1">
              <div className="flex min-w-0 items-center gap-1.5 font-semibold">
                <span className="min-w-0 truncate" title={f.name}>{f.name}</span>
                {f.builtIn && <MoteHaloBadge tone="accent" className="shrink-0 whitespace-nowrap">{t("freebies:radar.builtInBadge")}</MoteHaloBadge>}
                <span className="shrink-0 whitespace-nowrap font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t("freebies:radar.itemCount", { count: f.itemCount })}
                </span>
              </div>
              <div className="mt-0.5 truncate font-mono text-[11px]" title={f.url} style={{ color: "var(--motehalo-text-tertiary)" }}>{f.url}</div>
              {f.lastError && (
                <div
                  data-testid={`radar-feed-error-${f.id}`}
                  title={f.lastError}
                  className="mt-1 line-clamp-2 break-words rounded-[6px] px-1.5 py-0.5 text-[11px] leading-4"
                  style={{
                    backgroundColor: "var(--motehalo-danger-soft)",
                    color: "var(--motehalo-danger-text)",
                  }}
                >
                  {f.lastError}
                </div>
              )}
            </div>
            <div className="flex items-center gap-2">
              <MoteHaloSwitch checked={f.enabled} ariaLabel={t("freebies:radar.toggleFeedAria", { name: f.name })} onChange={(next) => onToggleFeed(f, next)} />
              {!f.builtIn && <MoteHaloButton size="sm" variant="danger" onClick={() => onDeleteFeed(f.id)}>{t("freebies:radar.delete")}</MoteHaloButton>}
            </div>
          </div>
        ))}
      </div>
      <div className="flex flex-col gap-2 rounded-[10px] p-3" style={{ border: "1px solid var(--motehalo-border)" }}>
        <div className="text-xs font-semibold">{t("freebies:radar.addFeedTitle")}</div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <MoteHaloInput value={newFeedName} onChange={(e) => onChangeName(e.target.value)} placeholder={t("freebies:radar.feedNamePlaceholder")} />
          <MoteHaloSelect
            value={newFeedKind}
            onValueChange={(v) => onChangeKind(v as "custom_md" | "custom_json")}
            options={[
              { value: "custom_md", label: t("freebies:radar.kindMd") },
              { value: "custom_json", label: t("freebies:radar.kindJson") },
            ]}
          />
        </div>
        <div className="flex gap-2">
          <MoteHaloInput value={newFeedUrl} onChange={(e) => onChangeUrl(e.target.value)} placeholder="https://example.com/free-tokens.md" className="flex-1" />
          <MoteHaloButton variant="primary" size="sm" onClick={onAddFeed}>{t("freebies:radar.add")}</MoteHaloButton>
        </div>
      </div>
    </div>
  </MoteHaloDialogFrame>
  );
};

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
}> = ({ open, offerTitle, offerProvider, offerCategory, offerValue, offerUrl, offerHow, onClose, onChangeTitle, onChangeProvider, onChangeCategory, onChangeValue, onChangeUrl, onChangeHow, onSave }) => {
  useAppLocale();
  return (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={t("freebies:radar.customOfferTitle")}
    size="md"
    footer={
      <>
        <MoteHaloButton size="sm" variant="secondary" onClick={onClose}>{t("freebies:radar.cancel")}</MoteHaloButton>
        <MoteHaloButton size="sm" variant="primary" disabled={!offerTitle.trim()} onClick={onSave}>{t("freebies:radar.saveOffer")}</MoteHaloButton>
      </>
    }
  >
    <div className="flex flex-col gap-2.5">
      <MoteHaloInput value={offerTitle} onChange={(e) => onChangeTitle(e.target.value)} placeholder={t("freebies:radar.offerTitlePlaceholder")} />
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={offerProvider} onChange={(e) => onChangeProvider(e.target.value)} placeholder={t("freebies:radar.offerProviderPlaceholder")} />
        <MoteHaloSelect
          value={offerCategory}
          onValueChange={(v) => onChangeCategory(v as OfferCategory)}
          options={[
            { value: "daily", label: t("freebies:radar.catDaily") },
            { value: "weekly", label: t("freebies:radar.catWeekly") },
            { value: "monthly", label: t("freebies:radar.catMonthly") },
            { value: "other", label: t("freebies:radar.catOther") },
          ]}
        />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput value={offerValue} onChange={(e) => onChangeValue(e.target.value)} placeholder={t("freebies:radar.offerValuePlaceholder")} />
        <MoteHaloInput value={offerUrl} onChange={(e) => onChangeUrl(e.target.value)} placeholder={t("freebies:radar.offerUrlPlaceholder")} />
      </div>
      <MoteHaloInput value={offerHow} onChange={(e) => onChangeHow(e.target.value)} placeholder={t("freebies:radar.offerHowPlaceholder")} />
    </div>
  </MoteHaloDialogFrame>
  );
};
