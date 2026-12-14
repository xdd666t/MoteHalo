import { registerFeatureManifests, type FeatureManifest } from "@mote/core-navigation";
import { registerAIPlatformPlugins, type AnyAIPlatformClientPlugin } from "@mote/ai-sdk";
import { aiOverviewFeatureManifest } from "@mote/feature-ai-overview-ui";
import { antigravityAIPlugin, antigravityFeatureManifest } from "@mote/feature-antigravity-ui";
import { codebuddyAIPlugin, codebuddyFeatureManifest } from "@mote/feature-codebuddy-ui";
import { codexAIPlugin, codexFeatureManifest } from "@mote/feature-codex-ui";
import { copilotAIPlugin, copilotFeatureManifest } from "@mote/feature-copilot-ui";
import { cursorAIPlugin, cursorFeatureManifest } from "@mote/feature-cursor-ui";
import { freebiesFeatureManifest } from "@mote/feature-freebies-ui";
import { grokAIPlugin, grokFeatureManifest } from "@mote/feature-grok-ui";
import { kiroAIPlugin, kiroFeatureManifest } from "@mote/feature-kiro-ui";
import { minimaxcodeAIPlugin, minimaxcodeFeatureManifest } from "@mote/feature-minimaxcode-ui";
import { qoderAIPlugin, qoderFeatureManifest } from "@mote/feature-qoder-ui";
import { settingsFeatureManifest } from "@mote/feature-settings-ui";
import { systoolsFeatureManifest } from "@mote/feature-systools-ui";
import { t3codeAIPlugin, t3codeFeatureManifest } from "@mote/feature-t3code-ui";
import { traeAIPlugin, traeFeatureManifest } from "@mote/feature-trae-ui";
import { windsurfAIPlugin, windsurfFeatureManifest } from "@mote/feature-windsurf-ui";
import { workbuddyAIPlugin, workbuddyFeatureManifest } from "@mote/feature-workbuddy-ui";
import { zcodeAIPlugin, zcodeFeatureManifest } from "@mote/feature-zcode-ui";
import { zedAIPlugin, zedFeatureManifest } from "@mote/feature-zed-ui";

/**
 * 桌面应用静态内置侧边栏 Tab 清单装配表：
 * - AI 平台体系彻底按侧边栏 Tab 拆分为平级自治模块（AI 总览 + 15 个平台，默认固定总览与常用 3 平台，其余收录于工具箱按需固定）
 * - 系统工具与羊毛雷达常驻内置
 */
export const DESKTOP_FEATURE_MANIFESTS: readonly FeatureManifest[] = [
  aiOverviewFeatureManifest,
  codexFeatureManifest,
  antigravityFeatureManifest,
  workbuddyFeatureManifest,
  traeFeatureManifest,
  qoderFeatureManifest,
  kiroFeatureManifest,
  cursorFeatureManifest,
  copilotFeatureManifest,
  windsurfFeatureManifest,
  zedFeatureManifest,
  grokFeatureManifest,
  codebuddyFeatureManifest,
  zcodeFeatureManifest,
  minimaxcodeFeatureManifest,
  t3codeFeatureManifest,
  systoolsFeatureManifest,
  freebiesFeatureManifest,
  settingsFeatureManifest,
];

/**
 * 15 大独立 AI 平台客户端插件注册表（唯一组合根）：
 * 新增 AI 平台时只需在此处追加 1 行，共享核心与总览页 0 行改动。
 */
export const DESKTOP_AI_PLUGINS: readonly AnyAIPlatformClientPlugin[] = [
  codexAIPlugin,
  antigravityAIPlugin,
  workbuddyAIPlugin,
  traeAIPlugin,
  qoderAIPlugin,
  kiroAIPlugin,
  cursorAIPlugin,
  copilotAIPlugin,
  windsurfAIPlugin,
  zedAIPlugin,
  grokAIPlugin,
  codebuddyAIPlugin,
  zcodeAIPlugin,
  minimaxcodeAIPlugin,
  t3codeAIPlugin,
];

let registered = false;

export function ensureDesktopFeaturesRegistered(): void {
  if (registered) return;
  registerFeatureManifests(DESKTOP_FEATURE_MANIFESTS);
  registerAIPlatformPlugins(DESKTOP_AI_PLUGINS);
  registered = true;
}

ensureDesktopFeaturesRegistered();
