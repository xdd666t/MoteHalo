export const updaterEnUS = {
  dialog: {
    forceTitle: "Required MoteHalo Update",
    newVersionTitle: "MoteHalo Update Available",
    titleForce: "Important Update Available",
    titleReady: "Update Ready to Install",
    titleFailed: "Update Failed",
    titleAvailable: "New Version Available",
    forceBadge: "Required",
    currentVersion: "Current v{{version}}",
    latestVersion: "Latest v{{version}}",
    closeAria: "Close dialog",
    releaseNotesHeading: "Release Notes",
    defaultReleaseNotes: "General improvements and bug fixes.",
    skipVersion: "Skip This Version",
    later: "Later",
  },
  banner: {
    failed: "Failed to download or verify the update package. Please retry.",
    installing: "Restarting MoteHalo to apply the update...",
    ready: "Ed25519 signature verified and staged locally. Restart to apply.",
    downloading: "Downloading and verifying update package in the background...",
    available: "A new version is available. Click below to download and update.",
  },
  buttons: {
    retry: "Retry Check",
    restarting: "Restarting...",
    downloading: "Downloading...",
    downloadNow: "Update Now",
    installNow: "Restart & Update",
  },
} as const;

export default updaterEnUS;
