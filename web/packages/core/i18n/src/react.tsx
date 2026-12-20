import React, { useSyncExternalStore } from "react";
import { I18nextProvider, Trans, useTranslation } from "react-i18next";
import {
  DEFAULT_LOCALE,
  getAppLocale,
  motehaloI18n,
  subscribeLocale,
  type AppLocale,
} from "./runtime";

export { Trans, useTranslation };

export const MoteHaloI18nProvider: React.FC<{ readonly children: React.ReactNode }> = ({
  children,
}) => <I18nextProvider i18n={motehaloI18n}>{children}</I18nextProvider>;

/** 响应式订阅当前激活语言（zh-CN / en-US）。 */
export function useAppLocale(): AppLocale {
  return useSyncExternalStore(
    subscribeLocale,
    getAppLocale,
    () => DEFAULT_LOCALE,
  );
}
