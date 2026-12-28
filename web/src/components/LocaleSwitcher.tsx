import { useEffect, useRef, useState } from 'react';
import {
  getLocaleNativeName,
  LOCALE_OPTIONS,
  LocalePref,
  translateFor,
  useI18n,
} from '../i18n';
import { useToast } from './Toast';

interface LocaleSwitcherProps {
  compact?: boolean;
}

export function LocaleSwitcher({ compact = false }: LocaleSwitcherProps) {
  const { locale, browserLocale, pref, setPref, t } = useI18n();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const currentOpt = LOCALE_OPTIONS.find((o) => o.code === locale) ?? LOCALE_OPTIONS[0];

  const handleSelect = (next: LocalePref) => {
    setPref(next);
    setOpen(false);
    const resolved = next === 'auto' ? browserLocale : next;
    const label =
      next === 'auto'
        ? translateFor(resolved, 'lang.autoWith', { lang: getLocaleNativeName(browserLocale) })
        : getLocaleNativeName(resolved);
    toast.info(translateFor(resolved, 'lang.switched', { lang: label }), 2800);
  };

  return (
    <div className="locale-wrap" ref={wrapRef}>
      <button
        type="button"
        className={`locale-btn ${open ? 'open' : ''}`}
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={t('lang.label')}
        title={t('lang.label')}
      >
        <svg className="locale-globe" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="10" />
          <path d="M2 12h20" />
          <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
        </svg>
        <span className="locale-btn-label">
          {compact ? currentOpt.shortLabel : currentOpt.nativeName}
        </span>
        <svg className="locale-chev" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="m6 9 6 6 6-6" />
        </svg>
      </button>

      {open && (
        <div className="locale-menu glass glass-thick" role="listbox" aria-label={t('lang.label')}>
          <button
            type="button"
            role="option"
            aria-selected={pref === 'auto'}
            className={`locale-item ${pref === 'auto' ? 'active' : ''}`}
            onClick={() => handleSelect('auto')}
          >
            <span className="locale-item-name">
              {t('lang.autoWith', { lang: getLocaleNativeName(browserLocale) })}
            </span>
            <span className="locale-item-meta">{pref === 'auto' ? '✓' : 'AUTO'}</span>
          </button>
          <div className="locale-sep" />
          {LOCALE_OPTIONS.map((opt) => {
            const isSelected = pref === opt.code;
            return (
              <button
                key={opt.code}
                type="button"
                role="option"
                aria-selected={isSelected}
                className={`locale-item ${isSelected ? 'active' : ''}`}
                onClick={() => handleSelect(opt.code)}
              >
                <span className="locale-item-name">{opt.nativeName}</span>
                <span className="locale-item-meta">{isSelected ? '✓' : opt.shortLabel}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
