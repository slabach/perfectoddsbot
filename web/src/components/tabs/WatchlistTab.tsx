import React, { useEffect, useMemo, useState } from 'react';
import {
  BarChart3,
  BookOpen,
  ExternalLink,
  Film,
  ListChecks,
  Loader2,
  Pencil,
  Plus,
  Search,
  ShoppingBag,
  Sparkles,
  Star,
  Trash2,
  Tv,
  Upload,
  UserCheck,
  Vote,
  X,
  Zap,
} from 'lucide-react';
import { apiFetch } from '../../api';
import { getTMDBLanguage, useTranslation } from '../../i18n';
import { handleExternalLinkClick, resolveImageUrl } from '../../discordActivity';
import { GuildMemberOption, MediaSearchHit, WatchlistItem, WatchlistList } from '../../types';
import { CurrencyConfig, formatCurrency } from '../../utils/currency';
import { ImportResult, ImportWatchlistModal } from '../ImportWatchlistModal';
import { WatchlistDetailModal } from '../WatchlistDetailModal';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';
import { InsightsTab } from './InsightsTab';
import { PollsTab } from './PollsTab';

export type WatchlistSubTab = 'lists' | 'polls' | 'insights';

interface Props {
  guildId: string;
  isAdmin: boolean;
  currentUserId: string;
  readOnly?: boolean;
  initialLists?: WatchlistList[];
  initialItems?: WatchlistItem[];
  initialSubTab?: WatchlistSubTab;
  onSubTabChange?: (sub: WatchlistSubTab) => void;
  onOpenStore?: () => void;
  currency?: CurrencyConfig;
}

