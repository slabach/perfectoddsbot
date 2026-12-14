import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Calendar, ChevronLeft, ChevronRight, Clock } from 'lucide-react';

interface DateTimePickerProps {
  value: string;
  onChange: (next: string) => void;
  minDate?: Date;
  maxDate?: Date;
  className?: string;
  placeholder?: string;
}

const WEEKDAY_LABELS = ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'];
const MONTH_NAMES = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
];

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

function parseLocalValue(val: string): Date | null {
  if (!val) return null;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(val.trim());
  if (!m) return null;
  const year = Number(m[1]);
  const month = Number(m[2]) - 1;
  const day = Number(m[3]);
  const hour = Number(m[4]);
  const minute = Number(m[5]);
  const d = new Date(year, month, day, hour, minute, 0, 0);
  if (
    Number.isNaN(d.getTime()) ||
    d.getFullYear() !== year ||
    d.getMonth() !== month ||
    d.getDate() !== day
  ) {
    return null;
  }
  return d;
}

function formatLocalValue(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

function formatDisplay(d: Date): string {
  const datePart = d.toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  });
  const timePart = d.toLocaleTimeString(undefined, {
    hour: 'numeric',
    minute: '2-digit',
  });
  return `${datePart} • ${timePart}`;
}

function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, 0, 0, 0);
}

function endOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate(), 23, 59, 59, 999);
}

