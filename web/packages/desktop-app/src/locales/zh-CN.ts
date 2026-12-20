import { registerI18nNamespace } from "@motehalo/core-i18n";

export const desktopAppZhCN = {
  errorBoundary: {
    title: "应用界面渲染异常",
    description: "窗口遇到意外错误，点击下方按钮即可重新加载恢复。",
    reloadWindow: "重新加载窗口",
  },
} as const;

registerI18nNamespace({
  ns: "desktopApp",
  zhCN: desktopAppZhCN,
  loadEnUS: () => import("./en-US"),
});
