import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { AlertCircle, AlertTriangle, Check, CheckCircle2, Copy, Info, X } from 'lucide-react';
import { isMobileDiscordActivity } from '../discordActivity';

export type ToastVariant = 'success' | 'error' | 'warning' | 'info';

export interface ToastOptions {
  message: string;
  title?: string;
  variant?: ToastVariant;
  duration?: number; // ms; default 5000 (success/info), 7000 (error/warning); 0 = persistent
}

export interface ToastApi {
  show: (options: ToastOptions) => string;
  success: (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) => string;
  error: (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) => string;
  warning: (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) => string;
  info: (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) => string;
  dismiss: (id: string) => void;
  clear: () => void;
}

interface InternalToast {
  id: string;
  message: string;
  title?: string;
  variant: ToastVariant;
  duration: number;
  revision: number;
  exiting: boolean;
}

const DEFAULT_DURATION: Record<ToastVariant, number> = {
  success: 5000,
  info: 5000,
  error: 7000,
  warning: 7000,
};

const MAX_TOASTS = 5;
const EXIT_MS = 180;
const RESUME_GRACE_MS = 800;

const ToastContext = createContext<ToastApi | null>(null);

export const useToast = (): ToastApi => {
  const ctx = useContext(ToastContext);
  if (!ctx) {
    throw new Error('useToast must be used within a ToastProvider');
  }
  return ctx;
};

let nextToastSeq = 0;

function createToastId(): string {
  nextToastSeq += 1;
  return `pf-toast-${Date.now()}-${nextToastSeq}`;
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback below for restricted iframe contexts (e.g. Discord Activity).
    }
  }
  if (typeof document === 'undefined') return false;
  try {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.top = '-9999px';
    textarea.style.left = '-9999px';
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(textarea);
    return ok;
  } catch {
    return false;
  }
}

const VARIANT_STYLES: Record<
  ToastVariant,
  { container: string; icon: React.ReactNode }
> = {
  success: {
    container: 'bg-pf-win text-white',
    icon: <CheckCircle2 className="w-4 h-4 shrink-0" />,
  },
  error: {
    container: 'bg-pf-loss text-white',
    icon: <AlertCircle className="w-4 h-4 shrink-0" />,
  },
  warning: {
    container: 'bg-amber-700 text-white',
    icon: <AlertTriangle className="w-4 h-4 shrink-0" />,
  },
  info: {
    container: 'bg-tertiary-700 dark:bg-tertiary-600 text-white',
    icon: <Info className="w-4 h-4 shrink-0" />,
  },
};

interface ToastItemProps {
  toast: InternalToast;
  onDismiss: (id: string) => void;
}

