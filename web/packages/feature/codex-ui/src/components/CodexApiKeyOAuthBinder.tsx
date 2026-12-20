import "../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  useOptionalAIStoreApi,
  type SwitchProgressStep,
} from "@motehalo/ai-sdk";
import type { CodexSettings } from "../types";
import {
  CodexOAuthBindingPicker,
  CodexOAuthBindingRow,
  buildCodexOAuthCandidates,
} from "./CodexOAuthBindingPicker";

function useCodexOAuthCandidatesFromStore(ensureLoaded = false) {
  const storeApi = useOptionalAIStoreApi();
  const [snapVersion, setSnapVersion] = useState(0);

  React.useEffect(() => {
    if (!storeApi) return;
    return storeApi.subscribe(() => setSnapVersion((v) => v + 1));
  }, [storeApi]);

  React.useEffect(() => {
    if (!ensureLoaded || !storeApi) return;
    if (!storeApi.getState().platforms["codex"]) {
      void storeApi.getState().loadPlatform("codex");
    }
  }, [ensureLoaded, storeApi]);

  return useMemo(() => {
    void snapVersion;
    const snap = storeApi?.getState().platforms["codex"];
    const accounts = snap?.accounts ?? [];
    const settings = (snap?.platformSettings ?? {}) as CodexSettings;
    return {
      candidates: buildCodexOAuthCandidates(accounts),
      restartAppOnSwitch: settings.restartAppOnSwitch ?? true,
      storeApi,
    };
  }, [storeApi, snapVersion]);
}

function buildHotApplySteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "prepare", title: t("codex:binder.stepPrepare"), status: "running", detail: t("codex:binder.stepPrepareDetail") },
    { key: "stop_client", title: t("codex:binder.stepStop"), status: rest },
    { key: "write_creds", title: t("codex:binder.stepWrite"), status: "pending" },
    { key: "cooldown", title: t("codex:binder.stepCooldown"), status: rest },
    { key: "launch_client", title: t("codex:binder.stepLaunch"), status: rest },
    { key: "verify", title: t("codex:binder.stepVerify"), status: "pending" },
  ];
}

