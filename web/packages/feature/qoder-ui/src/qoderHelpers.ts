import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { QoderChannel } from "./types";

export function isQoderCNChannel(channel?: string): boolean {
  const c = (channel ?? "").trim().toLowerCase();
  return c === "qoder_cn" || c === "" || c === "cn";
}

export function formatQoderChannelLabel(channel?: string): string {
  return isQoderCNChannel(channel) ? t("qoder:channel.cnShort") : t("qoder:channel.globalShort");
}

export const QoderChannelOptions: readonly { readonly id: QoderChannel; readonly label: string }[] = [
  {
    id: "qoder_cn",
    get label() {
      return t("qoder:channel.cnOption");
    },
  },
  {
    id: "qoder",
    get label() {
      return t("qoder:channel.globalOption");
    },
  },
];
