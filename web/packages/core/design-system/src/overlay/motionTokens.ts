export type MoteOverlayMotion =
  | "modal"
  | "palette"
  | "drawer-right"
  | "drawer-left"
  | "lightbox"
  | "popover";

export const MOTE_MOTION = {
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

export function getOverlayEnterMs(motion: MoteOverlayMotion = "modal"): number {
  switch (motion) {
    case "palette":
      return MOTE_MOTION.paletteEnterMs;
    case "drawer-right":
    case "drawer-left":
      return MOTE_MOTION.drawerEnterMs;
    case "lightbox":
      return MOTE_MOTION.lightboxEnterMs;
    case "popover":
      return MOTE_MOTION.popoverEnterMs;
    default:
      return MOTE_MOTION.modalEnterMs;
  }
}

export function getOverlayExitMs(motion: MoteOverlayMotion = "modal"): number {
  switch (motion) {
    case "palette":
      return MOTE_MOTION.paletteExitMs;
    case "drawer-right":
    case "drawer-left":
      return MOTE_MOTION.drawerExitMs;
    case "lightbox":
      return MOTE_MOTION.lightboxExitMs;
    case "popover":
      return MOTE_MOTION.popoverExitMs;
    default:
      return MOTE_MOTION.modalExitMs;
  }
}

export function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export function resolveMoteBackdropColor(kind: "default" | "lightbox" = "default"): string {
  if (typeof document !== "undefined") {
    const varName = kind === "lightbox" ? "--mote-backdrop-lightbox" : "--mote-backdrop";
    const computed = getComputedStyle(document.documentElement).getPropertyValue(varName).trim();
    if (computed) return computed;
    const isDark = document.documentElement.getAttribute("data-theme") === "dark";
    if (kind === "lightbox") {
      return isDark ? MOTE_MOTION.backdropLightboxDark : MOTE_MOTION.backdropLightboxLight;
    }
    return isDark ? MOTE_MOTION.backdropDark : MOTE_MOTION.backdropLight;
  }
  return kind === "lightbox" ? MOTE_MOTION.backdropLightboxLight : MOTE_MOTION.backdropLight;
}
