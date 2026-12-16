import type { CodexRevProxyModalTab } from "./types";

export interface RevProxyOpenDetail {
  readonly tab?: CodexRevProxyModalTab;
}

export interface RevProxyRiskRequestDetail {
  readonly launchCodex: boolean;
}

const OPEN_EVENT = "mote:codex-revproxy-open";
const RISK_EVENT = "mote:codex-revproxy-risk-start";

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
