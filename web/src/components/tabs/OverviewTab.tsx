import React, { useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  Check,
  Coins,
  Copy,
  Download,
  Film,
  Flame,
  Link2,
  Loader2,
  RefreshCw,
  Settings,
  Shield,
  ShoppingBag,
  Sparkles,
  Target,
  Trophy,
  Tv,
  Upload,
} from 'lucide-react';
import { apiFetch, downloadAuthenticatedFile } from '../../api';
import { isDiscordActivity, resolveImageUrl } from '../../discordActivity';
import { useTranslation } from '../../i18n';
import { DailyClaimResponse, DailyStatusDTO, GuildOverview, WeeklyQuestClaimResponse, WeeklyQuestsPayload } from '../../types';
import { formatCurrency } from '../../utils/currency';
import { ImportResult, ImportWatchlistModal } from '../ImportWatchlistModal';
import { useToast } from '../Toast';

type NavTabKey =
  | 'overview'
  | 'watchlist'
  | 'insights'
  | 'polls'
  | 'activity'
  | 'betting'
  | 'leaderboard'
  | 'cards'
  | 'store'
  | 'settings';

interface Props {
  overview: GuildOverview;
  onRefresh: () => void;
  onNavigate: (tab: NavTabKey) => void;
}

function formatOdds(o: number): string {
  return o > 0 ? `+${o}` : `${o}`;
}

function formatActivityAction(action: string): string {
  const map: Record<string, string> = {
    update_settings: 'updated settings for',
    create_cfb_bet: 'posted CFB bet',
    create_cbb_bet: 'posted CBB bet',
    create_bet: 'created bet',
    create_rating_bet: 'opened Rating O/U for',
    auto_close_rating_bet: 'auto-closed Rating O/U for',
    auto_resolve_rating_bet: 'resolved Rating O/U for',
    resolve_bet: 'resolved bet',
    rate: 'rated',
    add: 'added',
    remove: 'removed',
    status: 'updated status of',
    spin: 'spun the wheel on',
    create_poll: 'started poll',
    close_poll: 'closed poll',
    generate_share_link: 'generated share link for',
    revoke_share_link: 'revoked share link for',
    import_watchlist: 'imported titles into',
    clear_list: 'cleared list',
  };
  return map[action] || action.replace(/_/g, ' ');
}

function formatShortTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const diffMs = Date.now() - d.getTime();
  const diffMins = Math.floor(diffMs / 60000);
  if (diffMins < 1) return 'Just now';
  if (diffMins < 60) return `${diffMins}m ago`;
  const diffHours = Math.floor(diffMins / 60);
  if (diffHours < 24) return `${diffHours}h ago`;
  const diffDays = Math.floor(diffHours / 24);
  if (diffDays < 7) return `${diffDays}d ago`;
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

