import { registerI18nNamespace } from "@motehalo/core-i18n";

export const designSystemZhCN = {
  accent: {
    cobalt: "深海钴蓝",
    indigo: "静谧靛青",
    teal: "冷泉碧青",
    violet: "星云紫罗",
    rose: "绯红珊瑚",
    amber: "琥珀暖金",
  },
  window: {
    minimize: "最小化",
    maximize: "最大化",
    maximizeWindow: "最大化窗口",
    restore: "还原",
    restoreWindow: "还原窗口",
    closeWindow: "关闭窗口",
  },
  search: {
    placeholder: "搜索...",
    clear: "清空搜索",
  },
  overlay: {
    dialogAriaLabel: "弹窗",
    closeDialog: "关闭弹窗",
    closeDrawer: "关闭抽屉",
    confirm: "确认",
    cancel: "取消",
  },
  errorBoundary: {
    title: "当前页面渲染异常",
    chunkDescription: "页面静态资源版本已变更或加载中断，重新加载窗口即可恢复。",
    description: "组件渲染时遇到意外错误，已自动隔离以防整窗白屏。",
    reloadWindow: "重新加载窗口",
    retry: "重试加载",
  },
} as const;

registerI18nNamespace({
  ns: "designSystem",
  zhCN: designSystemZhCN,
  loadEnUS: () => import("./en-US"),
});
