import { workbenchCoreEnUS } from "./core.en-US";
import { workbenchDialogsEnUS } from "./dialogs.en-US";
import { workbenchInfraEnUS } from "./infra.en-US";
import { workbenchPanelsEnUS } from "./panels.en-US";

export const aiWorkbenchEnUS = {
  ...workbenchCoreEnUS,
  ...workbenchDialogsEnUS,
  ...workbenchInfraEnUS,
  ...workbenchPanelsEnUS,
} as const;
