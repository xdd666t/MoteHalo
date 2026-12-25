import React, { createContext, useContext, useEffect, useMemo, useRef, useState } from "react";

import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";

export type MoteHaloThemeMode = "system" | "light" | "dark";

export interface AccentPreset {
  readonly id: string;
  readonly label: string;
  readonly hex: string;
}

export const AccentPresets: readonly AccentPreset[] = [
  { id: "cobalt", get label() { return t("designSystem:accent.cobalt"); }, hex: "#2563EB" },
  { id: "indigo", get label() { return t("designSystem:accent.indigo"); }, hex: "#4F46E5" },
  { id: "teal", get label() { return t("designSystem:accent.teal"); }, hex: "#0D9488" },
  { id: "violet", get label() { return t("designSystem:accent.violet"); }, hex: "#7C3AED" },
  { id: "rose", get label() { return t("designSystem:accent.rose"); }, hex: "#E11D48" },
  { id: "amber", get label() { return t("designSystem:accent.amber"); }, hex: "#D97706" },
];

export interface MoteHaloThemeState {
  readonly themeMode: MoteHaloThemeMode;
  readonly resolvedDark: boolean;
  readonly accentColor: string;
  readonly fontSize: 14 | 16 | 18;
  readonly uiScale: number;
  readonly applyAppearance: (patch: {
    themeMode?: MoteHaloThemeMode;
    accentColor?: string;
    fontSize?: 14 | 16 | 18;
    uiScale?: number;
  }) => void;
}

function parseHexRgb(hex: string): [number, number, number] {
  const clean = hex.replace("#", "").trim();
  const full =
    clean.length === 3
      ? clean
          .split("")
          .map((c) => c + c)
          .join("")
      : clean.padEnd(6, "0").slice(0, 6);
  const r = Number.parseInt(full.slice(0, 2), 16);
  const g = Number.parseInt(full.slice(2, 4), 16);
  const b = Number.parseInt(full.slice(4, 6), 16);
  return [Number.isNaN(r) ? 37 : r, Number.isNaN(g) ? 99 : g, Number.isNaN(b) ? 235 : b];
}

function rgbTriplet(hex: string): string {
  const [r, g, b] = parseHexRgb(hex);
  return `${r} ${g} ${b}`;
}

function mixRgbTriplet(hex: string, baseHex: string, ratio: number): string {
  const [r1, g1, b1] = parseHexRgb(hex);
  const [r2, g2, b2] = parseHexRgb(baseHex);
  const r = Math.round(r1 * ratio + r2 * (1 - ratio));
  const g = Math.round(g1 * ratio + g2 * (1 - ratio));
  const b = Math.round(b1 * ratio + b2 * (1 - ratio));
  return `${r} ${g} ${b}`;
}

function relativeLuminance(r: number, g: number, b: number): number {
  const toLinear = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * toLinear(r) + 0.7152 * toLinear(g) + 0.0722 * toLinear(b);
}

export function computeOnAccentColor(hex: string): string {
  const [r, g, b] = parseHexRgb(hex);
  const lum = relativeLuminance(r, g, b);
  const whiteContrast = contrastRatio(lum, relativeLuminance(255, 255, 255));
  const darkContrast = contrastRatio(lum, relativeLuminance(15, 23, 42));
  return darkContrast >= whiteContrast ? "#0F172A" : "#FFFFFF";
}

function contrastRatio(lumA: number, lumB: number): number {
  const hi = Math.max(lumA, lumB);
  const lo = Math.min(lumA, lumB);
  return (hi + 0.05) / (lo + 0.05);
}

function rgbToHex(r: number, g: number, b: number): string {
  const clamp = (v: number) => Math.max(0, Math.min(255, Math.round(v)));
  return `#${clamp(r).toString(16).padStart(2, "0")}${clamp(g).toString(16).padStart(2, "0")}${clamp(b).toString(16).padStart(2, "0")}`;
}

function mixHex(a: string, b: string, ratioA: number): string {
  const [r1, g1, b1] = parseHexRgb(a);
  const [r2, g2, b2] = parseHexRgb(b);
  return rgbToHex(
    r1 * ratioA + r2 * (1 - ratioA),
    g1 * ratioA + g2 * (1 - ratioA),
    b1 * ratioA + b2 * (1 - ratioA),
  );
}

