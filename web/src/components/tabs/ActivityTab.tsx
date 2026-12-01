import React, { useEffect, useState } from 'react';
import { apiFetch } from '../../api';
import { ActivityEvent } from '../../types';

interface Props {
  guildId: string;
}

const CATEGORIES = [
  { key: 'all', label: 'All' },
  { key: 'watchlist', label: 'Watchlist' },
  { key: 'spin', label: 'Spins' },
  { key: 'poll', label: 'Polls' },
  { key: 'rating', label: 'Ratings' },
  { key: 'bet', label: 'Bets' },
  { key: 'console', label: 'Console' },
];

export const ActivityTab: React.FC<Props> = ({ guildId }) => {
  const [category, setCategory] = useState('all');
  const [events, setEvents] = useState<ActivityEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setLoading(true);
    setError(null);
    apiFetch<{ events: ActivityEvent[] }>(`/api/guilds/${guildId}/activity?category=${category}`)
      .then((res) => setEvents(res.events || []))
      .catch((e: any) => setError(e.message || 'Failed to load activity'))
      .finally(() => setLoading(false));
  }, [guildId, category]);

  if (error) return <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 p-4 text-sm text-red-400">{error}</div>;

  // Group chronologically by day
  const grouped = events.reduce<Record<string, ActivityEvent[]>>((acc, ev) => {
    const dayKey = new Date(ev.CreatedAt).toLocaleDateString(undefined, {
      weekday: 'long',
      month: 'short',
      day: 'numeric',
      year: 'numeric',
    });
    if (!acc[dayKey]) acc[dayKey] = [];
    acc[dayKey].push(ev);
    return acc;
  }, {});

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-1.5">
          {CATEGORIES.map((c) => (
            <button
              key={c.key}
              onClick={() => setCategory(c.key)}
              className={`px-3 py-1 rounded-full text-xs font-semibold transition cursor-pointer ${
                category === c.key
                  ? 'bg-primary-500 text-white'
                  : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              {c.label}
            </button>
          ))}
        </div>
        <div className="text-xs text-[var(--pf-muted)]">{events.length} events (auto-pruned after 90 days)</div>
      </div>

      {loading ? (
        <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading activity...</div>
      ) : events.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">No activity recorded yet.</div>
      ) : (
        <div className="space-y-4">
          {Object.entries(grouped).map(([day, list]) => (
            <div key={day} className="space-y-1.5">
              <div className="pf-micro text-[var(--pf-muted)] px-1">{day}</div>
              <div className="pf-card divide-y divide-[var(--pf-border)]">
                {list.map((ev) => (
                  <div key={ev.ID} className="px-4 py-2.5 flex items-center justify-between gap-4 text-sm">
                    <div className="flex items-center gap-2.5 min-w-0">
                      <span className="w-2 h-2 rounded-full bg-primary-500 shrink-0" />
                      <div className="truncate">
                        <span className="font-semibold">{ev.ActorName || ev.ActorDiscordID}</span>{' '}
                        <span className="text-[var(--pf-muted)]">{ev.Action.replace(/_/g, ' ')}</span>{' '}
                        {ev.TargetTitle && <span className="font-medium">{ev.TargetTitle}</span>}
                        {ev.Details && (
                          <span className="text-xs text-[var(--pf-muted)] ml-2 hidden sm:inline">— {ev.Details}</span>
                        )}
                      </div>
                    </div>
                    <span className="text-xs font-mono text-[var(--pf-muted)] shrink-0">
                      {new Date(ev.CreatedAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