const ToastItem: React.FC<ToastItemProps> = ({ toast, onDismiss }) => {
  const timeoutRef = useRef<number | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const remainingRef = useRef<number>(toast.duration);
  const startedAtRef = useRef<number>(0);
  const hoveredRef = useRef<boolean>(false);
  const focusedRef = useRef<boolean>(false);
  const selectingRef = useRef<boolean>(false);
  const touchPausedRef = useRef<boolean>(false);

  const [isPaused, setIsPaused] = useState(false);
  const [copied, setCopied] = useState(false);

  const clearTimer = useCallback(() => {
    if (timeoutRef.current !== null) {
      window.clearTimeout(timeoutRef.current);
      timeoutRef.current = null;
    }
  }, []);

  const computeShouldPause = useCallback((): boolean => {
    const hidden = typeof document !== 'undefined' && document.visibilityState === 'hidden';
    return (
      hoveredRef.current ||
      focusedRef.current ||
      selectingRef.current ||
      touchPausedRef.current ||
      hidden
    );
  }, []);

  const pauseTimer = useCallback(() => {
    if (timeoutRef.current !== null) {
      window.clearTimeout(timeoutRef.current);
      timeoutRef.current = null;
      const elapsed = performance.now() - startedAtRef.current;
      remainingRef.current = Math.max(0, remainingRef.current - elapsed);
    }
    setIsPaused(true);
  }, []);

  const resumeTimer = useCallback(() => {
    if (toast.exiting || toast.duration <= 0 || computeShouldPause()) return;
    setIsPaused(false);
    if (timeoutRef.current !== null) return;
    startedAtRef.current = performance.now();
    const waitMs = Math.max(remainingRef.current, RESUME_GRACE_MS);
    timeoutRef.current = window.setTimeout(() => {
      timeoutRef.current = null;
      onDismiss(toast.id);
    }, waitMs);
  }, [computeShouldPause, onDismiss, toast.duration, toast.exiting, toast.id]);

  const syncPauseState = useCallback(() => {
    if (toast.exiting || toast.duration <= 0) return;
    if (computeShouldPause()) {
      pauseTimer();
    } else {
      resumeTimer();
    }
  }, [computeShouldPause, pauseTimer, resumeTimer, toast.duration, toast.exiting]);

  useEffect(() => {
    clearTimer();
    remainingRef.current = toast.duration;
    selectingRef.current = false;
    touchPausedRef.current = false;

    if (toast.duration <= 0 || toast.exiting) {
      return clearTimer;
    }

    if (computeShouldPause()) {
      setIsPaused(true);
    } else {
      setIsPaused(false);
      startedAtRef.current = performance.now();
      timeoutRef.current = window.setTimeout(() => {
        timeoutRef.current = null;
        onDismiss(toast.id);
      }, toast.duration);
    }

    return clearTimer;
  }, [clearTimer, computeShouldPause, onDismiss, toast.duration, toast.exiting, toast.id, toast.revision]);

  useEffect(() => {
    if (toast.exiting) {
      clearTimer();
    }
  }, [clearTimer, toast.exiting]);

  useEffect(() => {
    if (typeof document === 'undefined' || typeof window === 'undefined') return;
    const onVisibilityChange = () => {
      syncPauseState();
    };
    const onPointerRelease = () => {
      if (!selectingRef.current) return;
      selectingRef.current = false;
      syncPauseState();
    };
    const onDocumentMouseLeave = () => {
      if (!hoveredRef.current) return;
      hoveredRef.current = false;
      syncPauseState();
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    document.addEventListener('mouseleave', onDocumentMouseLeave);
    window.addEventListener('pointerup', onPointerRelease);
    window.addEventListener('pointercancel', onPointerRelease);
    return () => {
      document.removeEventListener('visibilitychange', onVisibilityChange);
      document.removeEventListener('mouseleave', onDocumentMouseLeave);
      window.removeEventListener('pointerup', onPointerRelease);
      window.removeEventListener('pointercancel', onPointerRelease);
    };
  }, [syncPauseState]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const handleCopy = async (e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    if (e.detail > 0) {
      e.currentTarget.blur();
    }
    const text = toast.title ? `${toast.title}: ${toast.message}` : toast.message;
    const ok = await copyTextToClipboard(text);
    if (!ok) return;
    setCopied(true);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      copyTimerRef.current = null;
      setCopied(false);
    }, 1500);
  };

  const style = VARIANT_STYLES[toast.variant];
  const isError = toast.variant === 'error';

  return (
    <div
      role={isError ? 'alert' : 'status'}
      aria-live={isError ? 'assertive' : 'polite'}
      onPointerEnter={(e) => {
        if (e.pointerType === 'touch') return;
        hoveredRef.current = true;
        syncPauseState();
      }}
      onPointerLeave={(e) => {
        if (e.pointerType === 'touch') return;
        hoveredRef.current = false;
        syncPauseState();
      }}
      onPointerDown={(e) => {
        if (e.pointerType === 'touch') return;
        const target = e.target as HTMLElement | null;
        if (target?.closest('button, a, input')) return;
        selectingRef.current = true;
        syncPauseState();
      }}
      onFocus={(e) => {
        const el = e.target as HTMLElement | null;
        if (el?.matches?.(':focus-visible')) {
          focusedRef.current = true;
          syncPauseState();
        }
      }}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
          focusedRef.current = false;
          syncPauseState();
        }
      }}
      onPointerUp={(e) => {
        if (e.pointerType !== 'touch') return;
        const target = e.target as HTMLElement | null;
        if (target?.closest('button, a, input')) return;
        touchPausedRef.current = !touchPausedRef.current;
        syncPauseState();
      }}
      className={`pointer-events-auto relative overflow-hidden rounded-lg shadow-xl ring-1 ring-black/10 dark:ring-white/15 ${
        style.container
      } ${toast.exiting ? 'pf-toast-exit' : 'pf-toast-enter'}`}
    >
      <div className="flex items-start gap-2.5 px-3.5 py-3">
        <span className="mt-0.5 opacity-95">{style.icon}</span>
        <div className="min-w-0 flex-1 select-text">
          {toast.title && (
            <div className="text-xs font-bold tracking-wide uppercase opacity-95 mb-0.5">
              {toast.title}
            </div>
          )}
          <div className="text-sm font-medium leading-snug break-words">{toast.message}</div>
        </div>
        <div className="flex items-center gap-0.5 shrink-0 -mr-1 -mt-0.5">
          <button
            type="button"
            onClick={handleCopy}
            onPointerUp={(e) => e.stopPropagation()}
            aria-label={copied ? 'Copied notification message' : 'Copy notification message'}
            title={copied ? 'Copied!' : 'Copy message'}
            className="p-1 rounded text-white/80 hover:text-white hover:bg-white/15 transition cursor-pointer"
          >
            {copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
          </button>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onDismiss(toast.id);
            }}
            onPointerUp={(e) => e.stopPropagation()}
            aria-label="Dismiss notification"
            title="Dismiss"
            className="p-1 rounded text-white/80 hover:text-white hover:bg-white/15 transition cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </div>

      {toast.duration > 0 && (
        <div className="h-0.5 w-full bg-white/25 overflow-hidden">
          <div
            key={toast.revision}
            className="pf-toast-progress h-full w-full bg-white/90"
            style={{
              animationDuration: `${toast.duration}ms`,
              animationPlayState: isPaused || toast.exiting ? 'paused' : 'running',
            }}
          />
        </div>
      )}
    </div>
  );
};