/**
 * 推导满足 WCAG AA (>= 4.6:1) 的文本态强调色（保留 --motehalo-accent 实心填充不变，避免白字按钮降对比）。
 */
export function computeAccentTextColor(hex: string, resolvedDark: boolean): string {
  const clean = hex.trim().toLowerCase();
  if (clean === "#2563eb" || clean === "2563eb") {
    return resolvedDark ? "#6caeff" : "#1d4ed8";
  }
  const refBgs = resolvedDark
    ? [parseHexRgb("#161d2b"), parseHexRgb("#1d2638"), parseHexRgb("#253046")]
    : [parseHexRgb("#ffffff"), parseHexRgb("#f6f8fb"), parseHexRgb("#eef1f6")];
  const minContrast = (candidateHex: string) => {
    const [r, g, b] = parseHexRgb(candidateHex);
    const l = relativeLuminance(r, g, b);
    return Math.min(...refBgs.map(([br, bg, bb]) => contrastRatio(l, relativeLuminance(br, bg, bb))));
  };
  if (minContrast(hex) >= 4.6) {
    return hex;
  }
  const target = resolvedDark ? "#ffffff" : "#0f172a";
  for (let step = 1; step <= 20; step += 1) {
    const mixed = mixHex(target, hex, step * 0.05);
    if (minContrast(mixed) >= 4.6) {
      return mixed;
    }
  }
  return target;
}

export function adjustHexBrightness(hex: string, factor: number): string {
  const [r, g, b] = parseHexRgb(hex);
  const clamp = (v: number) => Math.max(0, Math.min(255, Math.round(v)));
  const nr = clamp(r * factor);
  const ng = clamp(g * factor);
  const nb = clamp(b * factor);
  return `#${nr.toString(16).padStart(2, "0")}${ng.toString(16).padStart(2, "0")}${nb.toString(16).padStart(2, "0")}`;
}

