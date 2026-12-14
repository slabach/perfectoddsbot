import React, { createContext, useCallback, useContext, useMemo, useState } from 'react';
import enUS from './locales/en-US.json';
import ja from './locales/ja.json';
import ko from './locales/ko.json';
import es from './locales/es.json';
import ptBR from './locales/pt-BR.json';
import de from './locales/de.json';
import fr from './locales/fr.json';
import zhTW from './locales/zh-TW.json';

export type SupportedLocaleCode = 'en-US' | 'ja' | 'ko' | 'es' | 'pt-BR' | 'de' | 'fr' | 'zh-TW';

export interface LocaleOption {
  code: SupportedLocaleCode;
  shortLabel: string;
  nativeLabel: string;
  tmdbLanguage: string;
}

export const SUPPORTED_LOCALES: LocaleOption[] = [
  { code: 'en-US', shortLabel: 'EN', nativeLabel: 'English', tmdbLanguage: 'en-US' },
  { code: 'ja', shortLabel: 'JA', nativeLabel: '日本語', tmdbLanguage: 'ja-JP' },
  { code: 'ko', shortLabel: 'KO', nativeLabel: '한국어', tmdbLanguage: 'ko-KR' },
  { code: 'es', shortLabel: 'ES', nativeLabel: 'Español', tmdbLanguage: 'es-ES' },
  { code: 'pt-BR', shortLabel: 'PT', nativeLabel: 'Português (BR)', tmdbLanguage: 'pt-BR' },
  { code: 'de', shortLabel: 'DE', nativeLabel: 'Deutsch', tmdbLanguage: 'de-DE' },
  { code: 'fr', shortLabel: 'FR', nativeLabel: 'Français', tmdbLanguage: 'fr-FR' },
  { code: 'zh-TW', shortLabel: '繁中', nativeLabel: '繁體中文', tmdbLanguage: 'zh-TW' },
];

const CATALOGS: Record<SupportedLocaleCode, Record<string, string>> = {
  'en-US': enUS,
  ja,
  ko,
  es,
  'pt-BR': ptBR,
  de,
  fr,
  'zh-TW': zhTW,
};

const PORTAL_LOCALE_STORAGE_KEY = 'pf_portal_locale';

export function normalizeLocale(raw?: string | null): SupportedLocaleCode {
  const clean = (raw || '').trim().replace(/_/g, '-').toLowerCase();
  if (!clean) return 'en-US';
  if (clean === 'ja' || clean.startsWith('ja-')) return 'ja';
  if (clean === 'ko' || clean.startsWith('ko-')) return 'ko';
  if (clean === 'es' || clean.startsWith('es-')) return 'es';
  if (clean === 'pt' || clean.startsWith('pt-')) return 'pt-BR';
  if (clean === 'de' || clean.startsWith('de-')) return 'de';
  if (clean === 'fr' || clean.startsWith('fr-')) return 'fr';
  if (clean === 'zh' || clean.startsWith('zh-')) return 'zh-TW';
  return 'en-US';
}

export function tryNormalizeSupportedLocale(raw?: string | null): SupportedLocaleCode | null {
  const clean = (raw || '').trim().replace(/_/g, '-').toLowerCase();
  if (!clean) return null;
  if (clean === 'en' || clean.startsWith('en-')) return 'en-US';
  const norm = normalizeLocale(clean);
  if (norm !== 'en-US') return norm;
  return null;
}

function readStoredLocale(): SupportedLocaleCode | null {
  try {
    const raw = window.localStorage.getItem(PORTAL_LOCALE_STORAGE_KEY);
    return tryNormalizeSupportedLocale(raw);
  } catch {
    return null;
  }
}

function writeStoredLocale(locale: SupportedLocaleCode | null): void {
  try {
    if (locale) {
      window.localStorage.setItem(PORTAL_LOCALE_STORAGE_KEY, locale);
    } else {
      window.localStorage.removeItem(PORTAL_LOCALE_STORAGE_KEY);
    }
  } catch {
    // Ignore storage errors in restricted contexts
  }
}

export function getTMDBLanguage(locale?: string | null): string {
  const norm = normalizeLocale(locale);
  return SUPPORTED_LOCALES.find((l) => l.code === norm)?.tmdbLanguage || 'en-US';
}

interface I18nContextValue {
  locale: SupportedLocaleCode;
  overrideLocale: SupportedLocaleCode | null;
  setOverrideLocale: (next: SupportedLocaleCode | null) => void;
  setGuildLanguage: (lang?: string | null) => void;
  setActivityLocale: (lang?: string | null) => void;
  t: (key: string, vars?: Record<string, string | number>) => string;
  supportedLocales: LocaleOption[];
}

const I18nContext = createContext<I18nContextValue>({
  locale: 'en-US',
  overrideLocale: null,
  setOverrideLocale: () => {},
  setGuildLanguage: () => {},
  setActivityLocale: () => {},
  t: (key) => enUS[key as keyof typeof enUS] || key,
  supportedLocales: SUPPORTED_LOCALES,
});

export const I18nProvider: React.FC<{
  children: React.ReactNode;
}> = ({ children }) => {
  const [overrideLocale, setOverrideState] = useState<SupportedLocaleCode | null>(() => readStoredLocale());
  const [guildLanguage, setGuildLanguage] = useState<string | null | undefined>(undefined);
  const [activityLocale, setActivityLocale] = useState<string | null | undefined>(undefined);

  const setOverrideLocale = useCallback((next: SupportedLocaleCode | null) => {
    setOverrideState(next);
    writeStoredLocale(next);
  }, []);

  const locale = useMemo<SupportedLocaleCode>(() => {
    if (overrideLocale) return overrideLocale;
    const act = tryNormalizeSupportedLocale(activityLocale);
    if (act) return act;
    const gLoc = tryNormalizeSupportedLocale(guildLanguage);
    if (gLoc) return gLoc;
    if (typeof navigator !== 'undefined') {
      const nav = tryNormalizeSupportedLocale(navigator.language);
      if (nav) return nav;
    }
    return 'en-US';
  }, [overrideLocale, activityLocale, guildLanguage]);

  const t = useCallback(
    (key: string, vars?: Record<string, string | number>): string => {
      const active = CATALOGS[locale] || enUS;
      let text = active[key] || (enUS as Record<string, string>)[key] || key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          text = text.split(`{{${k}}}`).join(String(v));
        }
      }
      return text;
    },
    [locale]
  );

  const value = useMemo<I18nContextValue>(
    () => ({
      locale,
      overrideLocale,
      setOverrideLocale,
      setGuildLanguage,
      setActivityLocale,
      t,
      supportedLocales: SUPPORTED_LOCALES,
    }),
    [locale, overrideLocale, setOverrideLocale, t]
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
};

export function useTranslation(): I18nContextValue {
  return useContext(I18nContext);
}
