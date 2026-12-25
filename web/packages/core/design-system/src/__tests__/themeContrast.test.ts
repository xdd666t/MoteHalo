// @vitest-environment node
import { describe, expect, it } from "vitest";
import { AccentPresets, computeAccentTextColor, computeOnAccentColor, hexWithAlpha } from "../theme";

function hexLum(hex: string): number {
  const c = hex.replace("#", "").trim();
  const rgb = [0, 2, 4].map((i) => Number.parseInt(c.slice(i, i + 2), 16) / 255);
  const [r, g, b] = rgb.map((s) => (s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function cr(a: string, b: string): number {
  const l1 = hexLum(a);
  const l2 = hexLum(b);
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

function blendOver(fgHex: string, alpha: number, bgHex: string): string {
  const fg = [0, 2, 4].map((i) => Number.parseInt(fgHex.replace("#", "").slice(i, i + 2), 16));
  const bg = [0, 2, 4].map((i) => Number.parseInt(bgHex.replace("#", "").slice(i, i + 2), 16));
  const hex = fg
    .map((v, idx) => Math.round(v * alpha + bg[idx] * (1 - alpha)).toString(16).padStart(2, "0"))
    .join("");
  return `#${hex}`;
}

describe("WCAG accent contrast helper", () => {
  it("selects crisp dark text on bright colors and white text on deep colors", () => {
    expect(computeOnAccentColor("#2563EB")).toBe("#FFFFFF");
    expect(computeOnAccentColor("#0F172A")).toBe("#FFFFFF");
    expect(computeOnAccentColor("#FDE047")).toBe("#0F172A");
    expect(computeOnAccentColor("#67E8F9")).toBe("#0F172A");
    expect(computeOnAccentColor("#D97706")).toBe("#0F172A");
    expect(computeOnAccentColor("#0D9488")).toBe("#0F172A");
    expect(computeOnAccentColor("#10B981")).toBe("#0F172A");
    expect(computeOnAccentColor("#EAB308")).toBe("#0F172A");
  });

  it("derives valid rgba soft tints without relying on color-mix", () => {
    expect(hexWithAlpha("#2563EB", 0.12)).toBe("rgba(37, 99, 235, 0.12)");
  });

  it("guarantees >= 4.5:1 WCAG AA contrast for tertiary tokens and accent text in both light and dark modes", () => {
    // 浅色/深色中性三级文字令牌
    for (const bg of ["#ffffff", "#f6f8fb", "#f5f7fb", "#eef1f6"]) {
      expect(cr("#5c687a", bg)).toBeGreaterThanOrEqual(4.5);
    }
    for (const bg of ["#111622", "#161d2b", "#1d2638", "#253046"]) {
      expect(cr("#8ea0ba", bg)).toBeGreaterThanOrEqual(4.5);
    }
    // 默认钴蓝实心按钮保持白字 >= 4.5:1，同时 onAccent 与文本态强调色在全预设及亮色自定义色下双主题均 >= 4.5:1
    expect(cr("#2563eb", "#ffffff")).toBeGreaterThanOrEqual(4.5);
    const testedAccents = [
      ...AccentPresets,
      { id: "emerald", label: "e", hex: "#10B981" },
      { id: "yellow-500", label: "y5", hex: "#EAB308" },
      { id: "yellow", label: "y", hex: "#FDE047" },
      { id: "slate", label: "s", hex: "#0F172A" },
    ];
    for (const preset of testedAccents) {
      const onAccent = computeOnAccentColor(preset.hex);
      expect(cr(onAccent, preset.hex)).toBeGreaterThanOrEqual(4.5);
      const lightText = computeAccentTextColor(preset.hex, false);
      const darkText = computeAccentTextColor(preset.hex, true);
      for (const bg of ["#ffffff", "#f6f8fb", "#eef1f6"]) {
        expect(cr(lightText, bg)).toBeGreaterThanOrEqual(4.5);
      }
      for (const bg of ["#161d2b", "#1d2638", "#253046"]) {
        expect(cr(darkText, bg)).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("guarantees >= 4.5:1 WCAG AA contrast for semantic text tokens and pill count badges in light and dark modes", () => {
    const lightSemanticText = ["#166534", "#92400e", "#be123c", "#6d28d9"];
    const lightSolidBgs = ["#ffffff", "#f6f8fb", "#f5f7fb", "#eef1f6"];
    const lightSoftBgs = [
      blendOver("#16a34a", 0.11, "#ffffff"),
      blendOver("#16a34a", 0.11, "#f6f8fb"),
      blendOver("#d97706", 0.12, "#ffffff"),
      blendOver("#d97706", 0.12, "#f6f8fb"),
      blendOver("#e11d48", 0.09, "#ffffff"),
      blendOver("#e11d48", 0.09, "#f6f8fb"),
      blendOver("#7c3aed", 0.1, "#ffffff"),
      blendOver("#7c3aed", 0.1, "#f6f8fb"),
    ];
    for (const fg of lightSemanticText) {
      for (const bg of [...lightSolidBgs, ...lightSoftBgs]) {
        expect(cr(fg, bg)).toBeGreaterThanOrEqual(4.5);
      }
    }
    // 筛选胶囊未激活计数徽标（#4b5563 on #dce2ec）
    expect(cr("#4b5563", "#dce2ec")).toBeGreaterThanOrEqual(4.5);

    const darkSemanticText = ["#4ade80", "#fbbf24", "#fda4af", "#c4b5fd"];
    const darkSolidBgs = ["#111622", "#161d2b", "#1d2638", "#253046"];
    const darkSoftBgs = [
      blendOver("#22c55e", 0.16, "#161d2b"),
      blendOver("#f59e0b", 0.18, "#161d2b"),
      blendOver("#fb7185", 0.16, "#161d2b"),
      blendOver("#a78bfa", 0.18, "#161d2b"),
    ];
    for (const fg of darkSemanticText) {
      for (const bg of [...darkSolidBgs, ...darkSoftBgs]) {
        expect(cr(fg, bg)).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
