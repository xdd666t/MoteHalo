export type MoteHaloOverlayMotion =
  | "modal"
  | "palette"
  | "drawer-right"
  | "drawer-left"
  | "lightbox"
  | "popover";

export const MOTEHALO_MOTION = {
  modalEnterMs: 260,
  modalExitMs: 200,
  paletteEnterMs: 220,
  paletteExitMs: 170,
  drawerEnterMs: 280,
  drawerExitMs: 220,
  lightboxEnterMs: 250,
  lightboxExitMs: 190,
  popoverEnterMs: 180,
  popoverExitMs: 140,
  nudgeMs: 220,
  easingEnter: "cubic-bezier(0.16, 1, 0.3, 1)",
  easingExit: "cubic-bezier(0.4, 0, 0.2, 1)",
  backdropLight: "rgba(14, 18, 27, 0.46)",
  backdropDark: "rgba(6, 10, 18, 0.64)",
  backdropLightboxLight: "rgba(8, 11, 18, 0.82)",
  backdropLightboxDark: "rgba(4, 6, 12, 0.86)",
} as const;

export function getOverlayEnterMs(motion: MoteHaloOverlayMotion = "modal"): number {
  switch (motion) {
    case "palette":
      return MOTEHALO_MOTION.paletteEnterMs;
    case "drawer-right":
    case "drawer-left":
      return MOTEHALO_MOTION.drawerEnterMs;
    case "lightbox":
      return MOTEHALO_MOTION.lightboxEnterMs;
    case "popover":
      return MOTEHALO_MOTION.popoverEnterMs;
    default:
      return MOTEHALO_MOTION.modalEnterMs;
  }
}

export function getOverlayExitMs(motion: MoteHaloOverlayMotion = "modal"): number {
  switch (motion) {
    case "palette":
      return MOTEHALO_MOTION.paletteExitMs;
    case "drawer-right":
    case "drawer-left":
      return MOTEHALO_MOTION.drawerExitMs;
    case "lightbox":
      return MOTEHALO_MOTION.lightboxExitMs;
    case "popover":
      return MOTEHALO_MOTION.popoverExitMs;
    default:
      return MOTEHALO_MOTION.modalExitMs;
  }
}

export function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export function resolveMoteHaloBackdropColor(kind: "default" | "lightbox" = "default"): string {
  if (typeof document !== "undefined") {
    const varName = kind === "lightbox" ? "--motehalo-backdrop-lightbox" : "--motehalo-backdrop";
    const computed = getComputedStyle(document.documentElement).getPropertyValue(varName).trim();
    if (computed) return computed;
    const isDark = document.documentElement.getAttribute("data-theme") === "dark";
    if (kind === "lightbox") {
      return isDark ? MOTEHALO_MOTION.backdropLightboxDark : MOTEHALO_MOTION.backdropLightboxLight;
    }
    return isDark ? MOTEHALO_MOTION.backdropDark : MOTEHALO_MOTION.backdropLight;
  }
  return kind === "lightbox" ? MOTEHALO_MOTION.backdropLightboxLight : MOTEHALO_MOTION.backdropLight;
}
