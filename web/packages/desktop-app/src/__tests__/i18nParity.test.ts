// @vitest-environment node
import { describe, expect, it } from "vitest";
import { auditI18nParity, type I18nResourceTree } from "@motehalo/core-i18n";

declare global {
  interface ImportMeta {
    readonly glob: (
      pattern: string,
      options?: { eager?: boolean },
    ) => Record<string, Record<string, unknown>>;
  }
}

function extractResourceTree(mod: Record<string, unknown>, label: string): I18nResourceTree {
  if (typeof mod.default === "object" && mod.default !== null) {
    return mod.default as I18nResourceTree;
  }
  const unique = Array.from(
    new Set(
      Object.values(mod).filter(
        (v): v is I18nResourceTree => typeof v === "object" && v !== null,
      ),
    ),
  );
  if (unique.length !== 1) {
    throw new Error(`Expected exactly 1 exported resource object in ${label}, got ${unique.length}`);
  }
  return unique[0];
}

describe("All Web locale bundles parity", () => {
  it("verifies every zh-CN.ts / en-US.ts pair has matching keys, non-empty strings, and identical placeholders", () => {
    const zhModules = import.meta.glob("../../../**/src/locales/zh-CN.ts", { eager: true });
    const enModules = import.meta.glob("../../../**/src/locales/en-US.ts", { eager: true });

    const zhKeys = Object.keys(zhModules).sort();
    const enKeys = Object.keys(enModules).sort();

    expect(zhKeys.length).toBeGreaterThanOrEqual(30);
    expect(zhKeys.map((p) => p.replace(/\/zh-CN\.ts$/, ""))).toEqual(
      enKeys.map((p) => p.replace(/\/en-US\.ts$/, "")),
    );

    const allIssues: string[] = [];
    for (const zhPath of zhKeys) {
      const enPath = zhPath.replace(/\/zh-CN\.ts$/, "/en-US.ts");
      const ns = zhPath.replace(/^\.\.\/\.\.\/\.\.\//, "").replace(/\/src\/locales\/zh-CN\.ts$/, "");
      const zhTree = extractResourceTree(zhModules[zhPath], zhPath);
      const enTree = extractResourceTree(enModules[enPath], enPath);
      for (const issue of auditI18nParity(ns, zhTree, enTree)) {
        allIssues.push(`${issue.ns}:${issue.key} [${issue.kind}]${issue.detail ? ` ${issue.detail}` : ""}`);
      }
    }

    expect(allIssues).toEqual([]);
  });
});
