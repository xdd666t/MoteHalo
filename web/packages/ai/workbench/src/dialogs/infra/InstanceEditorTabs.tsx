import React from "react";
import { Activity, CheckCircle2, FolderOpen, Loader2, XCircle } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import type {
  DeviceFingerprintProfile,
  ProxyBindingConfig,
  ProxyProbeResult,
  ProxyProfileView,
} from "@motehalo/ai-sdk";

type ProxyMode = NonNullable<ProxyBindingConfig["mode"]>;

export interface InstanceEditorDraft {
  name: string;
  bindAccountId: string;
  launchMode: "app" | "cli";
  targetVariant: string;
  extensionsMode: "shared" | "isolated";
  syncEditorPrefs: boolean;
  workDir: string;
  extraArgs: string;
  fingerprintMode: "auto_isolated" | "bound_profile" | "system_default";
  fingerprintId: string;
  disableTelemetry: boolean;
  proxyMode: ProxyMode;
  proxyProfileId: string;
  customProxyUrl: string;
  expectedCountry: string;
  bypassList: string;
  failClosed: boolean;
  strictDnsGuard: boolean;
  webRtcLeakGuard: boolean;
}

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--motehalo-surface-subtle)",
  color: "var(--motehalo-text-primary)",
  border: "1px solid var(--motehalo-border)",
};

export interface InstanceBasicTabProps {
  readonly label: string;
  readonly draft: InstanceEditorDraft;
  readonly accountOptions: readonly { readonly id: string; readonly label: string }[];
  readonly supportsCli: boolean;
  readonly cliLabel: string;
  readonly supportsExtensions: boolean;
  readonly variantOptions: readonly { readonly value: string; readonly label: string }[];
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onPickDirectory: (title: string) => Promise<string | null>;
}

