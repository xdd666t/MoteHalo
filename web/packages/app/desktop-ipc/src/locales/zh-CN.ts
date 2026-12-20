import { registerI18nNamespace } from "@motehalo/core-i18n";

export const desktopIpcZhCN = {
  errors: {
    stageFileFailed: "暂存本地文件失败 ({{name}})",
    rpcCallFailed: "RPC 调用失败 ({{method}})",
  },
} as const;

registerI18nNamespace({
  ns: "desktopIpc",
  zhCN: desktopIpcZhCN,
  loadEnUS: () => import("./en-US"),
});
