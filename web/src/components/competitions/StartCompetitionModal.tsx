import React, { useEffect, useMemo, useState } from 'react';
import { AlertTriangle, Calendar, ShieldAlert, Trophy, X } from 'lucide-react';
import { apiFetch } from '../../api';
import { GuildRolesResponse } from '../../types';
import { CurrencyConfig, formatCurrency } from '../../utils/currency';
import { DateTimePicker } from '../DateTimePicker';
import { useToast } from '../Toast';

interface Props {
  guildId: string;
  open: boolean;
  openBetsCount: number;
  startingPoints: number;
  defaultChannelId: string;
  currency?: CurrencyConfig;
  onClose: () => void;
  onStarted: () => void;
}

function toLocalDatetimeInputValue(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export const StartCompetitionModal: React.FC<Props> = ({
  guildId,
  open,
  openBetsCount,
  startingPoints,
  defaultChannelId,
  currency,
  onClose,
  onStarted,
}) => {
  const toast = useToast();
  const [rolesData, setRolesData] = useState<GuildRolesResponse | null>(null);
  const [loadingRoles, setLoadingRoles] = useState(false);

  const [name, setName] = useState('');
  const [endsAtLocal, setEndsAtLocal] = useState(() =>
    toLocalDatetimeInputValue(new Date(Date.now() + 7 * 24 * 60 * 60 * 1000))
  );
  const [tiebreakMode, setTiebreakMode] = useState<'co_winners' | 'bets_won'>('co_winners');
  const [channelId, setChannelId] = useState(defaultChannelId || '');
  const [resetOnStart, setResetOnStart] = useState(false);
  const [resetOnEnd, setResetOnEnd] = useState(false);
  const [awardRoleEnabled, setAwardRoleEnabled] = useState(false);
  const [winnerRoleId, setWinnerRoleId] = useState('');
  const [roleSearch, setRoleSearch] = useState('');
  const [removeRoleFromPrevWinner, setRemoveRoleFromPrevWinner] = useState(true);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName('');
    setEndsAtLocal(toLocalDatetimeInputValue(new Date(Date.now() + 7 * 24 * 60 * 60 * 1000)));
    setTiebreakMode('co_winners');
    setChannelId(defaultChannelId || '');
    setResetOnStart(false);
    setResetOnEnd(false);
    setAwardRoleEnabled(false);
    setWinnerRoleId('');
    setRoleSearch('');
    setRemoveRoleFromPrevWinner(true);
    setSubmitting(false);
    setLoadingRoles(true);
    apiFetch<GuildRolesResponse>(`/api/guilds/${guildId}/roles`)
      .then((res) => {
        setRolesData(res);
        if (!defaultChannelId && res.channels?.length > 0) {
          setChannelId(res.channels[0].id);
        }
      })
      .catch(() => setRolesData(null))
      .finally(() => setLoadingRoles(false));
  }, [open, guildId, defaultChannelId]);

  const filteredRoles = useMemo(() => {
    const list = rolesData?.roles || [];
    const q = roleSearch.trim().toLowerCase();
    if (!q) return list;
    return list.filter((r) => r.name.toLowerCase().includes(q));
  }, [rolesData, roleSearch]);

  if (!open) return null;

  const applyPreset = (preset: '7d' | '14d' | 'eom') => {
    const now = new Date();
    let target: Date;
    if (preset === '7d') {
      target = new Date(now.getTime() + 7 * 24 * 60 * 60 * 1000);
    } else if (preset === '14d') {
      target = new Date(now.getTime() + 14 * 24 * 60 * 60 * 1000);
    } else {
      target = new Date(now.getFullYear(), now.getMonth() + 1, 0, 23, 59, 0, 0);
      if (target.getTime() <= now.getTime() + 60_000) {
        target = new Date(now.getFullYear(), now.getMonth() + 2, 0, 23, 59, 0, 0);
      }
    }
    setEndsAtLocal(toLocalDatetimeInputValue(target));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = new Date(endsAtLocal);
    if (!endsAtLocal || Number.isNaN(parsed.getTime())) {
      toast.error('Please pick a valid future end date and time.');
      return;
    }
    if (awardRoleEnabled && !winnerRoleId) {
      toast.error('Select a Discord role to award, or turn off the winner role option.');
      return;
    }

    setSubmitting(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/competitions`, {
        method: 'POST',
        body: JSON.stringify({
          name: name.trim(),
          endsAt: parsed.toISOString(),
          tiebreakMode,
          channelId,
          resetOnStart,
          resetOnEnd,
          winnerRoleId: awardRoleEnabled ? winnerRoleId : '',
          removeRoleFromPrevWinner,
        }),
      });
      toast.success('Points competition started!');
      onStarted();
      onClose();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to start competition');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 backdrop-blur-xs p-4">
      <div className="pf-card w-full max-w-xl max-h-[90vh] overflow-y-auto p-5 sm:p-6 space-y-4">
        <div className="flex items-start justify-between gap-3">
          <div>
            <div className="pf-micro text-primary-600 dark:text-primary-400">Leaderboard Season</div>
            <h3 className="text-lg font-bold flex items-center gap-2 mt-0.5">
              <Trophy className="w-5 h-5 text-primary-600 dark:text-primary-400" />
              Start Points Competition
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="text-xs font-medium block mb-1">Competition Name (optional)</label>
            <input
              type="text"
              maxLength={120}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g., March Madness Sprint (defaults to Points Competition #N)"
              className="pf-input w-full px-3 py-2 text-sm"
            />
          </div>

          <div>
            <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
              <label className="text-xs font-medium flex items-center gap-1.5">
                <Calendar className="w-3.5 h-3.5 text-primary-600 dark:text-primary-400" />
                End Date &amp; Time
              </label>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => applyPreset('7d')}
                  className="text-[11px] px-2 py-0.5 rounded border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
                >
                  7 Days
                </button>
                <button
                  type="button"
                  onClick={() => applyPreset('14d')}
                  className="text-[11px] px-2 py-0.5 rounded border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
                >
                  14 Days
                </button>
                <button
                  type="button"
                  onClick={() => applyPreset('eom')}
                  className="text-[11px] px-2 py-0.5 rounded border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
                >
                  End of Month
                </button>
              </div>
            </div>
            <DateTimePicker
              value={endsAtLocal}
              onChange={setEndsAtLocal}
              minDate={new Date(Date.now() + 60 * 1000)}
              maxDate={new Date(Date.now() + 365 * 24 * 60 * 60 * 1000)}
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="text-xs font-medium block mb-1">Tiebreak Mode</label>
              <select
                value={tiebreakMode}
                onChange={(e) => setTiebreakMode(e.target.value as 'co_winners' | 'bets_won')}
                className="pf-input w-full px-3 py-2 text-sm"
              >
                <option value="co_winners">Co-Winners (all tied #1 share win)</option>
                <option value="bets_won">Tiebreak by Bets Won (in window)</option>
              </select>
            </div>
            <div>
              <label className="text-xs font-medium block mb-1">Announcement Channel</label>
              <select
                value={channelId}
                onChange={(e) => setChannelId(e.target.value)}
                className="pf-input w-full px-3 py-2 text-sm"
              >
                {(rolesData?.channels || []).length === 0 ? (
                  <option value={channelId}>Default Betting Channel</option>
                ) : (
                  (rolesData?.channels || []).map((ch) => (
                    <option key={ch.id} value={ch.id}>
                      #{ch.name}
                    </option>
                  ))
                )}
              </select>
            </div>
          </div>

          <div className="space-y-2.5 pt-1 border-t border-[var(--pf-border)]">
            <label className="flex items-start gap-2.5 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={resetOnStart}
                onChange={(e) => setResetOnStart(e.target.checked)}
                className="mt-0.5"
              />
              <div>
                <div className="text-sm font-medium">Reset everyone&apos;s points at the start?</div>
                <div className="text-xs text-[var(--pf-muted)]">
                  Default: No. Sets all members&apos; balance to server starting points (
                  {formatCurrency(startingPoints, currency)}). Lifetime W-L stats and cards stay intact.
                </div>
              </div>
            </label>

            {resetOnStart && openBetsCount > 0 && (
              <div className="rounded-md bg-amber-50 dark:bg-amber-500/15 border border-amber-400 dark:border-amber-500/40 p-3 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2">
                <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                <div>
                  There {openBetsCount === 1 ? 'is currently 1 open unresolved bet' : `are currently ${openBetsCount} open unresolved bets`} in this server. Resetting points now will still let those bets settle afterward.
                </div>
              </div>
            )}

            <label className="flex items-start gap-2.5 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={resetOnEnd}
                onChange={(e) => setResetOnEnd(e.target.checked)}
                className="mt-0.5"
              />
              <div>
                <div className="text-sm font-medium">Reset everyone&apos;s points at the end?</div>
                <div className="text-xs text-[var(--pf-muted)]">
                  Default: No. Resets balances to {formatCurrency(startingPoints, currency)} right after snapshotting standings and crowning the winner.
                </div>
              </div>
            </label>

            <label className="flex items-start gap-2.5 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={awardRoleEnabled}
                onChange={(e) => setAwardRoleEnabled(e.target.checked)}
                className="mt-0.5"
              />
              <div>
                <div className="text-sm font-medium">Award a special Discord role to the winner?</div>
                <div className="text-xs text-[var(--pf-muted)]">
                  Default: None. Automatically assigns a server role when the competition ends.
                </div>
              </div>
            </label>
          </div>

          {awardRoleEnabled && (
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-3">
              {rolesData?.setupInstructions && (
                <div className="rounded-md bg-amber-50 dark:bg-amber-500/15 border border-amber-400 dark:border-amber-500/40 p-2.5 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2">
                  <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
                  <div>{rolesData.setupInstructions}</div>
                </div>
              )}

              <div>
                <label className="text-xs font-medium block mb-1">
                  Search &amp; Select Winner Role {loadingRoles && '(Loading...)'}
                </label>
                <input
                  type="text"
                  value={roleSearch}
                  onChange={(e) => setRoleSearch(e.target.value)}
                  placeholder="Filter roles..."
                  className="pf-input w-full px-3 py-1.5 text-xs mb-2"
                />
                <select
                  value={winnerRoleId}
                  onChange={(e) => setWinnerRoleId(e.target.value)}
                  className="pf-input w-full px-3 py-2 text-sm"
                >
                  <option value="">-- Select a role --</option>
                  {filteredRoles.map((r) => (
                    <option key={r.id} value={r.id} disabled={!r.assignable}>
                      @{r.name}
                      {!r.assignable ? ` (Unavailable: ${r.reason})` : ''}
                    </option>
                  ))}
                </select>
              </div>

              <label className="flex items-center gap-2 text-xs cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={removeRoleFromPrevWinner}
                  onChange={(e) => setRemoveRoleFromPrevWinner(e.target.checked)}
                />
                Remove this role from the previous competition winner automatically
              </label>
            </div>
          )}

          <div className="flex items-center justify-end gap-2.5 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-2 text-sm rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="pf-btn-primary px-4 py-2 text-sm font-semibold rounded-md cursor-pointer disabled:opacity-50"
            >
              {submitting ? 'Starting...' : 'Start Competition'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
