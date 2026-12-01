import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { AlertTriangle, CheckCircle2, Sparkles, X } from 'lucide-react';

export type ConfirmTone = 'primary' | 'secondary' | 'danger';

export interface ConfirmOptions {
  title: string;
  eyebrow?: string;
  message: string;
  confirmLabel?: string;
  cancelLabel?: string;
  tone?: ConfirmTone;
}

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>;

const ConfirmContext = createContext<ConfirmFn | null>(null);

export const useConfirm = (): ConfirmFn => {
  const ctx = useContext(ConfirmContext);
  if (!ctx) {
    throw new Error('useConfirm must be used within a ConfirmProvider');
  }
  return ctx;
};

interface PendingConfirm {
  options: ConfirmOptions;
  resolve: (value: boolean) => void;
}

export const ConfirmProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [pending, setPending] = useState<PendingConfirm | null>(null);
  const confirmBtnRef = useRef<HTMLButtonElement | null>(null);
  const cancelBtnRef = useRef<HTMLButtonElement | null>(null);

  const confirm = useCallback<ConfirmFn>((options) => {
    return new Promise<boolean>((resolve) => {
      setPending((prev) => {
        if (prev) prev.resolve(false);
        return { options, resolve };
      });
    });
  }, []);

  const close = useCallback((result: boolean) => {
    setPending((prev) => {
      if (prev) prev.resolve(result);
      return null;
    });
  }, []);

  useEffect(() => {
    if (!pending) return;
    const tone = pending.options.tone ?? 'primary';
    // Focus Cancel on destructive actions, Confirm on non-destructive actions
    const target = tone === 'danger' ? cancelBtnRef.current : confirmBtnRef.current;
    target?.focus();

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        close(false);
      }
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [pending, close]);

  const tone: ConfirmTone = pending?.options.tone ?? 'primary';

  const toneStyles =
    tone === 'danger'
      ? {
          badge: 'bg-red-100 dark:bg-pf-loss/20 text-red-700 dark:text-red-400 border-red-300/60 dark:border-pf-loss/40',
          eyebrow: 'text-red-700 dark:text-red-400',
          button: 'bg-pf-loss hover:bg-red-700 text-white',
          icon: <AlertTriangle className="w-5 h-5" />,
        }
      : tone === 'secondary'
      ? {
          badge: 'bg-secondary-100 dark:bg-secondary-500/20 text-secondary-600 dark:text-secondary-300 border-secondary-300/60 dark:border-secondary-500/40',
          eyebrow: 'text-secondary-600 dark:text-secondary-300',
          button: 'bg-secondary-500 hover:bg-secondary-600 text-white',
          icon: <Sparkles className="w-5 h-5" />,
        }
      : {
          badge: 'bg-primary-100 dark:bg-primary-500/20 text-primary-600 dark:text-primary-400 border-primary-300/60 dark:border-primary-500/40',
          eyebrow: 'text-primary-600 dark:text-primary-400',
          button: 'bg-primary-500 hover:bg-primary-600 text-white',
          icon: <CheckCircle2 className="w-5 h-5" />,
        };

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {pending && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="pf-confirm-title"
          aria-describedby="pf-confirm-desc"
          className="fixed inset-0 z-[60] bg-black/70 backdrop-blur-[2px] flex items-center justify-center p-4"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) close(false);
          }}
        >
          <div className="pf-card w-full max-w-md max-h-[90dvh] overflow-y-auto p-5 space-y-4 shadow-2xl">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-start gap-3 min-w-0">
                <div
                  className={`w-10 h-10 rounded-lg border flex items-center justify-center shrink-0 ${toneStyles.badge}`}
                >
                  {toneStyles.icon}
                </div>
                <div className="min-w-0">
                  {pending.options.eyebrow && (
                    <div className={`pf-micro ${toneStyles.eyebrow}`}>{pending.options.eyebrow}</div>
                  )}
                  <h3 id="pf-confirm-title" className="pf-display text-base font-bold mt-0.5 leading-snug">
                    {pending.options.title}
                  </h3>
                </div>
              </div>
              <button
                type="button"
                onClick={() => close(false)}
                aria-label="Close dialog"
                className="p-1.5 -mr-1.5 -mt-1 rounded-md text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer shrink-0"
              >
                <X className="w-5 h-5" />
              </button>
            </div>

            <p id="pf-confirm-desc" className="text-sm text-[var(--pf-muted)] leading-relaxed whitespace-pre-line">
              {pending.options.message}
            </p>

            <div className="flex flex-col-reverse sm:flex-row sm:justify-end gap-2 pt-1">
              <button
                ref={cancelBtnRef}
                type="button"
                onClick={() => close(false)}
                className="w-full sm:w-auto px-4 py-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold transition cursor-pointer"
              >
                {pending.options.cancelLabel ?? 'Cancel'}
              </button>
              <button
                ref={confirmBtnRef}
                type="button"
                onClick={() => close(true)}
                className={`w-full sm:w-auto px-4 py-2 rounded-md text-xs font-semibold transition cursor-pointer ${toneStyles.button}`}
              >
                {pending.options.confirmLabel ?? 'Confirm'}
              </button>
            </div>
          </div>
        </div>
      )}
    </ConfirmContext.Provider>
  );
};
