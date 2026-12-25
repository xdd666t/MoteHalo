import "./locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Clock, FolderOpen, KeyRound, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloInput,
  MoteHaloProgressBar,
  MoteHaloSwitch,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import {
  formatLiveQuotaTooltip,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  useAIStore,
  type PlatformAutoGuardRenderContext,
  type PlatformImportRenderContext,
  type PlatformMetaEditorContext,
  type PlatformOverviewBodyContext,
  type PlatformSettingsRenderContext,
} from "@motehalo/ai-sdk";
import { AutoGuardNumberField } from "@motehalo/ai-workbench";
import {
  codexPlanLabel,
  getCodexSubscriptionInfo,
  getCodexWindowLabels,
  getEffectiveCodexQuota,
  isCodexPaidAccountActive,
} from "./codexHelpers";
import { CodexApiKeyFormOAuthField } from "./components/CodexApiKeyOAuthBinder";
import type { CodexPayload, CodexQuota, CodexSettings } from "./types";

const MiniQuotaCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly tooltip?: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, tooltip, compact = false }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger-text)"
      : tone === "warning"
        ? "var(--motehalo-warning-text)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      title={tooltip}
      className={
        compact
          ? "flex flex-col gap-1 rounded-[7px] px-2 py-1"
          : "flex flex-col gap-1 rounded-[8px] px-2.5 py-1.5"
      }
      style={{
        backgroundColor: compact ? "var(--motehalo-surface-subtle)" : "var(--motehalo-surface)",
      }}
    >
      <div
        className={`flex items-center justify-between gap-1 ${compact ? "text-[10px]" : "text-[11px]"}`}
      >
        <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
          {label}
        </span>
        <span className="font-mono font-bold tabular-nums" style={{ color }}>
          {pct}%
        </span>
      </div>
      <MoteHaloProgressBar percent={pct} tone={tone} height={3} />
      <div
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <Clock size={compact ? 8 : 9} className="shrink-0 opacity-75" />
        <span className="truncate">{hint}</span>
      </div>
    </div>
  );
};

export const ActiveCodexSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CodexPayload, CodexQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const isApiKey = p.authMode === "apikey";
  const plan = codexPlanLabel(account);
  const eff = getEffectiveCodexQuota(account.quota, nowMs);
  const winLabels = getCodexWindowLabels(account.quota, nowMs);
  const subInfo = !isApiKey
    ? getCodexSubscriptionInfo(p.subscriptionActiveUntil, nowMs, isCodexPaidAccountActive(account))
    : null;
  const subBadgeTone =
    subInfo?.tone === "expired"
      ? "danger"
      : subInfo?.tone === "stale"
        ? "neutral"
        : subInfo?.tone === "warning"
          ? "warning"
          : "success";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(account.identity || account.displayName, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          {subInfo && (
            <span title={t("codex:overview.subValidUntil", { date: subInfo.dateText })}>
              <MoteHaloBadge tone={subBadgeTone}>{subInfo.badgeLabel}</MoteHaloBadge>
            </span>
          )}
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {isApiKey ? (
        <div className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          API Key · {p.apiKeyMasked || "sk-••••"}
        </div>
      ) : eff ? (
        <div className={eff.hourly && eff.weekly ? "grid grid-cols-2 gap-2" : "grid grid-cols-1 gap-2"}>
          {eff.hourly && (
            <MiniQuotaCell
              label={winLabels.hourlyFull}
              pct={eff.hourly.percentage}
              hint={eff.hourly.resetLabel}
              tooltip={formatLiveQuotaTooltip(eff.hourly.live)}
            />
          )}
          {eff.weekly && (
            <MiniQuotaCell
              label={winLabels.weeklyFull}
              pct={eff.weekly.percentage}
              hint={eff.weekly.resetLabel}
              tooltip={formatLiveQuotaTooltip(eff.weekly.live)}
            />
          )}
        </div>
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingCodexBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CodexPayload, CodexQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const eff = getEffectiveCodexQuota(account.quota, nowMs);
  const winLabels = getCodexWindowLabels(account.quota, nowMs);
  const plan = codexPlanLabel(account);
  const subInfo =
    p.authMode !== "apikey"
      ? getCodexSubscriptionInfo(p.subscriptionActiveUntil, nowMs, isCodexPaidAccountActive(account))
      : null;
  const subBadgeTone =
    subInfo?.tone === "expired"
      ? "danger"
      : subInfo?.tone === "stale"
        ? "neutral"
        : subInfo?.tone === "warning"
          ? "warning"
          : "success";

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.identity || account.displayName, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("codex:overview.refreshingQuota")}
              aria-label={t("codex:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {subInfo && (
            <span title={t("codex:overview.subValidUntil", { date: subInfo.dateText })}>
              <MoteHaloBadge tone={subBadgeTone}>{subInfo.badgeLabel}</MoteHaloBadge>
            </span>
          )}
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {eff ? (
        <div className={eff.hourly && eff.weekly ? "grid grid-cols-2 gap-1.5" : "grid grid-cols-1 gap-1.5"}>
          {eff.hourly && (
            <MiniQuotaCell
              label={winLabels.hourlyShort}
              pct={eff.hourly.percentage}
              hint={eff.hourly.resetLabel}
              tooltip={formatLiveQuotaTooltip(eff.hourly.live)}
              compact
            />
          )}
          {eff.weekly && (
            <MiniQuotaCell
              label={winLabels.weeklyShort}
              pct={eff.weekly.percentage}
              hint={eff.weekly.resetLabel}
              tooltip={formatLiveQuotaTooltip(eff.weekly.live)}
              compact
            />
          )}
        </div>
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {p.authMode === "apikey" ? `API Key ${p.apiKeyMasked || ""}` : t("codex:overview.pendingRefreshQuota")}
        </div>
      )}
    </>
  );
};

