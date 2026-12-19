import React, { useMemo, useState } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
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
    { key: "prepare", title: "校验 OAuth 绑定配置", status: "running", detail: "正在校验目标账号并留存切前快照" },
    { key: "stop_client", title: "优雅退出 Codex 客户端", status: rest },
    { key: "write_creds", title: "热写入双轨登录凭据", status: "pending" },
    { key: "cooldown", title: "自然冷却等待", status: rest },
    { key: "launch_client", title: "模拟桌面启动", status: rest },
    { key: "verify", title: "核验状态就绪", status: "pending" },
  ];
}

export const CodexApiKeyCardOAuthBinder: React.FC<{
  readonly accountId: string;
  readonly accountLabel: string;
  readonly boundOAuthAccountId?: string;
  readonly isActive: boolean;
  readonly privacyMode: boolean;
}> = ({ accountId, accountLabel, boundOAuthAccountId, isActive, privacyMode }) => {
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
          running: "正在热更新中转站 OAuth 绑定",
          completed: "OAuth 绑定已热生效",
          completedWarning: "OAuth 绑定已更新（有提示）",
          failed: "热更新 OAuth 绑定未完成",
          minimizedRunning: "正在更新 OAuth 绑定",
          minimizedCompleted: "OAuth 绑定已生效",
          minimizedFailed: "更新 OAuth 绑定失败",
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
          nextOAuthId ? "已热更新双轨 OAuth 登录身份" : "已解除 OAuth 绑定并切回纯 API Key 模式",
          res.warning || undefined,
        );
      } else {
        showMoteHaloToast(nextOAuthId ? "已为该中转站绑定 OAuth 账号" : "已解除该中转站的 OAuth 绑定");
      }
      if (storeApi) {
        void Promise.all([storeApi.getState().loadPlatform("codex", true), storeApi.getState().loadOverview()]);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : "更新 OAuth 绑定失败";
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
        boundEmail={boundCandidate?.email ?? (boundOAuthAccountId ? "已删除账号" : undefined)}
        status={status}
        statusDetail={
          !boundCandidate && boundOAuthAccountId
            ? "原绑定 OAuth 账号已删除，请重新绑定"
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
        title="中转站 API Key 绑定 OAuth 账号"
        subtitle="绑定后切到此中转站时将保留该 OAuth 官方登录态，并用内联 Bearer Token 访问中转端点"
        candidates={candidates}
        currentBoundId={boundOAuthAccountId}
        privacyMode={privacyMode}
        busy={busy}
        allowUnbind={Boolean(boundOAuthAccountId)}
        hotApplyNotice={
          isActive
            ? "当前正在使用此中转站账号，确认修改绑定后会立即热写入配置并按自动重启设置重启 Codex。"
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
        OAuth 绑定（可选，双轨保持 Codex 官方登录态）
      </span>
      <CodexOAuthBindingRow
        boundEmail={boundCandidate?.email ?? (value ? "已删除账号" : undefined)}
        status={status}
        statusDetail={boundCandidate?.ineligibleReason}
        privacyMode={privacyMode}
        onBindClick={() => setPickerOpen(true)}
      />
      <CodexOAuthBindingPicker
        open={pickerOpen}
        title="选择要绑定的 Codex OAuth 账号"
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
