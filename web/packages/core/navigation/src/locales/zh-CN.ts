import { registerI18nNamespace } from "@motehalo/core-i18n";

export const navigationZhCN = {
  toolbox: {
    label: "百宝箱",
    shortLabel: "百宝箱",
    description: "浏览、搜索全部功能并自定义固定到侧边栏",
  },
  dropSummary: {
    images: "{{count}} 张图片",
    docs: "{{count}} 份文档",
    media: "{{count}} 个音视频",
    archives: "{{count}} 个归档",
    localFiles: "{{count}} 个本地文件",
  },
} as const;

registerI18nNamespace({
  ns: "navigation",
  zhCN: navigationZhCN,
  loadEnUS: () => import("./en-US"),
});
