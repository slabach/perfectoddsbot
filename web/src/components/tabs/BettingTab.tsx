import React, { useEffect, useMemo, useState } from 'react';
import {
  Check,
  CheckCircle2,
  Clock,
  Coins,
  ExternalLink,
  Film,
  Layers,
  Lock,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Ticket,
  Trash2,
  Trophy,
} from 'lucide-react';
import { apiFetch } from '../../api';
import { handleExternalLinkClick } from '../../discordActivity';
import { useTranslation } from '../../i18n';
import {
  BetCategory,
  BetDTO,
  BetOptionDTO,
  MyBetsResponse,
  ParlayTicketDTO,
  PremiumStatus,
  SlipLeg,
  SportKey,
  SportsGameOption,
  StraightTicketDTO,
  WatchlistItem,
} from '../../types';
import { MAX_PARLAY_LEGS, calculateSinglePayout, formatAmericanOdds } from '../../utils/parlayMath';
import { CurrencyConfig, formatCurrency } from '../../utils/currency';
import { BetSlip, SlipReceipt } from '../BetSlip';
import { MyBetsPanel, TicketStatusFilter, TicketTypeFilter } from '../MyBetsPanel';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';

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

const CUSTOM_AUTO_LOCK_OPTIONS = [
  { value: 'none', label: 'No auto-lock (manual)' },
  { value: '0.5', label: '30 minutes' },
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
  { value: '720', label: '30 days' },
  { value: 'custom', label: 'Custom hours...' },
  { value: 'datetime', label: 'Specific date & time...' },
];

