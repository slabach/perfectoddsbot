import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  BarChart3,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Coins,
  Crown,
  Eye,
  Hash,
  Loader2,
  Lock,
  Mail,
  Megaphone,
  MessageSquare,
  Monitor,
  Paperclip,
  Pause,
  Play,
  RefreshCw,
  Search,
  Send,
  Server,
  Shield,
  Smartphone,
  Sparkles,
  StickyNote,
  Trash2,
  TrendingUp,
  Trophy,
  Unlock,
  User,
  Users,
  X,
  XCircle,
} from 'lucide-react';
import { apiFetch } from '../api';
import { useConfirm } from '../components/ConfirmDialog';
import { TicketThread, TicketThreadSubmitPayload } from '../components/tickets/TicketThread';
import { useToast } from '../components/Toast';
import {
  AdminActivityWindow,
  AdminTicketDetailResponse,
  AdminTicketReplyResponse,
  BotAdminContactResponse,
  BotAdminEntitlementUpdate,
  BotAdminErrorLog,
  BotAdminFeedsResponse,
  BotAdminOverview,
  BotAdminPortalUsage,
  BotAdminRecentBet,
  BotAdminRecentCardDraw,
  BotAdminServerRow,
  BotAdminServersResponse,
  BroadcastHistoryItem,
  BroadcastJobStatus,
  BroadcastTarget,
  BroadcastTargetsResponse,
  ContactMessageItem,
  ContactStatus,
  SportsBracketSpecDTO,
  SportsBracketTemplateDTO,
} from '../types';

interface Props {
  onBack: () => void;
  onUnreadCountChange?: (count: number) => void;
  initialSection?: string | null;
  initialTicketId?: number | null;
}

type AdminSection = 'feeds' | 'portal' | 'servers' | 'broadcast' | 'inbox' | 'brackets' | 'errors';

const VALID_ADMIN_SECTIONS: readonly AdminSection[] = [
  'feeds',
  'portal',
  'servers',
  'broadcast',
  'inbox',
  'brackets',
  'errors',
];

function isAdminSection(val?: string | null): val is AdminSection {
  return Boolean(val && (VALID_ADMIN_SECTIONS as readonly string[]).includes(val));
}
type ServerFilter = 'all' | 'mine' | 'active' | 'premium' | 'non-premium';
type InboxFilter = 'all' | 'unread' | 'open' | 'resolved';
type PortalChartMetric = 'activeUsers' | 'pageViews' | 'actions';

const FEED_POLL_SECONDS = 60;

const EMBED_COLOR_PRESETS = [
  { label: 'PerfectFall Orange', hex: '#ff7346' },
  { label: 'Crimson', hex: '#a31733' },
  { label: 'Gold', hex: '#ca8a04' },
  { label: 'Emerald', hex: '#15803d' },
  { label: 'Discord Blurple', hex: '#5865f2' },
  { label: 'Sky Blue', hex: '#0284c7' },
];

function formatRelativeTime(iso: string): string {
  const ts = new Date(iso).getTime();
  if (!Number.isFinite(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 10) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDay = Math.floor(diffHr / 24);
  return `${diffDay}d ago`;
}

function formatOdds(odds: number): string {
  return odds > 0 ? `+${odds}` : `${odds}`;
}

function rarityBadgeClass(rarity: string): string {
  switch (rarity.toLowerCase()) {
    case 'mythic':
      return 'bg-fuchsia-500/20 text-fuchsia-600 dark:text-fuchsia-300 border-fuchsia-500/30';
    case 'epic':
      return 'bg-purple-500/20 text-purple-600 dark:text-purple-300 border-purple-500/30';
    case 'rare':
      return 'bg-blue-500/20 text-blue-600 dark:text-blue-300 border-blue-500/30';
    case 'uncommon':
      return 'bg-emerald-500/20 text-emerald-700 dark:text-emerald-300 border-emerald-500/30';
    default:
      return 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]';
  }
}

function betTypeBadge(betType: BotAdminRecentBet['betType']): { label: string; cls: string } {
  switch (betType) {
    case 'cfb':
      return { label: 'CFB', cls: 'bg-primary-500/15 text-primary-600 dark:text-primary-400' };
    case 'cbb':
      return { label: 'CBB', cls: 'bg-amber-500/15 text-amber-700 dark:text-amber-300' };
    case 'nfl':
    case 'nba':
    case 'mlb':
    case 'nhl':
      return { label: betType.toUpperCase(), cls: 'bg-blue-500/15 text-blue-600 dark:text-blue-400' };
    case 'epl':
      return { label: 'EPL', cls: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400' };
    case 'mma':
      return { label: 'UFC', cls: 'bg-red-500/15 text-red-600 dark:text-red-400' };
    case 'rating-ou':
      return { label: 'Movie O/U', cls: 'bg-purple-500/15 text-purple-600 dark:text-purple-300' };
    default:
      return { label: 'Custom', cls: 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)]' };
  }
}

function channelSourceLabel(source: BroadcastTarget['channelSource']): { label: string; cls: string } {
  switch (source) {
    case 'bet':
      return { label: 'Bet Channel', cls: 'bg-primary-500/15 text-primary-600 dark:text-primary-400' };
    case 'watchlist':
      return { label: 'Watchlist', cls: 'bg-purple-500/15 text-purple-600 dark:text-purple-300' };
    case 'system':
      return { label: 'System', cls: 'bg-amber-500/15 text-amber-700 dark:text-amber-300' };
    default:
      return { label: 'None', cls: 'bg-red-500/15 text-red-500' };
  }
}