export const ToastProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [toasts, setToasts] = useState<InternalToast[]>([]);
  const exitTimersRef = useRef<Map<string, number>>(new Map());
  const mobileActivity = useMemo(() => isMobileDiscordActivity(), []);

  useEffect(() => {
    const timers = exitTimersRef.current;
    return () => {
      timers.forEach((timerId) => window.clearTimeout(timerId));
      timers.clear();
    };
  }, []);

  const dismiss = useCallback((id: string) => {
    setToasts((prev) => {
      const target = prev.find((t) => t.id === id);
      if (!target || target.exiting) return prev;
      return prev.map((t) => (t.id === id ? { ...t, exiting: true } : t));
    });
    if (exitTimersRef.current.has(id)) return;
    const timerId = window.setTimeout(() => {
      exitTimersRef.current.delete(id);
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, EXIT_MS);
    exitTimersRef.current.set(id, timerId);
  }, []);

  const clear = useCallback(() => {
    exitTimersRef.current.forEach((timerId) => window.clearTimeout(timerId));
    exitTimersRef.current.clear();
    setToasts([]);
  }, []);

  const show = useCallback((options: ToastOptions): string => {
    const message = options.message.trim();
    if (!message) return '';
    const variant: ToastVariant = options.variant ?? 'info';
    const duration = options.duration ?? DEFAULT_DURATION[variant];
    const title = options.title?.trim() || undefined;
    const newId = createToastId();

    setToasts((prev) => {
      const existing = prev.find(
        (t) => !t.exiting && t.variant === variant && t.message === message && t.title === title
      );
      if (existing) {
        const refreshed: InternalToast = {
          ...existing,
          duration,
          revision: existing.revision + 1,
        };
        return [refreshed, ...prev.filter((t) => t.id !== existing.id)];
      }
      const nextItem: InternalToast = {
        id: newId,
        message,
        title,
        variant,
        duration,
        revision: 0,
        exiting: false,
      };
      const active = prev.filter((t) => !t.exiting);
      const exiting = prev.filter((t) => t.exiting);
      const keptActive = [nextItem, ...active].slice(0, MAX_TOASTS);
      return [...keptActive, ...exiting];
    });

    return newId;
  }, []);

  const success = useCallback(
    (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) =>
      show({ ...opts, message, variant: 'success' }),
    [show]
  );
  const error = useCallback(
    (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) =>
      show({ ...opts, message, variant: 'error' }),
    [show]
  );
  const warning = useCallback(
    (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) =>
      show({ ...opts, message, variant: 'warning' }),
    [show]
  );
  const info = useCallback(
    (message: string, opts?: Omit<ToastOptions, 'message' | 'variant'>) =>
      show({ ...opts, message, variant: 'info' }),
    [show]
  );

  const api = useMemo<ToastApi>(
    () => ({ show, success, error, warning, info, dismiss, clear }),
    [show, success, error, warning, info, dismiss, clear]
  );

  return (
    <ToastContext.Provider value={api}>
      {children}
      {toasts.length > 0 && (
        <div
          aria-label="Notifications"
          className={`pf-toast-viewport ${
            mobileActivity ? 'pf-toast-viewport--mobile-activity' : ''
          } fixed inset-x-3 sm:inset-x-auto sm:right-4 sm:w-full sm:max-w-sm z-[70] pointer-events-none flex flex-col gap-2.5`}
        >
          {toasts.map((t) => (
            <ToastItem key={t.id} toast={t} onDismiss={dismiss} />
          ))}
        </div>
      )}
    </ToastContext.Provider>
  );
};
