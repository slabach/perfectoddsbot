import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Clock,
  Coins,
  Crown,
  Flame,
  GitBranch,
  Layers,
  Loader2,
  Lock,
  Plus,
  RefreshCw,
  Shuffle,
  Sparkles,
  Trash2,
  Trophy,
  Users,
  Vote,
  X,
} from 'lucide-react';
import { apiFetch } from '../../api';
import { resolveImageUrl } from '../../discordActivity';
import { useTranslation } from '../../i18n';
import {
  BracketDetailDTO,
  BracketEntrantDTO,
  BracketMatchDTO,
  BracketSummaryDTO,
  GuildMemberOption,
  GuildOverview,
  GuildSettingsPayload,
  SportsBracketMatchLinePreview,
  SportsBracketSpecDTO,
  SportsBracketTemplateDTO,
  WatchlistList,
} from '../../types';
import { formatCurrency } from '../../utils/currency';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';

interface Props {
  guildId: string;
  isAdmin: boolean;
  overview: GuildOverview;
  routeBracketId?: number | null;
  onSelectedBracketChange?: (bracketId: number | null, historyMode: 'push' | 'replace') => void;
  onBalanceUpdated?: () => void;
  onOpenBetting?: () => void;
}

function safeBracketImageUrl(url?: string | null): string {
  const trimmed = (url || '').trim();
  if (!trimmed) return '';
  try {
    const u = new URL(trimmed);
    if (u.protocol !== 'http:' && u.protocol !== 'https:') {
      return '';
    }
    return resolveImageUrl(trimmed);
  } catch {
    return '';
  }
}

type WorkspaceTab = 'tree' | 'challenge';

interface DraftEntrant {
  key: string;
  name: string;
  discordId?: string;
}

function formatAmericanOdds(odds: number): string {
  if (!odds) return '—';
  return odds > 0 ? `+${odds}` : `${odds}`;
}

function formatCountdown(targetIso?: string | null): string | null {
  if (!targetIso) return null;
  const diffMs = new Date(targetIso).getTime() - Date.now();
  if (diffMs <= 0) return 'Closing soon';
  const totalMin = Math.floor(diffMs / 60000);
  const hours = Math.floor(totalMin / 60);
  const mins = totalMin % 60;
  if (hours >= 24) {
    const days = Math.floor(hours / 24);
    const remH = hours % 24;
    return `${days}d ${remH}h left`;
  }
  if (hours > 0) return `${hours}h ${mins}m left`;
  return `${Math.max(1, mins)}m left`;
}

function statusBadgeClass(status: string): string {
  switch (status) {
    case 'open':
      return 'bg-sky-100 text-sky-800 border-sky-300 dark:bg-sky-500/15 dark:text-sky-300 dark:border-sky-500/30';
    case 'active':
      return 'bg-emerald-100 text-emerald-800 border-emerald-300 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30';
    case 'completed':
      return 'bg-amber-100 text-amber-900 border-amber-300 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-500/30';
    case 'cancelled':
      return 'bg-slate-200 text-slate-700 border-slate-300 dark:bg-slate-500/20 dark:text-slate-300 dark:border-slate-500/30';
    default:
      return 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]';
  }
}