const ToggleSwitch: React.FC<{
  checked: boolean;
  disabled?: boolean;
  loading?: boolean;
  label: string;
  onChange: (next: boolean) => void;
}> = ({ checked, disabled, loading, label, onChange }) => (
  <button
    type="button"
    role="switch"
    aria-checked={checked}
    aria-label={label}
    disabled={disabled || loading}
    onClick={() => onChange(!checked)}
    className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed ${
      checked ? 'bg-primary-500' : 'bg-[var(--pf-divider)]'
    }`}
  >
    <span
      className={`inline-flex h-3.5 w-3.5 items-center justify-center rounded-full bg-white shadow transition-transform ${
        checked ? 'translate-x-4.5' : 'translate-x-0.5'
      }`}
    >
      {loading && <Loader2 className="w-2.5 h-2.5 animate-spin text-primary-500" />}
    </span>
  </button>
);

const DiscordMessagePreview: React.FC<{
  format: 'embed' | 'text';
  title: string;
  message: string;
  color: string;
  footer: string;
}> = ({ format, title, message, color, footer }) => {
  const safeColor = /^#[0-9a-fA-F]{6}$/.test(color.trim()) ? color.trim() : '#ff7346';
  return (
    <div className="rounded-lg bg-[#313338] text-[#dbdee1] p-4 border border-white/10 font-sans text-sm shadow-inner">
      <div className="flex items-start gap-3">
        <img
          src="/logo.jpg"
          alt="PerfectOddsBot"
          className="w-10 h-10 rounded-full object-cover shrink-0 mt-0.5"
        />
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex items-center gap-1.5 flex-wrap">
            <span className="font-semibold text-white text-sm">PerfectOddsBot</span>
            <span className="px-1.5 py-0.2 rounded bg-[#5865f2] text-white text-[10px] font-bold uppercase tracking-wide leading-4">
              APP
            </span>
            <span className="text-[11px] text-[#949ba4]">Today at {new Date().toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</span>
          </div>

          {format === 'text' ? (
            <div className="whitespace-pre-wrap break-words text-[13.5px] leading-relaxed text-[#dbdee1]">
              {message.trim() || <span className="italic text-[#949ba4]">Your plain text announcement will preview here...</span>}
            </div>
          ) : (
            <div
              className="rounded bg-[#2b2d31] border-l-4 p-3.5 max-w-lg space-y-1.5"
              style={{ borderLeftColor: safeColor }}
            >
              <div className="font-semibold text-white text-[15px] break-words">
                {title.trim() || <span className="italic text-[#949ba4]">Announcement Title</span>}
              </div>
              <div className="whitespace-pre-wrap break-words text-[13px] leading-relaxed text-[#dbdee1]">
                {message.trim() || <span className="italic text-[#949ba4]">Your embed message body will preview here...</span>}
              </div>
              {footer.trim() && (
                <div className="pt-1.5 text-[11px] text-[#949ba4] border-t border-white/5">
                  {footer.trim()}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};

export const BotAdminPage: React.FC<Props> = ({
  onBack,
  onUnreadCountChange,
  initialSection,
  initialTicketId,
}) => {
  const toast = useToast();
  const confirmDialog = useConfirm();
  const loadedSectionsRef = useRef<Set<string>>(new Set());
  const [windowRange, setWindowRange] = useState<AdminActivityWindow>('7d');
  const [section, setSection] = useState<AdminSection>(() =>
    isAdminSection(initialSection) ? initialSection : initialTicketId ? 'inbox' : 'feeds'
  );

  // Overview & live feeds
  const [overview, setOverview] = useState<BotAdminOverview | null>(null);
  const [recentBets, setRecentBets] = useState<BotAdminRecentBet[]>([]);
  const [recentCardDraws, setRecentCardDraws] = useState<BotAdminRecentCardDraw[]>([]);
  const [recentErrors, setRecentErrors] = useState<BotAdminErrorLog[]>([]);
  const [loadingOverview, setLoadingOverview] = useState(true);
  const [refreshingFeeds, setRefreshingFeeds] = useState(false);
  const [feedsUpdatedAt, setFeedsUpdatedAt] = useState<string | null>(null);

  // 15-second feed polling controls
  const [pollingPaused, setPollingPaused] = useState(false);
  const [secondsUntilPoll, setSecondsUntilPoll] = useState(FEED_POLL_SECONDS);
  const [tabHidden, setTabHidden] = useState(typeof document !== 'undefined' ? document.hidden : false);

  // Recent Errors / Sports Brackets
  const [sportsSpecs, setSportsSpecs] = useState<SportsBracketSpecDTO[]>([]);
  const [sportsTemplates, setSportsTemplates] = useState<SportsBracketTemplateDTO[]>([]);
  const [loadingSportsBrackets, setLoadingSportsBrackets] = useState(false);
  const [busyBracketAction, setBusyBracketAction] = useState<string | null>(null);
  const [expandedTemplateId, setExpandedTemplateId] = useState<number | null>(null);
  const [seriesDrafts, setSeriesDrafts] = useState<Record<string, { w1: string; w2: string }>>({});

  // Searchable servers directory
  const [serversData, setServersData] = useState<BotAdminServersResponse | null>(null);
  const [loadingServers, setLoadingServers] = useState(false);
  const [serverQuery, setServerQuery] = useState('');
  const [serverFilter, setServerFilter] = useState<ServerFilter>('all');
  const [showDisconnected, setShowDisconnected] = useState(false);
  const [savingKeys, setSavingKeys] = useState<Record<string, boolean>>({});

  // Broadcast composer, targets, test-send, confirmation & history
  const [bcFormat, setBcFormat] = useState<'embed' | 'text'>('embed');
  const [bcTitle, setBcTitle] = useState('');
  const [bcMessage, setBcMessage] = useState('');
  const [bcColor, setBcColor] = useState('#ff7346');
  const [bcFooter, setBcFooter] = useState('PerfectOddsBot Announcement • Server admins can opt out via /config → Settings');
  const [targetsResp, setTargetsResp] = useState<BroadcastTargetsResponse | null>(null);
  const [loadingTargets, setLoadingTargets] = useState(false);
  const [selectedGuildIds, setSelectedGuildIds] = useState<Set<string>>(new Set());
  const [targetSearch, setTargetSearch] = useState('');
  const [showSkippedTargets, setShowSkippedTargets] = useState(false);

  const [testGuildId, setTestGuildId] = useState('');
  const [sendingTest, setSendingTest] = useState(false);

  // Welcome message preview/test state
  const [welcomeGuildId, setWelcomeGuildId] = useState('');
  const [welcomeChannelId, setWelcomeChannelId] = useState('');
  const [welcomeChannels, setWelcomeChannels] = useState<Array<{ id: string; name: string; position: number; writable: boolean }>>([]);
  const [welcomeAutoChannelId, setWelcomeAutoChannelId] = useState('');
  const [loadingWelcomeChannels, setLoadingWelcomeChannels] = useState(false);
  const [sendingWelcomeTest, setSendingWelcomeTest] = useState(false);

  const [confirmModalOpen, setConfirmModalOpen] = useState(false);
  const [confirmInput, setConfirmInput] = useState('');
  const [sendingBroadcast, setSendingBroadcast] = useState(false);
  const [activeJob, setActiveJob] = useState<BroadcastJobStatus | null>(null);
  const [broadcastHistory, setBroadcastHistory] = useState<BroadcastHistoryItem[]>([]);
  const [loadingHistory, setLoadingHistory] = useState(false);

  // Contact Inbox state
  const [unreadContactCount, setUnreadContactCount] = useState(0);
  const [inboxData, setInboxData] = useState<BotAdminContactResponse | null>(null);

  const syncUnreadCount = useCallback(
    (count: number) => {
      setUnreadContactCount(count);
      onUnreadCountChange?.(count);
    },
    [onUnreadCountChange]
  );
  const [loadingInbox, setLoadingInbox] = useState(false);
  const [inboxFilter, setInboxFilter] = useState<InboxFilter>('all');
  const [inboxQuery, setInboxQuery] = useState('');
  const [inboxBusyId, setInboxBusyId] = useState<number | null>(null);
  const [selectedTicketId, setSelectedTicketId] = useState<number | null>(initialTicketId ?? null);
  const [selectedTicketDetail, setSelectedTicketDetail] = useState<AdminTicketDetailResponse | null>(null);
  const [loadingTicketDetail, setLoadingTicketDetail] = useState(false);
  const [sendingTicketReply, setSendingTicketReply] = useState(false);
  const [notesOpenId, setNotesOpenId] = useState<number | null>(null);
  const [notesDraft, setNotesDraft] = useState('');
  const ticketDetailReqRef = useRef(0);

  // Portal Usage analytics state
  const [portalOnlineNow, setPortalOnlineNow] = useState(0);
  const [portalUsage, setPortalUsage] = useState<BotAdminPortalUsage | null>(null);
  const [loadingPortalUsage, setLoadingPortalUsage] = useState(false);
  const [portalChartMetric, setPortalChartMetric] = useState<PortalChartMetric>('activeUsers');

  const overviewReqId = useRef(0);

  const loadOverview = useCallback(async (win: AdminActivityWindow, forceRefresh = false) => {
    const reqId = ++overviewReqId.current;
    setLoadingOverview(true);
    try {
      const qs = `window=${encodeURIComponent(win)}${forceRefresh ? '&refresh=1' : ''}`;
      const res = await apiFetch<BotAdminOverview>(`/api/bot-admin/overview?${qs}`);
      if (overviewReqId.current !== reqId) return;
      setOverview(res);
      setRecentBets(res.recentBets || []);
      setRecentCardDraws(res.recentCardDraws || []);
      setRecentErrors(res.recentErrors || []);
      if (typeof res.unreadContactCount === 'number') {
        syncUnreadCount(res.unreadContactCount);
      }
      if (typeof res.portalOnlineNow === 'number') {
        setPortalOnlineNow(res.portalOnlineNow);
      }
      setFeedsUpdatedAt(res.generatedAt);
      setSecondsUntilPoll(FEED_POLL_SECONDS);
    } catch (e) {
      if (overviewReqId.current !== reqId) return;
      toast.error(e instanceof Error ? e.message : 'Failed to load bot admin overview');
    } finally {
      if (overviewReqId.current === reqId) {
        setLoadingOverview(false);
      }
    }
  }, [syncUnreadCount, toast]);

  const loadFeeds = useCallback(async () => {
    setRefreshingFeeds(true);
    try {
      const res = await apiFetch<BotAdminFeedsResponse>('/api/bot-admin/feeds');
      setRecentBets(res.recentBets || []);
      setRecentCardDraws(res.recentCardDraws || []);
      setRecentErrors(res.recentErrors || []);
      if (typeof res.unreadContactCount === 'number') {
        syncUnreadCount(res.unreadContactCount);
      }
      if (typeof res.portalOnlineNow === 'number') {
        setPortalOnlineNow(res.portalOnlineNow);
      }
      setFeedsUpdatedAt(res.fetchedAt);
      setSecondsUntilPoll(FEED_POLL_SECONDS);
    } catch {
      // Keep previous feed items on transient poll error
    } finally {
      setRefreshingFeeds(false);
    }
  }, []);

  const loadPortalUsage = useCallback(async (win: AdminActivityWindow) => {
    setLoadingPortalUsage(true);
    try {
      const res = await apiFetch<BotAdminPortalUsage>(
        `/api/bot-admin/portal-usage?window=${encodeURIComponent(win)}`
      );
      setPortalUsage(res);
      setPortalOnlineNow(res.onlineNow.total);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed loading portal usage metrics');
    } finally {
      setLoadingPortalUsage(false);
    }
  }, [toast]);

  const loadInbox = useCallback(async (filter: InboxFilter = inboxFilter, silent = false) => {
    if (!silent) setLoadingInbox(true);
    try {
      const qs = filter === 'all' ? '' : `?status=${encodeURIComponent(filter)}`;
      const res = await apiFetch<BotAdminContactResponse>(`/api/bot-admin/contact${qs}`);
      setInboxData(res);
      syncUnreadCount(res.counts.unread);
    } catch (e) {
      if (!silent) {
        toast.error(e instanceof Error ? e.message : 'Failed loading contact inbox');
      }
    } finally {
      if (!silent) setLoadingInbox(false);
    }
  }, [inboxFilter, syncUnreadCount, toast]);

  const loadTicketDetail = useCallback(
    async (ticketId: number, silent = false) => {
      const reqId = ++ticketDetailReqRef.current;
      if (!silent) setLoadingTicketDetail(true);
      try {
        const res = await apiFetch<AdminTicketDetailResponse>(`/api/bot-admin/contact/${ticketId}`);
        if (ticketDetailReqRef.current !== reqId) return;
        setSelectedTicketDetail(res);
        syncUnreadCount(res.unreadContactCount);
        setInboxData((prev) => {
          if (!prev) return prev;
          return {
            ...prev,
            messages: prev.messages.map((m) => (m.id === res.ticket.id ? res.ticket : m)),
            counts: {
              ...prev.counts,
              unread: res.unreadContactCount,
            },
          };
        });
      } catch (e) {
        if (ticketDetailReqRef.current !== reqId || silent) return;
        toast.error(e instanceof Error ? e.message : 'Failed loading ticket thread');
      } finally {
        if (ticketDetailReqRef.current === reqId && !silent) setLoadingTicketDetail(false);
      }
    },
    [syncUnreadCount, toast]
  );

  useEffect(() => {
    if (isAdminSection(initialSection)) {
      setSection(initialSection);
    } else if (initialTicketId) {
      setSection('inbox');
    }
    if (initialTicketId) {
      setSelectedTicketId(initialTicketId);
    }
  }, [initialSection, initialTicketId]);

  useEffect(() => {
    if (section !== 'inbox' || !selectedTicketId) {
      if (!selectedTicketId) setSelectedTicketDetail(null);
      return;
    }
    void loadTicketDetail(selectedTicketId);
  }, [section, selectedTicketId, loadTicketDetail]);

  useEffect(() => {
    if (section !== 'inbox' || !selectedTicketId) return;
    const id = window.setInterval(() => {
      if (document.hidden) return;
      void loadTicketDetail(selectedTicketId, true);
      void loadInbox(inboxFilter, true);
    }, 15_000);
    return () => window.clearInterval(id);
  }, [section, selectedTicketId, inboxFilter, loadTicketDetail, loadInbox]);

  const loadServers = useCallback(async (win: AdminActivityWindow, forceRefresh = false) => {
    setLoadingServers(true);
    try {
      const qs = `window=${encodeURIComponent(win)}${forceRefresh ? '&refresh=1' : ''}`;
      const res = await apiFetch<BotAdminServersResponse>(`/api/bot-admin/servers?${qs}`);
      setServersData(res);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed loading server list');
    } finally {
      setLoadingServers(false);
    }
  }, [toast]);

  const loadBroadcastTargets = useCallback(async (forceRefresh = false) => {
    setLoadingTargets(true);
    try {
      const qs = forceRefresh ? '?refresh=1' : '';
      const res = await apiFetch<BroadcastTargetsResponse>(`/api/bot-admin/broadcast/targets${qs}`);
      setTargetsResp(res);
      const readyTargets = (res.targets || []).filter((t) => t.status === 'ready');
      setSelectedGuildIds(new Set(readyTargets.map((t) => t.guildId)));
      setTestGuildId((prev) => {
        if (prev && readyTargets.some((t) => t.guildId === prev)) return prev;
        const ownServer = readyTargets.find((t) => t.ownerInServer);
        return ownServer?.guildId || readyTargets[0]?.guildId || '';
      });
      const allTargets = res.targets || [];
      setWelcomeGuildId((prev) => {
        if (prev && allTargets.some((t) => t.guildId === prev)) return prev;
        const ownServer = allTargets.find((t) => t.ownerInServer);
        return ownServer?.guildId || allTargets[0]?.guildId || '';
      });
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed loading broadcast targets');
    } finally {
      setLoadingTargets(false);
    }
  }, [toast]);

  const loadBroadcastHistory = useCallback(async () => {
    setLoadingHistory(true);
    try {
      const res = await apiFetch<{ history: BroadcastHistoryItem[] }>('/api/bot-admin/broadcast/history');
      setBroadcastHistory(res.history || []);
    } catch {
      // Non-fatal
    } finally {
      setLoadingHistory(false);
    }
  }, []);

  // Load overview whenever window changes
  useEffect(() => {
    void loadOverview(windowRange);
    if (section === 'servers' || serversData !== null) {
      void loadServers(windowRange);
    }
    if (section === 'portal' || portalUsage !== null) {
      void loadPortalUsage(windowRange);
    }
  }, [windowRange, loadOverview]); // eslint-disable-line react-hooks/exhaustive-deps

  const loadSportsBrackets = useCallback(async () => {
    setLoadingSportsBrackets(true);
    try {
      const res = await apiFetch<{ specs: SportsBracketSpecDTO[]; templates: SportsBracketTemplateDTO[] }>(
        '/api/bot-admin/sports-brackets'
      );
      setSportsSpecs(res.specs || []);
      setSportsTemplates(res.templates || []);
      setSeriesDrafts({});
    } catch (err: any) {
      toast.error(err?.message || 'Failed to load sports brackets');
    } finally {
      setLoadingSportsBrackets(false);
    }
  }, [toast]);

  const handleSyncSportsBracket = async (sportKey: string, demo: boolean) => {
    setBusyBracketAction(`${demo ? 'demo' : 'sync'}-${sportKey}`);
    try {
      const url = demo ? '/api/bot-admin/sports-brackets/demo' : '/api/bot-admin/sports-brackets/sync';
      const tmpl = await apiFetch<SportsBracketTemplateDTO>(url, {
        method: 'POST',
        body: JSON.stringify({ sportKey }),
      });
      toast.success(
        `${demo ? 'Seeded demo' : 'Synced ESPN'} template: ${tmpl.title} (${tmpl.linkedGuildCount} linked servers updated)`
      );
      setExpandedTemplateId(tmpl.id);
      await loadSportsBrackets();
    } catch (err: any) {
      toast.error(err?.message || 'Sports bracket action failed');
    } finally {
      setBusyBracketAction(null);
    }
  };

  const handleOverrideTemplateMatch = async (
    templateId: number,
    round: number,
    matchNumber: number,
    winnerSide: number,
    seriesWins1 = 0,
    seriesWins2 = 0
  ) => {
    setBusyBracketAction(`match-${templateId}-${round}-${matchNumber}`);
    try {
      await apiFetch<SportsBracketTemplateDTO>(
        `/api/bot-admin/sports-brackets/${templateId}/match`,
        {
          method: 'POST',
          body: JSON.stringify({
            round,
            matchNumber,
            winnerSide,
            seriesWins1,
            seriesWins2,
          }),
        }
      );
      toast.success(`Updated R${round}M${matchNumber} and synced linked servers`);
      await loadSportsBrackets();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to update match');
    } finally {
      setBusyBracketAction(null);
    }
  };

  const handleDeleteSportsTemplate = async (templateId: number, title: string) => {
    const ok = await confirmDialog({
      eyebrow: 'Delete Sports Template',
      title: `Delete "${title}"?`,
      message: 'Removes this global official bracket template from Bot Admin.',
      confirmLabel: 'Delete Template',
      tone: 'danger',
    });
    if (!ok) return;
    setBusyBracketAction(`del-${templateId}`);
    try {
      await apiFetch(`/api/bot-admin/sports-brackets/${templateId}`, { method: 'DELETE' });
      toast.success(`Deleted template "${title}"`);
      await loadSportsBrackets();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to delete template');
    } finally {
      setBusyBracketAction(null);
    }
  };

  // Lazy-load section-specific data once per section/filter when switching tabs
  useEffect(() => {
    const loaded = loadedSectionsRef.current;
    if (section === 'servers') {
      const k = `servers:${windowRange}`;
      if (!loaded.has(k) && !serversData && !loadingServers) {
        loaded.add(k);
        void loadServers(windowRange);
      }
    } else if (section === 'portal') {
      const k = `portal:${windowRange}`;
      if (!loaded.has(k) && !portalUsage && !loadingPortalUsage) {
        loaded.add(k);
        void loadPortalUsage(windowRange);
      }
    } else if (section === 'broadcast') {
      if (!loaded.has('broadcast:targets') && !targetsResp && !loadingTargets) {
        loaded.add('broadcast:targets');
        void loadBroadcastTargets();
      }
      if (!loaded.has('broadcast:history') && broadcastHistory.length === 0 && !loadingHistory) {
        loaded.add('broadcast:history');
        void loadBroadcastHistory();
      }
    } else if (section === 'inbox') {
      const k = `inbox:${inboxFilter}`;
      if (!loaded.has(k) && !inboxData && !loadingInbox) {
        loaded.add(k);
        void loadInbox(inboxFilter);
      }
    } else if (section === 'brackets') {
      if (!loaded.has('brackets') && sportsSpecs.length === 0 && !loadingSportsBrackets) {
        loaded.add('brackets');
        void loadSportsBrackets();
      }
    }
  }, [section, windowRange, serversData, loadingServers, portalUsage, loadingPortalUsage, targetsResp, loadingTargets, broadcastHistory.length, loadingHistory, inboxData, loadingInbox, inboxFilter, sportsSpecs.length, loadingSportsBrackets, loadServers, loadPortalUsage, loadBroadcastTargets, loadBroadcastHistory, loadInbox, loadSportsBrackets]);

  useEffect(() => {
    if (section !== 'broadcast' || !welcomeGuildId) return;
    let cancelled = false;
    setLoadingWelcomeChannels(true);
    setWelcomeChannelId('');
    setWelcomeAutoChannelId('');
    setWelcomeChannels([]);
    apiFetch<{
      guildId: string;
      autoSelectedChannelId: string;
      channels: Array<{ id: string; name: string; position: number; writable: boolean }>;
    }>(`/api/bot-admin/servers/${encodeURIComponent(welcomeGuildId)}/channels`)
      .then((res) => {
        if (cancelled) return;
        setWelcomeChannels(res.channels || []);
        setWelcomeAutoChannelId(res.autoSelectedChannelId || '');
      })
      .catch(() => {
        if (cancelled) return;
        setWelcomeChannels([]);
        setWelcomeAutoChannelId('');
      })
      .finally(() => {
        if (!cancelled) setLoadingWelcomeChannels(false);
      });
    return () => {
      cancelled = true;
    };
  }, [section, welcomeGuildId]);

  // Track browser tab visibility so polling pauses automatically in background tabs
  useEffect(() => {
    const onVisChange = () => {
      const hidden = document.hidden;
      setTabHidden(hidden);
      if (!hidden && !pollingPaused) {
        void loadFeeds();
      }
    };
    document.addEventListener('visibilitychange', onVisChange);
    return () => document.removeEventListener('visibilitychange', onVisChange);
  }, [pollingPaused, loadFeeds]);

  // 1-second tick for 15-second auto-refresh countdown
  useEffect(() => {
    if (pollingPaused || tabHidden) return;
    const id = window.setInterval(() => {
      setSecondsUntilPoll((prev) => {
        if (prev <= 1) {
          void loadFeeds();
          return FEED_POLL_SECONDS;
        }
        return prev - 1;
      });
    }, 1000);
    return () => window.clearInterval(id);
  }, [pollingPaused, tabHidden, loadFeeds]);

  // Poll active broadcast job every 1 second until completed
  useEffect(() => {
    if (!activeJob || activeJob.status !== 'running') return;
    const id = window.setInterval(async () => {
      try {
        const next = await apiFetch<BroadcastJobStatus>(`/api/bot-admin/broadcast/jobs/${activeJob.jobId}`);
        setActiveJob(next);
        if (next.status === 'completed') {
          void loadBroadcastHistory();
        }
      } catch {
        // Keep polling on transient error
      }
    }, 1000);
    return () => window.clearInterval(id);
  }, [activeJob, loadBroadcastHistory]);

  const handleToggleEntitlement = async (
    guildId: string,
    patch: BotAdminEntitlementUpdate,
    keyTag: string
  ) => {
    if (!serversData) return;
    const prevServers = serversData.servers;
    const saveKey = `${guildId}:${keyTag}`;
    setSavingKeys((prev) => ({ ...prev, [saveKey]: true }));

    // Optimistic update
    setServersData((curr) => {
      if (!curr) return curr;
      return {
        ...curr,
        servers: curr.servers.map((s) => (s.guildId === guildId ? { ...s, ...patch } : s)),
      };
    });

    try {
      const updated = await apiFetch<{
        guildId: string;
        premiumEnabled: boolean;
        tarotExpansion: boolean;
        collegiateExpansion: boolean;
        syndicateExpansion: boolean;
        watchlistExpansion: boolean;
      }>(`/api/bot-admin/servers/${guildId}/entitlements`, {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      setServersData((curr) => {
        if (!curr) return curr;
        return {
          ...curr,
          servers: curr.servers.map((s) =>
            s.guildId === guildId
              ? {
                  ...s,
                  premiumEnabled: updated.premiumEnabled,
                  tarotExpansion: updated.tarotExpansion,
                  collegiateExpansion: updated.collegiateExpansion,
                  syndicateExpansion: updated.syndicateExpansion,
                  watchlistExpansion: updated.watchlistExpansion,
                }
              : s
          ),
        };
      });
    } catch (e) {
      // Rollback on failure
      setServersData((curr) => (curr ? { ...curr, servers: prevServers } : curr));
      toast.error(e instanceof Error ? e.message : 'Failed updating server entitlements');
    } finally {
      setSavingKeys((prev) => {
        const next = { ...prev };
        delete next[saveKey];
        return next;
      });
    }
  };

  const filteredServers = useMemo(() => {
    if (!serversData) return [];
    const q = serverQuery.trim().toLowerCase();
    return serversData.servers.filter((s) => {
      if (!showDisconnected && !s.isLive) return false;
      if (serverFilter === 'mine' && !s.ownerInServer) return false;
      if (serverFilter === 'active' && !s.isActive) return false;
      if (serverFilter === 'premium' && !s.premiumEnabled) return false;
      if (serverFilter === 'non-premium' && s.premiumEnabled) return false;
      if (!q) return true;
      return s.name.toLowerCase().includes(q) || s.guildId.toLowerCase().includes(q);
    });
  }, [serversData, serverQuery, serverFilter, showDisconnected]);

  const readyTargets = useMemo(
    () => (targetsResp?.targets || []).filter((t) => t.status === 'ready'),
    [targetsResp]
  );
  const skippedTargets = useMemo(
    () => (targetsResp?.targets || []).filter((t) => t.status === 'skipped'),
    [targetsResp]
  );

  const filteredReadyTargets = useMemo(() => {
    const q = targetSearch.trim().toLowerCase();
    if (!q) return readyTargets;
    return readyTargets.filter(
      (t) =>
        t.guildName.toLowerCase().includes(q) ||
        t.guildId.toLowerCase().includes(q) ||
        t.channelName.toLowerCase().includes(q)
    );
  }, [readyTargets, targetSearch]);

  const selectedTargets = useMemo(
    () => readyTargets.filter((t) => selectedGuildIds.has(t.guildId)),
    [readyTargets, selectedGuildIds]
  );

  const selectedSourceBreakdown = useMemo(() => {
    const counts = { bet: 0, watchlist: 0, system: 0 };
    for (const t of selectedTargets) {
      if (t.channelSource === 'bet') counts.bet++;
      else if (t.channelSource === 'watchlist') counts.watchlist++;
      else if (t.channelSource === 'system') counts.system++;
    }
    return counts;
  }, [selectedTargets]);

  const broadcastMessageValid = useMemo(() => {
    const msgLen = bcMessage.trim().length;
    if (bcFormat === 'text') {
      return msgLen > 0 && msgLen <= 2000;
    }
    const titleLen = bcTitle.trim().length;
    return titleLen > 0 && titleLen <= 256 && msgLen > 0 && msgLen <= 4000 && /^#[0-9a-fA-F]{6}$/.test(bcColor.trim());
  }, [bcFormat, bcTitle, bcMessage, bcColor]);

  const handleSendTest = async () => {
    if (!testGuildId || !broadcastMessageValid) return;
    setSendingTest(true);
    try {
      const res = await apiFetch<{
        ok: boolean;
        guildName: string;
        channelName: string;
        channelSource: BroadcastTarget['channelSource'];
      }>('/api/bot-admin/broadcast/test', {
        method: 'POST',
        body: JSON.stringify({
          guildId: testGuildId,
          format: bcFormat,
          title: bcTitle,
          message: bcMessage,
          color: bcColor,
          footer: bcFooter,
        }),
      });
      toast.success(
        `Test sent to ${res.guildName} in #${res.channelName} (${channelSourceLabel(res.channelSource).label}).`
      );
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed sending test message');
    } finally {
      setSendingTest(false);
    }
  };

  const handleSendWelcomeTest = async () => {
    if (!welcomeGuildId) return;
    setSendingWelcomeTest(true);
    try {
      const res = await apiFetch<{
        ok: boolean;
        guildName: string;
        channelName: string;
        mode: 'auto' | 'manual';
      }>('/api/bot-admin/welcome/test', {
        method: 'POST',
        body: JSON.stringify({
          guildId: welcomeGuildId,
          channelId: welcomeChannelId,
        }),
      });
      toast.success(
        `Welcome test sent to ${res.guildName} in #${res.channelName} (${res.mode}).`
      );
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed sending welcome test message');
    } finally {
      setSendingWelcomeTest(false);
    }
  };

  const handleConfirmBroadcast = async () => {
    if (confirmInput.trim() !== 'SEND' || selectedTargets.length === 0 || !broadcastMessageValid) return;
    setSendingBroadcast(true);
    try {
      const res = await apiFetch<{ jobId: string; total: number }>('/api/bot-admin/broadcast/send', {
        method: 'POST',
        body: JSON.stringify({
          format: bcFormat,
          title: bcTitle,
          message: bcMessage,
          color: bcColor,
          footer: bcFooter,
          guildIds: selectedTargets.map((t) => t.guildId),
          confirmText: confirmInput.trim(),
        }),
      });
      setActiveJob({
        jobId: res.jobId,
        status: 'running',
        format: bcFormat,
        title: bcTitle.trim(),
        total: res.total,
        sent: 0,
        failed: 0,
        skipped: 0,
        startedAt: new Date().toISOString(),
        results: [],
      });
      setConfirmModalOpen(false);
      setConfirmInput('');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed starting broadcast');
    } finally {
      setSendingBroadcast(false);
    }
  };

  const handleRefreshAll = () => {
    void loadOverview(windowRange, true);
    if (section === 'servers' || serversData) {
      void loadServers(windowRange, true);
    }
    if (section === 'broadcast' || targetsResp) {
      void loadBroadcastTargets(true);
      void loadBroadcastHistory();
    }
    if (section === 'inbox' || inboxData) {
      void loadInbox(inboxFilter);
      if (selectedTicketId) {
        void loadTicketDetail(selectedTicketId);
      }
    }
    if (section === 'portal' || portalUsage) {
      void loadPortalUsage(windowRange);
    }
  };

  const handleUpdateContact = async (
    id: number,
    patch: { status?: ContactStatus; adminNotes?: string; locked?: boolean }
  ) => {
    setInboxBusyId(id);
    try {
      const res = await apiFetch<{ message: ContactMessageItem }>(`/api/bot-admin/contact/${id}`, {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      await loadInbox(inboxFilter, true);
      if (selectedTicketDetail?.ticket.id === id) {
        setSelectedTicketDetail((prev) => (prev ? { ...prev, ticket: res.message } : prev));
      }
      if (patch.adminNotes !== undefined) {
        setNotesOpenId(null);
        toast.success('Admin notes saved');
      } else if (patch.locked !== undefined) {
        toast.success(patch.locked ? 'Ticket locked' : 'Ticket unlocked');
      }
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed updating ticket');
    } finally {
      setInboxBusyId(null);
    }
  };

  const handleReplyContactPortal = async (
    id: number,
    payload: TicketThreadSubmitPayload
  ): Promise<boolean> => {
    setSendingTicketReply(true);
    try {
      const formData = new FormData();
      formData.append('reply', payload.body);
      formData.append('markResolved', String(Boolean(payload.markResolved)));
      formData.append('sendDmNotification', String(payload.sendDmNotification ?? true));
      for (const file of payload.attachments) {
        formData.append('attachments', file);
      }

      const res = await apiFetch<AdminTicketReplyResponse>(`/api/bot-admin/contact/${id}/replies`, {
        method: 'POST',
        body: formData,
      });

      setSelectedTicketDetail((prev) =>
        prev && prev.ticket.id === id
          ? {
              ...prev,
              ticket: res.ticket,
              replies: [...prev.replies, res.reply],
            }
          : prev
      );
      void loadInbox(inboxFilter, true);

      if ((payload.sendDmNotification ?? true) && selectedTicketDetail?.ticket.discordUserId && !res.dmSent) {
        toast.info(
          res.dmWarning
            ? `Reply posted to portal, but Discord DM failed: ${res.dmWarning}`
            : 'Reply posted to portal (user has Discord DMs disabled).'
        );
      } else if (res.dmSent) {
        toast.success('Reply posted & Discord DM notification sent');
      } else {
        toast.success('Reply posted to portal');
      }
      return true;
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed posting reply');
      return false;
    } finally {
      setSendingTicketReply(false);
    }
  };

  const handleDeleteContact = async (id: number) => {
    const ok = await confirmDialog({
      eyebrow: 'Delete Support Ticket',
      title: `Delete ticket #${id}?`,
      message: 'This permanently deletes the ticket, replies, and any stored screenshot attachments from the admin inbox.',
      confirmLabel: 'Delete Ticket',
      tone: 'danger',
    });
    if (!ok) return;
    setInboxBusyId(id);
    try {
      await apiFetch(`/api/bot-admin/contact/${id}`, { method: 'DELETE' });
      if (selectedTicketId === id) {
        setSelectedTicketId(null);
        setSelectedTicketDetail(null);
      }
      await loadInbox(inboxFilter);
      toast.success(`Deleted ticket #${id}`);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed deleting message');
    } finally {
      setInboxBusyId(null);
    }
  };

  const filteredInboxMessages = useMemo(() => {
    const list = inboxData?.messages || [];
    const q = inboxQuery.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (m) =>
        m.subject.toLowerCase().includes(q) ||
        m.message.toLowerCase().includes(q) ||
        m.contactName.toLowerCase().includes(q) ||
        m.contactEmail.toLowerCase().includes(q) ||
        m.discordUsername.toLowerCase().includes(q) ||
        m.guildName.toLowerCase().includes(q) ||
        String(m.id).includes(q)
    );
  }, [inboxData, inboxQuery]);

  const completedCount = activeJob ? activeJob.sent + activeJob.failed + activeJob.skipped : 0;
  const jobProgressPct = activeJob && activeJob.total > 0 ? Math.min(100, Math.round((completedCount * 100) / activeJob.total)) : 0;

  return (
    <main className="flex-1 min-w-0 p-4 sm:p-6 space-y-5">
      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="space-y-1">
          <button
            type="button"
            onClick={onBack}
            className="text-xs text-[var(--pf-muted)] hover:text-primary-400 inline-flex items-center gap-1 cursor-pointer"
          >
            <ChevronLeft className="w-3.5 h-3.5" /> Back to Your Servers
          </button>
          <div className="flex items-center gap-2.5">
            <div className="w-9 h-9 rounded-lg bg-primary-500/15 border border-primary-500/40 text-primary-500 flex items-center justify-center shrink-0">
              <Shield className="w-5 h-5" />
            </div>
            <div>
              <div className="pf-micro text-primary-500 dark:text-primary-400">Owner Console</div>
              <h1 className="pf-display text-xl sm:text-2xl font-bold leading-tight">Bot Admin Dashboard</h1>
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-0.5 text-xs font-semibold">
            {(['24h', '7d', '30d'] as AdminActivityWindow[]).map((win) => (
              <button
                key={win}
                type="button"
                onClick={() => setWindowRange(win)}
                className={`px-2.5 py-1 rounded transition cursor-pointer ${
                  windowRange === win
                    ? 'bg-primary-500 text-white'
                    : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {win}
              </button>
            ))}
          </div>

          <button
            type="button"
            onClick={handleRefreshAll}
            disabled={loadingOverview}
            className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 px-3 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loadingOverview ? 'animate-spin' : ''}`} />
            Refresh
          </button>
        </div>
      </div>

      {/* Persistent KPI Summary Grid */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
        <div className="pf-card p-4 space-y-2.5">
          <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
            <span className="pf-micro">Active / Total Servers</span>
            <Server className="w-4 h-4 text-primary-500" />
          </div>
          {loadingOverview && !overview ? (
            <div className="h-8 flex items-center text-xs text-[var(--pf-muted)]">Loading...</div>
          ) : (
            <>
              <div className="flex items-baseline gap-1.5">
                <span className="text-2xl font-bold font-mono">{(overview?.servers.active ?? 0).toLocaleString()}</span>
                <span className="text-sm text-[var(--pf-muted)] font-mono">/ {(overview?.servers.total ?? 0).toLocaleString()}</span>
                <span className="ml-auto text-xs font-semibold text-primary-500">
                  {overview?.servers.activePercent ?? 0}%
                </span>
              </div>
              <div className="h-1.5 rounded-full bg-[var(--pf-card-alt)] overflow-hidden">
                <div
                  className="h-full bg-primary-500 rounded-full transition-all"
                  style={{ width: `${Math.min(100, overview?.servers.activePercent ?? 0)}%` }}
                />
              </div>
              <div className="text-[11px] text-[var(--pf-muted)]">
                Active in last {windowRange}
                {overview && overview.servers.dbTotal > overview.servers.total
                  ? ` • ${overview.servers.dbTotal.toLocaleString()} in DB`
                  : ''}
              </div>
            </>
          )}
        </div>

        <div className="pf-card p-4 space-y-2.5">
          <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
            <span className="pf-micro">Active / Total Users</span>
            <Users className="w-4 h-4 text-primary-500" />
          </div>
          {loadingOverview && !overview ? (
            <div className="h-8 flex items-center text-xs text-[var(--pf-muted)]">Loading...</div>
          ) : (
            <>
              <div className="flex items-baseline gap-1.5">
                <span className="text-2xl font-bold font-mono">{(overview?.users.active ?? 0).toLocaleString()}</span>
                <span className="text-sm text-[var(--pf-muted)] font-mono">/ {(overview?.users.total ?? 0).toLocaleString()}</span>
                <span className="ml-auto text-xs font-semibold text-primary-500">
                  {overview?.users.activePercent ?? 0}%
                </span>
              </div>
              <div className="h-1.5 rounded-full bg-[var(--pf-card-alt)] overflow-hidden">
                <div
                  className="h-full bg-primary-500 rounded-full transition-all"
                  style={{ width: `${Math.min(100, overview?.users.activePercent ?? 0)}%` }}
                />
              </div>
              <div className="text-[11px] text-[var(--pf-muted)]">
                Unique Discord users • {(overview?.users.totalMemberships ?? 0).toLocaleString()} in DB
              </div>
            </>
          )}
        </div>

        <div className="pf-card p-4 space-y-2">
          <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
            <span className="pf-micro">Bets Created ({windowRange})</span>
            <Coins className="w-4 h-4 text-primary-500" />
          </div>
          <div className="text-2xl font-bold font-mono">
            {loadingOverview && !overview ? '—' : (overview?.bets.createdInWindow ?? 0).toLocaleString()}
          </div>
          <div className="text-[11px] text-[var(--pf-muted)] flex items-center justify-between">
            <span>{(overview?.bets.openNow ?? 0).toLocaleString()} open now</span>
            <span>{(overview?.bets.totalAllTime ?? 0).toLocaleString()} all-time</span>
          </div>
        </div>

        <div className="pf-card p-4 space-y-2">
          <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
            <span className="pf-micro">Cards Drawn ({windowRange})</span>
            <Sparkles className="w-4 h-4 text-primary-500" />
          </div>
          <div className="text-2xl font-bold font-mono">
            {loadingOverview && !overview ? '—' : (overview?.cards.drawnInWindow ?? 0).toLocaleString()}
          </div>
          <div className="text-[11px] text-[var(--pf-muted)] flex items-center justify-between">
            <span>Across all servers</span>
            <span>{(overview?.cards.totalAllTime ?? 0).toLocaleString()} all-time</span>
          </div>
        </div>
      </div>

      {/* Section Switcher */}
      <div className="flex flex-wrap items-center gap-1.5 border-b border-[var(--pf-border)] pb-3">
        {(
          [
            { key: 'feeds', label: 'Live Feeds', icon: <Activity className="w-3.5 h-3.5" /> },
            {
              key: 'portal',
              label: 'Portal Usage',
              icon: <BarChart3 className="w-3.5 h-3.5" />,
              onlineBadge: portalOnlineNow,
            },
            {
              key: 'servers',
              label: `Servers${serversData ? ` (${serversData.liveCount})` : overview ? ` (${overview.servers.total})` : ''}`,
              icon: <Server className="w-3.5 h-3.5" />,
            },
            { key: 'broadcast', label: 'Broadcast', icon: <Megaphone className="w-3.5 h-3.5" /> },
            {
              key: 'inbox',
              label: 'Inbox',
              icon: <Mail className="w-3.5 h-3.5" />,
              badge: unreadContactCount,
            },
            {
              key: 'brackets',
              label: 'Sports Brackets',
              icon: <Trophy className="w-3.5 h-3.5" />,
            },
            {
              key: 'errors',
              label: 'Recent Errors',
              icon: <AlertTriangle className="w-3.5 h-3.5" />,
              badge: overview?.errors.inWindow ?? 0,
            },
          ] as Array<{ key: AdminSection; label: string; icon: React.ReactNode; badge?: number; onlineBadge?: number }>
        ).map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => setSection(item.key)}
            className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-md text-xs font-semibold transition cursor-pointer ${
              section === item.key
                ? 'bg-primary-500 text-white shadow-sm'
                : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)] hover:border-primary-500/60'
            }`}
          >
            {item.icon}
            {item.label}
            {typeof item.onlineBadge === 'number' && item.onlineBadge > 0 && (
              <span
                className={`ml-0.5 inline-flex items-center gap-1 px-1.5 py-0.2 rounded-full text-[10px] font-bold ${
                  section === item.key
                    ? 'bg-white/20 text-white'
                    : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                }`}
              >
                <span className="w-1.5 h-1.5 rounded-full bg-current" />
                {item.onlineBadge}
              </span>
            )}
            {typeof item.badge === 'number' && item.badge > 0 && (
              <span
                className={`ml-0.5 px-1.5 py-0.2 rounded-full text-[10px] font-bold ${
                  section === item.key
                    ? 'bg-white/20 text-white'
                    : 'bg-red-500/15 text-red-600 dark:text-red-400'
                }`}
              >
                {item.badge}
              </span>
            )}
          </button>
        ))}
      </div>

      {/* ==================== TAB 1: LIVE FEEDS ==================== */}
      {section === 'feeds' && (
        <div className="space-y-4">
          <div className="pf-card px-4 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
            <div className="flex items-center gap-2">
              <span
                className={`w-2 h-2 rounded-full ${
                  pollingPaused || tabHidden ? 'bg-amber-400' : 'bg-emerald-500 animate-pulse'
                }`}
              />
              <span className="font-medium">
                {pollingPaused
                  ? 'Auto-refresh paused'
                  : tabHidden
                  ? 'Paused while tab is hidden'
                  : `Live • refreshes in ${secondsUntilPoll}s`}
              </span>
              {feedsUpdatedAt && (
                <span className="text-[var(--pf-muted)] hidden sm:inline">
                  • Updated {formatRelativeTime(feedsUpdatedAt)}
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setPollingPaused((p) => !p)}
                className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 hover:border-primary-500 transition cursor-pointer"
              >
                {pollingPaused ? <Play className="w-3 h-3" /> : <Pause className="w-3 h-3" />}
                {pollingPaused ? 'Resume' : 'Pause'}
              </button>
              <button
                type="button"
                onClick={() => void loadFeeds()}
                disabled={refreshingFeeds}
                className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
              >
                <RefreshCw className={`w-3 h-3 ${refreshingFeeds ? 'animate-spin' : ''}`} />
                Refresh Now
              </button>
            </div>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* 10 Most Recent Bets Created */}
            <div className="pf-card p-4 space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Coins className="w-4 h-4 text-primary-500" />
                  <h2 className="pf-display text-sm font-bold">Recent Bets Created</h2>
                </div>
                <span className="text-[11px] text-[var(--pf-muted)]">Latest 10 • All Servers</span>
              </div>

              {recentBets.length === 0 ? (
                <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
                  No bets have been created yet.
                </div>
              ) : (
                <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden">
                  {recentBets.map((bet) => {
                    const typeInfo = betTypeBadge(bet.betType);
                    return (
                      <div key={bet.id} className="p-3 bg-[var(--pf-card-alt)]/40 hover:bg-[var(--pf-card-alt)] transition space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-[11px]">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] font-semibold truncate max-w-[170px]">
                              {bet.guildName}
                            </span>
                            <span className={`px-1.5 py-0.5 rounded font-bold uppercase text-[10px] ${typeInfo.cls}`}>
                              {typeInfo.label}
                            </span>
                            <span
                              className={`px-1.5 py-0.5 rounded text-[10px] font-semibold uppercase ${
                                bet.status === 'open'
                                  ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                                  : bet.status === 'resolved'
                                  ? 'bg-[var(--pf-card)] text-[var(--pf-muted)]'
                                  : 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                              }`}
                            >
                              {bet.status}
                            </span>
                          </div>
                          <span className="text-[var(--pf-muted)] shrink-0">{formatRelativeTime(bet.createdAt)}</span>
                        </div>
                        <div className="text-xs font-semibold leading-snug">{bet.description}</div>
                        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--pf-muted)]">
                          <div className="flex flex-wrap items-center gap-2 font-mono">
                            <span>
                              {bet.option1} ({formatOdds(bet.odds1)})
                            </span>
                            <span>vs</span>
                            <span>
                              {bet.option2} ({formatOdds(bet.odds2)})
                            </span>
                          </div>
                          <span className="shrink-0 font-medium">
                            {bet.totalWagers} {bet.totalWagers === 1 ? 'wager' : 'wagers'}
                          </span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {/* 10 Most Recent Cards Drawn */}
            <div className="pf-card p-4 space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Sparkles className="w-4 h-4 text-primary-500" />
                  <h2 className="pf-display text-sm font-bold">Recent Cards Drawn</h2>
                </div>
                <span className="text-[11px] text-[var(--pf-muted)]">Latest 10 • All Servers</span>
              </div>

              {recentCardDraws.length === 0 ? (
                <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
                  No card draws logged yet. New draws via <code>/draw-card</code> will appear here live.
                </div>
              ) : (
                <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden">
                  {recentCardDraws.map((draw) => (
                    <div key={draw.id} className="p-3 bg-[var(--pf-card-alt)]/40 hover:bg-[var(--pf-card-alt)] transition space-y-1.5">
                      <div className="flex items-center justify-between gap-2 text-[11px]">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] font-semibold truncate max-w-[170px]">
                            {draw.guildName}
                          </span>
                          <span className={`px-1.5 py-0.5 rounded border text-[10px] font-bold uppercase ${rarityBadgeClass(draw.rarity)}`}>
                            {draw.rarity || 'Card'}
                          </span>
                          {draw.expansion && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--pf-card)] text-[10px] text-[var(--pf-muted)]">
                              {draw.expansion}
                            </span>
                          )}
                        </div>
                        <span className="text-[var(--pf-muted)] shrink-0">{formatRelativeTime(draw.createdAt)}</span>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <div className="text-xs font-semibold truncate">{draw.cardName}</div>
                        <span className="text-[11px] font-mono text-[var(--pf-muted)] shrink-0">
                          {draw.cost > 0 ? `-${draw.cost.toLocaleString()} pts` : 'Free'}
                        </span>
                      </div>
                      <div className="text-[11px] text-[var(--pf-muted)]">
                        Drawn by <span className="font-medium text-[var(--pf-text)]">{draw.username}</span>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* ==================== TAB 1B: PORTAL USAGE ==================== */}
      {section === 'portal' && (
        <div className="space-y-4">
          {loadingPortalUsage && !portalUsage ? (
            <div className="pf-card py-12 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading portal usage metrics...
            </div>
          ) : portalUsage ? (
            <>
              {/* 5-Card Portal KPI Strip */}
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                <div className="pf-card p-4 space-y-1.5">
                  <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
                    <span className="pf-micro">Online Now</span>
                    <span className="w-2.5 h-2.5 rounded-full bg-emerald-500 animate-pulse" />
                  </div>
                  <div className="text-2xl font-bold font-mono">{portalUsage.onlineNow.total.toLocaleString()}</div>
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    {portalUsage.onlineNow.signedIn} signed-in • {portalUsage.onlineNow.publicVisitors} public ({portalUsage.onlineNow.windowMinutes}m)
                  </div>
                </div>

                <div className="pf-card p-4 space-y-1.5">
                  <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
                    <span className="pf-micro">DAU / WAU / MAU</span>
                    <TrendingUp className="w-4 h-4 text-primary-500" />
                  </div>
                  <div className="flex items-baseline gap-1.5 font-mono">
                    <span className="text-2xl font-bold">{portalUsage.summary.dau.toLocaleString()}</span>
                    <span className="text-xs text-[var(--pf-muted)]">
                      / {portalUsage.summary.wau.toLocaleString()} / {portalUsage.summary.mau.toLocaleString()}
                    </span>
                  </div>
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    Stickiness (DAU/MAU):{' '}
                    <strong className="text-[var(--pf-text)] font-mono">{portalUsage.summary.stickinessPercent}%</strong>
                  </div>
                </div>

                <div className="pf-card p-4 space-y-1.5">
                  <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
                    <span className="pf-micro">New vs Returning ({windowRange})</span>
                    <Users className="w-4 h-4 text-primary-500" />
                  </div>
                  <div className="flex items-baseline gap-2 font-mono">
                    <span className="text-2xl font-bold text-emerald-600 dark:text-emerald-400">
                      +{portalUsage.summary.newUsersInWindow.toLocaleString()}
                    </span>
                    <span className="text-sm text-[var(--pf-muted)]">
                      / {portalUsage.summary.returningUsersInWindow.toLocaleString()} ret
                    </span>
                  </div>
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    {portalUsage.summary.allTimeUsers.toLocaleString()} all-time portal users
                  </div>
                </div>

                <div className="pf-card p-4 space-y-1.5">
                  <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
                    <span className="pf-micro">Page Views ({windowRange})</span>
                    <Eye className="w-4 h-4 text-primary-500" />
                  </div>
                  <div className="text-2xl font-bold font-mono">
                    {portalUsage.summary.pageViewsInWindow.toLocaleString()}
                  </div>
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    {portalUsage.summary.actionsInWindow.toLocaleString()} interactive actions
                  </div>
                </div>

                <div className="pf-card p-4 space-y-1.5">
                  <div className="flex items-center justify-between text-xs text-[var(--pf-muted)]">
                    <span className="pf-micro">Logins &amp; Shares ({windowRange})</span>
                    <BarChart3 className="w-4 h-4 text-primary-500" />
                  </div>
                  <div className="text-2xl font-bold font-mono">
                    {portalUsage.summary.loginsInWindow.toLocaleString()}
                  </div>
                  <div className="text-[11px] text-[var(--pf-muted)]">
                    Discord logins • {portalUsage.summary.publicShareViewsInWindow.toLocaleString()} share views
                  </div>
                </div>
              </div>

              {/* Activity Over Time Chart */}
              {(() => {
                const points = portalUsage.series || [];
                const getVal = (p: (typeof points)[number]) =>
                  portalChartMetric === 'activeUsers'
                    ? p.activeUsers
                    : portalChartMetric === 'pageViews'
                    ? p.pageViews
                    : p.actions;
                const maxVal = Math.max(1, ...points.map(getVal));
                const peakVal = Math.max(0, ...points.map(getVal));
                const tickStep = points.length > 16 ? 4 : points.length > 10 ? 2 : 1;
                return (
                  <div className="pf-card p-4 sm:p-5 space-y-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div>
                        <h2 className="pf-display text-sm font-bold">
                          Portal Activity Over Time ({windowRange === '24h' ? 'Hourly • ET' : `${windowRange} Daily • ET`})
                        </h2>
                        <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                          Excludes bot admin traffic • Peak: <strong className="font-mono text-[var(--pf-text)]">{peakVal.toLocaleString()}</strong>
                        </p>
                      </div>

                      <div className="flex items-center gap-2">
                        <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs font-semibold">
                          {(
                            [
                              { key: 'activeUsers', label: 'Active Users' },
                              { key: 'pageViews', label: 'Page Views' },
                              { key: 'actions', label: 'Actions' },
                            ] as Array<{ key: PortalChartMetric; label: string }>
                          ).map((m) => (
                            <button
                              key={m.key}
                              type="button"
                              onClick={() => setPortalChartMetric(m.key)}
                              className={`px-2.5 py-1 rounded transition cursor-pointer ${
                                portalChartMetric === m.key
                                  ? 'bg-primary-500 text-white'
                                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                              }`}
                            >
                              {m.label}
                            </button>
                          ))}
                        </div>
                        <button
                          type="button"
                          onClick={() => void loadPortalUsage(windowRange)}
                          disabled={loadingPortalUsage}
                          className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
                        >
                          <RefreshCw className={`w-3 h-3 ${loadingPortalUsage ? 'animate-spin' : ''}`} />
                        </button>
                      </div>
                    </div>

                    {points.length === 0 ? (
                      <div className="h-44 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] flex items-center justify-center text-xs text-[var(--pf-muted)]">
                        No portal activity recorded yet.
                      </div>
                    ) : (
                      <div className="space-y-2">
                        <div className="h-44 flex items-end gap-1 sm:gap-1.5 pt-4 pb-1 px-2 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)]/50">
                          {points.map((pt) => {
                            const val = getVal(pt);
                            const pct = val === 0 ? 0 : Math.max(4, Math.round((val / maxVal) * 100));
                            return (
                              <div
                                key={pt.bucket}
                                className="group relative flex-1 h-full flex flex-col justify-end items-center min-w-0"
                              >
                                <div className="pointer-events-none opacity-0 group-hover:opacity-100 transition-opacity absolute -top-2 left-1/2 -translate-x-1/2 -translate-y-full z-20 whitespace-nowrap rounded-md bg-[#0b1224] text-white border border-white/15 px-2.5 py-1.5 text-[11px] shadow-lg">
                                  <div className="font-semibold">{pt.label}</div>
                                  <div className="font-mono text-primary-300">
                                    {pt.activeUsers} users • {pt.pageViews} views • {pt.actions} actions
                                  </div>
                                  {pt.logins > 0 && (
                                    <div className="font-mono text-white/75">{pt.logins} logins</div>
                                  )}
                                </div>
                                <div
                                  className={`w-full rounded-t transition-all ${
                                    val > 0
                                      ? 'bg-primary-500/85 group-hover:bg-primary-500'
                                      : 'bg-[var(--pf-divider)]/40 h-[2px]'
                                  }`}
                                  style={val > 0 ? { height: `${pct}%` } : undefined}
                                />
                              </div>
                            );
                          })}
                        </div>
                        <div className="flex items-center justify-between px-2 text-[10px] font-mono text-[var(--pf-muted)]">
                          {points.map((pt, idx) => (
                            <span
                              key={pt.bucket}
                              className={`flex-1 text-center truncate ${
                                idx % tickStep === 0 || idx === points.length - 1 ? 'opacity-100' : 'opacity-0'
                              }`}
                            >
                              {pt.label}
                            </span>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>
                );
              })()}

              {/* Breakdown Grid: Popular Tabs, Top Servers, Mobile vs Desktop */}
              <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
                {/* Popular Tabs */}
                <div className="pf-card p-4 space-y-3">
                  <div>
                    <h3 className="pf-display text-xs font-bold">Most Popular Tabs</h3>
                    <p className="text-[11px] text-[var(--pf-muted)]">Page views in last {windowRange}</p>
                  </div>
                  {portalUsage.topTabs.length === 0 ? (
                    <div className="text-xs text-[var(--pf-muted)] py-4 text-center">No tab views yet.</div>
                  ) : (
                    <div className="space-y-2.5">
                      {portalUsage.topTabs.slice(0, 8).map((t) => {
                        const maxViews = Math.max(1, portalUsage.topTabs[0]?.views || 1);
                        return (
                          <div key={t.key} className="space-y-1">
                            <div className="flex items-center justify-between text-xs gap-2">
                              <span className="font-medium truncate">{t.label}</span>
                              <span className="font-mono text-[11px] text-[var(--pf-muted)] shrink-0">
                                {t.views.toLocaleString()} ({t.percent}%)
                              </span>
                            </div>
                            <div className="h-1.5 rounded-full bg-[var(--pf-divider)] overflow-hidden">
                              <div
                                className="h-full rounded-full bg-primary-500"
                                style={{ width: `${Math.round((t.views / maxViews) * 100)}%` }}
                              />
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* Top Servers on Portal */}
                <div className="pf-card p-4 space-y-3">
                  <div>
                    <h3 className="pf-display text-xs font-bold">Top Servers on Portal</h3>
                    <p className="text-[11px] text-[var(--pf-muted)]">By portal views in last {windowRange}</p>
                  </div>
                  {portalUsage.topServers.length === 0 ? (
                    <div className="text-xs text-[var(--pf-muted)] py-4 text-center">No server views yet.</div>
                  ) : (
                    <div className="space-y-2.5">
                      {portalUsage.topServers.slice(0, 8).map((s) => {
                        const maxViews = Math.max(1, portalUsage.topServers[0]?.views || 1);
                        return (
                          <div key={s.guildId} className="space-y-1">
                            <div className="flex items-center justify-between text-xs gap-2">
                              <span className="font-medium truncate">{s.guildName}</span>
                              <span className="font-mono text-[11px] text-[var(--pf-muted)] shrink-0">
                                {s.views.toLocaleString()}
                              </span>
                            </div>
                            <div className="h-1.5 rounded-full bg-[var(--pf-divider)] overflow-hidden">
                              <div
                                className="h-full rounded-full bg-secondary-500"
                                style={{ width: `${Math.round((s.views / maxViews) * 100)}%` }}
                              />
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* Mobile vs Desktop Split */}
                <div className="pf-card p-4 space-y-4">
                  <div>
                    <h3 className="pf-display text-xs font-bold">Mobile vs Desktop</h3>
                    <p className="text-[11px] text-[var(--pf-muted)]">Device split in last {windowRange}</p>
                  </div>

                  {portalUsage.devices.mobile + portalUsage.devices.desktop === 0 ? (
                    <div className="text-xs text-[var(--pf-muted)] py-4 text-center">No device views yet.</div>
                  ) : (
                    <div className="space-y-4">
                      <div className="h-3 rounded-full bg-[var(--pf-divider)] overflow-hidden flex">
                        <div
                          className="h-full bg-primary-500 transition-all"
                          style={{ width: `${portalUsage.devices.mobilePercent}%` }}
                          title={`Mobile: ${portalUsage.devices.mobilePercent}%`}
                        />
                        <div
                          className="h-full bg-tertiary-500 transition-all"
                          style={{ width: `${portalUsage.devices.desktopPercent}%` }}
                          title={`Desktop: ${portalUsage.devices.desktopPercent}%`}
                        />
                      </div>

                      <div className="grid grid-cols-2 gap-2.5">
                        <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-1">
                          <div className="flex items-center gap-1.5 text-xs text-[var(--pf-muted)]">
                            <Smartphone className="w-3.5 h-3.5 text-primary-500" />
                            <span>Mobile</span>
                          </div>
                          <div className="text-lg font-bold font-mono">{portalUsage.devices.mobilePercent}%</div>
                          <div className="text-[11px] font-mono text-[var(--pf-muted)]">
                            {portalUsage.devices.mobile.toLocaleString()} views
                          </div>
                        </div>

                        <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-1">
                          <div className="flex items-center gap-1.5 text-xs text-[var(--pf-muted)]">
                            <Monitor className="w-3.5 h-3.5 text-tertiary-400" />
                            <span>Desktop</span>
                          </div>
                          <div className="text-lg font-bold font-mono">{portalUsage.devices.desktopPercent}%</div>
                          <div className="text-[11px] font-mono text-[var(--pf-muted)]">
                            {portalUsage.devices.desktop.toLocaleString()} views
                          </div>
                        </div>
                      </div>
                    </div>
                  )}
                </div>
              </div>

              {/* Recently Active Portal Users */}
              <div className="pf-card p-4 space-y-3">
                <div className="flex items-center justify-between">
                  <div>
                    <h3 className="pf-display text-xs font-bold">Recently Active Portal Users</h3>
                    <p className="text-[11px] text-[var(--pf-muted)]">Latest 10 signed-in non-admin users</p>
                  </div>
                </div>
                {portalUsage.recentPortalUsers.length === 0 ? (
                  <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-5 text-center text-xs text-[var(--pf-muted)]">
                    No signed-in user sessions recorded yet.
                  </div>
                ) : (
                  <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden text-xs">
                    {portalUsage.recentPortalUsers.map((u) => (
                      <div
                        key={u.userDiscordId}
                        className="px-3 py-2.5 bg-[var(--pf-card-alt)]/40 flex flex-wrap items-center justify-between gap-2"
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-2 h-2 rounded-full shrink-0 ${
                              u.isOnline ? 'bg-emerald-500 animate-pulse' : 'bg-[var(--pf-divider)]'
                            }`}
                            title={u.isOnline ? 'Online now' : 'Offline'}
                          />
                          <span className="font-semibold truncate">{u.username}</span>
                          {u.lastGuildName && (
                            <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-[11px] text-[var(--pf-muted)] truncate max-w-[180px]">
                              {u.lastGuildName}
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-3 text-[11px] font-mono text-[var(--pf-muted)] shrink-0">
                          <span>
                            {u.pageViewsToday} views • {u.actionsToday} actions today
                          </span>
                          <span>{formatRelativeTime(u.lastSeenAt)}</span>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          ) : null}
        </div>
      )}

      {/* ==================== TAB 2: SEARCHABLE SERVER DIRECTORY ==================== */}
      {section === 'servers' && (
        <div className="pf-card p-4 sm:p-5 space-y-4">
          <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
            <div>
              <h2 className="pf-display text-sm font-bold">All Servers &amp; Entitlements</h2>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <div className="relative w-full sm:w-64">
                <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  value={serverQuery}
                  onChange={(e) => setServerQuery(e.target.value)}
                  placeholder="Search server name or ID..."
                  className="pf-input w-full pl-8 pr-3 py-1.5 text-xs"
                />
              </div>
              <button
                type="button"
                onClick={() => void loadServers(windowRange, true)}
                disabled={loadingServers}
                className="inline-flex items-center gap-1 rounded-md border border-[var(--pf-border)] px-2.5 py-1.5 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${loadingServers ? 'animate-spin' : ''}`} />
                Sync
              </button>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  { key: 'all', label: 'All' },
                  { key: 'mine', label: 'My Servers' },
                  { key: 'active', label: `Active (${windowRange})` },
                  { key: 'premium', label: 'Premium' },
                  { key: 'non-premium', label: 'Non-Premium' },
                ] as Array<{ key: ServerFilter; label: string }>
              ).map((f) => (
                <button
                  key={f.key}
                  type="button"
                  onClick={() => setServerFilter(f.key)}
                  className={`px-2.5 py-1 rounded-md text-xs font-semibold transition cursor-pointer ${
                    serverFilter === f.key
                      ? 'bg-primary-500 text-white'
                      : 'border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  {f.label}
                </button>
              ))}
            </div>

            <div className="flex items-center gap-3 text-xs">
              {serversData && serversData.disconnectedCount > 0 && (
                <label className="inline-flex items-center gap-2 cursor-pointer text-[var(--pf-muted)]">
                  <input
                    type="checkbox"
                    checked={showDisconnected}
                    onChange={(e) => setShowDisconnected(e.target.checked)}
                    className="rounded border-[var(--pf-border)] accent-primary-500"
                  />
                  <span>Show disconnected ({serversData.disconnectedCount})</span>
                </label>
              )}
              <span className="text-[var(--pf-muted)] font-mono">
                {filteredServers.length} shown
              </span>
            </div>
          </div>

          {loadingServers && !serversData ? (
            <div className="py-10 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading servers...
            </div>
          ) : filteredServers.length === 0 ? (
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-8 text-center text-xs text-[var(--pf-muted)]">
              No servers match your current search and filter.
            </div>
          ) : (
            <>
              {/* Desktop Table */}
              <div className="hidden xl:block overflow-x-auto rounded-lg border border-[var(--pf-border)]">
                <table className="w-full text-left border-collapse text-xs">
                  <thead>
                    <tr className="bg-[var(--pf-card-alt)] border-b border-[var(--pf-border)] text-[var(--pf-muted)]">
                      <th className="py-2.5 px-3 font-semibold">Server</th>
                      <th className="py-2.5 px-2.5 font-semibold text-right">Stats</th>
                      <th className="py-2.5 px-2 font-semibold text-center">Premium</th>
                      <th className="py-2.5 px-2 font-semibold text-center">Tarot</th>
                      <th className="py-2.5 px-2 font-semibold text-center">Collegiate</th>
                      <th className="py-2.5 px-2 font-semibold text-center">Syndicate</th>
                      <th className="py-2.5 px-2 font-semibold text-center">Clubs</th>
                      <th className="py-2.5 px-3 font-semibold text-right">Quick Action</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--pf-border)]">
                    {filteredServers.map((s) => {
                      const allEnabled =
                        s.premiumEnabled &&
                        s.tarotExpansion &&
                        s.collegiateExpansion &&
                        s.syndicateExpansion &&
                        s.watchlistExpansion;
                      const bulkBusy = Boolean(savingKeys[`${s.guildId}:all`]);
                      return (
                        <tr key={s.guildId} className="hover:bg-[var(--pf-card-alt)]/50 transition">
                          <td className="py-2.5 px-3">
                            <div className="flex items-center gap-2.5 min-w-0">
                              {s.iconUrl ? (
                                <img src={s.iconUrl} alt={s.name} className="w-8 h-8 rounded-md object-cover shrink-0" />
                              ) : (
                                <div className="w-8 h-8 rounded-md bg-tertiary-700 text-white text-[10px] font-bold flex items-center justify-center shrink-0">
                                  {s.name.slice(0, 2).toUpperCase()}
                                </div>
                              )}
                              <div className="min-w-0">
                                <div className="flex items-center gap-1.5">
                                  <span className="font-semibold truncate max-w-[220px]">{s.name}</span>
                                  {s.ownerInServer && (
                                    <span
                                      title="You are in this server"
                                      className="inline-flex items-center justify-center w-5 h-5 rounded-full bg-primary-500/15 text-primary-500 shrink-0"
                                    >
                                      <User className="w-3 h-3" />
                                    </span>
                                  )}
                                  {!s.isLive && (
                                    <span className="px-1.5 py-0.2 rounded bg-red-500/15 text-red-500 text-[10px] font-bold uppercase">
                                      Disconnected
                                    </span>
                                  )}
                                  {!s.broadcastAnnouncementsEnabled && (
                                    <span
                                      title="Server opted out of announcement broadcasts"
                                      className="px-1.5 py-0.2 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)] text-[10px] font-semibold uppercase"
                                    >
                                      No Broadcasts
                                    </span>
                                  )}
                                  {s.isActive && s.isLive && (
                                    <span className="w-2 h-2 rounded-full bg-emerald-500 shrink-0" title={`Active in last ${windowRange}`} />
                                  )}
                                </div>
                                <div className="text-[10px] font-mono text-[var(--pf-muted)]">{s.guildId}</div>
                              </div>
                            </div>
                          </td>
                          <td className="py-2.5 px-2.5 text-right font-mono text-[11px] text-[var(--pf-muted)] whitespace-nowrap">
                            <div>{s.userCount} users</div>
                            <div>{s.totalBets} bets • {s.totalCardDraws} draws</div>
                          </td>
                          <td className="py-2.5 px-2 text-center">
                            <ToggleSwitch
                              checked={s.premiumEnabled}
                              loading={Boolean(savingKeys[`${s.guildId}:premium`])}
                              label={`Toggle Premium Sports for ${s.name}`}
                              onChange={(v) => void handleToggleEntitlement(s.guildId, { premiumEnabled: v }, 'premium')}
                            />
                          </td>
                          <td className="py-2.5 px-2 text-center">
                            <ToggleSwitch
                              checked={s.tarotExpansion}
                              loading={Boolean(savingKeys[`${s.guildId}:tarot`])}
                              label={`Toggle Tarot for ${s.name}`}
                              onChange={(v) => void handleToggleEntitlement(s.guildId, { tarotExpansion: v }, 'tarot')}
                            />
                          </td>
                          <td className="py-2.5 px-2 text-center">
                            <ToggleSwitch
                              checked={s.collegiateExpansion}
                              loading={Boolean(savingKeys[`${s.guildId}:collegiate`])}
                              label={`Toggle Collegiate for ${s.name}`}
                              onChange={(v) => void handleToggleEntitlement(s.guildId, { collegiateExpansion: v }, 'collegiate')}
                            />
                          </td>
                          <td className="py-2.5 px-2 text-center">
                            <ToggleSwitch
                              checked={s.syndicateExpansion}
                              loading={Boolean(savingKeys[`${s.guildId}:syndicate`])}
                              label={`Toggle Syndicate for ${s.name}`}
                              onChange={(v) => void handleToggleEntitlement(s.guildId, { syndicateExpansion: v }, 'syndicate')}
                            />
                          </td>
                          <td className="py-2.5 px-2 text-center">
                            <ToggleSwitch
                              checked={s.watchlistExpansion}
                              loading={Boolean(savingKeys[`${s.guildId}:watchlist`])}
                              label={`Toggle Clubs for ${s.name}`}
                              onChange={(v) => void handleToggleEntitlement(s.guildId, { watchlistExpansion: v }, 'watchlist')}
                            />
                          </td>
                          <td className="py-2.5 px-3 text-right">
                            <button
                              type="button"
                              disabled={allEnabled || bulkBusy}
                              onClick={() =>
                                void handleToggleEntitlement(
                                  s.guildId,
                                  {
                                    premiumEnabled: true,
                                    tarotExpansion: true,
                                    collegiateExpansion: true,
                                    syndicateExpansion: true,
                                    watchlistExpansion: true,
                                  },
                                  'all'
                                )
                              }
                              className={`inline-flex items-center gap-1 rounded px-2.5 py-1 text-[11px] font-semibold transition ${
                                allEnabled
                                  ? 'border border-[var(--pf-border)] text-[var(--pf-muted)] opacity-60 cursor-default'
                                  : 'bg-primary-500/15 hover:bg-primary-500 text-primary-600 dark:text-primary-400 hover:text-white cursor-pointer'
                              }`}
                            >
                              {bulkBusy ? (
                                <Loader2 className="w-3 h-3 animate-spin" />
                              ) : allEnabled ? (
                                <Check className="w-3 h-3" />
                              ) : (
                                <Crown className="w-3 h-3" />
                              )}
                              {allEnabled ? 'All On' : 'Enable All Premium'}
                            </button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>

              {/* Mobile / Tablet Stacked Cards */}
              <div className="xl:hidden space-y-3">
                {filteredServers.map((s) => {
                  const allEnabled =
                    s.premiumEnabled &&
                    s.tarotExpansion &&
                    s.collegiateExpansion &&
                    s.syndicateExpansion &&
                    s.watchlistExpansion;
                  const bulkBusy = Boolean(savingKeys[`${s.guildId}:all`]);
                  return (
                    <div key={s.guildId} className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)]/50 p-3.5 space-y-3">
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex items-center gap-2.5 min-w-0">
                          {s.iconUrl ? (
                            <img src={s.iconUrl} alt={s.name} className="w-9 h-9 rounded-md object-cover shrink-0" />
                          ) : (
                            <div className="w-9 h-9 rounded-md bg-tertiary-700 text-white text-xs font-bold flex items-center justify-center shrink-0">
                              {s.name.slice(0, 2).toUpperCase()}
                            </div>
                          )}
                          <div className="min-w-0">
                            <div className="flex items-center gap-1.5 flex-wrap">
                              <span className="font-semibold text-sm truncate">{s.name}</span>
                              {s.ownerInServer && (
                                <span
                                  title="You are in this server"
                                  className="inline-flex items-center justify-center w-5 h-5 rounded-full bg-primary-500/15 text-primary-500 shrink-0"
                                >
                                  <User className="w-3 h-3" />
                                </span>
                              )}
                              {!s.isLive && (
                                <span className="px-1.5 py-0.2 rounded bg-red-500/15 text-red-500 text-[10px] font-bold uppercase">
                                  Disconnected
                                </span>
                              )}
                            </div>
                            <div className="text-[11px] font-mono text-[var(--pf-muted)]">
                              {s.guildId} • {s.userCount} users • {s.totalBets} bets • {s.totalCardDraws} draws
                            </div>
                          </div>
                        </div>

                        <button
                          type="button"
                          disabled={allEnabled || bulkBusy}
                          onClick={() =>
                            void handleToggleEntitlement(
                              s.guildId,
                              {
                                premiumEnabled: true,
                                tarotExpansion: true,
                                collegiateExpansion: true,
                                syndicateExpansion: true,
                                watchlistExpansion: true,
                              },
                              'all'
                            )
                          }
                          className={`shrink-0 inline-flex items-center gap-1 rounded px-2.5 py-1 text-[11px] font-semibold transition ${
                            allEnabled
                              ? 'border border-[var(--pf-border)] text-[var(--pf-muted)] opacity-60 cursor-default'
                              : 'bg-primary-500/15 hover:bg-primary-500 text-primary-600 dark:text-primary-400 hover:text-white cursor-pointer'
                          }`}
                        >
                          {bulkBusy ? <Loader2 className="w-3 h-3 animate-spin" /> : <Crown className="w-3 h-3" />}
                          {allEnabled ? 'All On' : 'Enable All'}
                        </button>
                      </div>

                      <div className="grid grid-cols-2 sm:grid-cols-5 gap-2 pt-2 border-t border-[var(--pf-border)] text-xs">
                        {(
                          [
                            { label: 'Premium', key: 'premium', field: 'premiumEnabled', val: s.premiumEnabled },
                            { label: 'Tarot', key: 'tarot', field: 'tarotExpansion', val: s.tarotExpansion },
                            { label: 'Collegiate', key: 'collegiate', field: 'collegiateExpansion', val: s.collegiateExpansion },
                            { label: 'Syndicate', key: 'syndicate', field: 'syndicateExpansion', val: s.syndicateExpansion },
                            { label: 'Clubs', key: 'watchlist', field: 'watchlistExpansion', val: s.watchlistExpansion },
                          ] as const
                        ).map((item) => (
                          <div
                            key={item.key}
                            className="flex items-center justify-between gap-2 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] px-2.5 py-1.5"
                          >
                            <span className="text-[11px] font-medium truncate">{item.label}</span>
                            <ToggleSwitch
                              checked={item.val}
                              loading={Boolean(savingKeys[`${s.guildId}:${item.key}`])}
                              label={`Toggle ${item.label} for ${s.name}`}
                              onChange={(v) =>
                                void handleToggleEntitlement(s.guildId, { [item.field]: v }, item.key)
                              }
                            />
                          </div>
                        ))}
                      </div>
                    </div>
                  );
                })}
              </div>
            </>
          )}
        </div>
      )}

      {/* ==================== TAB 3: BROADCAST COMPOSER ==================== */}
      {section === 'broadcast' && (
        <div className="space-y-5">
          {/* Active Broadcast Progress Banner */}
          {activeJob && (
            <div className="pf-card p-4 sm:p-5 space-y-3 border-primary-500/50">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  {activeJob.status === 'running' ? (
                    <Loader2 className="w-4 h-4 animate-spin text-primary-500" />
                  ) : (
                    <CheckCircle2 className="w-4 h-4 text-emerald-500" />
                  )}
                  <h3 className="pf-display text-sm font-bold">
                    {activeJob.status === 'running'
                      ? `Sending Broadcast (${completedCount} / ${activeJob.total})...`
                      : `Broadcast Complete (${activeJob.sent} Sent, ${activeJob.failed} Failed, ${activeJob.skipped} Skipped)`}
                  </h3>
                </div>
                {activeJob.status === 'completed' && (
                  <button
                    type="button"
                    onClick={() => setActiveJob(null)}
                    className="text-xs text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer"
                  >
                    Dismiss
                  </button>
                )}
              </div>

              <div className="h-2 rounded-full bg-[var(--pf-card-alt)] overflow-hidden">
                <div
                  className="h-full bg-primary-500 rounded-full transition-all"
                  style={{ width: `${jobProgressPct}%` }}
                />
              </div>

              {activeJob.results.length > 0 && (
                <div className="max-h-52 overflow-y-auto divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] text-xs">
                  {activeJob.results.map((r) => (
                    <div key={`${r.guildId}-${r.channelId}`} className="px-3 py-2 flex items-center justify-between gap-2 bg-[var(--pf-card-alt)]/40">
                      <div className="min-w-0 flex items-center gap-2">
                        {r.status === 'sent' ? (
                          <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                        ) : (
                          <XCircle className="w-3.5 h-3.5 text-red-500 shrink-0" />
                        )}
                        <span className="font-semibold truncate">{r.guildName}</span>
                        {r.channelName && (
                          <span className="text-[var(--pf-muted)] font-mono text-[11px]">#{r.channelName}</span>
                        )}
                      </div>
                      <div className="shrink-0 text-[11px]">
                        {r.status === 'sent' ? (
                          <span className="text-emerald-600 dark:text-emerald-400 font-semibold">Delivered</span>
                        ) : (
                          <span className="text-red-500 truncate max-w-[260px] inline-block align-bottom" title={r.error}>
                            {r.error || r.status}
                          </span>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
            {/* Composer + Live Preview */}
            <div className="lg:col-span-7 min-w-0 pf-card p-4 sm:p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h2 className="pf-display text-sm font-bold">Compose Broadcast</h2>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Preview your message, test it in one server, and confirm before pushing to all servers.
                  </p>
                </div>

                <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs font-semibold">
                  <button
                    type="button"
                    onClick={() => setBcFormat('embed')}
                    className={`px-3 py-1 rounded transition cursor-pointer ${
                      bcFormat === 'embed' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                    }`}
                  >
                    Discord Embed
                  </button>
                  <button
                    type="button"
                    onClick={() => setBcFormat('text')}
                    className={`px-3 py-1 rounded transition cursor-pointer ${
                      bcFormat === 'text' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                    }`}
                  >
                    Plain Text
                  </button>
                </div>
              </div>

              {bcFormat === 'embed' && (
                <div className="space-y-3">
                  <div>
                    <div className="flex items-center justify-between text-xs mb-1">
                      <label className="font-semibold">Embed Title</label>
                      <span className="text-[11px] font-mono text-[var(--pf-muted)]">{bcTitle.length} / 256</span>
                    </div>
                    <input
                      type="text"
                      maxLength={256}
                      value={bcTitle}
                      onChange={(e) => setBcTitle(e.target.value)}
                      placeholder="e.g. PerfectOddsBot Update — New Cards & Web Console!"
                      className="pf-input w-full px-3 py-2 text-xs"
                    />
                  </div>
                </div>
              )}

              <div>
                <div className="flex items-center justify-between text-xs mb-1">
                  <label className="font-semibold">Message Body</label>
                  <span className="text-[11px] font-mono text-[var(--pf-muted)]">
                    {bcMessage.length} / {bcFormat === 'text' ? 2000 : 4000}
                  </span>
                </div>
                <textarea
                  rows={5}
                  maxLength={bcFormat === 'text' ? 2000 : 4000}
                  value={bcMessage}
                  onChange={(e) => setBcMessage(e.target.value)}
                  placeholder="Write your announcement here (Discord markdown like **bold** and bullet points works)..."
                  className="pf-input w-full px-3 py-2 text-xs leading-relaxed resize-y"
                />
              </div>

              {bcFormat === 'embed' && (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs font-semibold mb-1.5">Accent Color</label>
                    <div className="flex items-center gap-1.5 flex-wrap">
                      {EMBED_COLOR_PRESETS.map((p) => (
                        <button
                          key={p.hex}
                          type="button"
                          title={p.label}
                          onClick={() => setBcColor(p.hex)}
                          className={`w-6 h-6 rounded-full border-2 transition cursor-pointer ${
                            bcColor.toLowerCase() === p.hex.toLowerCase()
                              ? 'border-[var(--pf-text)] scale-110'
                              : 'border-transparent'
                          }`}
                          style={{ backgroundColor: p.hex }}
                        />
                      ))}
                      <input
                        type="text"
                        value={bcColor}
                        onChange={(e) => setBcColor(e.target.value)}
                        maxLength={7}
                        className="pf-input w-24 px-2 py-1 text-xs font-mono ml-1"
                        placeholder="#ff7346"
                      />
                    </div>
                  </div>

                  <div>
                    <label className="block text-xs font-semibold mb-1.5">Footer (Optional)</label>
                    <input
                      type="text"
                      maxLength={256}
                      value={bcFooter}
                      onChange={(e) => setBcFooter(e.target.value)}
                      placeholder="PerfectOddsBot Announcement"
                      className="pf-input w-full px-3 py-1.5 text-xs"
                    />
                  </div>
                </div>
              )}

              {/* Live Discord Preview */}
              <div className="space-y-1.5 pt-1">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--pf-muted)]">
                  <Eye className="w-3.5 h-3.5" /> Live Discord Preview
                </div>
                <DiscordMessagePreview
                  format={bcFormat}
                  title={bcTitle}
                  message={bcMessage}
                  color={bcColor}
                  footer={bcFooter}
                />
              </div>

              {/* Send Test to 1 Server */}
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-2.5 overflow-hidden">
                <div className="text-xs font-semibold">Send Test to 1 Server First</div>
                <div className="flex flex-col sm:flex-row gap-2 min-w-0">
                  <select
                    value={testGuildId}
                    onChange={(e) => setTestGuildId(e.target.value)}
                    className="pf-input flex-1 min-w-0 w-full max-w-full truncate px-2.5 py-1.5 text-xs"
                    disabled={readyTargets.length === 0}
                  >
                    {readyTargets.length === 0 ? (
                      <option value="">No ready servers available</option>
                    ) : (
                      readyTargets.map((t) => {
                        const shortGuild = t.guildName.length > 42 ? `${t.guildName.slice(0, 42)}…` : t.guildName;
                        const shortChan = t.channelName.length > 24 ? `${t.channelName.slice(0, 24)}…` : t.channelName;
                        return (
                          <option key={t.guildId} value={t.guildId}>
                            {t.ownerInServer ? '★ ' : ''}
                            {shortGuild} (#{shortChan} • {channelSourceLabel(t.channelSource).label})
                          </option>
                        );
                      })
                    )}
                  </select>
                  <button
                    type="button"
                    onClick={() => void handleSendTest()}
                    disabled={!testGuildId || !broadcastMessageValid || sendingTest}
                    className="inline-flex items-center justify-center gap-1.5 rounded-md border border-primary-500/60 text-primary-600 dark:text-primary-400 hover:bg-primary-500 hover:text-white px-3.5 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shrink-0"
                  >
                    {sendingTest ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}
                    Send Test
                  </button>
                </div>
              </div>

              {/* Primary CTA to Open Confirm Modal */}
              <div className="pt-2 border-t border-[var(--pf-border)] flex flex-wrap items-center justify-between gap-3">
                <div className="text-xs text-[var(--pf-muted)]">
                  Selected: <strong className="text-[var(--pf-text)]">{selectedTargets.length}</strong> of{' '}
                  {readyTargets.length} ready servers
                </div>
                <button
                  type="button"
                  disabled={!broadcastMessageValid || selectedTargets.length === 0 || activeJob?.status === 'running'}
                  onClick={() => {
                    setConfirmInput('');
                    setConfirmModalOpen(true);
                  }}
                  className="inline-flex items-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-2 text-xs font-semibold shadow-sm transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                >
                  <Megaphone className="w-4 h-4" />
                  Preview &amp; Confirm Broadcast ({selectedTargets.length})
                </button>
              </div>

              {/* Test Server Welcome Message */}
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-2.5 overflow-hidden">
                <div>
                  <div className="text-xs font-semibold">Test Server Welcome Message</div>
                  <p className="text-[11px] text-[var(--pf-muted)]">
                    Posts the new-server welcome embed (with Launch Discord App &amp; Web Portal buttons) without altering{' '}
                    <code>welcome_sent_at</code>.
                  </p>
                </div>
                <div className="flex flex-col sm:flex-row gap-2 min-w-0">
                  <select
                    value={welcomeGuildId}
                    onChange={(e) => {
                      setWelcomeGuildId(e.target.value);
                    }}
                    className="pf-input flex-1 min-w-0 w-full max-w-full truncate px-2.5 py-1.5 text-xs"
                    disabled={(targetsResp?.targets || []).length === 0}
                  >
                    {(targetsResp?.targets || []).length === 0 ? (
                      <option value="">No connected servers available</option>
                    ) : (
                      (targetsResp?.targets || []).map((t) => {
                        const shortGuild = t.guildName.length > 42 ? `${t.guildName.slice(0, 42)}…` : t.guildName;
                        return (
                          <option key={t.guildId} value={t.guildId}>
                            {t.ownerInServer ? '★ ' : ''}
                            {shortGuild}
                          </option>
                        );
                      })
                    )}
                  </select>
                  <select
                    value={welcomeChannelId}
                    onChange={(e) => setWelcomeChannelId(e.target.value)}
                    className="pf-input flex-1 min-w-0 w-full max-w-full truncate px-2.5 py-1.5 text-xs"
                    disabled={!welcomeGuildId || loadingWelcomeChannels}
                  >
                    {loadingWelcomeChannels ? (
                      <option value="">Loading channels…</option>
                    ) : (
                      <>
                        <option value="">
                          {(() => {
                            const autoCh = welcomeChannels.find((c) => c.id === welcomeAutoChannelId);
                            return autoCh
                              ? `Auto-select (uses real join logic — #${autoCh.name})`
                              : 'Auto-select (no safe writable channel found)';
                          })()}
                        </option>
                        {welcomeChannels.map((c) => (
                          <option key={c.id} value={c.id} disabled={!c.writable}>
                            #{c.name}
                            {c.writable ? '' : ' (no send perms)'}
                          </option>
                        ))}
                      </>
                    )}
                  </select>
                  <button
                    type="button"
                    onClick={() => void handleSendWelcomeTest()}
                    disabled={!welcomeGuildId || loadingWelcomeChannels || sendingWelcomeTest}
                    className="inline-flex items-center justify-center gap-1.5 rounded-md border border-primary-500/60 text-primary-600 dark:text-primary-400 hover:bg-primary-500 hover:text-white px-3.5 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shrink-0"
                  >
                    {sendingWelcomeTest ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Sparkles className="w-3.5 h-3.5" />}
                    Send Welcome Test
                  </button>
                </div>
              </div>
            </div>

            {/* Target Servers Checklist */}
            <div className="lg:col-span-5 min-w-0 pf-card p-4 sm:p-5 space-y-3.5 flex flex-col">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h2 className="pf-display text-sm font-bold">Target Servers</h2>
                  <p className="text-[11px] text-[var(--pf-muted)]">
                    Connected servers only • Bet &rarr; Watchlist &rarr; System Channel
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => void loadBroadcastTargets(true)}
                  disabled={loadingTargets}
                  className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
                >
                  <RefreshCw className={`w-3 h-3 ${loadingTargets ? 'animate-spin' : ''}`} />
                  Refresh
                </button>
              </div>

              {targetsResp && (
                <div className="grid grid-cols-3 gap-2 text-center text-xs">
                  <div className="rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] py-2">
                    <div className="font-mono font-bold text-sm text-emerald-600 dark:text-emerald-400">
                      {targetsResp.summary.ready}
                    </div>
                    <div className="text-[10px] text-[var(--pf-muted)]">Ready</div>
                  </div>
                  <div className="rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] py-2">
                    <div className="font-mono font-bold text-sm text-primary-500">
                      {selectedTargets.length}
                    </div>
                    <div className="text-[10px] text-[var(--pf-muted)]">Selected</div>
                  </div>
                  <div className="rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] py-2">
                    <div className="font-mono font-bold text-sm text-[var(--pf-muted)]">
                      {targetsResp.summary.skipped}
                    </div>
                    <div className="text-[10px] text-[var(--pf-muted)]">Skipped</div>
                  </div>
                </div>
              )}

              <div className="flex items-center gap-2">
                <div className="relative flex-1">
                  <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="text"
                    value={targetSearch}
                    onChange={(e) => setTargetSearch(e.target.value)}
                    placeholder="Filter servers or #channel..."
                    className="pf-input w-full pl-8 pr-2.5 py-1.5 text-xs"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => setSelectedGuildIds(new Set(readyTargets.map((t) => t.guildId)))}
                  className="text-[11px] font-semibold text-primary-500 hover:underline cursor-pointer shrink-0"
                >
                  All
                </button>
                <button
                  type="button"
                  onClick={() => setSelectedGuildIds(new Set())}
                  className="text-[11px] font-semibold text-[var(--pf-muted)] hover:underline cursor-pointer shrink-0"
                >
                  None
                </button>
              </div>

              {loadingTargets && !targetsResp ? (
                <div className="py-8 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
                  <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Resolving server channels...
                </div>
              ) : filteredReadyTargets.length === 0 ? (
                <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
                  No ready target servers found.
                </div>
              ) : (
                <div className="max-h-[380px] overflow-y-auto divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)]">
                  {filteredReadyTargets.map((t) => {
                    const checked = selectedGuildIds.has(t.guildId);
                    const src = channelSourceLabel(t.channelSource);
                    return (
                      <label
                        key={t.guildId}
                        className="flex items-center gap-2.5 p-2.5 bg-[var(--pf-card-alt)]/30 hover:bg-[var(--pf-card-alt)] transition cursor-pointer text-xs"
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={(e) => {
                            setSelectedGuildIds((prev) => {
                              const next = new Set(prev);
                              if (e.target.checked) next.add(t.guildId);
                              else next.delete(t.guildId);
                              return next;
                            });
                          }}
                          className="rounded border-[var(--pf-border)] accent-primary-500 shrink-0"
                        />
                        {t.iconUrl ? (
                          <img src={t.iconUrl} alt={t.guildName} className="w-6 h-6 rounded object-cover shrink-0" />
                        ) : (
                          <div className="w-6 h-6 rounded bg-tertiary-700 text-white text-[9px] font-bold flex items-center justify-center shrink-0">
                            {t.guildName.slice(0, 2).toUpperCase()}
                          </div>
                        )}
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1">
                            <span className="font-semibold truncate">{t.guildName}</span>
                            {t.ownerInServer && (
                              <span title="You are in this server" className="text-primary-500 shrink-0">
                                <User className="w-3 h-3" />
                              </span>
                            )}
                          </div>
                          <div className="flex items-center gap-1.5 text-[11px] text-[var(--pf-muted)]">
                            <span className="inline-flex items-center gap-0.5 font-mono truncate">
                              <Hash className="w-3 h-3" />
                              {t.channelName}
                            </span>
                            <span className={`px-1.5 py-0.2 rounded text-[10px] font-semibold shrink-0 ${src.cls}`}>
                              {src.label}
                            </span>
                          </div>
                        </div>
                      </label>
                    );
                  })}
                </div>
              )}

              {skippedTargets.length > 0 && (
                <div className="pt-1">
                  <button
                    type="button"
                    onClick={() => setShowSkippedTargets((v) => !v)}
                    className="w-full flex items-center justify-between text-xs font-semibold text-[var(--pf-muted)] hover:text-[var(--pf-text)] py-1 cursor-pointer"
                  >
                    <span>Skipped Servers ({skippedTargets.length})</span>
                    {showSkippedTargets ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                  </button>
                  {showSkippedTargets && (
                    <div className="mt-1.5 max-h-44 overflow-y-auto divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] text-xs">
                      {skippedTargets.map((t) => (
                        <div key={t.guildId} className="p-2.5 bg-[var(--pf-card-alt)]/30 space-y-0.5">
                          <div className="font-semibold truncate">{t.guildName}</div>
                          <div className="text-[11px] text-[var(--pf-muted)]">{t.skipReason}</div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          </div>

          {/* Persisted Broadcast History */}
          <div className="pf-card p-4 sm:p-5 space-y-3">
            <div className="flex items-center justify-between">
              <h3 className="pf-display text-sm font-bold">Recent Broadcast History</h3>
              <button
                type="button"
                onClick={() => void loadBroadcastHistory()}
                disabled={loadingHistory}
                className="text-xs text-[var(--pf-muted)] hover:text-primary-500 inline-flex items-center gap-1 cursor-pointer"
              >
                <RefreshCw className={`w-3 h-3 ${loadingHistory ? 'animate-spin' : ''}`} /> Refresh
              </button>
            </div>
            {broadcastHistory.length === 0 ? (
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-5 text-center text-xs text-[var(--pf-muted)]">
                No broadcasts have been sent yet.
              </div>
            ) : (
              <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden text-xs">
                {broadcastHistory.map((item) => (
                  <div key={item.id} className="p-3 bg-[var(--pf-card-alt)]/40 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                    <div className="min-w-0 space-y-1">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="px-1.5 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400 text-[10px] font-bold uppercase">
                          {item.format}
                        </span>
                        <span className="font-semibold truncate">
                          {item.title || item.message.slice(0, 80)}
                        </span>
                        <span className="text-[11px] text-[var(--pf-muted)]">
                          • {formatRelativeTime(item.createdAt)} by {item.senderName}
                        </span>
                      </div>
                      {item.title && (
                        <div className="text-[11px] text-[var(--pf-muted)] truncate max-w-2xl">
                          {item.message}
                        </div>
                      )}
                    </div>
                    <div className="shrink-0 flex items-center gap-2 font-mono text-[11px]">
                      <span className="px-2 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-400 font-semibold">
                        {item.sentCount} sent
                      </span>
                      {item.failedCount > 0 && (
                        <span className="px-2 py-0.5 rounded bg-red-500/15 text-red-600 dark:text-red-400 font-semibold">
                          {item.failedCount} failed
                        </span>
                      )}
                      {item.skippedCount > 0 && (
                        <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                          {item.skippedCount} skipped
                        </span>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* ==================== TAB 4: CONTACT INBOX ==================== */}
      {section === 'inbox' && (
        <div className="space-y-4">
          {/* Header & Filters Card */}
          <div className="pf-card p-4 sm:p-5 space-y-3">
            <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <Mail className="w-4 h-4 text-primary-500" />
                <div>
                  <h2 className="pf-display text-sm font-bold">Support Ticket Inbox</h2>
                  <p className="text-xs text-[var(--pf-muted)]">
                    Two-way portal tickets &amp; Contact Us submissions • Direct email: <code>admin@perfectfall.com</code>
                  </p>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <div className="relative w-full sm:w-64">
                  <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="text"
                    value={inboxQuery}
                    onChange={(e) => setInboxQuery(e.target.value)}
                    placeholder="Search subject, sender, #id..."
                    className="pf-input w-full pl-8 pr-3 py-1.5 text-xs"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => {
                    void loadInbox(inboxFilter);
                    if (selectedTicketId) void loadTicketDetail(selectedTicketId);
                  }}
                  disabled={loadingInbox}
                  className="inline-flex items-center gap-1 rounded-md border border-[var(--pf-border)] px-2.5 py-1.5 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${loadingInbox ? 'animate-spin' : ''}`} />
                  Refresh
                </button>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  { key: 'all', label: `All (${inboxData?.counts.total ?? 0})` },
                  { key: 'unread', label: `Unread (${inboxData?.counts.unread ?? 0})` },
                  { key: 'open', label: `Open (${inboxData?.counts.open ?? 0})` },
                  { key: 'resolved', label: `Resolved (${inboxData?.counts.resolved ?? 0})` },
                ] as Array<{ key: InboxFilter; label: string }>
              ).map((f) => (
                <button
                  key={f.key}
                  type="button"
                  onClick={() => {
                    setInboxFilter(f.key);
                    void loadInbox(f.key);
                  }}
                  className={`px-2.5 py-1 rounded-md text-xs font-semibold transition cursor-pointer ${
                    inboxFilter === f.key
                      ? 'bg-primary-500 text-white'
                      : 'border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          {/* Master-Detail Split */}
          <div className="grid grid-cols-1 lg:grid-cols-[360px_1fr] gap-4 items-start">
            {/* Left: Ticket List */}
            <div className={`pf-card p-3.5 space-y-2.5 ${selectedTicketId !== null ? 'hidden lg:block' : 'block'}`}>
              {loadingInbox && !inboxData ? (
                <div className="py-10 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
                  <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading inbox...
                </div>
              ) : filteredInboxMessages.length === 0 ? (
                <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-8 text-center text-xs text-[var(--pf-muted)]">
                  No tickets match this filter.
                </div>
              ) : (
                <div className="space-y-2 max-h-[72vh] overflow-y-auto pr-0.5">
                  {filteredInboxMessages.map((msg) => {
                    const isSelected = selectedTicketId === msg.id;
                    const senderLabel = msg.discordUsername || msg.contactName || msg.contactEmail || 'Anonymous';
                    return (
                      <button
                        key={msg.id}
                        type="button"
                        onClick={() => {
                          setSelectedTicketId(msg.id);
                          setNotesOpenId(null);
                        }}
                        className={`w-full text-left rounded-lg border p-3 space-y-1.5 transition cursor-pointer ${
                          isSelected
                            ? 'border-primary-500 bg-primary-500/10'
                            : msg.adminUnread
                            ? 'border-primary-500/60 bg-primary-500/[0.04] hover:border-primary-500'
                            : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]/40 hover:border-primary-500/60'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2 text-[11px]">
                          <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                            {msg.adminUnread && (
                              <span className="w-2 h-2 rounded-full bg-primary-500 shrink-0" title="Unread" />
                            )}
                            <span className="font-mono font-bold text-[var(--pf-muted)]">#{msg.id}</span>
                            <span
                              className={`px-1.5 py-0.5 rounded text-[10px] font-bold uppercase ${
                                msg.adminUnread
                                  ? 'bg-primary-500 text-white'
                                  : msg.status === 'resolved'
                                  ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                                  : 'bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]'
                              }`}
                            >
                              {msg.adminUnread ? 'Unread' : msg.status}
                            </span>
                            {msg.locked && (
                              <Lock className="w-3 h-3 text-amber-500 shrink-0" aria-label="Locked" />
                            )}
                          </div>
                          <span className="text-[10px] text-[var(--pf-muted)] shrink-0">
                            {formatRelativeTime(msg.lastMessageAt || msg.createdAt)}
                          </span>
                        </div>

                        <div className="text-xs font-bold leading-snug line-clamp-2 break-words">
                          {msg.subject}
                        </div>

                        <div className="flex items-center justify-between gap-2 text-[10px] text-[var(--pf-muted)]">
                          <span className="truncate font-medium">{senderLabel}</span>
                          <div className="flex items-center gap-2 shrink-0">
                            {msg.lastMessageBy === 'user' ? (
                              <span className="px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 font-semibold">
                                User replied
                              </span>
                            ) : msg.lastMessageBy === 'admin' ? (
                              <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-semibold">
                                Support replied
                              </span>
                            ) : null}
                            {msg.attachmentCount > 0 && (
                              <span className="inline-flex items-center gap-0.5">
                                <Paperclip className="w-3 h-3" /> {msg.attachmentCount}
                              </span>
                            )}
                            <span className="inline-flex items-center gap-0.5">
                              <MessageSquare className="w-3 h-3" /> {msg.replyCount}
                            </span>
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Right: Selected Ticket Thread & Controls */}
            <div className={`pf-card p-4 sm:p-5 space-y-4 ${selectedTicketId !== null ? 'block' : 'hidden lg:block'}`}>
              {selectedTicketId === null ? (
                <div className="py-16 text-center space-y-2 text-xs text-[var(--pf-muted)]">
                  <Mail className="w-8 h-8 mx-auto opacity-50" />
                  <div className="font-semibold text-[var(--pf-text)]">Select a ticket to inspect &amp; reply</div>
                  <p>Unread tickets and user follow-up replies appear at the top of the list.</p>
                </div>
              ) : loadingTicketDetail && (!selectedTicketDetail || selectedTicketDetail.ticket.id !== selectedTicketId) ? (
                <div className="py-16 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
                  <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading ticket #{selectedTicketId}...
                </div>
              ) : selectedTicketDetail ? (
                (() => {
                  const msg = selectedTicketDetail.ticket;
                  const busy = inboxBusyId === msg.id;
                  const mailtoHref = msg.contactEmail
                    ? `mailto:${encodeURIComponent(msg.contactEmail)}?subject=${encodeURIComponent(`Re: ${msg.subject} (Ticket #${msg.id})`)}`
                    : '';
                  const senderAuthor =
                    msg.discordUsername || msg.contactName || msg.contactEmail || 'Anonymous Visitor';

                  return (
                    <>
                      {/* Ticket Header */}
                      <div className="space-y-2">
                        <div className="flex flex-wrap items-start justify-between gap-2">
                          <div className="space-y-1 min-w-0">
                            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                              <button
                                type="button"
                                onClick={() => {
                                  setSelectedTicketId(null);
                                  setSelectedTicketDetail(null);
                                }}
                                className="lg:hidden inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2 py-0.5 text-[11px] font-semibold mr-1 cursor-pointer"
                              >
                                <ChevronLeft className="w-3 h-3" /> List
                              </button>
                              <span className="font-mono font-bold text-[var(--pf-muted)]">#{msg.id}</span>
                              <span
                                className={`px-1.5 py-0.5 rounded text-[10px] font-bold uppercase ${
                                  msg.status === 'resolved'
                                    ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                                    : msg.adminUnread
                                    ? 'bg-primary-500 text-white'
                                    : 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]'
                                }`}
                              >
                                {msg.status}
                              </span>
                              <span className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[10px] font-semibold uppercase text-[var(--pf-muted)]">
                                {msg.category}
                              </span>
                              {msg.guildName && (
                                <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-semibold">
                                  {msg.guildName}
                                </span>
                              )}
                              {msg.locked && (
                                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 text-[10px] font-bold uppercase">
                                  <Lock className="w-3 h-3" /> Locked
                                </span>
                              )}
                            </div>
                            <h3 className="text-base font-bold leading-snug break-words">{msg.subject}</h3>
                          </div>
                          <span
                            className="text-[11px] text-[var(--pf-muted)] shrink-0"
                            title={new Date(msg.createdAt).toLocaleString()}
                          >
                            Created {formatRelativeTime(msg.createdAt)}
                          </span>
                        </div>

                        {/* Sender Info */}
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[var(--pf-muted)]">
                          {msg.discordUsername && (
                            <span>
                              Discord:{' '}
                              <strong className="text-[var(--pf-text)] font-semibold">{msg.discordUsername}</strong>{' '}
                              <span className="font-mono text-[10px]">({msg.discordUserId})</span>
                            </span>
                          )}
                          {msg.contactName && (
                            <span>
                              Name: <strong className="text-[var(--pf-text)] font-semibold">{msg.contactName}</strong>
                            </span>
                          )}
                          {msg.contactEmail && (
                            <span>
                              Email:{' '}
                              <a
                                href={mailtoHref}
                                className="text-primary-600 dark:text-primary-400 font-semibold hover:underline"
                              >
                                {msg.contactEmail}
                              </a>
                            </span>
                          )}
                        </div>
                      </div>

                      {/* Admin Action Bar */}
                      <div className="flex flex-wrap items-center gap-2 py-2 border-y border-[var(--pf-border)]">
                        {msg.status !== 'resolved' ? (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handleUpdateContact(msg.id, { status: 'resolved' })}
                            className="inline-flex items-center gap-1 rounded border border-emerald-500/40 text-emerald-700 dark:text-emerald-400 hover:bg-emerald-500/15 px-2.5 py-1 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                          >
                            <CheckCircle2 className="w-3.5 h-3.5" /> Resolve
                          </button>
                        ) : (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handleUpdateContact(msg.id, { status: 'read' })}
                            className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
                          >
                            Reopen
                          </button>
                        )}

                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void handleUpdateContact(msg.id, { locked: !msg.locked })}
                          className={`inline-flex items-center gap-1 rounded border px-2.5 py-1 text-xs font-semibold transition cursor-pointer disabled:opacity-50 ${
                            msg.locked
                              ? 'border-amber-500/50 bg-amber-500/15 text-amber-700 dark:text-amber-300'
                              : 'border-[var(--pf-border)] hover:border-primary-500'
                          }`}
                        >
                          {msg.locked ? <Unlock className="w-3.5 h-3.5" /> : <Lock className="w-3.5 h-3.5" />}
                          {msg.locked ? 'Unlock' : 'Lock'}
                        </button>

                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void handleUpdateContact(msg.id, {
                              status: msg.adminUnread ? 'read' : 'new',
                            })
                          }
                          className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
                        >
                          <Check className="w-3.5 h-3.5" /> {msg.adminUnread ? 'Mark Read' : 'Mark Unread'}
                        </button>

                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => {
                            if (notesOpenId === msg.id) {
                              setNotesOpenId(null);
                            } else {
                              setNotesOpenId(msg.id);
                              setNotesDraft(msg.adminNotes || '');
                            }
                          }}
                          className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
                        >
                          <StickyNote className="w-3.5 h-3.5" /> {msg.adminNotes ? 'Edit Note' : 'Add Note'}
                        </button>

                        {mailtoHref && (
                          <a
                            href={mailtoHref}
                            className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 px-2.5 py-1 text-xs font-semibold transition"
                          >
                            <Mail className="w-3.5 h-3.5" /> Email
                          </a>
                        )}

                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void handleDeleteContact(msg.id)}
                          className="ml-auto inline-flex items-center gap-1 rounded border border-red-400/40 text-red-600 dark:text-red-400 hover:bg-red-500/15 px-2.5 py-1 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                        >
                          <Trash2 className="w-3.5 h-3.5" /> Delete
                        </button>
                      </div>

                      {/* Saved Private Admin Notes */}
                      {msg.adminNotes && notesOpenId !== msg.id && (
                        <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3 py-2 text-xs text-[var(--pf-muted)]">
                          <strong className="text-[var(--pf-text)]">Private Note:</strong> {msg.adminNotes}
                        </div>
                      )}

                      {/* Inline Private Admin Notes Editor */}
                      {notesOpenId === msg.id && (
                        <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-2">
                          <label className="block text-xs font-semibold">Private Admin Notes</label>
                          <textarea
                            rows={2}
                            maxLength={2000}
                            value={notesDraft}
                            onChange={(e) => setNotesDraft(e.target.value)}
                            placeholder="Internal notes (only visible to you)..."
                            className="pf-input w-full px-3 py-2 text-xs resize-y"
                          />
                          <div className="flex items-center justify-end gap-2">
                            <button
                              type="button"
                              onClick={() => setNotesOpenId(null)}
                              className="rounded border border-[var(--pf-border)] px-3 py-1 text-xs font-semibold hover:bg-[var(--pf-card)] cursor-pointer"
                            >
                              Cancel
                            </button>
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() => void handleUpdateContact(msg.id, { adminNotes: notesDraft })}
                              className="rounded bg-primary-500 hover:bg-primary-600 text-white px-3 py-1 text-xs font-semibold cursor-pointer disabled:opacity-50"
                            >
                              Save Note
                            </button>
                          </div>
                        </div>
                      )}

                      {/* Two-Way Conversation Thread + Reply Composer */}
                      <TicketThread
                        ticketId={msg.id}
                        initialAuthorName={senderAuthor}
                        initialBody={msg.message}
                        initialCreatedAt={msg.createdAt}
                        initialAttachments={selectedTicketDetail.attachments}
                        replies={selectedTicketDetail.replies}
                        status={msg.status}
                        locked={msg.locked}
                        mode="admin"
                        hasDiscordUser={Boolean(msg.discordUserId)}
                        sending={sendingTicketReply}
                        onSubmitReply={(payload) => handleReplyContactPortal(msg.id, payload)}
                      />
                    </>
                  );
                })()
              ) : null}
            </div>
          </div>
        </div>
      )}

      {/* ==================== TAB 5: SPORTS BRACKETS ==================== */}
      {section === 'brackets' && (
        <div className="space-y-4">
          <div className="pf-card p-4 sm:p-5 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Trophy className="w-4 h-4 text-amber-500" />
                <div>
                  <h2 className="pf-display text-sm font-bold">Official Sports Playoff Brackets</h2>
                  <p className="text-xs text-[var(--pf-muted)]">
                    Sync live ESPN postseason brackets or seed demo tournaments, and override matches globally across all participating servers.
                  </p>
                </div>
              </div>
              <button
                type="button"
                onClick={() => void loadSportsBrackets()}
                disabled={loadingSportsBrackets}
                className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
              >
                <RefreshCw className={`w-3 h-3 ${loadingSportsBrackets ? 'animate-spin' : ''}`} />
                Refresh
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3">
              {sportsSpecs.map((sp) => (
                <div
                  key={sp.sportKey}
                  className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex flex-col justify-between gap-2.5"
                >
                  <div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-semibold text-xs">{sp.displayName}</span>
                      <span className="text-[10px] font-bold uppercase px-1.5 py-0.5 rounded bg-primary-500/10 text-primary-600 dark:text-primary-300">
                        {sp.sportKey} · {sp.bracketSize}-slot
                      </span>
                    </div>
                    <p className="text-[11px] text-[var(--pf-muted)] mt-1">{sp.formatSummary}</p>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={busyBracketAction !== null}
                      onClick={() => void handleSyncSportsBracket(sp.sportKey, false)}
                      className="flex-1 px-2.5 py-1.5 rounded bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-[11px] font-semibold cursor-pointer"
                    >
                      {busyBracketAction === `sync-${sp.sportKey}` ? 'Syncing...' : 'Sync ESPN'}
                    </button>
                    <button
                      type="button"
                      disabled={busyBracketAction !== null}
                      onClick={() => void handleSyncSportsBracket(sp.sportKey, true)}
                      className="px-2.5 py-1.5 rounded border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 text-[11px] font-semibold cursor-pointer"
                    >
                      {busyBracketAction === `demo-${sp.sportKey}` ? 'Seeding...' : 'Seed Demo'}
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>

          <div className="space-y-3">
            {sportsTemplates.length === 0 ? (
              <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">
                No sports bracket templates stored yet. Click <strong>Sync ESPN</strong> or <strong>Seed Demo</strong> above.
              </div>
            ) : (
              sportsTemplates.map((tmpl) => {
                const expanded = expandedTemplateId === tmpl.id;
                const entrantMap = new Map((tmpl.entrants || []).map((e) => [e.slotSeed, e]));
                const openMatches = (tmpl.matches || []).filter(
                  (m) => m.status !== 'bye' && m.entrant1Slot && m.entrant2Slot
                );
                return (
                  <div key={tmpl.id} className="pf-card p-4 space-y-3">
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div>
                        <div className="flex items-center gap-2">
                          <span className="font-bold text-sm">{tmpl.title}</span>
                          <span className="text-[10px] font-bold uppercase px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300">
                            {tmpl.status}
                          </span>
                          <span className="text-[11px] text-[var(--pf-muted)]">
                            {tmpl.linkedGuildCount} linked server{tmpl.linkedGuildCount === 1 ? '' : 's'}
                          </span>
                        </div>
                        <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                          {tmpl.syncNotes || tmpl.description}
                          {tmpl.lastSyncedAt ? ` · Last synced ${formatRelativeTime(tmpl.lastSyncedAt)}` : ''}
                        </div>
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => setExpandedTemplateId(expanded ? null : tmpl.id)}
                          className="px-2.5 py-1 rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-xs font-semibold cursor-pointer"
                        >
                          {expanded ? 'Hide Matches' : `Inspect / Override (${openMatches.length})`}
                        </button>
                        <button
                          type="button"
                          disabled={busyBracketAction !== null}
                          onClick={() => void handleDeleteSportsTemplate(tmpl.id, tmpl.title)}
                          className="p-1.5 rounded border border-red-300 dark:border-red-500/30 text-red-600 dark:text-red-300 hover:bg-red-50 dark:hover:bg-red-500/15 cursor-pointer"
                          title="Delete Template"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>

                    {expanded && (
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-2 pt-2 border-t border-[var(--pf-border)]">
                        {openMatches.map((m) => {
                          const e1 = m.entrant1Slot ? entrantMap.get(m.entrant1Slot) : undefined;
                          const e2 = m.entrant2Slot ? entrantMap.get(m.entrant2Slot) : undefined;
                          const draftKey = `${tmpl.id}-R${m.round}M${m.matchNumber}`;
                          const draft = seriesDrafts[draftKey] || {
                            w1: String(m.seriesWins1 || 0),
                            w2: String(m.seriesWins2 || 0),
                          };
                          return (
                            <div
                              key={draftKey}
                              className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-2.5 space-y-2 text-xs"
                            >
                              <div className="flex items-center justify-between text-[11px] text-[var(--pf-muted)]">
                                <span className="font-semibold">
                                  R{m.round} · M{m.matchNumber}
                                  {m.region ? ` (${m.region})` : ''}
                                  {m.seriesBestOf > 1 ? ` · Bo${m.seriesBestOf}` : ''}
                                </span>
                                <span className="uppercase">{m.status}</span>
                              </div>
                              <div className="flex items-center justify-between gap-2">
                                <span className="truncate">
                                  #{e1?.displaySeed || e1?.slotSeed} {e1?.name || 'TBD'}
                                </span>
                                {m.winnerSlot ? (
                                  m.winnerSlot === m.entrant1Slot && (
                                    <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                                  )
                                ) : (
                                  <button
                                    type="button"
                                    disabled={busyBracketAction !== null}
                                    onClick={() =>
                                      void handleOverrideTemplateMatch(tmpl.id, m.round, m.matchNumber, 1)
                                    }
                                    className="px-2 py-0.5 rounded bg-primary-500/15 text-primary-700 dark:text-primary-300 hover:bg-primary-500 hover:text-white text-[10px] font-semibold cursor-pointer shrink-0"
                                  >
                                    Set Winner
                                  </button>
                                )}
                              </div>
                              <div className="flex items-center justify-between gap-2">
                                <span className="truncate">
                                  #{e2?.displaySeed || e2?.slotSeed} {e2?.name || 'TBD'}
                                </span>
                                {m.winnerSlot ? (
                                  m.winnerSlot === m.entrant2Slot && (
                                    <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                                  )
                                ) : (
                                  <button
                                    type="button"
                                    disabled={busyBracketAction !== null}
                                    onClick={() =>
                                      void handleOverrideTemplateMatch(tmpl.id, m.round, m.matchNumber, 2)
                                    }
                                    className="px-2 py-0.5 rounded bg-primary-500/15 text-primary-700 dark:text-primary-300 hover:bg-primary-500 hover:text-white text-[10px] font-semibold cursor-pointer shrink-0"
                                  >
                                    Set Winner
                                  </button>
                                )}
                              </div>
                              {m.seriesBestOf > 1 && !m.winnerSlot && (() => {
                                const clinchWins = Math.floor((m.seriesBestOf || 7) / 2) + 1;
                                return (
                                <div className="flex items-center gap-1.5 pt-1 border-t border-[var(--pf-border)]">
                                  <input
                                    type="number"
                                    min={0}
                                    max={clinchWins}
                                    value={draft.w1}
                                    onChange={(e) =>
                                      setSeriesDrafts((prev) => ({
                                        ...prev,
                                        [draftKey]: { ...draft, w1: e.target.value },
                                      }))
                                    }
                                    className="pf-input w-12 text-center text-[11px]"
                                  />
                                  <span className="text-[11px] text-[var(--pf-muted)]">vs</span>
                                  <input
                                    type="number"
                                    min={0}
                                    max={clinchWins}
                                    value={draft.w2}
                                    onChange={(e) =>
                                      setSeriesDrafts((prev) => ({
                                        ...prev,
                                        [draftKey]: { ...draft, w2: e.target.value },
                                      }))
                                    }
                                    className="pf-input w-12 text-center text-[11px]"
                                  />
                                  <button
                                    type="button"
                                    disabled={busyBracketAction !== null}
                                    onClick={() =>
                                      void handleOverrideTemplateMatch(
                                        tmpl.id,
                                        m.round,
                                        m.matchNumber,
                                        0,
                                        Math.min(clinchWins, Math.max(0, Number(draft.w1) || 0)),
                                        Math.min(clinchWins, Math.max(0, Number(draft.w2) || 0))
                                      )
                                    }
                                    className="ml-auto px-2 py-0.5 rounded border border-[var(--pf-border)] bg-[var(--pf-card)] text-[10px] font-semibold cursor-pointer"
                                  >
                                    Save Series
                                  </button>
                                </div>
                                );
                              })()}
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}

      {/* ==================== TAB 6: RECENT ERRORS ==================== */}
      {section === 'errors' && (
        <div className="pf-card p-4 sm:p-5 space-y-3.5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2">
              <AlertTriangle className="w-4 h-4 text-amber-500" />
              <div>
                <h2 className="pf-display text-sm font-bold">Recent Bot Errors</h2>
                <p className="text-xs text-[var(--pf-muted)]">
                  Latest 20 rows from <code>error_logs</code> ({overview?.errors.inWindow ?? 0} in last {windowRange})
                </p>
              </div>
            </div>
            <button
              type="button"
              onClick={() => void loadFeeds()}
              disabled={refreshingFeeds}
              className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2.5 py-1 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
            >
              <RefreshCw className={`w-3 h-3 ${refreshingFeeds ? 'animate-spin' : ''}`} />
              Refresh
            </button>
          </div>

          {recentErrors.length === 0 ? (
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-8 text-center text-xs text-[var(--pf-muted)]">
              No errors logged. Everything is running smoothly!
            </div>
          ) : (
            <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden">
              {recentErrors.map((errItem) => (
                <div key={errItem.id} className="p-3 bg-[var(--pf-card-alt)]/40 space-y-1">
                  <div className="flex items-center justify-between gap-2 text-[11px]">
                    <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] font-semibold">
                      {errItem.guildName}
                    </span>
                    <span className="text-[var(--pf-muted)]">{formatRelativeTime(errItem.createdAt)}</span>
                  </div>
                  <div className="text-xs font-mono text-red-700 dark:text-red-300 break-words">
                    {errItem.message}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* ==================== BROADCAST PREVIEW & CONFIRM MODAL ==================== */}
      {confirmModalOpen && (
        <div
          className="fixed inset-0 z-50 bg-black/65 backdrop-blur-xs flex items-center justify-center p-4"
          role="dialog"
          aria-modal="true"
        >
          <div className="pf-card w-full max-w-xl max-h-[90vh] overflow-y-auto p-5 space-y-4 shadow-2xl">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Megaphone className="w-5 h-5 text-primary-500" />
                <h3 className="pf-display text-base font-bold">Confirm Server Broadcast</h3>
              </div>
              <button
                type="button"
                onClick={() => setConfirmModalOpen(false)}
                className="p-1 rounded hover:bg-[var(--pf-card-alt)] cursor-pointer"
                aria-label="Close modal"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="rounded-lg bg-amber-100 dark:bg-pf-heat/15 border border-amber-400/70 dark:border-pf-heat/40 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200 space-y-1">
              <div className="font-semibold">
                You are about to send this message to {selectedTargets.length}{' '}
                {selectedTargets.length === 1 ? 'Discord server' : 'Discord servers'}.
              </div>
              <div className="text-[11px] opacity-90">
                Breakdown: {selectedSourceBreakdown.bet} Bet Channels • {selectedSourceBreakdown.watchlist} Watchlist
                Channels • {selectedSourceBreakdown.system} System Channels
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="pf-micro text-[var(--pf-muted)]">Final Message Preview</div>
              <DiscordMessagePreview
                format={bcFormat}
                title={bcTitle}
                message={bcMessage}
                color={bcColor}
                footer={bcFooter}
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-xs font-semibold">
                Type <code className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-primary-500">SEND</code> to confirm:
              </label>
              <input
                type="text"
                value={confirmInput}
                onChange={(e) => setConfirmInput(e.target.value)}
                placeholder="SEND"
                autoFocus
                className="pf-input w-full px-3 py-2 text-xs font-mono"
              />
            </div>

            <div className="flex items-center justify-end gap-2 pt-2 border-t border-[var(--pf-border)]">
              <button
                type="button"
                onClick={() => setConfirmModalOpen(false)}
                className="rounded-md border border-[var(--pf-border)] px-3.5 py-2 text-xs font-semibold hover:bg-[var(--pf-card-alt)] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={confirmInput.trim() !== 'SEND' || sendingBroadcast}
                onClick={() => void handleConfirmBroadcast()}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-2 text-xs font-semibold transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
              >
                {sendingBroadcast ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}
                Send Broadcast Now
              </button>
            </div>
          </div>
        </div>
      )}
    </main>
  );
};