export const CodexAutoGuardSection: React.FC<{
  readonly ctx: PlatformAutoGuardRenderContext<CodexSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const autoSwitch = ctx.settings.autoSwitch;
  const primaryThreshold = autoSwitch?.primaryThreshold ?? 15;
  const secondaryThreshold = autoSwitch?.secondaryThreshold ?? 10;

  const patchDebounced = (patch: Record<string, unknown>) => {
    if (ctx.onPatchDebounced) {
      ctx.onPatchDebounced(patch);
      return;
    }
    void ctx.onSave({
      ...ctx.settings,
      autoSwitch: {
        alertEnabled: true,
        autoSwitchEnabled: false,
        primaryThreshold,
        secondaryThreshold,
        scopeMode: "all",
        ...(autoSwitch ?? {}),
        ...patch,
      },
    });
  };

  return (
    <div className="grid grid-cols-2 gap-2.5" data-testid="codex-autoguard-thresholds">
      <AutoGuardNumberField
        label={t("codex:overview.primaryThresholdLabel")}
        value={primaryThreshold}
        min={1}
        max={90}
        onChange={(v) => patchDebounced({ primaryThreshold: v })}
      />
      <AutoGuardNumberField
        label={t("codex:overview.secondaryThresholdLabel")}
        value={secondaryThreshold}
        min={1}
        max={90}
        onChange={(v) => patchDebounced({ secondaryThreshold: v })}
      />
    </div>
  );
};

