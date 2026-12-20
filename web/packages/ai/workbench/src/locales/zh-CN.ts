import { registerI18nNamespace } from "@motehalo/core-i18n";
import { workbenchCoreZhCN } from "./core.zh-CN";
import { workbenchDialogsZhCN } from "./dialogs.zh-CN";
import { workbenchInfraZhCN } from "./infra.zh-CN";
import { workbenchPanelsZhCN } from "./panels.zh-CN";

export const aiWorkbenchZhCN = {
  ...workbenchCoreZhCN,
  ...workbenchDialogsZhCN,
  ...workbenchInfraZhCN,
  ...workbenchPanelsZhCN,
} as const;

registerI18nNamespace({
  ns: "aiWorkbench",
  zhCN: aiWorkbenchZhCN,
  loadEnUS: async () => (await import("./en-US")).aiWorkbenchEnUS,
});
