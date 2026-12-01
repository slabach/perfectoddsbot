import React, { useEffect, useMemo, useState } from 'react';
import { CheckCircle2, Clock, Coins, Film, Lock, Plus, RefreshCw, Search, Trophy } from 'lucide-react';
import { apiFetch } from '../../api';
import { BetDTO, SportsGameOption, WatchlistItem } from '../../types';
import { useConfirm } from '../ConfirmDialog';

const CLOSE_DURATION_OPTIONS = [
  { value: '1', label: '1 hour' },
  { value: '3', label: '3 hours' },
  { value: '6', label: '6 hours' },
  { value: '12', label: '12 hours' },
  { value: '24', label: '24 hours (1 day)' },
  { value: '48', label: '48 hours (2 days)' },
  { value: '72', label: '3 days' },
  { value: '120', label: '5 days' },
  { value: '168', label: '7 days (1 week)' },
  { value: '336', label: '14 days (2 weeks)' },
  { value: 'custom', label: 'Custom hours...' },
];

type CreateMode = 'rating-ou' | 'cfb' | 'cbb' | 'custom';

interface Props {
  guildId: string;
  isAdmin: boolean;
  premiumEnabled: boolean;
  watchlistExpansion: boolean;
}

function formatRankedTeam(name: string, rank?: number): string {
  return rank && rank >= 1 && rank <= 25 ? `#${rank} ${name}` : name;
}

function formatShortGameTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString(undefined, {
    weekday: 'short',
    hour: 'numeric',
    minute: '2-digit',
  });
}

