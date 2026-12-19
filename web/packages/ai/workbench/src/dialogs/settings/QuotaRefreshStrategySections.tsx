import React from "react";
import { Info, ShieldCheck } from "lucide-react";
import { MoteHaloInput } from "@motehalo/core-design-system";
import {
  getAIPlatformPlugin,
  isPlatformAutoRefreshEnabled,
  isTokenKeepaliveEnabled,
  type PlatformDescriptor,
  type QuotaRefreshStrategySettings,
} from "@motehalo/ai-sdk";
import { PillRow, ToggleRow } from "../../panels/QuotaRefreshLocalSection";

export const PlatformScheduleSection: React.FC<{
  readonly descriptor: PlatformDescriptor;
  readonly strategy: QuotaRefreshStrategySettings;
  readonly platformSettings: Record<string, unknown>;
  readonly onPatchStrategy: (patch: Partial<QuotaRefreshStrategySettings>, debounce?: boolean) => void;
  readonly onChangePlatformSettings: (next: Record<string, unknown>, debounce?: boolean) => void;
}> = ({ descriptor, strategy, platformSettings, onPatchStrategy, onChangePlatformSettings }) => {
  const plugin = getAIPlatformPlugin(descriptor.id);
  const autoRefreshOn = isPlatformAutoRefreshEnabled(strategy, descriptor);
  const dimWhenPaused = autoRefreshOn ? "" : "opacity-60 transition-opacity";

  return (
    <div className="flex flex-col gap-3" data-testid="qrs-tab-schedule">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <ToggleRow
          title={`${descriptor.displayName} 参与前台与后台自动刷新`}
          desc={
            autoRefreshOn
              ? "关闭后暂停此平台的前台、定时与消费驱动刷新。"
              : "已暂停此平台的自动远端刷新；打开下方任意自动刷新项将自动切为自定义并恢复生效。"
          }
          checked={autoRefreshOn}
          onChange={(enabled) => onPatchStrategy({ platformAutoRefresh: { [descriptor.id]: enabled } })}
          ariaLabel={`${descriptor.displayName} 参与自动刷新`}
        />
        <div className={`flex flex-col gap-3 ${dimWhenPaused}`} data-testid="qrs-auto-refresh-dependents">
          <ToggleRow
            borderTop
            title="切回前台自动刷新当前活跃号"
            desc="窗口从后台切回前台可见时安全拉取一次此平台的当前活跃账号（走 60s 冷却 + 单飞去重）"
            checked={strategy.foregroundRefreshEnabled}
            onChange={(v) => onPatchStrategy({ foregroundRefreshEnabled: v })}
            ariaLabel="切回前台自动刷新当前活跃号"
          />
          <PillRow
            title="当前活跃账号定时刷新"
            desc="定时刷新此平台当前生效的 1 个账号；默认关闭以降低风控，如需定时可设 ≥15m"
            ariaLabel="活跃账号高频刷新间隔"
            options={[
              { val: 0, label: "关闭" },
              { val: 15, label: "15m" },
              { val: 30, label: "30m" },
              { val: 60, label: "60m" },
            ]}
            value={strategy.activeRefreshMinutes}
            testIdPrefix="qrs-active-interval"
            onChange={(v) => onPatchStrategy({ activeRefreshMinutes: v })}
          />
          <PillRow
            title="全量账号池后台串行巡检"
            desc="严格单线程串行 + 随机抖动，自动跳过禁用与风控账号；默认关闭以降低风控，如需定时可设 ≥30m"
            ariaLabel="后台定时自动刷新间隔"
            options={[
              { val: 0, label: "关闭" },
              { val: 30, label: "30m" },
              { val: 60, label: "60m" },
              { val: 120, label: "120m" },
            ]}
            value={strategy.autoRefreshMinutes}
            testIdPrefix="qrs-auto-interval"
            onChange={(v) => onPatchStrategy({ autoRefreshMinutes: v })}
          />
          {descriptor.supportsLive && (
            <ToggleRow
              borderTop
              title="窗口重置到期自动远端核验"
              desc="当支持本地推算的平台已消耗窗口跨过 ResetAt 满 20s 后，自动向远端核验一次"
              checked={strategy.resetDueAutoVerify}
              onChange={(v) => onPatchStrategy({ resetDueAutoVerify: v })}
              ariaLabel="窗口重置到期自动远端核验"
            />
          )}
        </div>
        {descriptor.supportsTokenKeepalive && (
          <ToggleRow
            borderTop
            title="后台 OAuth 令牌自动保活"
            desc="令牌临期或到达保活周期时静默用 refresh_token 续期，不拉取配额，不受纯手动模式和静默时段限制；官方客户端占用时自动避让防冲突"
            checked={isTokenKeepaliveEnabled(strategy)}
            onChange={(v) => onPatchStrategy({ tokenKeepaliveEnabled: v })}
            ariaLabel={`${descriptor.displayName} 后台 OAuth 令牌自动保活`}
          />
        )}
        <div
          className={`flex flex-col gap-2 pt-2 ${dimWhenPaused}`}
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <ToggleRow
            title="后台远端刷新静默时段（免打扰）"
            desc="静默期间暂停此平台的自动远端请求（支持跨午夜如 23:30~07:00）；本地推算与手动刷新不受影响"
            checked={strategy.quietHoursEnabled}
            onChange={(v) => onPatchStrategy({ quietHoursEnabled: v })}
            ariaLabel="启用后台远端刷新静默时段"
          />
          {strategy.quietHoursEnabled && (
            <div className="flex flex-wrap items-center gap-2 pl-0.5 text-xs">
              <span style={{ color: "var(--motehalo-text-secondary)" }}>静默时间：</span>
              <div className="w-[104px]">
                <MoteHaloInput
                  type="time"
                  aria-label="静默时段开始"
                  data-testid="qrs-quiet-start"
                  value={strategy.quietHoursStart}
                  onChange={(e) => onPatchStrategy({ quietHoursStart: e.target.value }, true)}
                />
              </div>
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>至</span>
              <div className="w-[104px]">
                <MoteHaloInput
                  type="time"
                  aria-label="静默时段结束"
                  data-testid="qrs-quiet-end"
                  value={strategy.quietHoursEnd}
                  onChange={(e) => onPatchStrategy({ quietHoursEnd: e.target.value }, true)}
                />
              </div>
            </div>
          )}
        </div>
      </div>
      <div
        className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px] leading-relaxed"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
      >
        <Info size={13} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent)" }} />
        <div className="flex flex-col gap-1">
          <span>{plugin?.refreshTransportDesc ?? "按此平台的调度策略同步远端额度。"}</span>
          <span>{plugin?.refreshSkipRuleDesc ?? "自动刷新会跳过禁用或需要重新登录的账号。手动刷新随时可用。"}</span>
        </div>
      </div>
      {plugin?.renderRefreshStrategyExtra && (
        <div className={dimWhenPaused}>
          {plugin.renderRefreshStrategyExtra({
            platform: descriptor.id,
            settings: platformSettings,
            disabled: false,
            onChange: onChangePlatformSettings,
          })}
        </div>
      )}
      {descriptor.supportsLive && (
        <div
          className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
        >
          <ShieldCheck size={13} className="mt-0.5 shrink-0" />
          <span>消费驱动刷新受此平台的自动刷新开关、静默时段、冷却和限流保护约束。</span>
        </div>
      )}
    </div>
  );
};
