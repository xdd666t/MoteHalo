import React, { useEffect, useState } from "react";
import { Copy, Download, KeyRound, Loader2, RefreshCw, RotateCcw, Server, Terminal, Trash2 } from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteInput, MoteProgressBar, MoteSwitch, showMoteToast } from "@mote/core-design-system";
import { CodexOAuthBindingRow } from "../../components/CodexOAuthBindingPicker";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";
import type { CodexRevProxyEngineInfo, CodexRevProxySnapshot } from "../types";

export interface CodexRevProxySettingsTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode?: boolean;
  readonly busyAction: string | null;
  readonly onUpdateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
  readonly onOpenOAuthBind: () => void;
  readonly onCheckEngine: () => Promise<unknown>;
  readonly onDownloadEngine: () => Promise<unknown>;
  readonly onUninstallEngine: () => Promise<unknown>;
  readonly onCopyEndpoint: () => Promise<void>;
  readonly onCopyApiKey: () => Promise<void>;
}

const UninstallEngineConfirmModal: React.FC<{
  readonly open: boolean;
  readonly runningOrActive: boolean;
  readonly engine: CodexRevProxyEngineInfo;
  readonly busy: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}> = ({ open, runningOrActive, engine, busy, onCancel, onConfirm }) => {
  const isCustom = engine.source === "custom";
  return (
    <MoteDialogFrame
      open={open}
      onClose={busy ? () => {} : onCancel}
      tier="confirm"
      size="sm"
      maxWidth="440px"
      testId="codex-revproxy-uninstall-modal"
      title="确认卸载反代引擎"
      subtitle={isCustom ? "解除自定义本地引擎路径绑定" : "移除本机托管的 CLIProxyAPI 二进制文件"}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{
            backgroundColor: "color-mix(in srgb, var(--mote-danger) 14%, transparent)",
            color: "var(--mote-danger)",
          }}
        >
          <Trash2 size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteButton size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
            取消
          </MoteButton>
          <MoteButton
            size="sm"
            variant="danger"
            data-testid="codex-revproxy-uninstall-confirm"
            disabled={busy}
            icon={busy ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
            onClick={onConfirm}
          >
            {busy ? "卸载中..." : "确认卸载"}
          </MoteButton>
        </div>
      }
    >
      <div className="flex flex-col gap-2.5 text-xs leading-relaxed" style={{ color: "var(--mote-text-secondary)" }}>
        {runningOrActive && (
          <div
            className="rounded-[10px] px-3 py-2"
            style={{
              backgroundColor: "color-mix(in srgb, var(--mote-danger) 10%, var(--mote-surface))",
              border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)",
              color: "var(--mote-danger)",
            }}
          >
            当前反代正在运行或接管本机 Codex，卸载前将自动停止反代并恢复官方直连配置。
          </div>
        )}
        <p>
          {isCustom
            ? "卸载将清空当前自定义的本地可执行文件路径（不会删除你硬盘上的外部文件），并同步清理托管引擎目录（如有）。"
            : "卸载将删除本机托管的 CLIProxyAPI 引擎目录与版本元数据，之后可随时再次一键下载。"}
        </p>
        <p className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
          你的监听端口、白名单号池与历史请求日志均会保留。
        </p>
      </div>
    </MoteDialogFrame>
  );
};

