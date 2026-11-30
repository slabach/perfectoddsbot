import React, { useEffect, useState } from 'react';
import {
  Activity,
  BarChart3,
  ChevronLeft,
  Coins,
  Film,
  LayoutDashboard,
  LogIn,
  LogOut,
  Moon,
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

export const App: React.FC = () => {
  const { mode, toggle } = useTheme();
  const [auth, setAuth] = useState<AuthState | null>(null);
  const [guilds, setGuilds] = useState<MutualGuild[]>([]);
  const [selectedGuildId, setSelectedGuildId] = useState<string | null>(null);
  const [overview, setOverview] = useState<GuildOverview | null>(null);
  const [tab, setTab] = useState<TabKey>('overview');
  const [error, setError] = useState<string | null>(null);

  // Detect public share route: /share/<token>
  const shareMatch = window.location.pathname.match(/^\/share\/([^/]+)/);
  if (shareMatch) {
    return <PublicShareView token={shareMatch[1]} />;
  }

  useEffect(() => {
    apiFetch<AuthState>('/api/me')
      .then((res) => {
        setAuth(res);
        if (res.authenticated) {
          return apiFetch<{ guilds: MutualGuild[] }>('/api/guilds').then((gRes) => {
            setGuilds(gRes.guilds || []);
          });
        }
      })
      .catch((e) => setError(e.message));
  }, []);

  const loadOverview = (guildId: string) => {
    apiFetch<GuildOverview>(`/api/guilds/${guildId}/overview`)
      .then(setOverview)
      .catch((e) => setError(e.message));
  };

  useEffect(() => {
    if (!selectedGuildId) {
      setOverview(null);
      return;
    }
    loadOverview(selectedGuildId);
  }, [selectedGuildId]);

  const handleLogout = async () => {
    await apiFetch('/auth/logout', { method: 'POST' });
    setAuth({ authenticated: false, oauthConfigured: auth?.oauthConfigured ?? true });
    setGuilds([]);
    setSelectedGuildId(null);
    setOverview(null);
  };

  const navItems: Array<{ key: TabKey; label: string; group: 'watchlist' | 'bot' | 'admin'; icon: React.ReactNode; adminOnly?: boolean }> = [
    { key: 'overview', label: 'Overview', group: 'watchlist', icon: <LayoutDashboard className="w-4 h-4" /> },
    { key: 'watchlist', label: 'Watchlist', group: 'watchlist', icon: <Film className="w-4 h-4" /> },
    { key: 'insights', label: 'Insights', group: 'watchlist', icon: <BarChart3 className="w-4 h-4" /> },
    { key: 'polls', label: 'Polls & Spins', group: 'watchlist', icon: <Vote className="w-4 h-4" /> },
    { key: 'activity', label: 'Activity', group: 'watchlist', icon: <Activity className="w-4 h-4" /> },
    { key: 'betting', label: 'Betting', group: 'bot', icon: <Coins className="w-4 h-4" /> },
    { key: 'leaderboard', label: 'Leaderboards', group: 'bot', icon: <Trophy className="w-4 h-4" /> },
    { key: 'cards', label: 'Cards', group: 'bot', icon: <Sparkles className="w-4 h-4" /> },
    { key: 'settings', label: 'Settings', group: 'admin', icon: <Settings className="w-4 h-4" />, adminOnly: true },
  ];

  const visibleNav = navItems.filter((item) => !item.adminOnly || overview?.guild.isAdmin);

  return (
    <div className="min-h-screen flex flex-col">
      {/* Top PerfectFall Bar */}
      <header className="sticky top-0 z-30 h-16 border-b border-[var(--pf-border)] bg-[var(--pf-card)] px-4 sm:px-6 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <button
            onClick={() => setSelectedGuildId(null)}
            className="flex items-center gap-2.5 cursor-pointer"
          >
            <div className="w-8 h-8 rounded bg-primary-500 flex items-center justify-center font-extrabold text-white pf-display text-sm">
              PF
            </div>
            <div className="text-left">
              <div className="pf-display font-bold text-sm leading-none">
                Perfect<span className="text-primary-500">Odds</span>Bot
              </div>
              <div className="text-[11px] text-[var(--pf-muted)]">Unified Server Console</div>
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
          ) : (
            <a
              href="/auth/discord/login"
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition"
            >
              <LogIn className="w-4 h-4" /> Login with Discord
            </a>
          )}
        </div>
      </header>

      {/* Main Content */}
      <div className="flex-1 flex max-w-[1280px] w-full mx-auto">
        {!auth ? (
          <div className="flex-1 flex items-center justify-center text-sm text-[var(--pf-muted)]">
            Loading console...
          </div>
        ) : !auth.authenticated ? (
          <div className="flex-1 flex items-center justify-center p-6">
            <div className="pf-card max-w-md w-full p-8 text-center space-y-5">
              <div className="w-14 h-14 rounded-xl bg-primary-500/15 border border-primary-500/40 text-primary-500 mx-auto flex items-center justify-center pf-display text-xl font-bold">
                PF
              </div>
              <div>
                <h1 className="pf-display text-2xl font-bold">PerfectOddsBot Console</h1>
                <p className="text-sm text-[var(--pf-muted)] mt-2 leading-relaxed">
                  Sign in with Discord to manage server watchlists, run fair Movie Club wheel spins, track ratings &
                  insights, vote in polls, and place bets.
                </p>
              </div>
              {!auth.oauthConfigured && (
                <div className="text-xs rounded bg-pf-heat/15 border border-pf-heat/40 p-3 text-yellow-400">
                  Set <code>DISCORD_CLIENT_ID</code> and <code>DISCORD_CLIENT_SECRET</code> in your environment to enable Discord login.
                </div>
              )}
              <a
                href="/auth/discord/login"
                className="w-full inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold py-2.5 px-5 transition"
              >
                <LogIn className="w-4 h-4" /> Continue with Discord
              </a>
            </div>
          </div>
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
                <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading server dashboard...</div>
              ) : (
                <>
                  {tab === 'overview' && (
                    <OverviewTab
                      overview={overview}
                      onRefresh={() => loadOverview(selectedGuildId)}
                      onJumpSettings={() => setTab('settings')}
                    />
                  )}
                  {tab === 'watchlist' && (
                    <WatchlistTab
                      guildId={selectedGuildId}
                      isAdmin={overview.guild.isAdmin}
                      currentUserId={auth.user?.id || ''}
                    />
                  )}
                  {tab === 'insights' && <InsightsTab guildId={selectedGuildId} />}
                  {tab === 'polls' && <PollsTab guildId={selectedGuildId} isAdmin={overview.guild.isAdmin} />}
                  {tab === 'activity' && <ActivityTab guildId={selectedGuildId} />}
                  {tab === 'betting' && <BettingTab guildId={selectedGuildId} isAdmin={overview.guild.isAdmin} />}
                  {tab === 'leaderboard' && <LeaderboardTab guildId={selectedGuildId} />}
                  {tab === 'cards' && <CardsTab guildId={selectedGuildId} />}
                  {tab === 'settings' && overview.guild.isAdmin && <SettingsTab guildId={selectedGuildId} />}
                </>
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
            &copy; {new Date().getFullYear()} PerfectFall — Fair Watchlists, Movie Club Spins & Odds
          </div>
        </div>
      </footer>
    </div>
  );
};

export default App;
