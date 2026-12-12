import React, { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  BarChart3,
  BookOpen,
  Check,
  ChevronDown,
  ChevronLeft,
  Coins,
  ExternalLink,
  Eye,
  EyeOff,
  Film,
  LayoutDashboard,
  Loader2,
  LogIn,
  LogOut,
  Mail,
  Moon,
  Plus,
  RefreshCw,
  Server,
  Settings,
  Shield,
  Sparkles,
  Sun,
  Trophy,
  Vote,
} from 'lucide-react';
import { apiFetch, setAuthToken, trackPortalEvent } from './api';
import {
  handleExternalLinkClick,
  initDiscordActivity,
  isDiscordActivity,
  isMobileDiscordActivity,
  resolveImageUrl,
} from './discordActivity';
import { useTheme } from './theme';
import { AuthState, GuildOverview, MutualGuild } from './types';
import { ContactModal, SUPPORT_EMAIL } from './components/ContactModal';
import { LandingLiveStats } from './components/LandingLiveStats';
import { useToast } from './components/Toast';

const PublicShareView = lazy(() =>
  import('./pages/PublicShareView').then((m) => ({ default: m.PublicShareView }))
);
const BotAdminPage = lazy(() =>
  import('./pages/BotAdminPage').then((m) => ({ default: m.BotAdminPage }))
);
const OverviewTab = lazy(() =>
  import('./components/tabs/OverviewTab').then((m) => ({ default: m.OverviewTab }))
);
const WatchlistTab = lazy(() =>
  import('./components/tabs/WatchlistTab').then((m) => ({ default: m.WatchlistTab }))
);
const InsightsTab = lazy(() =>
  import('./components/tabs/InsightsTab').then((m) => ({ default: m.InsightsTab }))
);
const PollsTab = lazy(() =>
  import('./components/tabs/PollsTab').then((m) => ({ default: m.PollsTab }))
);
const ActivityTab = lazy(() =>
  import('./components/tabs/ActivityTab').then((m) => ({ default: m.ActivityTab }))
);
const BettingTab = lazy(() =>
  import('./components/tabs/BettingTab').then((m) => ({ default: m.BettingTab }))
);
const LeaderboardTab = lazy(() =>
  import('./components/tabs/LeaderboardTab').then((m) => ({ default: m.LeaderboardTab }))
);
const CardsTab = lazy(() =>
  import('./components/tabs/CardsTab').then((m) => ({ default: m.CardsTab }))
);
const SettingsTab = lazy(() =>
  import('./components/tabs/SettingsTab').then((m) => ({ default: m.SettingsTab }))
);
const BotInfoTab = lazy(() =>
  import('./components/tabs/BotInfoTab').then((m) => ({ default: m.BotInfoTab }))
);

type TabKey =
  | 'overview'
  | 'watchlist'
  | 'insights'
  | 'polls'
  | 'activity'
  | 'betting'
  | 'leaderboard'
  | 'cards'
  | 'settings'
  | 'bot-info';

type BackendStatus = 'loading' | 'ready' | 'unreachable';

const BOT_INVITE_URL = 'https://discord.com/oauth2/authorize?client_id=1277792972418711632';
const BOT_DISCOVERY_URL = 'https://discord.com/discovery/applications/1277792972418711632';
const DEFAULT_DOCUMENT_TITLE = 'PerfectOddsBot — Discord Betting, Card Games & Movie Club Bot';
const SESSION_HINT_KEY = 'pob_had_session';

function readSessionHint(): boolean {
  try {
    return window.localStorage.getItem(SESSION_HINT_KEY) === '1';
  } catch {
    return false;
  }
}

function writeSessionHint(active: boolean): void {
  try {
    if (active) {
      window.localStorage.setItem(SESSION_HINT_KEY, '1');
    } else {
      window.localStorage.removeItem(SESSION_HINT_KEY);
    }
  } catch {
    // Ignore storage errors in restricted contexts
  }
}

const LazyFallback: React.FC<{ label?: string }> = ({ label = 'Loading...' }) => (
  <div className="flex-1 flex items-center justify-center gap-2.5 py-12 text-sm text-[var(--pf-muted)]">
    <Loader2 className="w-5 h-5 animate-spin text-primary-500" />
    <span>{label}</span>
  </div>
);

const LANDING_FEATURES = [
  {
    icon: Coins,
    title: 'Betting & Parlays',
    description: 'Create custom server wagers, track sports odds for all major leagues, and resolve payouts automatically.',
  },
  {
    icon: Film,
    title: 'Watchlists & Wheel Spins',
    description: 'Curate shared movie & show lists, rate picks, and run randomized Movie Club spins.',
  },
  {
    icon: Sparkles,
    title: 'Collectible Cards',
    description: 'Draw, collect, and play strategic modifier cards that shake up every matchup.',
  },
  {
    icon: Trophy,
    title: 'Leaderboards & Polls',
    description: 'Follow server standings, vote in live polls, inspect insights, and tune admin settings.',
  },
];

const LANDING_FAQS = [
  {
    question: 'Does PerfectOddsBot use real money?',
    answer:
      'No. Every wager, parlay, and card draw uses free Server Points (like Twitch Channel Points) earned through Discord chat activity and bets purely for server competition and leaderboard bragging rights.',
  },
  {
    question: 'Which sports leagues and bet types are supported?',
    answer:
      'Automated live spreads, moneylines, auto-locking, and auto-payouts cover NFL, NBA, MLB, NHL, EPL, UFC, CFB, and CBB—alongside unlimited custom server bets, Rating Over/Under markets, and multi-leg parlays.',
  },
  {
    question: 'How does the Movie Club & Watchlist expansion work?',
    answer:
      'Build shared server watchlists and a cross-server personal list with automatic TMDB/IMDb posters, trailers, runtime, and streaming availability, then pick what to watch using weighted wheel spins, voting polls, and 1–10 ratings.',
  },
  {
    question: 'What is the Collectible Card Game?',
    answer:
      'Members spend Server Points to draw random modifier cards or buy directly from the store—plus optional Tarot, Collegiate, and Syndicate expansion decks—to steal points, boost payouts, or shake up active bets.',
  },
  {
    question: 'Does it work inside Discord as an Activity and on mobile?',
    answer:
      'Yes. PerfectOddsBot runs natively inside Discord as an Activity, through Discord slash commands and buttons, and on this responsive web console across desktop and mobile—all synced in real time.',
  },
];

