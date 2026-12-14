import React, { useEffect, useRef, useState } from 'react';
import { Check, Globe } from 'lucide-react';
import { useTranslation } from '../i18n';

export const LanguageSwitcher: React.FC = () => {
  const { locale, overrideLocale, setOverrideLocale, supportedLocales, t } = useTranslation();
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const handleClickOutside = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', handleClickOutside);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handleClickOutside);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  const currentOpt = supportedLocales.find((l) => l.code === locale) || supportedLocales[0];

  return (
    <div className="relative" ref={menuRef}>
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        aria-expanded={open}
        aria-haspopup="menu"
        aria-label={t('language.switcherLabel')}
        title={t('language.switcherLabel')}
        className="min-h-[36px] px-2.5 py-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition cursor-pointer inline-flex items-center gap-1.5 text-xs font-semibold"
      >
        <Globe className="w-3.5 h-3.5 text-[var(--pf-muted)]" />
        <span>{currentOpt.shortLabel}</span>
      </button>

      {open && (
        <div
          role="menu"
          className="absolute right-0 mt-2 w-52 max-w-[calc(100vw-1.5rem)] pf-card shadow-xl z-50 py-1 overflow-hidden"
        >
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              setOverrideLocale(null);
              setOpen(false);
            }}
            className={`w-full px-3 py-2 text-left text-xs flex items-center justify-between gap-2 transition cursor-pointer ${
              overrideLocale === null
                ? 'bg-primary-500/15 text-primary-500 dark:text-primary-400 font-semibold'
                : 'hover:bg-[var(--pf-card-alt)]'
            }`}
          >
            <span className="truncate">{t('language.auto')}</span>
            {overrideLocale === null && <Check className="w-3.5 h-3.5 shrink-0" />}
          </button>
          <div className="my-1 border-t border-[var(--pf-border)]" />
          {supportedLocales.map((opt) => {
            const selected = overrideLocale === opt.code;
            return (
              <button
                key={opt.code}
                type="button"
                role="menuitem"
                onClick={() => {
                  setOverrideLocale(opt.code);
                  setOpen(false);
                }}
                className={`w-full px-3 py-1.5 text-left text-xs flex items-center justify-between gap-2 transition cursor-pointer ${
                  selected
                    ? 'bg-primary-500/15 text-primary-500 dark:text-primary-400 font-semibold'
                    : 'hover:bg-[var(--pf-card-alt)]'
                }`}
              >
                <span className="truncate">{opt.nativeLabel}</span>
                {selected && <Check className="w-3.5 h-3.5 shrink-0" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
};
