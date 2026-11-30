import React, { useEffect, useState } from 'react';
import { BarChart3, Lock, Plus } from 'lucide-react';
import { apiFetch } from '../../api';
import { WatchlistList, WatchlistPoll } from '../../types';

interface Props {
  guildId: string;
  isAdmin: boolean;
}

export const PollsTab: React.FC<Props> = ({ guildId, isAdmin }) => {
  const [polls, setPolls] = useState<WatchlistPoll[]>([]);
  const [lists, setLists] = useState<WatchlistList[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  const [listId, setListId] = useState<number>(0);
  const [title, setTitle] = useState('');
  const [count, setCount] = useState(5);
  const [multiVote, setMultiVote] = useState(false);
  const [durationMins, setDurationMins] = useState('');

  const load = async () => {
    setLoading(true);
    try {
      const [pRes, lRes] = await Promise.all([
        apiFetch<{ polls: WatchlistPoll[] }>(`/api/guilds/${guildId}/polls`),
        apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`),
      ]);
      setPolls(pRes.polls || []);
      setLists(lRes.lists || []);
      if (listId === 0 && lRes.lists?.length) setListId(lRes.lists[0].ID);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBanner(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/polls`, {
        method: 'POST',
        body: JSON.stringify({
          listId,
          title,
          count,
          multiVote,
          durationMinutes: durationMins ? parseInt(durationMins, 10) : 0,
        }),
      });
      setTitle('');
      setDurationMins('');
      setBanner('Poll created and posted to Discord!');
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleVote = async (pollId: number, optionId: number) => {
    setError(null);
    try {
      const res = await apiFetch<{ pointsAwarded: number }>(`/api/guilds/${guildId}/polls/${pollId}/vote`, {
        method: 'POST',
        body: JSON.stringify({ optionId }),
      });
      if (res.pointsAwarded > 0) {
        setBanner(`Vote recorded! Earned +${res.pointsAwarded} participation points.`);
      }
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleClose = async (pollId: number) => {
    setError(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/polls/${pollId}/close`, { method: 'POST' });
      setBanner('Poll closed and Discord embed updated.');
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  return (
    <div className="space-y-5">
      {banner && <div className="rounded-md bg-pf-win/15 border border-pf-win/40 px-4 py-2.5 text-sm text-green-400">{banner}</div>}
      {error && <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 px-4 py-2.5 text-sm text-red-400">{error}</div>}

      {isAdmin && (
        <form onSubmit={handleCreate} className="pf-card p-5 space-y-3">
          <div className="pf-micro text-primary-400">Admin Controls</div>
          <h3 className="pf-display text-base font-bold">Start New Watchlist Poll</h3>
          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <select value={listId} onChange={(e) => setListId(Number(e.target.value))} className="pf-input px-3 py-2 text-sm">
              {lists.map((l) => (
                <option key={l.ID} value={l.ID}>
                  {l.Name}
                </option>
              ))}
            </select>
            <input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Custom poll title (optional)"
              className="pf-input px-3 py-2 text-sm md:col-span-2"
            />
            <input
              type="number"
              min={2}
              max={10}
              value={count}
              onChange={(e) => setCount(Number(e.target.value))}
              className="pf-input px-3 py-2 text-sm"
              title="Number of random titles"
            />
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-4 text-xs">
              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input type="checkbox" checked={multiVote} onChange={(e) => setMultiVote(e.target.checked)} />
                Allow multi-vote
              </label>
              <input
                type="number"
                min={5}
                value={durationMins}
                onChange={(e) => setDurationMins(e.target.value)}
                placeholder="Auto-close minutes (optional)"
                className="pf-input px-2.5 py-1 text-xs w-48"
              />
            </div>
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer"
            >
              <Plus className="w-4 h-4" /> Create & Post Poll
            </button>
          </div>
        </form>
      )}

      {loading ? (
        <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading polls...</div>
      ) : polls.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">
          <BarChart3 className="w-8 h-8 mx-auto mb-2 opacity-50" />
          No polls yet for this server.
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {polls.map((poll) => (
            <div key={poll.id} className="pf-card p-4 space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <span
                    className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                      poll.closed ? 'bg-tertiary-700 text-tertiary-200' : 'bg-pf-win/20 text-green-400'
                    }`}
                  >
                    {poll.closed ? 'Closed' : 'Active'}
                  </span>
                  <h4 className="font-semibold text-base mt-1">{poll.title}</h4>
                  <div className="text-xs text-[var(--pf-muted)]">
                    {poll.totalVotes} vote(s) • {poll.multiVote ? 'Multi-vote' : 'Single vote'}
                  </div>
                </div>
                {isAdmin && !poll.closed && (
                  <button
                    onClick={() => handleClose(poll.id)}
                    className="inline-flex items-center gap-1 text-xs text-red-400 border border-red-500/30 hover:bg-red-500/10 rounded px-2.5 py-1 cursor-pointer"
                  >
                    <Lock className="w-3.5 h-3.5" /> Close
                  </button>
                )}
              </div>

              <div className="space-y-2">
                {poll.options.map((opt) => {
                  const pct = poll.totalVotes > 0 ? Math.round((opt.votes / poll.totalVotes) * 100) : 0;
                  return (
                    <button
                      key={opt.id}
                      disabled={poll.closed}
                      onClick={() => handleVote(poll.id, opt.id)}
                      className={`w-full text-left rounded-md border p-2.5 transition ${
                        opt.userVoted
                          ? 'border-primary-500 bg-primary-500/10'
                          : 'border-[var(--pf-border)] hover:border-primary-500/60'
                      } ${poll.closed ? 'cursor-default' : 'cursor-pointer'}`}
                    >
                      <div className="flex justify-between text-xs font-medium mb-1">
                        <span>
                          {opt.label} {opt.userVoted && <span className="text-primary-400">✓</span>}
                        </span>
                        <span className="font-mono text-[var(--pf-muted)]">
                          {opt.votes} ({pct}%)
                        </span>
                      </div>
                      <div className="h-1.5 rounded-full bg-[var(--pf-divider)] overflow-hidden">
                        <div className="h-full rounded-full bg-primary-500" style={{ width: `${pct}%` }} />
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
