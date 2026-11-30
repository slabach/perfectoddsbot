import React, { useEffect, useState } from 'react';
import { Film, BarChart3, Sun, Moon } from 'lucide-react';
import { apiFetch } from '../api';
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
    apiFetch<SharePayload>(`/api/share/${encodeURIComponent(token)}`)
      .then(setData)
      .catch((e) => setError(e.message));
  }, [token]);

  return (
    <div className="min-h-screen flex flex-col">
      <header className="border-b border-[var(--pf-border)] bg-[var(--pf-card)] px-4 sm:px-6 h-16 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <div className="w-8 h-8 rounded bg-primary-500 flex items-center justify-center font-bold text-white pf-display text-sm">
            PF
          </div>
          <div>
            <div className="pf-display text-sm font-bold leading-none">
              {data ? data.guildName : 'Shared Watchlist'}
            </div>
            <div className="text-[11px] text-[var(--pf-muted)]">Read-Only Public View • PerfectOddsBot</div>
          </div>
        </div>
        <button onClick={toggle} className="p-2 rounded-md border border-[var(--pf-border)] cursor-pointer">
          {mode === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
        </button>
      </header>

      <main className="flex-1 max-w-[1280px] w-full mx-auto px-4 sm:px-8 py-6 space-y-5">
        {error ? (
          <div className="pf-card p-8 text-center text-red-400">{error}</div>
        ) : !data ? (
          <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading shared watchlist...</div>
        ) : (
          <>
            <div className="flex gap-2">
              <button
                onClick={() => setTab('watchlist')}
                className={`inline-flex items-center gap-1.5 px-4 py-2 rounded-md text-xs font-semibold cursor-pointer ${
                  tab === 'watchlist' ? 'bg-primary-500 text-white' : 'pf-card text-[var(--pf-muted)]'
                }`}
              >
                <Film className="w-4 h-4" /> Watchlist
              </button>
              <button
                onClick={() => setTab('insights')}
                className={`inline-flex items-center gap-1.5 px-4 py-2 rounded-md text-xs font-semibold cursor-pointer ${
                  tab === 'insights' ? 'bg-primary-500 text-white' : 'pf-card text-[var(--pf-muted)]'
                }`}
              >
                <BarChart3 className="w-4 h-4" /> Insights
              </button>
            </div>

            {tab === 'watchlist' ? (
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
          </>
        )}
      </main>

      <footer className="bg-secondary-500 text-white py-6 px-6 text-center text-xs pf-display">
        PerfectFall • PerfectOddsBot Watchlist Console
      </footer>
    </div>
  );
};
