import React, { useEffect, useState } from 'react';
import { Trophy, Coins } from 'lucide-react';
import { apiFetch } from '../../api';
import { LeaderboardRow } from '../../types';

interface Props {
  guildId: string;
}

export const LeaderboardTab: React.FC<Props> = ({ guildId }) => {
  const [rows, setRows] = useState<LeaderboardRow[]>([]);
  const [me, setMe] = useState<LeaderboardRow | null>(null);
  const [pool, setPool] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setLoading(true);
    setError(null);
    apiFetch<{ leaderboard: LeaderboardRow[]; me: LeaderboardRow | null; pool: number }>(
      `/api/guilds/${guildId}/leaderboard`
    )
      .then((res) => {
        setRows(res.leaderboard || []);
        setMe(res.me || null);
        setPool(res.pool || 0);
      })
      .catch((e: any) => setError(e.message || 'Failed to load leaderboard'))
      .finally(() => setLoading(false));
  }, [guildId]);

  if (loading) return <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading leaderboard...</div>;
  if (error) return <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">{error}</div>;

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div className="pf-card p-4 border-l-4 border-l-primary-500 flex items-center justify-between">
          <div>
            <div className="pf-micro text-[var(--pf-muted)]">Your Standing</div>
            <div className="text-xl font-bold mt-1">
              {me ? `#${me.rank} • ${me.points.toFixed(1)} pts` : 'Not ranked yet'}
            </div>
            {me && (
              <div className="text-xs text-[var(--pf-muted)]">
                Record: {me.totalBetsWon}W – {me.totalBetsLost}L • Cards drawn: {me.totalCardsDrawn}
              </div>
            )}
          </div>
          <Trophy className="w-7 h-7 text-primary-500" />
        </div>

        <div className="pf-card p-4 border-l-4 border-l-secondary-500 flex items-center justify-between">
          <div>
            <div className="pf-micro text-[var(--pf-muted)]">Server Card Pool</div>
            <div className="text-xl font-bold mt-1">{pool.toFixed(1)} pts</div>
            <div className="text-xs text-[var(--pf-muted)]">Accumulated from card draws & effects</div>
          </div>
          <Coins className="w-7 h-7 text-secondary-400" />
        </div>
      </div>

      <div className="pf-card overflow-x-auto">
        <table className="w-full text-sm text-left">
          <thead className="border-b border-[var(--pf-border)] pf-micro text-[var(--pf-muted)] bg-[var(--pf-card-alt)]">
            <tr>
              <th className="px-2.5 sm:px-4 py-3">Rank</th>
              <th className="px-2.5 sm:px-4 py-3">Member</th>
              <th className="px-2.5 sm:px-4 py-3 text-right">Points</th>
              <th className="px-2.5 sm:px-4 py-3 text-right whitespace-nowrap">W – L</th>
              <th className="hidden sm:table-cell px-4 py-3 text-right">Win %</th>
              <th className="hidden sm:table-cell px-4 py-3 text-right">Cards</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--pf-border)]">
            {rows.map((r) => {
              const total = r.totalBetsWon + r.totalBetsLost;
              const pct = total > 0 ? Math.round((r.totalBetsWon / total) * 100) : 0;
              return (
                <tr key={r.discordId} className={r.isCurrentUser ? 'bg-primary-500/10 font-semibold' : ''}>
                  <td className="px-2.5 sm:px-4 py-2.5 font-mono text-[var(--pf-muted)]">#{r.rank}</td>
                  <td className="px-2.5 sm:px-4 py-2.5 max-w-[140px] sm:max-w-none truncate">{r.username}</td>
                  <td className="px-2.5 sm:px-4 py-2.5 text-right font-mono text-primary-400 font-semibold">
                    {r.points.toFixed(1)}
                  </td>
                  <td className="px-2.5 sm:px-4 py-2.5 text-right font-mono whitespace-nowrap">
                    <span className="text-green-400">{r.totalBetsWon}</span> –{' '}
                    <span className="text-red-400">{r.totalBetsLost}</span>
                  </td>
                  <td className="hidden sm:table-cell px-4 py-2.5 text-right font-mono text-[var(--pf-muted)]">
                    {total > 0 ? `${pct}%` : '—'}
                  </td>
                  <td className="hidden sm:table-cell px-4 py-2.5 text-right font-mono text-[var(--pf-muted)]">{r.totalCardsDrawn}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
};
