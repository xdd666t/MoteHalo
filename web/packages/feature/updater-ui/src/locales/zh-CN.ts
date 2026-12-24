import { registerI18nNamespace } from "@motehalo/core-i18n";

export const updaterZhCN = {
  dialog: {
    forceTitle: "必须更新 MoteHalo",
    newVersionTitle: "发现 MoteHalo 新版本",
    titleForce: "发现重要版本更新",
    titleReady: "新版本已准备就绪",
    titleFailed: "应用更新失败",
    titleAvailable: "发现新版本",
    forceBadge: "强制更新",
    currentVersion: "当前 v{{version}}",
    latestVersion: "最新 v{{version}}",
    closeAria: "关闭弹窗",
    releaseNotesHeading: "更新内容",
    defaultReleaseNotes: "常规体验优化与问题修复",
    skipVersion: "跳过此版本",
    later: "稍后更新",
  },
  banner: {
    failed: "更新包下载或签名校验失败，请重试。",
    installing: "正在重启 MoteHalo 以应用新版...",
    ready: "已完成 Ed25519 验签与本地热替换，重启即可生效。",
    downloading: "正在后台下载并校验更新包...",
    available: "检测到可用新版本，点击下方按钮立即下载更新。",
  },
  buttons: {
    retry: "重试检查",
    restarting: "正在重启...",
    downloading: "正在下载...",
    downloadNow: "立即更新",
    installNow: "立即重启更新",
  },
} as const;

registerI18nNamespace({
  ns: "updater",
  zhCN: updaterZhCN,
  loadEnUS: () => import("./en-US"),
});