export const DateTimePicker: React.FC<DateTimePickerProps> = ({
  value,
  onChange,
  minDate,
  maxDate,
  className = '',
  placeholder = 'Select date & time...',
}) => {
  const parsed = useMemo(() => parseLocalValue(value), [value]);
  const fallbackNow = useMemo(() => new Date(), []);
  const anchor = parsed ?? fallbackNow;

  const [open, setOpen] = useState(false);
  const [viewYear, setViewYear] = useState(() => anchor.getFullYear());
  const [viewMonth, setViewMonth] = useState(() => anchor.getMonth());
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!parsed) return;
    setViewYear(parsed.getFullYear());
    setViewMonth(parsed.getMonth());
  }, [parsed]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown, true);
    };
  }, [open]);

  const currentHour24 = anchor.getHours();
  const currentMinute = anchor.getMinutes();
  const isPM = currentHour24 >= 12;
  const hour12 = currentHour24 % 12 === 0 ? 12 : currentHour24 % 12;

  const minuteOptions = useMemo(() => {
    const base = new Set<number>();
    for (let m = 0; m < 60; m += 5) {
      base.add(m);
    }
    base.add(currentMinute);
    return Array.from(base).sort((a, b) => a - b);
  }, [currentMinute]);

  const calendarCells = useMemo(() => {
    const firstWeekday = new Date(viewYear, viewMonth, 1).getDay();
    const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate();
    const cells: Array<number | null> = [];
    for (let i = 0; i < firstWeekday; i++) {
      cells.push(null);
    }
    for (let d = 1; d <= daysInMonth; d++) {
      cells.push(d);
    }
    while (cells.length % 7 !== 0) {
      cells.push(null);
    }
    return cells;
  }, [viewYear, viewMonth]);

  const isDayDisabled = (day: number): boolean => {
    const cellDate = new Date(viewYear, viewMonth, day);
    if (minDate && endOfDay(cellDate).getTime() < startOfDay(minDate).getTime()) {
      return true;
    }
    if (maxDate && startOfDay(cellDate).getTime() > endOfDay(maxDate).getTime()) {
      return true;
    }
    return false;
  };

  const commitDate = (next: Date) => {
    let adjusted = next;
    if (minDate && adjusted.getTime() < minDate.getTime()) {
      adjusted = new Date(minDate.getTime());
    }
    if (maxDate && adjusted.getTime() > maxDate.getTime()) {
      adjusted = new Date(maxDate.getTime());
    }
    onChange(formatLocalValue(adjusted));
  };

  const handleSelectDay = (day: number) => {
    if (isDayDisabled(day)) return;
    const base = parsed ?? new Date();
    const next = new Date(viewYear, viewMonth, day, base.getHours(), base.getMinutes(), 0, 0);
    commitDate(next);
  };

  const handleHourChange = (nextHour12: number) => {
    const base = parsed ?? new Date();
    let h24 = nextHour12 % 12;
    if (isPM) h24 += 12;
    const next = new Date(base.getFullYear(), base.getMonth(), base.getDate(), h24, base.getMinutes(), 0, 0);
    commitDate(next);
  };

  const handleMinuteChange = (nextMinute: number) => {
    const base = parsed ?? new Date();
    const next = new Date(base.getFullYear(), base.getMonth(), base.getDate(), base.getHours(), nextMinute, 0, 0);
    commitDate(next);
  };

  const handleMeridiemChange = (nextPM: boolean) => {
    if (nextPM === isPM) return;
    const base = parsed ?? new Date();
    const h24 = (base.getHours() % 12) + (nextPM ? 12 : 0);
    const next = new Date(base.getFullYear(), base.getMonth(), base.getDate(), h24, base.getMinutes(), 0, 0);
    commitDate(next);
  };

  const stepMonth = (delta: number) => {
    const d = new Date(viewYear, viewMonth + delta, 1);
    setViewYear(d.getFullYear());
    setViewMonth(d.getMonth());
  };

  const today = new Date();
  const isToday = (day: number) =>
    today.getFullYear() === viewYear && today.getMonth() === viewMonth && today.getDate() === day;
  const isSelected = (day: number) =>
    Boolean(
      parsed &&
        parsed.getFullYear() === viewYear &&
        parsed.getMonth() === viewMonth &&
        parsed.getDate() === day
    );

  return (
    <div ref={rootRef} className={`space-y-2 ${className}`}>
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        aria-expanded={open}
        className={`pf-input w-full px-3 py-2 text-sm flex items-center justify-between gap-2 text-left cursor-pointer transition ${
          open ? 'ring-2 ring-primary-500 border-primary-500' : 'hover:border-primary-500/60'
        }`}
      >
        <span className={`truncate ${parsed ? 'text-[var(--pf-text)] font-medium' : 'text-[var(--pf-muted)]'}`}>
          {parsed ? formatDisplay(parsed) : placeholder}
        </span>
        <Calendar className="w-4 h-4 text-[var(--pf-muted)] shrink-0" />
      </button>

      {open && (
        <div className="rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-3 shadow-md">
          {/* Month navigation */}
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => stepMonth(-1)}
              aria-label="Previous month"
              className="p-1.5 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 text-[var(--pf-text)] cursor-pointer transition"
            >
              <ChevronLeft className="w-4 h-4" />
            </button>
            <div className="text-xs sm:text-sm font-bold text-[var(--pf-text)]">
              {MONTH_NAMES[viewMonth]} {viewYear}
            </div>
            <button
              type="button"
              onClick={() => stepMonth(1)}
              aria-label="Next month"
              className="p-1.5 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 text-[var(--pf-text)] cursor-pointer transition"
            >
              <ChevronRight className="w-4 h-4" />
            </button>
          </div>

          {/* Calendar grid */}
          <div className="grid grid-cols-7 gap-1 text-center">
            {WEEKDAY_LABELS.map((wd) => (
              <div key={wd} className="text-[10px] font-semibold uppercase tracking-wide text-[var(--pf-muted)] py-1">
                {wd}
              </div>
            ))}
            {calendarCells.map((day, idx) => {
              if (day === null) {
                return <div key={`empty-${idx}`} className="h-8" />;
              }
              const disabled = isDayDisabled(day);
              const selected = isSelected(day);
              const todayCell = isToday(day);
              return (
                <button
                  key={`day-${day}`}
                  type="button"
                  disabled={disabled}
                  onClick={() => handleSelectDay(day)}
                  className={`h-8 rounded-lg text-xs font-medium transition flex items-center justify-center ${
                    selected
                      ? 'bg-primary-500 text-white font-bold shadow-xs cursor-pointer'
                      : disabled
                      ? 'text-[var(--pf-muted)]/35 cursor-not-allowed'
                      : todayCell
                      ? 'border border-primary-500/60 text-primary-600 dark:text-primary-400 hover:bg-primary-500/15 cursor-pointer'
                      : 'text-[var(--pf-text)] hover:bg-[var(--pf-card)] cursor-pointer'
                  }`}
                >
                  {day}
                </button>
              );
            })}
          </div>

          {/* Time picker row */}
          <div className="border-t border-[var(--pf-border)] pt-2.5 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 flex-wrap">
              <Clock className="w-3.5 h-3.5 text-[var(--pf-muted)] shrink-0" />
              <select
                aria-label="Hour"
                value={hour12}
                onChange={(e) => handleHourChange(Number(e.target.value))}
                className="pf-input px-2 py-1 text-xs font-mono cursor-pointer"
              >
                {Array.from({ length: 12 }, (_, idx) => idx + 1).map((h) => (
                  <option key={h} value={h}>
                    {h}
                  </option>
                ))}
              </select>
              <span className="text-xs font-bold text-[var(--pf-muted)]">:</span>
              <select
                aria-label="Minute"
                value={currentMinute}
                onChange={(e) => handleMinuteChange(Number(e.target.value))}
                className="pf-input px-2 py-1 text-xs font-mono cursor-pointer"
              >
                {minuteOptions.map((m) => (
                  <option key={m} value={m}>
                    {pad2(m)}
                  </option>
                ))}
              </select>
              <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 gap-0.5">
                <button
                  type="button"
                  onClick={() => handleMeridiemChange(false)}
                  className={`px-2 py-0.5 rounded text-[11px] font-semibold cursor-pointer transition ${
                    !isPM ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  AM
                </button>
                <button
                  type="button"
                  onClick={() => handleMeridiemChange(true)}
                  className={`px-2 py-0.5 rounded text-[11px] font-semibold cursor-pointer transition ${
                    isPM ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  PM
                </button>
              </div>
            </div>

            <button
              type="button"
              onClick={() => setOpen(false)}
              className="px-3 py-1 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold cursor-pointer transition ml-auto"
            >
              Done
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
