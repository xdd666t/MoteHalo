import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { TraeVariant } from "./types";

export function isTraeCNVariant(variant?: string): boolean {
  const v = (variant ?? "").trim().toLowerCase();
  return v === "trae_cn" || v === "trae_solo_cn";
}

export function formatTraeVariantLabel(variant?: string): string {
  switch ((variant ?? "").trim().toLowerCase()) {
    case "trae_cn":
      return t("trae:variant.cnShort");
    case "trae":
      return t("trae:variant.globalShort");
    case "trae_solo_cn":
      return t("trae:variant.soloCnShort");
    case "trae_solo":
      return t("trae:variant.soloGlobalShort");
    default:
      return t("trae:variant.cnShort");
  }
}

export function formatUSD(val: number | undefined): string {
  if (val === undefined || !Number.isFinite(val)) return "$0.00";
  return `$${val.toFixed(2)}`;
}

export const TraeVariantOptions: readonly { readonly id: TraeVariant; readonly label: string }[] = [
  {
    id: "trae_cn",
    get label() {
      return t("trae:variant.cnOption");
    },
  },
  {
    id: "trae",
    get label() {
      return t("trae:variant.globalOption");
    },
  },
  {
    id: "trae_solo_cn",
    get label() {
      return t("trae:variant.soloCnShort");
    },
  },
  {
    id: "trae_solo",
    get label() {
      return t("trae:variant.soloGlobalShort");
    },
  },
];