export const CodexLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<CodexSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const s = ctx.settings ?? {};
  const ua = typeof navigator !== "undefined" ? navigator.userAgent : "";
  const isMac = /Mac|Darwin/i.test(ua);
  const isLinux = /Linux/i.test(ua) && !/Android/i.test(ua);
  const isUnixDesktop = isMac || isLinux;
  const appPathHint = isMac
    ? t("codex:overview.appPathMac")
    : isLinux
      ? t("codex:overview.appPathLinux")
      : t("codex:overview.appPathWin");
  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {isUnixDesktop ? t("codex:overview.linkageTitleUnix") : t("codex:overview.linkageTitleWin")}
      </div>
      {!isUnixDesktop && (
        <>
          <div className="flex items-center justify-between gap-3">
            <div>
              <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:overview.syncWslLabel")}
              </div>
              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:overview.syncWslHint")}
              </div>
            </div>
            <MoteHaloSwitch
              checked={Boolean(s.syncWsl)}
              onChange={(v) => ctx.onChange({ ...s, syncWsl: v })}
              ariaLabel={t("codex:overview.syncWslAria")}
            />
          </div>
          <div className="flex items-center gap-1.5">
            <MoteHaloInput
              value={s.wslConfigDir ?? ""}
              onChange={(e) => ctx.onChange({ ...s, wslConfigDir: e.target.value })}
              placeholder="\\wsl$\Ubuntu\home\yourname\.codex"
            />
            {ctx.onPickDirectory && (
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<FolderOpen size={12} />}
                onClick={() =>
                  void ctx.onPickDirectory?.(t("codex:overview.pickWslDirTitle")).then((p) => {
                    if (p) ctx.onChange({ ...s, wslConfigDir: p });
                  })
                }
              >
                {t("codex:overview.dirBtn")}
              </MoteHaloButton>
            )}
          </div>
        </>
      )}

      <div
        className={`flex items-center justify-between gap-3 ${isUnixDesktop ? "" : "pt-2"}`}
        style={isUnixDesktop ? undefined : { borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:overview.restartAppLabel")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {appPathHint}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.restartAppOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, restartAppOnSwitch: v })}
          ariaLabel={t("codex:overview.restartAppLabel")}
        />
      </div>
      <div className="flex items-center gap-1.5">
        <MoteHaloInput
          value={s.specifiedAppPath ?? ""}
          onChange={(e) => ctx.onChange({ ...s, specifiedAppPath: e.target.value })}
          placeholder={t("codex:overview.specifiedAppPlaceholder")}
        />
        {ctx.onPickClientExe && (
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<FolderOpen size={12} />}
            onClick={() =>
              void ctx.onPickClientExe?.(t("codex:overview.linkedAppDialogTitle")).then((p) => {
                if (p) ctx.onChange({ ...s, specifiedAppPath: p });
              })
            }
          >
            {t("codex:overview.selectBtn")}
          </MoteHaloButton>
        )}
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:overview.syncOpenCodeLabel")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:overview.syncOpenCodeHint")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncOpenCodeOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncOpenCodeOnSwitch: v })}
          ariaLabel={t("codex:overview.syncOpenCodeAria")}
        />
      </div>

      {Boolean(s.syncOpenCodeOnSwitch) && (
        <div className="flex items-center justify-between gap-3 pl-3">
          <div>
            <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("codex:overview.restartOpenCodeLabel")}
            </div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("codex:overview.restartOpenCodeHint")}
            </div>
          </div>
          <MoteHaloSwitch
            checked={Boolean(s.restartOpenCodeOnSwitch)}
            onChange={(v) => ctx.onChange({ ...s, restartOpenCodeOnSwitch: v })}
            ariaLabel={t("codex:overview.restartOpenCodeAria")}
          />
        </div>
      )}

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:overview.syncOpenClawLabel")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:overview.syncOpenClawHint")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncOpenClawOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncOpenClawOnSwitch: v })}
          ariaLabel={t("codex:overview.syncOpenClawAria")}
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:overview.syncHermesLabel")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:overview.syncHermesHint")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncHermesOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncHermesOnSwitch: v })}
          ariaLabel={t("codex:overview.syncHermesAria")}
        />
      </div>
    </div>
  );
};

export const CodexApiKeyImportForm: React.FC<{
  readonly ctx: PlatformImportRenderContext;
}> = ({ ctx }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const loadOverview = useAIStore((s) => s.loadOverview);
  const [name, setName] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [model, setModel] = useState("");
  const [boundOAuthAccountId, setBoundOAuthAccountId] = useState("");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);

  const handleSubmit = async () => {
    if (!apiKey.trim()) return;
    setBusy(true);
    try {
      await env.backend.call("codex.upsertApiKey", {
        name: name.trim(),
        apiKey: apiKey.trim(),
        baseUrl: baseUrl.trim(),
        model: model.trim(),
        notes: notes.trim(),
        boundOAuthAccountId: baseUrl.trim() ? boundOAuthAccountId.trim() : "",
      });
      await Promise.all([loadPlatform("codex"), loadOverview()]);
      showMoteHaloToast(t("codex:overview.apiKeySaved"));
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:overview.apiKeySaveFailed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-center gap-1.5 text-xs font-semibold">
        <KeyRound size={13} style={{ color: "var(--motehalo-accent-text)" }} />
        {t("codex:overview.apiKeyFormTitle")}
      </div>
      <div className="grid grid-cols-2 gap-2">
        <MoteHaloInput
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={t("codex:overview.apiKeyNamePlaceholder")}
        />
        <MoteHaloInput
          type="password"
          value={apiKey}
          onChange={(e) => setApiKey(e.target.value)}
          placeholder="sk-..."
        />
        <MoteHaloInput
          value={baseUrl}
          onChange={(e) => setBaseUrl(e.target.value)}
          placeholder={t("codex:overview.apiKeyBaseUrlPlaceholder")}
        />
        <MoteHaloInput
          value={model}
          onChange={(e) => setModel(e.target.value)}
          placeholder={t("codex:overview.apiKeyModelPlaceholder")}
        />
      </div>
      {baseUrl.trim() && (
        <CodexApiKeyFormOAuthField
          value={boundOAuthAccountId}
          onChange={setBoundOAuthAccountId}
        />
      )}
      <MoteHaloInput
        value={notes}
        onChange={(e) => setNotes(e.target.value)}
        placeholder={t("codex:overview.apiKeyNotesPlaceholder")}
      />
      <div className="flex justify-end">
        <MoteHaloButton
          size="sm"
          variant="primary"
          disabled={busy || !apiKey.trim()}
          icon={<KeyRound size={12} />}
          onClick={() => void handleSubmit()}
        >
          {t("codex:overview.apiKeySaveBtn")}
        </MoteHaloButton>
      </div>
    </div>
  );
};

