import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Server, Users } from 'lucide-react';
import { apiFetch } from '../api';
import { PublicStats } from '../types';

const POLL_INTERVAL_MS = 30_000;
const CLOCK_TICK_MS = 5_000;

function formatRelativeSync(updatedAt: string, nowMs: number): string {
  const parsed = Date.parse(updatedAt);
  if (Number.isNaN(parsed)) return 'Synced live';
  const diffSec = Math.max(0, Math.floor((nowMs - parsed) / 1000));
  if (diffSec < 10) return 'Updated just now';
  if (diffSec < 60) return `Updated ${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `Updated ${diffMin}m ago`;
  return 'Synced live';
}

interface LandingLiveStatsProps {
  enabled: boolean;
}

export const LandingLiveStats: React.FC<LandingLiveStatsProps> = ({ enabled }) => {
  const [stats, setStats] = useState<PublicStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [serversPulse, setServersPulse] = useState(false);
  const [usersPulse, setUsersPulse] = useState(false);

  const prevStatsRef = useRef<{ servers: number; users: number } | null>(null);
  const pulseTimersRef = useRef<{ servers?: number; users?: number }>({});

  const fetchStats = useCallback(async () => {
    try {
      const data = await apiFetch<PublicStats>('/api/public/stats');
      setStats(data);
      setNowMs(Date.now());

      const prev = prevStatsRef.current;
      if (prev) {
        if (data.servers !== prev.servers) {
          setServersPulse(true);
          window.clearTimeout(pulseTimersRef.current.servers);
          pulseTimersRef.current.servers = window.setTimeout(() => setServersPulse(false), 1600);
        }
        if (data.users !== prev.users) {
          setUsersPulse(true);
          window.clearTimeout(pulseTimersRef.current.users);
          pulseTimersRef.current.users = window.setTimeout(() => setUsersPulse(false), 1600);
        }
      }
      prevStatsRef.current = { servers: data.servers, users: data.users };
    } catch {
      // Fail silently — landing page remains clean without broken stats UI
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!enabled) {
      setLoading(false);
      return;
    }

    void fetchStats();

    const pollId = window.setInterval(() => {
      if (!document.hidden) {
        void fetchStats();
      }
    }, POLL_INTERVAL_MS);

    const clockId = window.setInterval(() => {
      if (!document.hidden) {
        setNowMs(Date.now());
      }
    }, CLOCK_TICK_MS);

    const handleVisibilityChange = () => {
      if (!document.hidden) {
        setNowMs(Date.now());
        void fetchStats();
      }
    };
    document.addEventListener('visibilitychange', handleVisibilityChange);

    return () => {
      window.clearInterval(pollId);
      window.clearInterval(clockId);
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      window.clearTimeout(pulseTimersRef.current.servers);
      window.clearTimeout(pulseTimersRef.current.users);
    };
  }, [enabled, fetchStats]);

  if (!enabled) {
    return null;
  }

  if (loading && !stats) {
    return (
      <div
        aria-hidden="true"
        className="w-full max-w-md pt-5 mt-2 border-t border-[var(--pf-border)] flex flex-col items-center gap-3 min-h-[96px] justify-center"
      >
        <div className="w-full grid grid-cols-[1fr_auto_1fr] items-center gap-3 sm:gap-5">
          <div className="flex flex-col items-center gap-1.5">
            <div className="h-7 w-16 rounded bg-[var(--pf-border)] animate-pulse" />
            <div className="h-3 w-24 rounded bg-[var(--pf-border)] animate-pulse" />
          </div>
          <div className="h-9 w-px bg-[var(--pf-border)]" />
          <div className="flex flex-col items-center gap-1.5">
            <div className="h-7 w-20 rounded bg-[var(--pf-border)] animate-pulse" />
            <div className="h-3 w-16 rounded bg-[var(--pf-border)] animate-pulse" />
          </div>
        </div>
        <div className="h-4 w-36 rounded bg-[var(--pf-border)] animate-pulse" />
      </div>
    );
  }

  if (!stats || (stats.servers <= 0 && stats.users <= 0)) {
    return null;
  }

  return (
    <div
      className="w-full max-w-md pt-5 mt-2 border-t border-[var(--pf-border)] flex flex-col items-center gap-3 min-h-[96px] justify-center"
      aria-live="polite"
    >
      <div className="w-full grid grid-cols-[1fr_auto_1fr] items-center gap-3 sm:gap-5">
        <div className="flex flex-col items-center gap-1">
          <div className="inline-flex items-center gap-2">
            <Server className="w-4 h-4 text-primary-500 shrink-0" />
            <span
              className={`text-2xl sm:text-[1.7rem] font-extrabold leading-none tabular-nums tracking-tight transition-colors duration-500 ${
                serversPulse ? 'text-primary-500' : 'text-[var(--pf-text)]'
              }`}
            >
              {stats.servers.toLocaleString()}
            </span>
          </div>
          <span className="pf-micro text-[10px] text-[var(--pf-muted)]">Discord Servers</span>
        </div>

        <div aria-hidden="true" className="h-9 w-px bg-[var(--pf-border)]" />

        <div className="flex flex-col items-center gap-1">
          <div className="inline-flex items-center gap-2">
            <Users className="w-4 h-4 text-primary-500 shrink-0" />
            <span
              className={`text-2xl sm:text-[1.7rem] font-extrabold leading-none tabular-nums tracking-tight transition-colors duration-500 ${
                usersPulse ? 'text-primary-500' : 'text-[var(--pf-text)]'
              }`}
            >
              {stats.users.toLocaleString()}
            </span>
          </div>
          <span className="pf-micro text-[10px] text-[var(--pf-muted)]">Users</span>
        </div>
      </div>

      <div className="inline-flex items-center gap-2 text-[11px] text-[var(--pf-muted)]">
        <span className="relative flex h-2 w-2" aria-hidden="true">
          <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
          <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500" />
        </span>
        <span className="font-semibold text-emerald-600 dark:text-emerald-400">Live</span>
        <span aria-hidden="true">&bull;</span>
        <span className="tabular-nums">{formatRelativeSync(stats.updatedAt, nowMs)}</span>
      </div>
    </div>
  );
};
