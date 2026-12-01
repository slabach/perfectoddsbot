import React, { useCallback, useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  BarChart3,
  ChevronLeft,
  Coins,
  Film,
  LayoutDashboard,
  Loader2,
  LogIn,
  LogOut,
  Moon,
  RefreshCw,
  Settings,
  Sparkles,
  Sun,
  Trophy,
  Vote,
} from 'lucide-react';
import { apiFetch } from './api';
import { useTheme } from './theme';
import { AuthState, GuildOverview, MutualGuild } from './types';
import { PublicShareView } from './pages/PublicShareView';
import { OverviewTab } from './components/tabs/OverviewTab';
import { WatchlistTab } from './components/tabs/WatchlistTab';
import { InsightsTab } from './components/tabs/InsightsTab';
import { PollsTab } from './components/tabs/PollsTab';
import { ActivityTab } from './components/tabs/ActivityTab';
import { BettingTab } from './components/tabs/BettingTab';
import { LeaderboardTab } from './components/tabs/LeaderboardTab';
import { CardsTab } from './components/tabs/CardsTab';
import { SettingsTab } from './components/tabs/SettingsTab';

type TabKey =
  | 'overview'
  | 'watchlist'
  | 'insights'
  | 'polls'
  | 'activity'
  | 'betting'
  | 'leaderboard'
  | 'cards'
  | 'settings';

type BackendStatus = 'loading' | 'ready' | 'unreachable';

