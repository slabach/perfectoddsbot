import React, { useEffect, useMemo, useState } from 'react';
import { CheckCircle2, Coins, ExternalLink, Library, Lock, Megaphone, Pencil, Plus, RotateCcw, Save, Search, ShieldAlert, SlidersHorizontal, Sparkles, Trash2, Trophy, X } from 'lucide-react';
import { apiFetch } from '../../api';
import { useTranslation } from '../../i18n';
import { handleExternalLinkClick, resolveImageUrl } from '../../discordActivity';
import { CustomBetsMode, GuildCustomCardDTO, GuildMemberOption, GuildSettingsPayload, SportSubscriptionDTO, SubscriptionSportKey, TeamOption, WatchlistList } from '../../types';
import { formatCurrency } from '../../utils/currency';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';

const BOT_DISCOVERY_URL = 'https://discord.com/discovery/applications/1277792972418711632';
const BOT_STORE_URL = `${BOT_DISCOVERY_URL}/store`;

const SUB_SPORTS: Array<{ key: SubscriptionSportKey; label: string; max: number }> = [
  { key: 'nfl', label: 'NFL', max: 2 },
  { key: 'nba', label: 'NBA', max: 2 },
  { key: 'mlb', label: 'MLB', max: 2 },
  { key: 'nhl', label: 'NHL', max: 2 },
  { key: 'epl', label: 'EPL', max: 2 },
  { key: 'college', label: 'College (CFB & CBB)', max: 2 },
  { key: 'mma', label: 'UFC (Main Event)', max: 1 },
];

interface Props {
  guildId: string;
  guildName: string;
  onSettingsSaved?: () => void;
}

type ScheduleType = 'none' | 'monthly' | 'weekly';

type SettingsSubTab = 'general' | 'cards' | 'betting' | 'movieclub' | 'danger';

interface ListFormState {
  name: string;
  allowedMediaTypes: string;
  maxItemsPerUser: string;
  channelId: string;
  scheduleType: ScheduleType;
  scheduleDay: string;
  scheduleHour: string;
  scheduleTimezone: string;
  autoCreateThread: boolean;
  threadSpoiler: boolean;
  threadNameTemplate: string;
  spinCount: string;
  spinRiggingEnabled: boolean;
  weightPerTicket: string;
  maxWeightPerItem: string;
  maxBoostsPerUser: string;
}

const WEEKDAYS = [
  { value: '0', label: 'Sunday' },
  { value: '1', label: 'Monday' },
  { value: '2', label: 'Tuesday' },
  { value: '3', label: 'Wednesday' },
  { value: '4', label: 'Thursday' },
  { value: '5', label: 'Friday' },
  { value: '6', label: 'Saturday' },
];

function formatScheduleSummary(l: WatchlistList): string {
  if (!l.ScheduleType || l.ScheduleType === 'none') {
    return 'Manual only';
  }
  const hr = String(l.ScheduleHour ?? 12).padStart(2, '0');
  const tz = l.ScheduleTimezone || 'UTC';
  if (l.ScheduleType === 'weekly') {
    const dayLabel = WEEKDAYS.find((d) => d.value === String(l.ScheduleDay))?.label ?? `Day ${l.ScheduleDay}`;
    return `Weekly (${dayLabel} @ ${hr}:00 ${tz})`;
  }
  return `Monthly (Day ${l.ScheduleDay} @ ${hr}:00 ${tz})`;
}

function defaultListForm(defaultChannelId = ''): ListFormState {
  return {
    name: '',
    allowedMediaTypes: 'movie,tv',
    maxItemsPerUser: '0',
    channelId: defaultChannelId,
    scheduleType: 'none',
    scheduleDay: '1',
    scheduleHour: '12',
    scheduleTimezone: 'America/New_York',
    autoCreateThread: false,
    threadSpoiler: true,
    threadNameTemplate: '{list} #{num} -- {title}',
    spinCount: '0',
    spinRiggingEnabled: false,
    weightPerTicket: '1',
    maxWeightPerItem: '5',
    maxBoostsPerUser: '3',
  };
}

function listToForm(l: WatchlistList): ListFormState {
  const sched: ScheduleType =
    l.ScheduleType === 'weekly' || l.ScheduleType === 'monthly' ? l.ScheduleType : 'none';
  return {
    name: l.Name,
    allowedMediaTypes: l.AllowedMediaTypes || 'movie,tv',
    maxItemsPerUser: String(l.MaxItemsPerUser ?? 0),
    channelId: l.ChannelID || '',
    scheduleType: sched,
    scheduleDay: String(l.ScheduleDay ?? (sched === 'weekly' ? 5 : 1)),
    scheduleHour: String(l.ScheduleHour ?? 12),
    scheduleTimezone: l.ScheduleTimezone || 'America/New_York',
    autoCreateThread: Boolean(l.AutoCreateThread),
    threadSpoiler: l.ThreadSpoiler !== false,
    threadNameTemplate: l.ThreadNameTemplate || '{list} #{num} -- {title}',
    spinCount: String(l.SpinCount ?? 0),
    spinRiggingEnabled: Boolean(l.SpinRiggingEnabled),
    weightPerTicket: String(l.WeightPerTicket ?? 1),
    maxWeightPerItem: String(l.MaxWeightPerItem ?? 5),
    maxBoostsPerUser: String(l.MaxBoostsPerUser ?? 3),
  };
}

