import { createContext, ReactNode, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { en, MessageDict, MessageKey } from './locales/en';
import { zhCN } from './locales/zh-CN';
import { zhTW } from './locales/zh-TW';
import { ru } from './locales/ru';
import { fr } from './locales/fr';
import { de } from './locales/de';

export type Locale = 'zh-CN' | 'zh-TW' | 'en' | 'ru' | 'fr' | 'de';
export type LocalePref = 'auto' | Locale;

export interface LocaleOption {
  code: Locale;
  nativeName: string;
  shortLabel: string;
}

export const LOCALE_OPTIONS: LocaleOption[] = [
  { code: 'zh-CN', nativeName: '简体中文', shortLabel: '简中' },
  { code: 'zh-TW', nativeName: '繁體中文', shortLabel: '繁中' },
  { code: 'en', nativeName: 'English', shortLabel: 'EN' },
  { code: 'ru', nativeName: 'Русский', shortLabel: 'RU' },
  { code: 'fr', nativeName: 'Français', shortLabel: 'FR' },
  { code: 'de', nativeName: 'Deutsch', shortLabel: 'DE' },
];

const DICTIONARIES: Record<Locale, MessageDict> = {
  'zh-CN': zhCN,
  'zh-TW': zhTW,
  en,
  ru,
  fr,
  de,
};

const STORAGE_KEY = 'norn_locale';

export function matchLocaleTag(tag: string | undefined | null): Locale | null {
  if (!tag) return null;
  const norm = tag.trim().toLowerCase().replace(/_/g, '-');
  if (!norm) return null;
  if (norm === 'zh-tw' || norm === 'zh-hk' || norm === 'zh-mo' || norm.startsWith('zh-hant')) return 'zh-TW';
  if (norm === 'zh' || norm.startsWith('zh-cn') || norm.startsWith('zh-sg') || norm.startsWith('zh-hans') || norm.startsWith('zh-')) return 'zh-CN';
  if (norm === 'ru' || norm.startsWith('ru-')) return 'ru';
  if (norm === 'fr' || norm.startsWith('fr-')) return 'fr';
  if (norm === 'de' || norm.startsWith('de-')) return 'de';
  if (norm === 'en' || norm.startsWith('en-')) return 'en';
  return null;
}

export function detectBrowserLocale(): Locale {
  if (typeof navigator !== 'undefined') {
    const candidates = Array.isArray(navigator.languages) && navigator.languages.length > 0
      ? navigator.languages
      : [navigator.language];
    for (const lang of candidates) {
      const hit = matchLocaleTag(lang);
      if (hit) return hit;
    }
  }
  return 'en';
}

function readStoredPref(): LocalePref {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw === 'auto') return 'auto';
    if (raw && raw in DICTIONARIES) return raw as Locale;
  } catch {
    // ignore storage access errors in private browsing
  }
  return 'auto';
}

export function getLocaleNativeName(code: Locale): string {
  return LOCALE_OPTIONS.find((o) => o.code === code)?.nativeName || code;
}

export function translateFor(locale: Locale, key: MessageKey, vars?: Record<string, string | number>): string {
  const dict = DICTIONARIES[locale] || en;
  let text = dict[key] ?? en[key] ?? key;
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      text = text.replaceAll(`{${k}}`, String(v));
    }
  }
  return text;
}

const API_ERROR_PATTERNS: Array<[RegExp, MessageKey]> = [
  [/invalid credentials|invalid password/i, 'err.invalidCredentials'],
  [/unauthorized|authentication required|session/i, 'err.unauthorized'],
  [/administrator role required|forbidden/i, 'err.forbidden'],
  [/rate limit exceeded/i, 'err.rateLimit'],
  [/insufficient account balance/i, 'err.insufficientBalance'],
  [/spend cap exceeded/i, 'err.spendCap'],
  [/voucher already redeemed|voided/i, 'err.voucherUsed'],
  [/voucher.*not found/i, 'err.voucherNotFound'],
  [/invite code.*invalid|revoked|exhausted/i, 'err.inviteInvalid'],
  [/self-registration.*disabled/i, 'err.selfRegDisabled'],
  [/invalid.*totp|totp.*invalid|authenticator/i, 'err.totpInvalid'],
  [/ssrf|private.*blocked/i, 'err.ssrfBlocked'],
  [/model id already exists/i, 'err.modelExists'],
  [/channel.*already exists|record already exists/i, 'err.channelExists'],
  [/sole active root/i, 'err.lastRoot'],
  [/cross-origin state-changing/i, 'err.csrfRejected'],
  [/gateway overloaded/i, 'err.overloaded'],
];

interface I18nContextValue {
  locale: Locale;
  browserLocale: Locale;
  pref: LocalePref;
  setPref: (next: LocalePref) => void;
  t: (key: MessageKey, vars?: Record<string, string | number>) => string;
  trErr: (rawMessage: string) => string;
  formatDate: (iso: string | Date) => string;
  formatDateTime: (iso: string | Date) => string;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [pref, setPrefState] = useState<LocalePref>(() => readStoredPref());
  const [browserLocale, setBrowserLocale] = useState<Locale>(() => detectBrowserLocale());

  useEffect(() => {
    const onLangChange = () => setBrowserLocale(detectBrowserLocale());
    window.addEventListener('languagechange', onLangChange);
    return () => window.removeEventListener('languagechange', onLangChange);
  }, []);

  const locale: Locale = pref === 'auto' ? browserLocale : pref;

  const setPref = useCallback((next: LocalePref) => {
    setPrefState(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // ignore storage errors
    }
  }, []);

  const t = useCallback(
    (key: MessageKey, vars?: Record<string, string | number>) => {
      const dict = DICTIONARIES[locale] || en;
      let text = dict[key] ?? en[key] ?? key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          text = text.replaceAll(`{${k}}`, String(v));
        }
      }
      return text;
    },
    [locale],
  );

  const trErr = useCallback(
    (rawMessage: string) => {
      const msg = (rawMessage || '').trim();
      if (!msg) return '';
      for (const [re, key] of API_ERROR_PATTERNS) {
        if (re.test(msg)) {
          return t(key);
        }
      }
      return msg;
    },
    [t],
  );

  const formatDate = useCallback(
    (iso: string | Date) => {
      const d = typeof iso === 'string' ? new Date(iso) : iso;
      if (Number.isNaN(d.getTime())) return String(iso);
      return d.toLocaleDateString(locale);
    },
    [locale],
  );

  const formatDateTime = useCallback(
    (iso: string | Date) => {
      const d = typeof iso === 'string' ? new Date(iso) : iso;
      if (Number.isNaN(d.getTime())) return String(iso);
      return d.toLocaleString(locale);
    },
    [locale],
  );

  useEffect(() => {
    document.documentElement.lang = locale;
    document.title = t('meta.title');
  }, [locale, t]);

  const value = useMemo<I18nContextValue>(
    () => ({ locale, browserLocale, pref, setPref, t, trErr, formatDate, formatDateTime }),
    [locale, browserLocale, pref, setPref, t, trErr, formatDate, formatDateTime],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error('useI18n must be used inside I18nProvider');
  return ctx;
}

export type { MessageKey };
