export const copilotEnUS = {
  manifest: {
    description: "GitHub Copilot device-code OAuth, Premium/Chat/Inline quotas, and encrypted VS Code multi-instance switching",
  },
  plugin: {
    localImportDesc:
      "Decrypts the GitHub session stored in local VS Code state.vscdb and fetches Premium / Chat / Inline quotas right after import.",
    tokenImportPlaceholder: "Paste GitHub OAuth token (gho_/ghu_/ghp_) or Cockpit export JSON",
    oauthButtonLabel: "GitHub Device-Code Sign-in",
    isolationHint:
      "Isolated --user-data-dir + VS Code Electron SafeStorage encrypted writeback + local proxy bridge; reclaims latest token on stop.",
    refreshTagPremium: "Premium requests",
    refreshTagChat: "Chat / Inline quota",
    refreshTagReset: "Cycle reset tracking",
    refreshTransportDesc:
      "Calls GitHub's official copilot_internal/v2/token and /user endpoints for plan, premium model quota, and reset date.",
    refreshSkipRuleDesc: "Automatically skips accounts requiring re-authorization or disabled.",
    autoGuardSwitchDesc: "Skips accounts requiring re-auth and picks the healthy account with the highest remaining quota for VS Code",
    chipPremium: "Prem",
    chipQuota: "Quota",
  },
  common: {
    unlimited: "Unlimited",
    infinite: "Unlimited",
    remainingPct: "{{pct}}% left",
    pendingRefresh: "Pending refresh",
    reauthNeeded: "Re-auth needed",
    reauthBtn: "Re-authorize",
    active: "Active",
    resetIn: "Resets in {{wait}}",
    normal: "Healthy",
    refreshingQuota: "Refreshing quota",
    pendingRefreshQuota: "Quota pending refresh",
  },
  card: {
    chatDisabled: "Chat disabled",
    copyLabel: "Copy GitHub account",
    quotaLabel: "Copilot Quota",
    switchActiveTitle: "Already active; click to re-apply and restart VS Code",
    switchTitle: "Switch to this account and restart VS Code",
  },
  detail: {
    githubUsername: "GitHub Username",
    plan: "Plan",
    email: "Email",
    resetAt: "Reset Time",
  },
  overview: {
    premiumModels: "Premium Models",
    copilotQuota: "Copilot Quota",
    noQuotaHint: "Quota not fetched yet; click Refresh at top right",
  },
  linkage: {
    title: "GitHub Copilot External Tool Linkage",
    syncOpenCodeTitle: "Sync to OpenCode (github-copilot) on switch",
    syncOpenCodeDesc: "Atomically updates the github-copilot credential in OpenCode auth.json when switching accounts",
    syncOpenCodeAria: "Sync to OpenCode github-copilot on switch",
  },
} as const;
