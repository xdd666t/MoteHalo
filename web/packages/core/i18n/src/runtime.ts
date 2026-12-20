import i18next, { type i18n as I18nInstance } from "i18next";
import { initReactI18next } from "react-i18next";

export type AppLocale = "zh-CN" | "en-US";
export const DEFAULT_LOCALE: AppLocale = "zh-CN";
export const SUPPORTED_LOCALES: readonly AppLocale[] = ["zh-CN", "en-US"];

export interface I18nResourceTree {
  readonly [key: string]: string | I18nResourceTree;
}

export interface I18nNamespaceRegistration {
  readonly ns: string;
  readonly zhCN: I18nResourceTree;
  readonly loadEnUS: () => Promise<I18nResourceTree | { readonly default: I18nResourceTree }>;
}

const zhBundles = new Map<string, I18nResourceTree>();
const enLoaders = new Map<string, () => Promise<I18nResourceTree | { readonly default: I18nResourceTree }>>();
const enLoaded = new Set<string>();
const enLoading = new Map<string, Promise<void>>();
const localeListeners = new Set<() => void>();

let currentLocale: AppLocale = DEFAULT_LOCALE;
let switchSeq = 0;

export const motehaloI18n: I18nInstance = i18next.createInstance();

void motehaloI18n.use(initReactI18next).init({
  lng: DEFAULT_LOCALE,
  fallbackLng: DEFAULT_LOCALE,
  supportedLngs: [...SUPPORTED_LOCALES],
  defaultNS: "common",
  ns: [],
  resources: {},
  interpolation: {
    escapeValue: false,
  },
  react: {
    useSuspense: false,
    bindI18n: "languageChanged loaded",
    bindI18nStore: "added removed",
  },
  returnNull: false,
  returnEmptyString: false,
});

function emitLocaleChange(): void {
  for (const listener of localeListeners) {
    listener();
  }
}

function syncDocumentLang(loc: AppLocale): void {
  if (typeof document !== "undefined" && document.documentElement) {
    document.documentElement.lang = loc;
  }
}

/** 将任意外部语言字符串归一化为 zh-CN 或 en-US（默认回退 zh-CN）。 */
export function normalizeLocale(raw: unknown): AppLocale {
  if (typeof raw !== "string") return DEFAULT_LOCALE;
  const clean = raw.trim().toLowerCase().replace(/_/g, "-");
  if (clean === "en" || clean.startsWith("en-")) {
    return "en-US";
  }
  return DEFAULT_LOCALE;
}

function unwrapModuleDefault(
  mod: I18nResourceTree | { readonly default: I18nResourceTree },
): I18nResourceTree {
  if (mod && typeof mod === "object" && "default" in mod && typeof mod.default === "object") {
    return mod.default;
  }
  return mod;
}

async function ensureNamespaceEnUSLoaded(ns: string): Promise<void> {
  if (enLoaded.has(ns)) return;
  const existing = enLoading.get(ns);
  if (existing) {
    await existing;
    return;
  }
  const loader = enLoaders.get(ns);
  if (!loader) return;
  const task = loader()
    .then((mod) => {
      const tree = unwrapModuleDefault(mod);
      motehaloI18n.addResourceBundle("en-US", ns, tree, true, true);
      enLoaded.add(ns);
      if (currentLocale === "en-US") {
        motehaloI18n.emit("loaded", { "en-US": [ns] });
        emitLocaleChange();
      }
    })
    .finally(() => {
      enLoading.delete(ns);
    });
  enLoading.set(ns, task);
  await task;
}

/**
 * 供各自治包注册 i18n 命名空间：zh-CN 同步注册（首帧零闪），en-US 按需动态 import。
 */
export function registerI18nNamespace(reg: I18nNamespaceRegistration): void {
  const ns = reg.ns.trim();
  if (!ns) return;
  zhBundles.set(ns, reg.zhCN);
  enLoaders.set(ns, reg.loadEnUS);
  motehaloI18n.addResourceBundle("zh-CN", ns, reg.zhCN, true, true);
  if (currentLocale === "en-US" && !enLoaded.has(ns)) {
    void ensureNamespaceEnUSLoaded(ns);
  }
}

/** 确保指定命名空间（或全部已注册命名空间）的英文资源已就绪。 */
export async function preloadEnUSNamespaces(namespaces?: readonly string[]): Promise<void> {
  const targets = namespaces ?? Array.from(enLoaders.keys());
  await Promise.all(targets.map((ns) => ensureNamespaceEnUSLoaded(ns)));
}

/** 切换应用界面语言：切换至英文时先拉齐全部已注册 en-US 资源后再热切，杜绝键名闪烁。 */
export async function setAppLocale(rawLocale: AppLocale | string): Promise<AppLocale> {
  const target = normalizeLocale(rawLocale);
  const seq = ++switchSeq;
  if (target === "en-US") {
    await preloadEnUSNamespaces();
  }
  if (seq !== switchSeq) {
    return currentLocale;
  }
  const changed = currentLocale !== target || motehaloI18n.language !== target;
  currentLocale = target;
  syncDocumentLang(target);
  if (motehaloI18n.language !== target) {
    await motehaloI18n.changeLanguage(target);
  }
  if (changed) {
    emitLocaleChange();
  }
  return target;
}

export function getAppLocale(): AppLocale {
  return currentLocale;
}

export function subscribeLocale(listener: () => void): () => void {
  localeListeners.add(listener);
  return () => {
    localeListeners.delete(listener);
  };
}

/** 命令式翻译函数（适用于 Store、Toast、非 React 工具函数）。 */
export function t(
  key: string,
  options?: Readonly<Record<string, string | number | boolean | null | undefined>>,
): string {
  if (options === undefined) {
    return String(motehaloI18n.t(key));
  }
  const { defaultValue, ...rest } = options;
  if (typeof defaultValue === "string") {
    return String(motehaloI18n.t(key, defaultValue, rest));
  }
  return String(motehaloI18n.t(key, rest));
}

/** 返回已注册命名空间的 zh-CN 字典（供一致性审计单测使用）。 */
export function getRegisteredZhBundle(ns: string): I18nResourceTree | undefined {
  return zhBundles.get(ns);
}

/** 返回全部已注册命名空间名。 */
export function getRegisteredNamespaces(): readonly string[] {
  return Array.from(zhBundles.keys()).sort();
}

export function isNamespaceEnUSLoaded(ns: string): boolean {
  return enLoaded.has(ns);
}
