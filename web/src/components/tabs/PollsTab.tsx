import React, { useEffect, useState } from 'react';
import { BarChart3, Calendar, Coins, Dices, Lock, Plus, Sparkles } from 'lucide-react';
import { apiFetch } from '../../api';
import { resolveImageUrl } from '../../discordActivity';
import { ActivityEvent, WatchlistItem, WatchlistList, WatchlistPoll } from '../../types';
import { useConfirm } from '../ConfirmDialog';

interface Props {
  guildId: string;
  isAdmin: boolean;
}

const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

function formatSchedule(list: WatchlistList): string {
  if (!list.ScheduleType || list.ScheduleType === 'none') {
    return 'Manual spin only';
  }
  const hour = String(list.ScheduleHour ?? 12).padStart(2, '0');
  const tz = list.ScheduleTimezone || 'UTC';
  if (list.ScheduleType === 'weekly') {
    const dayName = WEEKDAYS[list.ScheduleDay] ?? `Day ${list.ScheduleDay}`;
    return `Weekly • ${dayName} @ ${hour}:00 ${tz}`;
  }
  return `Monthly • Day ${list.ScheduleDay} @ ${hour}:00 ${tz}`;
}

export const PollsTab: React.FC<Props> = ({ guildId, isAdmin }) => {
  const confirmDialog = useConfirm();
  const [polls, setPolls] = useState<WatchlistPoll[]>([]);
  const [lists, setLists] = useState<WatchlistList[]>([]);
  const [spinHistory, setSpinHistory] = useState<ActivityEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  // Spin state
  const [spinningListId, setSpinningListId] = useState<number | null>(null);
  const [creatingBet, setCreatingBet] = useState(false);
  const [quickBetCloseHours, setQuickBetCloseHours] = useState('48');
  const [lastWinner, setLastWinner] = useState<{ listName: string; item: WatchlistItem } | null>(null);

  // Poll form state
  const [listId, setListId] = useState<number>(0);
  const [title, setTitle] = useState('');
  const [count, setCount] = useState(5);
  const [multiVote, setMultiVote] = useState(false);
  const [durationMins, setDurationMins] = useState('');

  const load = async () => {
    setLoading(true);
    try {
      const [pRes, lRes, sRes] = await Promise.all([
        apiFetch<{ polls: WatchlistPoll[] }>(`/api/guilds/${guildId}/polls`),
        apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`),
        apiFetch<{ events: ActivityEvent[] }>(`/api/guilds/${guildId}/activity?category=spin`),
      ]);
      setPolls(pRes.polls || []);
      setLists(lRes.lists || []);
      setSpinHistory((sRes.events || []).slice(0, 8));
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

  const handleSpin = async (targetList: WatchlistList) => {
    const ok = await confirmDialog({
      eyebrow: 'Movie Club Wheel Spin',
      title: `Spin "${targetList.Name}"?`,
      message: `Pick a random unwatched title from "${targetList.Name}", mark it as Now Watching, and announce the winner in Discord.`,
      confirmLabel: 'Spin Wheel',
      tone: 'secondary',
    });
    if (!ok) return;
    setSpinningListId(targetList.ID);
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{
        winner: WatchlistItem;
        threadId?: string;
        threadName?: string;
        threadWarning?: string;
      }>(`/api/guilds/${guildId}/lists/${targetList.ID}/spin`, {
        method: 'POST',
      });
      setLastWinner({ listName: targetList.Name, item: res.winner });
      const threadNote = res.threadId
        ? ` Thread "${res.threadName}" created.`
        : '';
      setBanner(`Wheel spin winner on "${targetList.Name}": ${res.winner.Title}! Announced in Discord.${threadNote}`);
      if (res.threadWarning) {
        setError(res.threadWarning);
      }
      load();
    } catch (err: any) {
      setError(err.message);
    } finally {
      setSpinningListId(null);
    }
  };

  const handleOpenRatingBet = async (item: WatchlistItem) => {
    setCreatingBet(true);
    setError(null);
    setBanner(null);
    try {
      const closeInHours = parseFloat(quickBetCloseHours) || 48;
      const res = await apiFetch<{ line: number }>(`/api/guilds/${guildId}/bets/rating-ou`, {
        method: 'POST',
        body: JSON.stringify({ itemId: item.ID, closeInHours }),
      });
      const src = item.ExternalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB';
      setBanner(
        `Opened Rating Over/Under ${res.line.toFixed(1)} (${src}) bet for "${item.Title}" (closes in ${closeInHours}h) and posted to Discord!`
      );
    } catch (err: any) {
      setError(err.message);
    } finally {
      setCreatingBet(false);
    }
  };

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
    <div className="space-y-6">
      {banner && <div className="rounded-md bg-green-100 dark:bg-pf-win/15 border border-green-500/40 dark:border-pf-win/40 px-4 py-2.5 text-sm text-green-900 dark:text-green-400">{banner}</div>}
      {error && <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-4 py-2.5 text-sm text-red-800 dark:text-red-400">{error}</div>}

      {/* Wheel Spins Section */}
      <section className="pf-card p-5 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h3 className="pf-display text-base font-bold mt-0.5">Movie Club Wheel Spin</h3>
            <p className="text-xs text-[var(--pf-muted)] mt-1">
              Picks a random unwatched title with equal odds, marks it as Now Watching, and announces the winner in Discord.
            </p>
          </div>
        </div>

        {lastWinner && (
          <div className="rounded-lg border border-primary-500/40 bg-primary-500/10 p-3.5 flex flex-wrap items-center justify-between gap-3.5">
            <div className="flex items-center gap-3.5 min-w-0">
              {lastWinner.item.PosterURL && (
                <img
                  src={resolveImageUrl(lastWinner.item.PosterURL)}
                  alt={lastWinner.item.Title}
                  className="w-11 h-16 rounded object-cover shrink-0"
                />
              )}
              <div className="min-w-0">
                <div className="pf-micro text-primary-400">Latest Spin Winner • {lastWinner.listName}</div>
                <div className="font-semibold text-sm truncate">
                  {lastWinner.item.Title}
                  {lastWinner.item.ReleaseYear > 0 ? ` (${lastWinner.item.ReleaseYear})` : ''}
                </div>
                {lastWinner.item.AddedByUsername && (
                  <div className="text-xs text-[var(--pf-muted)]">Nominated by {lastWinner.item.AddedByUsername}</div>
                )}
              </div>
            </div>
            {isAdmin && lastWinner.item.ExternalRating > 0 && (
              <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
                <select
                  aria-label="Betting closes in"
                  value={quickBetCloseHours}
                  onChange={(e) => setQuickBetCloseHours(e.target.value)}
                  className="pf-input px-2.5 py-2 text-xs"
                >
                  <option value="12">Closes in 12h</option>
                  <option value="24">Closes in 24h</option>
                  <option value="48">Closes in 48h</option>
                  <option value="72">Closes in 3d</option>
                  <option value="120">Closes in 5d</option>
                  <option value="168">Closes in 7d</option>
                </select>
                <button
                  type="button"
                  disabled={creatingBet}
                  onClick={() => handleOpenRatingBet(lastWinner.item)}
                  className="flex-1 sm:flex-none justify-center inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                >
                  <Coins className="w-3.5 h-3.5" />
                  {creatingBet
                    ? 'Posting Bet...'
                    : `Open Rating O/U (${
                        lastWinner.item.ExternalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB'
                      } ${lastWinner.item.ExternalRating.toFixed(1)})`}
                </button>
              </div>
            )}
          </div>
        )}

        {lists.length === 0 && !loading ? (
          <div className="text-xs text-[var(--pf-muted)]">No server watchlists configured yet.</div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            {lists.map((l) => (
              <div
                key={l.ID}
                className="rounded-md border border-[var(--pf-border)] p-3.5 flex flex-wrap items-center justify-between gap-3"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="font-semibold text-sm flex items-center gap-2">
                    <span className="truncate">{l.Name}</span>
                    {l.IsDefault && (
                      <span className="text-[10px] uppercase bg-primary-500/20 text-primary-400 px-1.5 py-0.5 rounded">
                        Default
                      </span>
                    )}
                  </div>
                  <div className="text-xs text-[var(--pf-muted)] flex items-center gap-1.5">
                    <Calendar className="w-3.5 h-3.5 shrink-0" />
                    <span>{formatSchedule(l)}</span>
                  </div>
                  {l.NextSpinAt && (
                    <div className="text-[11px] text-primary-400">
                      Next auto-spin: {new Date(l.NextSpinAt).toLocaleString()}
                    </div>
                  )}
                  {l.LastSpunAt && (
                    <div className="text-[11px] text-[var(--pf-muted)]">
                      Last spun: {new Date(l.LastSpunAt).toLocaleString()}
                    </div>
                  )}
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    Discussion thread:{' '}
                    {l.AutoCreateThread ? (
                      <span className="text-green-500 dark:text-green-400 font-medium">
                        Auto{l.ThreadSpoiler ? ' (Spoiler)' : ''}
                      </span>
                    ) : (
                      <span>Off (enable in Settings → Manage Lists)</span>
                    )}
                  </div>
                </div>

                {isAdmin && (
                  <button
                    onClick={() => handleSpin(l)}
                    disabled={spinningListId !== null}
                    className="inline-flex items-center gap-1.5 rounded-md bg-secondary-500 hover:bg-secondary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                  >
                    <Sparkles className="w-3.5 h-3.5" />
                    {spinningListId === l.ID ? 'Spinning...' : 'Spin Wheel'}
                  </button>
                )}
              </div>
            ))}
          </div>
        )}

        {spinHistory.length > 0 && (
          <div className="pt-2 border-t border-[var(--pf-border)] space-y-2">
            <div className="pf-micro text-[var(--pf-muted)]">Recent Spin Results</div>
            <div className="divide-y divide-[var(--pf-border)] rounded-md border border-[var(--pf-border)]">
              {spinHistory.map((ev) => (
                <div key={ev.ID} className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex items-center gap-2 min-w-0">
                    <Dices className="w-3.5 h-3.5 text-primary-400 shrink-0" />
                    <span className="font-semibold truncate">{ev.TargetTitle || ev.Action}</span>
                    {ev.Details && <span className="text-[var(--pf-muted)] truncate">• {ev.Details}</span>}
                  </div>
                  <span className="text-[11px] text-[var(--pf-muted)] shrink-0">
                    {ev.ActorName ? `by ${ev.ActorName} • ` : ''}
                    {new Date(ev.CreatedAt).toLocaleDateString()}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>

      {/* Polls Section */}
      {isAdmin && (
        <form onSubmit={handleCreate} className="pf-card p-5 space-y-4">
          <div>
            <h3 className="pf-display text-base font-bold mt-0.5">Start New Watchlist Poll</h3>
            <p className="text-xs text-[var(--pf-muted)] mt-1">
              Randomly draws unwatched titles from a server list and posts an interactive voting poll to Discord.
            </p>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <div>
              <label className="text-xs font-medium text-[var(--pf-muted)] block mb-1">Source Watchlist</label>
              <select value={listId} onChange={(e) => setListId(Number(e.target.value))} className="pf-input w-full px-3 py-2 text-sm">
                {lists.map((l) => (
                  <option key={l.ID} value={l.ID}>
                    {l.Name}
                  </option>
                ))}
              </select>
            </div>
            <div className="md:col-span-2">
              <label className="text-xs font-medium text-[var(--pf-muted)] block mb-1">Poll Title (optional)</label>
              <input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="e.g., Friday Movie Night Vote"
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
            <div>
              <label className="text-xs font-medium text-[var(--pf-muted)] block mb-1">Choices to Draw (2–10)</label>
              <input
                type="number"
                min={2}
                max={10}
                value={count}
                onChange={(e) => setCount(Number(e.target.value))}
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
          </div>

          <div className="flex flex-wrap items-end justify-between gap-4">
            <div className="flex flex-wrap items-end gap-5">
              <div>
                <label className="text-xs font-medium text-[var(--pf-muted)] block mb-1">
                  Auto-Close Timer (minutes, optional)
                </label>
                <input
                  type="number"
                  min={5}
                  value={durationMins}
                  onChange={(e) => setDurationMins(e.target.value)}
                  placeholder="Leave blank for manual close"
                  className="pf-input px-3 py-1.5 text-xs w-56"
                />
              </div>
              <label className="inline-flex items-center gap-2 text-xs cursor-pointer pb-1.5">
                <input type="checkbox" checked={multiVote} onChange={(e) => setMultiVote(e.target.checked)} />
                <span>
                  <span className="font-medium">Allow multi-vote</span>{' '}
                  <span className="text-[var(--pf-muted)]">(members can pick more than one title)</span>
                </span>
              </label>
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
        <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading polls & spins...</div>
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
                      poll.closed ? 'bg-tertiary-700 text-tertiary-200' : 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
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
