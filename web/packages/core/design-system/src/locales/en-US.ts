export const designSystemEnUS = {
  accent: {
    cobalt: "Ocean Cobalt",
    indigo: "Quiet Indigo",
    teal: "Cool Teal",
    violet: "Nebula Violet",
    rose: "Coral Rose",
    amber: "Warm Amber",
  },
  window: {
    minimize: "Minimize",
    maximize: "Maximize",
    maximizeWindow: "Maximize window",
    restore: "Restore",
    restoreWindow: "Restore window",
    closeWindow: "Close window",
  },
  search: {
    placeholder: "Search...",
    clear: "Clear search",
  },
  overlay: {
    dialogAriaLabel: "Dialog",
    closeDialog: "Close dialog",
    closeDrawer: "Close drawer",
    confirm: "Confirm",
    cancel: "Cancel",
  },
  errorBoundary: {
    title: "Page Rendering Error",
    chunkDescription: "Static assets changed or failed to load. Reload the window to recover.",
    description: "An unexpected error occurred while rendering this section and was isolated to prevent a blank window.",
    reloadWindow: "Reload Window",
    retry: "Retry",
  },
} as const;

export default designSystemEnUS;