export const CodexRevProxySettingsTab: React.FC<CodexRevProxySettingsTabProps> = ({
  snapshot,
  privacyMode = false,
  busyAction,
  onUpdateConfig,
  onOpenOAuthBind,
  onCheckEngine,
  onDownloadEngine,
  onUninstallEngine,
  onCopyEndpoint,
  onCopyApiKey,
}) => {
  const { config, engine } = snapshot;
  const processLogs = Array.isArray(snapshot.recentProcessLogs) ? snapshot.recentProcessLogs : [];
  // @ephemeral-state: 表单草稿输入与卸载二次确认弹窗开关，禁止持久化
  const [portText, setPortText] = useState(String(config.port));
  const [binaryDraft, setBinaryDraft] = useState(config.customBinaryPath ?? "");
  const [confirmUninstallOpen, setConfirmUninstallOpen] = useState(false);

  useEffect(() => {
    setPortText(String(config.port));
    setBinaryDraft(config.customBinaryPath ?? "");
  }, [config.port, config.customBinaryPath]);

  const handleSavePort = () => {
    const parsed = Number.parseInt(portText, 10);
    if (!Number.isFinite(parsed) || parsed < 1024 || parsed > 65535) {
      showMoteToast("端口必须在 1024 - 65535 之间");
      return;
    }
    void onUpdateConfig({ port: parsed });
  };

  const handleCopyEnvSnippet = () => {
    const snippet = `OPENAI_BASE_URL=${snapshot.baseUrl}`;
    void navigator.clipboard?.writeText(snippet).catch(() => {});
    showMoteToast("已复制环境变量片段（API Key 请点右侧复制按钮）");
  };

  const handleConfirmUninstall = async () => {
    const res = await onUninstallEngine();
    if (res) {
      setConfirmUninstallOpen(false);
    }
  };

  return (
    <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2" data-testid="codex-revproxy-tab-settings">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
      >
        <div className="flex items-center justify-between">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            <Server size={13} style={{ color: "#10A37F" }} />
            本机回环网关配置
          </span>
          <MoteBadge tone="success">仅 127.0.0.1</MoteBadge>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            监听端口（修改后若运行中将自动平滑重启）
          </span>
          <div className="flex items-center gap-2">
            <MoteInput
              type="number"
              value={portText}
              onChange={(e) => setPortText(e.target.value)}
              className="font-mono"
            />
            <MoteButton
              size="sm"
              variant="secondary"
              disabled={busyAction !== null || portText === String(config.port)}
              onClick={handleSavePort}
            >
              保存端口
            </MoteButton>
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            多号池路由策略
          </span>
          <div className="grid grid-cols-2 gap-2">
            {[
              { id: "fill-first", title: "优先打满单号（推荐）", desc: "高缓存命中，单会话不频繁切号" },
              { id: "round-robin", title: "均匀轮询分发", desc: "分摊并发，频繁换号风控特征较明显" },
            ].map((opt) => {
              const active = config.routingStrategy === opt.id;
              return (
                <button
                  key={opt.id}
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => void onUpdateConfig({ routingStrategy: opt.id })}
                  className="flex cursor-pointer flex-col gap-0.5 rounded-[10px] p-2.5 text-left transition-colors"
                  style={{
                    backgroundColor: active
                      ? "color-mix(in srgb, #10A37F 10%, var(--mote-surface))"
                      : "var(--mote-surface)",
                    border: active ? "1px solid #10A37F" : "1px solid var(--mote-border)",
                  }}
                >
                  <span className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                    {opt.title}
                  </span>
                  <span className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    {opt.desc}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            双轨 OAuth 登录身份（保持 Codex 客户端官方登录态，避免 401）
          </span>
          <CodexOAuthBindingRow
            boundEmail={snapshot.boundOAuth?.email}
            status={
              !snapshot.boundOAuth
                ? "unbound"
                : snapshot.boundOAuth.status === "missing"
                  ? "missing"
                  : snapshot.boundOAuth.status === "warning"
                    ? "warning"
                    : "healthy"
            }
            statusDetail={snapshot.boundOAuth?.statusDetail}
            inPool={snapshot.boundOAuth?.inPool}
            privacyMode={privacyMode}
            busy={busyAction === "bindOAuth"}
            testId="codex-revproxy-settings-oauth-row"
            buttonTestId="codex-revproxy-settings-oauth-bind-btn"
            onBindClick={onOpenOAuthBind}
          />
        </div>

        <div className="flex flex-col gap-2 rounded-[10px] p-2.5" style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}>
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span className="inline-flex items-center gap-1 font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              <KeyRound size={12} />
              本地 API Key
            </span>
            <code className="font-mono text-[11px]" style={{ color: "var(--mote-text-primary)" }}>
              {config.apiKeyMasked}
            </code>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <MoteButton size="sm" variant="secondary" icon={<Copy size={11} />} onClick={() => void onCopyEndpoint()}>
              复制端点
            </MoteButton>
            <MoteButton size="sm" variant="secondary" icon={<KeyRound size={11} />} onClick={() => void onCopyApiKey()}>
              复制 Key
            </MoteButton>
            <MoteButton size="sm" variant="secondary" icon={<Terminal size={11} />} onClick={handleCopyEnvSnippet}>
              复制 ENV
            </MoteButton>
            <MoteButton
              size="sm"
              variant="secondary"
              icon={<RotateCcw size={11} />}
              disabled={busyAction !== null}
              onClick={() => void onUpdateConfig({ regenerateApiKey: true })}
            >
              轮换 Key
            </MoteButton>
          </div>
        </div>

        <div className="flex flex-col gap-2 pt-1">
          <div className="flex items-center justify-between gap-2 text-xs">
            <div>
              <div className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
                切换反代时自动重启 Codex 客户端
              </div>
              <div className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                让 Codex 立即加载新的本机反代地址与密钥
              </div>
            </div>
            <MoteSwitch
              checked={config.autoRestartCodex}
              ariaLabel="切换反代时自动重启 Codex 客户端"
              onChange={(v) => void onUpdateConfig({ autoRestartCodex: v })}
            />
          </div>
          <div className="flex items-center justify-between gap-2 text-xs">
            <div>
              <div className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
                同步写入 WSL Codex 配置目录
              </div>
              <div className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                复用 Codex 设置中已配置的 WSL 目录路径
              </div>
            </div>
            <MoteSwitch
              checked={config.syncWsl}
              ariaLabel="同步写入 WSL Codex 配置目录"
              onChange={(v) => void onUpdateConfig({ syncWsl: v })}
            />
          </div>
        </div>
      </div>

      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
      >
        <div className="flex items-center justify-between">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            <Download size={13} style={{ color: "var(--mote-accent)" }} />
            CLIProxyAPI 开源引擎（MIT）
          </span>
          <MoteBadge tone={engine.installed ? "success" : "warning"}>
            {engine.installed ? engine.version || "已就绪" : "未安装"}
          </MoteBadge>
        </div>

        <div className="flex flex-col gap-1 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
          <div>来源：router-for-me/CLIProxyAPI（按需托管独立子进程，Mote 主包零增重）</div>
          {engine.latestVersion && <div>最新上游版本：{engine.latestVersion}</div>}
          {engine.binaryPath && (
            <div className="truncate font-mono text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }} title={engine.binaryPath}>
              路径：{engine.binaryPath}
            </div>
          )}
        </div>

        {engine.downloading && (
          <div className="flex flex-col gap-1.5 rounded-[10px] p-2.5" style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}>
            <div className="flex items-center justify-between text-[11px]">
              <span style={{ color: "var(--mote-text-primary)" }}>{engine.downloadStage || "正在下载..."}</span>
              <span className="font-mono font-semibold">{engine.downloadPercent}%</span>
            </div>
            <MoteProgressBar percent={engine.downloadPercent} tone="accent" height={4} />
          </div>
        )}

        {engine.downloadError && (
          <div
            className="rounded-[9px] px-2.5 py-2 text-[11px]"
            style={{
              backgroundColor: "color-mix(in srgb, var(--mote-danger) 10%, var(--mote-surface))",
              color: "var(--mote-danger)",
              border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)",
            }}
          >
            {engine.downloadError}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <MoteButton
            size="sm"
            variant="primary"
            icon={
              engine.downloading || busyAction === "downloadEngine" ? (
                <Loader2 size={12} className="animate-spin" />
              ) : (
                <Download size={12} />
              )
            }
            disabled={engine.downloading || busyAction !== null}
            onClick={() => void onDownloadEngine()}
          >
            {engine.installed ? (engine.updateAvailable ? "升级到最新版" : "重新下载引擎") : "一键下载引擎"}
          </MoteButton>
          <MoteButton
            size="sm"
            variant="secondary"
            icon={
              busyAction === "checkEngine" ? (
                <Loader2 size={12} className="animate-spin" />
              ) : (
                <RefreshCw size={12} />
              )
            }
            disabled={engine.downloading || busyAction === "checkEngine"}
            onClick={() => void onCheckEngine()}
          >
            检查更新
          </MoteButton>
          {engine.installed && (
            <MoteButton
              size="sm"
              variant="danger"
              data-testid="codex-revproxy-uninstall-engine"
              icon={
                busyAction === "uninstallEngine" ? (
                  <Loader2 size={12} className="animate-spin" />
                ) : (
                  <Trash2 size={12} />
                )
              }
              disabled={engine.downloading || busyAction !== null}
              onClick={() => setConfirmUninstallOpen(true)}
            >
              卸载引擎
            </MoteButton>
          )}
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            自定义本地二进制路径（可选离线兜底，留空使用托管版）
          </span>
          <div className="flex items-center gap-2">
            <MoteInput
              value={binaryDraft}
              placeholder="例如 D:\Tools\cli-proxy-api.exe"
              onChange={(e) => setBinaryDraft(e.target.value)}
              className="font-mono text-[11px]"
            />
            <MoteButton
              size="sm"
              variant="secondary"
              disabled={busyAction !== null || binaryDraft.trim() === (config.customBinaryPath ?? "")}
              onClick={() => void onUpdateConfig({ customBinaryPath: binaryDraft.trim() })}
            >
              应用
            </MoteButton>
          </div>
        </div>

        <div className="flex min-h-0 flex-1 flex-col gap-1">
          <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            进程输出尾日志（脱敏）
          </span>
          <div
            className="max-h-[120px] overflow-y-auto rounded-[9px] p-2 font-mono text-[10px] leading-relaxed"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: "1px solid var(--mote-border)",
              color: "var(--mote-text-tertiary)",
            }}
          >
            {processLogs.length > 0
              ? processLogs.slice(-15).join("\n")
              : "引擎尚未启动或暂无控制台输出"}
          </div>
        </div>
      </div>

      <UninstallEngineConfirmModal
        open={confirmUninstallOpen}
        runningOrActive={snapshot.running || snapshot.activeMode}
        engine={engine}
        busy={busyAction === "uninstallEngine"}
        onCancel={() => setConfirmUninstallOpen(false)}
        onConfirm={() => void handleConfirmUninstall()}
      />
    </div>
  );
};
