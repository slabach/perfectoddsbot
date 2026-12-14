import React, { useCallback, useEffect, useState } from 'react';
import { Award, ChevronDown, ChevronUp, Clock, Coins, Crown, Flag, Pencil, Plus, Shield, Trash2, Trophy, XCircle } from 'lucide-react';
import { apiFetch } from '../../api';
import { useTranslation } from '../../i18n';
import { GuildCompetitionsResponse, LeaderboardRow, PointsCompetitionDTO } from '../../types';
import { CurrencyConfig, formatCurrency } from '../../utils/currency';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';
import { LegacyWinnerModal } from '../competitions/LegacyWinnerModal';
import { StartCompetitionModal } from '../competitions/StartCompetitionModal';

interface Props {
  guildId: string;
  isAdmin?: boolean;
  onPointsUpdated?: () => void;
  currency?: CurrencyConfig;
}

function formatCountdown(endsAtIso: string, nowMs: number): string {
  const diff = new Date(endsAtIso).getTime() - nowMs;
  if (diff <= 0) return 'Completing soon...';
  const totalSec = Math.floor(diff / 1000);
  const days = Math.floor(totalSec / 86400);
  const hours = Math.floor((totalSec % 86400) / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  if (days > 0) return `${days}d ${hours}h ${mins}m`;
  if (hours > 0) return `${hours}h ${mins}m ${secs}s`;
  return `${mins}m ${secs}s`;
}

export const LeaderboardTab: React.FC<Props> = ({
  guildId,
  isAdmin = false,
  onPointsUpdated,
  currency,
}) => {
  const { t } = useTranslation();
  const confirmDialog = useConfirm();
  const toast = useToast();

  const [subTab, setSubTab] = useState<'standings' | 'history'>('standings');
  const [rows, setRows] = useState<LeaderboardRow[]>([]);
  const [me, setMe] = useState<LeaderboardRow | null>(null);
  const [pool, setPool] = useState(0);
  const [compData, setCompData] = useState<GuildCompetitionsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());

  const [showStartModal, setShowStartModal] = useState(false);
  const [showLegacyModal, setShowLegacyModal] = useState(false);
  const [editingLegacy, setEditingLegacy] = useState<PointsCompetitionDTO | null>(null);
  const [expandedCompIds, setExpandedCompIds] = useState<Record<number, boolean>>({});
  const [actionBusy, setActionBusy] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [lb, comps] = await Promise.all([
        apiFetch<{ leaderboard: LeaderboardRow[]; me: LeaderboardRow | null; pool: number }>(
          `/api/guilds/${guildId}/leaderboard`
        ),
        apiFetch<GuildCompetitionsResponse>(`/api/guilds/${guildId}/competitions`),
      ]);
      setRows(lb.leaderboard || []);
      setMe(lb.me || null);
      setPool(lb.pool || 0);
      setCompData(comps);
    } catch (e: any) {
      setError(e?.message || 'Failed to load leaderboard');
    } finally {
      setLoading(false);
    }
  }, [guildId]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (!compData?.active) return;
    const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [compData?.active]);

  const handleEndEarly = async () => {
    if (!compData?.active) return;
    const ok = await confirmDialog({
      title: 'End Competition Early?',
      eyebrow: 'Crown Winner',
      message: `This will immediately snapshot standings, crown the current #1 winner(s), compute superlatives, and post results for "${compData.active.name}"${compData.active.resetOnEnd ? ' (plus reset everyone\'s points)' : ''}.`,
      confirmLabel: 'End & Crown Winner',
      tone: 'primary',
    });
    if (!ok) return;

    setActionBusy(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/competitions/${compData.active.id}/end`, {
        method: 'POST',
      });
      toast.success('Competition ended and winner announced!');
      await loadAll();
      onPointsUpdated?.();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to end competition');
    } finally {
      setActionBusy(false);
    }
  };

  const handleCancelActive = async () => {
    if (!compData?.active) return;
    const ok = await confirmDialog({
      title: 'Cancel Active Competition?',
      eyebrow: 'Discard Season',
      message: `Cancel "${compData.active.name}" without crowning a winner, assigning roles, or resetting points?`,
      confirmLabel: 'Cancel Competition',
      tone: 'danger',
    });
    if (!ok) return;

    setActionBusy(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/competitions/${compData.active.id}`, {
        method: 'DELETE',
      });
      toast.success('Competition cancelled.');
      await loadAll();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to cancel competition');
    } finally {
      setActionBusy(false);
    }
  };

  const handleDeleteLegacy = async (comp: PointsCompetitionDTO) => {
    const ok = await confirmDialog({
      title: 'Delete Past Winner Entry?',
      eyebrow: 'Legacy History',
      message: `Remove "${comp.name}" from the server's past competition history and Hall of Fame?`,
      confirmLabel: 'Delete Entry',
      tone: 'danger',
    });
    if (!ok) return;

    try {
      await apiFetch(`/api/guilds/${guildId}/competitions/${comp.id}`, {
        method: 'DELETE',
      });
      toast.success('Removed legacy winner entry.');
      await loadAll();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to remove legacy entry');
    }
  };

  const toggleExpand = (id: number) => {
    setExpandedCompIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  if (loading) return <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading leaderboard...</div>;
  if (error) return <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">{error}</div>;

  const active = compData?.active || null;
  const history = compData?.history || [];
  const hallOfFame = compData?.hallOfFame || [];

  return (
    <div className="space-y-4">
      <div className="flex flex-col sm:flex-row sm:flex-wrap sm:items-center justify-between gap-2.5 sm:gap-3">
        <div className="flex w-full sm:w-auto rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-1 gap-1">
          <button
            type="button"
            onClick={() => setSubTab('standings')}
            className={`flex-none px-3 py-1.5 text-xs sm:text-sm font-medium rounded-md transition cursor-pointer whitespace-nowrap ${
              subTab === 'standings'
                ? 'bg-primary-500 text-white shadow-xs'
                : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
            }`}
          >
            {t('leaderboard.tabStandings')}
          </button>
          <button
            type="button"
            onClick={() => setSubTab('history')}
            className={`flex-1 sm:flex-none px-3 py-1.5 text-xs sm:text-sm font-medium rounded-md transition cursor-pointer truncate ${
              subTab === 'history'
                ? 'bg-primary-500 text-white shadow-xs'
                : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
            }`}
          >
            {t('leaderboard.tabHistory')}
          </button>
        </div>

        {isAdmin && subTab === 'standings' && !active && (
          <button
            type="button"
            onClick={() => setShowStartModal(true)}
            className="pf-btn-primary w-full sm:w-auto justify-center px-3.5 py-2 text-xs sm:text-sm font-semibold rounded-md inline-flex items-center gap-1.5 cursor-pointer"
          >
            <Flag className="w-4 h-4" />
            {t('leaderboard.startCompetition')}
          </button>
        )}
      </div>

      {subTab === 'standings' && (
        <>
          {active && (
            <div className="pf-card p-4 sm:p-5 border-l-4 border-l-primary-500 dark:bg-gradient-to-r dark:from-primary-500/10 dark:via-transparent dark:to-secondary-500/5 space-y-3">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="space-y-1.5">
                  <div className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-primary-100 dark:bg-primary-500/20 text-primary-800 dark:text-primary-200 border border-primary-300 dark:border-primary-500/40">
                    <Flag className="w-3 h-3" />
                    {t('competition.activeBadge')}
                  </div>
                  <h3 className="text-lg font-bold text-[var(--pf-text)]">{active.name}</h3>
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[var(--pf-muted)]">
                    <span className="inline-flex items-center gap-1 font-mono font-semibold text-primary-700 dark:text-primary-300">
                      <Clock className="w-3.5 h-3.5" />
                      {t('competition.endsIn')}: {formatCountdown(active.endsAt, nowMs)}
                    </span>
                    {active.currentLeader && (
                      <span className="inline-flex items-center gap-1">
                        <Crown className="w-3.5 h-3.5 text-amber-600 dark:text-amber-400" />
                        {t('competition.currentLeader')}: <strong className="text-[var(--pf-text)]">{active.currentLeader.username}</strong> ({formatCurrency(active.currentLeader.points, currency)})
                      </span>
                    )}
                  </div>
                </div>

                {isAdmin && (
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={actionBusy}
                      onClick={handleEndEarly}
                      className="px-3 py-1.5 text-xs font-semibold rounded-md bg-emerald-600 hover:bg-emerald-500 text-white cursor-pointer disabled:opacity-50"
                    >
                      {t('competition.endEarly')}
                    </button>
                    <button
                      type="button"
                      disabled={actionBusy}
                      onClick={handleCancelActive}
                      className="px-3 py-1.5 text-xs font-semibold rounded-md border border-red-300 dark:border-red-500/40 text-red-700 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/15 inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                    >
                      <XCircle className="w-3.5 h-3.5" />
                      {t('competition.cancel')}
                    </button>
                  </div>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2 text-[11px]">
                <span className="px-2.5 py-0.5 rounded bg-[var(--pf-card-alt)] text-[var(--pf-text)] border border-[var(--pf-border)] font-medium">
                  Tiebreak: {active.tiebreakMode === 'bets_won' ? 'Bets Won' : 'Co-Winners'}
                </span>
                {active.winnerRoleName && (
                  <span className="px-2.5 py-0.5 rounded bg-secondary-100 dark:bg-secondary-500/20 text-secondary-700 dark:text-secondary-200 border border-secondary-300 dark:border-secondary-500/40 font-medium inline-flex items-center gap-1">
                    <Shield className="w-3 h-3" />
                    Prize Role: @{active.winnerRoleName}
                  </span>
                )}
                {active.resetOnStart && (
                  <span className="px-2.5 py-0.5 rounded bg-[var(--pf-card-alt)] text-[var(--pf-text)] border border-[var(--pf-border)] font-medium">
                    Reset at Start
                  </span>
                )}
                {active.resetOnEnd && (
                  <span className="px-2.5 py-0.5 rounded bg-[var(--pf-card-alt)] text-[var(--pf-text)] border border-[var(--pf-border)] font-medium">
                    Reset at End
                  </span>
                )}
              </div>
            </div>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div className="pf-card p-4 border-l-4 border-l-primary-500 flex items-center justify-between">
              <div>
                <div className="pf-micro text-[var(--pf-muted)]">{t('leaderboard.yourStanding')}</div>
                <div className="text-xl font-bold mt-1">
                  {me ? `#${me.rank} • ${formatCurrency(me.points, currency)}` : t('leaderboard.notRankedYet')}
                </div>
                {me && (
                  <div className="text-xs text-[var(--pf-muted)]">
                    {me.totalBetsWon}W – {me.totalBetsLost}L • {t('leaderboard.colCards')}: {me.totalCardsDrawn}
                  </div>
                )}
              </div>
              <Trophy className="w-7 h-7 text-primary-500" />
            </div>

            <div className="pf-card p-4 border-l-4 border-l-secondary-500 flex items-center justify-between">
              <div>
                <div className="pf-micro text-[var(--pf-muted)]">{t('leaderboard.serverCardPool')}</div>
                <div className="text-xl font-bold mt-1">{formatCurrency(pool, currency)}</div>
                <div className="text-xs text-[var(--pf-muted)]">{t('leaderboard.poolDesc')}</div>
              </div>
              <Coins className="w-7 h-7 text-secondary-400" />
            </div>
          </div>

          <div className="pf-card overflow-x-auto">
            <table className="w-full text-sm text-left">
              <thead className="border-b border-[var(--pf-border)] pf-micro text-[var(--pf-muted)] bg-[var(--pf-card-alt)]">
                <tr>
                  <th className="px-2.5 sm:px-4 py-3">{t('leaderboard.colRank')}</th>
                  <th className="px-2.5 sm:px-4 py-3">{t('leaderboard.colMember')}</th>
                  <th className="px-2.5 sm:px-4 py-3 text-right">{t('leaderboard.colPoints')}</th>
                  <th className="px-2.5 sm:px-4 py-3 text-right whitespace-nowrap">{t('leaderboard.colRecord')}</th>
                  <th className="hidden sm:table-cell px-4 py-3 text-right">{t('leaderboard.colWinPct')}</th>
                  <th className="hidden sm:table-cell px-4 py-3 text-right">{t('leaderboard.colCards')}</th>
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
                      <td className="px-2.5 sm:px-4 py-2.5 text-right font-mono text-primary-700 dark:text-primary-400 font-semibold">
                        {formatCurrency(r.points, currency)}
                      </td>
                      <td className="px-2.5 sm:px-4 py-2.5 text-right font-mono whitespace-nowrap">
                        <span className="text-green-700 dark:text-green-400">{r.totalBetsWon}</span> –{' '}
                        <span className="text-red-700 dark:text-red-400">{r.totalBetsLost}</span>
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
        </>
      )}

      {subTab === 'history' && (
        <div className="space-y-5">
          {hallOfFame.length > 0 && (
            <div className="pf-card p-4 sm:p-5 space-y-3">
              <div className="flex items-center gap-2">
                <Crown className="w-5 h-5 text-amber-600 dark:text-amber-400" />
                <h3 className="text-base font-bold">{t('competition.hallOfFame')}</h3>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                {hallOfFame.map((entry, idx) => (
                  <div
                    key={entry.key}
                    className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex items-center justify-between gap-2"
                  >
                    <div className="min-w-0">
                      <div className="text-xs text-[var(--pf-muted)] font-mono">#{idx + 1}</div>
                      <div className="font-semibold truncate">{entry.username}</div>
                      {entry.bestPoints > 0 && (
                        <div className="text-[11px] text-[var(--pf-muted)]">
                          Best: {formatCurrency(entry.bestPoints, currency)}
                        </div>
                      )}
                    </div>
                    <div className="shrink-0 text-right">
                      <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-bold bg-amber-100 dark:bg-amber-500/20 text-amber-900 dark:text-amber-200 border border-amber-300 dark:border-amber-500/35">
                        <Trophy className="w-3.5 h-3.5" />
                        {t('competition.championshipCount', { count: entry.wins })}
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-base font-bold flex items-center gap-2 min-w-0">
                <Award className="w-5 h-5 text-primary-400 shrink-0" />
                <span className="truncate">{t('competition.pastCompetitions')}</span>
              </h3>
              {isAdmin && (
                <button
                  type="button"
                  onClick={() => {
                    setEditingLegacy(null);
                    setShowLegacyModal(true);
                  }}
                  className="pf-btn-primary px-3 py-1.5 text-xs font-semibold rounded-md inline-flex items-center gap-1.5 shrink-0 cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  {t('leaderboard.addPastWinner')}
                </button>
              )}
            </div>

            {history.length === 0 ? (
              <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
                {t('competition.noPastCompetitions')}
              </div>
            ) : (
              history.map((comp) => {
                const expanded = Boolean(expandedCompIds[comp.id]);
                const hasDetails =
                  !comp.isLegacy &&
                  ((comp.finalStandings && comp.finalStandings.length > 0) ||
                    (comp.awards && comp.awards.length > 0));
                const winnersDisplay =
                  comp.winnerNames?.length > 0
                    ? comp.winnerNames.join(', ')
                    : comp.winnerNameFallback || '—';

                return (
                  <div key={comp.id} className="pf-card p-4 space-y-3">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-bold text-base">{comp.name}</span>
                          {comp.isLegacy && (
                            <span className="px-2 py-0.5 text-[10px] font-semibold uppercase rounded bg-secondary-100 dark:bg-secondary-500/20 text-secondary-700 dark:text-secondary-200 border border-secondary-300 dark:border-secondary-500/35">
                              {t('competition.legacyBadge')}
                            </span>
                          )}
                          {comp.winnerRoleName && !comp.isLegacy && (
                            <span className="px-2 py-0.5 text-[11px] rounded bg-[var(--pf-card-alt)] text-[var(--pf-text)] border border-[var(--pf-border)] font-medium">
                              @{comp.winnerRoleName}
                            </span>
                          )}
                        </div>
                        <div className="text-sm">
                          🏆 <span className="font-semibold text-primary-700 dark:text-primary-300">{winnersDisplay}</span>
                          {(comp.winnerPoints > 0 || !comp.isLegacy) && (
                            <span className="text-[var(--pf-muted)]">
                              {' '}
                              • {formatCurrency(comp.winnerPoints, currency)}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-[var(--pf-muted)]">
                          {comp.isLegacy && comp.periodLabel
                            ? comp.periodLabel
                            : comp.completedAt
                              ? `Ended ${new Date(comp.completedAt).toLocaleDateString()}`
                              : ''}
                        </div>
                        {comp.notes && (
                          <div className="text-xs text-[var(--pf-muted)] italic">{comp.notes}</div>
                        )}
                      </div>

                      <div className="flex items-center gap-2">
                        {hasDetails && (
                          <button
                            type="button"
                            onClick={() => toggleExpand(comp.id)}
                            className="px-2.5 py-1.5 text-xs rounded-md border border-[var(--pf-border)] hover:border-primary-500 inline-flex items-center gap-1 cursor-pointer"
                          >
                            {expanded ? (
                              <>
                                Hide Details <ChevronUp className="w-3.5 h-3.5" />
                              </>
                            ) : (
                              <>
                                Standings &amp; Awards <ChevronDown className="w-3.5 h-3.5" />
                              </>
                            )}
                          </button>
                        )}
                        {isAdmin && comp.isLegacy && (
                          <>
                            <button
                              type="button"
                              onClick={() => {
                                setEditingLegacy(comp);
                                setShowLegacyModal(true);
                              }}
                              title="Edit legacy winner"
                              className="p-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
                            >
                              <Pencil className="w-3.5 h-3.5" />
                            </button>
                            <button
                              type="button"
                              onClick={() => handleDeleteLegacy(comp)}
                              title="Delete legacy winner"
                              className="p-1.5 rounded-md border border-red-300 dark:border-red-500/40 text-red-700 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/15 cursor-pointer"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          </>
                        )}
                      </div>
                    </div>

                    {expanded && hasDetails && (
                      <div className="pt-3 border-t border-[var(--pf-border)] grid grid-cols-1 lg:grid-cols-2 gap-4">
                        {comp.awards && comp.awards.length > 0 && (
                          <div className="space-y-2">
                            <div className="pf-micro text-[var(--pf-muted)]">{t('competition.superlativesTitle')}</div>
                            <div className="space-y-1.5">
                              {comp.awards.map((a) => (
                                <div
                                  key={a.key}
                                  className="rounded-md bg-[var(--pf-card-alt)] border border-[var(--pf-border)] px-3 py-2 text-xs"
                                >
                                  <div className="font-semibold">
                                    {a.emoji} {a.title}: <span className="text-primary-700 dark:text-primary-300">{a.winnerName}</span>
                                  </div>
                                  <div className="text-[var(--pf-muted)]">{a.detail}</div>
                                </div>
                              ))}
                            </div>
                          </div>
                        )}

                        {comp.finalStandings && comp.finalStandings.length > 0 && (
                          <div className="space-y-2">
                            <div className="pf-micro text-[var(--pf-muted)]">{t('competition.finalStandingsTitle')}</div>
                            <div className="rounded-md border border-[var(--pf-border)] overflow-hidden">
                              <table className="w-full text-xs">
                                <tbody className="divide-y divide-[var(--pf-border)]">
                                  {comp.finalStandings.slice(0, 10).map((st) => (
                                    <tr key={st.discordId} className={st.isWinner ? 'bg-primary-500/10 font-semibold' : ''}>
                                      <td className="px-2.5 py-1.5 font-mono text-[var(--pf-muted)]">#{st.rank}</td>
                                      <td className="px-2.5 py-1.5 truncate">
                                        {st.username} {st.isWinner ? '👑' : ''}
                                      </td>
                                      <td className="px-2.5 py-1.5 text-right font-mono text-primary-700 dark:text-primary-300 font-semibold">
                                        {formatCurrency(st.points, currency)}
                                      </td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </div>
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}

      <StartCompetitionModal
        guildId={guildId}
        open={showStartModal}
        openBetsCount={compData?.openBetsCount || 0}
        startingPoints={compData?.startingPoints || 1000}
        defaultChannelId={compData?.defaultChannelId || ''}
        currency={currency}
        onClose={() => setShowStartModal(false)}
        onStarted={() => {
          loadAll();
          onPointsUpdated?.();
        }}
      />

      <LegacyWinnerModal
        guildId={guildId}
        open={showLegacyModal}
        editing={editingLegacy}
        onClose={() => {
          setShowLegacyModal(false);
          setEditingLegacy(null);
        }}
        onSaved={loadAll}
      />
    </div>
  );
};