export const SettingsTab: React.FC<Props> = ({ guildId, guildName, onSettingsSaved }) => {
  const { t, supportedLocales } = useTranslation();
  const confirmDialog = useConfirm();
  const toast = useToast();
  const [data, setData] = useState<GuildSettingsPayload | null>(null);
  const [lists, setLists] = useState<WatchlistList[]>([]);
  const [teamsBySport, setTeamsBySport] = useState<Partial<Record<SubscriptionSportKey, TeamOption[]>>>({});
  const [teamsLoadingSport, setTeamsLoadingSport] = useState<SubscriptionSportKey | null>(null);
  const [subSport, setSubSport] = useState<SubscriptionSportKey>('nfl');
  const [teamQuery, setTeamQuery] = useState('');
  const [selectedAddTeamId, setSelectedAddTeamId] = useState('');
  const [mutatingSub, setMutatingSub] = useState(false);
  const [startingTrial, setStartingTrial] = useState(false);
  const [testingDrop, setTestingDrop] = useState(false);
  const [dropChannelQuery, setDropChannelQuery] = useState('');
  const [dropChannelMenuOpen, setDropChannelMenuOpen] = useState(false);
  const [customCards, setCustomCards] = useState<GuildCustomCardDTO[]>([]);
  const [customCardsMax, setCustomCardsMax] = useState(25);
  const [editingCustomCardId, setEditingCustomCardId] = useState<number | null>(null);
  const [ccName, setCcName] = useState('');
  const [ccDesc, setCcDesc] = useState('');
  const [ccFlavor, setCcFlavor] = useState('');
  const [ccRarity, setCcRarity] = useState('Common');
  const [ccEffectType, setCcEffectType] = useState('gain_points');
  const [ccEffectValue, setCcEffectValue] = useState('50');
  const [ccWeight, setCcWeight] = useState('10');
  const [ccEnabled, setCcEnabled] = useState(true);
  const [savingCustomCard, setSavingCustomCard] = useState(false);
  const [showCustomCardForm, setShowCustomCardForm] = useState(false);
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [savingList, setSavingList] = useState(false);
  const [creatingList, setCreatingList] = useState(false);
  const [wipeConfirmName, setWipeConfirmName] = useState('');
  const [wipingServer, setWipingServer] = useState(false);
  const [members, setMembers] = useState<GuildMemberOption[]>([]);
  const [membersLoading, setMembersLoading] = useState(false);
  const [giveMemberId, setGiveMemberId] = useState('');
  const [giveAmount, setGiveAmount] = useState('');
  const [givingPoints, setGivingPoints] = useState(false);
  const [resetAmount, setResetAmount] = useState('1000');
  const [resettingPoints, setResettingPoints] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [subTab, setSubTab] = useState<SettingsSubTab>('general');

  // Create new list form (collapsed behind button so it's never confused with editing an existing list)
  const [showCreateList, setShowCreateList] = useState(false);
  const [createForm, setCreateForm] = useState<ListFormState>(() => defaultListForm());

  // Inline edit form for an existing list (including the default Watchlist)
  const [editingListId, setEditingListId] = useState<number | null>(null);
  const [editForm, setEditForm] = useState<ListFormState>(() => defaultListForm());

  const loadMembers = async () => {
    setMembersLoading(true);
    try {
      const mRes = await apiFetch<{ members: GuildMemberOption[] }>(`/api/guilds/${guildId}/members`);
      setMembers(mRes.members || []);
    } catch {
      setMembers([]);
    } finally {
      setMembersLoading(false);
    }
  };

  const loadLists = async () => {
    try {
      const lRes = await apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`);
      setLists(lRes.lists || []);
    } catch {
      setLists([]);
    }
  };

  const load = async () => {
    setLoadError(null);
    try {
      const sRes = await apiFetch<GuildSettingsPayload>(`/api/guilds/${guildId}/settings`);
      setData(sRes);
      setDirty(false);
      setResetAmount(String(sRes.settings.startingPoints > 0 ? sRes.settings.startingPoints : 1000));
      void loadMembers();
      if (sRes.settings.watchlistExpansion) {
        await loadLists();
      } else {
        setLists([]);
      }
      try {
        const ccRes = await apiFetch<{ cards: GuildCustomCardDTO[]; maxCards: number }>(`/api/guilds/${guildId}/cards/custom`);
        setCustomCards(ccRes.cards || []);
        if (ccRes.maxCards > 0) setCustomCardsMax(ccRes.maxCards);
      } catch {
        setCustomCards([]);
      }
    } catch (e: any) {
      setLoadError(e.message);
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId]);

  useEffect(() => {
    if (subSport === 'mma') return;
    if (teamsBySport[subSport]) return;
    setTeamsLoadingSport(subSport);
    apiFetch<{ teams: TeamOption[] }>(`/api/teams?sport=${subSport}`)
      .then((res) => {
        setTeamsBySport((prev) => ({ ...prev, [subSport]: res.teams || [] }));
      })
      .catch((e: any) => toast.error(e.message || `Unable to load ${subSport.toUpperCase()} teams`))
      .finally(() => setTeamsLoadingSport(null));
  }, [subSport, teamsBySport, toast]);

  const activeTeams = teamsBySport[subSport] || [];

  const filteredTeams = useMemo(() => {
    const q = teamQuery.trim().toLowerCase();
    if (!q) return activeTeams;
    return activeTeams.filter((t) => {
      const fullName = `${t.name} ${t.mascot}`.trim().toLowerCase();
      return (
        t.name.toLowerCase().includes(q) ||
        (t.shortName || '').toLowerCase().includes(q) ||
        t.mascot.toLowerCase().includes(q) ||
        fullName.includes(q) ||
        t.conference.toLowerCase().includes(q) ||
        t.abbreviation.toLowerCase().includes(q)
      );
    });
  }, [activeTeams, teamQuery]);

  const sportSubscriptions: SportSubscriptionDTO[] = data?.sportSubscriptions || [];

  const handleAddSubscription = async (sport: SubscriptionSportKey, team?: TeamOption) => {
    setMutatingSub(true);
    try {
      const payload =
        sport === 'mma'
          ? { sport: 'mma', teamId: 'main_event', teamName: 'UFC Main Event', logoUrl: '' }
          : {
              sport,
              teamId: team?.id || team?.name || '',
              teamName: team?.name || '',
              logoUrl: team?.logoUrl || '',
            };
      const res = await apiFetch<{ sportSubscriptions: SportSubscriptionDTO[] }>(
        `/api/guilds/${guildId}/sport-subscriptions`,
        {
          method: 'POST',
          body: JSON.stringify(payload),
        }
      );
      setData((prev) => (prev ? { ...prev, sportSubscriptions: res.sportSubscriptions || [] } : prev));
      setSelectedAddTeamId('');
      toast.success(
        sport === 'mma'
          ? 'UFC Main Event auto-betting enabled!'
          : `Subscribed to ${payload.teamName} (${sport.toUpperCase()})!`
      );
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to add subscription');
    } finally {
      setMutatingSub(false);
    }
  };

  const handleRemoveSubscription = async (subId: number) => {
    setMutatingSub(true);
    try {
      const res = await apiFetch<{ sportSubscriptions: SportSubscriptionDTO[] }>(
        `/api/guilds/${guildId}/sport-subscriptions/${subId}`,
        { method: 'DELETE' }
      );
      setData((prev) => (prev ? { ...prev, sportSubscriptions: res.sportSubscriptions || [] } : prev));
      toast.success('Sports subscription removed.');
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to remove subscription');
    } finally {
      setMutatingSub(false);
    }
  };

  const handleStartTrial = async () => {
    setStartingTrial(true);
    try {
      const res = await apiFetch<{ premiumTrialEndsAt: string }>(
        `/api/guilds/${guildId}/premium/start-trial`,
        { method: 'POST' }
      );
      toast.success(`14-Day All-Sports Premium trial activated! Full access enabled until ${new Date(res.premiumTrialEndsAt).toLocaleDateString()}.`);
      await load();
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to activate trial');
    } finally {
      setStartingTrial(false);
    }
  };

  const handleSendTestDrop = async (channelId?: string, mode?: string) => {
    if (testingDrop) return;
    setTestingDrop(true);
    try {
      const res = await apiFetch<{ ok: boolean; channelId: string }>(`/api/guilds/${guildId}/economy/test-drop`, {
        method: 'POST',
        body: JSON.stringify({ channelId: channelId || '', mode: mode || '' }),
      });
      const chName = data?.channels.find((c) => c.id === res.channelId)?.name;
      toast.success(chName ? `Sent test chat drop to #${chName}!` : 'Sent test chat drop!');
    } catch (err: any) {
      toast.error(err.message || 'Failed to send test chat drop');
    } finally {
      setTestingDrop(false);
    }
  };

  const resetCustomCardForm = () => {
    setEditingCustomCardId(null);
    setCcName('');
    setCcDesc('');
    setCcFlavor('');
    setCcRarity('Common');
    setCcEffectType('gain_points');
    setCcEffectValue('50');
    setCcWeight('10');
    setCcEnabled(true);
    setShowCustomCardForm(false);
  };

  const handleSaveCustomCard = async () => {
    if (savingCustomCard) return;
    if (!ccName.trim() || !ccDesc.trim()) {
      toast.error('Card name and description are required.');
      return;
    }
    setSavingCustomCard(true);
    try {
      const payload = {
        name: ccName.trim(),
        description: ccDesc.trim(),
        flavorText: ccFlavor.trim(),
        rarity: ccRarity,
        effectType: ccEffectType,
        effectValue: ccEffectType === 'flavor_only' ? 0 : parseFloat(ccEffectValue) || 0,
        weight: Math.min(100, Math.max(1, parseInt(ccWeight, 10) || 10)),
        enabled: ccEnabled,
      };
      if (editingCustomCardId) {
        await apiFetch(`/api/guilds/${guildId}/cards/custom/${editingCustomCardId}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        toast.success('Updated custom server card.');
      } else {
        await apiFetch(`/api/guilds/${guildId}/cards/custom`, {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast.success('Added custom server card to /draw-card!');
      }
      resetCustomCardForm();
      const ccRes = await apiFetch<{ cards: GuildCustomCardDTO[]; maxCards: number }>(`/api/guilds/${guildId}/cards/custom`);
      setCustomCards(ccRes.cards || []);
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to save custom card');
    } finally {
      setSavingCustomCard(false);
    }
  };

  const handleDeleteCustomCard = async (card: GuildCustomCardDTO) => {
    const ok = await confirmDialog({
      eyebrow: 'Delete Custom Card',
      title: `Delete "${card.name}"?`,
      message: 'This removes the custom card from your server deck.',
      confirmLabel: 'Delete Card',
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/cards/custom/${card.id}`, { method: 'DELETE' });
      setCustomCards((prev) => prev.filter((c) => c.id !== card.id));
      toast.success(`Deleted ${card.name}.`);
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to delete custom card');
    }
  };

  const updateField = (key: string, val: any) => {
    if (!data) return;
    setData({ ...data, settings: { ...data.settings, [key]: val } });
    setDirty(true);
  };

  const applyScheduleTypeChange = (
    prev: ListFormState,
    nextType: ScheduleType
  ): ListFormState => {
    const parsedDay = parseInt(prev.scheduleDay, 10);
    let nextDay = prev.scheduleDay;
    if (nextType === 'weekly' && (Number.isNaN(parsedDay) || parsedDay < 0 || parsedDay > 6)) {
      nextDay = '5';
    } else if (nextType === 'monthly' && (Number.isNaN(parsedDay) || parsedDay < 1 || parsedDay > 28)) {
      nextDay = '1';
    }
    return { ...prev, scheduleType: nextType, scheduleDay: nextDay };
  };

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!data) return;
    setSaving(true);
    try {
      const {
        watchlistExpansion,
        watchlistClubName,
        watchlistChannelId,
        watchlistRegion,
        watchlistRewardAdd,
        watchlistRewardVote,
        watchlistRewardRate,
        betChannelId,
        cardChannelId,
        pointsPerMessage,
        startingPoints,
        cardDrawingEnabled,
        broadcastAnnouncementsEnabled,
        customBetsMode,
        customBetRoleIds,
        language,
        currencyName,
        currencyEmoji,
        dailyBaseReward,
        storeFulfillmentChannelId,
        cardStorePriceMultiplier,
        chatDropsEnabled,
        chatDropChannelIds,
        chatDropMode,
        chatDropCooldownMinutes,
        chatDropMessageThreshold,
        chatDropRewardMin,
        chatDropRewardMax,
        chatDropMaxClaims,
        weeklyQuestsEnabled,
        weeklyQuestRewardMultiplier,
      } = data.settings;

      const payload: Record<string, unknown> = {
        watchlistExpansion,
        watchlistClubName: (watchlistClubName || '').trim(),
        watchlistChannelId,
        watchlistRegion,
        watchlistRewardAdd,
        watchlistRewardVote,
        watchlistRewardRate,
        betChannelId,
        cardChannelId,
        pointsPerMessage,
        startingPoints,
        cardDrawingEnabled,
        broadcastAnnouncementsEnabled,
        customBetsMode,
        customBetRoleIds,
        language,
        dailyBaseReward: dailyBaseReward ?? 25,
        storeFulfillmentChannelId: storeFulfillmentChannelId ?? '',
        cardStorePriceMultiplier: cardStorePriceMultiplier ?? 1,
        chatDropsEnabled: Boolean(chatDropsEnabled),
        chatDropChannelIds: chatDropChannelIds ?? [],
        chatDropMode: chatDropMode || 'mixed',
        chatDropCooldownMinutes: chatDropCooldownMinutes ?? 30,
        chatDropMessageThreshold: chatDropMessageThreshold ?? 20,
        chatDropRewardMin: chatDropRewardMin ?? 15,
        chatDropRewardMax: chatDropRewardMax ?? 45,
        chatDropMaxClaims: chatDropMaxClaims ?? 1,
        weeklyQuestsEnabled: weeklyQuestsEnabled !== false,
        weeklyQuestRewardMultiplier: weeklyQuestRewardMultiplier ?? 1,
      };
      if (data.settings.premiumEnabled) {
        payload.currencyName = currencyName ?? '';
        payload.currencyEmoji = currencyEmoji ?? '';
      }

      const updated = await apiFetch<GuildSettingsPayload>(`/api/guilds/${guildId}/settings`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      });
      setData(updated);
      setDirty(false);
      toast.success('Server settings saved.');
      onSettingsSaved?.();
      if (updated.settings.watchlistExpansion) {
        void loadLists();
      } else {
        setLists([]);
      }
    } catch (err: any) {
      toast.error(err.message || 'Failed to save settings');
    } finally {
      setSaving(false);
    }
  };

  const handleCreateList = async (e: React.FormEvent) => {
    e.preventDefault();
    if (creatingList) return;
    setCreatingList(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/lists`, {
        method: 'POST',
        body: JSON.stringify({
          name: createForm.name,
          allowedMediaTypes: createForm.allowedMediaTypes,
          maxItemsPerUser: parseInt(createForm.maxItemsPerUser, 10) || 0,
          scheduleType: createForm.scheduleType,
          scheduleDay: createForm.scheduleType === 'none' ? 1 : parseInt(createForm.scheduleDay, 10) || 0,
          scheduleHour: createForm.scheduleType === 'none' ? 12 : parseInt(createForm.scheduleHour, 10) || 0,
          scheduleTimezone: createForm.scheduleTimezone,
          channelId: createForm.channelId || data?.settings.watchlistChannelId || '',
          autoCreateThread: createForm.autoCreateThread,
          threadSpoiler: createForm.threadSpoiler,
          threadNameTemplate: createForm.threadNameTemplate,
          spinCount: Math.max(0, parseInt(createForm.spinCount, 10) || 0),
          spinRiggingEnabled: createForm.spinRiggingEnabled,
          weightPerTicket: parseFloat(createForm.weightPerTicket) || 1,
          maxWeightPerItem: parseFloat(createForm.maxWeightPerItem) || 5,
          maxBoostsPerUser: Math.max(1, parseInt(createForm.maxBoostsPerUser, 10) || 3),
        }),
      });
      setCreateForm(defaultListForm());
      setShowCreateList(false);
      toast.success('Named list created.');
      void loadLists();
    } catch (err: any) {
      toast.error(err.message || 'Failed to create list');
    } finally {
      setCreatingList(false);
    }
  };

  const startEditingList = (l: WatchlistList) => {
    setEditingListId(l.ID);
    setEditForm(listToForm(l));
  };

  const handleSaveListEdit = async (e: React.FormEvent, listId: number) => {
    e.preventDefault();
    setSavingList(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/lists/${listId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: editForm.name,
          allowedMediaTypes: editForm.allowedMediaTypes,
          maxItemsPerUser: parseInt(editForm.maxItemsPerUser, 10) || 0,
          channelId: editForm.channelId,
          scheduleType: editForm.scheduleType,
          scheduleDay: editForm.scheduleType === 'none' ? 1 : parseInt(editForm.scheduleDay, 10) || 0,
          scheduleHour: editForm.scheduleType === 'none' ? 12 : parseInt(editForm.scheduleHour, 10) || 0,
          scheduleTimezone: editForm.scheduleTimezone,
          autoCreateThread: editForm.autoCreateThread,
          threadSpoiler: editForm.threadSpoiler,
          threadNameTemplate: editForm.threadNameTemplate,
          spinCount: Math.max(0, parseInt(editForm.spinCount, 10) || 0),
          spinRiggingEnabled: editForm.spinRiggingEnabled,
          weightPerTicket: parseFloat(editForm.weightPerTicket) || 1,
          maxWeightPerItem: parseFloat(editForm.maxWeightPerItem) || 5,
          maxBoostsPerUser: Math.max(1, parseInt(editForm.maxBoostsPerUser, 10) || 3),
        }),
      });
      setEditingListId(null);
      toast.success('Watchlist settings & spin schedule updated.');
      void loadLists();
    } catch (err: any) {
      toast.error(err.message || 'Failed to update list');
    } finally {
      setSavingList(false);
    }
  };

  const handleSetDefault = async (listId: number) => {
    try {
      await apiFetch(`/api/guilds/${guildId}/lists/${listId}`, {
        method: 'PATCH',
        body: JSON.stringify({ isDefault: true }),
      });
      void loadLists();
    } catch (err: any) {
      toast.error(err.message || 'Failed to set default list');
    }
  };

  const handleDeleteList = async (list: WatchlistList) => {
    const ok = await confirmDialog({
      eyebrow: 'Delete Watchlist',
      title: `Delete "${list.Name}"?`,
      message: `Permanently delete the list "${list.Name}" and all of its items? This cannot be undone.`,
      confirmLabel: 'Delete List',
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/lists/${list.ID}`, { method: 'DELETE' });
      if (editingListId === list.ID) setEditingListId(null);
      void loadLists();
    } catch (err: any) {
      toast.error(err.message || 'Failed to delete list');
    }
  };

  const handleGivePoints = async () => {
    const amt = Number(giveAmount);
    if (!giveMemberId) {
      toast.error('Select a member to give or adjust points.');
      return;
    }
    if (!Number.isFinite(amt) || amt === 0) {
      toast.error('Enter a non-zero point amount (positive to award, negative to deduct).');
      return;
    }
    setGivingPoints(true);
    try {
      const res = await apiFetch<{ username: string; newPoints: number }>(
        `/api/guilds/${guildId}/points/give`,
        {
          method: 'POST',
          body: JSON.stringify({ discordId: giveMemberId, amount: amt }),
        }
      );
      setGiveAmount('');
      toast.success(`Adjusted ${res.username}'s balance (${amt > 0 ? `+${amt}` : amt}) — new balance: ${formatCurrency(res.newPoints, data?.settings)}.`);
      await loadMembers();
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to adjust member points');
    } finally {
      setGivingPoints(false);
    }
  };

  const handleResetPoints = async () => {
    const amt = Number(resetAmount);
    if (!Number.isFinite(amt) || amt < 0) {
      toast.error('Reset amount must be 0 or greater.');
      return;
    }
    const ok = await confirmDialog({
      eyebrow: 'Reset Server Economy',
      title: `Reset all members' balances to ${formatCurrency(amt, data?.settings)}?`,
      message: `Every member in "${guildName}" will have their current balance overwritten with ${formatCurrency(amt, data?.settings)}. Open bets and historical stats are unaffected.`,
      confirmLabel: 'Reset All Balances',
      tone: 'danger',
    });
    if (!ok) return;

    setResettingPoints(true);
    try {
      const res = await apiFetch<{ amount: number; usersUpdated: number }>(
        `/api/guilds/${guildId}/points/reset`,
        {
          method: 'POST',
          body: JSON.stringify({ amount: amt }),
        }
      );
      toast.success(`Reset all members' balances to ${formatCurrency(res.amount, data?.settings)} (${res.usersUpdated} updated).`);
      await loadMembers();
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to reset points');
    } finally {
      setResettingPoints(false);
    }
  };

  const handleDangerWipeServer = async () => {
    if (!data) return;
    const premiumNote = data.settings.premiumEnabled
      ? '\n\nNote: This does not cancel your Premium subscription. If you are subscribed, please cancel in the Discord App Store.'
      : '';
    const ok = await confirmDialog({
      eyebrow: 'Danger Zone',
      title: `Delete All Data for "${guildName}"?`,
      message: `This will permanently delete all server bets, parlays, member points & stats, card inventories & history, watchlists, ratings, polls, activity logs, channel settings, and public share link for "${guildName}". This cannot be undone.${premiumNote}`,
      confirmLabel: 'Delete All Server Data',
      tone: 'danger',
    });
    if (!ok) return;

    setWipingServer(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/danger/server`, {
        method: 'DELETE',
        body: JSON.stringify({ confirmName: wipeConfirmName }),
      });
      setWipeConfirmName('');
      toast.success(
        data.settings.premiumEnabled
          ? `All server data for "${guildName}" has been deleted. Reminder: this does not cancel your Premium subscription — cancel in the Discord App Store if needed.`
          : `All server data for "${guildName}" has been permanently deleted.`
      );
      await load();
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to delete server data');
    } finally {
      setWipingServer(false);
    }
  };

  const renderListFields = (
    form: ListFormState,
    setForm: React.Dispatch<React.SetStateAction<ListFormState>>,
    showChannelOverride: boolean
  ) => (
    <>
      <div className={`grid grid-cols-1 ${showChannelOverride ? 'md:grid-cols-4' : 'md:grid-cols-3'} gap-3.5`}>
        <div>
          <label className="text-xs font-medium block mb-1">List Name</label>
          <input
            required
            value={form.name}
            onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
            placeholder="e.g., Movie Club"
            className="pf-input w-full px-3 py-2 text-sm"
          />
          <p className="text-[11px] text-[var(--pf-muted)] mt-1">
            Name shown in Discord commands and the console.
          </p>
        </div>

        <div>
          <label className="text-xs font-medium block mb-1">Allowed Media Types</label>
          <select
            value={form.allowedMediaTypes}
            onChange={(e) => setForm((f) => ({ ...f, allowedMediaTypes: e.target.value }))}
            className="pf-input w-full px-3 py-2 text-sm"
          >
            <option value="movie,tv">Movies & TV Shows</option>
            <option value="movie">Movies Only</option>
            <option value="tv">TV Shows Only</option>
            <option value="book">Books Only</option>
            <option value="movie,tv,book">Movies, TV Shows & Books</option>
          </select>
          <p className="text-[11px] text-[var(--pf-muted)] mt-1">
            Restricts what members can add to this list.
          </p>
        </div>

        <div>
          <label className="text-xs font-medium block mb-1">Max Active Picks / User</label>
          <input
            type="number"
            min={0}
            value={form.maxItemsPerUser}
            onChange={(e) => setForm((f) => ({ ...f, maxItemsPerUser: e.target.value }))}
            className="pf-input w-full px-3 py-2 text-sm"
          />
          <p className="text-[11px] text-[var(--pf-muted)] mt-1">
            Max unwatched picks per member. Set to <code>0</code> for unlimited.
          </p>
        </div>

        {showChannelOverride && data && (
          <div>
            <label className="text-xs font-medium block mb-1">Announcement Channel</label>
            <select
              value={form.channelId}
              onChange={(e) => setForm((f) => ({ ...f, channelId: e.target.value }))}
              className="pf-input w-full px-3 py-2 text-sm"
            >
              <option value="">Use Default Watchlist Channel</option>
              {data.channels.map((ch) => (
                <option key={ch.id} value={ch.id}>
                  #{ch.name}
                </option>
              ))}
            </select>
            <p className="text-[11px] text-[var(--pf-muted)] mt-1">
              Channel where this list&apos;s auto-spins post.
            </p>
          </div>
        )}
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-4 gap-3.5">
        <div>
          <label className="text-xs font-medium block mb-1">Wheel Spin Schedule</label>
          <select
            value={form.scheduleType}
            onChange={(e) => setForm((f) => applyScheduleTypeChange(f, e.target.value as ScheduleType))}
            className="pf-input w-full px-3 py-2 text-sm"
          >
            <option value="none">Manual Spin Only</option>
            <option value="weekly">Weekly Auto-Spin</option>
            <option value="monthly">Monthly Auto-Spin</option>
          </select>
          <p className="text-[11px] text-[var(--pf-muted)] mt-1">
            Automatically spin the wheel on a recurring cadence.
          </p>
        </div>

        {form.scheduleType === 'none' ? (
          <div className="sm:col-span-1 md:col-span-3 flex items-center text-xs text-[var(--pf-muted)] rounded-md border border-dashed border-[var(--pf-border)] px-3.5 py-2.5">
            Manual mode — admins can spin this list anytime from the Polls &amp; Spins tab or via{' '}
            <code className="ml-1">/watchlist spin</code>.
          </div>
        ) : (
          <>
            <div>
              <label className="text-xs font-medium block mb-1">
                {form.scheduleType === 'weekly' ? 'Day of Week' : 'Day of Month (1–28)'}
              </label>
              {form.scheduleType === 'weekly' ? (
                <select
                  value={form.scheduleDay}
                  onChange={(e) => setForm((f) => ({ ...f, scheduleDay: e.target.value }))}
                  className="pf-input w-full px-3 py-2 text-sm"
                >
                  {WEEKDAYS.map((d) => (
                    <option key={d.value} value={d.value}>
                      {d.label}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  type="number"
                  min={1}
                  max={28}
                  value={form.scheduleDay}
                  onChange={(e) => setForm((f) => ({ ...f, scheduleDay: e.target.value }))}
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              )}
              <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                {form.scheduleType === 'weekly'
                  ? 'Weekday when the wheel spins.'
                  : 'Calendar day (1–28) each month.'}
              </p>
            </div>

            <div>
              <label className="text-xs font-medium block mb-1">Spin Hour (24h)</label>
              <input
                type="number"
                min={0}
                max={23}
                value={form.scheduleHour}
                onChange={(e) => setForm((f) => ({ ...f, scheduleHour: e.target.value }))}
                className="pf-input w-full px-3 py-2 text-sm"
              />
              <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                0–23 (e.g., 12 = noon, 19 = 7 PM).
              </p>
            </div>

            <div>
              <label className="text-xs font-medium block mb-1">Timezone (IANA)</label>
              <input
                value={form.scheduleTimezone}
                onChange={(e) => setForm((f) => ({ ...f, scheduleTimezone: e.target.value }))}
                placeholder="America/New_York"
                className="pf-input w-full px-3 py-2 text-sm"
              />
              <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                e.g., America/New_York, America/Chicago, UTC.
              </p>
            </div>
          </>
        )}
      </div>

      {/* Discussion Thread Automation */}
      <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-3">
        <label className="flex items-start justify-between gap-3 cursor-pointer">
          <div>
            <div className="text-xs font-semibold">Auto-Create Discussion Thread on Wheel Spin</div>
            <div className="text-[11px] text-[var(--pf-muted)]">
              Automatically opens a public thread directly off the Wheel Spin Winner message for movie discussion.
            </div>
          </div>
          <input
            type="checkbox"
            className="mt-0.5"
            checked={form.autoCreateThread}
            onChange={(e) => setForm((f) => ({ ...f, autoCreateThread: e.target.checked }))}
          />
        </label>

        {form.autoCreateThread && (
          <div className="pt-2 border-t border-[var(--pf-border)] space-y-3">
            <label className="flex items-start justify-between gap-3 cursor-pointer">
              <div>
                <div className="text-xs font-medium">Mark as Spoiler Channel</div>
                <div className="text-[11px] text-[var(--pf-muted)]">
                  Sets Discord&apos;s Spoiler Channel flag so discussion stays hidden until members opt in (requires Manage Threads permission).
                </div>
              </div>
              <input
                type="checkbox"
                className="mt-0.5"
                checked={form.threadSpoiler}
                onChange={(e) => setForm((f) => ({ ...f, threadSpoiler: e.target.checked }))}
              />
            </label>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
              <div className="md:col-span-2">
                <label className="text-xs font-medium block mb-1">Thread Name Template</label>
                <input
                  value={form.threadNameTemplate}
                  onChange={(e) => setForm((f) => ({ ...f, threadNameTemplate: e.target.value }))}
                  placeholder="DPF Movie Club #{num} -- {title}"
                  className="pf-input w-full px-3 py-1.5 text-sm"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Placeholders: <code>{'{list}'}</code>, <code>{'{num}'}</code>, <code>{'{title}'}</code>,{' '}
                  <code>{'{year}'}</code> • Preview:{' '}
                  <span className="font-medium text-[var(--pf-text)]">
                    {(form.threadNameTemplate || '{list} #{num} -- {title}')
                      .replace(/\{list\}/g, form.name || 'Watchlist')
                      .replace(/\{num\}/g, String((parseInt(form.spinCount, 10) || 0) + 1))
                      .replace(/\{title\}/g, 'Blade Runner 2049')
                      .replace(/\{year\}/g, '2017')}
                  </span>
                </p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">Completed Spins</label>
                <input
                  type="number"
                  min={0}
                  value={form.spinCount}
                  onChange={(e) => setForm((f) => ({ ...f, spinCount: e.target.value }))}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Next spin will be <strong>#{(parseInt(form.spinCount, 10) || 0) + 1}</strong>.
                </p>
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Wheel Boost Tickets Config */}
      <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-3">
        <label className="flex items-start justify-between gap-3 cursor-pointer">
          <div>
            <div className="text-xs font-semibold">Allow Store Wheel Boost Tickets</div>
            <div className="text-[11px] text-[var(--pf-muted)]">
              Let members apply Wheel Boost Tickets from the Store to raise a queued title&apos;s spin odds. (Mutually exclusive with Spin Prediction Pools; all boosts reset after each spin.)
            </div>
          </div>
          <input
            type="checkbox"
            className="mt-0.5"
            checked={form.spinRiggingEnabled}
            onChange={(e) => setForm((f) => ({ ...f, spinRiggingEnabled: e.target.checked }))}
          />
        </label>

        {form.spinRiggingEnabled && (
          <div className="pt-2 border-t border-[var(--pf-border)] grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label className="text-xs font-medium block mb-1">Weight / Ticket</label>
              <input
                type="number"
                step="0.25"
                min="0.25"
                max="10"
                value={form.weightPerTicket}
                onChange={(e) => setForm((f) => ({ ...f, weightPerTicket: e.target.value }))}
                className="pf-input w-full px-3 py-1.5 text-sm"
              />
            </div>
            <div>
              <label className="text-xs font-medium block mb-1">Max Weight / Title</label>
              <input
                type="number"
                step="0.5"
                min="1"
                max="50"
                value={form.maxWeightPerItem}
                onChange={(e) => setForm((f) => ({ ...f, maxWeightPerItem: e.target.value }))}
                className="pf-input w-full px-3 py-1.5 text-sm"
              />
            </div>
            <div>
              <label className="text-xs font-medium block mb-1">Max Boosts / User</label>
              <input
                type="number"
                min="1"
                max="50"
                value={form.maxBoostsPerUser}
                onChange={(e) => setForm((f) => ({ ...f, maxBoostsPerUser: e.target.value }))}
                className="pf-input w-full px-3 py-1.5 text-sm"
              />
            </div>
          </div>
        )}
      </div>
    </>
  );

  const [showReviewedAlerts, setShowReviewedAlerts] = useState(false);
  const [dismissingAlertId, setDismissingAlertId] = useState<number | null>(null);
  const [dismissingAllAlerts, setDismissingAllAlerts] = useState(false);

  const toggleCustomBetRole = (roleId: string) => {
    if (!data) return;
    const current = data.settings.customBetRoleIds || [];
    const next = current.includes(roleId)
      ? current.filter((id) => id !== roleId)
      : [...current, roleId];
    updateField('customBetRoleIds', next);
  };

  const handleDismissAlert = async (alertId: number) => {
    setDismissingAlertId(alertId);
    try {
      await apiFetch(`/api/guilds/${guildId}/integrity-alerts/${alertId}/dismiss`, {
        method: 'POST',
      });
      setData((prev) =>
        prev
          ? {
              ...prev,
              betIntegrityAlerts: (prev.betIntegrityAlerts || []).map((a) =>
                a.id === alertId ? { ...a, reviewed: true } : a
              ),
            }
          : prev
      );
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to dismiss alert');
    } finally {
      setDismissingAlertId(null);
    }
  };

  const handleDismissAllAlerts = async () => {
    setDismissingAllAlerts(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/integrity-alerts/dismiss-all`, {
        method: 'POST',
      });
      setData((prev) =>
        prev
          ? {
              ...prev,
              betIntegrityAlerts: (prev.betIntegrityAlerts || []).map((a) => ({
                ...a,
                reviewed: true,
              })),
            }
          : prev
      );
      onSettingsSaved?.();
    } catch (err: any) {
      toast.error(err.message || 'Failed to dismiss alerts');
    } finally {
      setDismissingAllAlerts(false);
    }
  };

  if (!data) {
    return loadError ? (
      <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">{loadError}</div>
    ) : (
      <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading settings...</div>
    );
  }
  const s = data.settings;

  const paidExpansions = [
    {
      key: 'tarotExpansion',
      label: 'Tarot Card Expansion',
      desc: 'Unlocks the Tarot deck set in the server card pool.',
      enabled: s.tarotExpansion,
    },
    {
      key: 'collegiateExpansion',
      label: 'Collegiate Card Expansion',
      desc: 'Unlocks College Sports-themed modifier cards.',
      enabled: s.collegiateExpansion,
    },
    {
      key: 'syndicateExpansion',
      label: 'Syndicate Card Expansion',
      desc: 'Unlocks high-stakes Syndicate cards.',
      enabled: s.syndicateExpansion,
    },
  ];

  const openAlertCount = (data.betIntegrityAlerts || []).filter((a) => !a.reviewed).length;

  const subTabs: Array<{
    key: SettingsSubTab;
    label: string;
    icon: React.ComponentType<{ className?: string }>;
    badge?: number;
  }> = [
    { key: 'general', label: 'General', icon: SlidersHorizontal },
    { key: 'cards', label: 'Cards', icon: Sparkles },
    { key: 'betting', label: 'Betting', icon: Trophy, badge: openAlertCount },
    { key: 'movieclub', label: (s.watchlistClubName || '').trim() || 'Clubs & Watchlist', icon: Library },
    { key: 'danger', label: 'Danger Zone', icon: ShieldAlert },
  ];

  const renderChannelOptions = () =>
    data.channels.map((ch) => (
      <option key={ch.id} value={ch.id}>
        #{ch.name}
      </option>
    ));

  return (
    <div className="space-y-4">
      {/* Settings Sub-Tabs */}
      <div className="flex flex-wrap gap-1.5">
        {subTabs.map((t) => {
          const Icon = t.icon;
          const active = subTab === t.key;
          return (
            <button
              key={t.key}
              type="button"
              onClick={() => setSubTab(t.key)}
              className={`inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-semibold transition cursor-pointer ${
                active
                  ? t.key === 'danger'
                    ? 'bg-pf-loss text-white'
                    : 'bg-primary-500 text-white'
                  : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Icon className="w-3.5 h-3.5" />
              {t.label}
              {t.badge ? (
                <span className="ml-0.5 min-w-[18px] px-1.5 rounded-full text-[10px] font-bold bg-red-500 text-white text-center">
                  {t.badge}
                </span>
              ) : null}
            </button>
          );
        })}
      </div>

      {subTab !== 'danger' && (
      <form onSubmit={handleSaveSettings} className="space-y-4">
        {/* Sticky Server Settings Action Bar */}
        <div className="sticky top-[60px] sm:top-[72px] z-20 pf-card px-4 sm:px-5 py-3 sm:py-3.5 shadow-sm flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <h2 className="pf-display text-sm font-bold">Server Settings</h2>
              {dirty && (
                <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-amber-100 dark:bg-pf-heat/20 text-amber-900 dark:text-amber-300">
                  Unsaved changes
                </span>
              )}
            </div>
            <p className="text-xs text-[var(--pf-muted)] mt-0.5">
              Changes across General, Cards, Betting, and Clubs save together.
            </p>
          </div>
          <button
            disabled={saving}
            type="submit"
            className="w-full sm:w-auto justify-center inline-flex items-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold px-4 py-2 transition cursor-pointer shrink-0"
          >
            <Save className="w-4 h-4" /> {saving ? 'Saving...' : 'Save Server Settings'}
          </button>
        </div>

        {/* General: Economy & Payouts */}
        {subTab === 'general' && (
          <div className="pf-card p-5 space-y-4">
            <div className="pf-micro text-secondary-400">Economy &amp; Payouts</div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label className="text-xs font-medium block mb-1">Betting Payout Channel</label>
                <select
                  value={s.betChannelId}
                  onChange={(e) => updateField('betChannelId', e.target.value)}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                >
                  <option value="">Not set</option>
                  {renderChannelOptions()}
                </select>
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Where new server bets and resolved payout summaries are posted.
                </p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">Points / Message</label>
                <input
                  type="number"
                  step="0.1"
                  min="0"
                  value={s.pointsPerMessage}
                  onChange={(e) => updateField('pointsPerMessage', parseFloat(e.target.value) || 0)}
                  onBlur={() => updateField('pointsPerMessage', Math.max(0, Number(s.pointsPerMessage) || 0))}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">Base points earned per chat message.</p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">Starting Points</label>
                <input
                  type="number"
                  step="10"
                  min="0"
                  value={s.startingPoints}
                  onChange={(e) => updateField('startingPoints', parseFloat(e.target.value) || 0)}
                  onBlur={() => updateField('startingPoints', Math.max(0, Number(s.startingPoints) || 0))}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">Initial balance for new members.</p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">Daily Check-In Base Reward</label>
                <input
                  type="number"
                  step="1"
                  min="1"
                  value={s.dailyBaseReward ?? 25}
                  onChange={(e) => updateField('dailyBaseReward', parseFloat(e.target.value) || 0)}
                  onBlur={() => updateField('dailyBaseReward', Math.max(1, Number(s.dailyBaseReward) || 25))}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Day 1 reward for /daily (scales up to 3x on Day 7+).
                </p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">Store Fulfillment Channel</label>
                <select
                  value={s.storeFulfillmentChannelId || ''}
                  onChange={(e) => updateField('storeFulfillmentChannelId', e.target.value)}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                >
                  <option value="">Same as Betting Payout Channel</option>
                  {renderChannelOptions()}
                </select>
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Where custom voucher claims are posted for admins to mark fulfilled.
                </p>
              </div>
              <div>
                <label className="text-xs font-medium block mb-1">{t('settings.serverLanguageLabel')}</label>
                <select
                  value={s.language || 'en-US'}
                  onChange={(e) => updateField('language', e.target.value)}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                >
                  {supportedLocales.map((loc) => (
                    <option key={loc.code} value={loc.code}>
                      {loc.nativeLabel} ({loc.code})
                    </option>
                  ))}
                </select>
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">{t('settings.serverLanguageHelp')}</p>
              </div>
            </div>

            {/* Custom Currency Branding [Pro] */}
            <div className="pt-4 border-t border-[var(--pf-border)] space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-bold uppercase tracking-wider text-amber-700 dark:text-amber-400">
                    Custom Currency Branding [Pro]
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Replace generic &quot;pts&quot; across leaderboards, store prices, payouts, and daily check-ins.
                  </p>
                </div>
                {!s.premiumEnabled && s.premiumTrialAvailable && (
                  <button
                    type="button"
                    disabled={startingTrial}
                    onClick={() => void handleStartTrial()}
                    className="inline-flex items-center gap-1.5 rounded-md bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold px-3 py-1.5 transition cursor-pointer disabled:opacity-50"
                  >
                    Start 14-Day Free Trial
                  </button>
                )}
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
                <div>
                  <label className="text-xs font-medium block mb-1">Currency Emoji</label>
                  <input
                    value={s.currencyEmoji || ''}
                    maxLength={16}
                    disabled={!s.premiumEnabled}
                    onChange={(e) => updateField('currencyEmoji', e.target.value)}
                    placeholder="🪙"
                    className="pf-input w-full px-3 py-1.5 text-sm disabled:opacity-50"
                  />
                </div>
                <div>
                  <label className="text-xs font-medium block mb-1">Currency Name</label>
                  <input
                    value={s.currencyName || ''}
                    maxLength={32}
                    disabled={!s.premiumEnabled}
                    onChange={(e) => updateField('currencyName', e.target.value)}
                    placeholder="Gold"
                    className="pf-input w-full px-3 py-1.5 text-sm disabled:opacity-50"
                  />
                </div>
                <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3 py-1.5 text-xs">
                  <span className="text-[var(--pf-muted)] block text-[10px]">Live Preview</span>
                    <span className="font-mono font-bold">
                    {s.premiumEnabled && (s.currencyEmoji || s.currencyName)
                      ? [s.currencyEmoji?.trim(), '1,250', s.currencyName?.trim()].filter(Boolean).join(' ')
                      : '1,250 pts'}
                  </span>
                </div>
              </div>
            </div>

            {/* Weekly Quests (Free) */}
            <div className="pt-4 border-t border-[var(--pf-border)] space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-bold uppercase tracking-wider text-primary-600 dark:text-primary-400">
                    Weekly Quests
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Deal each member 3 randomized weekly quests + a Sweep Bonus every Monday (00:00 UTC), filtered to active modules.
                  </p>
                </div>
                <label className="inline-flex items-center gap-2 text-xs font-semibold cursor-pointer">
                  <input
                    type="checkbox"
                    checked={s.weeklyQuestsEnabled !== false}
                    onChange={(e) => updateField('weeklyQuestsEnabled', e.target.checked)}
                    className="rounded border-[var(--pf-border)] text-primary-500 focus:ring-primary-500"
                  />
                  Enabled
                </label>
              </div>
              {s.weeklyQuestsEnabled !== false && (
                <div className="max-w-xs">
                  <label className="text-xs font-medium block mb-1">Quest Reward Multiplier</label>
                  <input
                    type="number"
                    step="0.25"
                    min="0.25"
                    max="5"
                    value={s.weeklyQuestRewardMultiplier ?? 1}
                    onChange={(e) =>
                      updateField('weeklyQuestRewardMultiplier', parseFloat(e.target.value) || 1)
                    }
                    onBlur={() =>
                      updateField(
                        'weeklyQuestRewardMultiplier',
                        Math.min(5, Math.max(0.25, Number(s.weeklyQuestRewardMultiplier) || 1))
                      )
                    }
                    className="pf-input w-full px-3 py-1.5 text-sm"
                  />
                  <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                    Scales all quest &amp; Sweep Bonus point payouts (0.25x–5.0x).
                  </p>
                </div>
              )}
            </div>

            {/* Opt-In Active Chat Drops (Free) */}
            <div className="pt-4 border-t border-[var(--pf-border)] space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-bold uppercase tracking-wider text-primary-600 dark:text-primary-400">
                    Opt-In Active Chat Drops
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Spawn bonus drops during live conversations in chosen channels (requires 2+ unique speakers &amp; cooldown). Off by default.
                  </p>
                </div>
                <label className="inline-flex items-center gap-2 text-xs font-semibold cursor-pointer">
                  <input
                    type="checkbox"
                    checked={Boolean(s.chatDropsEnabled)}
                    onChange={(e) => updateField('chatDropsEnabled', e.target.checked)}
                    className="rounded border-[var(--pf-border)] text-primary-500 focus:ring-primary-500"
                  />
                  Enabled
                </label>
              </div>

              {Boolean(s.chatDropsEnabled) && (
                <div className="space-y-3 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <label className="text-xs font-medium">Allowed Drop Channels</label>
                      <div className="flex items-center gap-2 text-[11px]">
                        <span className="text-[var(--pf-muted)]">
                          {(s.chatDropChannelIds || []).length} selected
                        </span>
                        {(s.chatDropChannelIds || []).length > 0 && (
                          <button
                            type="button"
                            onClick={() => updateField('chatDropChannelIds', [])}
                            className="text-red-500 hover:underline font-medium cursor-pointer"
                          >
                            Clear all
                          </button>
                        )}
                      </div>
                    </div>

                    {(s.chatDropChannelIds || []).length > 0 ? (
                      <div className="flex flex-wrap gap-1.5">
                        {(s.chatDropChannelIds || []).map((id) => {
                          const ch = data.channels.find((c) => c.id === id);
                          return (
                            <span
                              key={id}
                              className="inline-flex items-center gap-1.5 rounded-full border border-primary-500/40 bg-primary-500/10 text-primary-700 dark:text-primary-300 px-2.5 py-0.5 text-xs font-medium"
                            >
                              <span className="truncate max-w-[180px]">#{ch?.name || id}</span>
                              <button
                                type="button"
                                aria-label={`Remove #${ch?.name || id}`}
                                onClick={() =>
                                  updateField(
                                    'chatDropChannelIds',
                                    (s.chatDropChannelIds || []).filter((x) => x !== id)
                                  )
                                }
                                className="hover:text-red-500 transition cursor-pointer"
                              >
                                <X className="w-3 h-3" />
                              </button>
                            </span>
                          );
                        })}
                      </div>
                    ) : (
                      <p className="text-[11px] text-[var(--pf-muted)]">
                        No channels selected yet — search below to add channels.
                      </p>
                    )}

                    <div className="relative">
                      <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <input
                        type="text"
                        value={dropChannelQuery}
                        onFocus={() => setDropChannelMenuOpen(true)}
                        onBlur={() => setDropChannelMenuOpen(false)}
                        onChange={(e) => {
                          setDropChannelQuery(e.target.value);
                          setDropChannelMenuOpen(true);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'Escape') {
                            setDropChannelMenuOpen(false);
                          }
                        }}
                        placeholder="Search channels to add..."
                        className="pf-input w-full pl-8 pr-3 py-1.5 text-sm"
                      />
                      {dropChannelMenuOpen && (() => {
                        const selectedSet = new Set(s.chatDropChannelIds || []);
                        const q = dropChannelQuery.trim().toLowerCase();
                        const matching = data.channels.filter(
                          (ch) => !selectedSet.has(ch.id) && (q === '' || ch.name.toLowerCase().includes(q))
                        );
                        const visible = matching.slice(0, 50);
                        return (
                          <div className="absolute z-20 left-0 right-0 mt-1 max-h-48 overflow-y-auto rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] shadow-lg divide-y divide-[var(--pf-border)]/50">
                            {visible.length === 0 ? (
                              <div className="px-3 py-2 text-xs text-[var(--pf-muted)]">
                                {data.channels.length === selectedSet.size
                                  ? 'All text channels selected'
                                  : 'No matching channels'}
                              </div>
                            ) : (
                              <>
                                {visible.map((ch) => (
                                  <button
                                    key={ch.id}
                                    type="button"
                                    onMouseDown={(e) => e.preventDefault()}
                                    onClick={() => {
                                      updateField('chatDropChannelIds', [...(s.chatDropChannelIds || []), ch.id]);
                                      setDropChannelQuery('');
                                    }}
                                    className="w-full text-left px-3 py-1.5 text-xs hover:bg-primary-500/10 hover:text-primary-600 dark:hover:text-primary-400 flex items-center justify-between gap-2 cursor-pointer"
                                  >
                                    <span className="truncate font-medium">#{ch.name}</span>
                                    <Plus className="w-3.5 h-3.5 shrink-0 text-[var(--pf-muted)]" />
                                  </button>
                                ))}
                                {matching.length > visible.length && (
                                  <div className="px-3 py-1.5 text-[11px] text-[var(--pf-muted)] bg-[var(--pf-card-alt)]">
                                    Showing first {visible.length} of {matching.length} matches — keep typing to narrow
                                  </div>
                                )}
                              </>
                            )}
                          </div>
                        );
                      })()}
                    </div>
                    <p className="text-[11px] text-[var(--pf-muted)]">
                      Drops will only spawn in the channels listed above.
                    </p>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                    <div>
                      <label className="text-xs font-medium block mb-1">Drop Mode</label>
                      <select
                        value={s.chatDropMode || 'mixed'}
                        onChange={(e) => updateField('chatDropMode', e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      >
                        <option value="mixed">Mixed (50/50 Quick Claim &amp; Flash Challenge)</option>
                        <option value="quick_claim">Quick Claim (Fast Button Click)</option>
                        <option value="flash_challenge">Flash Challenge (Math Trivia)</option>
                      </select>
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Message Threshold</label>
                      <input
                        type="number"
                        min="5"
                        max="200"
                        value={s.chatDropMessageThreshold ?? 20}
                        onChange={(e) =>
                          updateField('chatDropMessageThreshold', parseInt(e.target.value, 10) || 0)
                        }
                        onBlur={() =>
                          updateField(
                            'chatDropMessageThreshold',
                            Math.min(200, Math.max(5, Number(s.chatDropMessageThreshold) || 20))
                          )
                        }
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                      <p className="text-[10px] text-[var(--pf-muted)] mt-0.5">Messages in 10m window (min 5).</p>
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Channel Cooldown (min)</label>
                      <input
                        type="number"
                        min="5"
                        max="240"
                        value={s.chatDropCooldownMinutes ?? 30}
                        onChange={(e) =>
                          updateField('chatDropCooldownMinutes', parseInt(e.target.value, 10) || 0)
                        }
                        onBlur={() =>
                          updateField(
                            'chatDropCooldownMinutes',
                            Math.min(240, Math.max(5, Number(s.chatDropCooldownMinutes) || 30))
                          )
                        }
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Min Reward</label>
                      <input
                        type="number"
                        min="1"
                        step="1"
                        value={s.chatDropRewardMin ?? 15}
                        onChange={(e) =>
                          updateField('chatDropRewardMin', parseFloat(e.target.value) || 0)
                        }
                        onBlur={() =>
                          updateField('chatDropRewardMin', Math.max(1, Number(s.chatDropRewardMin) || 15))
                        }
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Max Reward</label>
                      <input
                        type="number"
                        min="1"
                        step="1"
                        value={s.chatDropRewardMax ?? 45}
                        onChange={(e) =>
                          updateField('chatDropRewardMax', parseFloat(e.target.value) || 0)
                        }
                        onBlur={() =>
                          updateField('chatDropRewardMax', Math.max(1, Number(s.chatDropRewardMax) || 45))
                        }
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Quick Claim Winners</label>
                      <input
                        type="number"
                        min="1"
                        max="3"
                        value={s.chatDropMaxClaims ?? 1}
                        onChange={(e) =>
                          updateField('chatDropMaxClaims', parseInt(e.target.value, 10) || 0)
                        }
                        onBlur={() =>
                          updateField(
                            'chatDropMaxClaims',
                            Math.min(3, Math.max(1, Number(s.chatDropMaxClaims) || 1))
                          )
                        }
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                      <p className="text-[10px] text-[var(--pf-muted)] mt-0.5">1–3 claims per Quick Claim drop.</p>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-[var(--pf-border)]">
                    <span className="text-[11px] text-[var(--pf-muted)]">
                      Test sends a live drop to {(s.chatDropChannelIds || [])[0] ? 'your first selected drop channel' : s.betChannelId ? 'your default betting channel' : 'a selected channel'}.
                    </span>
                    <button
                      type="button"
                      disabled={testingDrop || (!(s.chatDropChannelIds || []).length && !s.betChannelId)}
                      onClick={() => void handleSendTestDrop((s.chatDropChannelIds || [])[0] || s.betChannelId, s.chatDropMode)}
                      className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 disabled:opacity-50 text-xs font-semibold px-3 py-1.5 transition cursor-pointer"
                    >
                      <Sparkles className="w-3.5 h-3.5 text-primary-500" />
                      {testingDrop ? 'Sending Test...' : 'Send Test Drop'}
                    </button>
                  </div>
                </div>
              )}
            </div>
          </div>
        )}

        {/* General: Member Points Management */}
        {subTab === 'general' && (
          <div className="pf-card p-5 space-y-4">
            <div>
              <div className="pf-micro text-primary-400 inline-flex items-center gap-1.5">
                <Coins className="w-3 h-3" /> Member Points Management
              </div>
              <h3 className="pf-display text-base font-bold mt-0.5">Give, Adjust &amp; Reset Points</h3>
              <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                Award bonus points, deduct points, or reset every member&apos;s balance immediately.
              </p>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 items-end">
              <div>
                <label className="text-xs font-medium block mb-1">Member</label>
                <select
                  disabled={membersLoading}
                  value={giveMemberId}
                  onChange={(e) => setGiveMemberId(e.target.value)}
                  className="pf-input w-full px-3 py-2 text-sm disabled:opacity-50"
                >
                  <option value="">
                    {membersLoading ? 'Loading members...' : 'Choose a member...'}
                  </option>
                  {members.map((m) => (
                    <option key={m.discordId} value={m.discordId}>
                      {m.username}
                      {m.points !== undefined ? ` (${formatCurrency(m.points, s)})` : ''}
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="text-xs font-medium block mb-1">Amount (+ or −)</label>
                <input
                  type="number"
                  step="10"
                  value={giveAmount}
                  onChange={(e) => setGiveAmount(e.target.value)}
                  placeholder="e.g. 500 or -200"
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>

              <div>
                <button
                  type="button"
                  disabled={givingPoints || !giveMemberId || !giveAmount.trim()}
                  onClick={() => void handleGivePoints()}
                  className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2.5 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                >
                  <Coins className="w-3.5 h-3.5" /> {givingPoints ? 'Applying...' : 'Apply Points'}
                </button>
              </div>
            </div>

            <div className="pt-3 border-t border-[var(--pf-border)] flex flex-col sm:flex-row sm:items-end justify-between gap-3">
              <div className="space-y-1">
                <div className="text-xs font-semibold">Reset All Members&apos; Points</div>
                <p className="text-[11px] text-[var(--pf-muted)]">
                  Overwrites every tracked member&apos;s balance in {guildName} with the specified amount.
                </p>
              </div>
              <div className="flex items-end gap-2 shrink-0">
                <div>
                  <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Reset Balance</label>
                  <input
                    type="number"
                    min="0"
                    step="10"
                    value={resetAmount}
                    onChange={(e) => setResetAmount(e.target.value)}
                    className="pf-input w-32 px-3 py-2 text-sm"
                  />
                </div>
                <button
                  type="button"
                  disabled={resettingPoints}
                  onClick={() => void handleResetPoints()}
                  className="inline-flex items-center gap-1.5 rounded-md border border-red-500/40 bg-red-500/10 hover:bg-red-500/20 text-red-600 dark:text-red-400 text-xs font-semibold px-3.5 py-2.5 transition cursor-pointer disabled:opacity-50"
                >
                  <RotateCcw className="w-3.5 h-3.5" /> {resettingPoints ? 'Resetting...' : 'Reset All Points'}
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Cards: Drawing, Channel & Expansions */}
        {subTab === 'cards' && (
          <div className="pf-card p-5 space-y-4">
            <div className="pf-micro text-secondary-400">Collectible Cards</div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <label className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 flex items-start justify-between gap-3 text-sm cursor-pointer h-fit">
                <div>
                  <div className="font-medium leading-tight">Card Drawing Enabled</div>
                  <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                    Allows members to draw and play collectible modifier cards.
                  </div>
                </div>
                <input
                  type="checkbox"
                  className="mt-1"
                  checked={s.cardDrawingEnabled}
                  onChange={(e) => updateField('cardDrawingEnabled', e.target.checked)}
                />
              </label>
              <div>
                <label className="text-xs font-medium block mb-1">Card Channel (Optional)</label>
                <select
                  value={s.cardChannelId || ''}
                  onChange={(e) => updateField('cardChannelId', e.target.value)}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                >
                  <option value="">Auto-thread in Betting Channel (Recommended)</option>
                  {renderChannelOptions()}
                </select>
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Dedicated channel for card draws, store purchases, and played cards. Leave unset to post in a
                  &ldquo;🎴 Card Draws&rdquo; thread inside the Betting Channel.
                </p>
              </div>
            </div>

            {/* Read-only Paid Expansions Status */}
            <div className="pt-3 border-t border-[var(--pf-border)] space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="pf-micro text-[var(--pf-muted)] inline-flex items-center gap-1.5">
                  <Lock className="w-3 h-3" /> Paid Card Expansions
                </div>
                <span className="text-[11px] text-[var(--pf-muted)]">Managed by bot owner</span>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                {paidExpansions.map((exp) => (
                  <div
                    key={exp.key}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex items-start justify-between gap-2 text-sm"
                  >
                    <div>
                      <div className="font-medium leading-tight">{exp.label}</div>
                      <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">{exp.desc}</div>
                    </div>
                    <span
                      className={`shrink-0 text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                        exp.enabled
                          ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                          : 'bg-tertiary-700/60 text-[var(--pf-muted)]'
                      }`}
                    >
                      {exp.enabled ? 'Unlocked' : 'Locked'}
                    </span>
                  </div>
                ))}
              </div>
            </div>

            {/* Custom Server Cards [Pro] */}
            <div className="pt-4 border-t border-[var(--pf-border)] space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-bold uppercase tracking-wider text-amber-700 dark:text-amber-400">
                    Custom Server Cards [Pro]
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Create up to {customCardsMax} custom server cards ({customCards.length}/{customCardsMax}) mixed into /draw-card by Rarity &amp; Weight.
                  </p>
                </div>
                {s.premiumEnabled ? (
                  <button
                    type="button"
                    disabled={customCards.length >= customCardsMax && editingCustomCardId === null}
                    onClick={() => {
                      if (showCustomCardForm) {
                        resetCustomCardForm();
                      } else {
                        setShowCustomCardForm(true);
                      }
                    }}
                    className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold px-3 py-1.5 transition cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    {showCustomCardForm ? 'Cancel' : 'New Custom Card'}
                  </button>
                ) : (
                  <span className="inline-flex items-center gap-1 text-xs font-semibold text-amber-700 dark:text-amber-400">
                    <Lock className="w-3.5 h-3.5" /> Pro Feature
                  </span>
                )}
              </div>

              {s.premiumEnabled && showCustomCardForm && (
                <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-3">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label className="text-xs font-medium block mb-1">Card Name</label>
                      <input
                        maxLength={80}
                        value={ccName}
                        onChange={(e) => setCcName(e.target.value)}
                        placeholder="e.g. Commish Tax"
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Rarity</label>
                      <select
                        value={ccRarity}
                        onChange={(e) => setCcRarity(e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      >
                        <option value="Common">Common</option>
                        <option value="Uncommon">Uncommon</option>
                        <option value="Rare">Rare</option>
                        <option value="Epic">Epic</option>
                        <option value="Mythic">Mythic</option>
                      </select>
                    </div>
                    <div className="sm:col-span-2">
                      <label className="text-xs font-medium block mb-1">Card Text / Description</label>
                      <input
                        maxLength={280}
                        value={ccDesc}
                        onChange={(e) => setCcDesc(e.target.value)}
                        placeholder="What this card does or says when drawn..."
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Effect Template</label>
                      <select
                        value={ccEffectType}
                        onChange={(e) => {
                          const next = e.target.value;
                          setCcEffectType(next);
                          if (next === 'pool_slice') setCcEffectValue('10');
                          else if (next === 'flavor_only') setCcEffectValue('0');
                          else if (ccEffectValue === '0') setCcEffectValue('50');
                        }}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      >
                        <option value="gain_points">Instant Point Gain (+X pts)</option>
                        <option value="lose_points_pool">Instant Point Loss to Pool (-X pts)</option>
                        <option value="steal_random">Steal X pts from Random Member</option>
                        <option value="gift_random">Gift X pts to Random Member</option>
                        <option value="pool_slice">Pool Jackpot Slice (5%–25% of Pool)</option>
                        <option value="flavor_only">Pure Flavor / Meme Card (0 pts)</option>
                      </select>
                    </div>
                    {ccEffectType !== 'flavor_only' && (
                      <div>
                        <label className="text-xs font-medium block mb-1">
                          {ccEffectType === 'pool_slice' ? 'Pool Percentage (5–25%)' : 'Point Amount (1–5,000)'}
                        </label>
                        <input
                          type="number"
                          min={ccEffectType === 'pool_slice' ? 5 : 1}
                          max={ccEffectType === 'pool_slice' ? 25 : 5000}
                          step="1"
                          value={ccEffectValue}
                          onChange={(e) => setCcEffectValue(e.target.value)}
                          className="pf-input w-full px-3 py-1.5 text-sm"
                        />
                      </div>
                    )}
                    <div>
                      <label className="text-xs font-medium block mb-1">Flavor Quote (Optional)</label>
                      <input
                        maxLength={220}
                        value={ccFlavor}
                        onChange={(e) => setCcFlavor(e.target.value)}
                        placeholder="Optional footer quote"
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div className="grid grid-cols-2 gap-2 items-end">
                      <div>
                        <label className="text-xs font-medium block mb-1">Draw Weight (1–100)</label>
                        <input
                          type="number"
                          min="1"
                          max="100"
                          value={ccWeight}
                          onChange={(e) => setCcWeight(e.target.value)}
                          className="pf-input w-full px-3 py-1.5 text-sm"
                        />
                      </div>
                      <label className="inline-flex items-center gap-2 text-xs font-medium pb-2 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={ccEnabled}
                          onChange={(e) => setCcEnabled(e.target.checked)}
                        />
                        Enabled
                      </label>
                    </div>
                  </div>
                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      onClick={resetCustomCardForm}
                      className="px-3 py-1.5 rounded border border-[var(--pf-border)] text-xs font-semibold cursor-pointer"
                    >
                      Cancel
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleSaveCustomCard()}
                      disabled={savingCustomCard}
                      className="px-3.5 py-1.5 rounded bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold cursor-pointer"
                    >
                      {savingCustomCard ? 'Saving...' : editingCustomCardId ? 'Update Card' : 'Create Card'}
                    </button>
                  </div>
                </div>
              )}

              {customCards.length > 0 && (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  {customCards.map((cc) => (
                    <div
                      key={cc.id}
                      className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex items-start justify-between gap-2 text-xs"
                    >
                      <div className="min-w-0 space-y-0.5">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-bold" style={{ color: cc.rarityColor }}>
                            {cc.rarityIcon} {cc.name}
                          </span>
                          <span className="px-1.5 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-[10px] font-semibold">
                            {cc.rarity}
                          </span>
                          {!cc.enabled && (
                            <span className="px-1.5 py-0.5 rounded bg-slate-500/20 text-[10px]">Paused</span>
                          )}
                        </div>
                        <p className="text-[var(--pf-muted)] leading-snug">{cc.description}</p>
                        <div className="text-[10px] text-[var(--pf-muted)] font-mono">
                          {cc.effectType} {cc.effectType !== 'flavor_only' ? `(${cc.effectValue}${cc.effectType === 'pool_slice' ? '%' : ' pts'})` : ''} · weight {cc.weight}
                        </div>
                      </div>
                      {s.premiumEnabled && (
                        <div className="flex items-center gap-1 shrink-0">
                          <button
                            type="button"
                            onClick={() => {
                              setEditingCustomCardId(cc.id);
                              setCcName(cc.name);
                              setCcDesc(cc.description);
                              setCcFlavor(cc.flavorText || '');
                              setCcRarity(cc.rarity);
                              setCcEffectType(cc.effectType);
                              setCcEffectValue(String(cc.effectValue));
                              setCcWeight(String(cc.weight));
                              setCcEnabled(cc.enabled);
                              setShowCustomCardForm(true);
                            }}
                            className="p-1 rounded hover:text-primary-500 cursor-pointer"
                            title="Edit custom card"
                          >
                            <Pencil className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={() => void handleDeleteCustomCard(cc)}
                            className="p-1 rounded hover:text-red-500 cursor-pointer"
                            title="Delete custom card"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        {/* Clubs & Watchlist Configuration */}
        {subTab === 'movieclub' && (
          <div className="pf-card p-5 space-y-4">
            <div className="pf-micro text-primary-400">Clubs &amp; Watchlist Configuration</div>
            <label className="flex items-start justify-between gap-3 text-sm cursor-pointer">
              <div>
                <div className="font-medium">Enable Watchlist Module</div>
                <div className="text-xs text-[var(--pf-muted)]">
                  Turns on shared server clubs, watchlists, wheel spins, polls, and title ratings.
                </div>
              </div>
              <input
                type="checkbox"
                className="mt-1"
                checked={s.watchlistExpansion}
                onChange={(e) => updateField('watchlistExpansion', e.target.checked)}
              />
            </label>
            <div>
              <label className="text-xs font-medium block mb-1">Custom Club Name (Optional)</label>
              <input
                maxLength={48}
                placeholder="Watchlist"
                value={s.watchlistClubName || ''}
                onChange={(e) => updateField('watchlistClubName', e.target.value)}
                className="pf-input w-full max-w-md px-3 py-1.5 text-sm"
              />
              <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                Shown in the navigation sidebar and overview instead of &quot;Watchlist&quot; (up to 48 characters). Discord /watchlist commands stay the same.
              </p>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <div>
                <label className="text-xs font-medium block mb-1">Streaming Region (2-letter ISO)</label>
                <input
                  maxLength={2}
                  value={s.watchlistRegion}
                  onChange={(e) => updateField('watchlistRegion', e.target.value.toUpperCase())}
                  className="pf-input w-24 px-3 py-1.5 text-sm font-mono uppercase"
                />
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Country code (e.g., US, CA, GB) for TMDB &quot;Where to Watch&quot;.
                </p>
              </div>
              <div className="md:col-span-2">
                <label className="text-xs font-medium block mb-1">Default Watchlist Channel</label>
                <select
                  value={s.watchlistChannelId}
                  onChange={(e) => updateField('watchlistChannelId', e.target.value)}
                  className="pf-input w-full px-3 py-1.5 text-sm"
                >
                  <option value="">Not set</option>
                  {renderChannelOptions()}
                </select>
                <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                  Where scheduled wheel spins, polls, and watchlist announcements are posted.
                </p>
              </div>
            </div>
            <div className="space-y-1.5">
              <div className="text-xs font-medium">Participation Point Rewards</div>
              <div className="grid grid-cols-3 gap-2 md:max-w-xl">
                <div>
                  <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Add Title</label>
                  <input
                    type="number"
                    step="1"
                    min="0"
                    value={s.watchlistRewardAdd}
                    onChange={(e) => updateField('watchlistRewardAdd', parseFloat(e.target.value) || 0)}
                    className="pf-input w-full px-2.5 py-1.5 text-sm"
                  />
                </div>
                <div>
                  <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Poll Vote</label>
                  <input
                    type="number"
                    step="1"
                    min="0"
                    value={s.watchlistRewardVote}
                    onChange={(e) => updateField('watchlistRewardVote', parseFloat(e.target.value) || 0)}
                    className="pf-input w-full px-2.5 py-1.5 text-sm"
                  />
                </div>
                <div>
                  <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Rate Title</label>
                  <input
                    type="number"
                    step="1"
                    min="0"
                    value={s.watchlistRewardRate}
                    onChange={(e) => updateField('watchlistRewardRate', parseFloat(e.target.value) || 0)}
                    className="pf-input w-full px-2.5 py-1.5 text-sm"
                  />
                </div>
              </div>
              <p className="text-[11px] text-[var(--pf-muted)]">
                Points awarded to members for contributing titles, voting in polls, and rating watched picks.
              </p>
            </div>
            {!s.watchlistExpansion && (
              <p className="text-[11px] text-[var(--pf-muted)] pt-2 border-t border-[var(--pf-border)]">
                Enable the Watchlist Module and save to manage named lists &amp; wheel schedules.
              </p>
            )}
          </div>
        )}

        {/* Betting: Custom Bet Permissions & Integrity Alerts */}
        {subTab === 'betting' && (() => {
          const allAlerts = data.betIntegrityAlerts || [];
          const openAlerts = allAlerts.filter((a) => !a.reviewed);
          const reviewedAlerts = allAlerts.filter((a) => a.reviewed);
          const visibleAlerts = showReviewedAlerts ? allAlerts : openAlerts;
          return (
            <div className="pf-card p-5 space-y-5">
              {/* Top Section: Custom Bet Permissions */}
              <div className="space-y-3">
                <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
                  <div>
                    <div className="pf-micro text-primary-400">Custom Betting Access</div>
                    <h3 className="pf-display text-base font-bold mt-0.5">Custom Bet Permissions</h3>
                    <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                      Choose who can create, lock, and resolve custom bets via <code>/create-bet</code> and the web portal.
                    </p>
                  </div>

                  <div className="flex items-stretch rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-[11px] sm:text-xs gap-0.5 w-full md:w-auto md:min-w-[340px] shrink-0">
                    {([
                      ['admins', 'Admins Only'],
                      ['roles', 'Designated Roles'],
                      ['everyone', 'Everyone'],
                    ] as Array<[CustomBetsMode, string]>).map(([modeVal, label]) => (
                      <button
                        key={modeVal}
                        type="button"
                        onClick={() => updateField('customBetsMode', modeVal)}
                        className={`flex-auto py-1.5 px-2 sm:px-3 rounded-md font-semibold transition cursor-pointer text-center leading-tight flex items-center justify-center ${
                          (s.customBetsMode || 'admins') === modeVal
                            ? 'bg-primary-500 text-white'
                            : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                        }`}
                      >
                        {label}
                      </button>
                    ))}
                  </div>
                </div>

                <p className="text-xs text-[var(--pf-muted)]">
                  {(s.customBetsMode || 'admins') === 'admins'
                    ? 'Only server administrators can create, lock, and resolve custom bets (default).'
                    : s.customBetsMode === 'roles'
                    ? 'Admins and members with any selected Discord role below can create, lock, and resolve any custom bet on the server.'
                    : 'Any member can create custom bets and lock/resolve bets they themselves created (admins can always lock/resolve any bet).'}
                </p>

                {s.customBetsMode === 'roles' && (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-2">
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="font-semibold">Allowed Bet Manager Roles</span>
                      <span className="text-[var(--pf-muted)]">
                        {(s.customBetRoleIds || []).length} selected
                      </span>
                    </div>
                    {(data.roles || []).length === 0 ? (
                      <div className="text-xs text-[var(--pf-muted)]">
                        No assignable Discord roles found for this server.
                      </div>
                    ) : (
                      <div className="flex flex-wrap gap-1.5 max-h-40 overflow-y-auto pr-0.5">
                        {(data.roles || []).map((role) => {
                          const selected = (s.customBetRoleIds || []).includes(role.id);
                          const dotColor =
                            role.color && role.color > 0
                              ? `#${role.color.toString(16).padStart(6, '0')}`
                              : '#9ba7c7';
                          return (
                            <button
                              key={role.id}
                              type="button"
                              onClick={() => toggleCustomBetRole(role.id)}
                              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-medium border transition cursor-pointer ${
                                selected
                                  ? 'border-primary-500 bg-primary-500/15 text-primary-600 dark:text-primary-300 font-semibold'
                                  : 'border-[var(--pf-border)] bg-[var(--pf-card)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                              }`}
                            >
                              <span
                                className="w-2 h-2 rounded-full shrink-0"
                                style={{ backgroundColor: dotColor }}
                              />
                              <span>@{role.name}</span>
                            </button>
                          );
                        })}
                      </div>
                    )}
                    {(s.customBetRoleIds || []).length === 0 && (
                      <p className="text-[11px] text-amber-600 dark:text-amber-300">
                        Select at least one role — with none selected, only admins can create custom bets.
                      </p>
                    )}
                  </div>
                )}
              </div>

              {/* Divider + Bottom Section: Bet Integrity Alerts */}
              <div className="pt-4 border-t border-[var(--pf-border)] space-y-3.5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <div className="pf-micro text-amber-500 inline-flex items-center gap-1.5">
                      <ShieldAlert className="w-3.5 h-3.5" /> Admin Audit Log
                    </div>
                    <h4 className="pf-display text-sm font-bold mt-0.5 flex items-center gap-2">
                      Bet Integrity Alerts
                      {openAlerts.length > 0 && (
                        <span className="px-2 py-0.5 rounded-full text-[11px] font-mono font-bold bg-red-500 text-white">
                          {openAlerts.length} Open
                        </span>
                      )}
                    </h4>
                    <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                      Automatically flags custom bets resolved by a non-admin who had a winning wager or parlay leg on that bet.
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 shrink-0">
                    {reviewedAlerts.length > 0 && (
                      <button
                        type="button"
                        onClick={() => setShowReviewedAlerts((v) => !v)}
                        className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 px-3 py-1.5 text-xs font-semibold text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
                      >
                        {showReviewedAlerts
                          ? 'Hide Dismissed'
                          : `Show Dismissed (${reviewedAlerts.length})`}
                      </button>
                    )}
                    {openAlerts.length > 0 && (
                      <button
                        type="button"
                        disabled={dismissingAllAlerts}
                        onClick={handleDismissAllAlerts}
                        className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 px-3 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                      >
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        {dismissingAllAlerts ? 'Dismissing...' : 'Dismiss All'}
                      </button>
                    )}
                  </div>
                </div>

                {visibleAlerts.length === 0 ? (
                  <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-4 py-4 text-center text-xs text-[var(--pf-muted)]">
                    No unreviewed bet integrity alerts. All clear!
                  </div>
                ) : (
                  <div className="space-y-2.5">
                    {visibleAlerts.map((alert) => {
                      const isHigh = alert.severity === 'high';
                      return (
                        <div
                          key={alert.id}
                          className={`rounded-lg border p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 ${
                            alert.reviewed
                              ? 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]/50 opacity-70'
                              : isHigh
                              ? 'border-red-500/40 bg-red-500/5'
                              : 'border-amber-500/40 bg-amber-500/5'
                          }`}
                        >
                          <div className="space-y-1 min-w-0">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span
                                className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                                  isHigh
                                    ? 'bg-red-500/20 text-red-700 dark:text-red-400'
                                    : 'bg-amber-500/20 text-amber-800 dark:text-amber-300'
                                }`}
                              >
                                {isHigh ? 'High • Self-Created & Resolved' : 'Medium • Resolver Won'}
                              </span>
                              <span className="text-[10px] font-mono uppercase px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                                Bet #{alert.betId} • {alert.source || 'discord'}
                              </span>
                              {alert.reviewed && (
                                <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400">
                                  Dismissed
                                </span>
                              )}
                            </div>
                            <div className="text-sm font-semibold truncate">
                              {alert.betDescription}
                            </div>
                            <div className="text-xs text-[var(--pf-muted)]">
                              {alert.resolverCreatedBet ? (
                                <>
                                  Created &amp; resolved by{' '}
                                  <strong className="text-[var(--pf-text)]">{alert.resolvedByUsername}</strong>
                                </>
                              ) : (
                                <>
                                  Created by{' '}
                                  <strong className="text-[var(--pf-text)]">
                                    {alert.createdByUsername || alert.createdByDiscordId || 'Unknown'}
                                  </strong>
                                  {' • '}Resolved by{' '}
                                  <strong className="text-[var(--pf-text)]">{alert.resolvedByUsername}</strong>
                                </>
                              )}{' '}
                              → Winner:{' '}
                              <strong className="text-[var(--pf-text)]">{alert.winningOptionName}</strong>
                              {alert.straightPayoutWon > 0 && (
                                <> • Won <strong className="text-red-600 dark:text-red-400 font-mono">{formatCurrency(alert.straightPayoutWon, s)}</strong> straight</>
                              )}
                              {alert.winningParlayCount > 0 && (
                                <> • <strong className="text-red-600 dark:text-red-400">{alert.winningParlayCount} winning parlay leg{alert.winningParlayCount === 1 ? '' : 's'}</strong></>
                              )}
                              {' • '}
                              {new Date(alert.createdAt).toLocaleString()}
                            </div>
                          </div>
                          {!alert.reviewed && (
                            <button
                              type="button"
                              disabled={dismissingAlertId === alert.id}
                              onClick={() => handleDismissAlert(alert.id)}
                              className="shrink-0 inline-flex items-center justify-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 px-3 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                            >
                              <CheckCircle2 className="w-3.5 h-3.5" />
                              {dismissingAlertId === alert.id ? 'Dismissing...' : 'Dismiss'}
                            </button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          );
        })()}

        {/* Betting: Multi-Sport Auto-Betting Subscriptions Card */}
        {subTab === 'betting' && (
        <div className="pf-card p-5 space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <div className="pf-micro text-primary-400">All-Sports Auto-Betting</div>
              <h3 className="pf-display text-base font-bold mt-0.5">Sports Auto-Bet Subscriptions</h3>
              <p className="text-xs text-[var(--pf-muted)] mt-1">
                Automatically posts Spread bets to your Betting Payout Channel for up to <strong>2 teams per sport</strong> (NFL, NBA, MLB, NHL, EPL &amp; College), plus optional <strong>UFC Main Event</strong> Moneyline auto-bets.
              </p>
            </div>
            <span
              className={`shrink-0 text-[10px] font-bold uppercase px-2.5 py-1 rounded inline-flex items-center gap-1 ${
                s.premiumStatus === 'trial'
                  ? 'bg-amber-100 dark:bg-pf-heat/20 text-amber-900 dark:text-amber-300'
                  : s.premiumEnabled
                  ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                  : 'bg-tertiary-700/60 text-[var(--pf-muted)]'
              }`}
            >
              {!s.premiumEnabled && <Lock className="w-3 h-3" />}
              {s.premiumStatus === 'trial' && s.premiumTrialEndsAt
                ? `14-Day Trial • Ends ${new Date(s.premiumTrialEndsAt).toLocaleDateString()}`
                : s.premiumEnabled
                ? 'Premium Active'
                : 'Premium Required'}
            </span>
          </div>

          {/* Active Subscriptions List */}
          <div className="space-y-2">
            {sportSubscriptions.length === 0 ? (
              <div className="rounded-md border border-dashed border-[var(--pf-border)] p-3.5 text-xs text-[var(--pf-muted)] flex items-center gap-2.5">
                <Trophy className="w-4 h-4 shrink-0 text-primary-400" />
                <span>No active team or UFC subscriptions yet.</span>
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
                {sportSubscriptions.map((sub) => (
                  <div
                    key={sub.id}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex items-center justify-between gap-2.5"
                  >
                    <div className="flex items-center gap-2.5 min-w-0">
                      {sub.logoUrl ? (
                        <img
                          src={resolveImageUrl(sub.logoUrl)}
                          alt={sub.teamName}
                          className="w-8 h-8 rounded object-contain bg-white/5 p-0.5 shrink-0"
                        />
                      ) : (
                        <div className="w-8 h-8 rounded bg-primary-500/15 border border-primary-500/30 text-primary-400 flex items-center justify-center shrink-0">
                          <Trophy className="w-4 h-4" />
                        </div>
                      )}
                      <div className="min-w-0">
                        <div className="text-[10px] font-bold uppercase text-primary-400">
                          {sub.sport === 'mma' ? 'UFC • Moneyline' : sub.sport === 'college' ? 'College (CFB/CBB) • Spread' : `${sub.sport.toUpperCase()} • Spread`}
                        </div>
                        <div className="text-xs font-semibold truncate">{sub.teamName}</div>
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={mutatingSub}
                      onClick={() => void handleRemoveSubscription(sub.id)}
                      className="text-xs text-red-400 border border-red-500/30 hover:bg-red-500/10 rounded p-1.5 cursor-pointer disabled:opacity-40 shrink-0"
                      title="Remove subscription"
                    >
                      <X className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>

          {!s.premiumEnabled ? (
            <div className="rounded-lg border border-primary-500/30 bg-[var(--pf-card-alt)] p-4 space-y-3 text-xs text-[var(--pf-muted)]">
              <div className="flex items-start gap-2.5">
                <Lock className="w-4 h-4 shrink-0 mt-0.5 text-primary-400" />
                <div>
                  <div className="font-semibold text-sm text-[var(--pf-text)]">
                    Upgrade to All-Sports Premium ($4.99/mo per server)
                  </div>
                  <p className="mt-0.5">
                    Unlock automated bets and live lines across NFL, NBA, MLB, NHL, EPL, UFC, CFB &amp; CBB for every member in this server.
                  </p>
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2 pl-6">
                {s.premiumTrialAvailable && (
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
              </div>
            </div>
          ) : (
            <div className="pt-2 border-t border-[var(--pf-border)] space-y-3">
              {/* Sport Picker Pills */}
              <div className="flex flex-wrap items-center gap-1.5">
                {SUB_SPORTS.map((sp) => {
                  const count = sportSubscriptions.filter((x) => x.sport === sp.key).length;
                  return (
                    <button
                      key={sp.key}
                      type="button"
                      onClick={() => {
                        setSubSport(sp.key);
                        setTeamQuery('');
                        setSelectedAddTeamId('');
                      }}
                      className={`px-2.5 py-1.5 rounded-md text-xs font-semibold border transition cursor-pointer ${
                        subSport === sp.key
                          ? 'border-primary-500 bg-primary-500 text-white'
                          : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                      }`}
                    >
                      {sp.label} ({count}/{sp.max})
                    </button>
                  );
                })}
              </div>

              {subSport === 'mma' ? (
                (() => {
                  const existingUfc = sportSubscriptions.find((x) => x.sport === 'mma');
                  return (
                    <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 flex flex-wrap items-center justify-between gap-3">
                      <div className="text-xs">
                        <div className="font-semibold text-[var(--pf-text)]">UFC Main Event Auto-Betting</div>
                        <div className="text-[var(--pf-muted)] mt-0.5">
                          Automatically posts the Main Event Moneyline fight bet (1 bet per UFC card) to your Betting Payout Channel once odds go live.
                        </div>
                      </div>
                      {existingUfc ? (
                        <button
                          type="button"
                          disabled={mutatingSub}
                          onClick={() => void handleRemoveSubscription(existingUfc.id)}
                          className="rounded-md border border-red-500/40 bg-red-500/10 hover:bg-red-500/20 text-red-400 text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                        >
                          Disable UFC Main Event
                        </button>
                      ) : (
                        <button
                          type="button"
                          disabled={mutatingSub}
                          onClick={() => void handleAddSubscription('mma')}
                          className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                        >
                          <Plus className="w-3.5 h-3.5" /> Enable UFC Main Event
                        </button>
                      )}
                    </div>
                  );
                })()
              ) : (
                (() => {
                  const sportCount = sportSubscriptions.filter((x) => x.sport === subSport).length;
                  const atLimit = sportCount >= 2;
                  const selectedTeamObj = filteredTeams.find((t) => (t.id || t.name) === selectedAddTeamId);
                  return (
                    <div className="grid grid-cols-1 md:grid-cols-3 gap-3 items-end">
                      <div>
                        <label className="text-xs font-medium block mb-1">Filter Teams</label>
                        <div className="relative">
                          <Search className="w-4 h-4 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                          <input
                            value={teamQuery}
                            onChange={(e) => setTeamQuery(e.target.value)}
                            placeholder="Search team..."
                            className="pf-input w-full pl-9 pr-3 py-2 text-sm"
                          />
                        </div>
                      </div>

                      <div>
                        <label className="text-xs font-medium block mb-1">
                          Select Team {atLimit && <span className="text-amber-400">(2/2 limit reached)</span>}
                        </label>
                        <select
                          disabled={atLimit || teamsLoadingSport === subSport}
                          value={selectedAddTeamId}
                          onChange={(e) => setSelectedAddTeamId(e.target.value)}
                          className="pf-input w-full px-3 py-2 text-sm disabled:opacity-50"
                        >
                          <option value="">
                            {teamsLoadingSport === subSport
                              ? 'Loading teams...'
                              : teamQuery.trim() !== ''
                              ? filteredTeams.length === 0
                                ? 'No matching teams'
                                : `Choose a team... (${filteredTeams.length} ${filteredTeams.length === 1 ? 'match' : 'matches'})`
                              : 'Choose a team...'}
                          </option>
                          {filteredTeams.map((t) => {
                            const val = t.id || t.name;
                            return (
                              <option key={val} value={val}>
                                {t.name}
                                {subSport === 'college' && t.mascot ? ` ${t.mascot}` : ''}
                                {subSport === 'college' && t.conference ? ` (${t.conference})` : ''}
                              </option>
                            );
                          })}
                        </select>
                      </div>

                      <div>
                        <button
                          type="button"
                          disabled={atLimit || !selectedTeamObj || mutatingSub}
                          onClick={() => selectedTeamObj && void handleAddSubscription(subSport, selectedTeamObj)}
                          className="w-full inline-flex items-center justify-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2.5 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                        >
                          <Plus className="w-3.5 h-3.5" /> Add Team Subscription
                        </button>
                      </div>
                    </div>
                  );
                })()
              )}
            </div>
          )}
        </div>
        )}

        {/* General: Bot Announcements & Broadcast Opt-In / Opt-Out Card */}
        {subTab === 'general' && (
        <div className="pf-card p-5 space-y-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <div className="pf-micro text-primary-400 inline-flex items-center gap-1.5">
                <Megaphone className="w-3 h-3" /> Bot Announcements
              </div>
              <h3 className="pf-display text-base font-bold mt-0.5">Cross-Server Broadcasts</h3>
            </div>
            <span
              className={`inline-flex items-center gap-1.5 text-[11px] font-bold uppercase px-2.5 py-1 rounded ${
                s.broadcastAnnouncementsEnabled
                  ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                  : 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]'
              }`}
            >
              {s.broadcastAnnouncementsEnabled ? 'Opted In' : 'Opted Out'}
            </span>
          </div>

          <label className="flex items-start justify-between gap-4 text-sm cursor-pointer">
            <div className="space-y-1">
              <div className="font-medium leading-tight">Receive PerfectOddsBot Announcement Broadcasts</div>
              <div className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Occasional bot-wide announcements sent by the PerfectOddsBot developer (major feature releases, portal updates, or important service notices). Uncheck and click <strong>Save Server Settings</strong> to opt this server out of all announcement broadcasts.
              </div>
            </div>
            <input
              type="checkbox"
              className="mt-1 shrink-0"
              checked={s.broadcastAnnouncementsEnabled}
              onChange={(e) => updateField('broadcastAnnouncementsEnabled', e.target.checked)}
            />
          </label>
        </div>
        )}
      </form>
      )}

      {/* Named Lists Manager (only when Movie Club / Watchlist is enabled) */}
      {subTab === 'movieclub' && s.watchlistExpansion && (
        <div className="pf-card p-5 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="pf-micro text-primary-400">Named Server Lists &amp; Wheel Schedules</div>
            <h3 className="pf-display text-base font-bold mt-0.5">Manage Lists</h3>
            <p className="text-xs text-[var(--pf-muted)] mt-1">
              Click <strong>Edit / Schedule</strong> on any list below (including your default Watchlist) to configure automated wheel spins, spoiler discussion threads, caps, and media types.
            </p>
          </div>
          <button
            type="button"
            onClick={() => {
              setShowCreateList((v) => !v);
              setEditingListId(null);
            }}
            className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 cursor-pointer shrink-0"
          >
            {showCreateList ? (
              <>
                <X className="w-3.5 h-3.5" /> Close
              </>
            ) : (
              <>
                <Plus className="w-3.5 h-3.5" /> New Named List
              </>
            )}
          </button>
        </div>

        <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md">
          {lists.map((l) => {
            const isEditing = editingListId === l.ID;
            return (
              <div key={l.ID} className="p-3.5 space-y-3 text-sm">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <div className="font-semibold">
                      {l.Name}{' '}
                      {l.IsDefault && (
                        <span className="ml-1.5 text-[10px] uppercase bg-primary-500/20 text-primary-400 px-2 py-0.5 rounded">
                          Default
                        </span>
                      )}
                    </div>
                    <div className="text-xs text-[var(--pf-muted)]">
                      Types: {l.AllowedMediaTypes} • Cap: {l.MaxItemsPerUser > 0 ? `${l.MaxItemsPerUser}/user` : 'Unlimited'} •{' '}
                      Schedule: {formatScheduleSummary(l)}
                      {l.NextSpinAt ? ` • Next: ${new Date(l.NextSpinAt).toLocaleString()}` : ''}
                      {l.AutoCreateThread ? ` • Thread: Auto${l.ThreadSpoiler ? ' (Spoiler)' : ''}` : ''}
                      {l.SpinRiggingEnabled ? ` • Wheel Boosts: ON (max ${l.MaxWeightPerItem ?? 5}x)` : ''}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => (isEditing ? setEditingListId(null) : startEditingList(l))}
                      className="inline-flex items-center gap-1 text-xs border border-[var(--pf-border)] hover:border-primary-500 rounded px-2.5 py-1 cursor-pointer"
                    >
                      {isEditing ? (
                        <>
                          <X className="w-3.5 h-3.5" /> Close
                        </>
                      ) : (
                        <>
                          <Pencil className="w-3.5 h-3.5" /> Edit / Schedule
                        </>
                      )}
                    </button>
                    {!l.IsDefault && (
                      <button
                        type="button"
                        onClick={() => handleSetDefault(l.ID)}
                        className="text-xs border border-[var(--pf-border)] hover:border-primary-500 rounded px-2.5 py-1 cursor-pointer"
                      >
                        Set Default
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => handleDeleteList(l)}
                      className="p-1.5 text-red-400 hover:text-red-300 cursor-pointer"
                      title="Delete list"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>

                {isEditing && (
                  <form
                    onSubmit={(e) => handleSaveListEdit(e, l.ID)}
                    className="pt-3 border-t border-[var(--pf-border)] space-y-4"
                  >
                    {renderListFields(editForm, setEditForm, true)}
                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setEditingListId(null)}
                        className="text-xs border border-[var(--pf-border)] hover:border-primary-500 rounded-md px-3.5 py-2 cursor-pointer"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={savingList}
                        className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer disabled:opacity-50"
                      >
                        <Save className="w-3.5 h-3.5" /> {savingList ? 'Saving...' : 'Save List Changes'}
                      </button>
                    </div>
                  </form>
                )}
              </div>
            );
          })}
        </div>

        {showCreateList && (
          <form onSubmit={handleCreateList} className="pt-4 space-y-4 border-t border-[var(--pf-border)]">
            <div className="pf-micro text-[var(--pf-muted)]">Create New Named List</div>
            {renderListFields(createForm, setCreateForm, false)}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowCreateList(false)}
                className="text-xs border border-[var(--pf-border)] hover:border-primary-500 rounded-md px-3.5 py-2 cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={creatingList}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer disabled:opacity-50"
              >
                <Plus className="w-4 h-4" /> {creatingList ? 'Creating...' : 'Create List'}
              </button>
            </div>
          </form>
        )}
        </div>
      )}

      {/* Danger Zone — Full Server Data Wipe */}
      {subTab === 'danger' && (
      <div className="pf-card p-5 border-red-500/40 space-y-3">
        <div className="flex items-center gap-2 text-red-700 dark:text-red-400 pf-micro">
          <ShieldAlert className="w-4 h-4" /> Danger Zone
        </div>
        <div>
          <h3 className="font-semibold text-base">Delete all server data for {guildName}</h3>
          <p className="text-xs text-[var(--pf-muted)] mt-1 leading-relaxed">
            Permanently removes <strong>all</strong> PerfectOddsBot data for this server — bets, parlays, member points &amp; leaderboards, card inventories &amp; history, watchlists, ratings, polls, activity logs, channel configuration, and public share link. Users&apos; personal cross-server watchlists are not affected.
            {s.premiumEnabled && (
              <>
                {' '}
                <span className="text-amber-800 dark:text-amber-300 font-medium">
                  This does not cancel your Premium subscription — if you are subscribed, please cancel in the Discord App Store.
                </span>
              </>
            )}
          </p>
          <p className="text-xs text-[var(--pf-muted)] mt-2">
            Type <span className="font-mono text-[var(--pf-text)] font-semibold">{guildName}</span> to confirm.
          </p>
        </div>
        <div className="flex flex-col sm:flex-row gap-2.5 max-w-lg pt-1">
          <input
            value={wipeConfirmName}
            onChange={(e) => setWipeConfirmName(e.target.value)}
            placeholder={`Type "${guildName}" to confirm`}
            className="pf-input text-sm px-3 py-2 flex-1"
          />
          <button
            type="button"
            disabled={wipingServer || wipeConfirmName.trim().toLowerCase() !== guildName.trim().toLowerCase()}
            onClick={handleDangerWipeServer}
            className="inline-flex items-center justify-center gap-1.5 rounded-md bg-pf-loss disabled:opacity-40 hover:bg-red-700 text-white font-medium text-sm px-4 py-2 transition cursor-pointer shrink-0"
          >
            <Trash2 className="w-4 h-4" /> {wipingServer ? 'Deleting...' : 'Delete All Server Data'}
          </button>
        </div>
      </div>
      )}
    </div>
  );
};