function formatLocalDateTimeInput(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function isBetOpen(bet: BetDTO): boolean {
  return bet.active && !bet.paid && (!bet.closesAt || new Date(bet.closesAt).getTime() > Date.now());
}

function isBetLocked(bet: BetDTO): boolean {
  return !bet.paid && !isBetOpen(bet);
}

const BOT_DISCOVERY_URL = 'https://discord.com/discovery/applications/1277792972418711632';
const BOT_STORE_URL = `${BOT_DISCOVERY_URL}/store`;

const SPORT_TABS: Array<{ key: SportKey; label: string; fullName: string; startNoun: string }> = [
  { key: 'nfl', label: 'NFL', fullName: 'NFL', startNoun: 'kickoff' },
  { key: 'nba', label: 'NBA', fullName: 'NBA', startNoun: 'tipoff' },
  { key: 'mlb', label: 'MLB', fullName: 'MLB', startNoun: 'first pitch' },
  { key: 'nhl', label: 'NHL', fullName: 'NHL', startNoun: 'puck drop' },
  { key: 'epl', label: 'EPL', fullName: 'Premier League', startNoun: 'kickoff' },
  { key: 'mma', label: 'UFC', fullName: 'UFC / MMA', startNoun: 'fight start' },
  { key: 'cfb', label: 'CFB', fullName: 'College Football', startNoun: 'kickoff' },
  { key: 'cbb', label: 'CBB', fullName: "Men's College Basketball", startNoun: 'tipoff' },
];

type CreateMode = 'rating-ou' | 'sports' | 'custom';

interface Props {
  guildId: string;
  isAdmin: boolean;
  premiumEnabled: boolean;
  premiumStatus?: PremiumStatus;
  premiumTrialEndsAt?: string | null;
  premiumTrialAvailable?: boolean;
  onPremiumUpdated?: () => void;
  watchlistExpansion: boolean;
  customBetsMode?: 'admins' | 'roles' | 'everyone';
  canCreateCustomBets?: boolean;
  canManageAllCustomBets?: boolean;
  currentUserId?: string;
  currency?: CurrencyConfig;
}

function sportOptionKey(g: SportsGameOption): string {
  return g.competitionId ? `${g.gameId}:${g.competitionId}` : g.gameId;
}

function equalOddsForCount(n: number): number {
  if (n <= 2) return -110;
  const raw = (n / 1.05 - 1) * 100;
  const rounded = Math.floor(raw / 5) * 5;
  return Math.max(100, rounded);
}

function getBetSides(bet: BetDTO): BetOptionDTO[] {
  if (bet.options && bet.options.length >= 2) {
    return bet.options;
  }
  return [
    { optionNumber: 1, label: bet.option1, odds: bet.odds1, betCount: bet.betsOption1 },
    { optionNumber: 2, label: bet.option2, odds: bet.odds2, betCount: bet.betsOption2 },
  ];
}

function sportDisplayLabel(sport: string): string {
  if (sport === 'mma') return 'UFC';
  return sport.toUpperCase();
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

export const BettingTab: React.FC<Props> = ({
  guildId,
  isAdmin,
  premiumEnabled,
  premiumStatus = premiumEnabled ? 'active' : 'none',
  premiumTrialEndsAt,
  premiumTrialAvailable = false,
  onPremiumUpdated,
  watchlistExpansion,
  customBetsMode = 'admins',
  canCreateCustomBets = isAdmin,
  canManageAllCustomBets = isAdmin,
  currentUserId = '',
  currency,
}) => {
  const { t } = useTranslation();
  const canCreateCustom = isAdmin || canCreateCustomBets;
  const confirmDialog = useConfirm();
  const toast = useToast();
  const [bets, setBets] = useState<BetDTO[]>([]);
  const [watchlistItems, setWatchlistItems] = useState<WatchlistItem[]>([]);
  const [userPoints, setUserPoints] = useState<number>(0);
  const [myOpenTicketsCount, setMyOpenTicketsCount] = useState<number>(0);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [startingTrial, setStartingTrial] = useState(false);

  // Sportsbook Board vs My Bets view + filters
  const [boardView, setBoardView] = useState<'board' | 'my-bets'>('board');
  const [boardSearch, setBoardSearch] = useState('');
  const [boardStatus, setBoardStatus] = useState<'open' | 'locked' | 'resolved' | 'all'>('open');
  const [boardCategory, setBoardCategory] = useState<'all' | BetCategory>('all');
  const [myBetsStatus, setMyBetsStatus] = useState<TicketStatusFilter>('open');
  const [myBetsType, setMyBetsType] = useState<TicketTypeFilter>('all');

  // Sportsbook Bet Slip state
  const [slipLegs, setSlipLegs] = useState<SlipLeg[]>([]);
  const [slipReceipt, setSlipReceipt] = useState<SlipReceipt | null>(null);
  const [slipSubmitting, setSlipSubmitting] = useState(false);

  // My Bets state (unified straight + parlays)
  const [myStraightBets, setMyStraightBets] = useState<StraightTicketDTO[]>([]);
  const [myParlays, setMyParlays] = useState<ParlayTicketDTO[]>([]);
  const [myBetsLoading, setMyBetsLoading] = useState(false);
  const [myBetsLoaded, setMyBetsLoaded] = useState(false);

  // Create mode: always default to Live Sports (tab order: Live Sports -> Movie Rating O/U -> Custom Bet)
  const [createMode, setCreateMode] = useState<CreateMode>('sports');
  const [selectedSport, setSelectedSport] = useState<SportKey>('nfl');

  // Rating O/U form
  const [selectedItemId, setSelectedItemId] = useState<number>(0);
  const [ratingLine, setRatingLine] = useState('');
  const [closePreset, setClosePreset] = useState('48');
  const [customCloseHours, setCustomCloseHours] = useState('24');
  const [ouOddsOver, setOuOddsOver] = useState('-110');
  const [ouOddsUnder, setOuOddsUnder] = useState('-110');

  // Multi-sport games cache
  const [sportsGamesBySport, setSportsGamesBySport] = useState<Partial<Record<SportKey, SportsGameOption[]>>>({});
  const [loadedSports, setLoadedSports] = useState<Partial<Record<SportKey, boolean>>>({});
  const [offseasonNotes, setOffseasonNotes] = useState<Partial<Record<SportKey, string>>>({});
  const [sportsLoading, setSportsLoading] = useState<SportKey | null>(null);
  const [sportsSearch, setSportsSearch] = useState('');
  const [cfbPowerOnly, setCfbPowerOnly] = useState(true);
  const [cbbTop25Only, setCbbTop25Only] = useState(true);
  const [selectedSportsGameId, setSelectedSportsGameId] = useState('');
  const [postingSportsBet, setPostingSportsBet] = useState<'ats' | 'moneyline' | null>(null);

  // Custom bet form (2 to 10 options; 3+ options require Pro)
  const [desc, setDesc] = useState('');
  const [customOptions, setCustomOptions] = useState<Array<{ label: string; odds: string }>>([
    { label: '', odds: '-110' },
    { label: '', odds: '-110' },
  ]);
  const [customAutoLockPreset, setCustomAutoLockPreset] = useState('none');
  const [customAutoLockHours, setCustomAutoLockHours] = useState('48');
  const [customAutoLockDateTime, setCustomAutoLockDateTime] = useState('');
  const [lockingBetId, setLockingBetId] = useState<number | null>(null);
  const [selectedResolveOptions, setSelectedResolveOptions] = useState<Record<number, number>>({});

  useEffect(() => {
    if ((!isAdmin || !watchlistExpansion) && createMode === 'rating-ou') {
      setCreateMode('sports');
    } else if (!canCreateCustom && createMode === 'custom') {
      setCreateMode('sports');
    }
  }, [isAdmin, canCreateCustom, watchlistExpansion, createMode]);

  useEffect(() => {
    // Reset per-guild caches & slip when switching servers
    setCreateMode('sports');
    setSportsGamesBySport({});
    setLoadedSports({});
    setOffseasonNotes({});
    setSelectedSportsGameId('');
    setSportsSearch('');
    setSlipLegs([]);
    setSlipReceipt(null);
    setBoardSearch('');
    setBoardView('board');
    setBoardStatus('open');
    setBoardCategory('all');
    setMyBetsStatus('open');
    setMyBetsType('all');
    setMyStraightBets([]);
    setMyParlays([]);
    setMyBetsLoaded(false);
  }, [guildId]);

  const loadSportsGames = async (sport: SportKey, forceRefresh = false) => {
    if (!premiumEnabled) return;
    setSportsLoading(sport);
    try {
      const qs = forceRefresh ? '?refresh=1' : '';
      const res = await apiFetch<{ games: SportsGameOption[]; offseason?: boolean; message?: string }>(
        `/api/guilds/${guildId}/sports/${sport}/games${qs}`
      );
      setSportsGamesBySport((prev) => ({ ...prev, [sport]: res.games || [] }));
      setLoadedSports((prev) => ({ ...prev, [sport]: true }));
      setOffseasonNotes((prev) => ({
        ...prev,
        [sport]: res.offseason ? res.message || `${sportDisplayLabel(sport)} is currently in the offseason.` : '',
      }));
    } catch (e: any) {
      toast.error(e.message || `Failed to load ${sportDisplayLabel(sport)} matchups.`);
    } finally {
      setSportsLoading(null);
    }
  };

  useEffect(() => {
    if (!premiumEnabled || createMode !== 'sports') return;
    if (!loadedSports[selectedSport]) {
      loadSportsGames(selectedSport, false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [createMode, selectedSport, guildId, premiumEnabled, loadedSports]);

  const activeSportMeta = SPORT_TABS.find((t) => t.key === selectedSport) || SPORT_TABS[0];
  const activeSportsGames = sportsGamesBySport[selectedSport] || [];

  const filteredSportsGames = useMemo(() => {
    if (createMode !== 'sports') return [];
    const q = sportsSearch.trim().toLowerCase();
    return activeSportsGames.filter((g) => {
      if (selectedSport === 'cfb' && cfbPowerOnly && !g.isPowerConf) {
        return false;
      }
      if (selectedSport === 'cbb' && cbbTop25Only) {
        const isRanked =
          (g.homeRank && g.homeRank >= 1 && g.homeRank <= 25) ||
          (g.awayRank && g.awayRank >= 1 && g.awayRank <= 25);
        if (!isRanked) return false;
      }
      if (!q) return true;
      const hay = [
        g.awayTeam,
        g.homeTeam,
        g.eventName || '',
        g.weightClass || '',
        g.awayConference || '',
        g.homeConference || '',
        g.formattedSpread || '',
        g.broadcast || '',
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [activeSportsGames, createMode, selectedSport, sportsSearch, cfbPowerOnly, cbbTop25Only]);

  useEffect(() => {
    if (createMode !== 'sports') return;
    if (filteredSportsGames.length === 0) {
      setSelectedSportsGameId('');
      return;
    }
    if (!filteredSportsGames.some((g) => sportOptionKey(g) === selectedSportsGameId)) {
      setSelectedSportsGameId(sportOptionKey(filteredSportsGames[0]));
    }
  }, [filteredSportsGames, selectedSportsGameId, createMode]);

  const selectedSportsGame = useMemo(
    () => filteredSportsGames.find((g) => sportOptionKey(g) === selectedSportsGameId) || null,
    [filteredSportsGames, selectedSportsGameId]
  );

  const handleStartTrial = async () => {
    setStartingTrial(true);
    try {
      const res = await apiFetch<{ premiumTrialEndsAt: string }>(
        `/api/guilds/${guildId}/premium/start-trial`,
        { method: 'POST' }
      );
      const endLabel = new Date(res.premiumTrialEndsAt).toLocaleDateString();
      toast.success(`14-Day All-Sports Premium trial activated! Full access enabled until ${endLabel}.`);
      onPremiumUpdated?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to activate trial');
    } finally {
      setStartingTrial(false);
    }
  };

  const handleCreateSportsBet = async (sport: SportKey, betType: 'ats' | 'moneyline') => {
    if (!selectedSportsGame) return;
    setPostingSportsBet(betType);
    try {
      const res = await apiFetch<{ bet: { ID: number; Description: string } }>(
        `/api/guilds/${guildId}/sports/${sport}/bets`,
        {
          method: 'POST',
          body: JSON.stringify({
            gameId: selectedSportsGame.gameId,
            competitionId: selectedSportsGame.competitionId || undefined,
            betType,
          }),
        }
      );
      const label = betType === 'moneyline' ? 'Moneyline' : 'Spread';
      const matchup = selectedSportsGame.isCombat
        ? `${selectedSportsGame.homeTeam} vs ${selectedSportsGame.awayTeam}`
        : `${selectedSportsGame.awayTeam} @ ${selectedSportsGame.homeTeam}`;
      toast.success(
        `Posted ${sportDisplayLabel(sport)} ${label} bet (#${res.bet.ID}) for ${matchup} to Discord!`
      );
      await Promise.all([load(), loadSportsGames(sport, false)]);
    } catch (err: any) {
      toast.error(err.message || 'Failed to post sports bet');
    } finally {
      setPostingSportsBet(null);
    }
  };

  const loadMyBets = async (silent = false) => {
    if (!silent) setMyBetsLoading(true);
    try {
      const res = await apiFetch<MyBetsResponse>(`/api/guilds/${guildId}/my-bets`);
      const straight = res.straightBets || [];
      const parlays = res.parlays || [];
      setMyStraightBets(straight);
      setMyParlays(parlays);
      setMyBetsLoaded(true);
      if (typeof res.userPoints === 'number') {
        setUserPoints(res.userPoints);
      }
      const openStraight = straight.filter((s) => s.status !== 'resolved').length;
      const openParlays = parlays.filter((p) => p.status === 'pending' || p.status === 'partial').length;
      setMyOpenTicketsCount(openStraight + openParlays);
    } catch (e: any) {
      toast.error(e.message || 'Failed to load your bets');
    } finally {
      if (!silent) setMyBetsLoading(false);
    }
  };

  const load = async (silent = false) => {
    if (silent) {
      setRefreshing(true);
    } else {
      setLoading(true);
    }
    try {
      const [betRes, itemsRes] = await Promise.all([
        apiFetch<{ bets: BetDTO[]; userPoints: number; myOpenTicketsCount?: number }>(
          `/api/guilds/${guildId}/bets`
        ),
        isAdmin && watchlistExpansion
          ? apiFetch<{ items: WatchlistItem[] }>(`/api/guilds/${guildId}/items?status=all`)
          : Promise.resolve({ items: [] as WatchlistItem[] }),
      ]);
      const nextBets = betRes.bets || [];
      setBets(nextBets);
      setUserPoints(betRes.userPoints || 0);
      if (typeof betRes.myOpenTicketsCount === 'number') {
        setMyOpenTicketsCount(betRes.myOpenTicketsCount);
      }
      // Drop any slip legs whose bets are no longer open
      const openIds = new Set(nextBets.filter((b) => isBetOpen(b)).map((b) => b.id));
      setSlipLegs((prev) => prev.filter((leg) => openIds.has(leg.betId)));

      const allItems = itemsRes.items || [];
      setWatchlistItems(allItems);
      if (isAdmin && allItems.length > 0 && (selectedItemId === 0 || !allItems.some((it) => it.ID === selectedItemId))) {
        const defaultPick = allItems.find((it) => it.Status === 'watching') || allItems[0];
        setSelectedItemId(defaultPick.ID);
        setRatingLine(defaultPick.ExternalRating > 0 ? defaultPick.ExternalRating.toFixed(1) : '');
      }
    } catch (e: any) {
      toast.error(e.message || 'Failed to load bets');
    } finally {
      if (silent) {
        setRefreshing(false);
      } else {
        setLoading(false);
      }
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId, isAdmin]);

  useEffect(() => {
    if (boardView === 'my-bets' && !myBetsLoaded) {
      loadMyBets();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [boardView, guildId, myBetsLoaded]);

  const selectedItem = useMemo(
    () => watchlistItems.find((it) => it.ID === selectedItemId) || null,
    [watchlistItems, selectedItemId]
  );

  const handleSelectItem = (nextId: number) => {
    setSelectedItemId(nextId);
    const found = watchlistItems.find((it) => it.ID === nextId);
    setRatingLine(found && found.ExternalRating > 0 ? found.ExternalRating.toFixed(1) : '');
  };

  const customAutoLockPreview = useMemo(() => {
    if (customAutoLockPreset === 'none') return null;
    if (customAutoLockPreset === 'datetime') {
      if (!customAutoLockDateTime) return null;
      const d = new Date(customAutoLockDateTime);
      if (Number.isNaN(d.getTime())) return null;
      return d.toLocaleString(undefined, {
        weekday: 'short',
        month: 'short',
        day: 'numeric',
        hour: 'numeric',
        minute: '2-digit',
      });
    }
    const hrs =
      customAutoLockPreset === 'custom'
        ? parseFloat(customAutoLockHours)
        : parseFloat(customAutoLockPreset);
    if (!Number.isFinite(hrs) || hrs <= 0) return null;
    const d = new Date(Date.now() + hrs * 3600 * 1000);
    return d.toLocaleString(undefined, {
      weekday: 'short',
      month: 'short',
      day: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
    });
  }, [customAutoLockPreset, customAutoLockHours, customAutoLockDateTime]);

  const handleCreateCustom = async (e: React.FormEvent) => {
    e.preventDefault();

    const cleanedOpts = customOptions.map((o) => ({
      label: o.label.trim(),
      odds: parseInt(o.odds, 10) || -110,
    }));
    if (cleanedOpts.length < 2 || cleanedOpts.length > 10) {
      toast.error('Custom bets must have between 2 and 10 options.');
      return;
    }
    if (cleanedOpts.some((o) => !o.label)) {
      toast.error('Please fill in a label for every option.');
      return;
    }

    const payload: Record<string, any> = {
      description: desc.trim(),
      option1: cleanedOpts[0].label,
      option2: cleanedOpts[1].label,
      odds1: cleanedOpts[0].odds,
      odds2: cleanedOpts[1].odds,
    };
    if (cleanedOpts.length >= 3) {
      payload.options = cleanedOpts;
    }

    if (customAutoLockPreset === 'datetime') {
      const parsed = new Date(customAutoLockDateTime);
      if (!customAutoLockDateTime || Number.isNaN(parsed.getTime())) {
        toast.error('Choose a valid auto-lock date and time.');
        return;
      }
      const diffMs = parsed.getTime() - Date.now();
      if (diffMs < 5 * 60 * 1000) {
        toast.error('Auto-lock time must be at least 5 minutes in the future.');
        return;
      }
      if (diffMs > 90 * 24 * 60 * 60 * 1000) {
        toast.error('Auto-lock time cannot be more than 90 days in the future.');
        return;
      }
      payload.closesAt = parsed.toISOString();
    } else if (customAutoLockPreset !== 'none') {
      const hrs =
        customAutoLockPreset === 'custom'
          ? parseFloat(customAutoLockHours)
          : parseFloat(customAutoLockPreset);
      if (!Number.isFinite(hrs) || hrs < 5 / 60 || hrs > 2160) {
        toast.error('Auto-lock duration must be between 5 minutes (0.09 hrs) and 90 days (2160 hrs).');
        return;
      }
      payload.autoLockHours = hrs;
    }

    try {
      await apiFetch(`/api/guilds/${guildId}/bets`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setDesc('');
      setCustomOptions([
        { label: '', odds: '-110' },
        { label: '', odds: '-110' },
      ]);
      setCustomAutoLockPreset('none');
      setCustomAutoLockDateTime('');
      toast.success(
        customAutoLockPreset !== 'none'
          ? 'Bet created with auto-lock timer and posted to Discord!'
          : 'Bet created and posted to Discord!'
      );
      load();
    } catch (err: any) {
      toast.error(err.message || 'Failed to create bet');
    }
  };

  const handleLockBet = async (bet: BetDTO) => {
    const ok = await confirmDialog({
      eyebrow: 'Close Wagering',
      title: `Lock Bet #${bet.id}?`,
      message: `Locking "${bet.description}" stops new wagers immediately on both Discord and the web portal. You can still resolve the winner afterward.`,
      confirmLabel: 'Lock Betting',
      tone: 'primary',
    });
    if (!ok) return;
    setLockingBetId(bet.id);
    try {
      await apiFetch(`/api/guilds/${guildId}/bets/${bet.id}/lock`, { method: 'POST' });
      setSlipLegs((prev) => prev.filter((l) => l.betId !== bet.id));
      toast.success(`Bet #${bet.id} locked — no longer accepting new wagers. Resolve it from the Locked tab when ready.`);
      load(true);
    } catch (err: any) {
      toast.error(err.message || 'Failed to lock bet');
    } finally {
      setLockingBetId(null);
    }
  };

  const handleCreateRatingOU = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedItem) {
      toast.error('Select a watchlist movie first.');
      return;
    }
    const closeInHours =
      closePreset === 'custom' ? parseFloat(customCloseHours) : parseFloat(closePreset);
    if (!Number.isFinite(closeInHours) || closeInHours < 0.5 || closeInHours > 720) {
      toast.error('Choose how long until betting auto-closes (between 0.5 and 720 hours).');
      return;
    }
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
      toast.success(
        `Opened Rating Over/Under ${res.line.toFixed(1)} bet for "${selectedItem.Title}" and posted to Discord!`
      );
      load();
    } catch (err: any) {
      toast.error(err.message || 'Failed to open rating bet');
    }
  };

  const classifyBet = (bet: BetDTO): BetCategory => {
    if (bet.watchlistItemId && bet.ratingOverUnder) return 'rating-ou';
    if (bet.sport && ['nfl', 'nba', 'mlb', 'nhl', 'epl', 'mma', 'cfb', 'cbb'].includes(bet.sport)) {
      return bet.sport as SportKey;
    }
    if (bet.cfbdId) return 'cfb';
    if (bet.espnId) return 'cbb';
    return 'custom';
  };

  const canUserResolveBet = (bet: BetDTO): boolean => {
    if (bet.paid) return false;
    const cat = classifyBet(bet);
    if (cat === 'rating-ou') return isAdmin;
    if (cat !== 'custom') return false;
    return (
      isAdmin ||
      canManageAllCustomBets ||
      (customBetsMode === 'everyone' &&
        Boolean(currentUserId) &&
        bet.createdByDiscordId === currentUserId)
    );
  };

  const handleToggleSlipPick = (bet: BetDTO, option: number) => {
    if (!isBetOpen(bet)) return;
    setSlipReceipt(null);
    const sides = getBetSides(bet);
    const pickedSide = sides.find((s) => s.optionNumber === option) || sides[0];
    const isMulti = sides.length >= 3;
    const alreadyInSlip = slipLegs.some((l) => l.betId === bet.id);
    if (!alreadyInSlip && slipLegs.length >= MAX_PARLAY_LEGS) {
      toast.warning(`You can combine at most ${MAX_PARLAY_LEGS} legs on a single slip.`);
      return;
    }
    setSlipLegs((prev) => {
      const existing = prev.find((l) => l.betId === bet.id);
      if (existing) {
        if (existing.option === option) {
          // Clicking the same tile removes it from the slip
          return prev.filter((l) => l.betId !== bet.id);
        }
        // Clicking a different side swaps the pick in place
        return prev.map((l) =>
          l.betId === bet.id
            ? {
                ...l,
                option,
                optionName: pickedSide.label,
                odds: pickedSide.odds,
                isMultiOption: isMulti,
              }
            : l
        );
      }
      if (prev.length >= MAX_PARLAY_LEGS) {
        return prev;
      }
      return [
        ...prev,
        {
          betId: bet.id,
          option,
          optionName: pickedSide.label,
          odds: pickedSide.odds,
          description: bet.description,
          betType: classifyBet(bet),
          isMultiOption: isMulti,
        },
      ];
    });
  };

  const handlePlaceParlay = async (amount: number): Promise<boolean> => {
    setSlipSubmitting(true);
    try {
      const res = await apiFetch<{ parlay: ParlayTicketDTO; userPoints: number }>(
        `/api/guilds/${guildId}/parlays`,
        {
          method: 'POST',
          body: JSON.stringify({
            amount,
            legs: slipLegs.map((l) => ({ betId: l.betId, option: l.option })),
          }),
        }
      );
      setUserPoints(res.userPoints);
      setSlipReceipt({
        kind: 'parlay',
        ticketId: res.parlay.id,
        totalWager: res.parlay.amount,
        potentialPayout: res.parlay.potentialPayout,
        formattedOdds: res.parlay.formattedOdds,
        remainingBalance: res.userPoints,
        legs: res.parlay.legs.map((l) => ({
          optionName: l.selectedOptionName,
          description: l.description,
          odds: l.americanOdds,
        })),
      });
      setSlipLegs([]);
      await Promise.all([load(true), loadMyBets(true)]);
      return true;
    } catch (err: any) {
      toast.error(err.message || 'Failed to place parlay');
      return false;
    } finally {
      setSlipSubmitting(false);
    }
  };

  const handlePlaceStraightBets = async (
    wagers: Array<{ betId: number; option: number; amount: number }>
  ): Promise<boolean> => {
    setSlipSubmitting(true);
    let latestPoints = userPoints;
    const placedIds = new Set<number>();
    try {
      let totalWagered = 0;
      let totalPotential = 0;
      const receiptLegs: SlipReceipt['legs'] = [];

      for (const w of wagers) {
        const res = await apiFetch<{ userPoints: number }>(
          `/api/guilds/${guildId}/bets/${w.betId}/wager`,
          {
            method: 'POST',
            body: JSON.stringify({ option: w.option, amount: w.amount }),
          }
        );
        latestPoints = res.userPoints;
        totalWagered += w.amount;
        placedIds.add(w.betId);

        const matchLeg = slipLegs.find((l) => l.betId === w.betId);
        if (matchLeg) {
          totalPotential += calculateSinglePayout(w.amount, matchLeg.odds);
          receiptLegs.push({
            optionName: matchLeg.optionName,
            description: matchLeg.description,
            odds: matchLeg.odds,
            wager: w.amount,
          });
        }
      }

      setUserPoints(latestPoints);
      setSlipReceipt({
        kind: 'straight',
        totalWager: totalWagered,
        potentialPayout: totalPotential,
        remainingBalance: latestPoints,
        legs: receiptLegs,
      });
      setSlipLegs((prev) => prev.filter((l) => !placedIds.has(l.betId)));
      await Promise.all([load(true), loadMyBets(true)]);
      return true;
    } catch (err: any) {
      if (placedIds.size > 0) {
        setUserPoints(latestPoints);
        setSlipLegs((prev) => prev.filter((l) => !placedIds.has(l.betId)));
        toast.error(`Placed ${placedIds.size} bet(s), but failed on remaining: ${err.message || 'Unknown error'}`);
        await Promise.all([load(true), loadMyBets(true)]);
      } else {
        toast.error(err.message || 'Failed to place wager');
        await load(true);
      }
      return false;
    } finally {
      setSlipSubmitting(false);
    }
  };

  const handleResolve = async (bet: BetDTO, winningOption: number) => {
    const sides = getBetSides(bet);
    const label = sides.find((s) => s.optionNumber === winningOption)?.label || `Option ${winningOption}`;
    const ok = await confirmDialog({
      eyebrow: 'Resolve Bet',
      title: `Pay Out "${label}"?`,
      message: `Resolve "${bet.description}" with winner "${label}"? Winning bettors will be paid out immediately and the result will post to Discord.`,
      confirmLabel: 'Resolve & Pay Out',
      tone: 'primary',
    });
    if (!ok) return;
    try {
      const res = await apiFetch<{ totalPayout: number }>(`/api/guilds/${guildId}/bets/${bet.id}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ winningOption }),
      });
      toast.success(`Resolved "${bet.description}" — Winner: ${label} (Total payout: ${formatCurrency(res.totalPayout, currency)}).`);
      setMyBetsLoaded(false);
      load(true);
    } catch (err: any) {
      toast.error(err.message || 'Failed to resolve bet');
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
    try {
      const res = await apiFetch<{
        pushed: boolean;
        winner?: string;
        averageRating: number;
        ratingCount: number;
        totalPayout: number;
      }>(`/api/guilds/${guildId}/bets/${bet.id}/auto-resolve`, { method: 'POST' });
      if (res.pushed) {
        toast.success(
          `Bet pushed! Server average was ${res.averageRating.toFixed(1)}/10 (${res.ratingCount} ratings) — all wagers refunded.`
        );
      } else {
        toast.success(
          `Auto-resolved! Server avg ${res.averageRating.toFixed(1)}/10 (${res.ratingCount} ratings) → Winner: ${res.winner} (Payout: ${formatCurrency(res.totalPayout, currency)}).`
        );
      }
      setMyBetsLoaded(false);
      load(true);
    } catch (err: any) {
      toast.error(err.message || 'Failed to auto-resolve bet');
    }
  };

  const formatOdds = formatAmericanOdds;
  const ratingSourceLabel =
    selectedItem?.ExternalRatingSource?.toLowerCase() === 'imdb' ? 'IMDb' : 'TMDB';
  const openBetsCount = useMemo(() => bets.filter((b) => isBetOpen(b)).length, [bets]);
  const lockedBetsCount = useMemo(() => bets.filter((b) => isBetLocked(b)).length, [bets]);
  const resolvedBetsCount = useMemo(() => bets.filter((b) => b.paid).length, [bets]);
  const resolvableLockedBets = useMemo(
    () => bets.filter((b) => isBetLocked(b) && canUserResolveBet(b)),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [bets, isAdmin, canManageAllCustomBets, customBetsMode, currentUserId]
  );

  const myBetsCounts = useMemo(() => {
    let open = 0;
    let settled = 0;
    for (const p of myParlays) {
      if (p.status === 'pending' || p.status === 'partial') open++;
      else settled++;
    }
    for (const s of myStraightBets) {
      if (s.status !== 'resolved') open++;
      else settled++;
    }
    return { open, settled, all: open + settled };
  }, [myParlays, myStraightBets]);

  const slipMap = useMemo(() => {
    const m = new Map<number, number>();
    for (const l of slipLegs) {
      m.set(l.betId, l.option);
    }
    return m;
  }, [slipLegs]);

  const categoryCounts = useMemo(() => {
    const counts: Record<BetCategory, number> = {
      nfl: 0,
      nba: 0,
      mlb: 0,
      nhl: 0,
      epl: 0,
      mma: 0,
      cfb: 0,
      cbb: 0,
      'rating-ou': 0,
      custom: 0,
    };
    for (const b of bets) {
      if (boardStatus === 'open' && !isBetOpen(b)) continue;
      if (boardStatus === 'locked' && !isBetLocked(b)) continue;
      if (boardStatus === 'resolved' && !b.paid) continue;
      counts[classifyBet(b)]++;
    }
    return counts;
  }, [bets, boardStatus]);

  const filteredBoardBets = useMemo(() => {
    const q = boardSearch.trim().toLowerCase();
    const qId = q.startsWith('#') ? q.slice(1) : q;
    return bets.filter((bet) => {
      if (boardStatus === 'open' && !isBetOpen(bet)) return false;
      if (boardStatus === 'locked' && !isBetLocked(bet)) return false;
      if (boardStatus === 'resolved' && !bet.paid) return false;
      const cat = classifyBet(bet);
      if (boardCategory !== 'all' && cat !== boardCategory) return false;
      if (!q) return true;
      if (String(bet.id) === qId) return true;
      const sides = getBetSides(bet);
      return (
        bet.description.toLowerCase().includes(q) ||
        sides.some((s) => s.label.toLowerCase().includes(q))
      );
    });
  }, [bets, boardSearch, boardStatus, boardCategory]);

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
              {formatCurrency(userPoints, currency)}
            </div>
          </div>
        </div>
        <div className="flex items-center gap-2 text-xs shrink-0">
          <span className="whitespace-nowrap px-2.5 py-1 rounded bg-green-100 dark:bg-pf-win/15 text-green-800 dark:text-green-400 font-semibold">
            {openBetsCount} Open
          </span>
          {lockedBetsCount > 0 && (
            <button
              type="button"
              onClick={() => {
                setBoardView('board');
                setBoardStatus('locked');
                setBoardCategory('all');
                setBoardSearch('');
              }}
              className="whitespace-nowrap px-2.5 py-1 rounded bg-amber-100 dark:bg-pf-heat/20 text-amber-800 dark:text-amber-300 font-semibold hover:opacity-90 transition cursor-pointer"
            >
              {lockedBetsCount} Locked
            </button>
          )}
          <span className="hidden sm:inline-flex whitespace-nowrap px-2.5 py-1 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] font-medium">
            {bets.length} Recent
          </span>
        </div>
      </div>

      {(isAdmin || premiumEnabled || canCreateCustom) && (
        <div className="pf-card p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="pf-micro text-primary-400 flex items-center gap-2">
                <span>
                  {createMode === 'sports'
                    ? 'All-Sports • Auto-Close & Auto-Resolve'
                    : createMode === 'custom' && !isAdmin
                    ? customBetsMode === 'roles'
                      ? 'Designated Bet Manager'
                      : 'Community Custom Bets'
                    : 'Admin Controls'}
                </span>
                {createMode === 'sports' && premiumStatus === 'trial' && premiumTrialEndsAt && (
                  <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-amber-100 dark:bg-pf-heat/20 text-amber-900 dark:text-amber-300">
                    14-Day Trial • Ends {new Date(premiumTrialEndsAt).toLocaleDateString()}
                  </span>
                )}
              </div>
              <h3 className="pf-display text-base font-bold mt-0.5">
                {createMode === 'rating-ou'
                  ? 'Movie Rating Over/Under Bet'
                  : createMode === 'sports'
                  ? `${activeSportMeta.fullName} Bet`
                  : 'Create Custom Bet'}
              </h3>
            </div>
            <div className="w-full sm:w-auto grid grid-cols-2 sm:inline-flex rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs gap-0.5">
              <button
                type="button"
                onClick={() => {
                  setSportsSearch('');
                  setCreateMode('sports');
                }}
                className={`justify-center inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md font-semibold transition cursor-pointer ${
                  createMode === 'sports' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {!premiumEnabled ? <Lock className="w-3 h-3 shrink-0" /> : <Trophy className="w-3.5 h-3.5 shrink-0" />} Live Sports
              </button>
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
              {canCreateCustom && (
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

          {createMode === 'sports' ? (
            !premiumEnabled ? (
              <div className="rounded-lg border border-primary-500/30 bg-[var(--pf-card-alt)] p-4 space-y-3 text-xs text-[var(--pf-muted)]">
                <div className="flex items-start gap-3">
                  <Lock className="w-4 h-4 shrink-0 mt-0.5 text-primary-400" />
                  <div className="space-y-1">
                    <div className="font-semibold text-sm text-[var(--pf-text)]">
                      All-Sports Premium Subscription ($4.99/mo per server)
                    </div>
                    <p className="leading-relaxed">
                      Unlock live spreads &amp; moneylines, automatic start-time locking, automatic payouts, push refunds, and auto-bet team &amp; UFC Main Event subscriptions across{' '}
                      <strong className="text-[var(--pf-text)]">NFL, NBA, MLB, NHL, EPL, UFC, CFB &amp; CBB</strong> using Server Points.
                    </p>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2 pl-7">
                  {isAdmin && premiumTrialAvailable && (
                    <button
                      type="button"
                      disabled={startingTrial}
                      onClick={() => void handleStartTrial()}
                      className="inline-flex items-center gap-1.5 rounded-md bg-pf-win hover:bg-green-700 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                    >
                      <Sparkles className="w-3.5 h-3.5" />
                      {startingTrial ? 'Activating Trial...' : 'Start 14-Day Free Trial'}
                    </button>
                  )}
                  <a
                    href={BOT_STORE_URL}
                    target="_blank"
                    rel="noopener noreferrer"
                    onClick={(e) => handleExternalLinkClick(e, BOT_STORE_URL)}
                    className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition"
                  >
                    Subscribe on Discord ($4.99/mo) <ExternalLink className="w-3.5 h-3.5" />
                  </a>
                  {!isAdmin && premiumTrialAvailable && (
                    <span className="text-[11px] text-[var(--pf-muted)]">
                      Ask a server admin to activate this server&apos;s free 14-day trial!
                    </span>
                  )}
                </div>
              </div>
            ) : (
              <div className="space-y-3.5">
                {/* Sport Selector Pills */}
                <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar pb-0.5">
                  {SPORT_TABS.map((sp) => (
                    <button
                      key={sp.key}
                      type="button"
                      onClick={() => {
                        setSportsSearch('');
                        setSelectedSport(sp.key);
                      }}
                      className={`px-3 py-1.5 rounded-md text-xs font-semibold border transition cursor-pointer whitespace-nowrap shrink-0 ${
                        selectedSport === sp.key
                          ? 'border-primary-500 bg-primary-500 text-white'
                          : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                      }`}
                    >
                      {sp.label}
                    </button>
                  ))}
                </div>

                <div className="flex flex-wrap items-center gap-2.5">
                  <div className="relative w-full sm:flex-1 sm:min-w-[200px]">
                    <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                    <input
                      value={sportsSearch}
                      onChange={(e) => setSportsSearch(e.target.value)}
                      placeholder={
                        selectedSport === 'mma'
                          ? 'Filter by fighter, card, or weight class...'
                          : selectedSport === 'cfb'
                          ? 'Filter by team or conference...'
                          : 'Filter by team or broadcast...'
                      }
                      className="pf-input w-full pl-8 pr-3 py-2 text-sm"
                    />
                  </div>

                  {selectedSport === 'cfb' && (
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
                  )}

                  {selectedSport === 'cbb' && (
                    <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs">
                      <button
                        type="button"
                        onClick={() => setCbbTop25Only(true)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          cbbTop25Only ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        Top 25 Only
                      </button>
                      <button
                        type="button"
                        onClick={() => setCbbTop25Only(false)}
                        className={`px-2.5 py-1.5 rounded font-medium cursor-pointer ${
                          !cbbTop25Only ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                        }`}
                      >
                        All Games
                      </button>
                    </div>
                  )}

                  {isAdmin && (
                    <button
                      type="button"
                      disabled={sportsLoading === selectedSport}
                      onClick={() => loadSportsGames(selectedSport, true)}
                      className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 px-3 py-2 text-xs font-semibold cursor-pointer disabled:opacity-50"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${sportsLoading === selectedSport ? 'animate-spin' : ''}`} />
                      Refresh Lines
                    </button>
                  )}
                </div>

                {sportsLoading === selectedSport && activeSportsGames.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    Loading upcoming {activeSportMeta.label} matchups &amp; odds...
                  </div>
                ) : offseasonNotes[selectedSport] ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    {offseasonNotes[selectedSport]} Try another in-season sport above!
                  </div>
                ) : !loadedSports[selectedSport] && activeSportsGames.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    No upcoming matchups loaded — click Refresh Lines to retry.
                  </div>
                ) : activeSportsGames.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-6 text-center text-xs text-[var(--pf-muted)]">
                    No upcoming {activeSportMeta.label} matchups with posted betting lines are available right now.
                  </div>
                ) : (
                  <>
                    <div>
                      <div className="flex items-center justify-between text-xs mb-1">
                        <label className="font-medium">
                          Select {activeSportMeta.label} {selectedSport === 'mma' ? 'Fight' : 'Game'}
                        </label>
                        <span className="text-[var(--pf-muted)]">
                          Showing {filteredSportsGames.length} of {activeSportsGames.length} matchup(s)
                        </span>
                      </div>
                      <select
                        value={selectedSportsGameId}
                        onChange={(e) => setSelectedSportsGameId(e.target.value)}
                        disabled={filteredSportsGames.length === 0}
                        className="pf-input w-full px-3 py-2 text-sm"
                      >
                        {filteredSportsGames.length === 0 ? (
                          <option value="">No matchups match your filter</option>
                        ) : (
                          filteredSportsGames.map((g) => {
                            const key = sportOptionKey(g);
                            const away = formatRankedTeam(g.awayTeam, g.awayRank);
                            const home = formatRankedTeam(g.homeTeam, g.homeRank);
                            const timeLabel = formatShortGameTime(g.startTime);
                            const liveTags = [
                              g.existingAtsBetId ? 'ATS Live' : '',
                              g.existingMlBetId ? 'ML Live' : '',
                            ]
                              .filter(Boolean)
                              .join(', ');
                            const title = g.isCombat
                              ? `${g.isMainEvent ? '★ Main Event: ' : ''}${g.homeTeam} vs ${g.awayTeam}`
                              : g.isSoccer
                              ? `${home} vs ${away}`
                              : `${away} @ ${home}`;
                            return (
                              <option key={key} value={key}>
                                {title}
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
                          <div className="flex flex-wrap items-center gap-2 font-semibold text-sm text-[var(--pf-text)]">
                            {selectedSportsGame.isMainEvent && (
                              <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-red-500/20 text-red-500">
                                Main Event
                              </span>
                            )}
                            <span>
                              {selectedSportsGame.isCombat
                                ? `${selectedSportsGame.homeTeam} vs ${selectedSportsGame.awayTeam}`
                                : selectedSportsGame.isSoccer
                                ? `${selectedSportsGame.homeTeam} vs ${selectedSportsGame.awayTeam}`
                                : `${formatRankedTeam(selectedSportsGame.awayTeam, selectedSportsGame.awayRank)} @ ${formatRankedTeam(selectedSportsGame.homeTeam, selectedSportsGame.homeRank)}`}
                            </span>
                          </div>
                          <div className="flex flex-wrap items-center gap-2 text-[var(--pf-muted)]">
                            {selectedSportsGame.eventName && <span>{selectedSportsGame.eventName} •</span>}
                            {selectedSportsGame.weightClass && <span>{selectedSportsGame.weightClass} •</span>}
                            <span>{new Date(selectedSportsGame.startTime).toLocaleString()}</span>
                            {selectedSportsGame.broadcast && <span>• {selectedSportsGame.broadcast}</span>}
                            {selectedSportsGame.provider && <span>• {selectedSportsGame.provider}</span>}
                          </div>
                        </div>

                        <div className={`grid grid-cols-1 ${selectedSportsGame.isCombat ? '' : 'md:grid-cols-2'} gap-3`}>
                          {/* ATS Card (team sports only) */}
                          {!selectedSportsGame.isCombat && (
                            <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 flex flex-col justify-between gap-3">
                              <div className="space-y-1.5">
                                <div className="flex items-center justify-between">
                                  <span className="text-xs font-bold uppercase tracking-wider text-primary-400">
                                    Spread (ATS)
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
                                onClick={() => handleCreateSportsBet(selectedSport, 'ats')}
                                className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold py-2 px-3 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                              >
                                <Plus className="w-3.5 h-3.5" />
                                {selectedSportsGame.existingAtsBetId
                                  ? `Spread Bet Already Live (#${selectedSportsGame.existingAtsBetId})`
                                  : selectedSportsGame.spread == null
                                  ? 'Spread Unavailable'
                                  : postingSportsBet === 'ats'
                                  ? 'Posting Spread Bet...'
                                  : 'Post Spread Bet to Discord'}
                              </button>
                            </div>
                          )}

                          {/* Moneyline Card */}
                          <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 flex flex-col justify-between gap-3">
                            <div className="space-y-1.5">
                              <div className="flex items-center justify-between gap-2">
                                <div className="flex items-center gap-2">
                                  <span className="text-xs font-bold uppercase tracking-wider text-green-400">
                                    {selectedSportsGame.isCombat ? 'Fight Winner (Moneyline)' : 'Moneyline'}
                                  </span>
                                  {selectedSportsGame.isSoccer && (
                                    <span className="text-[10px] font-semibold px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                                      Draw = Refund
                                    </span>
                                  )}
                                </div>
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
                                  No moneyline odds available for this matchup.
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
                              onClick={() => handleCreateSportsBet(selectedSport, 'moneyline')}
                              className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-pf-win hover:bg-green-700 text-white text-xs font-semibold py-2 px-3 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                            >
                              <Plus className="w-3.5 h-3.5" />
                              {selectedSportsGame.existingMlBetId
                                ? `Moneyline Already Live (#${selectedSportsGame.existingMlBetId})`
                                : selectedSportsGame.homeMoneyline == null
                                ? 'Moneyline Unavailable'
                                : postingSportsBet === 'moneyline'
                                ? 'Posting Moneyline...'
                                : selectedSportsGame.isCombat
                                ? 'Post UFC Fight Bet to Discord'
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
                maxLength={250}
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
                placeholder="Bet description (e.g., Who wins trivia night?)"
                className="pf-input w-full px-3 py-2 text-sm"
              />

              <div className="space-y-2">
                {customOptions.map((opt, idx) => (
                  <div key={idx} className="flex items-center gap-2">
                    <span className="text-xs font-mono text-[var(--pf-muted)] w-5 text-right shrink-0">
                      {idx + 1}.
                    </span>
                    <input
                      required
                      maxLength={75}
                      value={opt.label}
                      onChange={(e) => {
                        const val = e.target.value;
                        setCustomOptions((prev) =>
                          prev.map((row, rIdx) => (rIdx === idx ? { ...row, label: val } : row))
                        );
                      }}
                      placeholder={`Option ${idx + 1}`}
                      className="pf-input flex-1 min-w-0 px-3 py-2 text-sm"
                    />
                    <input
                      value={opt.odds}
                      onChange={(e) => {
                        const val = e.target.value;
                        setCustomOptions((prev) =>
                          prev.map((row, rIdx) => (rIdx === idx ? { ...row, odds: val } : row))
                        );
                      }}
                      placeholder="Odds (-110)"
                      className="pf-input w-24 sm:w-28 px-2.5 py-2 text-sm font-mono shrink-0"
                    />
                    {customOptions.length > 2 && (
                      <button
                        type="button"
                        onClick={() =>
                          setCustomOptions((prev) => prev.filter((_, rIdx) => rIdx !== idx))
                        }
                        title="Remove option"
                        className="p-2 rounded-md border border-red-300 dark:border-red-500/40 text-red-700 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/15 cursor-pointer shrink-0"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    )}
                  </div>
                ))}

                <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 pl-7">
                  <div className="flex flex-wrap items-center gap-2">
                    {premiumEnabled ? (
                      customOptions.length < 10 && (
                        <button
                          type="button"
                          onClick={() => {
                            const nextCount = customOptions.length + 1;
                            const preset = equalOddsForCount(nextCount);
                            const presetStr = preset > 0 ? `+${preset}` : String(preset);
                            setCustomOptions((prev) => [...prev, { label: '', odds: presetStr }]);
                          }}
                          className="inline-flex items-center gap-1 text-xs font-semibold px-2.5 py-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-[var(--pf-text)] cursor-pointer transition"
                        >
                          <Plus className="w-3.5 h-3.5 text-primary-600 dark:text-primary-400" />
                          Add Option ({customOptions.length}/10)
                        </button>
                      )
                    ) : (
                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          disabled
                          title="Multi-option bets (3-10 outcomes) require PerfectOdds Pro"
                          className="inline-flex items-center gap-1.5 text-xs font-semibold px-2.5 py-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] opacity-75 cursor-not-allowed"
                        >
                          <Lock className="w-3 h-3" />
                          + Add Option
                          <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-primary-100 dark:bg-primary-500/20 text-primary-800 dark:text-primary-200 border border-primary-300 dark:border-primary-500/40">
                            Pro
                          </span>
                        </button>
                        {isAdmin && premiumTrialAvailable ? (
                          <button
                            type="button"
                            disabled={startingTrial}
                            onClick={() => void handleStartTrial()}
                            className="inline-flex items-center gap-1 rounded-md bg-pf-win hover:bg-green-700 text-white text-[11px] font-semibold px-2.5 py-1.5 cursor-pointer disabled:opacity-50"
                          >
                            <Sparkles className="w-3 h-3" />
                            {startingTrial ? 'Activating...' : 'Start 14-Day Free Trial'}
                          </button>
                        ) : (
                          <a
                            href={BOT_STORE_URL}
                            target="_blank"
                            rel="noopener noreferrer"
                            onClick={(e) => handleExternalLinkClick(e, BOT_STORE_URL)}
                            className="inline-flex items-center gap-1 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-[11px] font-semibold px-2.5 py-1.5 transition"
                          >
                            Upgrade to Pro <ExternalLink className="w-3 h-3" />
                          </a>
                        )}
                      </div>
                    )}

                    {customOptions.length >= 3 && (
                      <button
                        type="button"
                        onClick={() => {
                          const eq = equalOddsForCount(customOptions.length);
                          const eqStr = eq > 0 ? `+${eq}` : String(eq);
                          setCustomOptions((prev) => prev.map((o) => ({ ...o, odds: eqStr })));
                        }}
                        className="inline-flex items-center gap-1 text-xs font-semibold px-2.5 py-1.5 rounded-md border border-secondary-300 dark:border-secondary-500/40 bg-secondary-100 dark:bg-secondary-500/20 text-secondary-800 dark:text-secondary-200 hover:opacity-90 cursor-pointer transition"
                      >
                        Equal Odds ({formatOdds(equalOddsForCount(customOptions.length))})
                      </button>
                    )}
                  </div>
                  {customOptions.length >= 3 && (
                    <span className="text-[11px] text-[var(--pf-muted)]">
                      edit any option&apos;s odds individually
                    </span>
                  )}
                </div>
              </div>
              <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3 pt-1">
                <div className="space-y-1.5 w-full sm:w-auto">
                  <label className="text-xs font-medium text-[var(--pf-muted)] flex items-center gap-1.5">
                    <Clock className="w-3.5 h-3.5 text-primary-400" />
                    Auto-Lock Betting (optional)
                  </label>
                  <div className="flex flex-wrap items-center gap-2">
                    <select
                      value={customAutoLockPreset}
                      onChange={(e) => {
                        const val = e.target.value;
                        setCustomAutoLockPreset(val);
                        if (val === 'datetime' && !customAutoLockDateTime) {
                          setCustomAutoLockDateTime(
                            formatLocalDateTimeInput(new Date(Date.now() + 24 * 3600 * 1000))
                          );
                        }
                      }}
                      className="pf-input px-2.5 py-2 text-sm w-full sm:w-56"
                    >
                      {CUSTOM_AUTO_LOCK_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                    {customAutoLockPreset === 'custom' && (
                      <input
                        type="number"
                        step="0.5"
                        min="0.1"
                        max="2160"
                        required
                        value={customAutoLockHours}
                        onChange={(e) => setCustomAutoLockHours(e.target.value)}
                        placeholder="Hours"
                        className="pf-input w-28 px-2.5 py-2 text-sm font-mono"
                      />
                    )}
                    {customAutoLockPreset === 'datetime' && (
                      <input
                        type="datetime-local"
                        required
                        value={customAutoLockDateTime}
                        min={formatLocalDateTimeInput(new Date(Date.now() + 5 * 60 * 1000))}
                        max={formatLocalDateTimeInput(new Date(Date.now() + 90 * 24 * 3600 * 1000))}
                        onChange={(e) => setCustomAutoLockDateTime(e.target.value)}
                        className="pf-input px-2.5 py-2 text-sm font-mono w-full sm:w-auto"
                      />
                    )}
                  </div>
                  {customAutoLockPreview && (
                    <p className="text-[11px] text-[var(--pf-muted)]">
                      Auto-locks <strong className="text-[var(--pf-text)]">{customAutoLockPreview}</strong> (early manual lock disabled; you can still resolve anytime).
                    </p>
                  )}
                </div>
                <button
                  type="submit"
                  className="w-full sm:w-auto justify-center shrink-0 inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2.5 cursor-pointer"
                >
                  <Plus className="w-4 h-4" /> {t('betting.createPost')}
                </button>
              </div>
            </form>
          )}
        </div>
      )}

      {/* Unified Sportsbook Header Card (Tabs + Context Filters) */}
      <div className="pf-card overflow-hidden">
        {/* Top Row: Underline Tabs + Compact Refresh */}
        <div className="flex items-center justify-between gap-2 border-b border-[var(--pf-border)] px-3 sm:px-4">
          <div className="flex items-center gap-1 sm:gap-2 min-w-0">
            <button
              type="button"
              onClick={() => setBoardView('board')}
              className={`inline-flex items-center gap-1.5 py-3 px-2 sm:px-3 border-b-2 -mb-px text-xs sm:text-sm font-bold transition cursor-pointer whitespace-nowrap ${
                boardView === 'board'
                  ? 'border-primary-500 text-primary-500'
                  : 'border-transparent text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Layers className="w-4 h-4 shrink-0" />
              <span>{t('betting.oddsBoard')}</span>
              <span
                className={`px-1.5 py-0.5 rounded-full text-[10px] font-mono font-bold ${
                  boardView === 'board'
                    ? 'bg-primary-500/15 text-primary-600 dark:text-primary-400'
                    : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)]'
                }`}
              >
                {openBetsCount}
              </span>
            </button>
            <button
              type="button"
              onClick={() => setBoardView('my-bets')}
              className={`inline-flex items-center gap-1.5 py-3 px-2 sm:px-3 border-b-2 -mb-px text-xs sm:text-sm font-bold transition cursor-pointer whitespace-nowrap ${
                boardView === 'my-bets'
                  ? 'border-primary-500 text-primary-500'
                  : 'border-transparent text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Ticket className="w-4 h-4 shrink-0" />
              <span>{t('betting.myBets')}</span>
              <span
                className={`px-1.5 py-0.5 rounded-full text-[10px] font-mono font-bold ${
                  boardView === 'my-bets'
                    ? 'bg-primary-500/15 text-primary-600 dark:text-primary-400'
                    : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)]'
                }`}
              >
                {myOpenTicketsCount}
              </span>
            </button>
          </div>

          <button
            type="button"
            onClick={() => {
              load(true);
              if (boardView === 'my-bets' || myBetsLoaded) loadMyBets(true);
            }}
            title="Refresh odds & tickets"
            className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 px-2.5 py-1.5 text-xs font-semibold text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer shrink-0"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshing || loading || myBetsLoading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">{t('betting.refresh')}</span>
          </button>
        </div>

        {/* Integrated Sub-Toolbar */}
        {boardView === 'board' ? (
          <div className="p-3 sm:px-4 bg-[var(--pf-card-alt)]/50 space-y-2.5">
            <div className="flex flex-col sm:flex-row sm:items-center gap-2.5">
              <div className="relative flex-1">
                <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  value={boardSearch}
                  onChange={(e) => setBoardSearch(e.target.value)}
                  placeholder={t('betting.searchPlaceholder')}
                  className="pf-input w-full pl-8 pr-3 py-2 text-xs sm:text-sm"
                />
              </div>
              <div className="grid grid-cols-2 sm:inline-flex rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 text-xs shrink-0">
                {([
                  ['open', `${t('betting.statusOpen')} (${openBetsCount})`],
                  ['locked', `${t('betting.statusLocked')} (${lockedBetsCount})`],
                  ['resolved', `${t('betting.statusResolved')} (${resolvedBetsCount})`],
                  ['all', t('betting.statusAll')],
                ] as Array<['open' | 'locked' | 'resolved' | 'all', string]>).map(([val, label]) => (
                  <button
                    key={val}
                    type="button"
                    onClick={() => setBoardStatus(val)}
                    className={`px-2.5 py-1.5 rounded-md font-semibold transition cursor-pointer text-center ${
                      boardStatus === val
                        ? 'bg-primary-500 text-white'
                        : val === 'locked' && lockedBetsCount > 0
                        ? 'text-amber-700 dark:text-amber-300 hover:bg-amber-500/10'
                        : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar text-[11px] py-0.5">
                {([
                  ['all', 'All Markets'],
                  ['nfl', `NFL${categoryCounts.nfl ? ` (${categoryCounts.nfl})` : ''}`],
                  ['nba', `NBA${categoryCounts.nba ? ` (${categoryCounts.nba})` : ''}`],
                  ['mlb', `MLB${categoryCounts.mlb ? ` (${categoryCounts.mlb})` : ''}`],
                  ['nhl', `NHL${categoryCounts.nhl ? ` (${categoryCounts.nhl})` : ''}`],
                  ['epl', `EPL${categoryCounts.epl ? ` (${categoryCounts.epl})` : ''}`],
                  ['mma', `UFC${categoryCounts.mma ? ` (${categoryCounts.mma})` : ''}`],
                  ['cfb', `CFB${categoryCounts.cfb ? ` (${categoryCounts.cfb})` : ''}`],
                  ['cbb', `CBB${categoryCounts.cbb ? ` (${categoryCounts.cbb})` : ''}`],
                  ['rating-ou', `Movie O/U${categoryCounts['rating-ou'] ? ` (${categoryCounts['rating-ou']})` : ''}`],
                  ['custom', `Custom${categoryCounts.custom ? ` (${categoryCounts.custom})` : ''}`],
                ] as Array<['all' | BetCategory, string]>)
                  .filter(([cat]) => cat === 'all' || cat === 'custom' || cat === 'rating-ou' || boardCategory === cat || categoryCounts[cat as BetCategory] > 0)
                  .map(([cat, label]) => (
                  <button
                    key={cat}
                    type="button"
                    onClick={() => setBoardCategory(cat)}
                    className={`px-2.5 py-1 rounded-full font-semibold border transition cursor-pointer whitespace-nowrap shrink-0 ${
                      boardCategory === cat
                        ? 'border-primary-500 bg-primary-500/15 text-primary-600 dark:text-primary-400'
                        : 'border-[var(--pf-border)] bg-[var(--pf-card)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <span className="hidden sm:inline text-[11px] text-[var(--pf-muted)] shrink-0">
                Showing {filteredBoardBets.length} bet{filteredBoardBets.length === 1 ? '' : 's'}
              </span>
            </div>
          </div>
        ) : (
          <div className="p-3 sm:px-4 bg-[var(--pf-card-alt)]/50 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
            <div className="grid grid-cols-3 sm:inline-flex rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 text-xs">
              {([
                ['open', `${t('betting.statusOpen')} (${myBetsCounts.open})`],
                ['settled', `${t('betting.statusSettled')} (${myBetsCounts.settled})`],
                ['all', `${t('betting.statusAll')} (${myBetsCounts.all})`],
              ] as Array<[TicketStatusFilter, string]>).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  onClick={() => setMyBetsStatus(val)}
                  className={`px-3 py-1.5 rounded-md font-semibold transition cursor-pointer text-center ${
                    myBetsStatus === val
                      ? 'bg-primary-500 text-white'
                      : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="grid grid-cols-3 sm:inline-flex rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 text-xs">
              {([
                ['all', t('betting.allTypes')],
                ['parlays', t('betting.parlays')],
                ['straight', t('betting.straight')],
              ] as Array<[TicketTypeFilter, string]>).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  onClick={() => setMyBetsType(val)}
                  className={`px-3 py-1.5 rounded-md font-semibold transition cursor-pointer text-center ${
                    myBetsType === val
                      ? 'bg-[var(--pf-card-alt)] text-[var(--pf-text)] shadow-2xs border border-[var(--pf-border)]'
                      : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>

      {boardView === 'my-bets' ? (
        <MyBetsPanel
          straightBets={myStraightBets}
          parlays={myParlays}
          loading={myBetsLoading}
          statusFilter={myBetsStatus}
          typeFilter={myBetsType}
          currency={currency}
          onJumpToBoard={() => setBoardView('board')}
        />
      ) : (
        <div
          className={`grid grid-cols-1 lg:grid-cols-12 gap-5 items-start ${
            slipLegs.length > 0 || slipReceipt ? 'pb-20 lg:pb-0' : ''
          }`}
        >
          {/* Left 8 cols: Sportsbook Odds Board */}
          <div className="lg:col-span-8 space-y-3.5">
            {!loading && boardStatus !== 'locked' && boardStatus !== 'all' && resolvableLockedBets.length > 0 && (
              <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center gap-2 text-amber-800 dark:text-amber-300 font-medium">
                  <Lock className="w-3.5 h-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                  <span>
                    {resolvableLockedBets.length} locked bet{resolvableLockedBets.length === 1 ? '' : 's'} awaiting your resolution.
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    setBoardStatus('locked');
                    setBoardCategory('all');
                    setBoardSearch('');
                  }}
                  className="px-2.5 py-1 rounded-md bg-amber-500/20 hover:bg-amber-500/30 text-amber-900 dark:text-amber-200 font-semibold transition cursor-pointer"
                >
                  Resolve Locked {resolvableLockedBets.length === 1 ? 'Bet' : 'Bets'}
                </button>
              </div>
            )}
            {loading ? (
              <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">Loading odds board...</div>
            ) : filteredBoardBets.length === 0 ? (
              <div className="pf-card p-10 text-center space-y-1.5">
                <div className="text-sm font-semibold">No matching bets</div>
                <div className="text-xs text-[var(--pf-muted)]">
                  {bets.length === 0
                    ? 'No bets have been created in this server yet.'
                    : 'Try clearing your search query or switching status/market filters.'}
                </div>
              </div>
            ) : (
              <div className="space-y-3">
                {filteredBoardBets.map((bet) => {
                  const isOpen = isBetOpen(bet);
                  const isLocked = isBetLocked(bet);
                  const cat = classifyBet(bet);
                  const isRatingOU = cat === 'rating-ou';
                  const isSports = cat !== 'custom' && cat !== 'rating-ou';
                  const showAdminResolve = canUserResolveBet(bet);
                  const selectedOption = slipMap.get(bet.id);

                  return (
                    <div
                      key={bet.id}
                      className={`pf-card p-4 space-y-3 transition ${
                        selectedOption ? 'border-primary-500/50' : ''
                      }`}
                    >
                      {/* Card Header */}
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span
                            className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                              isOpen
                                ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                                : bet.paid
                                ? 'bg-tertiary-700 text-tertiary-200'
                                : 'bg-amber-100 dark:bg-pf-heat/20 text-amber-800 dark:text-amber-300'
                            }`}
                          >
                            {isOpen ? t('betting.statusOpen') : bet.paid ? t('betting.statusResolved') : t('betting.statusLocked')}
                          </span>
                          {isRatingOU && (
                            <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-primary-500/15 text-primary-500 dark:text-primary-400">
                              Rating O/U
                            </span>
                          )}
                          {isSports && (
                            <span
                              className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                                cat === 'mma'
                                  ? 'bg-red-500/15 text-red-600 dark:text-red-400'
                                  : cat === 'epl'
                                  ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400'
                                  : cat === 'cbb'
                                  ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-400'
                                  : 'bg-blue-500/15 text-blue-600 dark:text-blue-400'
                              }`}
                            >
                              {sportDisplayLabel(cat)}
                            </span>
                          )}
                          {!isRatingOU && !isSports && (
                            <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                              Custom
                            </span>
                          )}
                          {getBetSides(bet).length >= 3 && (
                            <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-secondary-100 dark:bg-secondary-500/20 text-secondary-800 dark:text-secondary-200 border border-secondary-300 dark:border-secondary-500/40">
                              {getBetSides(bet).length} Options
                            </span>
                          )}
                        </div>
                        <span className="text-xs text-[var(--pf-muted)] font-mono shrink-0">#{bet.id}</span>
                      </div>

                      {/* Matchup / Bet Description */}
                      <h4 className="font-semibold text-sm sm:text-base whitespace-pre-line leading-snug">
                        {bet.description}
                      </h4>

                      {/* Clickable Sportsbook Odds Tiles */}
                      <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                        {getBetSides(bet).map((side) => {
                          const isPicked = selectedOption === side.optionNumber;
                          return (
                            <button
                              key={side.optionNumber}
                              type="button"
                              disabled={!isOpen}
                              onClick={() => handleToggleSlipPick(bet, side.optionNumber)}
                              className={`group text-left rounded-lg border p-3 transition flex items-center justify-between gap-3 ${
                                isOpen ? 'cursor-pointer' : 'cursor-default opacity-75'
                              } ${
                                isPicked
                                  ? 'border-primary-500 bg-primary-500/12 ring-1 ring-primary-500/40'
                                  : isOpen
                                  ? 'border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500/70 hover:bg-primary-500/5'
                                  : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                              }`}
                            >
                              <div className="min-w-0">
                                <div className="flex items-center gap-1.5">
                                  {isPicked && (
                                    <span className="w-4 h-4 rounded-full bg-primary-500 text-white inline-flex items-center justify-center shrink-0">
                                      <Check className="w-2.5 h-2.5 stroke-[3]" />
                                    </span>
                                  )}
                                  <span
                                    className={`text-xs sm:text-sm font-bold truncate ${
                                      isPicked ? 'text-primary-600 dark:text-primary-300' : 'text-[var(--pf-text)]'
                                    }`}
                                  >
                                    {side.label}
                                  </span>
                                </div>
                                <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                                  {side.betCount} wager{side.betCount === 1 ? '' : 's'}
                                  {isPicked ? ' • In Slip' : isOpen ? ' • Tap to pick' : ''}
                                </div>
                              </div>
                              <div
                                className={`shrink-0 px-2.5 py-1.5 rounded-md font-mono text-xs sm:text-sm font-bold ${
                                  isPicked
                                    ? 'bg-primary-500 text-white'
                                    : side.odds > 0
                                    ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 group-hover:bg-primary-500/15 group-hover:text-primary-500'
                                    : 'bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-text)] group-hover:border-primary-500/60 group-hover:text-primary-500'
                                }`}
                              >
                                {formatOdds(side.odds)}
                              </div>
                            </button>
                          );
                        })}
                      </div>

                      {/* Footer metadata: close time, existing user wagers, admin resolve */}
                      {(bet.closesAt && !bet.paid) || isLocked || bet.myEntries.length > 0 || showAdminResolve ? (
                        <div className="space-y-2 pt-1">
                          {((bet.closesAt && !bet.paid) || isLocked) && (
                            <div className="flex items-center gap-1.5 text-xs text-[var(--pf-muted)]">
                              {isSports ? (
                                isOpen && bet.closesAt ? (
                                  <>
                                    <Clock className="w-3.5 h-3.5 shrink-0" />
                                    <span>
                                      Closes at {SPORT_TABS.find((t) => t.key === cat)?.startNoun || 'start'}: {new Date(bet.closesAt).toLocaleString()} • Auto-resolves when final
                                    </span>
                                  </>
                                ) : (
                                  <>
                                    <Clock className="w-3.5 h-3.5 shrink-0" />
                                    <span>Game in progress — auto-resolves when final</span>
                                  </>
                                )
                              ) : isRatingOU ? (
                                isOpen && bet.closesAt ? (
                                  <>
                                    <Clock className="w-3.5 h-3.5 shrink-0" />
                                    <span>Betting closes: {new Date(bet.closesAt).toLocaleString()}</span>
                                  </>
                                ) : (
                                  <>
                                    <Clock className="w-3.5 h-3.5 shrink-0" />
                                    <span>Betting closed — awaiting resolution (auto-resolves on next wheel spin)</span>
                                  </>
                                )
                              ) : isOpen && bet.closesAt ? (
                                <>
                                  <Clock className="w-3.5 h-3.5 shrink-0" />
                                  <span>Auto-locks: {new Date(bet.closesAt).toLocaleString()}</span>
                                </>
                              ) : (
                                <>
                                  <Lock className="w-3.5 h-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                                  <span className="text-amber-700 dark:text-amber-300 font-medium">
                                    Betting locked — awaiting resolution
                                  </span>
                                </>
                              )}
                            </div>
                          )}

                          {bet.myEntries.length > 0 && (
                            <div className="text-xs text-primary-700 dark:text-primary-400 font-medium">
                              Your wager{bet.myEntries.length > 1 ? 's' : ''}:{' '}
                              {bet.myEntries
                                .map((e) => {
                                  const lbl =
                                    getBetSides(bet).find((s) => s.optionNumber === e.option)?.label ||
                                    `Option ${e.option}`;
                                  return `${formatCurrency(e.amount, currency)} on ${lbl}`;
                                })
                                .join(', ')}
                            </div>
                          )}

                          {showAdminResolve && (
                            <div className="pt-2 border-t border-[var(--pf-border)]">
                              {isRatingOU ? (
                                <div className="flex justify-end">
                                  <button
                                    onClick={() => handleAutoResolveRating(bet)}
                                    className={`inline-flex items-center gap-1.5 rounded-md border px-3 py-1.5 text-xs font-semibold cursor-pointer transition ${
                                      isLocked
                                        ? 'bg-primary-500 hover:bg-primary-600 text-white border-transparent'
                                        : 'border-[var(--pf-border)] hover:border-primary-500 text-primary-500 dark:text-primary-400'
                                    }`}
                                  >
                                    <CheckCircle2 className="w-3.5 h-3.5" /> Resolve Bet
                                  </button>
                                </div>
                              ) : (
                                <div className="space-y-2">
                                  {!bet.closesAt && isOpen && (
                                    <button
                                      type="button"
                                      disabled={lockingBetId === bet.id}
                                      onClick={() => handleLockBet(bet)}
                                      className="w-full inline-flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-md border border-amber-500/40 bg-amber-500/5 hover:bg-amber-500/15 text-xs font-semibold text-amber-700 dark:text-amber-300 cursor-pointer transition disabled:opacity-50"
                                    >
                                      <Lock className="w-3.5 h-3.5 shrink-0" />
                                      {lockingBetId === bet.id ? 'Locking...' : 'Lock Betting (Stop New Wagers)'}
                                    </button>
                                  )}
                                  {isLocked && (
                                    <div className="text-[11px] font-semibold text-[var(--pf-muted)]">
                                      Select winning option to resolve &amp; pay out:
                                    </div>
                                  )}
                                  {getBetSides(bet).length >= 3 ? (
                                    <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
                                      <select
                                        value={selectedResolveOptions[bet.id] || getBetSides(bet)[0].optionNumber}
                                        onChange={(e) =>
                                          setSelectedResolveOptions((prev) => ({
                                            ...prev,
                                            [bet.id]: Number(e.target.value),
                                          }))
                                        }
                                        className="pf-input flex-1 px-2.5 py-1.5 text-xs"
                                      >
                                        {getBetSides(bet).map((s) => (
                                          <option key={s.optionNumber} value={s.optionNumber}>
                                            {s.optionNumber}. {s.label} ({formatOdds(s.odds)})
                                          </option>
                                        ))}
                                      </select>
                                      <button
                                        type="button"
                                        onClick={() =>
                                          handleResolve(
                                            bet,
                                            selectedResolveOptions[bet.id] || getBetSides(bet)[0].optionNumber
                                          )
                                        }
                                        className={`inline-flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-md border text-xs cursor-pointer transition shrink-0 ${
                                          isLocked
                                            ? 'border-green-600/50 bg-green-100 dark:bg-green-500/15 hover:bg-green-200 dark:hover:bg-green-500/25 text-green-800 dark:text-green-300 font-semibold'
                                            : 'border-[var(--pf-border)] hover:border-green-500/50 text-[var(--pf-muted)] hover:text-green-700 dark:hover:text-green-400 font-semibold'
                                        }`}
                                      >
                                        <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                                        Resolve Winner
                                      </button>
                                    </div>
                                  ) : (
                                    <div className="grid grid-cols-2 gap-2">
                                      <button
                                        onClick={() => handleResolve(bet, 1)}
                                        title={`Resolve Winner: ${bet.option1}`}
                                        className={`min-w-0 inline-flex items-center justify-center gap-1.5 px-2.5 py-1.5 rounded-md border text-xs cursor-pointer transition ${
                                          isLocked
                                            ? 'border-green-500/40 bg-green-500/5 hover:bg-green-500/15 text-green-700 dark:text-green-400 font-semibold'
                                            : 'border-[var(--pf-border)] hover:border-green-500/50 text-[var(--pf-muted)] hover:text-green-600 dark:hover:text-green-400'
                                        }`}
                                      >
                                        <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                                        <span className="truncate">Win: {bet.option1}</span>
                                      </button>
                                      <button
                                        onClick={() => handleResolve(bet, 2)}
                                        title={`Resolve Winner: ${bet.option2}`}
                                        className={`min-w-0 inline-flex items-center justify-center gap-1.5 px-2.5 py-1.5 rounded-md border text-xs cursor-pointer transition ${
                                          isLocked
                                            ? 'border-green-500/40 bg-green-500/5 hover:bg-green-500/15 text-green-700 dark:text-green-400 font-semibold'
                                            : 'border-[var(--pf-border)] hover:border-green-500/50 text-[var(--pf-muted)] hover:text-green-600 dark:hover:text-green-400'
                                        }`}
                                      >
                                        <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                                        <span className="truncate">Win: {bet.option2}</span>
                                      </button>
                                    </div>
                                  )}
                                </div>
                              )}
                            </div>
                          )}
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          {/* Right 4 cols: Sticky Sportsbook Bet Slip (+ mobile floating bar) */}
          <div className="lg:col-span-4">
            <BetSlip
              legs={slipLegs}
              receipt={slipReceipt}
              userPoints={userPoints}
              submitting={slipSubmitting}
              currency={currency}
              onRemoveLeg={(betId) => setSlipLegs((prev) => prev.filter((l) => l.betId !== betId))}
              onClearAll={() => setSlipLegs([])}
              onDismissReceipt={() => setSlipReceipt(null)}
              onViewMyBets={() => {
                setMyBetsStatus('open');
                setBoardView('my-bets');
              }}
              onPlaceParlay={handlePlaceParlay}
              onPlaceStraightBets={handlePlaceStraightBets}
            />
          </div>
        </div>
      )}
    </div>
  );
};
