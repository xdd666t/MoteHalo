// @vitest-environment node
import { describe, expect, it } from "vitest";
import { computeOnAccentColor, hexWithAlpha } from "../theme";

describe("WCAG accent contrast helper", () => {
  it("selects crisp dark text on bright colors and white text on deep colors", () => {
    expect(computeOnAccentColor("#2563EB")).toBe("#FFFFFF");
    expect(computeOnAccentColor("#0F172A")).toBe("#FFFFFF");
    expect(computeOnAccentColor("#FDE047")).toBe("#0F172A");
    expect(computeOnAccentColor("#67E8F9")).toBe("#0F172A");
  });

  it("derives valid rgba soft tints without relying on color-mix", () => {
    expect(hexWithAlpha("#2563EB", 0.12)).toBe("rgba(37, 99, 235, 0.12)");
  });
});