export const CodexApiKeyMetaExtra: React.FC<{
  readonly ctx: PlatformMetaEditorContext<CodexPayload, CodexQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const { account, notes, registerSubmit } = ctx;
  const p = account.payload ?? {};
  const isApiKey = p.authMode === "apikey";

  const [name, setName] = useState(account.displayName || account.identity || "");
  const [apiKey, setApiKey] = useState("");
  const [baseUrl, setBaseUrl] = useState(p.apiBaseUrl || "");
  const [model, setModel] = useState(p.apiModel || "");
  const [boundOAuthAccountId, setBoundOAuthAccountId] = useState(p.boundOAuthAccountId || "");

  useEffect(() => {
    setName(account.displayName || account.identity || "");
    setApiKey("");
    setBaseUrl(p.apiBaseUrl || "");
    setModel(p.apiModel || "");
    setBoundOAuthAccountId(p.boundOAuthAccountId || "");
  }, [account.id]);

  useEffect(() => {
    if (!isApiKey) {
      registerSubmit(null);
      return;
    }
    registerSubmit(async () => {
      try {
        await env.backend.call("codex.upsertApiKey", {
          id: account.id,
          name: name.trim(),
          apiKey: apiKey.trim(),
          baseUrl: baseUrl.trim(),
          model: model.trim(),
          notes: notes.trim(),
          boundOAuthAccountId: baseUrl.trim() ? boundOAuthAccountId.trim() : "",
        });
        await loadPlatform("codex");
        return true;
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : t("codex:overview.apiKeySaveCodexFailed"));
        return false;
      }
    });
    return () => registerSubmit(null);
  }, [isApiKey, account.id, name, apiKey, baseUrl, model, boundOAuthAccountId, notes, env.backend, loadPlatform, registerSubmit]);

  if (!isApiKey) return null;

  return (
    <>
      <div>
        <label
          className="mb-1 block text-[11px] font-medium"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {t("codex:overview.metaName")}
        </label>
        <MoteHaloInput value={name} onChange={(e) => setName(e.target.value)} />
      </div>
      <div>
        <label
          className="mb-1 block text-[11px] font-medium"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {t("codex:overview.metaNewKey")}
        </label>
        <MoteHaloInput
          type="password"
          value={apiKey}
          onChange={(e) => setApiKey(e.target.value)}
          placeholder={t("codex:overview.metaNewKeyPlaceholder")}
        />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <div>
          <label
            className="mb-1 block text-[11px] font-medium"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            Base URL
          </label>
          <MoteHaloInput
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
            placeholder="https://api.openai.com/v1"
          />
        </div>
        <div>
          <label
            className="mb-1 block text-[11px] font-medium"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {t("codex:overview.metaDefaultModel")}
          </label>
          <MoteHaloInput
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder="gpt-5-codex"
          />
        </div>
      </div>
      {baseUrl.trim() && (
        <CodexApiKeyFormOAuthField
          value={boundOAuthAccountId}
          onChange={setBoundOAuthAccountId}
        />
      )}
    </>
  );
};