export const InstanceBasicTab: React.FC<InstanceBasicTabProps> = ({
  label,
  draft,
  accountOptions,
  supportsCli,
  cliLabel,
  supportsExtensions,
  variantOptions,
  onPatch,
  onPickDirectory,
}) => (
  <div className="flex flex-col gap-3">
    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        实例名称
      </label>
      <MoteHaloInput value={draft.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder={`${label} 实例 1`} />
    </div>

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        绑定账号
      </label>
      <select
        aria-label="绑定账号"
        value={draft.bindAccountId}
        onChange={(e) => onPatch({ bindAccountId: e.target.value })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="">不绑定（由隔离实例自行登录）</option>
        {accountOptions.map((o) => (
          <option key={o.id} value={o.id}>{o.label}</option>
        ))}
      </select>
    </div>

    {supportsCli && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          启动目标
        </label>
        <div className="flex items-center gap-2">
          {(["app", "cli"] as const).map((m) => (
            <MoteHaloButton
              key={m}
              size="sm"
              variant={draft.launchMode === m ? "primary" : "secondary"}
              onClick={() => onPatch({ launchMode: m })}
            >
              {m === "app" ? "桌面端窗口" : cliLabel}
            </MoteHaloButton>
          ))}
        </div>
      </div>
    )}

    {draft.launchMode !== "cli" && variantOptions.length > 0 && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          客户端变体 / 渠道
        </label>
        <select
          aria-label="客户端变体"
          value={draft.targetVariant}
          onChange={(e) => onPatch({ targetVariant: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          {variantOptions.map((opt) => (
            <option key={opt.value} value={opt.value}>{opt.label}</option>
          ))}
        </select>
      </div>
    )}

    {supportsExtensions && draft.launchMode !== "cli" && (
      <div
        className="flex flex-col gap-2 rounded-[10px] p-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <div>
            <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>扩展目录隔离策略</div>
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              共享模式复用本机插件节省磁盘；独立模式使用专属 --extensions-dir 实现彻底隔离
            </div>
          </div>
          <select
            aria-label="扩展目录模式"
            value={draft.extensionsMode}
            onChange={(e) => onPatch({ extensionsMode: e.target.value === "isolated" ? "isolated" : "shared" })}
            className="motehalo-focus-ring h-7 shrink-0 rounded-[7px] px-2 text-[11px] outline-none"
            style={selectStyle}
          >
            <option value="shared">共享宿主扩展</option>
            <option value="isolated">独立扩展目录</option>
          </select>
        </div>
        <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
          <div>
            <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>白名单同步编辑偏好</div>
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              仅在缺失时复制 keybindings / snippets / 脱敏 settings.json，绝不复制凭据或数据库
            </div>
          </div>
          <MoteHaloSwitch checked={draft.syncEditorPrefs} onChange={(v) => onPatch({ syncEditorPrefs: v })} ariaLabel="白名单同步编辑偏好" />
        </div>
      </div>
    )}

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        工作目录（可选）
      </label>
      <div className="flex items-center gap-1.5">
        <MoteHaloInput value={draft.workDir} onChange={(e) => onPatch({ workDir: e.target.value })} placeholder="留空使用默认工作区" />
        <MoteHaloButton
          size="sm"
          variant="secondary"
          icon={<FolderOpen size={12} />}
          onClick={async () => {
            const dir = await onPickDirectory("选择实例工作目录");
            if (dir) onPatch({ workDir: dir });
          }}
        >
          浏览
        </MoteHaloButton>
      </div>
    </div>

    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        额外启动参数（可选）
      </label>
      <MoteHaloInput value={draft.extraArgs} onChange={(e) => onPatch({ extraArgs: e.target.value })} placeholder="如：--disable-gpu" />
    </div>
  </div>
);

export interface InstanceFingerprintTabProps {
  readonly draft: InstanceEditorDraft;
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly selectedFP?: DeviceFingerprintProfile;
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onOpenFingerprintVault: () => void;
}

export const InstanceFingerprintTab: React.FC<InstanceFingerprintTabProps> = ({
  draft,
  fingerprintProfiles,
  selectedFP,
  onPatch,
  onOpenFingerprintVault,
}) => (
  <div className="flex flex-col gap-3">
    <div>
      <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        设备指纹策略
      </label>
      <select
        aria-label="设备指纹策略"
        value={draft.fingerprintMode}
        onChange={(e) => onPatch({ fingerprintMode: e.target.value as InstanceEditorDraft["fingerprintMode"] })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="auto_isolated">自动生成并永久固定独立指纹（推荐）</option>
        <option value="bound_profile">绑定指纹库中的持久化档案</option>
        <option value="system_default">不干预（交由客户端自行初始化）</option>
      </select>
    </div>

    {draft.fingerprintMode === "bound_profile" && (
      <div>
        <div className="mb-1 flex items-center justify-between">
          <label className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>选择指纹档案</label>
          <button
            type="button"
            onClick={onOpenFingerprintVault}
            className="cursor-pointer text-[11px] hover:underline"
            style={{ color: "var(--motehalo-accent)" }}
          >
            管理 / 生成指纹库
          </button>
        </div>
        <select
          aria-label="选择指纹档案"
          value={draft.fingerprintId}
          onChange={(e) => onPatch({ fingerprintId: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          <option value="">请选择设备指纹档案</option>
          {fingerprintProfiles.map((fp) => (
            <option key={fp.id} value={fp.id}>{fp.name} ({fp.machineId.slice(0, 8)}…)</option>
          ))}
        </select>
      </div>
    )}

    <div
      className="flex items-center justify-between gap-2 rounded-[10px] p-2.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div>
        <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          收敛遥测上报（telemetry.telemetryLevel = off）
        </div>
        <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          仅写入当前实例隔离目录的 User/settings.json，减少非必要客户端遥测与跨实例关联
        </div>
      </div>
      <MoteHaloSwitch checked={draft.disableTelemetry} onChange={(v) => onPatch({ disableTelemetry: v })} ariaLabel="收敛遥测上报" />
    </div>

    {selectedFP && (
      <div
        className="flex flex-col gap-1 rounded-[10px] p-2.5 font-mono text-[10px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
      >
        <div className="font-sans text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {draft.fingerprintMode === "auto_isolated" ? "当前实例独立设备指纹预览" : "当前绑定设备指纹预览"}
        </div>
        <div className="truncate">machineId: {selectedFP.machineId}</div>
        <div className="truncate">devDeviceId: {selectedFP.devDeviceId}</div>
        <div className="truncate">sqmId: {selectedFP.sqmId}</div>
        <div className="truncate">serviceMachineId: {selectedFP.serviceMachineId}</div>
      </div>
    )}
  </div>
);

export interface InstanceProxyTabProps {
  readonly draft: InstanceEditorDraft;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly probing: boolean;
  readonly probeResult: ProxyProbeResult | null;
  readonly onPatch: (patch: Partial<InstanceEditorDraft>) => void;
  readonly onOpenProxyPool: () => void;
  readonly onProbe: () => void;
}

export const InstanceProxyTab: React.FC<InstanceProxyTabProps> = ({
  draft,
  proxyProfiles,
  probing,
  probeResult,
  onPatch,
  onOpenProxyPool,
  onProbe,
}) => (
  <div className="flex flex-col gap-3">
    <div>
      <div className="mb-1 flex items-center justify-between">
        <label className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>代理路由策略</label>
        <button
          type="button"
          onClick={onOpenProxyPool}
          className="cursor-pointer text-[11px] hover:underline"
          style={{ color: "var(--motehalo-accent)" }}
        >
          管理加密代理池
        </button>
      </div>
      <select
        aria-label="代理路由策略"
        value={draft.proxyMode}
        onChange={(e) => onPatch({ proxyMode: e.target.value as ProxyMode })}
        className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
        style={selectStyle}
      >
        <option value="account">跟随绑定账号代理（推荐 · 前后台同源 IP）</option>
        <option value="inherit">继承系统代理 / 平台默认</option>
        <option value="direct">强制直连（剥离宿主代理环境变量）</option>
        <option value="profile">使用代理池命名节点</option>
        <option value="custom">手动填写自定义代理地址</option>
      </select>
    </div>

    {draft.proxyMode === "profile" && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>代理池节点</label>
        <select
          aria-label="代理池节点"
          value={draft.proxyProfileId}
          onChange={(e) => onPatch({ proxyProfileId: e.target.value })}
          className="motehalo-focus-ring h-8 w-full rounded-[8px] px-2.5 text-xs outline-none"
          style={selectStyle}
        >
          <option value="">请选择代理池节点</option>
          {proxyProfiles.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} — {p.displayEndpoint}{p.expectedCountry ? ` [${p.expectedCountry}]` : ""}
            </option>
          ))}
        </select>
      </div>
    )}

    {draft.proxyMode === "custom" && (
      <div>
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          自定义代理 URI（支持 http / https / socks5 / socks5h，鉴权自动加密）
        </label>
        <MoteHaloInput
          value={draft.customProxyUrl}
          onChange={(e) => onPatch({ customProxyUrl: e.target.value })}
          placeholder="socks5h://user:pass@1.2.3.4:1080"
        />
      </div>
    )}

    <div className="grid grid-cols-12 gap-2">
      <div className="col-span-4">
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>预期出口国家码</label>
        <MoteHaloInput
          value={draft.expectedCountry}
          onChange={(e) => onPatch({ expectedCountry: e.target.value.toUpperCase() })}
          placeholder="US / JP / SG"
          maxLength={2}
        />
      </div>
      <div className="col-span-8">
        <label className="mb-1 block text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          绕过列表 NO_PROXY（默认保护 localhost / 127.0.0.1）
        </label>
        <MoteHaloInput
          value={draft.bypassList}
          onChange={(e) => onPatch({ bypassList: e.target.value })}
          placeholder="localhost,127.0.0.1,::1,.local"
        />
      </div>
    </div>

    <div
      className="flex flex-col gap-2 rounded-[10px] p-2.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between gap-2">
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            Fail-Closed 启动门禁（断网/错区自动拦截）
          </div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            启动前实测代理连通性与出口国家，异常时阻止启动以防真实 IP 裸奔
          </div>
        </div>
        <MoteHaloSwitch checked={draft.failClosed} onChange={(v) => onPatch({ failClosed: v })} ariaLabel="Fail-Closed 门禁" />
      </div>
      <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>WebRTC IP 防泄露</div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            自动注入 disable_non_proxied_udp 防止非代理 UDP 暴露本机局域网/公网 IP
          </div>
        </div>
        <MoteHaloSwitch checked={draft.webRtcLeakGuard} onChange={(v) => onPatch({ webRtcLeakGuard: v })} ariaLabel="WebRTC 防泄露" />
      </div>
      <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <div>
          <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>严格远端 DNS 防泄露</div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            屏蔽本机直连 DNS 解析（放行 localhost / 127.0.0.1 保障语言服务正常）
          </div>
        </div>
        <MoteHaloSwitch checked={draft.strictDnsGuard} onChange={(v) => onPatch({ strictDnsGuard: v })} ariaLabel="严格远端 DNS" />
      </div>
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2">
      <MoteHaloButton
        size="sm"
        variant="secondary"
        disabled={probing}
        icon={probing ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
        data-testid="instance-probe-proxy-btn"
        onClick={onProbe}
      >
        测试当前代理出口 IP
      </MoteHaloButton>
      {probeResult &&
        (probeResult.reachable ? (
          <MoteHaloBadge tone={probeResult.countryMatched ? "success" : "warning"}>
            <CheckCircle2 size={11} className="mr-1 inline" />
            {probeResult.exitIp} {probeResult.countryCode ? `· ${probeResult.countryCode}` : ""} · {probeResult.latencyMs}ms
            {!probeResult.countryMatched ? "（国家不符）" : ""}
          </MoteHaloBadge>
        ) : (
          <MoteHaloBadge tone="danger">
            <XCircle size={11} className="mr-1 inline" />
            {probeResult.error || "探测失败"}
          </MoteHaloBadge>
        ))}
    </div>
  </div>
);