export function hexWithAlpha(hex: string, alpha: number): string {
  const [r, g, b] = parseHexRgb(hex);
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

const ThemeContext = createContext<MoteHaloThemeState | null>(null);

export const MoteHaloThemeProvider: React.FC<{
  readonly initialThemeMode?: MoteHaloThemeMode;
  readonly initialAccentColor?: string;
  readonly initialFontSize?: 14 | 16 | 18;
  readonly initialUIScale?: number;
  readonly children: React.ReactNode;
}> = ({
  initialThemeMode = "system",
  initialAccentColor = "#2563EB",
  initialFontSize = 14,
  initialUIScale = 100,
  children,
}) => {
  const [themeMode, setThemeMode] = useState<MoteHaloThemeMode>(initialThemeMode);
  const [accentColor, setAccentColor] = useState<string>(initialAccentColor);
  const [fontSize, setFontSize] = useState<14 | 16 | 18>(initialFontSize);
  const [uiScale, setUIScale] = useState<number>(initialUIScale);
  const [systemDark, setSystemDark] = useState<boolean>(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
    return window.matchMedia("(prefers-color-scheme: dark)").matches;
  });

  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const listener = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener("change", listener);
    return () => mq.removeEventListener("change", listener);
  }, []);

  const resolvedDark = themeMode === "dark" || (themeMode === "system" && systemDark);
  const prevResolvedDarkRef = useRef<boolean | null>(null);

  useEffect(() => {
    if (typeof document === "undefined") return;
    const root = document.documentElement;
    const themeChanged =
      prevResolvedDarkRef.current !== null && prevResolvedDarkRef.current !== resolvedDark;
    prevResolvedDarkRef.current = resolvedDark;

    let raf1 = 0;
    let raf2 = 0;
    let fallbackTimer = 0;
    const clearSwitchingFlag = () => {
      root.removeAttribute("data-theme-switching");
      if (raf1) {
        cancelAnimationFrame(raf1);
        raf1 = 0;
      }
      if (raf2) {
        cancelAnimationFrame(raf2);
        raf2 = 0;
      }
      if (fallbackTimer) {
        window.clearTimeout(fallbackTimer);
        fallbackTimer = 0;
      }
    };

    if (themeChanged) {
      root.setAttribute("data-theme-switching", "true");
    }

    root.dataset.theme = resolvedDark ? "dark" : "light";
    root.classList.toggle("dark", resolvedDark);
    const hoverHex = adjustHexBrightness(accentColor, resolvedDark ? 1.12 : 0.88);
    const onAccentHex = computeOnAccentColor(accentColor);
    const accentTextHex = computeAccentTextColor(accentColor, resolvedDark);
    root.style.setProperty("--motehalo-accent", accentColor);
    root.style.setProperty("--motehalo-accent-hover", hoverHex);
    root.style.setProperty("--motehalo-accent-text", accentTextHex);
    root.style.setProperty("--motehalo-accent-soft", hexWithAlpha(accentColor, resolvedDark ? 0.2 : 0.1));
    root.style.setProperty("--motehalo-accent-soft-strong", hexWithAlpha(accentColor, resolvedDark ? 0.3 : 0.16));
    root.style.setProperty("--motehalo-accent-ring", hexWithAlpha(accentColor, resolvedDark ? 0.44 : 0.28));
    root.style.setProperty("--motehalo-on-accent", onAccentHex);
    root.style.setProperty("--motehalo-font-size-base", `${fontSize}px`);
    // 同步 RGB 通道语义变量，使所有界面元素统一跟随 MoteHalo 单骨架与 360° 色轮
    root.style.setProperty("--color-accent", rgbTriplet(accentColor));
    root.style.setProperty("--color-accent-hover", rgbTriplet(hoverHex));
    root.style.setProperty("--color-accent-contrast", rgbTriplet(onAccentHex));
    root.style.setProperty(
      "--color-accent-soft",
      mixRgbTriplet(accentColor, resolvedDark ? "#181e2b" : "#ffffff", resolvedDark ? 0.24 : 0.13),
    );
    root.style.setProperty("--color-accent-ink", rgbTriplet(accentTextHex));
    // 严格通过根字号 rem 缩放界面，严禁 :root { zoom }
    const scaledRem = (16 * Math.max(85, Math.min(130, uiScale))) / 100;
    root.style.fontSize = `${scaledRem}px`;

    if (themeChanged) {
      // 强制同步重排确保新色值在禁过渡帧内立即生效，再于双 rAF（或超时兜底）后恢复过渡
      void root.offsetHeight;
      if (typeof window !== "undefined" && typeof window.requestAnimationFrame === "function") {
        raf1 = window.requestAnimationFrame(() => {
          raf1 = 0;
          raf2 = window.requestAnimationFrame(() => {
            raf2 = 0;
            clearSwitchingFlag();
          });
        });
      }
      if (typeof window !== "undefined") {
        fallbackTimer = window.setTimeout(clearSwitchingFlag, 120);
      }
    }

    return () => {
      if (themeChanged) {
        clearSwitchingFlag();
      }
    };
  }, [resolvedDark, accentColor, fontSize, uiScale]);

  const applyAppearance = React.useCallback(
    (patch: {
      themeMode?: MoteHaloThemeMode;
      accentColor?: string;
      fontSize?: 14 | 16 | 18;
      uiScale?: number;
    }) => {
      if (patch.themeMode !== undefined) setThemeMode(patch.themeMode);
      if (patch.accentColor !== undefined) setAccentColor(patch.accentColor);
      if (patch.fontSize !== undefined) setFontSize(patch.fontSize);
      if (patch.uiScale !== undefined) setUIScale(patch.uiScale);
    },
    [],
  );

  const value = useMemo<MoteHaloThemeState>(
    () => ({
      themeMode,
      resolvedDark,
      accentColor,
      fontSize,
      uiScale,
      applyAppearance,
    }),
    [themeMode, resolvedDark, accentColor, fontSize, uiScale, applyAppearance],
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
};

export function useOptionalMoteHaloTheme(): MoteHaloThemeState | null {
  return useContext(ThemeContext);
}

export function useMoteHaloTheme(): MoteHaloThemeState {
  const ctx = useContext(ThemeContext);
  if (!ctx) {
    throw new Error("useMoteHaloTheme must be used inside MoteHaloThemeProvider");
  }
  return ctx;
}