export const WatchlistTab: React.FC<Props> = ({
  guildId,
  isAdmin,
  currentUserId,
  readOnly = false,
  initialLists,
  initialItems,
  initialSubTab = 'lists',
  onSubTabChange,
  onOpenStore,
  currency,
}) => {
  const { locale, t } = useTranslation();
  const confirmDialog = useConfirm();
  const toast = useToast();
  const [lists, setLists] = useState<WatchlistList[]>(initialLists || []);
  const [selectedListId, setSelectedListId] = useState<string>('all');
  const [statusFilter, setStatusFilter] = useState<string>('unwatched');
  const [typeFilter, setTypeFilter] = useState<string>('all');
  const [searchText, setSearchText] = useState('');
  const [items, setItems] = useState<WatchlistItem[]>(initialItems || []);
  const [loading, setLoading] = useState(!readOnly);

  // Add modal state
  const [showAdd, setShowAdd] = useState(false);
  const [addListId, setAddListId] = useState<number>(0);
  const [addQuery, setAddQuery] = useState('');
  const [addTags, setAddTags] = useState('');
  const [searchHits, setSearchHits] = useState<MediaSearchHit[]>([]);
  const [searching, setSearching] = useState(false);
  const [addingItem, setAddingItem] = useState(false);

  // Rate modal state
  const [ratingItem, setRatingItem] = useState<WatchlistItem | null>(null);
  const [rateScore, setRateScore] = useState('8.0');
  const [rateReview, setRateReview] = useState('');
  const [submittingRating, setSubmittingRating] = useState(false);

  // Title detail popout modal (keyed by ID so live rating/edit reloads stay in sync)
  const [detailItemId, setDetailItemId] = useState<number | null>(null);
  const detailItem = detailItemId !== null ? items.find((it) => it.ID === detailItemId) ?? null : null;

  // Import modal state
  const [showImport, setShowImport] = useState(false);

  // Edit entry modal state (admin)
  const [members, setMembers] = useState<GuildMemberOption[]>([]);
  const [editingItem, setEditingItem] = useState<WatchlistItem | null>(null);
  const [editUserMode, setEditUserMode] = useState<'member' | 'custom'>('member');
  const [editMemberId, setEditMemberId] = useState('');
  const [editCustomUser, setEditCustomUser] = useState('');
  const [editStatus, setEditStatus] = useState('unwatched');
  const [editListId, setEditListId] = useState<number>(0);
  const [editTags, setEditTags] = useState('');
  const [savingEdit, setSavingEdit] = useState(false);

  // Wheel spin busy state
  const [spinning, setSpinning] = useState(false);
  const [subTab, setSubTab] = useState<WatchlistSubTab>(initialSubTab);
  const [ticketCount, setTicketCount] = useState<number>(0);
  const [boostingItemId, setBoostingItemId] = useState<number | null>(null);

  useEffect(() => {
    setSubTab(initialSubTab);
  }, [initialSubTab]);

  const selectSubTab = (next: WatchlistSubTab) => {
    setSubTab(next);
    onSubTabChange?.(next);
  };

  const listById = useMemo(() => new Map(lists.map((l) => [l.ID, l])), [lists]);
  const hasAnyRiggedList = useMemo(() => lists.some((l) => Boolean(l.SpinRiggingEnabled)), [lists]);

  const openAddModal = () => {
    const defaultList = lists.find((l) => l.IsDefault) ?? lists[0];
    const targetId = selectedListId !== 'all' ? Number(selectedListId) : defaultList?.ID ?? 0;
    setAddListId(targetId || defaultList?.ID || 0);
    setSearchHits([]);
    setShowAdd(true);
  };

  useEffect(() => {
    if (readOnly || !isAdmin) return;
    apiFetch<{ members: GuildMemberOption[] }>(`/api/guilds/${guildId}/members`)
      .then((res) => setMembers(res.members || []))
      .catch(() => setMembers([]));
  }, [guildId, isAdmin, readOnly]);

  const loadData = async () => {
    if (readOnly) return;
    setLoading(true);
    try {
      const [listsRes, itemsRes] = await Promise.all([
        apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`),
        apiFetch<{ items: WatchlistItem[]; wheelBoostTicketCount?: number }>(
          `/api/guilds/${guildId}/items?listId=${selectedListId}&status=${statusFilter}&type=${typeFilter}&q=${encodeURIComponent(searchText)}`
        ),
      ]);
      setLists(listsRes.lists || []);
      setItems(itemsRes.items || []);
      setTicketCount(itemsRes.wheelBoostTicketCount ?? 0);
      if (addListId === 0 && listsRes.lists?.length) {
        setAddListId(listsRes.lists[0].ID);
      }
    } catch (e: any) {
      toast.error(e.message || 'Failed to load watchlist');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId, selectedListId, statusFilter, typeFilter]);

  useEffect(() => {
    if (!showAdd || addQuery.trim().length < 2) {
      setSearchHits([]);
      return;
    }
    const timer = setTimeout(async () => {
      setSearching(true);
      try {
        const target = lists.find((l) => l.ID === addListId);
        const types = target?.AllowedMediaTypes || 'movie,tv';
        const res = await apiFetch<{ results: MediaSearchHit[] }>(
          `/api/search?q=${encodeURIComponent(addQuery)}&types=${encodeURIComponent(types)}&lang=${encodeURIComponent(getTMDBLanguage(locale))}`
        );
        setSearchHits(res.results || []);
      } catch {
        setSearchHits([]);
      } finally {
        setSearching(false);
      }
    }, 300);
    return () => clearTimeout(timer);
  }, [addQuery, addListId, showAdd, lists, locale]);

  const displayedItems = readOnly
    ? items.filter((it) => {
        if (selectedListId !== 'all' && String(it.ListID) !== selectedListId) return false;
        if (statusFilter !== 'all' && it.Status !== statusFilter) return false;
        if (typeFilter !== 'all' && it.MediaType !== typeFilter) return false;
        if (searchText && !it.Title.toLowerCase().includes(searchText.toLowerCase())) return false;
        return true;
      })
    : items;

  const handleAddHit = async (hit?: MediaSearchHit) => {
    if (addingItem) return;
    setAddingItem(true);
    try {
      const payload: any = { listId: addListId, tags: addTags };
      if (hit) {
        payload.mediaType = hit.mediaType;
        payload.externalId = hit.externalId;
      } else {
        payload.query = addQuery;
      }
      const res = await apiFetch<{ item: WatchlistItem; pointsAwarded: number }>(`/api/guilds/${guildId}/items`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setShowAdd(false);
      setAddQuery('');
      setAddTags('');
      setSearchHits([]);
      toast.success(
        `Added "${res.item.Title}"${res.pointsAwarded > 0 ? ` (+${formatCurrency(res.pointsAwarded, currency)})` : ''} and synced to Discord.`
      );
      loadData();
    } catch (e: any) {
      toast.error((e.message || 'Failed to add title').replace(/\*\*/g, ''));
    } finally {
      setAddingItem(false);
    }
  };

  const handleStatusChange = async (item: WatchlistItem, newStatus: string) => {
    try {
      await apiFetch(`/api/guilds/${guildId}/items/${item.ID}`, {
        method: 'PATCH',
        body: JSON.stringify({ status: newStatus }),
      });
      loadData();
    } catch (e: any) {
      toast.error(e.message || 'Failed to update status');
    }
  };

  const handleDelete = async (item: WatchlistItem) => {
    const ok = await confirmDialog({
      eyebrow: 'Remove Title',
      title: `Remove "${item.Title}"?`,
      message: `Remove "${item.Title}" from the watchlist?`,
      confirmLabel: 'Remove',
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/items/${item.ID}`, { method: 'DELETE' });
      loadData();
    } catch (e: any) {
      toast.error(e.message || 'Failed to remove title');
    }
  };

  const handleSubmitRating = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ratingItem || submittingRating) return;
    setSubmittingRating(true);
    try {
      const res = await apiFetch<{ averageScore: number; pointsAwarded: number }>(
        `/api/guilds/${guildId}/items/${ratingItem.ID}/rate`,
        {
          method: 'POST',
          body: JSON.stringify({ score: parseFloat(rateScore), review: rateReview }),
        }
      );
      toast.success(
        `Rated "${ratingItem.Title}" (${rateScore}/10 — Server Avg: ${res.averageScore}/10)${
          res.pointsAwarded > 0 ? ` • +${formatCurrency(res.pointsAwarded, currency)}` : ''
        }`
      );
      setRatingItem(null);
      loadData();
    } catch (err: any) {
      toast.error(err.message || 'Failed to submit rating');
    } finally {
      setSubmittingRating(false);
    }
  };

  const openEditModal = (item: WatchlistItem) => {
    setEditingItem(item);
    setEditStatus(item.Status);
    setEditListId(item.ListID);
    setEditTags((item.Tags || []).map((t) => t.Name).join(', '));
    const matchedMember = item.AddedByDiscordID
      ? members.find((m) => m.discordId === item.AddedByDiscordID)
      : undefined;
    if (matchedMember) {
      setEditUserMode('member');
      setEditMemberId(matchedMember.discordId);
      setEditCustomUser(matchedMember.username);
    } else if (members.length > 0 && (!item.AddedByDiscordID || item.AddedByUsername.startsWith('User not found'))) {
      setEditUserMode('member');
      setEditMemberId('');
      setEditCustomUser(item.AddedByUsername || '');
    } else {
      setEditUserMode('custom');
      setEditMemberId(item.AddedByDiscordID || '');
      setEditCustomUser(item.AddedByUsername || '');
    }
  };

  const handleSaveEdit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingItem) return;
    setSavingEdit(true);
    try {
      const body: Record<string, unknown> = {
        status: editStatus,
        listId: editListId,
        tags: editTags,
      };
      if (editUserMode === 'member') {
        if (editMemberId) {
          const picked = members.find((m) => m.discordId === editMemberId);
          body.addedByDiscordId = editMemberId;
          body.addedByUsername = picked?.username || editMemberId;
        }
      } else {
        body.addedByDiscordId = '';
        body.addedByUsername = editCustomUser.trim() || 'User not found';
      }

      await apiFetch(`/api/guilds/${guildId}/items/${editingItem.ID}`, {
        method: 'PATCH',
        body: JSON.stringify(body),
      });
      toast.success(`Updated "${editingItem.Title}".`);
      setEditingItem(null);
      loadData();
    } catch (err: any) {
      toast.error(err.message || 'Failed to update title');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleImported = (res: ImportResult) => {
    setShowImport(false);
    const details: string[] = [];
    if (res.skipped > 0) details.push(`${res.skipped} duplicate(s) skipped`);
    if (res.unresolvedUsers > 0) {
      details.push(`${res.unresolvedUsers} with unresolved user — click Edit on those cards to assign a member`);
    }
    toast.success(
      `Imported ${res.imported} title(s) into "${res.listName}"${details.length > 0 ? ` (${details.join('; ')})` : ''}.`
    );
    loadData();
  };

  const handleSpinWheel = async () => {
    const targetList =
      selectedListId !== 'all'
        ? lists.find((l) => String(l.ID) === selectedListId)
        : lists.find((l) => l.IsDefault) || lists[0];
    if (!targetList) return;
    const ok = await confirmDialog({
      eyebrow: 'Watchlist Wheel Spin',
      title: `Spin "${targetList.Name}"?`,
      message: `Pick a random unwatched title from "${targetList.Name}", mark it as Now Watching, and announce the winner in Discord.`,
      confirmLabel: 'Spin Wheel',
      tone: 'secondary',
    });
    if (!ok) return;
    setSpinning(true);
    try {
      const res = await apiFetch<{
        winner: WatchlistItem;
        threadId?: string;
        threadName?: string;
        threadWarning?: string;
      }>(`/api/guilds/${guildId}/lists/${targetList.ID}/spin`, {
        method: 'POST',
      });
      const threadNote = res.threadId ? ` Thread "${res.threadName}" created.` : '';
      toast.success(`🎡 Wheel Spin Winner for ${targetList.Name}: "${res.winner.Title}"! Announced in Discord.${threadNote}`);
      if (res.threadWarning) {
        toast.warning(res.threadWarning);
      }
      loadData();
    } catch (e: any) {
      toast.error(e.message || 'Failed to spin wheel');
    } finally {
      setSpinning(false);
    }
  };

  const handleBoostItem = async (item: WatchlistItem) => {
    if (boostingItemId !== null) return;
    setBoostingItemId(item.ID);
    try {
      const res = await apiFetch<{
        odds: { weight: number; oddsPct: number };
        wheelBoostTicketCount: number;
      }>(`/api/guilds/${guildId}/items/${item.ID}/boost`, {
        method: 'POST',
      });
      setTicketCount(res.wheelBoostTicketCount ?? 0);
      toast.success(
        `⚡ Boosted "${item.Title}" to ${res.odds.weight}x (${res.odds.oddsPct}% odds)! Remaining tickets: ${res.wheelBoostTicketCount}`
      );
      await loadData();
    } catch (e: any) {
      toast.error(e.message || 'Could not apply Wheel Boost Ticket.');
    } finally {
      setBoostingItemId(null);
    }
  };

  return (
    <div className="space-y-4">
      {/* Consolidated Watchlist Sub-Tabs */}
      {!readOnly && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap gap-1.5">
            {[
              { key: 'lists' as WatchlistSubTab, label: t('watchlist.subLists'), icon: ListChecks },
              { key: 'polls' as WatchlistSubTab, label: t('watchlist.subPolls'), icon: Vote },
              { key: 'insights' as WatchlistSubTab, label: t('watchlist.subInsights'), icon: BarChart3 },
            ].map((tab) => {
              const Icon = tab.icon;
              const active = subTab === tab.key;
              return (
                <button
                  key={tab.key}
                  type="button"
                  onClick={() => selectSubTab(tab.key)}
                  className={`inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-semibold transition cursor-pointer ${
                    active
                      ? 'bg-primary-500 text-white'
                      : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5" />
                  {tab.label}
                </button>
              );
            })}
          </div>

          {subTab === 'lists' && hasAnyRiggedList && (
            <div className="inline-flex items-center gap-2">
              <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-semibold border border-amber-400/60 bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-500/30">
                <Zap className="w-3.5 h-3.5" />
                {t('watchlist.boostTickets')} <span className="font-mono font-bold">{ticketCount}</span>
              </span>
              {ticketCount === 0 && onOpenStore && (
                <button
                  type="button"
                  onClick={onOpenStore}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold text-primary-600 dark:text-primary-400 transition cursor-pointer"
                >
                  <ShoppingBag className="w-3 h-3" /> {t('watchlist.buyInStore')}
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {!readOnly && subTab === 'polls' ? (
        <PollsTab guildId={guildId} isAdmin={isAdmin} />
      ) : !readOnly && subTab === 'insights' ? (
        <InsightsTab guildId={guildId} />
      ) : (
        <>
      {/* Unified Toolbar Card (List switcher + Actions + Filters) */}
      <div className="pf-card p-3 sm:p-3.5 space-y-3">
        {!readOnly && (
          <div className="flex flex-wrap items-center justify-between gap-2.5 pb-3 border-b border-[var(--pf-border)]">
            <div className="flex flex-wrap items-center gap-1.5">
              {lists.length > 1 && (
                <>
                  <button
                    onClick={() => setSelectedListId('all')}
                    className={`px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                      selectedListId === 'all'
                        ? 'bg-primary-500 text-white'
                        : 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                    }`}
                  >
                    {t('watchlist.allLists')}
                  </button>
                  {lists.map((l) => (
                    <button
                      key={l.ID}
                      onClick={() => setSelectedListId(String(l.ID))}
                      className={`px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                        selectedListId === String(l.ID)
                          ? 'bg-primary-500 text-white'
                          : 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                      }`}
                    >
                      {l.Name}
                      {l.MaxItemsPerUser > 0 ? ` (cap ${l.MaxItemsPerUser})` : ''}
                    </button>
                  ))}
                </>
              )}
              {lists.length === 1 && (
                <div className="flex items-center gap-2">
                  <span className="text-sm font-semibold">{lists[0].Name}</span>
                  {lists[0].MaxItemsPerUser > 0 && (
                    <span className="text-[11px] font-medium px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                      Cap {lists[0].MaxItemsPerUser}/user
                    </span>
                  )}
                </div>
              )}
            </div>

            <div
              className={
                isAdmin
                  ? 'grid grid-cols-3 sm:flex sm:items-center gap-1.5 sm:gap-2 w-full sm:w-auto'
                  : 'flex items-center w-full sm:w-auto'
              }
            >
              {isAdmin && (
                <>
                  <button
                    onClick={() => setShowImport(true)}
                    className="h-9 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold px-2.5 sm:px-3.5 transition cursor-pointer"
                  >
                    <Upload className="w-3.5 h-3.5 shrink-0" />
                    <span>{t('watchlist.importJson')}</span>
                  </button>
                  <button
                    disabled={spinning || lists.length === 0}
                    onClick={handleSpinWheel}
                    className="h-9 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md bg-secondary-500 hover:bg-secondary-600 disabled:opacity-50 text-white text-xs font-semibold px-2.5 sm:px-3.5 transition cursor-pointer"
                  >
                    <Sparkles className="w-3.5 h-3.5 shrink-0" />
                    <span>{spinning ? t('watchlist.spinning') : t('watchlist.spinWheel')}</span>
                  </button>
                </>
              )}
              <button
                onClick={openAddModal}
                className="h-9 w-full sm:w-auto inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-2.5 sm:px-3.5 transition cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5 shrink-0" /> {t('watchlist.addTitle')}
              </button>
            </div>
          </div>
        )}

        {/* Filters row */}
        <div className="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2.5">
          <div className="relative w-full sm:flex-1 sm:min-w-[200px]">
            <Search className="w-4 h-4 absolute left-3 top-1/2 -translate-y-1/2 text-[var(--pf-muted)]" />
            <input
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && loadData()}
              placeholder={t('watchlist.filterPlaceholder')}
              className="pf-input w-full pl-9 pr-3 py-1.5 text-sm"
            />
          </div>
          <div className="grid grid-cols-2 sm:flex sm:flex-wrap gap-2 w-full sm:w-auto">
            {readOnly && lists.length > 1 && (
              <select
                value={selectedListId}
                onChange={(e) => setSelectedListId(e.target.value)}
                className="pf-input col-span-2 sm:col-span-1 px-3 py-1.5 text-sm"
              >
                <option value="all">{t('watchlist.allLists')}</option>
                {lists.map((l) => (
                  <option key={l.ID} value={String(l.ID)}>
                    {l.Name}
                  </option>
                ))}
              </select>
            )}
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="pf-input w-full sm:w-auto px-2.5 sm:px-3 py-1.5 text-sm"
            >
              <option value="unwatched">{t('watchlist.statusUnwatched')}</option>
              <option value="watching">{t('watchlist.statusWatching')}</option>
              <option value="watched">{t('watchlist.statusWatched')}</option>
              <option value="all">{t('watchlist.statusAll')}</option>
            </select>
            <select
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value)}
              className="pf-input w-full sm:w-auto px-2.5 sm:px-3 py-1.5 text-sm"
            >
              <option value="all">{t('watchlist.typeAll')}</option>
              <option value="movie">{t('watchlist.typeMovie')}</option>
              <option value="tv">{t('watchlist.typeTV')}</option>
              <option value="book">{t('watchlist.typeBook')}</option>
            </select>
          </div>
        </div>
      </div>

      {/* Poster Grid */}
      {loading ? (
        <div className="text-center py-12 text-sm text-[var(--pf-muted)]">{t('watchlist.loading')}</div>
      ) : displayedItems.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">
          {t('watchlist.empty')}
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {displayedItems.map((item) => {
            const canRemove = !readOnly && (isAdmin || item.AddedByDiscordID === currentUserId);
            const streamList = item.providers?.flatrate || item.providers?.free || [];
            return (
              <div
                key={item.ID}
                className="pf-card overflow-hidden flex flex-col hover:border-primary-500/60 transition"
              >
                <div
                  role="button"
                  tabIndex={0}
                  onClick={() => setDetailItemId(item.ID)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      setDetailItemId(item.ID);
                    }
                  }}
                  className="flex gap-3.5 p-3.5 flex-1 cursor-pointer text-left"
                >
                  {item.PosterURL ? (
                    <img
                      src={resolveImageUrl(item.PosterURL)}
                      alt={item.Title}
                      className="w-20 h-28 object-cover rounded shrink-0 bg-tertiary-950"
                    />
                  ) : (
                    <div className="w-20 h-28 rounded shrink-0 bg-tertiary-950 flex items-center justify-center text-[var(--pf-muted)]">
                      {item.MediaType === 'tv' ? <Tv className="w-6 h-6" /> : item.MediaType === 'book' ? <BookOpen className="w-6 h-6" /> : <Film className="w-6 h-6" />}
                    </div>
                  )}
                  <div className="min-w-0 flex-1 flex flex-col">
                    <div className="flex items-start justify-between gap-2">
                      <h3 className="font-semibold text-sm leading-snug line-clamp-2">
                        {item.Title}{' '}
                        {item.ReleaseYear > 0 && (
                          <span className="text-[var(--pf-muted)] font-normal">({item.ReleaseYear})</span>
                        )}
                      </h3>
                      <span
                        className={`shrink-0 text-[10px] uppercase font-bold px-2 py-0.5 rounded ${
                          item.Status === 'watching'
                            ? 'bg-primary-500/20 text-primary-400'
                            : item.Status === 'watched'
                            ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                            : 'bg-tertiary-700/60 text-tertiary-200'
                        }`}
                      >
                        {item.Status}
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-[var(--pf-muted)] mt-1">
                      <span>{item.MediaType === 'tv' ? 'TV' : item.MediaType === 'book' ? 'Book' : 'Movie'}</span>
                      {item.MediaType === 'book' && Number(item.metadata?.pageCount || 0) > 0 && (
                        <span>• {item.metadata?.pageCount}p</span>
                      )}
                      {item.ExternalRating > 0 && (
                        <span className="inline-flex items-center gap-1 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] px-1.5 py-0.5 text-[11px]">
                          {(() => {
                            const src = (item.ExternalRatingSource || '').toLowerCase();
                            if (src === 'imdb') return 'IMDb';
                            if (src === 'openlibrary') return 'Open Library';
                            if (src === 'googlebooks') return 'Google Books';
                            return 'TMDB';
                          })()} ★{' '}
                          {item.ExternalRating.toFixed(1)}
                        </span>
                      )}
                      {item.ratingCount > 0 ? (
                        <span className="inline-flex items-center gap-1 rounded bg-primary-500/15 border border-primary-500/30 text-primary-500 dark:text-primary-400 font-semibold px-1.5 py-0.5 text-[11px]">
                          Server ★ {item.serverRating.toFixed(1)} ({item.ratingCount})
                        </span>
                      ) : (
                        <span className="inline-flex items-center rounded border border-dashed border-[var(--pf-border)] px-1.5 py-0.5 text-[11px] text-[var(--pf-muted)]">
                          Server: Unrated
                        </span>
                      )}
                      {item.Status === 'unwatched' && listById.get(item.ListID)?.SpinRiggingEnabled && (item.spinOddsPct ?? 0) > 0 && (
                        <span
                          title={
                            item.boosters && item.boosters.length > 0
                              ? `Boosted by ${item.boosters.join(', ')}`
                              : 'Current wheel spin probability'
                          }
                          className={`inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-semibold ${
                            (item.boostCount ?? 0) > 0
                              ? 'bg-amber-100 text-amber-900 border-amber-300 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-500/30'
                              : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]'
                          }`}
                        >
                          <Zap className="w-3 h-3" />
                          {item.spinOddsPct!.toFixed(1)}%
                          {(item.boostCount ?? 0) > 0 && ` (${item.spinWeight?.toFixed(1)}x)`}
                        </span>
                      )}
                    </div>
                    {item.Status === 'unwatched' && item.boosters && item.boosters.length > 0 && (
                      <div className="text-[11px] text-amber-800 dark:text-amber-300 mt-1 truncate">
                        Boosted by {item.boosters.join(', ')}
                      </div>
                    )}

                    {item.Overview && (
                      <p className="text-xs text-[var(--pf-muted)] line-clamp-2 mt-1.5 leading-relaxed">
                        {item.Overview}
                      </p>
                    )}

                    {streamList.length > 0 && (
                      <div className="text-[11px] text-tertiary-600 dark:text-tertiary-300 mt-1.5 truncate">
                        Stream: {streamList.slice(0, 3).join(', ')}
                      </div>
                    )}

                    <div className="mt-auto pt-2 flex items-center justify-between gap-2 text-[11px] text-[var(--pf-muted)]">
                      {item.AddedByUsername?.startsWith('User not found') ? (
                        isAdmin && !readOnly ? (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              openEditModal(item);
                            }}
                            className="inline-flex items-center gap-1 text-amber-600 hover:text-amber-700 dark:text-amber-400 dark:hover:text-amber-300 font-medium cursor-pointer truncate"
                            title="Click to assign a server member"
                          >
                            <UserCheck className="w-3 h-3 shrink-0" />
                            <span className="truncate">{item.AddedByUsername}</span>
                          </button>
                        ) : (
                          <span className="text-amber-600 dark:text-amber-400 truncate">{item.AddedByUsername}</span>
                        )
                      ) : (
                        <span className="truncate">by {item.AddedByUsername || 'Member'}</span>
                      )}
                      <div className="flex items-center gap-2 shrink-0">
                        {item.TrailerURL && (
                          <a
                            href={item.TrailerURL}
                            target="_blank"
                            rel="noreferrer"
                            onClick={(e) => {
                              e.stopPropagation();
                              handleExternalLinkClick(e, item.TrailerURL);
                            }}
                            className="inline-flex items-center gap-0.5 text-primary-500 dark:text-primary-400 hover:underline"
                          >
                            Trailer <ExternalLink className="w-3 h-3" />
                          </a>
                        )}
                        {item.IMDbID && (
                          <a
                            href={`https://www.imdb.com/title/${item.IMDbID}/`}
                            target="_blank"
                            rel="noreferrer"
                            onClick={(e) => {
                              e.stopPropagation();
                              handleExternalLinkClick(e, `https://www.imdb.com/title/${item.IMDbID}/`);
                            }}
                            className="inline-flex items-center gap-0.5 text-primary-500 dark:text-primary-400 hover:underline"
                          >
                            IMDb <ExternalLink className="w-3 h-3" />
                          </a>
                        )}
                      </div>
                    </div>
                  </div>
                </div>

                {!readOnly && (
                  <div className="border-t border-[var(--pf-border)] px-3.5 py-2 bg-[var(--pf-card-alt)] flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2.5">
                      <button
                        onClick={() => {
                          setRatingItem(item);
                          setRateScore(item.userRating ? String(item.userRating) : '8.0');
                          setRateReview(item.userReview || '');
                        }}
                        className="inline-flex items-center gap-1 py-1 text-xs font-medium text-primary-400 hover:text-primary-300 cursor-pointer"
                      >
                        <Star className="w-3.5 h-3.5" />
                        {item.userRating ? `Rated ${item.userRating}/10` : 'Rate'}
                      </button>

                      {item.Status === 'unwatched' && listById.get(item.ListID)?.SpinRiggingEnabled && (() => {
                        const parentList = listById.get(item.ListID)!;
                        const maxWeight = parentList.MaxWeightPerItem ?? 5;
                        const atMaxWeight = (item.spinWeight ?? 1) >= maxWeight;
                        return ticketCount > 0 ? (
                          <button
                            type="button"
                            disabled={atMaxWeight || boostingItemId !== null}
                            onClick={() => void handleBoostItem(item)}
                            title={atMaxWeight ? `Reached max ${maxWeight}x weight` : 'Spend 1 Wheel Boost Ticket'}
                            className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-100 hover:bg-amber-200 text-amber-900 dark:bg-amber-500/15 dark:hover:bg-amber-500/25 dark:text-amber-300 disabled:opacity-45 text-xs font-semibold transition cursor-pointer"
                          >
                            {boostingItemId === item.ID ? (
                              <Loader2 className="w-3 h-3 animate-spin" />
                            ) : (
                              <Zap className="w-3 h-3" />
                            )}
                            {atMaxWeight ? 'Maxed' : 'Boost'}
                          </button>
                        ) : onOpenStore ? (
                          <button
                            type="button"
                            onClick={onOpenStore}
                            className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pf-border)] hover:border-amber-400 text-[11px] font-medium text-[var(--pf-muted)] hover:text-amber-700 dark:hover:text-amber-300 transition cursor-pointer"
                          >
                            <Zap className="w-3 h-3" /> Get Tickets
                          </button>
                        ) : null;
                      })()}
                    </div>

                    <div className="flex items-center gap-1.5 sm:gap-2">
                      {isAdmin && (
                        <>
                          <button
                            type="button"
                            onClick={() => openEditModal(item)}
                            className="p-1.5 rounded text-[var(--pf-muted)] hover:text-primary-400 cursor-pointer"
                            title="Edit entry (user, status, list, tags)"
                          >
                            <Pencil className="w-3.5 h-3.5" />
                          </button>
                          <select
                            value={item.Status}
                            onChange={(e) => handleStatusChange(item, e.target.value)}
                            className="pf-input text-xs px-2 py-1"
                          >
                            <option value="unwatched">Unwatched</option>
                            <option value="watching">Watching</option>
                            <option value="watched">Watched</option>
                          </select>
                        </>
                      )}
                      {canRemove && (
                        <button
                          onClick={() => handleDelete(item)}
                          className="p-1.5 rounded text-red-400 hover:text-red-300 cursor-pointer"
                          title="Remove title"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      {/* Add Title Modal */}
      {showAdd && (() => {
        const selectedAddList = lists.find((l) => l.ID === addListId);
        const allowedAddTypes = (selectedAddList?.AllowedMediaTypes || 'movie,tv')
          .split(',')
          .map((s) => s.trim().toLowerCase())
          .filter(Boolean);
        const isBookOnly = allowedAddTypes.length === 1 && allowedAddTypes[0] === 'book';
        const allowsBooks = allowedAddTypes.includes('book');
        const searchLabel = isBookOnly
          ? 'Search Book by Title, Author, or ISBN'
          : allowsBooks
          ? 'Search Title, Author, ISBN, or Paste IMDb Link'
          : 'Search Title or Paste IMDb Link';
        const searchPlaceholder = isBookOnly
          ? 'The Hobbit, Frank Herbert, or 9780547928227'
          : allowsBooks
          ? 'Inception, The Hobbit, ISBN, or IMDb link'
          : 'Inception or https://www.imdb.com/title/tt1375666/';

        return (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-3 sm:p-4">
          <div className="pf-card w-full max-w-lg max-h-[90dvh] overflow-y-auto p-4 sm:p-5 space-y-4">
            <div className="flex items-center justify-between gap-2">
              <h3 className="pf-display text-base font-bold">
                {isBookOnly ? 'Add Book to List' : 'Add Title to Watchlist'}
              </h3>
              <button
                onClick={() => {
                  setShowAdd(false);
                }}
                aria-label="Close modal"
                className="p-1.5 -mr-1.5 rounded-md cursor-pointer text-[var(--pf-muted)] hover:text-[var(--pf-text)] shrink-0"
              >
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="space-y-3">
              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">Target List</label>
                <select
                  value={addListId}
                  onChange={(e) => {
                    setAddListId(Number(e.target.value));
                    setSearchHits([]);
                  }}
                  className="pf-input w-full px-3 py-2 text-sm"
                >
                  {lists.map((l) => (
                    <option key={l.ID} value={l.ID}>
                      {l.Name} ({l.AllowedMediaTypes})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">
                  {searchLabel}
                </label>
                <input
                  value={addQuery}
                  onChange={(e) => setAddQuery(e.target.value)}
                  placeholder={searchPlaceholder}
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>

              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">Tags (optional, comma-separated)</label>
                <input
                  value={addTags}
                  onChange={(e) => setAddTags(e.target.value)}
                  placeholder="sci-fi, classic"
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>

              {searching && <div className="text-xs text-[var(--pf-muted)]">Searching TMDB...</div>}

              {searchHits.length > 0 && (
                <div className="max-h-60 overflow-y-auto divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md">
                  {searchHits.map((hit) => (
                    <button
                      key={hit.token}
                      type="button"
                      disabled={addingItem}
                      onClick={() => handleAddHit(hit)}
                      className="w-full text-left px-3 py-2.5 hover:bg-primary-500/15 disabled:opacity-50 flex items-center justify-between gap-2 text-sm transition cursor-pointer"
                    >
                      <span className="min-w-0">
                        <span className="font-medium">{hit.title}</span>
                        {hit.releaseYear > 0 && (
                          <span className="text-[var(--pf-muted)] ml-1.5">({hit.releaseYear})</span>
                        )}
                      </span>
                      <span className="text-xs uppercase font-semibold text-primary-400 shrink-0">{hit.mediaType}</span>
                    </button>
                  ))}
                </div>
              )}

              {!isBookOnly && addQuery.includes('imdb.com') && searchHits.length === 0 && !searching && (
                <button
                  type="button"
                  disabled={addingItem}
                  onClick={() => handleAddHit()}
                  className="w-full rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-sm font-semibold py-2 cursor-pointer"
                >
                  {addingItem ? 'Adding...' : 'Add via IMDb Link'}
                </button>
              )}
            </div>
          </div>
        </div>
        );
      })()}

      {/* Import Watchlist Modal */}
      {isAdmin && showImport && (
        <ImportWatchlistModal
          guildId={guildId}
          lists={lists}
          defaultListId={selectedListId !== 'all' ? Number(selectedListId) : undefined}
          onClose={() => setShowImport(false)}
          onImported={handleImported}
        />
      )}

      {/* Title Detail Popout Modal */}
      {detailItem && (
        <WatchlistDetailModal
          guildId={guildId}
          item={detailItem}
          listName={lists.find((l) => l.ID === detailItem.ListID)?.Name}
          isAdmin={isAdmin}
          readOnly={readOnly}
          currency={currency}
          onClose={() => setDetailItemId(null)}
          onRate={(it) => {
            setRatingItem(it);
            setRateScore(it.userRating ? String(it.userRating) : '8.0');
            setRateReview(it.userReview || '');
          }}
          onEdit={(it) => openEditModal(it)}
          onStatusChange={(it, nextStatus) => handleStatusChange(it, nextStatus)}
        />
      )}

      {/* Edit Watchlist Entry Modal */}
      {isAdmin && editingItem && (
        <div className="fixed inset-0 z-[55] bg-black/70 flex items-center justify-center p-3 sm:p-4">
          <form onSubmit={handleSaveEdit} className="pf-card w-full max-w-md max-h-[90dvh] overflow-y-auto p-4 sm:p-5 space-y-4">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="pf-micro text-primary-400">Edit Watchlist Entry</div>
                <h3 className="pf-display text-base font-bold truncate mt-0.5">{editingItem.Title}</h3>
              </div>
              <button
                type="button"
                onClick={() => setEditingItem(null)}
                aria-label="Close modal"
                className="p-1.5 -mr-1.5 rounded-md cursor-pointer text-[var(--pf-muted)] hover:text-[var(--pf-text)] shrink-0"
              >
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="space-y-3">
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label className="text-xs font-medium">Added By (User)</label>
                  <button
                    type="button"
                    onClick={() => setEditUserMode((m) => (m === 'member' ? 'custom' : 'member'))}
                    className="text-[11px] text-primary-400 hover:underline cursor-pointer"
                  >
                    {editUserMode === 'member' ? 'Enter custom name instead' : 'Pick from server members'}
                  </button>
                </div>

                {editUserMode === 'member' ? (
                  <>
                    <select
                      value={editMemberId}
                      onChange={(e) => setEditMemberId(e.target.value)}
                      className="pf-input w-full px-3 py-2 text-sm"
                    >
                      <option value="">
                        Keep current ({editingItem.AddedByUsername || 'User not found'})
                      </option>
                      {members.map((m) => (
                        <option key={m.discordId} value={m.discordId}>
                          {m.username}
                        </option>
                      ))}
                    </select>
                    <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                      Assign this entry to a Discord member in your server.
                    </p>
                  </>
                ) : (
                  <>
                    <input
                      value={editCustomUser}
                      onChange={(e) => setEditCustomUser(e.target.value)}
                      placeholder="Display name (e.g., Byron)"
                      className="pf-input w-full px-3 py-2 text-sm"
                    />
                    <p className="text-[11px] text-[var(--pf-muted)] mt-1">
                      Sets a custom display name without linking a Discord user ID.
                    </p>
                  </>
                )}
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="text-xs font-medium block mb-1">Status</label>
                  <select
                    value={editStatus}
                    onChange={(e) => setEditStatus(e.target.value)}
                    className="pf-input w-full px-3 py-2 text-sm"
                  >
                    <option value="unwatched">Unwatched</option>
                    <option value="watching">Watching</option>
                    <option value="watched">Watched</option>
                  </select>
                </div>

                <div>
                  <label className="text-xs font-medium block mb-1">List</label>
                  <select
                    value={editListId}
                    onChange={(e) => setEditListId(Number(e.target.value))}
                    className="pf-input w-full px-3 py-2 text-sm"
                  >
                    {lists.map((l) => (
                      <option key={l.ID} value={l.ID}>
                        {l.Name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div>
                <label className="text-xs font-medium block mb-1">Tags (comma-separated)</label>
                <input
                  value={editTags}
                  onChange={(e) => setEditTags(e.target.value)}
                  placeholder="sci-fi, classic"
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setEditingItem(null)}
                className="px-4 py-2 text-xs rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={savingEdit}
                className="px-4 py-2 text-xs rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold cursor-pointer disabled:opacity-50"
              >
                {savingEdit ? 'Saving...' : 'Save Changes'}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Rating Modal */}
      {ratingItem && (
        <div className="fixed inset-0 z-[55] bg-black/70 flex items-center justify-center p-3 sm:p-4">
          <form onSubmit={handleSubmitRating} className="pf-card w-full max-w-md max-h-[90dvh] overflow-y-auto p-4 sm:p-5 space-y-4">
            <div className="flex items-center justify-between gap-2">
              <h3 className="pf-display text-base font-bold truncate">Rate: {ratingItem.Title}</h3>
              <button
                type="button"
                onClick={() => setRatingItem(null)}
                aria-label="Close modal"
                className="p-1.5 -mr-1.5 rounded-md cursor-pointer text-[var(--pf-muted)] hover:text-[var(--pf-text)] shrink-0"
              >
                <X className="w-5 h-5" />
              </button>
            </div>
            <div>
              <label className="pf-micro text-[var(--pf-muted)] block mb-1">Score (1.0 – 10.0)</label>
              <input
                type="number"
                step="0.1"
                min="1"
                max="10"
                required
                value={rateScore}
                onChange={(e) => setRateScore(e.target.value)}
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
            <div>
              <label className="pf-micro text-[var(--pf-muted)] block mb-1">Mini-Review (optional)</label>
              <textarea
                rows={3}
                maxLength={500}
                value={rateReview}
                onChange={(e) => setRateReview(e.target.value)}
                placeholder="Quick thoughts..."
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setRatingItem(null)}
                className="px-4 py-2 text-sm rounded-md border border-[var(--pf-border)] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={submittingRating}
                className="px-4 py-2 text-sm rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white font-semibold cursor-pointer"
              >
                {submittingRating ? 'Saving...' : 'Save Rating'}
              </button>
            </div>
          </form>
        </div>
      )}
        </>
      )}
    </div>
  );
};
