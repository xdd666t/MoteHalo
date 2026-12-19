import type { AppEnvironment } from "@motehalo/app-desktop-ipc";

export type UsageModalTab = "overview" | "weekly_history" | "requests" | "errors" | "quota" | string;

export function buildPlatformUsageWindowURL(
  platform: string,
  accountKey?: string,
  tab: UsageModalTab = "",
): string {
  const params = new URLSearchParams();
  params.set("view", "platform-usage");
  params.set("platform", platform.trim().toLowerCase());
  const cleanAccount = (accountKey ?? "").trim();
  if (cleanAccount) {
    params.set("account", cleanAccount);
  }
  const cleanTab = (tab ?? "").trim().toLowerCase();
  if (cleanTab) {
    params.set("tab", cleanTab);
  }
  return `/?${params.toString()}`;
}

export async function openPlatformUsageWindow(
  env: AppEnvironment,
  platform: string,
  accountKey?: string,
  tab: UsageModalTab = "",
): Promise<boolean> {
  const cleanPlatform = platform.trim().toLowerCase();
  const cleanAccount = (accountKey ?? "").trim();
  const cleanTab = (tab ?? "").trim().toLowerCase();
  try {
    const res = await env.backend.call("ai.openUsageWindow", {
      platform: cleanPlatform,
      accountKey: cleanAccount,
      tab: cleanTab,
    });
    if (res?.standalone) {
      return true;
    }
  } catch {
    // 浏览器联调或无桌面宿主环境时降级为浏览器新窗口
  }
  const isJsdom = typeof navigator !== "undefined" && /jsdom/i.test(navigator.userAgent);
  if (!isJsdom && typeof window !== "undefined" && typeof window.open === "function") {
    const url = buildPlatformUsageWindowURL(cleanPlatform, cleanAccount, cleanTab);
    window.open(url, "motehalo_ai_platform_usage", "width=1080,height=740,resizable=yes");
  }
  return false;
}
