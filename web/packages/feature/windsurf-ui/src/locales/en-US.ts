export const windsurfEnUS = {
  manifest: {
    description: "Dual Devin Auth & Firebase account switching, Prompt/Add-on credit tracking, and isolated instances for Windsurf",
  },
  plugin: {
    localImportDesc:
      "Scans local Devin and Windsurf state.vscdb (windsurfAuthStatus) and fetches Prompt / Add-on credits right after import.",
    tokenImportPlaceholder: "Paste auth1_ / devin-session-token$ / sk-ws- token or Cockpit export JSON",
    oauthButtonLabel: "Windsurf / Devin OAuth Sign-in",
    isolationHint:
      "Isolated --user-data-dir + transactional state.vscdb switching + sticky device fingerprint + local proxy bridge; auto-refreshes Devin ide_token on switch.",
    refreshTagDevin: "Devin Auth full-chain refresh",
    refreshTagCredits: "Prompt / Add-on credits",
    refreshTagFirebase: "Legacy Firebase support",
    refreshTransportDesc:
      "Devin accounts renew ide_token via auth1_ and call GetUserStatus; legacy Firebase accounts call GetPlanStatus.",
    refreshSkipRuleDesc: "Automatically skips accounts requiring re-authorization or disabled.",
    autoGuardSwitchDesc: "Skips accounts requiring re-auth and picks the healthy account with the highest remaining Prompt credit ratio",
  },
  common: {
    unlimited: "Unlimited",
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
    copyLabel: "Copy account ID",
    switchActiveTitle: "Already active; click to re-apply and restart Windsurf",
    switchTitle: "Switch to this account and restart Windsurf",
  },
  detail: {
    identity: "Account ID",
    plan: "Plan",
    authSystem: "Auth System",
    resetAt: "Cycle Reset",
  },
  overview: {
    noQuotaHint: "Quota not fetched yet; click Refresh at top right",
  },
  passwordLogin: {
    missingFields: "Enter Windsurf / Devin email and password",
    success: "Signed in via Devin Auth; account quota synced",
    failed: "Devin sign-in failed",
    title: "Devin Auth email & password sign-in (password is never stored)",
    emailPlaceholder: "Windsurf account email",
    passwordPlaceholder: "Password (used once to exchange for auth1_ token)",
    submitting: "Signing in...",
    submit: "Sign in & Import",
  },
} as const;
