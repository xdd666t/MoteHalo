import React from "react";
import { act, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
  MoteHaloI18nProvider,
  auditI18nParity,
  formatLocaleRelativeTime,
  getAppLocale,
  isNamespaceEnUSLoaded,
  normalizeLocale,
  registerI18nNamespace,
  setAppLocale,
  t,
  useAppLocale,
  useTranslation,
} from "../index";
import { commonZhCN } from "../locales/zh-CN";
import { commonEnUS } from "../locales/en-US";

const SampleView: React.FC = () => {
  const { t: tr } = useTranslation("demo-i18n-test");
  const loc = useAppLocale();
  return (
    <div>
      <span data-testid="loc">{loc}</span>
      <span data-testid="greeting">{tr("greeting", { name: "Mote" })}</span>
      <span data-testid="fallback">{tr("onlyZh")}</span>
    </div>
  );
};

describe("@motehalo/core-i18n", () => {
  it("normalizes locales strictly to zh-CN or en-US with zh-CN default", () => {
    expect(normalizeLocale("en")).toBe("en-US");
    expect(normalizeLocale("en_GB")).toBe("en-US");
    expect(normalizeLocale("zh-CN")).toBe("zh-CN");
    expect(normalizeLocale("fr-FR")).toBe("zh-CN");
    expect(normalizeLocale(undefined)).toBe("zh-CN");
  });

  it("registers zh-CN synchronously, lazy-loads en-US before switching, and falls back to zh-CN", async () => {
    let enLoads = 0;
    registerI18nNamespace({
      ns: "demo-i18n-test",
      zhCN: { greeting: "你好，{{name}}", onlyZh: "仅中文兜底" },
      loadEnUS: async () => {
        enLoads += 1;
        await Promise.resolve();
        return { greeting: "Hello, {{name}}" };
      },
    });

    await setAppLocale("zh-CN");
    expect(getAppLocale()).toBe("zh-CN");
    expect(isNamespaceEnUSLoaded("demo-i18n-test")).toBe(false);

    render(
      <MoteHaloI18nProvider>
        <SampleView />
      </MoteHaloI18nProvider>,
    );

    expect(screen.getByTestId("greeting").textContent).toBe("你好，Mote");
    expect(screen.getByTestId("fallback").textContent).toBe("仅中文兜底");

    await act(async () => {
      await setAppLocale("en-US");
    });

    expect(enLoads).toBe(1);
    expect(screen.getByTestId("loc").textContent).toBe("en-US");
    expect(screen.getByTestId("greeting").textContent).toBe("Hello, Mote");
    expect(screen.getByTestId("fallback").textContent).toBe("仅中文兜底");
    expect(t("common:actions.save")).toBe("Save");
    expect(formatLocaleRelativeTime(1_000, 10_000)).toBe("Just now");
    expect(formatLocaleRelativeTime(1_000, 121_000)).toBe("2m ago");
    expect(document.documentElement.lang).toBe("en-US");

    await act(async () => {
      await setAppLocale("zh-CN");
    });
    expect(screen.getByTestId("greeting").textContent).toBe("你好，Mote");
    expect(document.documentElement.lang).toBe("zh-CN");
  });

  it("audits common bundle parity and catches mismatches", () => {
    expect(auditI18nParity("common", commonZhCN, commonEnUS)).toEqual([]);
    const bad = auditI18nParity(
      "bad",
      { a: "共 {{count}} 项", b: "缺少英文" },
      { a: "Total {{total}} items", c: "Extra" },
    );
    expect(bad.map((x) => `${x.key}:${x.kind}`)).toEqual([
      "a:placeholder_mismatch",
      "b:missing_en",
      "c:missing_zh",
    ]);
  });
});