export const BettingTab: React.FC<Props> = ({ guildId, isAdmin, premiumEnabled, watchlistExpansion }) => {
  const confirmDialog = useConfirm();
  const [bets, setBets] = useState<BetDTO[]>([]);
  const [watchlistItems, setWatchlistItems] = useState<WatchlistItem[]>([]);
  const [userPoints, setUserPoints] = useState<number>(0);
  const [loading, setLoading] = useState(true);
  const [wagerAmounts, setWagerAmounts] = useState<Record<number, string>>({});
  const [banner, setBanner] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Create mode
  const [createMode, setCreateMode] = useState<CreateMode>(
    isAdmin ? (watchlistExpansion ? 'rating-ou' : premiumEnabled ? 'cfb' : 'custom') : 'cfb'
  );

  // Rating O/U form
  const [selectedItemId, setSelectedItemId] = useState<number>(0);
  const [ratingLine, setRatingLine] = useState('');
  const [closePreset, setClosePreset] = useState('48');
  const [customCloseHours, setCustomCloseHours] = useState('24');
  const [ouOddsOver, setOuOddsOver] = useState('-110');
  const [ouOddsUnder, setOuOddsUnder] = useState('-110');

  // CFB & CBB sports bet forms
  const [cfbGames, setCfbGames] = useState<SportsGameOption[]>([]);
  const [cbbGames, setCbbGames] = useState<SportsGameOption[]>([]);
  const [cfbLoaded, setCfbLoaded] = useState(false);
  const [cbbLoaded, setCbbLoaded] = useState(false);
  const [sportsLoading, setSportsLoading] = useState<'cfb' | 'cbb' | null>(null);
  const [sportsError, setSportsError] = useState<string | null>(null);
  const [sportsSearch, setSportsSearch] = useState('');
  const [cfbPowerOnly, setCfbPowerOnly] = useState(true);
  const [cbbTop25Only, setCbbTop25Only] = useState(false);
  const [selectedSportsGameId, setSelectedSportsGameId] = useState('');
  const [postingSportsBet, setPostingSportsBet] = useState<'ats' | 'moneyline' | null>(null);

  // Custom bet form
  const [desc, setDesc] = useState('');
  const [opt1, setOpt1] = useState('');
  const [opt2, setOpt2] = useState('');
  const [odds1, setOdds1] = useState('-110');
  const [odds2, setOdds2] = useState('-110');

  useEffect(() => {
    if (!isAdmin && (createMode === 'rating-ou' || createMode === 'custom')) {
      setCreateMode('cfb');
    } else if (isAdmin && !watchlistExpansion && createMode === 'rating-ou') {
      setCreateMode(premiumEnabled ? 'cfb' : 'custom');
    }
  }, [isAdmin, watchlistExpansion, premiumEnabled, createMode]);

  useEffect(() => {
    // Reset per-guild sports caches when switching servers
    setCfbGames([]);
    setCbbGames([]);
    setCfbLoaded(false);
    setCbbLoaded(false);
    setSelectedSportsGameId('');
    setSportsSearch('');
    setSportsError(null);
  }, [guildId]);

  const loadSportsGames = async (sport: 'cfb' | 'cbb', forceRefresh = false) => {
    if (!premiumEnabled) return;
    setSportsLoading(sport);
    setSportsError(null);
    try {
      const qs = forceRefresh ? '?refresh=1' : '';
      const res = await apiFetch<{ games: SportsGameOption[] }>(
        `/api/guilds/${guildId}/sports/${sport}/games${qs}`
      );
      const list = res.games || [];
      if (sport === 'cfb') {
        setCfbGames(list);
        setCfbLoaded(true);
      } else {
        setCbbGames(list);
        setCbbLoaded(true);
      }
    } catch (e: any) {
      setSportsError(e.message || `Failed to load ${sport.toUpperCase()} games.`);
    } finally {
      setSportsLoading(null);
    }
  };

  useEffect(() => {
    if (!premiumEnabled) return;
    if (createMode === 'cfb' && !cfbLoaded) {
      loadSportsGames('cfb', false);
    } else if (createMode === 'cbb' && !cbbLoaded) {
      loadSportsGames('cbb', false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [createMode, guildId, premiumEnabled, cfbLoaded, cbbLoaded]);

  const activeSportsGames = createMode === 'cfb' ? cfbGames : cbbGames;

  const filteredSportsGames = useMemo(() => {
    if (createMode !== 'cfb' && createMode !== 'cbb') return [];
    const q = sportsSearch.trim().toLowerCase();
    return activeSportsGames.filter((g) => {
      if (createMode === 'cfb' && cfbPowerOnly && !g.isPowerConf) {
        return false;
      }
      if (createMode === 'cbb' && cbbTop25Only) {
        const isRanked =
          (g.homeRank && g.homeRank >= 1 && g.homeRank <= 25) ||
          (g.awayRank && g.awayRank >= 1 && g.awayRank <= 25);
        if (!isRanked) return false;
      }
      if (!q) return true;
      const hay = [
        g.awayTeam,
        g.homeTeam,
        g.awayConference || '',
        g.homeConference || '',
        g.formattedSpread || '',
        g.broadcast || '',
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [activeSportsGames, createMode, sportsSearch, cfbPowerOnly, cbbTop25Only]);

  useEffect(() => {
    if (createMode !== 'cfb' && createMode !== 'cbb') return;
    if (filteredSportsGames.length === 0) {
      setSelectedSportsGameId('');
      return;
    }
    if (!filteredSportsGames.some((g) => g.gameId === selectedSportsGameId)) {
      setSelectedSportsGameId(filteredSportsGames[0].gameId);
    }
  }, [filteredSportsGames, selectedSportsGameId, createMode]);

  const selectedSportsGame = useMemo(
    () => filteredSportsGames.find((g) => g.gameId === selectedSportsGameId) || null,
    [filteredSportsGames, selectedSportsGameId]
  );

  const handleCreateSportsBet = async (sport: 'cfb' | 'cbb', betType: 'ats' | 'moneyline') => {
    if (!selectedSportsGame) return;
    setPostingSportsBet(betType);
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ bet: { ID: number; Description: string } }>(
        `/api/guilds/${guildId}/bets/${sport}`,
        {
          method: 'POST',
          body: JSON.stringify({
            gameId: selectedSportsGame.gameId,
            betType,
          }),
        }
      );
      const label = betType === 'moneyline' ? 'Moneyline' : 'ATS';
      setBanner(
        `Posted ${sport.toUpperCase()} ${label} bet (#${res.bet.ID}) for ${selectedSportsGame.awayTeam} @ ${selectedSportsGame.homeTeam} to Discord!`
      );
      await Promise.all([load(), loadSportsGames(sport, false)]);
    } catch (err: any) {
      setError(err.message);
    } finally {
      setPostingSportsBet(null);
    }
  };

  const load = async () => {
    setLoading(true);
    try {
      const [betRes, itemsRes] = await Promise.all([
        apiFetch<{ bets: BetDTO[]; userPoints: number }>(`/api/guilds/${guildId}/bets`),
        isAdmin && watchlistExpansion
          ? apiFetch<{ items: WatchlistItem[] }>(`/api/guilds/${guildId}/items?status=all`)
          : Promise.resolve({ items: [] as WatchlistItem[] }),
      ]);
      setBets(betRes.bets || []);
      setUserPoints(betRes.userPoints || 0);

      const allItems = itemsRes.items || [];
      setWatchlistItems(allItems);
      if (isAdmin && allItems.length > 0 && selectedItemId === 0) {
        const defaultPick = allItems.find((it) => it.Status === 'watching') || allItems[0];
        setSelectedItemId(defaultPick.ID);
        setRatingLine(defaultPick.ExternalRating > 0 ? defaultPick.ExternalRating.toFixed(1) : '');
      }
    } catch (e: any) {
      setError(e.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId, isAdmin]);

  const selectedItem = useMemo(
    () => watchlistItems.find((it) => it.ID === selectedItemId) || null,
    [watchlistItems, selectedItemId]
  );

  const handleSelectItem = (nextId: number) => {
    setSelectedItemId(nextId);
    const found = watchlistItems.find((it) => it.ID === nextId);
    setRatingLine(found && found.ExternalRating > 0 ? found.ExternalRating.toFixed(1) : '');
  };

  const handleCreateCustom = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBanner(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/bets`, {
        method: 'POST',
        body: JSON.stringify({
          description: desc,
          option1: opt1,
          option2: opt2,
          odds1: parseInt(odds1, 10) || -110,
          odds2: parseInt(odds2, 10) || -110,
        }),
      });
      setDesc('');
      setOpt1('');
      setOpt2('');
      setBanner('Bet created and posted to Discord!');
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleCreateRatingOU = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedItem) {
      setError('Select a watchlist movie first.');
      return;
    }
    const closeInHours =
      closePreset === 'custom' ? parseFloat(customCloseHours) : parseFloat(closePreset);
    if (!Number.isFinite(closeInHours) || closeInHours < 0.5 || closeInHours > 720) {
      setError('Choose how long until betting auto-closes (between 0.5 and 720 hours).');
      return;
    }
    setError(null);
    setBanner(null);
    try {
      const parsedLine = parseFloat(ratingLine);
      const res = await apiFetch<{ line: number; closesAt?: string }>(`/api/guilds/${guildId}/bets/rating-ou`, {
        method: 'POST',
        body: JSON.stringify({
          itemId: selectedItem.ID,
          line: Number.isFinite(parsedLine) && parsedLine > 0 ? parsedLine : undefined,
          oddsOver: parseInt(ouOddsOver, 10) || -110,
          oddsUnder: parseInt(ouOddsUnder, 10) || -110,
          closeInHours,
        }),
      });
      setBanner(
        `Opened Rating Over/Under ${res.line.toFixed(1)} bet for "${selectedItem.Title}" and posted to Discord!`
      );
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleWager = async (betId: number, option: 1 | 2) => {
    const amt = parseInt(wagerAmounts[betId] || '0', 10);
    if (!amt || amt < 1) {
      setError('Enter a whole point wager amount first.');
      return;
    }
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ userPoints: number }>(`/api/guilds/${guildId}/bets/${betId}/wager`, {
        method: 'POST',
        body: JSON.stringify({ option, amount: amt }),
      });
      setUserPoints(res.userPoints);
      setWagerAmounts((prev) => ({ ...prev, [betId]: '' }));
      setBanner(`Placed ${amt} pt wager! Remaining balance: ${res.userPoints} pts.`);
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleResolve = async (bet: BetDTO, winningOption: 1 | 2) => {
    const label = winningOption === 1 ? bet.option1 : bet.option2;
    const ok = await confirmDialog({
      eyebrow: 'Resolve Bet',
      title: `Pay Out "${label}"?`,
      message: `Resolve "${bet.description}" with winner "${label}"? Winning bettors will be paid out immediately and the result will post to Discord.`,
      confirmLabel: 'Resolve & Pay Out',
      tone: 'primary',
    });
    if (!ok) return;
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ totalPayout: number }>(`/api/guilds/${guildId}/bets/${bet.id}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ winningOption }),
      });
      setBanner(`Resolved "${bet.description}" — Winner: ${label} (Total payout: ${res.totalPayout} pts).`);
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleAutoResolveRating = async (bet: BetDTO) => {
    const ok = await confirmDialog({
      eyebrow: 'Movie Rating O/U',
      title: 'Resolve From Server Ratings?',
      message: `Auto-resolve "${bet.description}" using this server's submitted /watchlist rate average? An exact tie pushes and refunds all wagers.`,
      confirmLabel: 'Resolve Bet',
      tone: 'primary',
    });
    if (!ok) return;
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{
        pushed: boolean;
        winner?: string;
        averageRating: number;
        ratingCount: number;
        totalPayout: number;
      }>(`/api/guilds/${guildId}/bets/${bet.id}/auto-resolve`, { method: 'POST' });
      if (res.pushed) {
        setBanner(
          `Bet pushed! Server average was ${res.averageRating.toFixed(1)}/10 (${res.ratingCount} ratings) — all wagers refunded.`
        );
      } else {
        setBanner(
          `Auto-resolved! Server avg ${res.averageRating.toFixed(1)}/10 (${res.ratingCount} ratings) → Winner: ${res.winner} (Payout: ${res.totalPayout} pts).`
        );
      }
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const formatOdds = (o: number) => (o > 0 ? `+${o}` : `${o}`);
  const ratingSourceLabel =
    selectedItem?.ExternalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB';
  const openBetsCount = bets.filter((b) => b.active && !b.paid).length;

  return (
    <div className="space-y-5">
      {/* Balance & status strip */}
      <div className="pf-card px-3.5 sm:px-4 py-2.5 sm:py-3 border-l-4 border-l-primary-500 flex items-center justify-between gap-2.5">
        <div className="flex items-center gap-2.5 sm:gap-3 min-w-0">
          <div className="w-8 h-8 sm:w-9 sm:h-9 rounded-lg bg-primary-500/15 text-primary-500 flex items-center justify-center shrink-0">
            <Coins className="w-4 h-4" />
          </div>
          <div className="min-w-0">
            <div className="pf-micro text-[var(--pf-muted)]">Your Balance</div>
            <div className="text-base sm:text-lg font-bold font-mono leading-tight truncate">
              {userPoints.toLocaleString(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 })} pts
            </div>
          </div>
        </div>
        <div className="flex items-center gap-2 text-xs shrink-0">
          <span className="whitespace-nowrap px-2.5 py-1 rounded bg-green-100 dark:bg-pf-win/15 text-green-800 dark:text-green-400 font-semibold">
            {openBetsCount} Open
          </span>
          <span className="hidden sm:inline-flex whitespace-nowrap px-2.5 py-1 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] font-medium">
            {bets.length} Recent
          </span>
        </div>
      </div>

      {banner && <div className="rounded-md bg-green-100 dark:bg-pf-win/15 border border-green-500/40 dark:border-pf-win/40 px-4 py-2.5 text-sm text-green-900 dark:text-green-400">{banner}</div>}
      {error && <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-4 py-2.5 text-sm text-red-800 dark:text-red-400">{error}</div>}

      {(isAdmin || premiumEnabled) && (
        <div className="pf-card p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="pf-micro text-primary-400">
                {createMode === 'cfb' || createMode === 'cbb'
                  ? 'College Sports • Auto-Close & Auto-Resolve'
                  : 'Admin Controls'}
              </div>
              <h3 className="pf-display text-base font-bold mt-0.5">
                {createMode === 'rating-ou'
                  ? 'Movie Rating Over/Under Bet'
                  : createMode === 'cfb'
                  ? 'College Football (CFB) Bet'
                  : createMode === 'cbb'
                  ? 'College Basketball (CBB) Bet'
                  : 'Create Custom Bet'}
              </h3>
            </div>
            <div className="w-full sm:w-auto grid grid-cols-2 sm:inline-flex rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs gap-0.5">
              {isAdmin && watchlistExpansion && (
                <button
                  type="button"
                  onClick={() => setCreateMode('rating-ou')}
                  className={`justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md font-semibold transition cursor-pointer ${
                    createMode === 'rating-ou' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  <Film className="w-3.5 h-3.5 shrink-0" /> Movie Rating O/U
                </button>
              )}
              <button
                type="button"
                onClick={() => {
                  setSportsSearch('');
                  setCreateMode('cfb');
                }}
                className={`justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md font-semibold transition cursor-pointer ${
                  createMode === 'cfb' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {!premiumEnabled ? <Lock className="w-3 h-3 shrink-0" /> : <Trophy className="w-3.5 h-3.5 shrink-0" />} CFB
              </button>
              <button
                type="button"
                onClick={() => {
                  setSportsSearch('');
                  setCreateMode('cbb');
                }}
                className={`justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md font-semibold transition cursor-pointer ${
                  createMode === 'cbb' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {!premiumEnabled ? <Lock className="w-3 h-3 shrink-0" /> : <Trophy className="w-3.5 h-3.5 shrink-0" />} CBB
              </button>
              {isAdmin && (
                <button
                  type="button"
                  onClick={() => setCreateMode('custom')}
                  className={`justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md font-semibold transition cursor-pointer ${
                    createMode === 'custom' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  <Plus className="w-3.5 h-3.5 shrink-0" /> Custom Bet
                </button>
              )}
            </div>
          </div>

          {createMode === 'cfb' || createMode === 'cbb' ? (
            !premiumEnabled ? (
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 flex items-start gap-3 text-xs text-[var(--pf-muted)]">
                <Lock className="w-4 h-4 shrink-0 mt-0.5 text-primary-400" />
                <div>
                  <div className="font-semibold text-[var(--pf-text)]">Premium Subscription Required</div>
                  <p className="mt-0.5">
                    Live {createMode.toUpperCase()} spreads, moneylines, and automatic game-time closing &amp; settlement require a Premium server subscription.
                  </p>
                </div>
              </div>
            ) : (
              <div className="space-y-3.5">
                <p className="text-xs text-[var(--pf-muted)]">
                  Pick an upcoming {createMode === 'cfb' ? 'College Football' : "Men's College Basketball"} game and post an ATS (Spread) or Moneyline bet straight to your server&apos;s Betting Channel. Bets auto-close at {createMode === 'cfb' ? 'kickoff' : 'tipoff'} and auto-resolve when final.
                </p>

                <div className="flex flex-wrap items-center gap-2.5">
                  <div className="relative w-full sm:flex-1 sm:min-w-[200px]">
                    <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                    <input
                      value={sportsSearch}
                      onChange={(e) => setSportsSearch(e.target.value)}
                      placeholder={
                        createMode === 'cfb'
                          ? 'Filter by team or conference...'
                          : 'Filter by team or broadcast...'
                      }
                      className="pf-input w-full pl-8 pr-3 py-2 text-sm"
                    />
                  </div>

                  {createMode === 'cfb' ? (
                    <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs">
                      <button
                        type="button"
                        onClick={() => setCfbPowerOnly(true)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          cfbPowerOnly ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        Power Conf
                      </button>
                      <button
                        type="button"
                        onClick={() => setCfbPowerOnly(false)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          !cfbPowerOnly ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        All FBS
                      </button>
                    </div>
                  ) : (
                    <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs">
                      <button
                        type="button"
                        onClick={() => setCbbTop25Only(false)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          !cbbTop25Only ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        All Games
                      </button>
                      <button
                        type="button"
                        onClick={() => setCbbTop25Only(true)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          cbbTop25Only ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        Top 25 Only
                      </button>
                    </div>
                  )}

                  {isAdmin && (
                    <button
                      type="button"
                      disabled={sportsLoading === createMode}
                      onClick={() => loadSportsGames(createMode, true)}
                      className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 px-3 py-2 text-xs font-semibold cursor-pointer disabled:opacity-50"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${sportsLoading === createMode ? 'animate-spin' : ''}`} />
                      Refresh Lines
                    </button>
                  )}
                </div>

                {sportsError && (
                  <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3.5 py-2 text-xs text-red-800 dark:text-red-400">
                    {sportsError}
                  </div>
                )}

                {sportsLoading === createMode && activeSportsGames.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    Loading upcoming {createMode.toUpperCase()} games &amp; odds...
                  </div>
                ) : activeSportsGames.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    No upcoming {createMode.toUpperCase()} games with posted betting lines are available right now.
                  </div>
                ) : (
                  <>
                    <div>
                      <div className="flex items-center justify-between text-xs mb-1">
                        <label className="font-medium">
                          Select {createMode.toUpperCase()} Game
                        </label>
                        <span className="text-[var(--pf-muted)]">
                          Showing {filteredSportsGames.length} of {activeSportsGames.length} game(s)
                        </span>
                      </div>
                      <select
                        value={selectedSportsGameId}
                        onChange={(e) => setSelectedSportsGameId(e.target.value)}
                        disabled={filteredSportsGames.length === 0}
                        className="pf-input w-full px-3 py-2 text-sm"
                      >
                        {filteredSportsGames.length === 0 ? (
                          <option value="">No games match your filter</option>
                        ) : (
                          filteredSportsGames.map((g) => {
                            const away = formatRankedTeam(g.awayTeam, g.awayRank);
                            const home = formatRankedTeam(g.homeTeam, g.homeRank);
                            const timeLabel = formatShortGameTime(g.startTime);
                            const liveTags = [
                              g.existingAtsBetId ? 'ATS Live' : '',
                              g.existingMlBetId ? 'ML Live' : '',
                            ]
                              .filter(Boolean)
                              .join(', ');
                            return (
                              <option key={g.gameId} value={g.gameId}>
                                {away} @ {home}
                                {g.formattedSpread ? ` — ${g.formattedSpread}` : ''}
                                {timeLabel ? ` • ${timeLabel}` : ''}
                                {liveTags ? ` [${liveTags}]` : ''}
                              </option>
                            );
                          })
                        )}
                      </select>
                    </div>

                    {selectedSportsGame && (
                      <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-3">
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                          <div className="font-semibold text-sm text-[var(--pf-text)]">
                            {formatRankedTeam(selectedSportsGame.awayTeam, selectedSportsGame.awayRank)} @{' '}
                            {formatRankedTeam(selectedSportsGame.homeTeam, selectedSportsGame.homeRank)}
                          </div>
                          <div className="flex flex-wrap items-center gap-2 text-[var(--pf-muted)]">
                            <span>{new Date(selectedSportsGame.startTime).toLocaleString()}</span>
                            {selectedSportsGame.broadcast && <span>• {selectedSportsGame.broadcast}</span>}
                            {selectedSportsGame.provider && <span>• {selectedSportsGame.provider}</span>}
                          </div>
                        </div>

                        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                          {/* ATS Card */}
                          <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 flex flex-col justify-between gap-3">
                            <div className="space-y-1.5">
                              <div className="flex items-center justify-between">
                                <span className="text-xs font-bold uppercase tracking-wider text-primary-400">
                                  ATS (Spread)
                                </span>
                                {selectedSportsGame.existingAtsBetId && (
                                  <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400">
                                    Live #{selectedSportsGame.existingAtsBetId}
                                  </span>
                                )}
                              </div>
                              {selectedSportsGame.spread != null &&
                              selectedSportsGame.homeSpreadOption &&
                              selectedSportsGame.awaySpreadOption ? (
                                <div className="text-xs space-y-1">
                                  <div className="flex items-center justify-between">
                                    <span className="font-medium">1. {selectedSportsGame.homeSpreadOption}</span>
                                    <span className="font-mono text-[var(--pf-muted)]">
                                      {formatOdds(selectedSportsGame.homeSpreadOdds)}
                                    </span>
                                  </div>
                                  <div className="flex items-center justify-between">
                                    <span className="font-medium">2. {selectedSportsGame.awaySpreadOption}</span>
                                    <span className="font-mono text-[var(--pf-muted)]">
                                      {formatOdds(selectedSportsGame.awaySpreadOdds)}
                                    </span>
                                  </div>
                                </div>
                              ) : (
                                <div className="text-xs text-[var(--pf-muted)] py-1">
                                  No point spread available for this game.
                                </div>
                              )}
                            </div>
                            <button
                              type="button"
                              disabled={
                                selectedSportsGame.spread == null ||
                                Boolean(selectedSportsGame.existingAtsBetId) ||
                                postingSportsBet !== null
                              }
                              onClick={() => handleCreateSportsBet(createMode, 'ats')}
                              className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold py-2 px-3 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                            >
                              <Plus className="w-3.5 h-3.5" />
                              {selectedSportsGame.existingAtsBetId
                                ? `ATS Bet Already Live (#${selectedSportsGame.existingAtsBetId})`
                                : selectedSportsGame.spread == null
                                ? 'Spread Unavailable'
                                : postingSportsBet === 'ats'
                                ? 'Posting ATS Bet...'
                                : 'Post ATS Bet to Discord'}
                            </button>
                          </div>

                          {/* Moneyline Card */}
                          <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 flex flex-col justify-between gap-3">
                            <div className="space-y-1.5">
                              <div className="flex items-center justify-between">
                                <span className="text-xs font-bold uppercase tracking-wider text-green-400">
                                  Moneyline
                                </span>
                                {selectedSportsGame.existingMlBetId && (
                                  <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400">
                                    Live #{selectedSportsGame.existingMlBetId}
                                  </span>
                                )}
                              </div>
                              {selectedSportsGame.homeMoneyline != null &&
                              selectedSportsGame.awayMoneyline != null ? (
                                <div className="text-xs space-y-1">
                                  <div className="flex items-center justify-between">
                                    <span className="font-medium">1. {selectedSportsGame.homeTeam}</span>
                                    <span className="font-mono text-[var(--pf-muted)]">
                                      {formatOdds(selectedSportsGame.homeMoneyline)}
                                    </span>
                                  </div>
                                  <div className="flex items-center justify-between">
                                    <span className="font-medium">2. {selectedSportsGame.awayTeam}</span>
                                    <span className="font-mono text-[var(--pf-muted)]">
                                      {formatOdds(selectedSportsGame.awayMoneyline)}
                                    </span>
                                  </div>
                                </div>
                              ) : (
                                <div className="text-xs text-[var(--pf-muted)] py-1">
                                  No moneyline odds available for this game.
                                </div>
                              )}
                            </div>
                            <button
                              type="button"
                              disabled={
                                selectedSportsGame.homeMoneyline == null ||
                                selectedSportsGame.awayMoneyline == null ||
                                Boolean(selectedSportsGame.existingMlBetId) ||
                                postingSportsBet !== null
                              }
                              onClick={() => handleCreateSportsBet(createMode, 'moneyline')}
                              className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-pf-win hover:bg-green-700 text-white text-xs font-semibold py-2 px-3 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                            >
                              <Plus className="w-3.5 h-3.5" />
                              {selectedSportsGame.existingMlBetId
                                ? `Moneyline Already Live (#${selectedSportsGame.existingMlBetId})`
                                : selectedSportsGame.homeMoneyline == null
                                ? 'Moneyline Unavailable'
                                : postingSportsBet === 'moneyline'
                                ? 'Posting Moneyline...'
                                : 'Post Moneyline Bet to Discord'}
                            </button>
                          </div>
                        </div>
                      </div>
                    )}
                  </>
                )}
              </div>
            )
          ) : createMode === 'rating-ou' ? (
            watchlistItems.length === 0 ? (
              <div className="text-xs text-[var(--pf-muted)]">
                Add titles to your watchlist first to open a Movie Rating Over/Under bet.
              </div>
            ) : (
              <form onSubmit={handleCreateRatingOU} className="space-y-3.5">
                <p className="text-xs text-[var(--pf-muted)]">
                  Auto-sets the Over/Under line to the title&apos;s IMDb score. Betting locks automatically after your chosen window and resolves from current server ratings (or auto-resolves on the next wheel spin).
                </p>

                <div className="grid grid-cols-1 md:grid-cols-12 gap-3">
                  <div className="md:col-span-5">
                    <label className="text-xs font-medium block mb-1">Watchlist Title</label>
                    <select
                      value={selectedItemId}
                      onChange={(e) => handleSelectItem(Number(e.target.value))}
                      className="pf-input w-full px-3 py-2 text-sm"
                    >
                      {watchlistItems.map((it) => {
                        const src = it.ExternalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB';
                        const badge =
                          it.Status === 'watching'
                            ? '🍿 Now Watching • '
                            : it.Status === 'watched'
                            ? '✅ Watched • '
                            : '';
                        return (
                          <option key={it.ID} value={it.ID}>
                            {badge}
                            {it.Title}
                            {it.ReleaseYear > 0 ? ` (${it.ReleaseYear})` : ''}
                            {it.ExternalRating > 0 ? ` — ${src} ${it.ExternalRating.toFixed(1)}` : ''}
                          </option>
                        );
                      })}
                    </select>
                  </div>

                  <div className="md:col-span-2">
                    <label className="text-xs font-medium block mb-1">
                      O/U Line ({ratingSourceLabel})
                    </label>
                    <input
                      type="number"
                      step="0.1"
                      min="1"
                      max="10"
                      required
                      value={ratingLine}
                      onChange={(e) => setRatingLine(e.target.value)}
                      placeholder="e.g. 7.8"
                      className="pf-input w-full px-3 py-2 text-sm font-mono"
                    />
                  </div>

                  <div className="md:col-span-3">
                    <label className="text-xs font-medium block mb-1">
                      Betting Closes In <span className="text-primary-400">*</span>
                    </label>
                    <div className="flex gap-2">
                      <select
                        required
                        value={closePreset}
                        onChange={(e) => setClosePreset(e.target.value)}
                        className="pf-input w-full px-2.5 py-2 text-sm"
                      >
                        {CLOSE_DURATION_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                      {closePreset === 'custom' && (
                        <input
                          type="number"
                          step="0.5"
                          min="0.5"
                          max="720"
                          required
                          value={customCloseHours}
                          onChange={(e) => setCustomCloseHours(e.target.value)}
                          placeholder="Hrs"
                          className="pf-input w-24 shrink-0 px-2.5 py-2 text-sm font-mono"
                        />
                      )}
                    </div>
                  </div>

                  <div className="md:col-span-2 grid grid-cols-2 gap-2">
                    <div>
                      <label className="text-xs font-medium block mb-1">Over</label>
                      <input
                        value={ouOddsOver}
                        onChange={(e) => setOuOddsOver(e.target.value)}
                        className="pf-input w-full px-2 py-2 text-sm font-mono"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Under</label>
                      <input
                        value={ouOddsUnder}
                        onChange={(e) => setOuOddsUnder(e.target.value)}
                        className="pf-input w-full px-2 py-2 text-sm font-mono"
                      />
                    </div>
                  </div>
                </div>

                {selectedItem && (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-2.5 text-xs text-[var(--pf-muted)] flex flex-wrap items-center justify-between gap-3">
                    <span>
                      {Number.isFinite(parseFloat(ratingLine)) ? (
                        <>
                          Preview:{' '}
                          <strong className="text-[var(--pf-text)]">
                            Server Avg Rating for {selectedItem.Title} — Over or Under{' '}
                            {parseFloat(ratingLine).toFixed(1)}?
                            {selectedItem.ExternalRating > 0
                              ? ` (${ratingSourceLabel}: ${selectedItem.ExternalRating.toFixed(1)})`
                              : ''}
                          </strong>
                        </>
                      ) : (
                        <span>Enter an Over/Under line (1.0–10.0) to post this bet.</span>
                      )}
                    </span>
                    <button
                      type="submit"
                      disabled={!Number.isFinite(parseFloat(ratingLine))}
                      className="w-full sm:w-auto justify-center shrink-0 inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                    >
                      <Plus className="w-4 h-4" /> Post Rating O/U Bet
                    </button>
                  </div>
                )}
              </form>
            )
          ) : (
            <form onSubmit={handleCreateCustom} className="space-y-3">
              <input
                required
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
                placeholder="Bet description (e.g., Who wins trivia night?)"
                className="pf-input w-full px-3 py-2 text-sm"
              />
              <div className="grid grid-cols-1 md:grid-cols-4 gap-2.5">
                <input required value={opt1} onChange={(e) => setOpt1(e.target.value)} placeholder="Option 1" className="pf-input px-3 py-2 text-sm" />
                <input value={odds1} onChange={(e) => setOdds1(e.target.value)} placeholder="Odds 1 (-110)" className="pf-input px-3 py-2 text-sm" />
                <input required value={opt2} onChange={(e) => setOpt2(e.target.value)} placeholder="Option 2" className="pf-input px-3 py-2 text-sm" />
                <input value={odds2} onChange={(e) => setOdds2(e.target.value)} placeholder="Odds 2 (-110)" className="pf-input px-3 py-2 text-sm" />
              </div>
              <div className="flex justify-end">
                <button
                  type="submit"
                  className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer"
                >
                  <Plus className="w-4 h-4" /> Create &amp; Post to Discord
                </button>
              </div>
            </form>
          )}
        </div>
      )}

      {loading ? (
        <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading bets...</div>
      ) : bets.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">No bets found for this server.</div>
      ) : (
        <div className="space-y-2.5">
          <div className="pf-micro text-[var(--pf-muted)] px-0.5">Active &amp; Recent Bets ({bets.length})</div>
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {bets.map((bet) => {
            const isRatingOU = Boolean(bet.watchlistItemId && bet.ratingOverUnder);
            const isCFB = Boolean(bet.cfbdId);
            const isCBB = Boolean(bet.espnId);
            const isSports = isCFB || isCBB;
            const showAdminResolve = isAdmin && !isSports;
            return (
              <div key={bet.id} className="pf-card p-4 space-y-3 flex flex-col justify-between">
                <div className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span
                        className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                          bet.active && !bet.paid
                            ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                            : 'bg-tertiary-700 text-tertiary-200'
                        }`}
                      >
                        {bet.active && !bet.paid ? 'Open' : bet.paid ? 'Resolved' : 'Locked'}
                      </span>
                      {isRatingOU && (
                        <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-primary-500/20 text-primary-400">
                          Rating O/U
                        </span>
                      )}
                      {isCFB && (
                        <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-blue-500/20 text-blue-400">
                          CFB
                        </span>
                      )}
                      {isCBB && (
                        <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-indigo-500/20 text-indigo-400">
                          CBB
                        </span>
                      )}
                    </div>
                    <span className="text-xs text-[var(--pf-muted)] font-mono">#{bet.id}</span>
                  </div>
                  <h4 className="font-semibold text-base whitespace-pre-line">{bet.description}</h4>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
                    <div className="rounded border border-[var(--pf-border)] p-2.5 bg-[var(--pf-card-alt)]">
                      <div className="font-semibold">1. {bet.option1}</div>
                      <div className="text-[var(--pf-muted)] mt-0.5">
                        Odds: <span className="font-mono">{formatOdds(bet.odds1)}</span> • {bet.betsOption1} bet(s)
                      </div>
                    </div>
                    <div className="rounded border border-[var(--pf-border)] p-2.5 bg-[var(--pf-card-alt)]">
                      <div className="font-semibold">2. {bet.option2}</div>
                      <div className="text-[var(--pf-muted)] mt-0.5">
                        Odds: <span className="font-mono">{formatOdds(bet.odds2)}</span> • {bet.betsOption2} bet(s)
                      </div>
                    </div>
                  </div>

                  {bet.closesAt && !bet.paid && (
                    <div className="flex items-center gap-1.5 text-xs text-[var(--pf-muted)]">
                      <Clock className="w-3.5 h-3.5 shrink-0" />
                      {isSports ? (
                        bet.active ? (
                          <span>
                            Closes at {isCFB ? 'kickoff' : 'tipoff'}: {new Date(bet.closesAt).toLocaleString()} • Auto-resolves when final
                          </span>
                        ) : (
                          <span>Game in progress — auto-resolves when final</span>
                        )
                      ) : bet.active ? (
                        <span>Betting closes: {new Date(bet.closesAt).toLocaleString()}</span>
                      ) : (
                        <span>Betting closed — awaiting resolution (auto-resolves on next wheel spin)</span>
                      )}
                    </div>
                  )}

                  {bet.myEntries.length > 0 && (
                    <div className="text-xs text-primary-400">
                      Your wagers:{' '}
                      {bet.myEntries.map((e) => `${e.amount} pts on ${e.option === 1 ? bet.option1 : bet.option2}`).join(', ')}
                    </div>
                  )}
                </div>

                {!bet.paid && (bet.active || showAdminResolve) && (
                  <div className="space-y-2 pt-2 border-t border-[var(--pf-border)]">
                    {bet.active && (
                      <div className="flex flex-col sm:flex-row sm:items-center gap-2">
                        <input
                          type="number"
                          min={1}
                          value={wagerAmounts[bet.id] || ''}
                          onChange={(e) => setWagerAmounts((prev) => ({ ...prev, [bet.id]: e.target.value }))}
                          placeholder="Points"
                          className="pf-input px-2.5 py-2 sm:py-1.5 text-xs w-full sm:w-28"
                        />
                        <div className="grid grid-cols-2 gap-2 flex-1">
                          <button
                            onClick={() => handleWager(bet.id, 1)}
                            className="rounded bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold py-2 sm:py-1.5 px-2.5 cursor-pointer truncate"
                          >
                            Bet {bet.option1}
                          </button>
                          <button
                            onClick={() => handleWager(bet.id, 2)}
                            className="rounded bg-pf-win hover:bg-green-700 text-white text-xs font-semibold py-2 sm:py-1.5 px-2.5 cursor-pointer truncate"
                          >
                            Bet {bet.option2}
                          </button>
                        </div>
                      </div>
                    )}

                    {showAdminResolve && (
                      <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
                        {isRatingOU ? (
                          <button
                            onClick={() => handleAutoResolveRating(bet)}
                            className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 px-3 py-1.5 text-xs font-semibold text-primary-500 dark:text-primary-400 cursor-pointer"
                          >
                            <CheckCircle2 className="w-3.5 h-3.5" /> Resolve Bet
                          </button>
                        ) : (
                          <>
                            <button
                              onClick={() => handleResolve(bet, 1)}
                              className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded border border-[var(--pf-border)] hover:border-green-500/50 text-xs text-[var(--pf-muted)] hover:text-green-400 cursor-pointer"
                            >
                              <CheckCircle2 className="w-3.5 h-3.5 shrink-0" /> Win: {bet.option1}
                            </button>
                            <button
                              onClick={() => handleResolve(bet, 2)}
                              className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded border border-[var(--pf-border)] hover:border-green-500/50 text-xs text-[var(--pf-muted)] hover:text-green-400 cursor-pointer"
                            >
                              <CheckCircle2 className="w-3.5 h-3.5 shrink-0" /> Win: {bet.option2}
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
          </div>
        </div>
      )}
    </div>
  );
};