export const OverviewTab: React.FC<Props> = ({ overview, onRefresh, onNavigate }) => {
  const { t } = useTranslation();
  const { guild, counts } = overview;
  const me = overview.me ?? null;
  const openBets = overview.openBets ?? [];
  const topLeaders = overview.topLeaders ?? [];
  const recentActivity = overview.recentActivity ?? [];
  const nowWatching = overview.nowWatching ?? [];
  const activeEffects = overview.activeEffects ?? [];
  const cardsOn = guild.cardDrawingEnabled !== false;

  const toast = useToast();
  const [shareUrl, setShareUrl] = useState(guild.shareUrl || '');
  const [copied, setCopied] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [busy, setBusy] = useState(false);
  const [dailyStatus, setDailyStatus] = useState<DailyStatusDTO | null>(null);
  const [claimingDaily, setClaimingDaily] = useState(false);
  const [questsData, setQuestsData] = useState<WeeklyQuestsPayload | null>(null);
  const [claimingQuestKey, setClaimingQuestKey] = useState<string | null>(null);
  const [rerollingQuestId, setRerollingQuestId] = useState<number | null>(null);

  useEffect(() => {
    let cancelled = false;
    apiFetch<DailyStatusDTO>(`/api/guilds/${guild.id}/daily`)
      .then((res) => {
        if (!cancelled) setDailyStatus(res);
      })
      .catch(() => {
        if (!cancelled) setDailyStatus(null);
      });
    apiFetch<WeeklyQuestsPayload>(`/api/guilds/${guild.id}/quests`)
      .then((res) => {
        if (!cancelled) setQuestsData(res);
      })
      .catch(() => {
        if (!cancelled) setQuestsData(null);
      });
    return () => {
      cancelled = true;
    };
  }, [guild.id]);

  const handleClaimQuest = async (target: number | 'all') => {
    const key = String(target);
    if (claimingQuestKey) return;
    setClaimingQuestKey(key);
    try {
      const res = await apiFetch<WeeklyQuestClaimResponse>(`/api/guilds/${guild.id}/quests/${key}/claim`, {
        method: 'POST',
      });
      setQuestsData(res.quests);
      toast.success(`Claimed ${formatCurrency(res.rewardPaid, guild)}!`);
      onRefresh();
    } catch (e: any) {
      toast.error(e.message || 'Could not claim quest reward.');
    } finally {
      setClaimingQuestKey(null);
    }
  };

  const handleRerollQuest = async (questId: number) => {
    if (rerollingQuestId !== null || claimingQuestKey !== null) return;
    setRerollingQuestId(questId);
    try {
      const res = await apiFetch<{ quests: WeeklyQuestsPayload }>(`/api/guilds/${guild.id}/quests/${questId}/reroll`, {
        method: 'POST',
      });
      setQuestsData(res.quests);
      toast.success('Quest rerolled!');
    } catch (e: any) {
      toast.error(e.message || 'Could not reroll quest.');
    } finally {
      setRerollingQuestId(null);
    }
  };

  const handleClaimDaily = async () => {
    if (claimingDaily) return;
    setClaimingDaily(true);
    try {
      const res = await apiFetch<DailyClaimResponse>(`/api/guilds/${guild.id}/daily/claim`, {
        method: 'POST',
      });
      setDailyStatus(res.status);
      const freezeNote = res.claim.freezeConsumed ? ' (Streak Freeze protected your streak!)' : '';
      toast.success(
        `Claimed ${formatCurrency(res.claim.reward, guild)}! Streak: Day ${res.claim.newStreak}${freezeNote}`
      );
      onRefresh();
    } catch (e: any) {
      toast.error(e.message || 'Could not claim daily reward.');
    } finally {
      setClaimingDaily(false);
    }
  };

  useEffect(() => {
    setShareUrl(guild.shareUrl || '');
  }, [guild.shareUrl]);

  const handleGenerateShare = async () => {
    setBusy(true);
    try {
      const res = await apiFetch<{ shareUrl: string }>(`/api/guilds/${guild.id}/share-link`, { method: 'POST' });
      setShareUrl(res.shareUrl);
      toast.success('Public read-only share link generated.');
      onRefresh();
    } catch (e: any) {
      toast.error(e.message || 'Failed to generate share link');
    } finally {
      setBusy(false);
    }
  };

  const handleRevokeShare = async () => {
    setBusy(true);
    try {
      await apiFetch(`/api/guilds/${guild.id}/share-link`, { method: 'DELETE' });
      setShareUrl('');
      toast.success('Public share link revoked.');
      onRefresh();
    } catch (e: any) {
      toast.error(e.message || 'Failed to revoke share link');
    } finally {
      setBusy(false);
    }
  };

  const handleCopy = async () => {
    if (!shareUrl) return;
    try {
      await navigator.clipboard.writeText(shareUrl);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast.error('Could not copy to clipboard — copy the link manually.');
    }
  };

  const meTotalBets = me ? me.totalBetsWon + me.totalBetsLost : 0;
  const meWinPct = meTotalBets > 0 && me ? Math.round((me.totalBetsWon / meTotalBets) * 100) : null;
  const missingBetChannel = guild.isAdmin && guild.betChannelConfigured === false;
  const missingWatchlistChannel =
    guild.isAdmin && guild.watchlistExpansion && guild.watchlistChannelConfigured === false;

  const activeExpansions = cardsOn
    ? [
        guild.tarotExpansion && 'Tarot',
        guild.collegiateExpansion && 'Collegiate',
        guild.syndicateExpansion && 'Syndicate',
      ].filter((x): x is string => Boolean(x))
    : [];

  const openBetsCard = (
    <div className="pf-card p-4 sm:p-5 space-y-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h3 className="pf-display text-sm font-bold">Open Bets</h3>
          <span className="text-[11px] font-semibold px-2 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400">
            {counts.activeBets} Open
          </span>
        </div>
        <button
          type="button"
          onClick={() => onNavigate('betting')}
          className="inline-flex items-center gap-1 text-xs font-semibold text-primary-500 hover:text-primary-600 dark:text-primary-400 cursor-pointer"
        >
          View All <ArrowRight className="w-3.5 h-3.5" />
        </button>
      </div>

      {openBets.length === 0 ? (
        <div className="rounded-md border border-dashed border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center space-y-2">
          <Coins className="w-6 h-6 mx-auto text-[var(--pf-muted)] opacity-60" />
          <div className="text-sm font-medium">No open bets right now</div>
          <p className="text-xs text-[var(--pf-muted)]">
            {guild.premiumEnabled || guild.isAdmin
              ? 'Open the Betting tab to post an NFL, NBA, MLB, NHL, EPL, UFC, CFB, CBB, Movie Rating O/U, or custom bet.'
              : 'Check back soon or browse recent settled results in the Betting tab.'}
          </p>
        </div>
      ) : (
        <div className="space-y-2">
          {openBets.map((b) => {
            const totalBettors =
              b.options && b.options.length >= 2
                ? b.options.reduce((sum, opt) => sum + (opt.betCount || 0), 0)
                : b.betsOption1 + b.betsOption2;
            const typeBadge =
              b.type === 'rating-ou'
                ? { label: 'Rating O/U', cls: 'bg-primary-500/15 text-primary-600 dark:text-primary-400' }
                : b.type === 'custom'
                ? { label: 'Custom', cls: 'bg-[var(--pf-divider)]/60 text-[var(--pf-muted)]' }
                : b.type === 'mma'
                ? { label: 'UFC', cls: 'bg-red-500/15 text-red-600 dark:text-red-400' }
                : b.type === 'epl'
                ? { label: 'EPL', cls: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400' }
                : { label: b.type.toUpperCase(), cls: 'bg-blue-500/15 text-blue-600 dark:text-blue-400' };
            return (
              <button
                key={b.id}
                type="button"
                onClick={() => onNavigate('betting')}
                className="w-full text-left rounded-md border border-[var(--pf-border)] hover:border-primary-500/70 bg-[var(--pf-card-alt)] px-3.5 py-2.5 transition cursor-pointer space-y-1.5"
              >
                <div className="flex items-center justify-between gap-2.5">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <span className={`shrink-0 text-[10px] font-bold uppercase px-1.5 py-0.5 rounded ${typeBadge.cls}`}>
                      {typeBadge.label}
                    </span>
                    <span className="font-semibold text-sm truncate">{b.description}</span>
                  </div>
                  <span className="shrink-0 text-[11px] font-mono text-[var(--pf-muted)]">
                    {totalBettors} {totalBettors === 1 ? 'bet' : 'bets'}
                  </span>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--pf-muted)]">
                  <div className="min-w-0 truncate">
                    {b.isMultiOption && b.options && b.options.length > 2 ? (
                      <span>
                        <span className="text-[var(--pf-text)] font-medium">{b.options[0].label}</span>{' '}
                        <span className="font-mono">({formatOdds(b.options[0].odds)})</span>
                        <span className="mx-1.5">•</span>
                        <span className="text-[var(--pf-text)] font-medium">{b.options[1].label}</span>{' '}
                        <span className="font-mono">({formatOdds(b.options[1].odds)})</span>
                        <span className="ml-1.5 text-[var(--pf-muted)]">+{b.options.length - 2} more</span>
                      </span>
                    ) : (
                      <>
                        <span className="text-[var(--pf-text)] font-medium">{b.option1}</span>{' '}
                        <span className="font-mono">({formatOdds(b.odds1)})</span>
                        <span className="mx-1.5">vs</span>
                        <span className="text-[var(--pf-text)] font-medium">{b.option2}</span>{' '}
                        <span className="font-mono">({formatOdds(b.odds2)})</span>
                      </>
                    )}
                  </div>
                  {b.myWagerTotal > 0 && (
                    <span className="shrink-0 text-[11px] font-semibold px-2 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400">
                      You bet {formatCurrency(b.myWagerTotal, guild)}
                    </span>
                  )}
                </div>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );

  const recentActivityCard = (
    <div className="pf-card p-4 sm:p-5 space-y-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Activity className="w-4 h-4 text-primary-500" />
          <h3 className="pf-display text-sm font-bold">Recent Activity</h3>
        </div>
        <button
          type="button"
          onClick={() => onNavigate('activity')}
          className="inline-flex items-center gap-1 text-xs font-semibold text-primary-500 hover:text-primary-600 dark:text-primary-400 cursor-pointer"
        >
          View All <ArrowRight className="w-3.5 h-3.5" />
        </button>
      </div>

      {recentActivity.length === 0 ? (
        <div className="rounded-md border border-dashed border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
          No recent activity recorded yet.
        </div>
      ) : (
        <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md overflow-hidden">
          {recentActivity.map((ev) => (
            <div
              key={ev.ID}
              className="px-3.5 py-2.5 bg-[var(--pf-card-alt)] flex items-start justify-between gap-3 text-xs sm:text-sm"
            >
              <div className="flex items-start gap-2.5 min-w-0">
                <span className="w-2 h-2 rounded-full bg-primary-500 shrink-0 mt-1.5" />
                <div className="min-w-0 break-words leading-snug">
                  <span className="font-semibold">{ev.ActorName || ev.ActorDiscordID}</span>{' '}
                  <span className="text-[var(--pf-muted)]">{formatActivityAction(ev.Action)}</span>{' '}
                  {ev.TargetTitle && <span className="font-medium">{ev.TargetTitle}</span>}
                </div>
              </div>
              <span className="shrink-0 text-[11px] font-mono text-[var(--pf-muted)] pt-0.5">
                {formatShortTime(ev.CreatedAt)}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );

  const topStandingsCard = (
    <div className="pf-card p-4 sm:p-5 space-y-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h3 className="pf-display text-sm font-bold">{t('overview.topStandings')}</h3>
          {counts.members !== undefined && (
            <span className="text-[11px] text-[var(--pf-muted)]">
              {counts.members} {counts.members === 1 ? 'member' : 'members'}
            </span>
          )}
        </div>
        <button
          type="button"
          onClick={() => onNavigate('leaderboard')}
          className="inline-flex items-center gap-1 text-xs font-semibold text-primary-500 hover:text-primary-600 dark:text-primary-400 cursor-pointer"
        >
          {t('overview.fullBoard')} <ArrowRight className="w-3.5 h-3.5" />
        </button>
      </div>

      {topLeaders.length === 0 ? (
        <div className="rounded-md border border-dashed border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
          {t('overview.noRankedMembers')}
        </div>
      ) : (
        <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md overflow-hidden">
          {topLeaders.map((row) => (
            <div
              key={`${row.rank}-${row.username}`}
              className={`px-3 py-2 flex items-center justify-between gap-2 text-xs sm:text-sm ${
                row.isCurrentUser ? 'bg-primary-500/10 font-semibold' : 'bg-[var(--pf-card-alt)]'
              }`}
            >
              <div className="flex items-center gap-2.5 min-w-0">
                <span
                  className={`w-6 text-center font-mono text-xs font-bold shrink-0 ${
                    row.rank === 1
                      ? 'text-amber-500'
                      : row.rank === 2
                      ? 'text-slate-400'
                      : row.rank === 3
                      ? 'text-amber-700 dark:text-amber-600'
                      : 'text-[var(--pf-muted)]'
                  }`}
                >
                  #{row.rank}
                </span>
                <span className="truncate">{row.username}</span>
              </div>
              <div className="flex items-center gap-3 shrink-0 font-mono text-xs">
                <span className="text-[var(--pf-muted)] hidden sm:inline">
                  {row.totalBetsWon}W–{row.totalBetsLost}L
                </span>
                <span className="font-semibold text-primary-600 dark:text-primary-400">
                  {row.points.toLocaleString(undefined, { maximumFractionDigits: 1 })}
                </span>
              </div>
            </div>
          ))}
        </div>
      )}

      {me && me.rank > 5 && (
        <div className="text-xs text-[var(--pf-muted)] flex items-center justify-between pt-2 border-t border-[var(--pf-border)]">
          <span>
            Your rank: <strong className="text-[var(--pf-text)] font-mono">#{me.rank}</strong>
          </span>
          <span className="font-mono font-semibold text-primary-600 dark:text-primary-400">
            {formatCurrency(me.points, guild)}
          </span>
        </div>
      )}
    </div>
  );

  const highlightsCard = (
    <div className="pf-card p-4 sm:p-5 space-y-4">
      <div className="flex items-center justify-between gap-2">
        <h3 className="pf-display text-sm font-bold">Highlights &amp; Modules</h3>
        {guild.premiumEnabled && (
          <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400">
            Premium
          </span>
        )}
      </div>

      {/* Now Watching (when Movie Club is enabled & has active watching titles) */}
      {guild.watchlistExpansion && nowWatching.length > 0 && (
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="pf-micro text-[var(--pf-muted)]">Now Watching</span>
            <button
              type="button"
              onClick={() => onNavigate('watchlist')}
              className="text-xs font-semibold text-primary-500 hover:text-primary-600 dark:text-primary-400 cursor-pointer"
            >
              Open Watchlist →
            </button>
          </div>
          {nowWatching.map((it) => (
            <button
              key={it.id}
              type="button"
              onClick={() => onNavigate('watchlist')}
              className="w-full text-left rounded-md border border-[var(--pf-border)] hover:border-primary-500/70 bg-[var(--pf-card-alt)] p-2.5 flex items-center gap-3 transition cursor-pointer"
            >
              {it.posterUrl ? (
                <img
                  src={resolveImageUrl(it.posterUrl)}
                  alt={it.title}
                  className="w-10 h-14 object-cover rounded shrink-0 bg-tertiary-950"
                />
              ) : (
                <div className="w-10 h-14 rounded bg-tertiary-950 flex items-center justify-center text-[var(--pf-muted)] shrink-0">
                  {it.mediaType === 'tv' ? <Tv className="w-4 h-4" /> : <Film className="w-4 h-4" />}
                </div>
              )}
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="font-semibold text-sm truncate">
                  {it.title}
                  {it.releaseYear > 0 && (
                    <span className="text-[var(--pf-muted)] font-normal ml-1">({it.releaseYear})</span>
                  )}
                </div>
                {it.externalRating > 0 && (
                  <div className="text-xs text-[var(--pf-muted)]">
                    {it.externalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB'} ★{' '}
                    {it.externalRating.toFixed(1)}
                  </div>
                )}
                {it.addedByUsername && (
                  <div className="text-[11px] text-[var(--pf-muted)] truncate">
                    Nominated by {it.addedByUsername}
                  </div>
                )}
              </div>
            </button>
          ))}
        </div>
      )}

      {/* Active Card Effects & Card Pool */}
      {cardsOn && (
        <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <Sparkles className="w-3.5 h-3.5 text-primary-500" />
              <span>Card Pool</span>
            </div>
            <button
              type="button"
              onClick={() => onNavigate('cards')}
              className="text-xs font-mono font-bold text-primary-600 dark:text-primary-400 hover:underline cursor-pointer"
            >
              {formatCurrency(counts.pool ?? 0, guild)} →
            </button>
          </div>
          {activeEffects.length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-1">
              {activeEffects.map((ef) => (
                <span
                  key={ef.name}
                  className="inline-flex items-center gap-1 text-[11px] font-semibold px-2 py-0.5 rounded bg-amber-100 dark:bg-pf-heat/20 text-amber-900 dark:text-amber-300"
                >
                  <Flame className="w-3 h-3" /> {ef.name} active
                </span>
              ))}
            </div>
          )}
          {activeExpansions.length > 0 && (
            <div className="text-[11px] text-[var(--pf-muted)]">
              Decks: {activeExpansions.join(' • ')}
            </div>
          )}
        </div>
      )}

      {/* Server Module Summary Chips */}
      <div className="space-y-2">
        <div className="pf-micro text-[var(--pf-muted)]">{t('overview.activeFeatures')}</div>
        <div className="flex flex-wrap gap-1.5 text-xs">
          <span className="px-2.5 py-1 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-semibold">
            {t('overview.bettingLeaderboards')}
          </span>
          {cardsOn && (
            <span className="px-2.5 py-1 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-semibold">
              {t('nav.cards')}
            </span>
          )}
          {guild.watchlistExpansion && (
            <span className="px-2.5 py-1 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-semibold">
              {(guild.watchlistClubName || '').trim() || 'Watchlist'} ({counts.titles} {counts.titles === 1 ? 'title' : 'titles'})
            </span>
          )}
          {guild.subscribedTeam && (
            <span className="px-2.5 py-1 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400 font-semibold">
              Team: {guild.subscribedTeam}
            </span>
          )}
        </div>
      </div>

      {/* Admin-only Setup Status Hints */}
      {(missingBetChannel || missingWatchlistChannel) && (
        <div className="rounded-md bg-amber-100 dark:bg-pf-heat/15 border border-amber-400/70 dark:border-pf-heat/40 p-3 text-xs text-amber-900 dark:text-amber-300 space-y-1.5">
          <div className="flex items-center gap-1.5 font-semibold">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
            <span>Setup Recommended</span>
          </div>
          <p className="leading-relaxed">
            {missingBetChannel && missingWatchlistChannel
              ? 'No Betting Channel or Watchlist Channel is configured yet.'
              : missingBetChannel
              ? 'No default Betting Channel is set — sports bets posted from the console need one.'
              : 'No default Watchlist Channel is set for scheduled wheel spins & announcements.'}
          </p>
          <button
            type="button"
            onClick={() => onNavigate('settings')}
            className="font-semibold underline cursor-pointer"
          >
            Configure in Settings →
          </button>
        </div>
      )}
    </div>
  );

  return (
    <div className="space-y-4 sm:space-y-5">
      {/* 1. Your Standing Hero Strip */}
      <div className="pf-card p-4 sm:p-5 border-l-4 border-l-primary-500 flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div className="space-y-2 min-w-0">
          <div className="pf-micro text-primary-500 dark:text-primary-400">{t('overview.yourStandingIn', { guild: guild.name })}</div>
          {me ? (
            <div className="flex flex-wrap items-baseline gap-x-5 gap-y-2">
              <div>
                <span className="text-2xl sm:text-3xl font-bold font-mono">
                  {formatCurrency(me.points, guild)}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-1.5 text-xs text-[var(--pf-muted)]">
                <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                  {t('overview.rank')} <strong className="text-[var(--pf-text)] font-mono">#{me.rank}</strong>
                  {me.totalMembers > 0 ? ` / ${me.totalMembers}` : ''}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-mono">
                  <span className="text-green-600 dark:text-green-400 font-semibold">{me.totalBetsWon}W</span>
                  {'–'}
                  <span className="text-red-600 dark:text-red-400 font-semibold">{me.totalBetsLost}L</span>
                  {meWinPct !== null && <span className="ml-1">({meWinPct}%)</span>}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                  <strong className="text-[var(--pf-text)] font-mono">{me.openWagersCount}</strong> {t('overview.openWagers')}
                </span>
                {cardsOn && (
                  <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                    <strong className="text-[var(--pf-text)] font-mono">{me.handCount}</strong> {t('overview.cardsInHand')}
                  </span>
                )}
              </div>
            </div>
          ) : (
            <p className="text-sm text-[var(--pf-muted)]">
              {t('overview.noActivityYet')}
            </p>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => onNavigate('betting')}
            className="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
          >
            <Coins className="w-3.5 h-3.5" /> {t('nav.betting')} <ArrowRight className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => onNavigate('store')}
            className="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
          >
            <ShoppingBag className="w-3.5 h-3.5" /> {t('nav.store')}
          </button>
          <button
            type="button"
            onClick={() => onNavigate('leaderboard')}
            className="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
          >
            <Trophy className="w-3.5 h-3.5" /> {t('leaderboard.tabStandings')}
          </button>
        </div>
      </div>

      {/* 1b. Daily Check-In Strip */}
      {dailyStatus && (
        <div className="pf-card px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start sm:items-center gap-3 min-w-0">
            <div className="w-9 h-9 rounded-lg bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300 flex items-center justify-center shrink-0">
              <Flame className="w-5 h-5" />
            </div>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                <span>{t('daily.title')}</span>
                <span className="px-2 py-0.5 rounded-full text-[11px] font-mono bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                  {t('overview.dailyStreak', { day: dailyStatus.effectiveStreak || dailyStatus.currentStreak })}
                </span>
                {dailyStatus.streakFreezeCount > 0 && (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] bg-blue-100 text-blue-800 dark:bg-blue-500/15 dark:text-blue-300">
                    <Shield className="w-3 h-3" /> {dailyStatus.streakFreezeCount} Freeze{dailyStatus.streakFreezeCount === 1 ? '' : 's'}
                  </span>
                )}
              </div>
              <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                {dailyStatus.canClaim
                  ? t('overview.dailyReady', { day: dailyStatus.nextStreak, amount: formatCurrency(dailyStatus.nextReward, guild) })
                  : t('overview.dailyClaimedReset', { day: dailyStatus.nextStreak, amount: formatCurrency(dailyStatus.nextReward, guild) })}
              </p>
            </div>
          </div>

          <button
            type="button"
            disabled={!dailyStatus.canClaim || claimingDaily}
            onClick={() => void handleClaimDaily()}
            className="shrink-0 inline-flex items-center justify-center gap-1.5 rounded-md bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white text-xs font-semibold px-4 py-2 transition cursor-pointer"
          >
            {claimingDaily && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            {dailyStatus.canClaim ? t('overview.dailyClaimAmount', { amount: formatCurrency(dailyStatus.nextReward, guild) }) : t('daily.claimed')}
          </button>
        </div>
      )}

      {/* 1c. Weekly Quests Card */}
      {questsData?.enabled && questsData.quests.length > 0 && (
        <div className="pf-card p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <div className="w-8 h-8 rounded-lg bg-primary-500/15 text-primary-600 dark:text-primary-400 flex items-center justify-center shrink-0">
                <Target className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">Weekly Quests</span>
                  <span className="px-2 py-0.5 rounded-full text-[11px] font-mono bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                    Week of {questsData.weekStart}
                  </span>
                  {questsData.rerollsRemaining > 0 && (
                    <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] bg-primary-500/10 border border-primary-500/25 text-primary-600 dark:text-primary-400 font-medium">
                      <RefreshCw className="w-3 h-3" /> {questsData.rerollsRemaining} free {questsData.rerollsRemaining === 1 ? 'reroll' : 'rerolls'} left
                    </span>
                  )}
                </div>
                <p className="text-[11px] text-[var(--pf-muted)]">
                  Resets {new Date(questsData.resetsAt).toLocaleString(undefined, { weekday: 'short', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })}
                </p>
              </div>
            </div>
            {questsData.claimableCount > 1 && (
              <button
                type="button"
                disabled={claimingQuestKey !== null}
                onClick={() => void handleClaimQuest('all')}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold px-3 py-1.5 transition cursor-pointer"
              >
                {claimingQuestKey === 'all' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                Claim All ({questsData.claimableCount})
              </button>
            )}
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
            {questsData.quests.map((q) => {
              const pct = Math.min(100, Math.round((Math.min(q.progress, q.target) / Math.max(1, q.target)) * 100));
              return (
                <div
                  key={q.id}
                  className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex flex-col justify-between gap-2"
                >
                  <div className="space-y-1">
                    <div className="flex items-start justify-between gap-2">
                      <span className="text-xs font-semibold leading-snug">{q.title}</span>
                      <span className="shrink-0 text-[11px] font-mono font-bold text-emerald-700 dark:text-emerald-400">
                        +{formatCurrency(q.reward, guild)}
                      </span>
                    </div>
                    <p className="text-[11px] text-[var(--pf-muted)] leading-snug">{q.description}</p>
                  </div>

                  <div className="space-y-1.5">
                    <div className="h-1.5 w-full rounded-full bg-[var(--pf-border)] overflow-hidden">
                      <div
                        className={`h-full transition-all ${q.claimed ? 'bg-emerald-500' : q.completed ? 'bg-amber-500' : 'bg-primary-500'}`}
                        style={{ width: `${pct}%` }}
                      />
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px]">
                      <span className="font-mono text-[var(--pf-muted)]">
                        {q.progress}/{q.target}
                      </span>
                      {q.claimed ? (
                        <span className="inline-flex items-center gap-1 font-semibold text-emerald-700 dark:text-emerald-400">
                          <Check className="w-3 h-3" /> Claimed
                        </span>
                      ) : q.claimable ? (
                        <button
                          type="button"
                          disabled={claimingQuestKey !== null}
                          onClick={() => void handleClaimQuest(q.id)}
                          className="inline-flex items-center gap-1 rounded bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white font-semibold px-2.5 py-0.5 transition cursor-pointer"
                        >
                          {claimingQuestKey === String(q.id) && <Loader2 className="w-3 h-3 animate-spin" />}
                          Claim
                        </button>
                      ) : (
                        <div className="flex items-center gap-2">
                          <span className="text-[var(--pf-muted)]">{pct}%</span>
                          {questsData.rerollsRemaining > 0 && (
                            <button
                              type="button"
                              disabled={rerollingQuestId !== null || claimingQuestKey !== null}
                              onClick={() => void handleRerollQuest(q.id)}
                              title="Use your free weekly reroll to swap this quest"
                              className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] hover:border-primary-500 hover:text-primary-600 dark:hover:text-primary-400 disabled:opacity-50 px-2 py-0.5 text-[11px] font-medium transition cursor-pointer"
                            >
                              <RefreshCw className={`w-2.5 h-2.5 ${rerollingQuestId === q.id ? 'animate-spin' : ''}`} />
                              Reroll
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>

          {questsData.bonusQuest && (
            <div className="rounded-md border border-amber-400/50 dark:border-amber-500/30 bg-amber-50/70 dark:bg-amber-500/10 px-3 py-2 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <Trophy className="w-4 h-4 text-amber-600 dark:text-amber-400 shrink-0" />
                <div className="min-w-0">
                  <div className="text-xs font-semibold flex flex-wrap items-center gap-1.5">
                    <span>{questsData.bonusQuest.title}</span>
                    <span className="font-mono text-amber-700 dark:text-amber-300">
                      +{formatCurrency(questsData.bonusQuest.reward, guild)}
                    </span>
                  </div>
                  <p className="text-[11px] text-[var(--pf-muted)]">
                    {questsData.bonusQuest.description} ({questsData.bonusQuest.progress}/{questsData.bonusQuest.target})
                  </p>
                </div>
              </div>
              {questsData.bonusQuest.claimed ? (
                <span className="inline-flex items-center gap-1 text-xs font-semibold text-emerald-700 dark:text-emerald-400">
                  <Check className="w-3.5 h-3.5" /> Bonus Claimed
                </span>
              ) : questsData.bonusQuest.claimable ? (
                <button
                  type="button"
                  disabled={claimingQuestKey !== null}
                  onClick={() => void handleClaimQuest(questsData.bonusQuest!.id)}
                  className="inline-flex items-center gap-1.5 rounded-md bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white text-xs font-semibold px-3 py-1 transition cursor-pointer"
                >
                  {claimingQuestKey === String(questsData.bonusQuest.id) && <Loader2 className="w-3 h-3 animate-spin" />}
                  Claim Bonus
                </button>
              ) : (
                <span className="text-[11px] font-mono text-[var(--pf-muted)]">
                  {questsData.bonusQuest.progress}/{questsData.bonusQuest.target}
                </span>
              )}
            </div>
          )}
        </div>
      )}

      {/* 2. Mobile single-column priority order: Standings -> Open Bets -> Highlights -> Recent Activity */}
      <div className="flex flex-col gap-4 lg:hidden">
        {topStandingsCard}
        {openBetsCard}
        {highlightsCard}
        {recentActivityCard}
      </div>

      {/* 3. Desktop two independent stacked columns (cards hug their own content with zero stretched empty space) */}
      <div className="hidden lg:block">
        <div className="grid lg:grid-cols-12 gap-4 items-start">
          <div className="lg:col-span-7 flex flex-col gap-4">
            {openBetsCard}
            {recentActivityCard}
          </div>
          <div className="lg:col-span-5 flex flex-col gap-4">
            {topStandingsCard}
            {highlightsCard}
          </div>
        </div>
      </div>

      {/* 4. Admin Utilities (Admin only) */}
      {guild.isAdmin && (
        <div className={`grid grid-cols-1 ${guild.watchlistExpansion ? 'md:grid-cols-3' : 'md:grid-cols-2'} gap-4`}>
          {guild.watchlistExpansion && (
            <div className="pf-card p-5 flex flex-col justify-between gap-4">
              <div>
                <h3 className="font-semibold text-base mb-1">Import / Export Watchlist</h3>
                <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                  Import your existing Watchlist bot JSON export, or download your server&apos;s lists, titles, tags, ratings, and polls as JSON.
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => setShowImport(true)}
                  className="flex-1 inline-flex items-center justify-center gap-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 font-medium text-sm px-3.5 py-2 transition cursor-pointer"
                >
                  <Upload className="w-4 h-4" /> Import JSON
                </button>
                <a
                  href={`/api/guilds/${guild.id}/export`}
                  onClick={(e) => {
                    if (!isDiscordActivity()) return;
                    e.preventDefault();
                    void downloadAuthenticatedFile(
                      `/api/guilds/${guild.id}/export`,
                      `watchlist-export-${guild.id}.json`
                    ).catch(() => {});
                  }}
                  className="flex-1 inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white font-medium text-sm px-3.5 py-2 transition"
                >
                  <Download className="w-4 h-4" /> Export JSON
                </a>
              </div>
            </div>
          )}

          <div className="pf-card p-5 flex flex-col justify-between gap-4">
            <div>
              <h3 className="font-semibold text-base mb-1">Public Read-Only Share Link</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Optional read-only link for sharing your server&apos;s public dashboard (no settings, activity log, or write access).
              </p>
            </div>
            {shareUrl ? (
              <div className="space-y-2">
                <div className="flex items-center gap-1.5">
                  <input readOnly value={shareUrl} className="pf-input text-xs px-2.5 py-1.5 flex-1 min-w-0" />
                  <button
                    onClick={handleCopy}
                    className="p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition cursor-pointer"
                    title="Copy link"
                  >
                    {copied ? <Check className="w-4 h-4 text-green-600 dark:text-green-400" /> : <Copy className="w-4 h-4" />}
                  </button>
                </div>
                <button
                  disabled={busy}
                  onClick={handleRevokeShare}
                  className="text-xs text-red-600 dark:text-red-400 hover:underline cursor-pointer"
                >
                  Revoke Share Link
                </button>
              </div>
            ) : (
              <button
                disabled={busy}
                onClick={handleGenerateShare}
                className="inline-flex items-center justify-center gap-2 rounded-md bg-tertiary-600 hover:bg-tertiary-500 text-white font-medium text-sm px-4 py-2 transition cursor-pointer"
              >
                <Link2 className="w-4 h-4" /> Generate Share Link
              </button>
            )}
          </div>

          <div className="pf-card p-5 flex flex-col justify-between gap-4">
            <div>
              <h3 className="font-semibold text-base mb-1">Server Settings</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Configure channels, betting economy, card expansions, Club &amp; Watchlist schedules, automated wheel spins, and Danger Zone controls.
              </p>
            </div>
            <button
              onClick={() => onNavigate('settings')}
              className="inline-flex items-center justify-center gap-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 font-medium text-sm px-4 py-2 transition cursor-pointer"
            >
              <Settings className="w-4 h-4" /> Open Settings
            </button>
          </div>
        </div>
      )}

      {guild.isAdmin && guild.watchlistExpansion && showImport && (
        <ImportWatchlistModal
          guildId={guild.id}
          onClose={() => setShowImport(false)}
          onImported={(res: ImportResult) => {
            setShowImport(false);
            const extras: string[] = [];
            if (res.skipped > 0) extras.push(`${res.skipped} duplicate(s) skipped`);
            if (res.unresolvedUsers > 0) extras.push(`${res.unresolvedUsers} unresolved user(s)`);
            toast.success(
              `Imported ${res.imported} title(s) into "${res.listName}"${extras.length ? ` (${extras.join(', ')})` : ''}.`
            );
            onRefresh();
          }}
        />
      )}
    </div>
  );
};