export const BracketsTab: React.FC<Props> = ({
  guildId,
  isAdmin,
  overview,
  routeBracketId,
  onSelectedBracketChange,
  onBalanceUpdated,
  onOpenBetting,
}) => {
  const { t } = useTranslation();
  const toast = useToast();
  const confirmDialog = useConfirm();

  const isPro = Boolean(overview.guild.premiumEnabled);
  const hasWatchlist = Boolean(overview.guild.watchlistExpansion);
  const maxEntrantsAllowed = isPro ? 32 : 8;

  const [brackets, setBrackets] = useState<BracketSummaryDTO[]>([]);
  const [selectedBracketId, setSelectedBracketId] = useState<number | null>(null);
  const [detail, setDetail] = useState<BracketDetailDTO | null>(null);
  const [loadingList, setLoadingList] = useState(true);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [workspaceTab, setWorkspaceTab] = useState<WorkspaceTab>('tree');
  const [mobileRoundFilter, setMobileRoundFilter] = useState<number | 'all'>('all');
  const [regionFilter, setRegionFilter] = useState<string>('all');

  // Create modal state
  const [showCreateModal, setShowCreateModal] = useState(false);
  const [channels, setChannels] = useState<Array<{ id: string; name: string }>>([]);
  const [members, setMembers] = useState<GuildMemberOption[]>([]);
  const [lists, setLists] = useState<WatchlistList[]>([]);
  const [sportsSpecs, setSportsSpecs] = useState<SportsBracketSpecDTO[]>([]);
  const [sportsTemplates, setSportsTemplates] = useState<SportsBracketTemplateDTO[]>([]);
  const [selectedTemplateKey, setSelectedTemplateKey] = useState<string>('');
  const [refreshingSportsTemplates, setRefreshingSportsTemplates] = useState(false);
  const [loadingCreateMeta, setLoadingCreateMeta] = useState(false);

  const [createTitle, setCreateTitle] = useState('');
  const [createDesc, setCreateDesc] = useState('');
  const [createMode, setCreateMode] = useState<'showdown' | 'player' | 'sports'>('showdown');
  const [createSource, setCreateSource] = useState<'manual' | 'watchlist'>('manual');
  const [createSeedMethod, setCreateSeedMethod] = useState<'random' | 'manual'>('random');
  const [createChannelId, setCreateChannelId] = useState('');
  const [createDurationMins, setCreateDurationMins] = useState<number>(1440);
  const [createTiebreak, setCreateTiebreak] = useState<'higher_seed' | 'coin_flip'>('higher_seed');
  const [createChallengeEnabled, setCreateChallengeEnabled] = useState(false);
  const [createChallengeFee, setCreateChallengeFee] = useState('0');
  const [createChallengePrize, setCreateChallengePrize] = useState('250');

  const [draftEntrants, setDraftEntrants] = useState<DraftEntrant[]>([]);
  const [newEntrantName, setNewEntrantName] = useState('');
  const [selectedMemberId, setSelectedMemberId] = useState('');
  const [watchlistListId, setWatchlistListId] = useState<number>(0);
  const [watchlistLimit, setWatchlistLimit] = useState<number>(8);
  const [watchlistSort, setWatchlistSort] = useState<'random' | 'rating'>('random');

  // Matchup Bet Modal state
  const [betModalMatch, setBetModalMatch] = useState<BracketMatchDTO | null>(null);
  const [betOdds1, setBetOdds1] = useState('-110');
  const [betOdds2, setBetOdds2] = useState('-110');
  const [roundBetPreset, setRoundBetPreset] = useState<'equal' | 'seed'>('equal');
  const [sportsRoundBetType, setSportsRoundBetType] = useState<'spread' | 'moneyline'>('spread');
  const [sportsLinePreview, setSportsLinePreview] = useState<SportsBracketMatchLinePreview | null>(
    null
  );
  const [loadingSportsLines, setLoadingSportsLines] = useState(false);

  // Futures Bet Modal state (Pro)
  const [showFuturesModal, setShowFuturesModal] = useState(false);
  const [futuresPreset, setFuturesPreset] = useState<'equal' | 'seed_weighted' | 'custom'>('seed_weighted');
  const [futuresOddsMap, setFuturesOddsMap] = useState<Record<number, string>>({});

  // Bracket Challenge Picks state
  const [challengePicks, setChallengePicks] = useState<Record<string, number>>({});
  const [loadedGuildId, setLoadedGuildId] = useState<string | null>(null);
  const detailReqIdRef = useRef(0);
  const listReqIdRef = useRef(0);
  const routeBracketIdRef = useRef<number | null>(routeBracketId ?? null);
  routeBracketIdRef.current = routeBracketId ?? null;
  const onSelectedBracketChangeRef = useRef(onSelectedBracketChange);
  onSelectedBracketChangeRef.current = onSelectedBracketChange;

  const loadList = useCallback(
    async (preferredId?: number | null) => {
      const reqId = ++listReqIdRef.current;
      setLoadingList(true);
      try {
        const res = await apiFetch<{ brackets: BracketSummaryDTO[] }>(
          `/api/guilds/${guildId}/brackets`
        );
        if (reqId !== listReqIdRef.current) return;
        const rows = res.brackets || [];
        setBrackets(rows);
        setLoadedGuildId(guildId);
        let resolved: number | null = null;
        if (preferredId && rows.some((b) => b.id === preferredId)) {
          resolved = preferredId;
        } else {
          const activeOrOpen = rows.find((b) => b.status === 'active' || b.status === 'open');
          resolved = activeOrOpen ? activeOrOpen.id : rows[0]?.id ?? null;
        }
        setSelectedBracketId(resolved);
        onSelectedBracketChangeRef.current?.(resolved, 'replace');
      } catch (err: any) {
        if (reqId !== listReqIdRef.current) return;
        toast.error(err?.message || 'Failed to load brackets');
      } finally {
        if (reqId === listReqIdRef.current) {
          setLoadingList(false);
        }
      }
    },
    [guildId, toast]
  );

  const loadDetail = useCallback(
    async (bracketId: number) => {
      const reqId = ++detailReqIdRef.current;
      setLoadingDetail(true);
      try {
        const res = await apiFetch<BracketDetailDTO>(
          `/api/guilds/${guildId}/brackets/${bracketId}`
        );
        if (reqId !== detailReqIdRef.current) return;
        setDetail(res);
      } catch (err: any) {
        if (reqId !== detailReqIdRef.current) return;
        toast.error(err?.message || 'Failed to load bracket details');
      } finally {
        if (reqId === detailReqIdRef.current) {
          setLoadingDetail(false);
        }
      }
    },
    [guildId, toast]
  );

  useEffect(() => {
    detailReqIdRef.current++;
    setLoadedGuildId(null);
    setBrackets([]);
    setSelectedBracketId(null);
    setDetail(null);
    setMobileRoundFilter('all');
    setRegionFilter('all');
    loadList(routeBracketIdRef.current);
  }, [guildId, loadList]);

  useEffect(() => {
    if (loadingList || loadedGuildId !== guildId || routeBracketId === undefined) return;
    if (routeBracketId === selectedBracketId) return;
    if (routeBracketId && brackets.some((b) => b.id === routeBracketId)) {
      setSelectedBracketId(routeBracketId);
      setMobileRoundFilter('all');
      return;
    }
    if (routeBracketId === null && brackets.length > 0) {
      const activeOrOpen = brackets.find((b) => b.status === 'active' || b.status === 'open');
      const defaultId = activeOrOpen ? activeOrOpen.id : brackets[0].id;
      setSelectedBracketId(defaultId);
      onSelectedBracketChangeRef.current?.(defaultId, 'replace');
      return;
    }
    if (routeBracketId && !brackets.some((b) => b.id === routeBracketId)) {
      onSelectedBracketChangeRef.current?.(selectedBracketId, 'replace');
    }
  }, [guildId, loadedGuildId, routeBracketId, loadingList, brackets, selectedBracketId]);

  useEffect(() => {
    if (selectedBracketId) {
      loadDetail(selectedBracketId);
    } else {
      detailReqIdRef.current++;
      setDetail(null);
    }
  }, [selectedBracketId, loadDetail]);

  // Sync user's saved challenge picks & round/region filters when switching brackets
  useEffect(() => {
    if (detail?.myChallengeEntry?.picks) {
      const normalized: Record<string, number> = {};
      for (const [k, v] of Object.entries(detail.myChallengeEntry.picks)) {
        normalized[k] = Number(v);
      }
      setChallengePicks(normalized);
    } else {
      setChallengePicks({});
    }
    setMobileRoundFilter('all');
    if (detail?.bracket.hasRegions) {
      setRegionFilter('East');
    } else {
      setRegionFilter('all');
    }
  }, [detail?.bracket.id, detail?.bracket.hasRegions, detail?.myChallengeEntry]);

  const openCreateModal = async () => {
    setShowCreateModal(true);
    setLoadingCreateMeta(true);
    try {
      const promises: [
        Promise<GuildSettingsPayload>,
        Promise<{ members: GuildMemberOption[] }>,
        Promise<{ lists: WatchlistList[] } | null>,
        Promise<{ specs: SportsBracketSpecDTO[]; templates: SportsBracketTemplateDTO[] } | null>,
      ] = [
        apiFetch<GuildSettingsPayload>(`/api/guilds/${guildId}/settings`),
        apiFetch<{ members: GuildMemberOption[] }>(`/api/guilds/${guildId}/members`),
        hasWatchlist
          ? apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`).catch(() => null)
          : Promise.resolve(null),
        apiFetch<{ specs: SportsBracketSpecDTO[]; templates: SportsBracketTemplateDTO[] }>(
          `/api/guilds/${guildId}/brackets/sports-templates`
        ).catch(() => null),
      ];
      const [settingsRes, membersRes, listsRes, sportsRes] = await Promise.all(promises);
      const chs = settingsRes?.channels || [];
      setChannels(chs);
      if (!createChannelId) {
        const defaultCh =
          settingsRes?.settings?.betChannelId ||
          settingsRes?.settings?.watchlistChannelId ||
          chs[0]?.id ||
          '';
        setCreateChannelId(defaultCh);
      }
      setMembers(membersRes?.members || []);
      const fetchedLists = listsRes?.lists || [];
      setLists(fetchedLists);
      if (fetchedLists.length > 0 && watchlistListId === 0) {
        setWatchlistListId(fetchedLists[0].ID);
      }
      setSportsSpecs(sportsRes?.specs || []);
      const tmpls = sportsRes?.templates || [];
      setSportsTemplates(tmpls);
      if (tmpls.length > 0 && !selectedTemplateKey) {
        setSelectedTemplateKey(tmpls[0].templateKey);
      }
    } catch (err: any) {
      toast.error(err?.message || 'Failed to load server options');
    } finally {
      setLoadingCreateMeta(false);
    }
  };

  const handleRefreshSportsTemplates = async () => {
    if (!isPro) return;
    setRefreshingSportsTemplates(true);
    try {
      const sportsRes = await apiFetch<{
        specs: SportsBracketSpecDTO[];
        templates: SportsBracketTemplateDTO[];
        syncErrors?: string[];
      }>(`/api/guilds/${guildId}/brackets/sports-templates?refresh=1`);
      setSportsSpecs(sportsRes?.specs || []);
      const tmpls = sportsRes?.templates || [];
      setSportsTemplates(tmpls);
      if (tmpls.length > 0) {
        setSelectedTemplateKey(tmpls[0].templateKey);
        toast.success(`Synced ${tmpls.length} official tournament${tmpls.length === 1 ? '' : 's'}`);
      } else if (sportsRes?.syncErrors && sportsRes.syncErrors.length > 0) {
        toast.error(sportsRes.syncErrors[0]);
      } else {
        toast.info('No active ESPN postseason bracket fields are published right now');
      }
    } catch (err: any) {
      toast.error(err?.message || 'Failed to check ESPN');
    } finally {
      setRefreshingSportsTemplates(false);
    }
  };

  const entrantMap = useMemo(() => {
    const m = new Map<number, BracketEntrantDTO>();
    for (const e of detail?.entrants || []) {
      m.set(e.id, e);
    }
    return m;
  }, [detail?.entrants]);

  const matchesByRound = useMemo(() => {
    const grouped = new Map<number, BracketMatchDTO[]>();
    for (const m of detail?.matches || []) {
      const list = grouped.get(m.round) || [];
      list.push(m);
      grouped.set(m.round, list);
    }
    return Array.from(grouped.entries()).sort((a, b) => a[0] - b[0]);
  }, [detail?.matches]);

  const aliveEntrants = useMemo(
    () => (detail?.entrants || []).filter((e) => !e.eliminatedRound),
    [detail?.entrants]
  );

  // Compute expected feeder entrants for each match during Challenge Pick building
  const challengeFeeders = useMemo(() => {
    const result: Record<string, [BracketEntrantDTO | null, BracketEntrantDTO | null]> = {};
    if (!detail) return result;

    const getMatchWinner = (round: number, matchNum: number): BracketEntrantDTO | null => {
      const m = detail.matches.find((x) => x.round === round && x.matchNumber === matchNum);
      if (!m) return null;
      if (m.status === 'bye' && m.winnerId) {
        return entrantMap.get(m.winnerId) || null;
      }
      const pickedId = challengePicks[`R${round}M${matchNum}`];
      if (pickedId) return entrantMap.get(pickedId) || null;
      return null;
    };

    for (const m of detail.matches) {
      const key = `R${m.round}M${m.matchNumber}`;
      if (m.round === 1) {
        result[key] = [
          m.entrant1Id ? entrantMap.get(m.entrant1Id) || null : null,
          m.entrant2Id ? entrantMap.get(m.entrant2Id) || null : null,
        ];
      } else {
        const left = getMatchWinner(m.round - 1, m.matchNumber * 2 - 1);
        const right = getMatchWinner(m.round - 1, m.matchNumber * 2);
        result[key] = [left, right];
      }
    }
    return result;
  }, [detail, entrantMap, challengePicks]);

  const requiredChallengeKeys = useMemo(() => {
    if (!detail) return [] as string[];
    return detail.matches
      .filter((m) => m.status !== 'bye')
      .map((m) => `R${m.round}M${m.matchNumber}`);
  }, [detail]);

  const handleSelectChallengePick = (round: number, matchNumber: number, entrantId: number) => {
    if (!detail || detail.challengeLocked) return;
    setChallengePicks((prev) => {
      const next = { ...prev, [`R${round}M${matchNumber}`]: entrantId };
      // Prune downstream picks that no longer have valid feeders
      for (let r = round + 1; r <= detail.bracket.totalRounds; r++) {
        const roundMatches = detail.matches.filter((m) => m.round === r);
        for (const rm of roundMatches) {
          const key = `R${rm.round}M${rm.matchNumber}`;
          const prevPick = next[key];
          if (!prevPick) continue;

          const getProjectedWinner = (rr: number, mn: number): number | null => {
            const fm = detail.matches.find((x) => x.round === rr && x.matchNumber === mn);
            if (!fm) return null;
            if (fm.status === 'bye') return fm.winnerId ?? null;
            return next[`R${rr}M${mn}`] ?? null;
          };

          const left = getProjectedWinner(r - 1, rm.matchNumber * 2 - 1);
          const right = getProjectedWinner(r - 1, rm.matchNumber * 2);
          if (prevPick !== left && prevPick !== right) {
            delete next[key];
          }
        }
      }
      return next;
    });
  };

  const applyDetailUpdate = (updated: BracketDetailDTO) => {
    setDetail(updated);
    setBrackets((prev) => {
      const exists = prev.some((b) => b.id === updated.bracket.id);
      if (!exists) return [updated.bracket, ...prev];
      return prev.map((b) => (b.id === updated.bracket.id ? updated.bracket : b));
    });
    onBalanceUpdated?.();
  };

  const handleAddTextEntrant = () => {
    const trimmed = newEntrantName.trim();
    if (!trimmed) return;
    if (draftEntrants.length >= maxEntrantsAllowed) {
      toast.warning(`Maximum ${maxEntrantsAllowed} entrants on your current plan`);
      return;
    }
    if (draftEntrants.some((e) => e.name.toLowerCase() === trimmed.toLowerCase())) {
      toast.warning('That entrant is already in the list');
      return;
    }
    setDraftEntrants((prev) => [
      ...prev,
      { key: `t-${Date.now()}-${Math.random()}`, name: trimmed },
    ]);
    setNewEntrantName('');
  };

  const handleAddMemberEntrant = () => {
    if (!selectedMemberId) return;
    const member = members.find((m) => m.discordId === selectedMemberId);
    if (!member) return;
    if (draftEntrants.length >= maxEntrantsAllowed) {
      toast.warning(`Maximum ${maxEntrantsAllowed} entrants on your current plan`);
      return;
    }
    if (draftEntrants.some((e) => e.discordId === member.discordId || e.name.toLowerCase() === member.username.toLowerCase())) {
      toast.warning('Member already added');
      return;
    }
    setDraftEntrants((prev) => [
      ...prev,
      {
        key: `m-${member.discordId}`,
        name: member.username,
        discordId: member.discordId,
      },
    ]);
    setSelectedMemberId('');
  };

  const handleMoveDraftEntrant = (idx: number, dir: -1 | 1) => {
    const target = idx + dir;
    if (target < 0 || target >= draftEntrants.length) return;
    setDraftEntrants((prev) => {
      const copy = [...prev];
      const [item] = copy.splice(idx, 1);
      copy.splice(target, 0, item);
      return copy;
    });
  };

  const filteredRegionRounds = useMemo(() => {
    const base = matchesByRound.map(([r, list]) => {
      if (!detail?.bracket.hasRegions || regionFilter === 'all') {
        return [r, list] as [number, BracketMatchDTO[]];
      }
      if (regionFilter === 'Final Four') {
        return [r, r >= 5 ? list : []] as [number, BracketMatchDTO[]];
      }
      return [r, r <= 4 ? list.filter((m) => m.region === regionFilter) : []] as [
        number,
        BracketMatchDTO[],
      ];
    });
    return base.filter(([, list]) => list.length > 0);
  }, [matchesByRound, detail?.bracket.hasRegions, regionFilter]);

  const handleCreateBracket = async (e: React.FormEvent) => {
    e.preventDefault();
    if (createMode === 'sports') {
      const selectedTmpl = sportsTemplates.find((tm) => tm.templateKey === selectedTemplateKey);
      if (!selectedTmpl) {
        toast.error('No synced sports tournament template is selected');
        return;
      }
      setBusyAction('create');
      try {
        const created = await apiFetch<BracketDetailDTO>(`/api/guilds/${guildId}/brackets/sports`, {
          method: 'POST',
          body: JSON.stringify({
            templateId: selectedTmpl.id,
            title: createTitle.trim(),
            channelId: createChannelId,
            challengeEntryFee: Math.max(0, Number(createChallengeFee) || 0),
            challengePrize: Math.max(0, Number(createChallengePrize) || 0),
          }),
        });
        setShowCreateModal(false);
        setCreateTitle('');
        setCreateDesc('');
        setSelectedBracketId(created.bracket.id);
        onSelectedBracketChangeRef.current?.(created.bracket.id, 'push');
        applyDetailUpdate(created);
        toast.success(`Launched "${created.bracket.title}"`);
      } catch (err: any) {
        toast.error(err?.message || 'Failed to launch sports bracket');
      } finally {
        setBusyAction(null);
      }
      return;
    }
    if (!createTitle.trim()) {
      toast.error('Please enter a bracket title');
      return;
    }
    if (createSource === 'manual' && draftEntrants.length < 4) {
      toast.error('Add at least 4 entrants to create a bracket');
      return;
    }
    if (createSource === 'watchlist' && !watchlistListId) {
      toast.error('Select a watchlist to import from');
      return;
    }

    setBusyAction('create');
    try {
      const payload = {
        title: createTitle.trim(),
        description: createDesc.trim(),
        mode: createMode,
        seedMethod: createSource === 'watchlist' ? 'watchlist' : createSeedMethod,
        channelId: createChannelId,
        roundDurationMinutes: createMode === 'showdown' ? createDurationMins : 0,
        tiebreakMode: createMode === 'showdown' ? createTiebreak : 'higher_seed',
        challengeEnabled: isPro && createChallengeEnabled,
        challengeEntryFee: isPro && createChallengeEnabled ? Math.max(0, Number(createChallengeFee) || 0) : 0,
        challengePrize: isPro && createChallengeEnabled ? Math.max(0, Number(createChallengePrize) || 0) : 0,
        entrants:
          createSource === 'manual'
            ? draftEntrants.map((d) => ({ name: d.name, discordId: d.discordId }))
            : [],
        watchlistListId: createSource === 'watchlist' ? watchlistListId : 0,
        watchlistLimit: createSource === 'watchlist' ? watchlistLimit : 0,
        watchlistSort: createSource === 'watchlist' ? watchlistSort : 'random',
      };
      const created = await apiFetch<BracketDetailDTO>(`/api/guilds/${guildId}/brackets`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setShowCreateModal(false);
      setCreateTitle('');
      setCreateDesc('');
      setDraftEntrants([]);
      setCreateChallengeEnabled(false);
      setSelectedBracketId(created.bracket.id);
      onSelectedBracketChangeRef.current?.(created.bracket.id, 'push');
      applyDetailUpdate(created);
      toast.success(`Created "${created.bracket.title}"`);
    } catch (err: any) {
      toast.error(err?.message || 'Failed to create bracket');
    } finally {
      setBusyAction(null);
    }
  };

  const handleStartRound1 = async () => {
    if (!detail) return;
    setBusyAction('start');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/start`,
        { method: 'POST', body: JSON.stringify({}) }
      );
      applyDetailUpdate(updated);
      toast.success('Round 1 started!');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to start Round 1');
    } finally {
      setBusyAction(null);
    }
  };

  const handleVoteMatch = async (matchId: number, choice: 1 | 2) => {
    if (!detail) return;
    setBusyAction(`vote-${matchId}`);
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/matches/${matchId}/vote`,
        { method: 'POST', body: JSON.stringify({ choice }) }
      );
      applyDetailUpdate(updated);
    } catch (err: any) {
      toast.error(err?.message || 'Failed to cast vote');
    } finally {
      setBusyAction(null);
    }
  };

  const handleAdvanceWinner = async (matchId: number, winnerEntrantId: number, label: string) => {
    if (!detail) return;
    setBusyAction(`advance-${matchId}`);
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/matches/${matchId}/advance`,
        { method: 'POST', body: JSON.stringify({ winnerEntrantId }) }
      );
      applyDetailUpdate(updated);
      toast.success(`Advanced ${label}`);
    } catch (err: any) {
      toast.error(err?.message || 'Failed to advance winner');
    } finally {
      setBusyAction(null);
    }
  };

  const handleCloseRound = async () => {
    if (!detail) return;
    const confirmed = await confirmDialog({
      title: 'Close Current Round?',
      message:
        'All open Showdown matchups in the current round will be tallied immediately and winners will advance.',
      confirmLabel: 'Close Round',
      tone: 'primary',
    });
    if (!confirmed) return;

    setBusyAction('close-round');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/close-round`,
        { method: 'POST', body: JSON.stringify({}) }
      );
      applyDetailUpdate(updated);
      toast.success('Round closed and winners advanced');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to close round');
    } finally {
      setBusyAction(null);
    }
  };

  const handleOpenRoundBets = async () => {
    if (!detail) return;
    const targetRound = Math.max(1, detail.bracket.currentRound);
    setBusyAction('open-round-bets');
    try {
      const res = await apiFetch<{ opened: number; detail: BracketDetailDTO }>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/rounds/${targetRound}/bets`,
        {
          method: 'POST',
          body: JSON.stringify(
            detail.bracket.mode === 'sports'
              ? { betType: sportsRoundBetType }
              : { oddsPreset: roundBetPreset }
          ),
        }
      );
      applyDetailUpdate(res.detail);
      toast.success(`Opened ${res.opened} matchup bet${res.opened === 1 ? '' : 's'}`);
    } catch (err: any) {
      toast.error(err?.message || 'Failed to open round bets');
    } finally {
      setBusyAction(null);
    }
  };

  const openMatchBetModal = async (match: BracketMatchDTO) => {
    setBetModalMatch(match);
    if (detail?.bracket.mode === 'sports') {
      setSportsLinePreview(null);
      setLoadingSportsLines(true);
      try {
        const preview = await apiFetch<SportsBracketMatchLinePreview>(
          `/api/guilds/${guildId}/brackets/${detail.bracket.id}/matches/${match.id}/sports-lines`
        );
        setSportsLinePreview(preview);
      } catch (err: any) {
        setSportsLinePreview({
          available: false,
          sport: detail.bracket.sportKey || '',
          gameId: match.externalGameId || '',
          hasSpread: false,
          hasMoneyline: false,
          reason: err?.message || 'Failed to load betting lines',
        });
      } finally {
        setLoadingSportsLines(false);
      }
      return;
    }
    setBetOdds1('-110');
    setBetOdds2('-110');
  };

  const handlePostSportsMatchBet = async (betType: 'spread' | 'moneyline' | 'both') => {
    if (!detail || !betModalMatch) return;
    setBusyAction('open-match-bet');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/matches/${betModalMatch.id}/bet`,
        {
          method: 'POST',
          body: JSON.stringify({ betType }),
        }
      );
      applyDetailUpdate(updated);
      setBetModalMatch(null);
      toast.success('Bet posted to Betting channel');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to post matchup bet');
    } finally {
      setBusyAction(null);
    }
  };

  const handleConfirmMatchBet = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !betModalMatch) return;
    const o1 = parseInt(betOdds1, 10);
    const o2 = parseInt(betOdds2, 10);
    if (!o1 || !o2 || (o1 > -100 && o1 < 100) || (o2 > -100 && o2 < 100)) {
      toast.error('Use valid American odds (<= -100 or >= +100)');
      return;
    }

    setBusyAction('open-match-bet');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/matches/${betModalMatch.id}/bet`,
        {
          method: 'POST',
          body: JSON.stringify({ odds1: o1, odds2: o2, oddsPreset: 'custom' }),
        }
      );
      applyDetailUpdate(updated);
      setBetModalMatch(null);
      toast.success('Matchup bet opened');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to open matchup bet');
    } finally {
      setBusyAction(null);
    }
  };

  const openFuturesBetModal = () => {
    if (!detail) return;
    const preset: 'equal' | 'seed_weighted' = 'seed_weighted';
    const source = detail.suggestedSeedOdds || {};
    const initial: Record<number, string> = {};
    for (const e of aliveEntrants) {
      initial[e.id] = String(source[String(e.id)] ?? 200);
    }
    setFuturesPreset(preset);
    setFuturesOddsMap(initial);
    setShowFuturesModal(true);
  };

  const applyFuturesPreset = (preset: 'equal' | 'seed_weighted') => {
    if (!detail) return;
    const source = preset === 'equal' ? detail.suggestedEqualOdds : detail.suggestedSeedOdds;
    const next: Record<number, string> = {};
    for (const e of aliveEntrants) {
      next[e.id] = String(source?.[String(e.id)] ?? 200);
    }
    setFuturesPreset(preset);
    setFuturesOddsMap(next);
  };

  const handleSubmitFutures = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail) return;
    const customOdds: Record<number, number> = {};
    for (const ent of aliveEntrants) {
      const val = parseInt(futuresOddsMap[ent.id] || '', 10);
      if (!val || (val > -100 && val < 100)) {
        toast.error(`Invalid American odds for ${ent.name}`);
        return;
      }
      customOdds[ent.id] = val;
    }

    setBusyAction('open-futures');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/futures`,
        {
          method: 'POST',
          body: JSON.stringify({ oddsPreset: futuresPreset, customOdds }),
        }
      );
      applyDetailUpdate(updated);
      setShowFuturesModal(false);
      toast.success('Championship Futures bet opened!');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to open Futures bet');
    } finally {
      setBusyAction(null);
    }
  };

  const handleSubmitChallenge = async () => {
    if (!detail) return;
    const missing = requiredChallengeKeys.filter((k) => !challengePicks[k]);
    if (missing.length > 0) {
      toast.warning(`Pick a winner for every matchup first (${missing.length} remaining)`);
      return;
    }

    setBusyAction('challenge-submit');
    try {
      const updated = await apiFetch<BracketDetailDTO>(
        `/api/guilds/${guildId}/brackets/${detail.bracket.id}/challenge`,
        { method: 'POST', body: JSON.stringify({ picks: challengePicks }) }
      );
      applyDetailUpdate(updated);
      toast.success('Bracket Challenge picks saved!');
    } catch (err: any) {
      toast.error(err?.message || 'Failed to save challenge picks');
    } finally {
      setBusyAction(null);
    }
  };

  const handleDeleteBracket = async () => {
    if (!detail) return;
    const isActive = detail.bracket.status === 'active' || detail.bracket.status === 'open';
    const confirmed = await confirmDialog({
      title: isActive ? 'Cancel / Delete Bracket?' : 'Delete Bracket?',
      message: isActive
        ? `This will refund any Bracket Challenge entry fees for "${detail.bracket.title}" and remove the bracket.`
        : `Permanently delete "${detail.bracket.title}" from the bracket list?`,
      confirmLabel: t('brackets.cancelDelete'),
      tone: 'danger',
    });
    if (!confirmed) return;

    setBusyAction('delete');
    try {
      await apiFetch(`/api/guilds/${guildId}/brackets/${detail.bracket.id}`, {
        method: 'DELETE',
      });
      toast.success('Bracket removed');
      setDetail(null);
      setSelectedBracketId(null);
      await loadList(null);
      onBalanceUpdated?.();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to delete bracket');
    } finally {
      setBusyAction(null);
    }
  };

  const roundCountdown = formatCountdown(detail?.bracket.currentRoundEndsAt);

  return (
    <div className="space-y-4">
      {/* Page Header */}
      <div className="pf-card p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <GitBranch className="w-5 h-5 text-primary-500 shrink-0" />
            <h2 className="pf-display text-lg font-bold">{t('brackets.title')}</h2>
          </div>
          <p className="text-xs text-[var(--pf-muted)] mt-0.5">{t('brackets.subtitle')}</p>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          {isAdmin && (
            <button
              type="button"
              onClick={openCreateModal}
              className="px-3.5 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition inline-flex items-center gap-1.5 shadow-sm whitespace-nowrap cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" />
              {t('brackets.newBracket')}
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              loadList(selectedBracketId);
              if (selectedBracketId) loadDetail(selectedBracketId);
            }}
            title="Refresh Brackets"
            className="p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
          >
            <RefreshCw className={`w-4 h-4 ${loadingList || loadingDetail ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Bracket Selector Strip */}
      {loadingList ? (
        <div className="pf-card p-8 flex items-center justify-center gap-2 text-[var(--pf-muted)]">
          <Loader2 className="w-5 h-5 animate-spin text-primary-500" />
          <span>Loading brackets...</span>
        </div>
      ) : brackets.length === 0 ? (
        <div className="pf-card p-10 text-center space-y-3">
          <div className="w-12 h-12 mx-auto rounded-2xl bg-primary-500/10 text-primary-500 flex items-center justify-center">
            <Trophy className="w-6 h-6" />
          </div>
          <h3 className="font-semibold text-lg">{t('brackets.title')}</h3>
          <p className="text-sm text-[var(--pf-muted)] max-w-md mx-auto">{t('brackets.empty')}</p>
          {isAdmin && (
            <button
              type="button"
              onClick={openCreateModal}
              className="mt-2 px-4 py-2 rounded-xl bg-primary-500 hover:bg-primary-600 text-white text-sm font-semibold inline-flex items-center gap-1.5"
            >
              <Plus className="w-4 h-4" />
              {t('brackets.newBracket')}
            </button>
          )}
        </div>
      ) : (
        <>
          <div className="flex items-stretch gap-2 overflow-x-auto no-scrollbar -mx-4 px-4 sm:-mx-6 sm:px-6 pb-0.5">
            {brackets.map((b) => {
              const selected = b.id === selectedBracketId;
              const statusLabel =
                b.status === 'open'
                  ? t('brackets.statusOpen')
                  : b.status === 'active'
                  ? t('brackets.statusActive')
                  : b.status === 'completed'
                  ? t('brackets.statusCompleted')
                  : t('brackets.statusCancelled');
              return (
                <button
                  key={b.id}
                  type="button"
                  onClick={() => {
                    setSelectedBracketId(b.id);
                    onSelectedBracketChangeRef.current?.(b.id, 'push');
                    setMobileRoundFilter('all');
                  }}
                  className={`shrink-0 text-left px-3 py-2 rounded-lg border transition cursor-pointer min-w-[170px] max-w-[230px] ${
                    selected
                      ? 'bg-primary-500/10 border-primary-500 ring-1 ring-primary-500/30'
                      : 'bg-[var(--pf-card)] border-[var(--pf-border)] hover:border-primary-500/40'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-xs truncate">{b.title}</span>
                    <span
                      className={`text-[10px] font-semibold px-1.5 py-0.5 rounded-full border shrink-0 ${statusBadgeClass(
                        b.status
                      )}`}
                    >
                      {statusLabel}
                    </span>
                  </div>
                  <div className="flex items-center gap-1.5 mt-1 text-[11px] text-[var(--pf-muted)] whitespace-nowrap">
                    <span className="inline-flex items-center gap-1">
                      {b.mode === 'showdown' ? (
                        <Vote className="w-3 h-3 text-secondary-500" />
                      ) : b.mode === 'sports' ? (
                        <Trophy className="w-3 h-3 text-amber-500" />
                      ) : (
                        <Users className="w-3 h-3 text-primary-500" />
                      )}
                      {b.mode === 'showdown'
                        ? t('brackets.modeShowdown')
                        : b.mode === 'sports'
                        ? t('brackets.modeSports')
                        : t('brackets.modePlayer')}
                    </span>
                    <span>·</span>
                    <span>{b.entrantCount}</span>
                    {b.winnerName ? (
                      <>
                        <span>·</span>
                        <span className="text-amber-600 dark:text-amber-400 font-semibold inline-flex items-center gap-0.5 truncate">
                          <Crown className="w-3 h-3 shrink-0" />
                          <span className="truncate">{b.winnerName}</span>
                        </span>
                      </>
                    ) : b.challengeEnabled ? (
                      <>
                        <span>·</span>
                        <span className="text-amber-600 dark:text-amber-400 font-medium inline-flex items-center gap-0.5">
                          <Sparkles className="w-3 h-3" />
                          Challenge
                        </span>
                      </>
                    ) : null}
                  </div>
                </button>
              );
            })}
          </div>

          {/* Active Bracket Workspace */}
          {loadingDetail && !detail ? (
            <div className="pf-card p-10 flex items-center justify-center gap-2 text-[var(--pf-muted)]">
              <Loader2 className="w-5 h-5 animate-spin text-primary-500" />
              <span>Loading bracket...</span>
            </div>
          ) : detail ? (
            <div className="space-y-4">
              {/* Bracket Hero + Controls */}
              <div className="pf-card p-3.5 sm:p-5 space-y-3 sm:space-y-4">
                {/* Top Header Row: Badges + Title + Delete Action */}
                <div className="flex items-start justify-between gap-2 sm:gap-3">
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
                      <span
                        className={`text-[11px] sm:text-xs font-semibold px-2 sm:px-2.5 py-0.5 rounded-full border shrink-0 ${statusBadgeClass(
                          detail.bracket.status
                        )}`}
                      >
                        {detail.bracket.status === 'open'
                          ? t('brackets.statusOpen')
                          : detail.bracket.status === 'active'
                          ? t('brackets.statusActive')
                          : detail.bracket.status === 'completed'
                          ? t('brackets.statusCompleted')
                          : t('brackets.statusCancelled')}
                      </span>
                      <span className="text-[11px] sm:text-xs px-2 sm:px-2.5 py-0.5 rounded-full bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] shrink-0">
                        {detail.bracket.mode === 'showdown'
                          ? t('brackets.modeShowdown')
                          : detail.bracket.mode === 'sports'
                          ? t('brackets.modeSports')
                          : t('brackets.modePlayer')}
                      </span>
                      {detail.bracket.mode === 'sports' &&
                        detail.bracket.status === 'open' &&
                        detail.bracket.autoLockAt && (
                          <span className="text-[11px] sm:text-xs px-2 sm:px-2.5 py-0.5 rounded-full bg-sky-100 text-sky-900 dark:bg-sky-500/15 dark:text-sky-300 border border-sky-300 dark:border-sky-500/30 inline-flex items-center gap-1 font-medium shrink-0">
                            <Clock className="w-3 h-3 sm:w-3.5 sm:h-3.5" />
                            Auto-locks {formatCountdown(detail.bracket.autoLockAt) || 'soon'}
                          </span>
                        )}
                      {roundCountdown && detail.bracket.status === 'active' && (
                        <span className="text-[11px] sm:text-xs px-2 sm:px-2.5 py-0.5 rounded-full bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300 border border-amber-300 dark:border-amber-500/30 inline-flex items-center gap-1 font-medium shrink-0">
                          <Clock className="w-3 h-3 sm:w-3.5 sm:h-3.5" />
                          {roundCountdown}
                        </span>
                      )}
                    </div>
                    <h3 className="text-base sm:text-xl font-bold leading-snug break-words">
                      {detail.bracket.title}
                    </h3>
                    {detail.bracket.winnerName && (
                      <div>
                        <span className="text-[11px] sm:text-xs font-bold px-2 sm:px-2.5 py-0.5 rounded-full border border-amber-300 dark:border-amber-500/40 bg-amber-100 dark:bg-amber-500/20 text-amber-950 dark:text-amber-200 inline-flex items-center gap-1">
                          <Crown className="w-3 h-3 sm:w-3.5 sm:h-3.5 text-amber-600 dark:text-amber-400 shrink-0" />
                          {t('brackets.champion')}: {detail.bracket.winnerName}
                        </span>
                      </div>
                    )}
                    {detail.bracket.description && (
                      <p className="text-xs sm:text-sm text-[var(--pf-muted)] leading-snug">
                        {detail.bracket.description}
                      </p>
                    )}
                  </div>

                  {isAdmin && (
                    <button
                      type="button"
                      disabled={busyAction !== null}
                      onClick={handleDeleteBracket}
                      title={t('brackets.cancelDelete')}
                      aria-label={t('brackets.cancelDelete')}
                      className="p-1.5 sm:px-3 sm:py-1.5 rounded-lg border border-red-300 dark:border-red-500/30 bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-300 hover:bg-red-100 dark:hover:bg-red-500/20 disabled:opacity-50 text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap shrink-0 cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5 shrink-0" />
                      <span className="hidden sm:inline">{t('brackets.cancelDelete')}</span>
                    </button>
                  )}
                </div>

                {/* Metadata Summary + Highlight Chips */}
                <div className="space-y-2">
                  <div className="text-xs text-[var(--pf-muted)] flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
                    <span>
                      {detail.bracket.entrantCount} entrants ({detail.bracket.bracketSize}-slot)
                    </span>
                    <span aria-hidden="true">•</span>
                    <span>
                      Round {Math.max(1, detail.bracket.currentRound)} of {detail.bracket.totalRounds}
                    </span>
                    {detail.bracket.status !== 'completed' && (
                      <>
                        <span aria-hidden="true">•</span>
                        <span>{detail.aliveCount} remaining</span>
                      </>
                    )}
                  </div>
                  {(detail.bracket.reseedDivisional ||
                    detail.bracket.challengeEnabled ||
                    detail.futuresBet) && (
                    <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                      {detail.bracket.reseedDivisional && (
                        <span className="px-2 py-0.5 rounded-md border border-sky-300 dark:border-sky-500/30 bg-sky-50 dark:bg-sky-500/10 text-sky-800 dark:text-sky-300 font-medium whitespace-nowrap">
                          {t('brackets.reseedNote')}
                        </span>
                      )}
                      {detail.bracket.challengeEnabled && (
                        <span className="px-2 py-0.5 rounded-md border border-amber-300 dark:border-amber-500/30 bg-amber-50 dark:bg-amber-500/10 text-amber-800 dark:text-amber-300 font-medium inline-flex items-center gap-1 whitespace-nowrap">
                          <Trophy className="w-3 h-3 text-amber-500 shrink-0" />
                          Challenge Prize: {formatCurrency(detail.bracket.challengePrize, overview.guild)}
                        </span>
                      )}
                      {detail.futuresBet && (
                        <button
                          type="button"
                          onClick={() => onOpenBetting?.()}
                          className="px-2 py-0.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500/50 text-[var(--pf-text)] font-semibold transition inline-flex items-center gap-1 whitespace-nowrap cursor-pointer"
                        >
                          <Coins className="w-3 h-3 text-primary-500 shrink-0" />
                          Championship Futures:{' '}
                          {detail.futuresBet.active
                            ? t('brackets.betLive')
                            : detail.futuresBet.paid
                            ? t('brackets.betSettled')
                            : 'Closed'}
                        </button>
                      )}
                    </div>
                  )}
                </div>

                {/* Dedicated Host Controls Bar */}
                {isAdmin &&
                  (detail.bracket.status === 'open' || detail.bracket.status === 'active') && (
                    <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-2.5 sm:px-3 sm:py-2 space-y-2 sm:space-y-0 sm:flex sm:flex-wrap sm:items-center sm:justify-between sm:gap-2.5">
                      <div className="flex items-center justify-between gap-2 flex-wrap">
                        <span className="pf-micro text-[var(--pf-muted)]">Admin Controls</span>
                        {detail.bracket.status === 'open' && detail.bracket.mode === 'sports' && (
                          <span className="text-[11px] text-[var(--pf-muted)] sm:hidden">
                            ESPN auto-sync &amp; auto-lock active
                          </span>
                        )}
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
                        {detail.bracket.status === 'open' && detail.bracket.mode !== 'sports' && (
                          <button
                            type="button"
                            disabled={busyAction !== null}
                            onClick={handleStartRound1}
                            className="px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white text-[11px] sm:text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap"
                          >
                            {busyAction === 'start' ? (
                              <Loader2 className="w-3.5 h-3.5 animate-spin" />
                            ) : (
                              <Flame className="w-3.5 h-3.5" />
                            )}
                            {t('brackets.startRound1')}
                          </button>
                        )}
                        {detail.bracket.status === 'open' && detail.bracket.mode === 'sports' && (
                          <span className="hidden sm:inline text-[11px] text-[var(--pf-muted)]">
                            ESPN auto-sync &amp; auto-lock active
                          </span>
                        )}

                        {(() => {
                          const activeRoundForBets = Math.max(1, detail.bracket.currentRound);
                          const canBulkOpenRoundBets =
                            detail.bracket.totalRounds - activeRoundForBets + 1 <= 4;
                          const showBulkSports =
                            detail.bracket.mode === 'sports' &&
                            (detail.bracket.status === 'open' || detail.bracket.status === 'active');
                          const showBulkCustom =
                            detail.bracket.mode !== 'sports' &&
                            detail.bracket.status === 'active';

                          if (!showBulkSports && !showBulkCustom) return null;

                          return (
                            <>
                              {canBulkOpenRoundBets ? (
                                showBulkSports ? (
                                  <div className="inline-flex items-center rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 gap-0.5">
                                    <button
                                      type="button"
                                      onClick={() => setSportsRoundBetType('spread')}
                                      className={`px-2 py-1 rounded-md text-[11px] font-semibold transition whitespace-nowrap ${
                                        sportsRoundBetType === 'spread'
                                          ? 'bg-[var(--pf-card-alt)] text-[var(--pf-text)] shadow-sm'
                                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                                      }`}
                                    >
                                      ATS
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => setSportsRoundBetType('moneyline')}
                                      className={`px-2 py-1 rounded-md text-[11px] font-semibold transition whitespace-nowrap ${
                                        sportsRoundBetType === 'moneyline'
                                          ? 'bg-[var(--pf-card-alt)] text-[var(--pf-text)] shadow-sm'
                                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                                      }`}
                                    >
                                      ML
                                    </button>
                                    <button
                                      type="button"
                                      disabled={busyAction !== null}
                                      onClick={handleOpenRoundBets}
                                      className="ml-0.5 px-2.5 py-1 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-[11px] sm:text-xs font-semibold inline-flex items-center gap-1.5 whitespace-nowrap transition"
                                    >
                                      <Coins className="w-3.5 h-3.5" />
                                      Post Round Bets
                                    </button>
                                  </div>
                                ) : (
                                  <div className="inline-flex items-center rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 gap-0.5">
                                    <button
                                      type="button"
                                      onClick={() => setRoundBetPreset('equal')}
                                      className={`px-2 py-1 rounded-md text-[11px] font-semibold transition whitespace-nowrap ${
                                        roundBetPreset === 'equal'
                                          ? 'bg-[var(--pf-card-alt)] text-[var(--pf-text)] shadow-sm'
                                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                                      }`}
                                    >
                                      -110
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => setRoundBetPreset('seed')}
                                      className={`px-2 py-1 rounded-md text-[11px] font-semibold transition whitespace-nowrap ${
                                        roundBetPreset === 'seed'
                                          ? 'bg-[var(--pf-card-alt)] text-[var(--pf-text)] shadow-sm'
                                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                                      }`}
                                    >
                                      Seed
                                    </button>
                                    <button
                                      type="button"
                                      disabled={busyAction !== null}
                                      onClick={handleOpenRoundBets}
                                      className="ml-0.5 px-2.5 py-1 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-[11px] sm:text-xs font-semibold inline-flex items-center gap-1.5 whitespace-nowrap transition"
                                    >
                                      <Coins className="w-3.5 h-3.5" />
                                      {t('brackets.openRoundBets')}
                                    </button>
                                  </div>
                                )
                              ) : (
                                <span className="text-[11px] text-[var(--pf-muted)]">
                                  Post individual bets on matchups (bulk unlocks at Round of 16)
                                </span>
                              )}
                            </>
                          );
                        })()}

                        {(detail.bracket.status === 'active' || detail.bracket.status === 'open') && (
                          <>
                            {!detail.futuresBet && (
                              <button
                                type="button"
                                disabled={!isPro || !detail.canOpenFutures || busyAction !== null}
                                onClick={openFuturesBetModal}
                                title={
                                  !isPro
                                    ? 'Championship Futures requires PerfectOdds Pro'
                                    : !detail.canOpenFutures
                                    ? 'Futures unlocks when 16 or fewer entrants remain'
                                    : 'Open Championship Futures Bet'
                                }
                                className="px-2.5 sm:px-3 py-1.5 rounded-lg border border-amber-400/50 bg-amber-500/10 text-amber-800 dark:text-amber-300 hover:bg-amber-500/20 disabled:opacity-45 text-[11px] sm:text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap"
                              >
                                <Sparkles className="w-3.5 h-3.5" />
                                {t('brackets.openFutures')}
                                {!isPro && <Lock className="w-3 h-3" />}
                              </button>
                            )}

                            {detail.bracket.status === 'active' && detail.bracket.mode === 'showdown' && (
                              <button
                                type="button"
                                disabled={busyAction !== null}
                                onClick={handleCloseRound}
                                className="px-2.5 sm:px-3 py-1.5 rounded-lg bg-secondary-500 hover:bg-secondary-600 disabled:opacity-50 text-white text-[11px] sm:text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap"
                              >
                                <CheckCircle2 className="w-3.5 h-3.5" />
                                {t('brackets.closeRound')}
                              </button>
                            )}
                          </>
                        )}
                      </div>
                    </div>
                  )}

                {/* Sub-tabs: Bracket Tree vs Bracket Challenge */}
                <div className="border-t border-[var(--pf-border)] pt-3">
                  <div className="grid grid-cols-2 sm:inline-flex w-full sm:w-auto rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-1 gap-1">
                    <button
                      type="button"
                      onClick={() => setWorkspaceTab('tree')}
                      className={`justify-center px-3 py-1.5 rounded-md text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap cursor-pointer ${
                        workspaceTab === 'tree'
                          ? 'bg-primary-500 text-white shadow-xs'
                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                      }`}
                    >
                      <Layers className="w-3.5 h-3.5 shrink-0" />
                      {t('brackets.tabTree')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setWorkspaceTab('challenge')}
                      className={`justify-center px-3 py-1.5 rounded-md text-xs font-semibold transition inline-flex items-center gap-1.5 whitespace-nowrap cursor-pointer ${
                        workspaceTab === 'challenge'
                          ? 'bg-primary-500 text-white shadow-xs'
                          : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                      }`}
                    >
                      <Trophy className="w-3.5 h-3.5 shrink-0" />
                      {t('brackets.tabChallenge')}
                      {detail.challengeEntries.length > 0 && (
                        <span
                          className={`px-1.5 py-0.5 rounded-full text-[10px] leading-none font-mono ${
                            workspaceTab === 'challenge'
                              ? 'bg-white/25 text-white'
                              : 'bg-black/10 dark:bg-white/15'
                          }`}
                        >
                          {detail.challengeEntries.length}
                        </span>
                      )}
                    </button>
                  </div>
                </div>
              </div>

              {/* Workspace Body */}
              {workspaceTab === 'tree' ? (
                <div className="pf-card p-4 space-y-3">
                  {/* Region Tabs (March Madness 64) & Round Filter Pills */}
                  {detail.bracket.hasRegions && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      {(['East', 'West', 'South', 'Midwest', 'Final Four', 'all'] as const).map(
                        (reg) => (
                          <button
                            key={reg}
                            type="button"
                            onClick={() => {
                              setRegionFilter(reg);
                              setMobileRoundFilter('all');
                            }}
                            className={`px-3 py-1 rounded-lg text-xs font-semibold border transition cursor-pointer ${
                              regionFilter === reg
                                ? 'bg-secondary-500 text-white border-secondary-500'
                                : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)] hover:text-[var(--pf-text)]'
                            }`}
                          >
                            {reg === 'all'
                              ? t('brackets.regionAll')
                              : reg === 'Final Four'
                              ? t('brackets.regionFinalFour')
                              : reg}
                          </button>
                        )
                      )}
                    </div>
                  )}

                  {filteredRegionRounds.length > 1 && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setMobileRoundFilter('all')}
                        className={`px-3 py-1 rounded-full text-xs font-semibold border transition ${
                          mobileRoundFilter === 'all'
                            ? 'bg-primary-500 text-white border-primary-500'
                            : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]'
                        }`}
                      >
                        All Rounds
                      </button>
                      {filteredRegionRounds.map(([roundNum, rMatches]) => (
                        <button
                          key={roundNum}
                          type="button"
                          onClick={() => setMobileRoundFilter(roundNum)}
                          className={`px-3 py-1 rounded-full text-xs font-semibold border transition ${
                            mobileRoundFilter === roundNum
                              ? 'bg-primary-500 text-white border-primary-500'
                              : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]'
                          }`}
                        >
                          {rMatches[0]?.roundLabel || `Round ${roundNum}`}
                        </button>
                      ))}
                    </div>
                  )}

                  {/* Multi-Column Bracket Tree */}
                  <div className="overflow-x-auto pb-2">
                    {(() => {
                      const visibleRounds = filteredRegionRounds.filter(
                        ([roundNum]) =>
                          mobileRoundFilter === 'all' || roundNum >= mobileRoundFilter
                      );
                      const showConnectors = visibleRounds.length > 1;
                      return (
                        <div
                          className={`flex min-w-max items-stretch ${
                            showConnectors ? 'gap-0' : 'gap-3'
                          }`}
                        >
                          {visibleRounds.map(([roundNum, roundMatches], colIdx) => {
                            const suppressReseed =
                              Boolean(detail.bracket.reseedDivisional) &&
                              roundNum <= 2 &&
                              colIdx > 0 &&
                              visibleRounds[colIdx - 1]?.[0] === 1;
                            const hasLeftConnector = showConnectors && colIdx > 0 && !suppressReseed;
                            const hasRightConnector =
                              showConnectors &&
                              colIdx < visibleRounds.length - 1 &&
                              !(Boolean(detail.bracket.reseedDivisional) && roundNum === 1);
                            return (
                              <div key={roundNum} className="shrink-0 flex flex-col gap-2">
                                <div
                                  className={`flex items-center justify-between px-1 ${
                                    hasLeftConnector ? 'pl-4' : ''
                                  } ${hasRightConnector ? 'pr-4' : ''}`}
                                >
                                  <span className="pf-micro text-[var(--pf-muted)] uppercase">
                                    {roundMatches[0]?.roundLabel || `Round ${roundNum}`}
                                  </span>
                                  {roundNum === detail.bracket.currentRound &&
                                    detail.bracket.status === 'active' && (
                                      <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300">
                                        Current
                                      </span>
                                    )}
                                </div>

                                <div
                                  className="flex-1 grid"
                                  style={{
                                    gridTemplateRows: `repeat(${roundMatches.length}, minmax(0, 1fr))`,
                                  }}
                                >
                                  {roundMatches.map((m, matchIdx) => {
                                    const e1 = m.entrant1Id
                                      ? entrantMap.get(m.entrant1Id)
                                      : undefined;
                                    const e2 = m.entrant2Id
                                      ? entrantMap.get(m.entrant2Id)
                                      : undefined;
                                    const totalVotes = m.votes1 + m.votes2;
                                    const pct1 =
                                      totalVotes > 0
                                        ? Math.round((m.votes1 / totalVotes) * 100)
                                        : 50;
                                    const pct2 = 100 - pct1;
                                    const canVote =
                                      detail.bracket.mode === 'showdown' &&
                                      detail.bracket.status === 'active' &&
                                      m.status === 'open' &&
                                      Boolean(e1 && e2);
                                    const canAdminAdvance =
                                      isAdmin &&
                                      detail.bracket.mode === 'player' &&
                                      detail.bracket.status === 'active' &&
                                      m.status === 'open' &&
                                      Boolean(e1 && e2);

                                    const renderRow = (
                                      ent: BracketEntrantDTO | undefined,
                                      slot: 1 | 2,
                                      votes: number
                                    ) => {
                                      const isWinner = Boolean(ent && m.winnerId === ent.id);
                                      const isMyVote = m.myVote === slot;
                                      const placeholder =
                                        m.status === 'bye' && slot === 2
                                          ? t('brackets.bye')
                                          : t('brackets.tbd');
                                      return (
                                        <div
                                          className={`flex items-center justify-between gap-1.5 px-2 py-1 text-xs transition ${
                                            isWinner
                                              ? 'bg-emerald-50 text-emerald-950 dark:bg-emerald-500/15 dark:text-emerald-200 font-semibold'
                                              : 'bg-[var(--pf-card)]'
                                          }`}
                                        >
                                          <div className="flex items-center gap-1.5 min-w-0">
                                            {ent ? (
                                              <span className="text-[10px] font-bold px-1 rounded bg-[var(--pf-card-alt)] text-[var(--pf-muted)] shrink-0">
                                                #{ent.conferenceSeed || ent.seed}
                                              </span>
                                            ) : null}
                                            {safeBracketImageUrl(ent?.imageUrl) && (
                                              <img
                                                src={safeBracketImageUrl(ent?.imageUrl)}
                                                alt=""
                                                className="w-4 h-4 rounded object-cover shrink-0"
                                              />
                                            )}
                                            <span
                                              className={`truncate ${
                                                ent ? '' : 'italic text-[var(--pf-muted)]'
                                              }`}
                                            >
                                              {ent ? ent.name : placeholder}
                                            </span>
                                          </div>

                                          <div className="flex items-center gap-1 shrink-0">
                                            {detail.bracket.mode === 'showdown' &&
                                              e1 &&
                                              e2 &&
                                              (m.status === 'open' || m.status === 'completed') && (
                                                <span className="text-[10px] font-semibold text-[var(--pf-muted)] tabular-nums">
                                                  {votes}
                                                </span>
                                              )}
                                            {(m.seriesBestOf || 1) > 1 &&
                                              e1 &&
                                              e2 &&
                                              (m.status === 'open' || m.status === 'completed') && (
                                                <span className="text-[10px] font-bold font-mono text-[var(--pf-text)] tabular-nums">
                                                  {slot === 1 ? m.seriesWins1 || 0 : m.seriesWins2 || 0}
                                                </span>
                                              )}
                                            {isWinner && (
                                              <Check className="w-3 h-3 text-emerald-600 dark:text-emerald-400" />
                                            )}
                                            {canVote && (
                                              <button
                                                type="button"
                                                disabled={busyAction !== null}
                                                onClick={() => handleVoteMatch(m.id, slot)}
                                                className={`px-1.5 py-0.5 rounded text-[10px] font-semibold transition ${
                                                  isMyVote
                                                    ? 'bg-secondary-500 text-white'
                                                    : 'bg-[var(--pf-card-alt)] hover:bg-secondary-500/15 text-[var(--pf-text)] border border-[var(--pf-border)]'
                                                }`}
                                              >
                                                {isMyVote ? t('brackets.voted') : t('brackets.vote')}
                                              </button>
                                            )}
                                            {canAdminAdvance && ent && (
                                              <button
                                                type="button"
                                                disabled={busyAction !== null}
                                                onClick={() =>
                                                  handleAdvanceWinner(m.id, ent.id, ent.name)
                                                }
                                                title={`Advance ${ent.name}`}
                                                className="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-primary-500/10 hover:bg-primary-500 text-primary-700 dark:text-primary-300 hover:text-white transition"
                                              >
                                                {t('brackets.advance')}
                                              </button>
                                            )}
                                          </div>
                                        </div>
                                      );
                                    };

                                    return (
                                      <div
                                        key={m.id}
                                        className={`relative flex items-center py-1 ${
                                          hasLeftConnector ? 'pl-4' : ''
                                        } ${hasRightConnector ? 'pr-4' : ''}`}
                                      >
                                        {hasLeftConnector && (
                                          <span
                                            aria-hidden="true"
                                            className="pointer-events-none absolute left-0 top-1/2 -translate-y-1/2 w-4 h-[2px] bg-slate-300 dark:bg-slate-600/80"
                                          />
                                        )}
                                        {hasRightConnector && matchIdx % 2 === 0 && (
                                          <span
                                            aria-hidden="true"
                                            className="pointer-events-none absolute right-0 top-[calc(50%-1px)] bottom-0 w-4 border-t-2 border-r-2 border-slate-300 dark:border-slate-600/80 rounded-tr-md"
                                          />
                                        )}
                                        {hasRightConnector && matchIdx % 2 === 1 && (
                                          <span
                                            aria-hidden="true"
                                            className="pointer-events-none absolute right-0 top-0 h-[calc(50%+1px)] w-4 border-b-2 border-r-2 border-slate-300 dark:border-slate-600/80 rounded-br-md"
                                          />
                                        )}

                                        <div className="relative z-10 w-56 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] overflow-hidden">
                                          <div className="px-2 py-0.5 bg-[var(--pf-card-alt)] border-b border-[var(--pf-border)] flex items-center justify-between text-[10px] text-[var(--pf-muted)]">
                                            <span className="font-semibold">
                                              M{m.matchNumber}
                                              {(m.seriesBestOf || 1) > 1 ? ` · Bo${m.seriesBestOf}` : ''}
                                            </span>
                                            <div className="flex items-center gap-1">
                                              {m.spreadBet && (
                                                <button
                                                  type="button"
                                                  onClick={() => onOpenBetting?.()}
                                                  className={`px-1.5 py-0 rounded-full text-[10px] font-semibold border transition ${
                                                    m.spreadBet.active
                                                      ? 'bg-emerald-100 text-emerald-800 border-emerald-300 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30'
                                                      : 'bg-slate-200 text-slate-700 border-slate-300 dark:bg-slate-500/20 dark:text-slate-300 dark:border-slate-500/30'
                                                  }`}
                                                >
                                                  {m.spreadBet.active ? 'ATS Live' : 'ATS Settled'}
                                                </button>
                                              )}
                                              {m.bet && (
                                                <button
                                                  type="button"
                                                  onClick={() => onOpenBetting?.()}
                                                  className={`px-1.5 py-0 rounded-full text-[10px] font-semibold border transition ${
                                                    m.bet.active
                                                      ? 'bg-emerald-100 text-emerald-800 border-emerald-300 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30'
                                                      : 'bg-slate-200 text-slate-700 border-slate-300 dark:bg-slate-500/20 dark:text-slate-300 dark:border-slate-500/30'
                                                  }`}
                                                >
                                                  {detail.bracket.mode === 'sports'
                                                    ? m.bet.active
                                                      ? 'ML Live'
                                                      : 'ML Settled'
                                                    : m.bet.active
                                                    ? `${t('brackets.betLive')} (${formatAmericanOdds(
                                                        m.bet.odds1
                                                      )}/${formatAmericanOdds(m.bet.odds2)})`
                                                    : t('brackets.betSettled')}
                                                </button>
                                              )}
                                              {detail.bracket.mode === 'sports' ? (
                                                isPro &&
                                                (detail.bracket.status === 'open' ||
                                                  detail.bracket.status === 'active') &&
                                                (m.status === 'open' || m.status === 'pending') &&
                                                e1 &&
                                                e2 &&
                                                Boolean(m.externalGameId) &&
                                                (!m.spreadBet || !m.bet) ? (
                                                  <button
                                                    type="button"
                                                    onClick={() => openMatchBetModal(m)}
                                                    className="px-1.5 py-0 rounded-full text-[10px] font-semibold border border-primary-500/40 bg-primary-500/10 text-primary-700 dark:text-primary-300 hover:bg-primary-500 hover:text-white transition"
                                                  >
                                                    {t('brackets.openBet')}
                                                  </button>
                                                ) : null
                                              ) : isAdmin &&
                                                detail.bracket.status === 'active' &&
                                                m.status === 'open' &&
                                                e1 &&
                                                e2 &&
                                                !m.bet ? (
                                                <button
                                                  type="button"
                                                  onClick={() => openMatchBetModal(m)}
                                                  className="px-1.5 py-0 rounded-full text-[10px] font-semibold border border-primary-500/40 bg-primary-500/10 text-primary-700 dark:text-primary-300 hover:bg-primary-500 hover:text-white transition"
                                                >
                                                  {t('brackets.openBet')}
                                                </button>
                                              ) : null}
                                            </div>
                                          </div>

                                          <div className="divide-y divide-[var(--pf-border)]">
                                            {renderRow(e1, 1, m.votes1)}
                                            {renderRow(e2, 2, m.votes2)}
                                          </div>

                                          {detail.bracket.mode === 'showdown' &&
                                            e1 &&
                                            e2 &&
                                            totalVotes > 0 &&
                                            (m.status === 'open' || m.status === 'completed') && (
                                              <div
                                                className="h-1 flex bg-[var(--pf-border)]"
                                                title={`${pct1}% / ${pct2}% (${totalVotes} votes)`}
                                              >
                                                <div
                                                  className="bg-primary-500 transition-all"
                                                  style={{ width: `${pct1}%` }}
                                                />
                                                <div
                                                  className="bg-secondary-500 transition-all"
                                                  style={{ width: `${pct2}%` }}
                                                />
                                              </div>
                                            )}
                                        </div>
                                      </div>
                                    );
                                  })}
                                </div>
                              </div>
                            );
                          })}
                        </div>
                      );
                    })()}
                  </div>
                </div>
              ) : (
                /* Bracket Challenge Tab */
                <div className="pf-card p-4 space-y-4">
                  {!detail.bracket.challengeEnabled ? (
                    <div className="p-8 text-center space-y-2">
                      <Trophy className="w-8 h-8 mx-auto text-[var(--pf-muted)]" />
                      <h4 className="font-semibold">Bracket Challenge Disabled</h4>
                      <p className="text-sm text-[var(--pf-muted)] max-w-md mx-auto">
                        Bracket Challenge predictions were not enabled when this tournament was
                        created. {!isPro ? 'PerfectOdds Pro enables Bracket Challenges on new brackets.' : ''}
                      </p>
                    </div>
                  ) : (
                    <>
                      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 p-4 rounded-2xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                        <div className="space-y-1">
                          <div className="flex items-center gap-2 font-semibold text-sm">
                            <Trophy className="w-4 h-4 text-amber-500" />
                            <span>{t('brackets.tabChallenge')}</span>
                            {detail.challengeLocked ? (
                              <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-200 text-slate-700 dark:bg-slate-500/20 dark:text-slate-300">
                                Picks Locked
                              </span>
                            ) : (
                              <span className="text-[11px] px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300">
                                Picks Open
                              </span>
                            )}
                          </div>
                          <p className="text-xs text-[var(--pf-muted)]">
                            Scoring doubles each round (
                            {detail.bracket.totalRounds >= 6
                              ? '1 / 2 / 4 / 8 / 16 / 32'
                              : '1 / 2 / 4 / 8 / 16'}{' '}
                            pts). Prize:{' '}
                            <strong className="text-[var(--pf-text)]">
                              {formatCurrency(detail.bracket.challengePrize, overview.guild)}
                            </strong>
                            {detail.bracket.challengeEntryFee > 0
                              ? ` • Entry fee: ${formatCurrency(
                                  detail.bracket.challengeEntryFee,
                                  overview.guild
                                )}`
                              : ' • Free entry'}
                          </p>
                        </div>

                        {!detail.challengeLocked && isPro && (
                          <button
                            type="button"
                            disabled={busyAction !== null}
                            onClick={handleSubmitChallenge}
                            className="px-4 py-2 rounded-lg bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold transition inline-flex items-center gap-1.5 shrink-0 whitespace-nowrap"
                          >
                            {busyAction === 'challenge-submit' ? (
                              <Loader2 className="w-3.5 h-3.5 animate-spin" />
                            ) : (
                              <Check className="w-3.5 h-3.5" />
                            )}
                            {detail.myChallengeEntry ? 'Update Picks' : 'Submit Picks'} (
                            {Object.keys(challengePicks).length}/{requiredChallengeKeys.length})
                          </button>
                        )}
                      </div>

                      {/* Bracket Challenge Tree (Interactive before lock, Read-only after lock) */}
                      {((!detail.challengeLocked && isPro) ||
                        (detail.challengeLocked && Boolean(detail.myChallengeEntry))) && (
                        <div className="space-y-4">
                          <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
                            <p className="text-xs text-[var(--pf-muted)]">
                              {detail.challengeLocked
                                ? 'Your submitted Bracket Challenge picks. Correct picks turn green as rounds finish.'
                                : 'Click your predicted winner for each matchup from left to right. Byes advance automatically.'}
                            </p>
                          </div>

                          {/* Region Tabs (March Madness 64) & Round Filter Pills */}
                          {detail.bracket.hasRegions && (
                            <div className="flex flex-wrap items-center gap-1.5">
                              {(['East', 'West', 'South', 'Midwest', 'Final Four', 'all'] as const).map(
                                (reg) => (
                                  <button
                                    key={reg}
                                    type="button"
                                    onClick={() => {
                                      setRegionFilter(reg);
                                      setMobileRoundFilter('all');
                                    }}
                                    className={`px-3 py-1 rounded-lg text-xs font-semibold border transition cursor-pointer ${
                                      regionFilter === reg
                                        ? 'bg-secondary-500 text-white border-secondary-500'
                                        : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)] hover:text-[var(--pf-text)]'
                                    }`}
                                  >
                                    {reg === 'all'
                                      ? t('brackets.regionAll')
                                      : reg === 'Final Four'
                                      ? t('brackets.regionFinalFour')
                                      : reg}
                                  </button>
                                )
                              )}
                            </div>
                          )}

                          {filteredRegionRounds.length > 1 && (
                            <div className="flex flex-wrap items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() => setMobileRoundFilter('all')}
                                className={`px-3 py-1 rounded-full text-xs font-semibold border transition ${
                                  mobileRoundFilter === 'all'
                                    ? 'bg-primary-500 text-white border-primary-500'
                                    : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]'
                                }`}
                              >
                                All Rounds
                              </button>
                              {filteredRegionRounds.map(([roundNum, rMatches]) => (
                                <button
                                  key={roundNum}
                                  type="button"
                                  onClick={() => setMobileRoundFilter(roundNum)}
                                  className={`px-3 py-1 rounded-full text-xs font-semibold border transition ${
                                    mobileRoundFilter === roundNum
                                      ? 'bg-primary-500 text-white border-primary-500'
                                      : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]'
                                  }`}
                                >
                                  {rMatches[0]?.roundLabel || `Round ${roundNum}`}
                                </button>
                              ))}
                            </div>
                          )}

                          {/* Multi-Column Challenge Tree */}
                          <div className="overflow-x-auto pb-2">
                            {(() => {
                              const visibleRounds = filteredRegionRounds.filter(
                                ([roundNum]) =>
                                  mobileRoundFilter === 'all' || roundNum >= mobileRoundFilter
                              );
                              const showConnectors = visibleRounds.length > 1;
                              return (
                                <div
                                  className={`flex min-w-max items-stretch ${
                                    showConnectors ? 'gap-0' : 'gap-3'
                                  }`}
                                >
                                  {visibleRounds.map(([roundNum, roundMatches], colIdx) => {
                                    const suppressReseed =
                                      Boolean(detail.bracket.reseedDivisional) &&
                                      roundNum <= 2 &&
                                      colIdx > 0 &&
                                      visibleRounds[colIdx - 1]?.[0] === 1;
                                    const hasLeftConnector = showConnectors && colIdx > 0 && !suppressReseed;
                                    const hasRightConnector =
                                      showConnectors &&
                                      colIdx < visibleRounds.length - 1 &&
                                      !(Boolean(detail.bracket.reseedDivisional) && roundNum === 1);
                                    return (
                                      <div key={roundNum} className="shrink-0 flex flex-col gap-2">
                                        <div
                                          className={`flex items-center justify-between px-1 ${
                                            hasLeftConnector ? 'pl-4' : ''
                                          } ${hasRightConnector ? 'pr-4' : ''}`}
                                        >
                                          <span className="pf-micro text-[var(--pf-muted)] uppercase">
                                            {roundMatches[0]?.roundLabel || `Round ${roundNum}`}
                                          </span>
                                          <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300">
                                            +{Math.pow(2, roundNum - 1)} pts
                                          </span>
                                        </div>

                                        <div
                                          className="flex-1 grid"
                                          style={{
                                            gridTemplateRows: `repeat(${roundMatches.length}, minmax(0, 1fr))`,
                                          }}
                                        >
                                          {roundMatches.map((m, matchIdx) => {
                                            const key = `R${m.round}M${m.matchNumber}`;
                                            const [left, right] = challengeFeeders[key] || [
                                              null,
                                              null,
                                            ];
                                            const pickedId = challengePicks[key];
                                            const isBye = m.status === 'bye';
                                            const actualWinnerId = m.winnerId ?? null;
                                            const isPickCorrect = Boolean(
                                              !isBye &&
                                                pickedId &&
                                                actualWinnerId &&
                                                pickedId === actualWinnerId
                                            );
                                            const isPickWrong = Boolean(
                                              !isBye &&
                                                pickedId &&
                                                actualWinnerId &&
                                                pickedId !== actualWinnerId
                                            );

                                            return (
                                              <div
                                                key={m.id}
                                                className={`relative flex items-center py-1 ${
                                                  hasLeftConnector ? 'pl-4' : ''
                                                } ${hasRightConnector ? 'pr-4' : ''}`}
                                              >
                                                {hasLeftConnector && (
                                                  <span
                                                    aria-hidden="true"
                                                    className="pointer-events-none absolute left-0 top-1/2 -translate-y-1/2 w-4 h-[2px] bg-slate-300 dark:bg-slate-600/80"
                                                  />
                                                )}
                                                {hasRightConnector && matchIdx % 2 === 0 && (
                                                  <span
                                                    aria-hidden="true"
                                                    className="pointer-events-none absolute right-0 top-[calc(50%-1px)] bottom-0 w-4 border-t-2 border-r-2 border-slate-300 dark:border-slate-600/80 rounded-tr-md"
                                                  />
                                                )}
                                                {hasRightConnector && matchIdx % 2 === 1 && (
                                                  <span
                                                    aria-hidden="true"
                                                    className="pointer-events-none absolute right-0 top-0 h-[calc(50%+1px)] w-4 border-b-2 border-r-2 border-slate-300 dark:border-slate-600/80 rounded-br-md"
                                                  />
                                                )}

                                                {isBye ? (
                                                  <div className="relative z-10 w-56 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] overflow-hidden">
                                                    <div className="px-2 py-0.5 bg-[var(--pf-card-alt)] border-b border-[var(--pf-border)] flex items-center justify-between text-[10px] text-[var(--pf-muted)]">
                                                      <span className="font-semibold">
                                                        M{m.matchNumber}
                                                        {(m.seriesBestOf || 1) > 1
                                                          ? ` · Bo${m.seriesBestOf}`
                                                          : ''}
                                                      </span>
                                                      <span className="uppercase tracking-wide font-semibold">
                                                        {t('brackets.bye')}
                                                      </span>
                                                    </div>

                                                    <div className="divide-y divide-[var(--pf-border)]">
                                                      <div className="flex items-center justify-between gap-1.5 px-2 py-1 text-xs bg-emerald-50 text-emerald-950 dark:bg-emerald-500/15 dark:text-emerald-200 font-semibold">
                                                        <div className="flex items-center gap-1.5 min-w-0">
                                                          {left ? (
                                                            <span className="text-[10px] font-bold px-1 rounded bg-emerald-200/70 dark:bg-emerald-500/25 text-emerald-900 dark:text-emerald-200 shrink-0">
                                                              #{left.conferenceSeed || left.seed}
                                                            </span>
                                                          ) : null}
                                                          {safeBracketImageUrl(left?.imageUrl) && (
                                                            <img
                                                              src={safeBracketImageUrl(left?.imageUrl)}
                                                              alt=""
                                                              className="w-4 h-4 rounded object-cover shrink-0"
                                                            />
                                                          )}
                                                          <span className="truncate">
                                                            {left ? left.name : t('brackets.tbd')}
                                                          </span>
                                                        </div>
                                                        <Check className="w-3 h-3 text-emerald-600 dark:text-emerald-400 shrink-0" />
                                                      </div>

                                                      <div className="flex items-center px-2 py-1 text-xs bg-[var(--pf-card)] opacity-60">
                                                        <span className="italic text-[var(--pf-muted)]">
                                                          {t('brackets.bye')}
                                                        </span>
                                                      </div>
                                                    </div>
                                                  </div>
                                                ) : (
                                                  <div className="relative z-10 w-56 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] overflow-hidden">
                                                    <div className="px-2 py-0.5 bg-[var(--pf-card-alt)] border-b border-[var(--pf-border)] flex items-center justify-between text-[10px] text-[var(--pf-muted)]">
                                                      <span className="font-semibold">
                                                        M{m.matchNumber}
                                                        {(m.seriesBestOf || 1) > 1
                                                          ? ` · Bo${m.seriesBestOf}`
                                                          : ''}
                                                      </span>
                                                      {isPickCorrect ? (
                                                        <span className="text-[10px] font-bold text-emerald-700 dark:text-emerald-300">
                                                          +{Math.pow(2, roundNum - 1)} pts
                                                        </span>
                                                      ) : isPickWrong ? (
                                                        <span className="text-[10px] font-bold text-red-600 dark:text-red-300">
                                                          Missed
                                                        </span>
                                                      ) : null}
                                                    </div>

                                                    <div className="divide-y divide-[var(--pf-border)]">
                                                      {[left, right].map((cand, idx) => {
                                                        const isPicked = Boolean(
                                                          cand && pickedId === cand.id
                                                        );
                                                        const isActualWinner = Boolean(
                                                          cand &&
                                                            actualWinnerId &&
                                                            actualWinnerId === cand.id
                                                        );

                                                        let rowStyle =
                                                          'bg-[var(--pf-card)] hover:bg-[var(--pf-card-alt)]';
                                                        let seedBadgeStyle =
                                                          'bg-[var(--pf-card-alt)] text-[var(--pf-muted)]';

                                                        if (detail.challengeLocked) {
                                                          if (isPicked && isActualWinner) {
                                                            rowStyle =
                                                              'bg-emerald-500 text-white font-semibold';
                                                            seedBadgeStyle =
                                                              'bg-white/20 text-white';
                                                          } else if (
                                                            isPicked &&
                                                            actualWinnerId &&
                                                            !isActualWinner
                                                          ) {
                                                            rowStyle =
                                                              'bg-red-500 text-white font-semibold';
                                                            seedBadgeStyle =
                                                              'bg-white/20 text-white';
                                                          } else if (isPicked) {
                                                            rowStyle =
                                                              'bg-primary-500 text-white font-semibold';
                                                            seedBadgeStyle =
                                                              'bg-white/20 text-white';
                                                          } else if (isActualWinner) {
                                                            rowStyle =
                                                              'bg-emerald-50 text-emerald-950 dark:bg-emerald-500/15 dark:text-emerald-200 font-semibold';
                                                          }
                                                        } else if (isPicked) {
                                                          rowStyle =
                                                            'bg-primary-500 text-white font-semibold';
                                                          seedBadgeStyle = 'bg-white/20 text-white';
                                                        }

                                                        return (
                                                          <button
                                                            key={idx}
                                                            type="button"
                                                            disabled={
                                                              detail.challengeLocked || !cand
                                                            }
                                                            onClick={() =>
                                                              cand &&
                                                              !detail.challengeLocked &&
                                                              handleSelectChallengePick(
                                                                m.round,
                                                                m.matchNumber,
                                                                cand.id
                                                              )
                                                            }
                                                            className={`w-full flex items-center justify-between gap-1.5 px-2 py-1 text-xs transition focus:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary-500/60 disabled:cursor-default ${
                                                              !cand ? 'opacity-60' : ''
                                                            } ${rowStyle}`}
                                                          >
                                                            <div className="flex items-center gap-1.5 min-w-0">
                                                              {cand ? (
                                                                <span
                                                                  className={`text-[10px] font-bold px-1 rounded shrink-0 ${seedBadgeStyle}`}
                                                                >
                                                                  #{cand.conferenceSeed || cand.seed}
                                                                </span>
                                                              ) : null}
                                                              {safeBracketImageUrl(cand?.imageUrl) && (
                                                                <img
                                                                  src={safeBracketImageUrl(cand?.imageUrl)}
                                                                  alt=""
                                                                  className="w-4 h-4 rounded object-cover shrink-0"
                                                                />
                                                              )}
                                                              <span
                                                                className={`truncate ${
                                                                  cand
                                                                    ? ''
                                                                    : isPicked
                                                                    ? 'italic text-white/80'
                                                                    : 'italic text-[var(--pf-muted)]'
                                                                }`}
                                                              >
                                                                {cand
                                                                  ? cand.name
                                                                  : t('brackets.tbd')}
                                                              </span>
                                                            </div>
                                                            {isPicked && (
                                                              <Check className="w-3 h-3 shrink-0" />
                                                            )}
                                                          </button>
                                                        );
                                                      })}
                                                    </div>
                                                  </div>
                                                )}
                                              </div>
                                            );
                                          })}
                                        </div>
                                      </div>
                                    );
                                  })}
                                </div>
                              );
                            })()}
                          </div>
                        </div>
                      )}

                      {/* Standings Table */}
                      <div className="space-y-2">
                        <h4 className="pf-micro text-[var(--pf-muted)] uppercase">
                          Challenge Standings
                        </h4>
                        {detail.challengeEntries.length === 0 ? (
                          <div className="p-6 text-center rounded-2xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-sm text-[var(--pf-muted)]">
                            No challenge brackets submitted yet.
                          </div>
                        ) : (
                          <div className="overflow-x-auto rounded-2xl border border-[var(--pf-border)]">
                            <table className="w-full text-sm">
                              <thead className="bg-[var(--pf-card-alt)] text-xs text-[var(--pf-muted)]">
                                <tr>
                                  <th className="text-left px-4 py-2.5 font-semibold">#</th>
                                  <th className="text-left px-4 py-2.5 font-semibold">Member</th>
                                  <th className="text-right px-4 py-2.5 font-semibold">Score</th>
                                  <th className="text-right px-4 py-2.5 font-semibold">Correct</th>
                                  <th className="text-right px-4 py-2.5 font-semibold">Max Possible</th>
                                  <th className="text-right px-4 py-2.5 font-semibold">Payout</th>
                                </tr>
                              </thead>
                              <tbody className="divide-y divide-[var(--pf-border)]">
                                {detail.challengeEntries.map((entry, idx) => (
                                  <tr key={entry.userDiscordId}>
                                    <td className="px-4 py-2.5 font-semibold">{idx + 1}</td>
                                    <td className="px-4 py-2.5 font-medium">
                                      <span className="inline-flex items-center gap-1.5">
                                        {entry.username}
                                        {entry.won && (
                                          <Crown className="w-3.5 h-3.5 text-amber-500" />
                                        )}
                                      </span>
                                    </td>
                                    <td className="px-4 py-2.5 text-right font-bold">
                                      {entry.score}
                                    </td>
                                    <td className="px-4 py-2.5 text-right text-[var(--pf-muted)]">
                                      {entry.correctPicks}
                                    </td>
                                    <td className="px-4 py-2.5 text-right text-[var(--pf-muted)]">
                                      {entry.maxPossible}
                                    </td>
                                    <td className="px-4 py-2.5 text-right font-semibold text-emerald-600 dark:text-emerald-400">
                                      {entry.payoutAwarded > 0
                                        ? formatCurrency(entry.payoutAwarded, overview.guild)
                                        : '—'}
                                    </td>
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          </div>
                        )}
                      </div>
                    </>
                  )}
                </div>
              )}
            </div>
          ) : null}
        </>
      )}

      {/* New Bracket Modal */}
      {showCreateModal && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-2xl max-h-[90vh] overflow-y-auto rounded-2xl border border-[var(--pf-border)] bg-[var(--pf-card)] p-5 space-y-4 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-lg font-bold flex items-center gap-2">
                <GitBranch className="w-5 h-5 text-primary-500" />
                {t('brackets.newBracket')}
              </h3>
              <button
                type="button"
                onClick={() => setShowCreateModal(false)}
                className="p-1.5 rounded-lg hover:bg-[var(--pf-card-alt)] text-[var(--pf-muted)]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {loadingCreateMeta ? (
              <div className="py-10 flex items-center justify-center gap-2 text-[var(--pf-muted)]">
                <Loader2 className="w-5 h-5 animate-spin text-primary-500" />
                <span>Loading server channels and lists...</span>
              </div>
            ) : (
              <form onSubmit={handleCreateBracket} className="space-y-4">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs font-semibold mb-1">
                      Title {createMode === 'sports' ? '(Optional)' : ''}
                    </label>
                    <input
                      type="text"
                      required={createMode !== 'sports'}
                      maxLength={120}
                      value={createTitle}
                      onChange={(e) => setCreateTitle(e.target.value)}
                      placeholder={
                        createMode === 'sports'
                          ? sportsTemplates.find((tm) => tm.templateKey === selectedTemplateKey)
                              ?.title || 'Tournament Title'
                          : 'Best 90s Sci-Fi Movie'
                      }
                      className="pf-input w-full"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-semibold mb-1">Announcement Channel</label>
                    <select
                      value={createChannelId}
                      onChange={(e) => setCreateChannelId(e.target.value)}
                      className="pf-input w-full"
                    >
                      <option value="">Default server channel</option>
                      {channels.map((ch) => (
                        <option key={ch.id} value={ch.id}>
                          #{ch.name}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                {createMode !== 'sports' && (
                  <div>
                    <label className="block text-xs font-semibold mb-1">
                      Description (Optional)
                    </label>
                    <input
                      type="text"
                      maxLength={250}
                      value={createDesc}
                      onChange={(e) => setCreateDesc(e.target.value)}
                      placeholder="Vote every round in Discord or right here!"
                      className="pf-input w-full"
                    />
                  </div>
                )}

                {/* Mode */}
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  <button
                    type="button"
                    onClick={() => setCreateMode('showdown')}
                    className={`p-3 rounded-xl border text-left transition ${
                      createMode === 'showdown'
                        ? 'border-primary-500 bg-primary-500/10'
                        : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                    }`}
                  >
                    <div className="font-semibold text-xs flex items-center gap-1.5">
                      <Vote className="w-3.5 h-3.5 text-secondary-500" />
                      {t('brackets.modeShowdown')}
                    </div>
                    <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                      Community votes in Discord &amp; Portal
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => setCreateMode('player')}
                    className={`p-3 rounded-xl border text-left transition ${
                      createMode === 'player'
                        ? 'border-primary-500 bg-primary-500/10'
                        : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                    }`}
                  >
                    <div className="font-semibold text-xs flex items-center gap-1.5">
                      <Users className="w-3.5 h-3.5 text-primary-500" />
                      {t('brackets.modePlayer')}
                    </div>
                    <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                      Admins record match results
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => setCreateMode('sports')}
                    className={`p-3 rounded-xl border text-left transition ${
                      createMode === 'sports'
                        ? 'border-primary-500 bg-primary-500/10'
                        : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                    }`}
                  >
                    <div className="font-semibold text-xs flex items-center justify-between gap-1">
                      <span className="inline-flex items-center gap-1.5">
                        <Trophy className="w-3.5 h-3.5 text-amber-500" />
                        {t('brackets.modeSports')}
                      </span>
                      <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300 font-bold inline-flex items-center gap-0.5 shrink-0">
                        {!isPro && <Lock className="w-2.5 h-2.5" />}
                        Pro
                      </span>
                    </div>
                    <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                      Auto-synced Pro playoffs &amp; March Madness
                    </div>
                  </button>
                </div>

                {createMode === 'sports' ? (
                  <div className="space-y-3 p-3.5 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                    {!isPro ? (
                      <div className="text-xs text-amber-700 dark:text-amber-300 flex items-center gap-2">
                        <Lock className="w-4 h-4 shrink-0" />
                        <span>
                          Auto-Synced Sports Playoff &amp; March Madness Brackets require{' '}
                          <strong>PerfectOdds Pro</strong>.
                        </span>
                      </div>
                    ) : sportsTemplates.length === 0 ? (
                      <div className="space-y-2.5 text-xs text-[var(--pf-muted)]">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-semibold text-[var(--pf-text)]">
                            No official tournament fields synced yet
                          </span>
                          <button
                            type="button"
                            disabled={refreshingSportsTemplates}
                            onClick={() => void handleRefreshSportsTemplates()}
                            className="px-2.5 py-1 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 text-[var(--pf-text)] text-[11px] font-semibold inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                          >
                            <RefreshCw
                              className={`w-3 h-3 ${refreshingSportsTemplates ? 'animate-spin' : ''}`}
                            />
                            {refreshingSportsTemplates ? 'Checking ESPN...' : 'Check ESPN Now'}
                          </button>
                        </div>
                        <p>
                          Supported brackets ({sportsSpecs.map((sp) => sp.displayName).join(', ')})
                          appear here once postseason fields are published or seeded in Bot Admin.
                        </p>
                      </div>
                    ) : (
                      <>
                        <div>
                          <label className="block text-xs font-semibold mb-1.5">
                            Select Tournament
                          </label>
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                            {sportsTemplates.map((tmpl) => (
                              <button
                                key={tmpl.templateKey}
                                type="button"
                                onClick={() => setSelectedTemplateKey(tmpl.templateKey)}
                                className={`p-2.5 rounded-lg border text-left transition ${
                                  selectedTemplateKey === tmpl.templateKey
                                    ? 'border-primary-500 bg-primary-500/10'
                                    : 'border-[var(--pf-border)] bg-[var(--pf-card)]'
                                }`}
                              >
                                <div className="text-xs font-bold flex items-center justify-between gap-2">
                                  <span className="truncate">{tmpl.title}</span>
                                  <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 uppercase shrink-0">
                                    {tmpl.sportKey}
                                  </span>
                                </div>
                                <div className="text-[11px] text-[var(--pf-muted)] mt-0.5 line-clamp-1">
                                  {tmpl.description}
                                </div>
                              </button>
                            ))}
                          </div>
                        </div>

                        <div className="grid grid-cols-2 gap-3">
                          <div>
                            <label className="block text-[11px] font-semibold mb-1">
                              Challenge Entry Fee
                            </label>
                            <input
                              type="number"
                              min={0}
                              value={createChallengeFee}
                              onChange={(e) => setCreateChallengeFee(e.target.value)}
                              className="pf-input w-full"
                            />
                          </div>
                          <div>
                            <label className="block text-[11px] font-semibold mb-1">
                              Winner House Prize
                            </label>
                            <input
                              type="number"
                              min={0}
                              value={createChallengePrize}
                              onChange={(e) => setCreateChallengePrize(e.target.value)}
                              className="pf-input w-full"
                            />
                          </div>
                        </div>
                      </>
                    )}
                  </div>
                ) : null}

                {createMode === 'showdown' && (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 p-3 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                    <div>
                      <label className="block text-xs font-semibold mb-1">Auto-Close Timer</label>
                      <select
                        value={createDurationMins}
                        onChange={(e) => setCreateDurationMins(Number(e.target.value))}
                        className="pf-input w-full"
                      >
                        <option value={0}>Manual close only</option>
                        <option value={15}>15 minutes per round</option>
                        <option value={60}>1 hour per round</option>
                        <option value={360}>6 hours per round</option>
                        <option value={720}>12 hours per round</option>
                        <option value={1440}>24 hours per round</option>
                        <option value={2880}>48 hours per round</option>
                        <option value={4320}>72 hours per round</option>
                      </select>
                    </div>
                    <div>
                      <label className="block text-xs font-semibold mb-1">Tiebreaker</label>
                      <select
                        value={createTiebreak}
                        onChange={(e) =>
                          setCreateTiebreak(e.target.value as 'higher_seed' | 'coin_flip')
                        }
                        className="pf-input w-full"
                      >
                        <option value="higher_seed">Higher Seed Advances</option>
                        <option value="coin_flip">Random Coin Flip</option>
                      </select>
                    </div>
                  </div>
                )}

                {createMode !== 'sports' && (
                  <>
                {/* Entrants Source */}
                <div className="space-y-3 p-3.5 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs font-semibold">
                      Entrants (4–{maxEntrantsAllowed}{' '}
                      {!isPro ? '• Pro unlocks up to 32' : '• Pro unlocked'})
                    </span>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setCreateSource('manual')}
                        className={`px-2.5 py-1 rounded-lg text-xs font-semibold ${
                          createSource === 'manual'
                            ? 'bg-primary-500 text-white'
                            : 'bg-[var(--pf-card)] text-[var(--pf-muted)] border border-[var(--pf-border)]'
                        }`}
                      >
                        Manual / Members
                      </button>
                      {hasWatchlist && (
                        <button
                          type="button"
                          onClick={() => setCreateSource('watchlist')}
                          className={`px-2.5 py-1 rounded-lg text-xs font-semibold ${
                            createSource === 'watchlist'
                              ? 'bg-primary-500 text-white'
                              : 'bg-[var(--pf-card)] text-[var(--pf-muted)] border border-[var(--pf-border)]'
                          }`}
                        >
                          Import Watchlist
                        </button>
                      )}
                    </div>
                  </div>

                  {createSource === 'manual' ? (
                    <div className="space-y-2.5">
                      <div className="flex gap-2">
                        <input
                          type="text"
                          value={newEntrantName}
                          onChange={(e) => setNewEntrantName(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') {
                              e.preventDefault();
                              handleAddTextEntrant();
                            }
                          }}
                          placeholder="Add custom entrant name..."
                          className="pf-input flex-1"
                        />
                        <button
                          type="button"
                          onClick={handleAddTextEntrant}
                          className="px-3 py-2 rounded-xl bg-primary-500 text-white text-xs font-semibold"
                        >
                          Add
                        </button>
                      </div>

                      {members.length > 0 && (
                        <div className="flex gap-2">
                          <select
                            value={selectedMemberId}
                            onChange={(e) => setSelectedMemberId(e.target.value)}
                            className="pf-input flex-1"
                          >
                            <option value="">Or pick a server member...</option>
                            {members.map((m) => (
                              <option key={m.discordId} value={m.discordId}>
                                {m.username}
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            onClick={handleAddMemberEntrant}
                            className="px-3 py-2 rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card)] text-xs font-semibold"
                          >
                            Add Member
                          </button>
                        </div>
                      )}

                      <div className="flex items-center justify-between text-xs pt-1">
                        <span className="text-[var(--pf-muted)]">
                          {draftEntrants.length} / {maxEntrantsAllowed} added
                        </span>
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => setCreateSeedMethod('random')}
                            className={`px-2 py-1 rounded-lg border text-[11px] font-semibold inline-flex items-center gap-1 ${
                              createSeedMethod === 'random'
                                ? 'border-primary-500 bg-primary-500/10 text-primary-600 dark:text-primary-300'
                                : 'border-[var(--pf-border)] text-[var(--pf-muted)]'
                            }`}
                          >
                            <Shuffle className="w-3 h-3" /> Shuffle Seeds
                          </button>
                          <button
                            type="button"
                            onClick={() => setCreateSeedMethod('manual')}
                            className={`px-2 py-1 rounded-lg border text-[11px] font-semibold ${
                              createSeedMethod === 'manual'
                                ? 'border-primary-500 bg-primary-500/10 text-primary-600 dark:text-primary-300'
                                : 'border-[var(--pf-border)] text-[var(--pf-muted)]'
                            }`}
                          >
                            Keep Seed Order
                          </button>
                        </div>
                      </div>

                      {draftEntrants.length > 0 && (
                        <div className="max-h-40 overflow-y-auto space-y-1">
                          {draftEntrants.map((ent, idx) => (
                            <div
                              key={ent.key}
                              className="flex items-center justify-between px-2.5 py-1.5 rounded-lg bg-[var(--pf-card)] border border-[var(--pf-border)] text-xs"
                            >
                              <span className="truncate">
                                <strong className="text-[var(--pf-muted)] mr-1.5">
                                  #{idx + 1}
                                </strong>
                                {ent.name}
                              </span>
                              <div className="flex items-center gap-1">
                                {createSeedMethod === 'manual' && (
                                  <>
                                    <button
                                      type="button"
                                      onClick={() => handleMoveDraftEntrant(idx, -1)}
                                      className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] text-[10px]"
                                    >
                                      ↑
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => handleMoveDraftEntrant(idx, 1)}
                                      className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] text-[10px]"
                                    >
                                      ↓
                                    </button>
                                  </>
                                )}
                                <button
                                  type="button"
                                  onClick={() =>
                                    setDraftEntrants((prev) =>
                                      prev.filter((d) => d.key !== ent.key)
                                    )
                                  }
                                  className="text-red-500 px-1"
                                >
                                  <X className="w-3.5 h-3.5" />
                                </button>
                              </div>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                      <div>
                        <label className="block text-[11px] font-semibold mb-1">Watchlist</label>
                        <select
                          value={watchlistListId}
                          onChange={(e) => setWatchlistListId(Number(e.target.value))}
                          className="pf-input w-full"
                        >
                          {lists.map((l) => (
                            <option key={l.ID} value={l.ID}>
                              {l.Name}
                            </option>
                          ))}
                        </select>
                      </div>
                      <div>
                        <label className="block text-[11px] font-semibold mb-1">
                          Title Count (4–{maxEntrantsAllowed})
                        </label>
                        <input
                          type="number"
                          min={4}
                          max={maxEntrantsAllowed}
                          value={watchlistLimit}
                          onChange={(e) => setWatchlistLimit(Number(e.target.value))}
                          className="pf-input w-full"
                        />
                      </div>
                      <div>
                        <label className="block text-[11px] font-semibold mb-1">Seed Order</label>
                        <select
                          value={watchlistSort}
                          onChange={(e) =>
                            setWatchlistSort(e.target.value as 'random' | 'rating')
                          }
                          className="pf-input w-full"
                        >
                          <option value="random">Random Shuffle</option>
                          <option value="rating">Top Rated Seeds</option>
                        </select>
                      </div>
                    </div>
                  )}
                </div>

                {/* Bracket Challenge (Pro) */}
                <div className="p-3.5 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)] space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div>
                      <div className="text-xs font-semibold flex items-center gap-1.5">
                        <Trophy className="w-3.5 h-3.5 text-amber-500" />
                        Enable Bracket Challenge
                        {!isPro && (
                          <span className="text-[10px] px-2 py-0.5 rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300 font-semibold inline-flex items-center gap-1">
                            <Lock className="w-3 h-3" /> Pro
                          </span>
                        )}
                      </div>
                      <div className="text-[11px] text-[var(--pf-muted)]">
                        Let members submit full-tree predictions before Round 1 starts.
                      </div>
                    </div>
                    <input
                      type="checkbox"
                      disabled={!isPro}
                      checked={isPro && createChallengeEnabled}
                      onChange={(e) => setCreateChallengeEnabled(e.target.checked)}
                      className="w-4 h-4 accent-primary-500"
                    />
                  </div>

                  {isPro && createChallengeEnabled && (
                    <div className="grid grid-cols-2 gap-3 pt-1">
                      <div>
                        <label className="block text-[11px] font-semibold mb-1">Entry Fee</label>
                        <input
                          type="number"
                          min={0}
                          value={createChallengeFee}
                          onChange={(e) => setCreateChallengeFee(e.target.value)}
                          className="pf-input w-full"
                        />
                      </div>
                      <div>
                        <label className="block text-[11px] font-semibold mb-1">
                          Winner House Prize
                        </label>
                        <input
                          type="number"
                          min={0}
                          value={createChallengePrize}
                          onChange={(e) => setCreateChallengePrize(e.target.value)}
                          className="pf-input w-full"
                        />
                      </div>
                    </div>
                  )}
                </div>
                  </>
                )}

                <div className="flex justify-end gap-2 pt-2">
                  <button
                    type="button"
                    onClick={() => setShowCreateModal(false)}
                    className="px-4 py-2 rounded-xl border border-[var(--pf-border)] text-sm font-medium"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={
                      busyAction === 'create' ||
                      (createMode === 'sports' && (!isPro || !selectedTemplateKey))
                    }
                    className="px-4 py-2 rounded-xl bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-sm font-semibold inline-flex items-center gap-1.5"
                  >
                    {busyAction === 'create' && <Loader2 className="w-4 h-4 animate-spin" />}
                    {createMode === 'sports' ? 'Launch Official Bracket' : 'Create Bracket'}
                  </button>
                </div>
              </form>
            )}
          </div>
        </div>
      )}

      {/* Matchup Bet Modal */}
      {betModalMatch && detail && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-md rounded-2xl border border-[var(--pf-border)] bg-[var(--pf-card)] p-5 space-y-4 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="font-bold text-base">
                {detail.bracket.mode === 'sports'
                  ? 'Post Sports Matchup Bet'
                  : 'Open Matchup ML Bet'}
              </h3>
              <button
                type="button"
                onClick={() => setBetModalMatch(null)}
                className="p-1 rounded-lg hover:bg-[var(--pf-card-alt)] text-[var(--pf-muted)]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {detail.bracket.mode === 'sports' ? (
              <div className="space-y-3">
                <div className="p-3 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                  <div className="text-xs font-bold">
                    {entrantMap.get(betModalMatch.entrant1Id || 0)?.name || 'Team 1'} vs{' '}
                    {entrantMap.get(betModalMatch.entrant2Id || 0)?.name || 'Team 2'}
                  </div>
                  {sportsLinePreview?.provider && (
                    <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                      Odds via {sportsLinePreview.provider}
                      {sportsLinePreview.startTime
                        ? ` · ${new Date(sportsLinePreview.startTime).toLocaleString()}`
                        : ''}
                    </div>
                  )}
                </div>

                {loadingSportsLines ? (
                  <div className="py-6 flex items-center justify-center gap-2 text-xs text-[var(--pf-muted)]">
                    <Loader2 className="w-4 h-4 animate-spin text-primary-500" />
                    Loading live odds...
                  </div>
                ) : !sportsLinePreview?.available ? (
                  <div className="p-3.5 rounded-xl bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-xs text-[var(--pf-muted)]">
                    {sportsLinePreview?.reason || 'Lines are not available yet for this matchup.'}
                  </div>
                ) : (
                  <div className="space-y-2.5">
                    {sportsLinePreview.hasSpread && (
                      <div className="p-3 rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] flex items-center justify-between gap-3">
                        <div className="min-w-0">
                          <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--pf-muted)]">
                            Spread (ATS)
                          </div>
                          <div className="text-xs font-bold mt-0.5 truncate">
                            {sportsLinePreview.homeSpreadOption} (
                            {formatAmericanOdds(sportsLinePreview.homeSpreadOdds || -110)})
                          </div>
                          <div className="text-xs font-medium text-[var(--pf-muted)] truncate">
                            {sportsLinePreview.awaySpreadOption} (
                            {formatAmericanOdds(sportsLinePreview.awaySpreadOdds || -110)})
                          </div>
                        </div>
                        {betModalMatch.spreadBet || sportsLinePreview.existingAtsBetId ? (
                          <span className="px-2.5 py-1 rounded-lg text-[11px] font-semibold bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300 shrink-0">
                            ATS Posted
                          </span>
                        ) : (
                          <button
                            type="button"
                            disabled={busyAction !== null}
                            onClick={() => void handlePostSportsMatchBet('spread')}
                            className="px-3 py-1.5 rounded-lg bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold shrink-0"
                          >
                            Post ATS
                          </button>
                        )}
                      </div>
                    )}

                    {sportsLinePreview.hasMoneyline &&
                      sportsLinePreview.homeMoneyline != null &&
                      sportsLinePreview.awayMoneyline != null && (
                        <div className="p-3 rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] flex items-center justify-between gap-3">
                          <div className="min-w-0">
                            <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--pf-muted)]">
                              Moneyline (ML)
                            </div>
                            <div className="text-xs font-bold mt-0.5 truncate">
                              {sportsLinePreview.homeTeam} (
                              {formatAmericanOdds(sportsLinePreview.homeMoneyline)})
                            </div>
                            <div className="text-xs font-medium text-[var(--pf-muted)] truncate">
                              {sportsLinePreview.awayTeam} (
                              {formatAmericanOdds(sportsLinePreview.awayMoneyline)})
                            </div>
                          </div>
                          {betModalMatch.bet || sportsLinePreview.existingMlBetId ? (
                            <span className="px-2.5 py-1 rounded-lg text-[11px] font-semibold bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300 shrink-0">
                              ML Posted
                            </span>
                          ) : (
                            <button
                              type="button"
                              disabled={busyAction !== null}
                              onClick={() => void handlePostSportsMatchBet('moneyline')}
                              className="px-3 py-1.5 rounded-lg bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold shrink-0"
                            >
                              Post ML
                            </button>
                          )}
                        </div>
                      )}

                    {sportsLinePreview.hasSpread &&
                      sportsLinePreview.hasMoneyline &&
                      !betModalMatch.spreadBet &&
                      !betModalMatch.bet &&
                      !sportsLinePreview.existingAtsBetId &&
                      !sportsLinePreview.existingMlBetId && (
                        <button
                          type="button"
                          disabled={busyAction !== null}
                          onClick={() => void handlePostSportsMatchBet('both')}
                          className="w-full py-2 rounded-xl bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white text-xs font-semibold"
                        >
                          Post Both (ATS + ML)
                        </button>
                      )}
                  </div>
                )}

                <div className="flex justify-end pt-1">
                  <button
                    type="button"
                    onClick={() => setBetModalMatch(null)}
                    className="px-3.5 py-2 rounded-xl border border-[var(--pf-border)] text-xs font-semibold"
                  >
                    Close
                  </button>
                </div>
              </div>
            ) : (
              <>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setBetOdds1('-110');
                      setBetOdds2('-110');
                    }}
                    className="flex-1 px-3 py-1.5 rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-xs font-semibold hover:border-primary-500"
                  >
                    Equal Odds (-110 / -110)
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setBetOdds1(String(betModalMatch.suggestedOdds1 || -110));
                      setBetOdds2(String(betModalMatch.suggestedOdds2 || -110));
                    }}
                    className="flex-1 px-3 py-1.5 rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-xs font-semibold hover:border-primary-500"
                  >
                    Seed-Weighted ({formatAmericanOdds(betModalMatch.suggestedOdds1)} /{' '}
                    {formatAmericanOdds(betModalMatch.suggestedOdds2)})
                  </button>
                </div>

                <form onSubmit={handleConfirmMatchBet} className="space-y-3">
                  <div>
                    <label className="block text-xs font-semibold mb-1">
                      {entrantMap.get(betModalMatch.entrant1Id || 0)?.name || 'Option 1'} Odds
                    </label>
                    <input
                      type="number"
                      value={betOdds1}
                      onChange={(e) => setBetOdds1(e.target.value)}
                      className="pf-input w-full"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-semibold mb-1">
                      {entrantMap.get(betModalMatch.entrant2Id || 0)?.name || 'Option 2'} Odds
                    </label>
                    <input
                      type="number"
                      value={betOdds2}
                      onChange={(e) => setBetOdds2(e.target.value)}
                      className="pf-input w-full"
                    />
                  </div>
                  <div className="flex justify-end gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => setBetModalMatch(null)}
                      className="px-3.5 py-2 rounded-xl border border-[var(--pf-border)] text-xs font-semibold"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      disabled={busyAction === 'open-match-bet'}
                      className="px-4 py-2 rounded-xl bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold"
                    >
                      Open Bet
                    </button>
                  </div>
                </form>
              </>
            )}
          </div>
        </div>
      )}

      {/* Championship Futures Modal (Pro) */}
      {showFuturesModal && detail && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-lg max-h-[85vh] overflow-y-auto rounded-2xl border border-[var(--pf-border)] bg-[var(--pf-card)] p-5 space-y-4 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="font-bold text-base flex items-center gap-2">
                <Sparkles className="w-4 h-4 text-amber-500" />
                Open Championship Futures ({aliveEntrants.length} Alive)
              </h3>
              <button
                type="button"
                onClick={() => setShowFuturesModal(false)}
                className="p-1 rounded-lg hover:bg-[var(--pf-card-alt)] text-[var(--pf-muted)]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => applyFuturesPreset('seed_weighted')}
                className={`flex-1 px-3 py-1.5 rounded-xl border text-xs font-semibold ${
                  futuresPreset === 'seed_weighted'
                    ? 'border-primary-500 bg-primary-500/10 text-primary-600 dark:text-primary-300'
                    : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                }`}
              >
                Seed-Weighted Preset
              </button>
              <button
                type="button"
                onClick={() => applyFuturesPreset('equal')}
                className={`flex-1 px-3 py-1.5 rounded-xl border text-xs font-semibold ${
                  futuresPreset === 'equal'
                    ? 'border-primary-500 bg-primary-500/10 text-primary-600 dark:text-primary-300'
                    : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]'
                }`}
              >
                Equal Odds Preset
              </button>
            </div>

            <form onSubmit={handleSubmitFutures} className="space-y-2.5">
              <div className="max-h-72 overflow-y-auto space-y-2 pr-1">
                {aliveEntrants.map((ent) => (
                  <div key={ent.id} className="flex items-center justify-between gap-3">
                    <span className="text-xs font-medium truncate">
                      #{ent.seed} {ent.name}
                    </span>
                    <input
                      type="number"
                      value={futuresOddsMap[ent.id] ?? ''}
                      onChange={(e) => {
                        setFuturesPreset('custom');
                        setFuturesOddsMap((prev) => ({ ...prev, [ent.id]: e.target.value }));
                      }}
                      className="pf-input w-28 text-right text-xs"
                    />
                  </div>
                ))}
              </div>
              <div className="flex items-center justify-between pt-2">
                <span className="text-[11px] text-[var(--pf-muted)] flex items-center gap-1">
                  <AlertCircle className="w-3.5 h-3.5" /> Auto-settles when champion is crowned
                </span>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => setShowFuturesModal(false)}
                    className="px-3.5 py-2 rounded-xl border border-[var(--pf-border)] text-xs font-semibold"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={busyAction === 'open-futures'}
                    className="px-4 py-2 rounded-xl bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold"
                  >
                    Open Futures
                  </button>
                </div>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
};
