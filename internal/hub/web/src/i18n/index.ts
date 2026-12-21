import { createContext, useContext } from 'react';
import type { Lang } from '../types/api';
import { I18N } from './dictionary';

export const LANGS: ReadonlyArray<readonly [Lang, string]> = [
  ['vi', 'Tiếng Việt'],
  ['en', 'English'],
  ['ja', '日本語'],
];

export const LOCALES: Record<Lang, string> = {
  vi: 'vi-VN',
  en: 'en-US',
  ja: 'ja-JP',
};

export function translate(lang: Lang, key: string): string {
  if (lang === 'vi') return key;
  const entry = I18N[key];
  if (!entry) return key;
  const value = lang === 'en' ? entry[0] : entry[1];
  return value === undefined ? key : value;
}

export interface I18nContextValue {
  lang: Lang;
  locale: string;
  L: (key: string) => string;
}

export const I18nContext = createContext<I18nContextValue>({
  lang: 'vi',
  locale: 'vi-VN',
  L: (key: string) => key,
});

export function useI18n(): I18nContextValue {
  return useContext(I18nContext);
}
