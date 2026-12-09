import React, { useEffect, useState } from 'react';
import { Film, BarChart3, Sun, Moon } from 'lucide-react';
import { apiFetch, trackPortalEvent } from '../api';
import { useTheme } from '../theme';
import { GuildInsights, WatchlistItem, WatchlistList } from '../types';
import { WatchlistTab } from '../components/tabs/WatchlistTab';
import { InsightsTab } from '../components/tabs/InsightsTab';

interface SharePayload {
  guildName: string;
  lists: WatchlistList[];
  items: WatchlistItem[];
  insights: GuildInsights;
}

export const PublicShareView: React.FC<{ token: string }> = ({ token }) => {
  const { mode, toggle } = useTheme();
  const [data, setData] = useState<SharePayload | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState<'watchlist' | 'insights'>('watchlist');

  useEffect(() => {
    document.title = data?.guildName
      ? `${data.guildName} Watchlist — PerfectOddsBot`
      : 'Shared Watchlist — PerfectOddsBot';
  }, [data?.guildName]);

  useEffect(() => {
    let active = true;
    setData(null);
    setError(null);
    apiFetch<SharePayload>(`/api/share/${encodeURIComponent(token)}`)
      .then((res) => {
        if (active) setData(res);
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [token]);

  useEffect(() => {
    document.title = data?.guildName
      ? `${data.guildName} Watchlist — PerfectOddsBot`
      : 'Shared Watchlist — PerfectOddsBot';
  }, [data?.guildName]);

  useEffect(() => {
    const id = window.setInterval(() => {
      if (document.hidden) return;
      trackPortalEvent({ kind: 'heartbeat', tab: 'public-share' });
    }, 180_000);
    return () => window.clearInterval(id);
  }, []);

  return (
    <div className="min-h-screen flex flex-col">
      <header className="sticky top-0 z-30 border-b border-[var(--pf-border)] bg-[var(--pf-card)] px-3 sm:px-6 min-h-14 sm:min-h-16 py-2 flex flex-wrap items-center justify-between gap-2.5 sm:gap-3">
        <div className="flex items-center gap-2.5 sm:gap-3 min-w-0 flex-1">
          <img
            src="/logo.jpg"
            alt="PerfectOddsBot"
            className="w-8 h-8 sm:w-9 sm:h-9 rounded-full object-cover ring-1 ring-primary-500/40 shrink-0"
          />
          <div className="min-w-0">
            <div className="pf-display text-xs sm:text-sm font-bold leading-none truncate">
              {data ? data.guildName : 'Shared Watchlist'}
            </div>
            <div className="text-[11px] text-[var(--pf-muted)] mt-0.5 truncate">
              Public Watchlist
              {data ? ` • ${data.items.length} ${data.items.length === 1 ? 'title' : 'titles'}` : ''}
            </div>
          </div>
        </div>

        <button
          onClick={toggle}
          className="sm:order-3 min-w-[36px] min-h-[36px] p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition cursor-pointer shrink-0 flex items-center justify-center"
          title="Toggle Light / Dark theme"
          aria-label="Toggle Light / Dark theme"
        >
          {mode === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
        </button>

        {data && (
          <nav
            aria-label="View switch"
            className="sm:order-2 w-full sm:w-auto inline-flex items-center rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5"
          >
            <button
              onClick={() => setTab('watchlist')}
              className={`flex-1 sm:flex-none justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                tab === 'watchlist'
                  ? 'bg-primary-500 text-white shadow-sm'
                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Film className="w-3.5 h-3.5" /> Watchlist
            </button>
            <button
              onClick={() => setTab('insights')}
              className={`flex-1 sm:flex-none justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                tab === 'insights'
                  ? 'bg-primary-500 text-white shadow-sm'
                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <BarChart3 className="w-3.5 h-3.5" /> Insights
            </button>
          </nav>
        )}
      </header>

      <main className="flex-1 max-w-[1280px] w-full mx-auto px-4 sm:px-6 py-5">
        {error ? (
          <div className="pf-card p-8 text-center text-red-400">{error}</div>
        ) : !data ? (
          <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading shared watchlist...</div>
        ) : tab === 'watchlist' ? (
          <WatchlistTab
            guildId=""
            isAdmin={false}
            currentUserId=""
            readOnly
            initialLists={data.lists}
            initialItems={data.items}
          />
        ) : (
          <InsightsTab initialInsights={data.insights} />
        )}
      </main>

      <footer className="bg-secondary-500 text-white py-5 px-6 text-center text-xs pf-display">
        PerfectFall • PerfectOddsBot Watchlist
      </footer>
    </div>
  );
};