export const CodexApiKeyCardOAuthBinder: React.FC<{
  readonly accountId: string;
  readonly accountLabel: string;
  readonly boundOAuthAccountId?: string;
  readonly isActive: boolean;
  readonly privacyMode: boolean;
}> = ({ accountId, accountLabel, boundOAuthAccountId, isActive, privacyMode }) => {
  useAppLocale();
  const env = useAppEnvironment();
  // @ephemeral-state: 中转站 API Key 卡片上的 OAuth 绑定弹窗开关与提交中状态
  const [pickerOpen, setPickerOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const { candidates, restartAppOnSwitch, storeApi } = useCodexOAuthCandidatesFromStore(pickerOpen);

  const boundCandidate = useMemo(
    () => (boundOAuthAccountId ? candidates.find((c) => c.accountId === boundOAuthAccountId) : undefined),
    [boundOAuthAccountId, candidates],
  );
  const status: "healthy" | "warning" | "missing" | "unbound" = !boundOAuthAccountId
    ? "unbound"
    : !boundCandidate
      ? "missing"
      : boundCandidate.eligible
        ? "healthy"
        : "warning";

  const applyBinding = async (nextOAuthId: string) => {
    setBusy(true);
    const hotTrack = isActive && Boolean(storeApi);
    const taskId = hotTrack
      ? `codex_apikey_bind_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`
      : undefined;
    if (hotTrack && taskId && storeApi) {
      storeApi.getState().beginCustomSwitchSession({
        taskId,
        platform: "codex",
        platformLabel: "Codex",
        accountId,
        accountLabel,
        steps: buildHotApplySteps(restartAppOnSwitch),
        customTitles: {
          running: t("codex:binder.titleRunning"),
          completed: t("codex:binder.titleCompleted"),
          completedWarning: t("codex:binder.titleCompletedWarn"),
          failed: t("codex:binder.titleFailed"),
          minimizedRunning: t("codex:binder.titleMinRunning"),
          minimizedCompleted: t("codex:binder.titleMinCompleted"),
          minimizedFailed: t("codex:binder.titleMinFailed"),
        },
        customRetry: () => {
          void applyBinding(nextOAuthId);
        },
      });
    }
    try {
      const res = await env.backend.call("codex.bindApiKeyOAuth", {
        accountId,
        oauthAccountId: nextOAuthId,
        taskId,
      });
      setPickerOpen(false);
      if (hotTrack && storeApi) {
        storeApi.getState().completeCustomSwitchSession(
          nextOAuthId ? t("codex:binder.doneBound") : t("codex:binder.doneUnbound"),
          res.warning || undefined,
        );
      } else {
        showMoteHaloToast(nextOAuthId ? t("codex:binder.toastBound") : t("codex:binder.toastUnbound"));
      }
      if (storeApi) {
        void Promise.all([storeApi.getState().loadPlatform("codex", true), storeApi.getState().loadOverview()]);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t("codex:binder.updateFailed");
      if (hotTrack && storeApi) {
        storeApi.getState().failCustomSwitchSession(msg);
      } else {
        showMoteHaloToast(msg);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <CodexOAuthBindingRow
        compact
        boundEmail={boundCandidate?.email ?? (boundOAuthAccountId ? t("codex:binder.deletedAccount") : undefined)}
        status={status}
        statusDetail={
          !boundCandidate && boundOAuthAccountId
            ? t("codex:binder.deletedDetail")
            : boundCandidate?.ineligibleReason
        }
        privacyMode={privacyMode}
        busy={busy}
        testId={`codex-apikey-oauth-row-${accountId}`}
        buttonTestId={`codex-apikey-oauth-bind-btn-${accountId}`}
        onBindClick={(e) => {
          e.stopPropagation();
          setPickerOpen(true);
        }}
      />
      <CodexOAuthBindingPicker
        open={pickerOpen}
        title={t("codex:binder.pickerTitle")}
        subtitle={t("codex:binder.pickerSubtitle")}
        candidates={candidates}
        currentBoundId={boundOAuthAccountId}
        privacyMode={privacyMode}
        busy={busy}
        allowUnbind={Boolean(boundOAuthAccountId)}
        hotApplyNotice={
          isActive
            ? t("codex:binder.hotApplyNotice")
            : undefined
        }
        onCancel={() => setPickerOpen(false)}
        onConfirm={(id) => void applyBinding(id)}
        onUnbind={() => void applyBinding("")}
      />
    </>
  );
};

export const CodexApiKeyFormOAuthField: React.FC<{
  readonly value: string;
  readonly onChange: (nextId: string) => void;
  readonly privacyMode?: boolean;
}> = ({ value, onChange, privacyMode = false }) => {
  useAppLocale();
  // @ephemeral-state: 表单内 OAuth 绑定选择器弹窗开关
  const [pickerOpen, setPickerOpen] = useState(false);
  const { candidates } = useCodexOAuthCandidatesFromStore(pickerOpen);

  const boundCandidate = useMemo(
    () => (value ? candidates.find((c) => c.accountId === value) : undefined),
    [value, candidates],
  );
  const status: "healthy" | "warning" | "missing" | "unbound" = !value
    ? "unbound"
    : !boundCandidate
      ? "missing"
      : boundCandidate.eligible
        ? "healthy"
        : "warning";

  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("codex:binder.formLabel")}
      </span>
      <CodexOAuthBindingRow
        boundEmail={boundCandidate?.email ?? (value ? t("codex:binder.deletedAccount") : undefined)}
        status={status}
        statusDetail={boundCandidate?.ineligibleReason}
        privacyMode={privacyMode}
        onBindClick={() => setPickerOpen(true)}
      />
      <CodexOAuthBindingPicker
        open={pickerOpen}
        title={t("codex:binder.formPickerTitle")}
        candidates={candidates}
        currentBoundId={value || undefined}
        privacyMode={privacyMode}
        allowUnbind={Boolean(value)}
        onCancel={() => setPickerOpen(false)}
        onConfirm={(id) => {
          onChange(id);
          setPickerOpen(false);
        }}
        onUnbind={() => {
          onChange("");
          setPickerOpen(false);
        }}
      />
    </div>
  );
};
