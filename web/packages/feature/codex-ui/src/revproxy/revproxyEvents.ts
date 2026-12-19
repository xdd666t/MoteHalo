import type { CodexRevProxyModalTab } from "./types";

export interface RevProxyOpenDetail {
  readonly tab?: CodexRevProxyModalTab;
}

export interface RevProxyRiskRequestDetail {
  readonly launchCodex: boolean;
}

const OPEN_EVENT = "motehalo:codex-revproxy-open";
const RISK_EVENT = "motehalo:codex-revproxy-risk-start";
const OAUTH_BIND_EVENT = "motehalo:codex-revproxy-oauth-bind";

export function dispatchOpenCodexRevProxyConsole(tab?: CodexRevProxyModalTab): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent<RevProxyOpenDetail>(OPEN_EVENT, { detail: { tab } }));
}

export function subscribeOpenCodexRevProxyConsole(
  handler: (detail: RevProxyOpenDetail) => void,
): () => void {
  if (typeof window === "undefined") return () => {};
  const listener = (ev: Event) => {
    const ce = ev as CustomEvent<RevProxyOpenDetail>;
    handler(ce.detail ?? {});
  };
  window.addEventListener(OPEN_EVENT, listener);
  return () => window.removeEventListener(OPEN_EVENT, listener);
}

export function dispatchRequestCodexRevProxyStart(launchCodex: boolean): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(
    new CustomEvent<RevProxyRiskRequestDetail>(RISK_EVENT, { detail: { launchCodex } }),
  );
}

export function subscribeRequestCodexRevProxyStart(
  handler: (detail: RevProxyRiskRequestDetail) => void,
): () => void {
  if (typeof window === "undefined") return () => {};
  const listener = (ev: Event) => {
    const ce = ev as CustomEvent<RevProxyRiskRequestDetail>;
    handler(ce.detail ?? { launchCodex: true });
  };
  window.addEventListener(RISK_EVENT, listener);
  return () => window.removeEventListener(RISK_EVENT, listener);
}

export function dispatchOpenCodexRevProxyOAuthBind(): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent(OAUTH_BIND_EVENT));
}

export function subscribeOpenCodexRevProxyOAuthBind(handler: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  const listener = () => handler();
  window.addEventListener(OAUTH_BIND_EVENT, listener);
  return () => window.removeEventListener(OAUTH_BIND_EVENT, listener);
}