const ConsoleApp: React.FC = () => {
  const inActivity = useMemo(() => isDiscordActivity(), []);
  const inMobileActivity = useMemo(() => isMobileDiscordActivity(), []);
  const { mode, toggle } = useTheme();
  const toast = useToast();
  const [auth, setAuth] = useState<AuthState | null>(null);
  const [hadSessionHint] = useState<boolean>(() => readSessionHint());
  const [backendStatus, setBackendStatus] = useState<BackendStatus>('loading');
  const [retrying, setRetrying] = useState(false);
  const [activityGuildId, setActivityGuildId] = useState<string | null>(null);
  const [activityAuthError, setActivityAuthError] = useState<string | null>(null);
  const [guilds, setGuilds] = useState<MutualGuild[]>([]);
  const [selectedGuildId, setSelectedGuildId] = useState<string | null>(null);
  const [overview, setOverview] = useState<GuildOverview | null>(null);
  const [tab, setTab] = useState<TabKey>('overview');
  const [error, setError] = useState<string | null>(null);
  const [viewAsMember, setViewAsMember] = useState(false);
  const [showBotAdmin, setShowBotAdmin] = useState(() => !isDiscordActivity() && window.location.pathname === '/admin');
  const [unreadContactCount, setUnreadContactCount] = useState(0);
  const [contactModalOpen, setContactModalOpen] = useState(false);
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  const profileMenuRef = useRef<HTMLDivElement | null>(null);

  const isBotAdmin = Boolean(!inActivity && auth?.authenticated && auth.isBotAdmin);
  const lockedToActivityGuild = Boolean(
    inActivity && activityGuildId && guilds.some((g) => g.id === activityGuildId)
  );

  useEffect(() => {
    if (isBotAdmin && typeof auth?.unreadContactCount === 'number') {
      setUnreadContactCount(auth.unreadContactCount);
    } else if (!isBotAdmin) {
      setUnreadContactCount(0);
    }
  }, [isBotAdmin, auth?.unreadContactCount]);

  // Periodically refresh unread inbox count for the bot admin while browsing outside /admin.
  useEffect(() => {
    if (!isBotAdmin || showBotAdmin) return;
    const id = window.setInterval(() => {
      if (document.hidden) return;
      apiFetch<AuthState>('/api/me')
        .then((res) => {
          if (typeof res.unreadContactCount === 'number') {
            setUnreadContactCount(res.unreadContactCount);
          }
        })
        .catch(() => {});
    }, 60_000);
    return () => window.clearInterval(id);
  }, [isBotAdmin, showBotAdmin]);

  // Lightweight portal usage telemetry (strictly skips bot admin traffic).
  const lastTrackedViewRef = useRef<string>('');
  useEffect(() => {
    if (backendStatus !== 'ready' || !auth || isBotAdmin || showBotAdmin) return;
    let activeTab = 'landing';
    let gId: string | null = null;
    let gName: string | null = null;
    if (auth.authenticated) {
      if (selectedGuildId) {
        activeTab = tab;
        gId = selectedGuildId;
        gName =
          overview?.guild.name ||
          guilds.find((g) => g.id === selectedGuildId)?.name ||
          null;
      } else {
        activeTab = 'servers';
      }
    }
    const key = `${auth.authenticated ? 'u' : 'v'}:${gId || ''}:${activeTab}`;
    if (lastTrackedViewRef.current === key) return;
    lastTrackedViewRef.current = key;
    trackPortalEvent({ kind: 'view', tab: activeTab, guildId: gId, guildName: gName });
  }, [backendStatus, auth, isBotAdmin, showBotAdmin, selectedGuildId, tab, overview?.guild.name, guilds]);

  useEffect(() => {
    if (backendStatus !== 'ready' || !auth || isBotAdmin || showBotAdmin) return;
    const id = window.setInterval(() => {
      if (document.hidden) return;
      trackPortalEvent({
        kind: 'heartbeat',
        guildId: selectedGuildId,
      });
    }, 180_000);
    return () => window.clearInterval(id);
  }, [backendStatus, auth, isBotAdmin, showBotAdmin, selectedGuildId]);

  const openBotAdmin = useCallback(() => {
    setSelectedGuildId(null);
    setShowBotAdmin(true);
    setProfileMenuOpen(false);
    if (window.location.pathname !== '/admin') {
      window.history.pushState({}, '', '/admin');
    }
  }, []);

  const closeBotAdmin = useCallback(() => {
    setShowBotAdmin(false);
    if (window.location.pathname === '/admin') {
      window.history.pushState({}, '', '/');
    }
  }, []);

  useEffect(() => {
    const onPopState = () => {
      setShowBotAdmin(window.location.pathname === '/admin');
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    if (backendStatus === 'ready' && auth && !isBotAdmin && showBotAdmin) {
      setShowBotAdmin(false);
      if (window.location.pathname === '/admin') {
        window.history.replaceState({}, '', '/');
      }
    }
  }, [backendStatus, auth, isBotAdmin, showBotAdmin]);

  useEffect(() => {
    if (!profileMenuOpen) return;
    const handleClickOutside = (event: MouseEvent) => {
      if (profileMenuRef.current && !profileMenuRef.current.contains(event.target as Node)) {
        setProfileMenuOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setProfileMenuOpen(false);
    };
    document.addEventListener('mousedown', handleClickOutside);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handleClickOutside);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [profileMenuOpen]);

  const authErrorParam = new URLSearchParams(window.location.search).get('auth_error');
  const deepLinkAppliedRef = useRef(false);

  const checkSession = useCallback(async (manual = false) => {
    if (manual) setRetrying(true);
    if (inActivity) {
      setActivityAuthError(null);
      try {
        const res = await initDiscordActivity();
        let mutualGuilds: MutualGuild[] = [];
        let guildsError: string | null = null;
        if (res.authState.authenticated) {
          try {
            const gRes = await apiFetch<{ guilds: MutualGuild[] }>('/api/guilds');
            mutualGuilds = gRes.guilds || [];
          } catch (e) {
            guildsError = e instanceof Error ? e.message : 'Failed loading servers';
          }
        }
        // Commit auth, guilds, and selected guild together so the server picker never flashes
        // while /api/guilds is still in flight.
        setActivityGuildId(res.guildId);
        setGuilds(mutualGuilds);
        if (res.guildId && mutualGuilds.some((g) => g.id === res.guildId)) {
          setSelectedGuildId(res.guildId);
          setTab('overview');
        }
        setAuth(res.authState);
        setError(guildsError);
        setBackendStatus('ready');
      } catch (e) {
        setBackendStatus('ready');
        setAuth({ authenticated: false, oauthConfigured: true });
        setActivityAuthError(
          e instanceof Error ? e.message : 'Discord authorization was cancelled or failed.'
        );
      } finally {
        if (manual) setRetrying(false);
      }
      return;
    }
    try {
      const res = await apiFetch<AuthState>('/api/me');
      writeSessionHint(Boolean(res.authenticated));
      setAuth(res);
      setBackendStatus('ready');
      setError(null);
      if (res.authenticated) {
        try {
          const gRes = await apiFetch<{ guilds: MutualGuild[] }>('/api/guilds');
          const mutualGuilds = gRes.guilds || [];
          setGuilds(mutualGuilds);

          // Apply deep link params (?guild=<id>&tab=<tabKey>) once after login/guild load
          if (!deepLinkAppliedRef.current) {
            deepLinkAppliedRef.current = true;
            const params = new URLSearchParams(window.location.search);
            const targetGuild = params.get('guild');
            const targetTab = params.get('tab') as TabKey | null;
            const validTabs: TabKey[] = [
              'overview',
              'watchlist',
              'insights',
              'polls',
              'activity',
              'betting',
              'leaderboard',
              'cards',
              'settings',
              'bot-info',
            ];
            if (targetGuild && mutualGuilds.some((g) => g.id === targetGuild)) {
              setSelectedGuildId(targetGuild);
              if (targetTab && validTabs.includes(targetTab)) {
                setTab(targetTab);
              }
              params.delete('guild');
              params.delete('tab');
              const nextQs = params.toString();
              window.history.replaceState({}, '', `${window.location.pathname}${nextQs ? `?${nextQs}` : ''}`);
            }
          }
        } catch (e) {
          setError(e instanceof Error ? e.message : 'Failed loading servers');
        }
      }
    } catch {
      setBackendStatus('unreachable');
      setAuth((prev) => prev ?? { authenticated: false, oauthConfigured: true });
    } finally {
      if (manual) setRetrying(false);
    }
  }, [inActivity]);

  useEffect(() => {
    void checkSession();
  }, [checkSession]);

  // Auto-retry while the local Go server is booting up so the page recovers without a manual refresh.
  useEffect(() => {
    if (backendStatus !== 'unreachable') return;
    const id = window.setInterval(() => {
      void checkSession();
    }, 2500);
    return () => window.clearInterval(id);
  }, [backendStatus, checkSession]);

  const overviewReqId = React.useRef(0);

  const loadOverview = (guildId: string) => {
    const reqId = ++overviewReqId.current;
    setError(null);
    apiFetch<GuildOverview>(`/api/guilds/${guildId}/overview`)
      .then((res) => {
        if (overviewReqId.current === reqId) {
          setOverview(res);
        }
      })
      .catch((e) => {
        if (overviewReqId.current === reqId) {
          setError(e.message || 'Failed to load server dashboard');
        }
      });
  };

  useEffect(() => {
    toast.clear();
    setViewAsMember(false);
    if (!selectedGuildId) {
      setOverview(null);
      setError(null);
      return;
    }
    setOverview(null);
    loadOverview(selectedGuildId);
  }, [selectedGuildId, toast]);

  const isRealAdmin = Boolean(overview?.guild.isAdmin);
  const effectiveIsAdmin = isRealAdmin && !viewAsMember;
  const unreviewedIntegrityAlertsCount = effectiveIsAdmin
    ? overview?.guild.unreviewedIntegrityAlertsCount || 0
    : 0;
  const effectiveCanCreateCustomBets = useMemo(() => {
    if (!overview) return false;
    if (effectiveIsAdmin) return true;
    const mode = overview.guild.customBetsMode || 'admins';
    if (mode === 'everyone') return true;
    if (mode === 'roles') return Boolean(overview.guild.hasDesignatedCustomBetRole);
    return false;
  }, [overview, effectiveIsAdmin]);
  const effectiveCanManageAllCustomBets = useMemo(() => {
    if (!overview) return false;
    if (effectiveIsAdmin) return true;
    return (
      overview.guild.customBetsMode === 'roles' &&
      Boolean(overview.guild.hasDesignatedCustomBetRole)
    );
  }, [overview, effectiveIsAdmin]);
  const effectiveOverview = useMemo(
    () =>
      overview
        ? {
            ...overview,
            guild: {
              ...overview.guild,
              isAdmin: effectiveIsAdmin,
              isOwner: overview.guild.isOwner && !viewAsMember,
            },
          }
        : null,
    [overview, effectiveIsAdmin, viewAsMember]
  );

  useEffect(() => {
    if (!overview) return;
    if (!overview.guild.isAdmin && viewAsMember) {
      setViewAsMember(false);
    }
    if (
      !overview.guild.watchlistExpansion &&
      (tab === 'watchlist' || tab === 'insights' || tab === 'polls')
    ) {
      setTab('overview');
    } else if (!overview.guild.cardDrawingEnabled && tab === 'cards') {
      setTab('overview');
    } else if (tab === 'settings' && !effectiveIsAdmin) {
      setTab('overview');
    }
  }, [overview, tab, effectiveIsAdmin, viewAsMember]);

  const handleLogout = async () => {
    setProfileMenuOpen(false);
    setViewAsMember(false);
    closeBotAdmin();
    writeSessionHint(false);
    try {
      await apiFetch('/auth/logout', { method: 'POST' });
    } catch {
      // Clear local session state even if network request fails
    } finally {
      setAuthToken(null);
      setAuth({ authenticated: false, oauthConfigured: auth?.oauthConfigured ?? true });
      setGuilds([]);
      setSelectedGuildId(null);
      setOverview(null);
    }
  };

  useEffect(() => {
    if (isBotAdmin && showBotAdmin) {
      document.title = 'Bot Admin — PerfectOddsBot';
    } else if (auth?.authenticated && overview?.guild.name) {
      document.title = `${overview.guild.name} — PerfectOddsBot`;
    } else if (auth?.authenticated && !selectedGuildId) {
      document.title = 'Your Servers — PerfectOddsBot';
    } else {
      document.title = DEFAULT_DOCUMENT_TITLE;
    }
  }, [isBotAdmin, showBotAdmin, auth?.authenticated, overview?.guild.name, selectedGuildId]);

  const navItems: Array<{
    key: TabKey;
    label: string;
    group: 'general' | 'games' | 'watchlist' | 'admin' | 'resources';
    icon: React.ReactNode;
    adminOnly?: boolean;
    requiresWatchlist?: boolean;
    requiresCards?: boolean;
  }> = [
    { key: 'overview', label: 'Overview', group: 'general', icon: <LayoutDashboard className="w-4 h-4" /> },
    { key: 'activity', label: 'Activity', group: 'general', icon: <Activity className="w-4 h-4" /> },
    { key: 'betting', label: 'Betting', group: 'games', icon: <Coins className="w-4 h-4" /> },
    { key: 'leaderboard', label: 'Leaderboards', group: 'games', icon: <Trophy className="w-4 h-4" /> },
    { key: 'cards', label: 'Cards', group: 'games', icon: <Sparkles className="w-4 h-4" />, requiresCards: true },
    { key: 'watchlist', label: 'Watchlist', group: 'watchlist', icon: <Film className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'insights', label: 'Insights', group: 'watchlist', icon: <BarChart3 className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'polls', label: 'Polls & Spins', group: 'watchlist', icon: <Vote className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'settings', label: 'Settings', group: 'admin', icon: <Settings className="w-4 h-4" />, adminOnly: true },
    { key: 'bot-info', label: 'Bot Info', group: 'resources', icon: <BookOpen className="w-4 h-4" /> },
  ];

  const watchlistOn = overview ? overview.guild.watchlistExpansion : true;
  const cardsOn = overview ? overview.guild.cardDrawingEnabled !== false : true;
  const visibleNav = navItems.filter(
    (item) =>
      (!item.adminOnly || effectiveIsAdmin) &&
      (!item.requiresWatchlist || watchlistOn) &&
      (!item.requiresCards || cardsOn)
  );
  const canLogin = backendStatus !== 'unreachable' && auth?.oauthConfigured !== false;

  return (
    <div className="min-h-screen flex flex-col">
      {/* Clearance spacer for Discord mobile Activity floating title / Leave overlay */}
      {inMobileActivity && (
        <div
          aria-hidden="true"
          className="bg-[var(--pf-card)] shrink-0"
          style={{ height: 'calc(env(safe-area-inset-top, 0px) + 3.75rem)' }}
        />
      )}

      {/* Top Bar */}
      <header
        className={`${
          inMobileActivity ? 'relative h-12' : 'sticky top-0 h-14 sm:h-16'
        } z-30 border-b border-[var(--pf-border)] bg-[var(--pf-card)] px-3 sm:px-6 flex items-center justify-between gap-2`}
      >
        <div className="flex items-center gap-2 sm:gap-3 min-w-0">
          {inMobileActivity && overview ? (
            <button
              onClick={() => setTab('overview')}
              className="flex items-center gap-2 min-w-0 cursor-pointer"
            >
              {overview.guild.iconUrl ? (
                <img
                  src={resolveImageUrl(overview.guild.iconUrl)}
                  alt={overview.guild.name}
                  className="w-7 h-7 rounded-md object-cover shrink-0"
                />
              ) : (
                <div className="w-7 h-7 rounded-md bg-tertiary-700 text-white text-[10px] font-bold flex items-center justify-center shrink-0">
                  {overview.guild.name.slice(0, 2).toUpperCase()}
                </div>
              )}
              <span className="font-semibold text-sm truncate">{overview.guild.name}</span>
            </button>
          ) : (
            <button
              onClick={() => {
                if (lockedToActivityGuild) {
                  setTab('overview');
                  return;
                }
                closeBotAdmin();
                setSelectedGuildId(null);
              }}
              className="flex items-center gap-2 sm:gap-2.5 min-w-0 cursor-pointer"
            >
              <img
                src="/logo.jpg"
                alt="PerfectOddsBot"
                className="w-8 h-8 sm:w-9 sm:h-9 rounded-full object-cover ring-1 ring-primary-500/40 shrink-0"
              />
              <div className="text-left min-w-0">
                <div className="pf-display font-bold text-xs sm:text-sm leading-none tracking-[0.08em] sm:tracking-[0.14em] truncate">
                  PerfectOdds<span className="text-primary-500">Bot</span>
                </div>
              </div>
            </button>
          )}

          {overview && (
            <div className="hidden md:flex items-center gap-2 pl-4 ml-2 border-l border-[var(--pf-border)] text-sm min-w-0">
              {!lockedToActivityGuild && (
                <>
                  <button
                    onClick={() => setSelectedGuildId(null)}
                    className="text-[var(--pf-muted)] hover:text-primary-400 inline-flex items-center gap-1 cursor-pointer shrink-0"
                  >
                    <ChevronLeft className="w-4 h-4" /> Servers
                  </button>
                  <span className="text-[var(--pf-muted)] shrink-0">/</span>
                </>
              )}
              <span className="font-semibold truncate">{overview.guild.name}</span>
            </div>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          {isBotAdmin && (
            <button
              type="button"
              onClick={() => (showBotAdmin ? closeBotAdmin() : openBotAdmin())}
              className={`relative min-h-[36px] inline-flex items-center gap-1.5 rounded-md border px-2.5 sm:px-3 py-1.5 text-xs font-semibold transition cursor-pointer ${
                showBotAdmin
                  ? 'bg-primary-500 border-primary-500 text-white'
                  : 'border-primary-500/50 bg-primary-500/10 text-primary-600 dark:text-primary-400 hover:bg-primary-500 hover:text-white'
              }`}
              title={
                unreadContactCount > 0
                  ? `Open Bot Admin Dashboard (${unreadContactCount} unread inbox ${unreadContactCount === 1 ? 'message' : 'messages'})`
                  : 'Open owner-only Bot Admin Dashboard'
              }
            >
              <Shield className="w-3.5 h-3.5" />
              <span className="hidden sm:inline">Bot Admin</span>
              {unreadContactCount > 0 && (
                <span
                  className={`inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded-full text-[10px] font-bold leading-none ${
                    showBotAdmin
                      ? 'bg-white text-primary-600'
                      : 'bg-secondary-500 text-white'
                  }`}
                >
                  {unreadContactCount > 99 ? '99+' : unreadContactCount}
                </span>
              )}
            </button>
          )}
          <button
            onClick={toggle}
            className="min-w-[36px] min-h-[36px] p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition cursor-pointer flex items-center justify-center"
            title="Toggle Light / Dark theme"
            aria-label="Toggle Light / Dark theme"
          >
            {mode === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </button>

          {auth?.authenticated && auth.user ? (
            <div className="relative" ref={profileMenuRef}>
              <button
                type="button"
                onClick={() => setProfileMenuOpen((open) => !open)}
                aria-expanded={profileMenuOpen}
                aria-haspopup="menu"
                title={viewAsMember ? 'Previewing as Member — click to switch view or server' : 'Switch server or account'}
                className={`flex items-center gap-2 pf-card px-2 sm:px-2.5 py-1 min-h-[36px] hover:border-primary-500 transition cursor-pointer ${
                  viewAsMember ? 'border-amber-400/70 bg-pf-heat/10' : ''
                }`}
              >
                {auth.user.avatarUrl ? (
                  <img
                    src={resolveImageUrl(auth.user.avatarUrl)}
                    alt={auth.user.displayName}
                    className="w-6 h-6 rounded-full object-cover shrink-0"
                  />
                ) : (
                  <div className="w-6 h-6 rounded-full bg-primary-500/20 text-primary-400 flex items-center justify-center text-[10px] font-bold shrink-0">
                    {auth.user.displayName.slice(0, 2).toUpperCase()}
                  </div>
                )}
                <span className="text-xs font-medium hidden sm:inline max-w-[120px] truncate">
                  {auth.user.displayName}
                </span>
                <ChevronDown
                  className={`w-3.5 h-3.5 text-[var(--pf-muted)] transition-transform ${
                    profileMenuOpen ? 'rotate-180' : ''
                  }`}
                />
              </button>

              {profileMenuOpen && (
                <div
                  role="menu"
                  className="absolute right-0 mt-2 w-64 max-w-[calc(100vw-1.5rem)] pf-card shadow-xl z-50 overflow-hidden"
                >
                  <div className="px-3.5 py-2.5 border-b border-[var(--pf-border)] bg-[var(--pf-card-alt)] flex items-center gap-2.5">
                    {auth.user.avatarUrl ? (
                      <img
                        src={resolveImageUrl(auth.user.avatarUrl)}
                        alt={auth.user.displayName}
                        className="w-9 h-9 rounded-full object-cover ring-1 ring-primary-500/30 shrink-0"
                      />
                    ) : (
                      <div className="w-9 h-9 rounded-full bg-primary-500/20 text-primary-400 flex items-center justify-center text-xs font-bold shrink-0">
                        {auth.user.displayName.slice(0, 2).toUpperCase()}
                      </div>
                    )}
                    <div className="min-w-0">
                      <div className="text-xs font-semibold truncate">{auth.user.displayName}</div>
                      <div className="text-[11px] text-[var(--pf-muted)] truncate">@{auth.user.username}</div>
                    </div>
                  </div>

                  {!lockedToActivityGuild && (
                    <div className="py-1.5">
                      <div className="px-3.5 py-1 pf-micro text-[var(--pf-muted)]">Switch Server</div>
                      {guilds.length === 0 ? (
                        <div className="px-3.5 py-2 text-xs text-[var(--pf-muted)]">No mutual servers found</div>
                      ) : (
                        <div className="max-h-60 overflow-y-auto">
                          {guilds.map((g) => {
                            const isCurrent = g.id === selectedGuildId;
                            return (
                              <button
                                key={g.id}
                                type="button"
                                role="menuitem"
                                onClick={() => {
                                  closeBotAdmin();
                                  setSelectedGuildId(g.id);
                                  setTab('overview');
                                  setProfileMenuOpen(false);
                                }}
                                className={`w-full px-3.5 py-2 text-left flex items-center gap-2.5 text-xs transition cursor-pointer ${
                                  isCurrent
                                    ? 'bg-primary-500/15 text-primary-500 dark:text-primary-400 font-semibold'
                                    : 'hover:bg-[var(--pf-card-alt)]'
                                }`}
                              >
                                {g.iconUrl ? (
                                  <img
                                    src={resolveImageUrl(g.iconUrl)}
                                    alt={g.name}
                                    className="w-6 h-6 rounded-md object-cover shrink-0"
                                  />
                                ) : (
                                  <div className="w-6 h-6 rounded-md bg-tertiary-700 text-white text-[10px] font-bold flex items-center justify-center shrink-0">
                                    {g.name.slice(0, 2).toUpperCase()}
                                  </div>
                                )}
                                <div className="min-w-0 flex-1">
                                  <div className="truncate">{g.name}</div>
                                  <div className="text-[10px] text-[var(--pf-muted)] font-normal">
                                    {g.isOwner ? 'Owner' : g.isAdmin ? 'Admin' : 'Member'}
                                  </div>
                                </div>
                                {isCurrent && <Check className="w-3.5 h-3.5 shrink-0" />}
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  )}

                  {selectedGuildId && isRealAdmin && (
                    <div className="border-t border-[var(--pf-border)] py-1">
                      <button
                        type="button"
                        role="menuitemcheckbox"
                        aria-checked={viewAsMember}
                        onClick={() => {
                          setViewAsMember((prev) => !prev);
                          setProfileMenuOpen(false);
                        }}
                        className={`w-full px-3.5 py-2 text-left text-xs flex items-center justify-between gap-2 transition cursor-pointer ${
                          viewAsMember
                            ? 'bg-amber-100 dark:bg-pf-heat/15 text-amber-900 dark:text-amber-300 font-semibold'
                            : 'text-[var(--pf-text)] hover:bg-[var(--pf-card-alt)]'
                        }`}
                      >
                        <span className="inline-flex items-center gap-2">
                          {viewAsMember ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                          View as Member
                        </span>
                        <span
                          aria-hidden="true"
                          className={`w-7 h-4 rounded-full relative transition-colors shrink-0 ${
                            viewAsMember ? 'bg-amber-500' : 'bg-[var(--pf-divider)]'
                          }`}
                        >
                          <span
                            className={`absolute top-0.5 w-3 h-3 rounded-full bg-white shadow transition-transform ${
                              viewAsMember ? 'translate-x-3.5' : 'translate-x-0.5'
                            }`}
                          />
                        </span>
                      </button>
                    </div>
                  )}

                  <div className="border-t border-[var(--pf-border)] py-1">
                    {isBotAdmin && (
                      <button
                        type="button"
                        role="menuitem"
                        onClick={openBotAdmin}
                        className={`w-full px-3.5 py-2 text-left text-xs flex items-center justify-between gap-2 transition cursor-pointer ${
                          showBotAdmin
                            ? 'bg-primary-500/15 text-primary-500 dark:text-primary-400 font-semibold'
                            : 'text-primary-600 dark:text-primary-400 hover:bg-[var(--pf-card-alt)] font-medium'
                        }`}
                      >
                        <span className="inline-flex items-center gap-2">
                          <Shield className="w-3.5 h-3.5" /> Bot Admin Dashboard
                        </span>
                        {unreadContactCount > 0 && (
                          <span className="inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded-full bg-secondary-500 text-white text-[10px] font-bold leading-none">
                            {unreadContactCount > 99 ? '99+' : unreadContactCount}
                          </span>
                        )}
                      </button>
                    )}
                    {!lockedToActivityGuild && (selectedGuildId || showBotAdmin) && (
                      <button
                        type="button"
                        role="menuitem"
                        onClick={() => {
                          closeBotAdmin();
                          setSelectedGuildId(null);
                          setProfileMenuOpen(false);
                        }}
                        className="w-full px-3.5 py-2 text-left text-xs text-[var(--pf-muted)] hover:text-[var(--pf-text)] hover:bg-[var(--pf-card-alt)] flex items-center gap-2 transition cursor-pointer"
                      >
                        <Server className="w-3.5 h-3.5" /> All Servers
                      </button>
                    )}
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setProfileMenuOpen(false);
                        setContactModalOpen(true);
                      }}
                      className="w-full px-3.5 py-2 text-left text-xs text-[var(--pf-muted)] hover:text-[var(--pf-text)] hover:bg-[var(--pf-card-alt)] flex items-center gap-2 transition cursor-pointer"
                    >
                      <Mail className="w-3.5 h-3.5" /> Contact Us
                    </button>
                    {!inActivity && (
                      <button
                        type="button"
                        role="menuitem"
                        onClick={handleLogout}
                        className="w-full px-3.5 py-2 text-left text-xs text-red-400 hover:bg-pf-loss/10 flex items-center gap-2 transition cursor-pointer"
                      >
                        <LogOut className="w-3.5 h-3.5" /> Log out
                      </button>
                    )}
                  </div>
                </div>
              )}
            </div>
          ) : inActivity ? null : canLogin ? (
            <a
              href="/auth/discord/login"
              className="hidden sm:inline-flex items-center gap-1.5 whitespace-nowrap rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition"
            >
              <LogIn className="w-4 h-4" /> Login with Discord
            </a>
          ) : (
            <button
              disabled
              className="hidden sm:inline-flex items-center gap-1.5 whitespace-nowrap rounded-md bg-primary-500/40 text-white/75 text-xs font-semibold px-3.5 py-2 cursor-not-allowed"
            >
              {backendStatus === 'loading' || backendStatus === 'unreachable' ? (
                <>
                  <Loader2 className="w-3.5 h-3.5 animate-spin" /> Connecting...
                </>
              ) : (
                <>
                  <LogIn className="w-4 h-4" /> Login Unavailable
                </>
              )}
            </button>
          )}
        </div>
      </header>

      {/* Main Content */}
      <div className="flex-1 flex max-w-[1280px] w-full mx-auto">
        {backendStatus === 'loading' && !auth && (inActivity || hadSessionHint) ? (
          <div className="flex-1 flex flex-col items-center justify-center gap-3 text-sm text-[var(--pf-muted)]">
            <Loader2 className="w-6 h-6 animate-spin text-primary-500" />
            <span>{inActivity ? 'Connecting to Discord...' : 'Loading console...'}</span>
          </div>
        ) : !auth?.authenticated && inActivity ? (
          <main className="flex-1 flex flex-col items-center justify-center px-4 py-8">
            <div className="pf-card w-full max-w-md p-6 text-center space-y-4">
              <img
                src="/logo.jpg"
                alt="PerfectOddsBot"
                className="w-16 h-16 rounded-full object-cover mx-auto ring-2 ring-primary-500/50"
              />
              <div className="space-y-1">
                <div className="pf-micro text-primary-400">Discord Activity</div>
                <h1 className="pf-display text-lg font-bold">
                  PerfectOdds<span className="text-primary-500">Bot</span>
                </h1>
                <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                  Authorize PerfectOddsBot in Discord to load your server&apos;s bets, watchlists, leaderboards, and cards.
                </p>
              </div>
              {activityAuthError && (
                <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-300">
                  {activityAuthError}
                </div>
              )}
              <button
                type="button"
                onClick={() => void checkSession(true)}
                disabled={retrying}
                className="w-full inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-sm font-semibold py-2.5 px-5 transition cursor-pointer disabled:opacity-50"
              >
                {retrying ? <Loader2 className="w-4 h-4 animate-spin" /> : <LogIn className="w-4 h-4" />}
                {retrying ? 'Authorizing...' : 'Retry Discord Sign-In'}
              </button>
            </div>
          </main>
        ) : !auth?.authenticated ? (
          <main className="flex-1 flex flex-col items-center justify-center px-4 sm:px-6 py-6 sm:py-16">
            <div className="w-full max-w-4xl space-y-6 sm:space-y-10">
              {/* Hero */}
              <div className="relative overflow-hidden pf-card p-5 sm:p-12 text-center">
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute -top-24 left-1/2 -translate-x-1/2 w-[420px] h-[220px] rounded-full bg-primary-500/15 blur-3xl"
                />

                <div className="relative flex flex-col items-center max-w-xl mx-auto space-y-4 sm:space-y-5">
                  <img
                    src="/logo.jpg"
                    alt="PerfectOddsBot Logo"
                    width={112}
                    height={112}
                    fetchPriority="high"
                    className="w-20 h-20 sm:w-28 sm:h-28 rounded-full object-cover shadow-xl ring-2 ring-primary-500/60"
                  />

                  <div className="space-y-2.5">
                    <div className="pf-micro text-primary-400">Discord Server Console</div>
                    <h1 className="pf-display text-[1.4rem] sm:text-4xl font-extrabold tracking-[0.09em] sm:tracking-[0.14em]">
                      PerfectOdds<span className="text-primary-500">Bot</span>
                    </h1>
                    <p className="text-sm sm:text-base text-[var(--pf-muted)] leading-relaxed">
                      Sign in with Discord to manage your server&apos;s bets, parlays, collectible cards,
                      Movie Club watchlists, wheel spins, and leaderboards from one dashboard.
                    </p>
                  </div>

                  {backendStatus === 'unreachable' && (
                    <div className="w-full rounded-lg bg-amber-100 dark:bg-pf-heat/15 border border-amber-400/70 dark:border-pf-heat/40 px-4 py-3 text-left text-xs sm:text-sm text-amber-900 dark:text-amber-300 flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-start gap-2.5 min-w-0">
                        <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-700 dark:text-amber-400" />
                        <div>
                          <div className="font-semibold">API server isn&apos;t reachable on :8080 yet</div>
                          <div className="text-xs text-amber-800/90 dark:text-amber-200/80 mt-0.5">
                            Waiting for the Go bot backend to start (check the Launch Bot terminal if it stays offline). Retrying automatically...
                          </div>
                        </div>
                      </div>
                      <button
                        onClick={() => void checkSession(true)}
                        disabled={retrying}
                        className="inline-flex items-center gap-1.5 rounded-md border border-amber-700/40 dark:border-amber-400/40 hover:border-amber-800 dark:hover:border-amber-300 px-3 py-1.5 text-xs font-semibold text-amber-900 dark:text-amber-200 transition cursor-pointer disabled:opacity-50"
                      >
                        <RefreshCw className={`w-3.5 h-3.5 ${retrying ? 'animate-spin' : ''}`} />
                        Retry
                      </button>
                    </div>
                  )}

                  {backendStatus === 'ready' && auth && !auth.oauthConfigured && (
                    <div className="w-full text-xs rounded-lg bg-amber-100 dark:bg-pf-heat/15 border border-amber-400/70 dark:border-pf-heat/40 p-3.5 text-amber-900 dark:text-amber-300">
                      Set <code>DISCORD_CLIENT_ID</code> and <code>DISCORD_CLIENT_SECRET</code> in your <code>.env</code> to enable Discord login.
                    </div>
                  )}

                  {authErrorParam === 'cancelled' && (
                    <div className="w-full text-xs rounded-lg bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-3 text-red-800 dark:text-red-300">
                      Discord sign-in was cancelled. Click below whenever you&apos;re ready to try again.
                    </div>
                  )}

                  <div className="pt-1 w-full sm:w-auto flex flex-col sm:flex-row items-center justify-center gap-2.5">
                    {canLogin ? (
                      <a
                        href="/auth/discord/login"
                        className="w-full sm:w-auto inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold py-3 px-7 shadow-lg shadow-primary-500/20 transition"
                      >
                        <LogIn className="w-4 h-4" /> Login with Discord
                      </a>
                    ) : (
                      <button
                        disabled
                        className="w-full sm:w-auto inline-flex items-center justify-center gap-2 rounded-md bg-primary-500/40 text-white/75 font-semibold py-3 px-7 cursor-not-allowed"
                      >
                        <Loader2 className="w-4 h-4 animate-spin" />
                        {backendStatus === 'unreachable' ? 'Waiting for API server...' : 'Discord Login Unavailable'}
                      </button>
                    )}
                    <a
                      href={BOT_INVITE_URL}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-sm font-semibold py-3 px-5 transition"
                    >
                      <Plus className="w-4 h-4 text-primary-500" /> Add to Discord
                    </a>
                  </div>

                  <LandingLiveStats enabled={backendStatus !== 'unreachable'} />
                </div>
              </div>

              {/* Feature Highlights */}
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
                {LANDING_FEATURES.map(({ icon: Icon, title, description }) => (
                  <div key={title} className="pf-card p-5 space-y-2.5">
                    <div className="w-9 h-9 rounded-lg bg-primary-500/15 border border-primary-500/30 text-primary-400 flex items-center justify-center">
                      <Icon className="w-4 h-4" />
                    </div>
                    <h2 className="font-semibold text-sm">{title}</h2>
                    <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{description}</p>
                  </div>
                ))}
              </div>

              {/* About PerfectOddsBot & How It Works */}
              <div className="pf-card p-5 sm:p-8 space-y-6">
                <div className="space-y-2 max-w-2xl">
                  <div className="pf-micro text-primary-500 dark:text-primary-400">About PerfectOddsBot</div>
                  <h2 className="text-lg sm:text-xl font-bold leading-snug">
                    Betting, card games, and Movie Club &mdash; all in one Discord bot.
                  </h2>
                  <p className="text-xs sm:text-sm text-[var(--pf-muted)] leading-relaxed">
                    PerfectOddsBot is a modular Discord bot paired with this web console designed to drive server engagement. Start with
                    Twitch-style Server Points, betting, and leaderboards, then toggle on the chaotic Collectible Card
                    Game, automated pro &amp; college sports lines (NFL, NBA, MLB, NHL, EPL, UFC, CFB &amp; CBB), or a full Movie Club with shared watchlists,
                    trailers, voting polls, and wheel spins whenever your server wants them.
                  </p>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
                  <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-1.5">
                    <div className="text-[11px] font-mono font-bold text-primary-500 dark:text-primary-400">01 &bull; INVITE</div>
                    <div className="text-sm font-semibold">Add to Your Server</div>
                    <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                      Install PerfectOddsBot in seconds and run <code>/config</code> or sign in here with Discord.
                    </p>
                  </div>
                  <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-1.5">
                    <div className="text-[11px] font-mono font-bold text-primary-500 dark:text-primary-400">02 &bull; CUSTOMIZE</div>
                    <div className="text-sm font-semibold">Pick Your Modules</div>
                    <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                      Tune chat point rewards, enable Card Game decks, or turn on Movie Club watchlists &amp; schedules.
                    </p>
                  </div>
                  <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-1.5">
                    <div className="text-[11px] font-mono font-bold text-primary-500 dark:text-primary-400">03 &bull; PLAY</div>
                    <div className="text-sm font-semibold">Discord + Web in Sync</div>
                    <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                      Place wagers, draw cards, rate movies, and track leaderboards seamlessly from Discord or the browser.
                    </p>
                  </div>
                </div>

                <div className="pt-4 border-t border-[var(--pf-border)] flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                  <p className="text-xs text-[var(--pf-muted)]">
                    Server Points &bull; Free to add &bull; Optional Discord App Store expansions
                  </p>
                  <div className="flex flex-wrap items-center gap-2.5 shrink-0">
                    <a
                      href={BOT_DISCOVERY_URL}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-xs font-semibold px-3.5 py-2 transition"
                    >
                      Discord App Directory <ExternalLink className="w-3.5 h-3.5" />
                    </a>
                    <a
                      href={BOT_INVITE_URL}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition"
                    >
                      <Plus className="w-3.5 h-3.5" /> Add to Discord Server
                    </a>
                  </div>
                </div>
              </div>

              {/* Frequently Asked Questions */}
              <section aria-labelledby="faq-heading" className="pf-card p-5 sm:p-8 space-y-5">
                <div className="space-y-1.5">
                  <div className="pf-micro text-primary-500 dark:text-primary-400">FAQ</div>
                  <h2 id="faq-heading" className="text-lg sm:text-xl font-bold leading-snug">
                    Frequently Asked Questions
                  </h2>
                </div>
                <dl className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  {LANDING_FAQS.map((item, idx) => (
                    <div
                      key={item.question}
                      className={`rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-1.5 ${
                        idx === LANDING_FAQS.length - 1 && LANDING_FAQS.length % 2 === 1 ? 'md:col-span-2' : ''
                      }`}
                    >
                      <dt className="text-sm font-semibold text-[var(--pf-text)]">{item.question}</dt>
                      <dd className="text-xs text-[var(--pf-muted)] leading-relaxed">{item.answer}</dd>
                    </div>
                  ))}
                </dl>
              </section>
            </div>
          </main>
        ) : isBotAdmin && showBotAdmin ? (
          <Suspense fallback={<LazyFallback label="Loading Bot Admin..." />}>
            <BotAdminPage onBack={closeBotAdmin} onUnreadCountChange={setUnreadContactCount} />
          </Suspense>
        ) : !selectedGuildId ? (
          <main className="flex-1 p-5 sm:p-8 space-y-5">
            {error && <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-4 py-2.5 text-sm text-red-800 dark:text-red-400">{error}</div>}
            <div>
              <div className="pf-micro text-primary-400">Your Servers</div>
              <h1 className="pf-display text-2xl font-bold mt-1">Select a Discord Server</h1>
              <p className="text-sm text-[var(--pf-muted)] mt-1">
                {inActivity && activityGuildId
                  ? 'PerfectOddsBot is not installed in the server you launched from yet. Pick one of your mutual servers below or add the bot to that server.'
                  : 'Showing mutual servers where PerfectOddsBot is installed.'}
              </p>
            </div>
            {guilds.length === 0 && (
              <div className="text-sm text-[var(--pf-muted)]">
                No mutual servers found yet. Invite PerfectOddsBot to your server below, then refresh this page.
              </div>
            )}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
              {guilds.map((g) => (
                <button
                  key={g.id}
                  onClick={() => {
                    setSelectedGuildId(g.id);
                    setTab('overview');
                  }}
                  className="pf-card p-4 text-left hover:border-primary-500 transition flex items-center gap-3.5 cursor-pointer"
                >
                  {g.iconUrl ? (
                    <img src={resolveImageUrl(g.iconUrl)} alt={g.name} className="w-12 h-12 rounded-lg object-cover shrink-0" />
                  ) : (
                    <div className="w-12 h-12 rounded-lg bg-tertiary-700 flex items-center justify-center font-bold text-white shrink-0">
                      {g.name.slice(0, 2).toUpperCase()}
                    </div>
                  )}
                  <div className="min-w-0">
                    <div className="font-semibold truncate">{g.name}</div>
                    <span
                      className={`inline-block mt-1 text-[10px] uppercase font-bold px-2 py-0.5 rounded ${
                        g.isOwner
                          ? 'bg-primary-500/20 text-primary-600 dark:text-primary-400'
                          : g.isAdmin
                          ? 'bg-secondary-500/20 text-secondary-600 dark:text-secondary-300'
                          : 'bg-tertiary-700 text-tertiary-200'
                      }`}
                    >
                      {g.isOwner ? 'Owner' : g.isAdmin ? 'Admin' : 'Member'}
                    </span>
                  </div>
                </button>
              ))}

              <a
                href={BOT_INVITE_URL}
                target="_blank"
                rel="noopener noreferrer"
                onClick={(e) => handleExternalLinkClick(e, BOT_INVITE_URL)}
                className="rounded-lg bg-primary-500 hover:bg-primary-600 text-white p-4 text-left shadow-md shadow-primary-500/20 transition flex items-center gap-3.5 cursor-pointer"
              >
                <div className="w-12 h-12 rounded-lg bg-white/15 border border-white/25 flex items-center justify-center shrink-0">
                  <Plus className="w-6 h-6" />
                </div>
                <div className="min-w-0 flex-1">
                  <div className="font-semibold flex items-center gap-1.5">
                    <span>Add Bot to Server</span>
                    <ExternalLink className="w-3.5 h-3.5 opacity-80 shrink-0" />
                  </div>
                  <div className="text-xs text-white/85 mt-0.5">
                    Invite PerfectOddsBot to a Discord server
                  </div>
                </div>
              </a>
            </div>
          </main>
        ) : (
          <>
            {/* Persistent 248px Left Nav Rail on wide screens (matching perfect-fantasy-app layout.navRailWidth) */}
            <aside className="hidden lg:flex w-[248px] shrink-0 border-r border-[var(--pf-border)] p-4 flex-col gap-5">
              {overview && (
                <div className="flex items-center gap-2.5 px-2">
                  {overview.guild.iconUrl ? (
                    <img src={resolveImageUrl(overview.guild.iconUrl)} alt={overview.guild.name} className="w-9 h-9 rounded-md" />
                  ) : (
                    <div className="w-9 h-9 rounded-md bg-tertiary-700 flex items-center justify-center text-xs font-bold text-white">
                      {overview.guild.name.slice(0, 2).toUpperCase()}
                    </div>
                  )}
                  <div className="min-w-0">
                    <div className="font-semibold text-sm truncate">{overview.guild.name}</div>
                    <div className="text-[11px] text-[var(--pf-muted)]">
                      {viewAsMember
                        ? 'Member (Preview)'
                        : overview.guild.isOwner
                        ? 'Owner'
                        : overview.guild.isAdmin
                        ? 'Admin'
                        : 'Member'}
                    </div>
                  </div>
                </div>
              )}

              {(['general', 'games', 'watchlist', 'admin', 'resources'] as const).map((grp) => {
                const grpItems = visibleNav.filter((n) => n.group === grp);
                if (grpItems.length === 0) return null;
                const grpLabel =
                  grp === 'general'
                    ? 'General'
                    : grp === 'games'
                    ? 'Sports & Games'
                    : grp === 'watchlist'
                    ? 'Movie Club'
                    : grp === 'admin'
                    ? 'Admin'
                    : 'Resources';
                return (
                  <div key={grp} className="space-y-1">
                    <div className="pf-micro text-[var(--pf-muted)] px-2 mb-1.5">
                      {grpLabel}
                    </div>
                    {grpItems.map((item) => (
                      <button
                        key={item.key}
                        onClick={() => setTab(item.key)}
                        className={`w-full flex items-center justify-between gap-2 px-3 py-2 rounded-md text-sm font-medium transition cursor-pointer ${
                          tab === item.key
                            ? 'bg-primary-500 text-white'
                            : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)] hover:bg-[var(--pf-card)]'
                        }`}
                      >
                        <span className="inline-flex items-center gap-2.5 min-w-0">
                          {item.icon}
                          <span className="truncate">{item.label}</span>
                        </span>
                        {item.key === 'settings' && unreviewedIntegrityAlertsCount > 0 && (
                          <span
                            className={`px-1.5 py-0.5 rounded-full text-[10px] font-bold font-mono shrink-0 ${
                              tab === item.key
                                ? 'bg-white/25 text-white'
                                : 'bg-red-500 text-white'
                            }`}
                          >
                            {unreviewedIntegrityAlertsCount}
                          </span>
                        )}
                      </button>
                    ))}
                  </div>
                );
              })}
            </aside>

            <main className="flex-1 min-w-0 p-4 sm:p-6 space-y-4 sm:space-y-5">
              {viewAsMember && isRealAdmin && (
                <div className="rounded-md bg-amber-100 dark:bg-pf-heat/15 border border-amber-400/70 dark:border-pf-heat/40 px-3.5 py-2 text-xs text-amber-900 dark:text-amber-300 flex items-center justify-between gap-3">
                  <span className="inline-flex items-center gap-2 min-w-0">
                    <Eye className="w-3.5 h-3.5 shrink-0" />
                    <span className="truncate">
                      <strong>Previewing as Member</strong>
                      <span className="hidden sm:inline"> — admin controls are hidden</span>
                    </span>
                  </span>
                  <button
                    type="button"
                    onClick={() => setViewAsMember(false)}
                    className="shrink-0 rounded border border-amber-700/40 dark:border-amber-500/40 hover:bg-amber-200/70 dark:hover:bg-amber-500/15 px-2.5 py-1 text-[11px] font-semibold transition cursor-pointer"
                  >
                    Exit Preview
                  </button>
                </div>
              )}

              {/* Mobile horizontal nav */}
              <div className="flex lg:hidden gap-1.5 overflow-x-auto no-scrollbar -mx-4 px-4 pb-1">
                {visibleNav.map((item) => (
                  <button
                    key={item.key}
                    onClick={() => setTab(item.key)}
                    className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-md text-xs font-semibold cursor-pointer ${
                      tab === item.key ? 'bg-primary-500 text-white' : 'pf-card text-[var(--pf-muted)]'
                    }`}
                  >
                    {item.icon}
                    {item.label}
                    {item.key === 'settings' && unreviewedIntegrityAlertsCount > 0 && (
                      <span
                        className={`px-1.5 py-0.5 rounded-full text-[10px] font-bold font-mono ${
                          tab === item.key ? 'bg-white/25 text-white' : 'bg-red-500 text-white'
                        }`}
                      >
                        {unreviewedIntegrityAlertsCount}
                      </span>
                    )}
                  </button>
                ))}
              </div>

              {!overview ? (
                error ? (
                  <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400 flex items-center justify-between gap-3">
                    <span>{error}</span>
                    <button
                      onClick={() => loadOverview(selectedGuildId)}
                      className="rounded border border-red-400/40 px-3 py-1 text-xs font-semibold hover:bg-red-500/10 cursor-pointer"
                    >
                      Retry
                    </button>
                  </div>
                ) : (
                  <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading server dashboard...</div>
                )
              ) : effectiveOverview ? (
                <Suspense fallback={<LazyFallback label="Loading tab..." />}>
                  <div key={selectedGuildId} className="space-y-5">
                    {tab === 'overview' && (
                      <OverviewTab
                        overview={effectiveOverview}
                        onRefresh={() => loadOverview(selectedGuildId)}
                        onNavigate={(targetTab) => setTab(targetTab)}
                      />
                    )}
                    {tab === 'watchlist' && effectiveOverview.guild.watchlistExpansion && (
                      <WatchlistTab
                        guildId={selectedGuildId}
                        isAdmin={effectiveIsAdmin}
                        currentUserId={auth.user?.id || ''}
                      />
                    )}
                    {tab === 'insights' && effectiveOverview.guild.watchlistExpansion && <InsightsTab guildId={selectedGuildId} />}
                    {tab === 'polls' && effectiveOverview.guild.watchlistExpansion && (
                      <PollsTab guildId={selectedGuildId} isAdmin={effectiveIsAdmin} />
                    )}
                    {tab === 'activity' && (
                      <ActivityTab
                        guildId={selectedGuildId}
                        watchlistExpansion={effectiveOverview.guild.watchlistExpansion}
                      />
                    )}
                    {tab === 'betting' && (
                      <BettingTab
                        guildId={selectedGuildId}
                        isAdmin={effectiveIsAdmin}
                        premiumEnabled={effectiveOverview.guild.premiumEnabled}
                        premiumStatus={effectiveOverview.guild.premiumStatus}
                        premiumTrialEndsAt={effectiveOverview.guild.premiumTrialEndsAt}
                        premiumTrialAvailable={effectiveOverview.guild.premiumTrialAvailable}
                        onPremiumUpdated={() => loadOverview(selectedGuildId)}
                        watchlistExpansion={effectiveOverview.guild.watchlistExpansion}
                        customBetsMode={effectiveOverview.guild.customBetsMode || 'admins'}
                        canCreateCustomBets={effectiveCanCreateCustomBets}
                        canManageAllCustomBets={effectiveCanManageAllCustomBets}
                        currentUserId={auth?.user?.id || ''}
                      />
                    )}
                    {tab === 'leaderboard' && <LeaderboardTab guildId={selectedGuildId} />}
                    {tab === 'cards' && effectiveOverview.guild.cardDrawingEnabled !== false && (
                      <CardsTab
                        guildId={selectedGuildId}
                        currentUserId={auth?.user?.id || ''}
                        onBalanceUpdated={() => loadOverview(selectedGuildId)}
                      />
                    )}
                    {tab === 'settings' && effectiveIsAdmin && (
                      <SettingsTab
                        guildId={selectedGuildId}
                        guildName={overview.guild.name}
                        onSettingsSaved={() => loadOverview(selectedGuildId)}
                      />
                    )}
                    {tab === 'bot-info' && (
                      <BotInfoTab overview={effectiveOverview} onOpenContact={() => setContactModalOpen(true)} />
                    )}
                  </div>
                </Suspense>
              ) : null}
            </main>
          </>
        )}
      </div>

      {/* Signature PerfectFall Crimson Footer (hidden in compact Discord Activity mode) */}
      {!inActivity && (
        <footer className="bg-secondary-500 text-white mt-auto">
          <div className="max-w-[1280px] mx-auto px-4 sm:px-6 py-4 sm:py-5 flex flex-wrap items-center justify-between gap-3 text-xs">
            <div className="pf-display font-bold tracking-widest text-primary-300">
              PERFECTFALL • PERFECTODDSBOT
            </div>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-white/85">
              <button
                type="button"
                onClick={() => setContactModalOpen(true)}
                className="inline-flex items-center gap-1.5 font-semibold text-white hover:text-primary-200 underline underline-offset-2 transition cursor-pointer"
              >
                <Mail className="w-3.5 h-3.5" /> Contact Us
              </button>
              <a
                href={`mailto:${SUPPORT_EMAIL}`}
                className="text-white/85 hover:text-white underline underline-offset-2 transition"
              >
                {SUPPORT_EMAIL}
              </a>
              <span className="text-white/75">
                &copy; {new Date().getFullYear()} PerfectFall. All rights reserved.
              </span>
            </div>
          </div>
        </footer>
      )}

      <ContactModal
        open={contactModalOpen}
        onClose={() => setContactModalOpen(false)}
        user={auth?.authenticated ? auth.user : undefined}
        guilds={guilds}
        defaultGuildId={selectedGuildId}
        defaultGuildName={overview?.guild.name}
      />
    </div>
  );
};

export const App: React.FC = () => {
  // Detect public share route: /share/<token>
  const shareMatch = window.location.pathname.match(/^\/share\/([^/]+)/);
  if (shareMatch) {
    return (
      <Suspense fallback={<div className="min-h-screen flex items-center justify-center"><LazyFallback label="Loading shared watchlist..." /></div>}>
        <PublicShareView token={shareMatch[1]} />
      </Suspense>
    );
  }
  return <ConsoleApp />;
};

export default App;