const LANDING_FEATURES = [
  {
    icon: Coins,
    title: 'Betting & Parlays',
    description: 'Create custom server wagers, track CFB & CBB odds, and resolve payouts automatically.',
  },
  {
    icon: Film,
    title: 'Watchlists & Wheel Spins',
    description: 'Curate shared movie & show lists, rate picks, and run fair weighted Movie Club spins.',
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

const ConsoleApp: React.FC = () => {
  const { mode, toggle } = useTheme();
  const [auth, setAuth] = useState<AuthState | null>(null);
  const [backendStatus, setBackendStatus] = useState<BackendStatus>('loading');
  const [retrying, setRetrying] = useState(false);
  const [guilds, setGuilds] = useState<MutualGuild[]>([]);
  const [selectedGuildId, setSelectedGuildId] = useState<string | null>(null);
  const [overview, setOverview] = useState<GuildOverview | null>(null);
  const [tab, setTab] = useState<TabKey>('overview');
  const [error, setError] = useState<string | null>(null);

  const authErrorParam = new URLSearchParams(window.location.search).get('auth_error');

  const checkSession = useCallback(async (manual = false) => {
    if (manual) setRetrying(true);
    try {
      const res = await apiFetch<AuthState>('/api/me');
      setAuth(res);
      setBackendStatus('ready');
      setError(null);
      if (res.authenticated) {
        try {
          const gRes = await apiFetch<{ guilds: MutualGuild[] }>('/api/guilds');
          setGuilds(gRes.guilds || []);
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
  }, []);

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
    if (!selectedGuildId) {
      setOverview(null);
      setError(null);
      return;
    }
    setOverview(null);
    loadOverview(selectedGuildId);
  }, [selectedGuildId]);

  useEffect(() => {
    if (
      overview &&
      !overview.guild.watchlistExpansion &&
      (tab === 'watchlist' || tab === 'insights' || tab === 'polls')
    ) {
      setTab('overview');
    }
  }, [overview, tab]);

  const handleLogout = async () => {
    try {
      await apiFetch('/auth/logout', { method: 'POST' });
    } catch {
      // Clear local session state even if network request fails
    } finally {
      setAuth({ authenticated: false, oauthConfigured: auth?.oauthConfigured ?? true });
      setGuilds([]);
      setSelectedGuildId(null);
      setOverview(null);
    }
  };

  const navItems: Array<{
    key: TabKey;
    label: string;
    group: 'watchlist' | 'bot' | 'admin';
    icon: React.ReactNode;
    adminOnly?: boolean;
    requiresWatchlist?: boolean;
  }> = [
    { key: 'overview', label: 'Overview', group: 'watchlist', icon: <LayoutDashboard className="w-4 h-4" /> },
    { key: 'watchlist', label: 'Watchlist', group: 'watchlist', icon: <Film className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'insights', label: 'Insights', group: 'watchlist', icon: <BarChart3 className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'polls', label: 'Polls & Spins', group: 'watchlist', icon: <Vote className="w-4 h-4" />, requiresWatchlist: true },
    { key: 'activity', label: 'Activity', group: 'watchlist', icon: <Activity className="w-4 h-4" /> },
    { key: 'betting', label: 'Betting', group: 'bot', icon: <Coins className="w-4 h-4" /> },
    { key: 'leaderboard', label: 'Leaderboards', group: 'bot', icon: <Trophy className="w-4 h-4" /> },
    { key: 'cards', label: 'Cards', group: 'bot', icon: <Sparkles className="w-4 h-4" /> },
    { key: 'settings', label: 'Settings', group: 'admin', icon: <Settings className="w-4 h-4" />, adminOnly: true },
  ];

  const watchlistOn = overview ? overview.guild.watchlistExpansion : true;
  const visibleNav = navItems.filter(
    (item) => (!item.adminOnly || overview?.guild.isAdmin) && (!item.requiresWatchlist || watchlistOn)
  );
  const canLogin = backendStatus === 'ready' && auth?.oauthConfigured !== false;

  return (
    <div className="min-h-screen flex flex-col">
      {/* Top Bar */}
      <header className="sticky top-0 z-30 h-16 border-b border-[var(--pf-border)] bg-[var(--pf-card)] px-4 sm:px-6 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <button
            onClick={() => setSelectedGuildId(null)}
            className="flex items-center gap-2.5 cursor-pointer"
          >
            <img
              src="/logo.jpg"
              alt="PerfectOddsBot"
              className="w-9 h-9 rounded-full object-cover ring-1 ring-primary-500/40"
            />
            <div className="text-left">
              <div className="pf-display font-bold text-sm leading-none">
                PerfectOdds<span className="text-primary-500">Bot</span>
              </div>
            </div>
          </button>

          {overview && (
            <div className="hidden md:flex items-center gap-2 pl-4 ml-2 border-l border-[var(--pf-border)] text-sm">
              <button
                onClick={() => setSelectedGuildId(null)}
                className="text-[var(--pf-muted)] hover:text-primary-400 inline-flex items-center gap-1 cursor-pointer"
              >
                <ChevronLeft className="w-4 h-4" /> Servers
              </button>
              <span className="text-[var(--pf-muted)]">/</span>
              <span className="font-semibold">{overview.guild.name}</span>
            </div>
          )}
        </div>

        <div className="flex items-center gap-2.5">
          <button
            onClick={toggle}
            className="p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition cursor-pointer"
            title="Toggle Light / Dark theme"
          >
            {mode === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </button>

          {auth?.authenticated && auth.user ? (
            <div className="flex items-center gap-2.5">
              <div className="flex items-center gap-2 pf-card px-2.5 py-1">
                {auth.user.avatarUrl && (
                  <img src={auth.user.avatarUrl} alt={auth.user.displayName} className="w-6 h-6 rounded-full" />
                )}
                <span className="text-xs font-medium hidden sm:inline">{auth.user.displayName}</span>
              </div>
              <button
                onClick={handleLogout}
                className="inline-flex items-center gap-1 text-xs text-[var(--pf-muted)] hover:text-red-400 cursor-pointer"
              >
                <LogOut className="w-4 h-4" /> <span className="hidden sm:inline">Log out</span>
              </button>
            </div>
          ) : canLogin ? (
            <a
              href="/auth/discord/login"
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition"
            >
              <LogIn className="w-4 h-4" /> Login with Discord
            </a>
          ) : (
            <button
              disabled
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500/40 text-white/75 text-xs font-semibold px-3.5 py-2 cursor-not-allowed"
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
        {backendStatus === 'loading' && !auth ? (
          <div className="flex-1 flex flex-col items-center justify-center gap-3 text-sm text-[var(--pf-muted)]">
            <Loader2 className="w-6 h-6 animate-spin text-primary-500" />
            <span>Loading console...</span>
          </div>
        ) : !auth?.authenticated ? (
          <main className="flex-1 flex flex-col items-center justify-center px-4 sm:px-6 py-12 sm:py-16">
            <div className="w-full max-w-4xl space-y-10">
              {/* Hero */}
              <div className="relative overflow-hidden pf-card p-8 sm:p-12 text-center">
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute -top-24 left-1/2 -translate-x-1/2 w-[420px] h-[220px] rounded-full bg-primary-500/15 blur-3xl"
                />

                <div className="relative flex flex-col items-center max-w-xl mx-auto space-y-5">
                  <img
                    src="/logo.jpg"
                    alt="PerfectOddsBot Logo"
                    className="w-24 h-24 sm:w-28 sm:h-28 rounded-full object-cover shadow-xl ring-2 ring-primary-500/60"
                  />

                  <div className="space-y-2.5">
                    <div className="pf-micro text-primary-400">Discord Server Console</div>
                    <h1 className="pf-display text-3xl sm:text-4xl font-extrabold tracking-wider">
                      PerfectOdds<span className="text-primary-500">Bot</span>
                    </h1>
                    <p className="text-sm sm:text-base text-[var(--pf-muted)] leading-relaxed">
                      Sign in with Discord to manage your server&apos;s bets, parlays, collectible cards,
                      Movie Club watchlists, wheel spins, and leaderboards from one dashboard.
                    </p>
                  </div>

                  {backendStatus === 'unreachable' && (
                    <div className="w-full rounded-lg bg-pf-heat/15 border border-pf-heat/40 px-4 py-3 text-left text-xs sm:text-sm text-amber-300 flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-start gap-2.5 min-w-0">
                        <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-400" />
                        <div>
                          <div className="font-semibold">API server isn&apos;t reachable on :8080 yet</div>
                          <div className="text-xs text-amber-200/80 mt-0.5">
                            Waiting for the Go bot backend to start (check the Launch Bot terminal if it stays offline). Retrying automatically...
                          </div>
                        </div>
                      </div>
                      <button
                        onClick={() => void checkSession(true)}
                        disabled={retrying}
                        className="inline-flex items-center gap-1.5 rounded-md border border-amber-400/40 hover:border-amber-300 px-3 py-1.5 text-xs font-semibold text-amber-200 transition cursor-pointer disabled:opacity-50"
                      >
                        <RefreshCw className={`w-3.5 h-3.5 ${retrying ? 'animate-spin' : ''}`} />
                        Retry
                      </button>
                    </div>
                  )}

                  {backendStatus === 'ready' && auth && !auth.oauthConfigured && (
                    <div className="w-full text-xs rounded-lg bg-pf-heat/15 border border-pf-heat/40 p-3.5 text-amber-300">
                      Set <code>DISCORD_CLIENT_ID</code> and <code>DISCORD_CLIENT_SECRET</code> in your <code>.env</code> to enable Discord login.
                    </div>
                  )}

                  {authErrorParam === 'cancelled' && (
                    <div className="w-full text-xs rounded-lg bg-pf-loss/15 border border-pf-loss/40 p-3 text-red-300">
                      Discord sign-in was cancelled. Click below whenever you&apos;re ready to try again.
                    </div>
                  )}

                  <div className="pt-1 w-full sm:w-auto">
                    {canLogin ? (
                      <a
                        href="/auth/discord/login"
                        className="w-full sm:w-auto inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold py-3 px-7 shadow-lg shadow-primary-500/20 transition"
                      >
                        <LogIn className="w-4 h-4" /> Continue with Discord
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
                  </div>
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
            </div>
          </main>
        ) : !selectedGuildId ? (
          <main className="flex-1 p-5 sm:p-8 space-y-5">
            {error && <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 px-4 py-2.5 text-sm text-red-400">{error}</div>}
            <div>
              <div className="pf-micro text-primary-400">Your Servers</div>
              <h1 className="pf-display text-2xl font-bold mt-1">Select a Discord Server</h1>
              <p className="text-sm text-[var(--pf-muted)] mt-1">
                Showing mutual servers where PerfectOddsBot is installed.
              </p>
            </div>
            {guilds.length === 0 ? (
              <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">
                No mutual servers found yet. Invite PerfectOddsBot to your server and refresh.
              </div>
            ) : (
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
                      <img src={g.iconUrl} alt={g.name} className="w-12 h-12 rounded-lg object-cover shrink-0" />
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
                            ? 'bg-primary-500/20 text-primary-400'
                            : g.isAdmin
                            ? 'bg-secondary-500/20 text-secondary-300'
                            : 'bg-tertiary-700 text-tertiary-200'
                        }`}
                      >
                        {g.isOwner ? 'Owner' : g.isAdmin ? 'Admin' : 'Member'}
                      </span>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </main>
        ) : (
          <>
            {/* Persistent 248px Left Nav Rail on wide screens (matching perfect-fantasy-app layout.navRailWidth) */}
            <aside className="hidden lg:flex w-[248px] shrink-0 border-r border-[var(--pf-border)] p-4 flex-col gap-5">
              {overview && (
                <div className="flex items-center gap-2.5 px-2">
                  {overview.guild.iconUrl ? (
                    <img src={overview.guild.iconUrl} alt={overview.guild.name} className="w-9 h-9 rounded-md" />
                  ) : (
                    <div className="w-9 h-9 rounded-md bg-tertiary-700 flex items-center justify-center text-xs font-bold text-white">
                      {overview.guild.name.slice(0, 2).toUpperCase()}
                    </div>
                  )}
                  <div className="min-w-0">
                    <div className="font-semibold text-sm truncate">{overview.guild.name}</div>
                    <div className="text-[11px] text-[var(--pf-muted)]">
                      {overview.guild.isOwner ? 'Owner' : overview.guild.isAdmin ? 'Admin' : 'Member'}
                    </div>
                  </div>
                </div>
              )}

              {(['watchlist', 'bot', 'admin'] as const).map((grp) => {
                const grpItems = visibleNav.filter((n) => n.group === grp);
                if (grpItems.length === 0) return null;
                return (
                  <div key={grp} className="space-y-1">
                    <div className="pf-micro text-[var(--pf-muted)] px-2 mb-1.5">
                      {grp === 'watchlist' ? 'Watchlist' : grp === 'bot' ? 'PerfectOddsBot' : 'Admin'}
                    </div>
                    {grpItems.map((item) => (
                      <button
                        key={item.key}
                        onClick={() => setTab(item.key)}
                        className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-md text-sm font-medium transition cursor-pointer ${
                          tab === item.key
                            ? 'bg-primary-500 text-white'
                            : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)] hover:bg-[var(--pf-card)]'
                        }`}
                      >
                        {item.icon}
                        {item.label}
                      </button>
                    ))}
                  </div>
                );
              })}
            </aside>

            <main className="flex-1 min-w-0 p-4 sm:p-6 space-y-5">
              {/* Mobile horizontal nav */}
              <div className="flex lg:hidden gap-1.5 overflow-x-auto pb-1">
                {visibleNav.map((item) => (
                  <button
                    key={item.key}
                    onClick={() => setTab(item.key)}
                    className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-xs font-semibold cursor-pointer ${
                      tab === item.key ? 'bg-primary-500 text-white' : 'pf-card text-[var(--pf-muted)]'
                    }`}
                  >
                    {item.icon}
                    {item.label}
                  </button>
                ))}
              </div>

              {!overview ? (
                error ? (
                  <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 p-4 text-sm text-red-400 flex items-center justify-between gap-3">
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
              ) : (
                <div key={selectedGuildId} className="space-y-5">
                  {tab === 'overview' && (
                    <OverviewTab
                      overview={overview}
                      onRefresh={() => loadOverview(selectedGuildId)}
                      onJumpSettings={() => setTab('settings')}
                    />
                  )}
                  {tab === 'watchlist' && overview.guild.watchlistExpansion && (
                    <WatchlistTab
                      guildId={selectedGuildId}
                      isAdmin={overview.guild.isAdmin}
                      currentUserId={auth.user?.id || ''}
                    />
                  )}
                  {tab === 'insights' && overview.guild.watchlistExpansion && <InsightsTab guildId={selectedGuildId} />}
                  {tab === 'polls' && overview.guild.watchlistExpansion && (
                    <PollsTab guildId={selectedGuildId} isAdmin={overview.guild.isAdmin} />
                  )}
                  {tab === 'activity' && <ActivityTab guildId={selectedGuildId} />}
                  {tab === 'betting' && (
                    <BettingTab
                      guildId={selectedGuildId}
                      isAdmin={overview.guild.isAdmin}
                      premiumEnabled={overview.guild.premiumEnabled}
                      watchlistExpansion={overview.guild.watchlistExpansion}
                    />
                  )}
                  {tab === 'leaderboard' && <LeaderboardTab guildId={selectedGuildId} />}
                  {tab === 'cards' && <CardsTab guildId={selectedGuildId} />}
                  {tab === 'settings' && overview.guild.isAdmin && (
                    <SettingsTab
                      guildId={selectedGuildId}
                      onSettingsSaved={() => loadOverview(selectedGuildId)}
                    />
                  )}
                </div>
              )}
            </main>
          </>
        )}
      </div>

      {/* Signature PerfectFall Crimson Footer */}
      <footer className="bg-secondary-500 text-white mt-auto">
        <div className="max-w-[1280px] mx-auto px-6 py-5 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="pf-display font-bold tracking-widest text-primary-300">
            PERFECTFALL • PERFECTODDSBOT
          </div>
          <div className="text-white/80">
            &copy; {new Date().getFullYear()} PerfectFall — Watchlists, Movie Club, Card games & Discord Betting for your server. All rights reserved.
          </div>
        </div>
      </footer>
    </div>
  );
};

export const App: React.FC = () => {
  // Detect public share route: /share/<token>
  const shareMatch = window.location.pathname.match(/^\/share\/([^/]+)/);
  if (shareMatch) {
    return <PublicShareView token={shareMatch[1]} />;
  }
  return <ConsoleApp />;
};

export default App;
