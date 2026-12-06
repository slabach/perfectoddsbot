import React, { useMemo, useState } from 'react';
import {
  Check,
  Clock,
  Coins,
  Copy,
  ExternalLink,
  Film,
  Mail,
  Plus,
  Search,
  Shield,
  Sparkles,
  Terminal,
  Trophy,
} from 'lucide-react';
import { handleExternalLinkClick } from '../../discordActivity';
import { GuildOverview } from '../../types';
import { SUPPORT_EMAIL } from '../ContactModal';

interface Props {
  overview: GuildOverview;
  onOpenContact?: () => void;
}

type CommandCategory = 'betting' | 'cards' | 'watchlist' | 'admin';

interface SlashCommandDoc {
  command: string;
  description: string;
  category: CommandCategory;
  adminOnly?: boolean;
  premium?: boolean;
  ephemeral?: boolean;
}

interface ScheduleDoc {
  cadence: string;
  title: string;
  description: string;
  module: 'premium' | 'cards' | 'watchlist';
  season?: string;
}

const BOT_INVITE_URL = 'https://discord.com/oauth2/authorize?client_id=1277792972418711632';
const BOT_DISCOVERY_URL = 'https://discord.com/discovery/applications/1277792972418711632';

const SLASH_COMMANDS: SlashCommandDoc[] = [
  // General & Betting
  {
    command: '/help',
    description: 'Show all available commands and descriptions in Discord.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/config',
    description: 'Open the PerfectOddsBot web portal to manage server settings, watchlists, and bets.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/my-points',
    description: 'Display your current Server Points balance.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/my-stats',
    description: 'Show your betting record and win/loss statistics.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/leaderboard',
    description: 'Display the top members on this server ranked by points.',
    category: 'betting',
  },
  {
    command: '/my-bets',
    description: 'View your active, unresolved wagers.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/my-parlays',
    description: 'View your open multi-leg parlays.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/create-parlay',
    description: 'Combine multiple open bets into a single parlay with multiplied odds.',
    category: 'betting',
  },
  // Premium All-Sports
  {
    command: '/sports-bet',
    description: 'Post a live spread or moneyline bet for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB to your server.',
    category: 'betting',
    premium: true,
  },
  {
    command: '/sports-lines',
    description: 'List upcoming matchups and live sportsbook lines for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB.',
    category: 'betting',
    premium: true,
    ephemeral: true,
  },
  {
    command: '/list-cfb-games',
    description: 'List this week’s College Football games and live spreads/moneylines (legacy alias).',
    category: 'betting',
    premium: true,
    ephemeral: true,
  },
  {
    command: '/list-cbb-games',
    description: 'List currently open College Basketball games and lines (legacy alias).',
    category: 'betting',
    premium: true,
    ephemeral: true,
  },
  {
    command: '/create-cfb-bet',
    description: 'Post a College Football spread or moneyline bet to your server (legacy alias).',
    category: 'betting',
    premium: true,
  },
  {
    command: '/create-cbb-bet',
    description: 'Post a College Basketball spread or moneyline bet to your server (legacy alias).',
    category: 'betting',
    premium: true,
  },
  // Card Game
  {
    command: '/draw-card',
    description: 'Draw a random card from the deck (cost scales per cycle and feeds the Server Pool).',
    category: 'cards',
  },
  {
    command: '/store',
    description: 'Purchase specific cards directly from the server card store.',
    category: 'cards',
    ephemeral: true,
  },
  {
    command: '/my-inventory',
    description: 'View the automatic and playable cards currently in your hand.',
    category: 'cards',
    ephemeral: true,
  },
  {
    command: '/play-card',
    description: 'Activate a playable card from your inventory (e.g. STOP THE STEAL).',
    category: 'cards',
    ephemeral: true,
  },
  {
    command: '/recap',
    description: 'Review your recent card draw and play history.',
    category: 'cards',
    ephemeral: true,
  },
  // Movie Club / Watchlist
  {
    command: '/watchlist view',
    description: 'Browse and filter server watchlists or your cross-server personal watchlist.',
    category: 'watchlist',
    ephemeral: true,
  },
  {
    command: '/watchlist add',
    description: 'Add a movie or TV show by title search or IMDb link with posters, trailers & streaming info.',
    category: 'watchlist',
  },
  {
    command: '/watchlist remove',
    description: 'Remove your own watchlist pick (admins can remove any pick).',
    category: 'watchlist',
    ephemeral: true,
  },
  {
    command: '/watchlist rate',
    description: 'Rate a title from 1.0 to 10.0 with an optional mini-review.',
    category: 'watchlist',
    ephemeral: true,
  },
  {
    command: '/watchlist spin',
    description: 'Run a fair weighted wheel spin to pick the next title (personal lists for all; server lists for admins).',
    category: 'watchlist',
  },
  {
    command: '/watchlist poll',
    description: 'Start an interactive multi-title voting poll or quick interest check.',
    category: 'watchlist',
    adminOnly: true,
  },
  // Admin Controls
  {
    command: '/create-bet',
    description: 'Create a custom bet with two options, American odds, and an optional auto-lock timer (e.g. 30m, 2d, 1w, up to 90d). Admin-only by default; configurable in Server Settings.',
    category: 'betting',
  },
  {
    command: '/give-points',
    description: 'Award or adjust points for a specific member.',
    category: 'admin',
    adminOnly: true,
  },
  {
    command: '/reset-points',
    description: 'Reset every member’s balance to a default starting value.',
    category: 'admin',
    adminOnly: true,
  },
  {
    command: '/set-betting-channel',
    description: 'Set the main Discord channel where automated bet posts and payouts are sent.',
    category: 'admin',
    adminOnly: true,
    ephemeral: true,
  },
  {
    command: '/set-points-per-message',
    description: 'Set how many Server Points members earn for each message they send.',
    category: 'admin',
    adminOnly: true,
    ephemeral: true,
  },
  {
    command: '/toggle-card-drawing',
    description: 'Turn the collectible card game on or off for this server.',
    category: 'admin',
    adminOnly: true,
    ephemeral: true,
  },
  {
    command: '/subscribe-to-team',
    description: 'Manage server auto-bet subscriptions (up to 2 teams per sport across NFL, NBA, MLB, NHL, EPL & College, plus UFC Main Events).',
    category: 'admin',
    adminOnly: true,
    premium: true,
    ephemeral: true,
  },
];

const SCHEDULED_JOBS: ScheduleDoc[] = [
  {
    cadence: 'Every 5 minutes',
    season: 'Year-Round',
    title: 'Auto-Lock All Sports Bets',
    description: 'Checks start times (and live UFC bout states) and automatically locks open NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB bets.',
    module: 'premium',
  },
  {
    cadence: 'Every 30 minutes',
    season: 'Year-Round',
    title: 'Auto-Resolve Sports Payouts & Pushes',
    description: 'Checks final scores/winners across all 8 sports, distributes straight & parlay payouts, and refunds postponed/tied/drawn matchups.',
    module: 'premium',
  },
  {
    cadence: 'Daily at 9:00 AM ET',
    season: 'Aug – Feb (CFB/NFL) • Aug – May (EPL) • Year-Round (UFC)',
    title: 'Weekly Line Refresh & Subscribed Matchups',
    description: 'Refreshes open CFB, NFL, EPL & UFC lines and posts upcoming games/Main Events for subscribed teams and UFC cards.',
    module: 'premium',
  },
  {
    cadence: 'Every hour',
    season: 'In-Season (NBA/NHL Oct–Jun, MLB Mar–Nov, CBB Oct–May)',
    title: 'Daily Pro & College Subscribed Matchups',
    description: 'Checks upcoming games starting within 24 hours and auto-posts spread bets for your subscribed teams.',
    module: 'premium',
  },
  {
    cadence: 'Every hour',
    title: 'Card Maintenance & Deck Refresh',
    description: 'Collects matured Loan Shark debts, expires Vampire/timed inventory cards, runs Leech & Hanged Man checks, refreshes the deck, and prunes old history.',
    module: 'cards',
  },
  {
    cadence: 'Every minute',
    title: 'Movie Club Spins, Polls & Rating O/U Cutoffs',
    description: 'Triggers scheduled weekly/monthly Watchlist wheel spins, closes expired polls, and locks Rating Over/Under bets at their cutoff time.',
    module: 'watchlist',
  },
];

function formatNum(val: number): string {
  if (!Number.isFinite(val)) return '0';
  return Number.isInteger(val) ? val.toLocaleString() : val.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

export const BotInfoTab: React.FC<Props> = ({ overview, onOpenContact }) => {
  const { guild } = overview;
  const isAdmin = Boolean(guild.isAdmin);
  const premiumOn = Boolean(guild.premiumEnabled);
  const cardsOn = guild.cardDrawingEnabled !== false;
  const watchlistOn = Boolean(guild.watchlistExpansion);

  const [query, setQuery] = useState('');
  const [selectedCategory, setSelectedCategory] = useState<'all' | CommandCategory>('all');
  const [copiedEmail, setCopiedEmail] = useState(false);

  const handleCopyEmail = async () => {
    try {
      await navigator.clipboard.writeText(SUPPORT_EMAIL);
      setCopiedEmail(true);
      window.setTimeout(() => setCopiedEmail(false), 2000);
    } catch {
      // Ignore clipboard failures
    }
  };

  const activeDecks = [
    guild.tarotExpansion ? 'Tarot' : null,
    guild.collegiateExpansion ? 'Collegiate' : null,
    guild.syndicateExpansion ? 'Syndicate' : null,
  ].filter(Boolean) as string[];

  const availableCommands = useMemo(() => {
    return SLASH_COMMANDS.filter((c) => {
      if (c.premium && !premiumOn) return false;
      if (c.category === 'cards' && !cardsOn) return false;
      if (c.category === 'watchlist' && !watchlistOn) return false;
      if (c.adminOnly && !isAdmin) return false;
      return true;
    });
  }, [premiumOn, cardsOn, watchlistOn, isAdmin]);

  const categoryTabs = useMemo(() => {
    const tabs: Array<{ key: 'all' | CommandCategory; label: string }> = [{ key: 'all', label: 'All' }];
    tabs.push({ key: 'betting', label: 'Betting' });
    if (cardsOn) tabs.push({ key: 'cards', label: 'Cards' });
    if (watchlistOn) tabs.push({ key: 'watchlist', label: 'Movie Club' });
    if (isAdmin) tabs.push({ key: 'admin', label: 'Admin' });
    return tabs;
  }, [cardsOn, watchlistOn, isAdmin]);

  const effectiveCategory = categoryTabs.some((t) => t.key === selectedCategory) ? selectedCategory : 'all';

  const filteredCommands = useMemo(() => {
    const q = query.trim().toLowerCase();
    return availableCommands.filter((c) => {
      if (effectiveCategory !== 'all' && c.category !== effectiveCategory) return false;
      if (!q) return true;
      return c.command.toLowerCase().includes(q) || c.description.toLowerCase().includes(q);
    });
  }, [availableCommands, effectiveCategory, query]);

  const activeSchedules = useMemo(() => {
    return SCHEDULED_JOBS.filter((j) => {
      if (j.module === 'premium') return premiumOn;
      if (j.module === 'cards') return cardsOn;
      if (j.module === 'watchlist') return watchlistOn;
      return true;
    });
  }, [premiumOn, cardsOn, watchlistOn]);

  const startingPoints = guild.startingPoints && guild.startingPoints > 0 ? guild.startingPoints : 1000;
  const pointsPerMessage = guild.pointsPerMessage ?? 0.5;
  const cardDrawCost = guild.cardDrawCost && guild.cardDrawCost > 0 ? guild.cardDrawCost : 10;
  const cardDrawCooldown = guild.cardDrawCooldownMinutes && guild.cardDrawCooldownMinutes > 0 ? guild.cardDrawCooldownMinutes : 60;

  return (
    <div className="space-y-5">
      {/* Header & Active Modules Card */}
      <div className="pf-card p-5 space-y-4">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
          <div className="flex items-start gap-3.5 min-w-0">
            <img
              src="/logo.jpg"
              alt="PerfectOddsBot"
              className="w-12 h-12 rounded-xl object-cover ring-1 ring-primary-500/40 shrink-0"
            />
            <div className="min-w-0">
              <div className="pf-micro text-primary-500 dark:text-primary-400">Bot Reference &amp; Guide</div>
              <h2 className="pf-display text-lg font-bold mt-0.5">PerfectOddsBot</h2>
              <p className="text-xs sm:text-sm text-[var(--pf-muted)] mt-1 leading-relaxed">
                Server Points betting, collectible card games, and Movie Club watchlists—tailored below to what&apos;s
                active in <strong className="text-[var(--pf-text)] font-semibold">{guild.name}</strong>.
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 shrink-0">
            <a
              href={BOT_DISCOVERY_URL}
              target="_blank"
              rel="noopener noreferrer"
              onClick={(e) => handleExternalLinkClick(e, BOT_DISCOVERY_URL)}
              className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-xs font-semibold px-3 py-2 transition"
            >
              Discord App Directory <ExternalLink className="w-3.5 h-3.5" />
            </a>
          </div>
        </div>

        {/* Active Modules Strip */}
        <div className="pt-3 border-t border-[var(--pf-border)] flex flex-wrap items-center gap-2 text-xs">
          <span className="pf-micro text-[var(--pf-muted)] mr-1">Active here:</span>
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
            <Coins className="w-3 h-3" /> Betting &amp; Parlays
          </span>
          {cardsOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Sparkles className="w-3 h-3" /> Cards
              {activeDecks.length > 0 ? ` (${activeDecks.join(', ')})` : ''}
            </span>
          )}
          {watchlistOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Film className="w-3 h-3" /> Movie Club
            </span>
          )}
          {premiumOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-primary-500/15 text-primary-600 dark:text-primary-400 font-semibold">
              <Trophy className="w-3 h-3" /> Premium Sports
              {guild.subscribedTeam ? ` • ${guild.subscribedTeam}` : ''}
            </span>
          )}
        </div>
      </div>

      {/* Live Server Economy Rules (Read-Only for All Members) */}
      <div className="pf-card p-5 space-y-3.5">
        <div>
          <div className="pf-micro text-[var(--pf-muted)]">Server Economy &amp; Rules</div>
          <h3 className="text-sm font-semibold mt-0.5">Live settings for {guild.name}</h3>
        </div>

        <div className={`grid grid-cols-1 sm:grid-cols-2 ${cardsOn ? 'lg:grid-cols-4' : ''} gap-3`}>
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
            <div className="text-[11px] text-[var(--pf-muted)]">Starting Balance</div>
            <div className="text-base font-bold font-mono mt-0.5">{formatNum(startingPoints)} pts</div>
            <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">Given to new members automatically</div>
          </div>

          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
            <div className="text-[11px] text-[var(--pf-muted)]">Chat Message Reward</div>
            <div className="text-base font-bold font-mono mt-0.5">+{formatNum(pointsPerMessage)} pts</div>
            <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">Earned per message sent in server</div>
          </div>

          {cardsOn && (
            <>
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
                <div className="text-[11px] text-[var(--pf-muted)]">Card Draw Scaling</div>
                <div className="text-base font-bold font-mono mt-0.5">
                  {formatNum(cardDrawCost)} / {formatNum(cardDrawCost * 10)} / {formatNum(cardDrawCost * 50)}
                </div>
                <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">1st / 2nd / 3rd+ draw per cycle (feeds Pool)</div>
              </div>

              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
                <div className="text-[11px] text-[var(--pf-muted)]">Draw Cycle Reset</div>
                <div className="text-base font-bold font-mono mt-0.5">{cardDrawCooldown} min</div>
                <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">Price resets back to base cost</div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Slash Commands Directory */}
      <div className="pf-card p-5 space-y-4">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Terminal className="w-4 h-4 text-primary-500" />
            <div>
              <h3 className="pf-display text-sm font-bold">Slash Commands</h3>
              <p className="text-xs text-[var(--pf-muted)]">
                Showing {filteredCommands.length} of {availableCommands.length} commands available to you in this server.
              </p>
            </div>
          </div>

          <div className="relative w-full sm:w-64">
            <Search className="w-3.5 h-3.5 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Filter commands..."
              className="pf-input w-full pl-8 pr-3 py-1.5 text-xs"
            />
          </div>
        </div>

        {/* Category Filter Pills */}
        <div className="flex flex-wrap items-center gap-1.5">
          {categoryTabs.map((t) => (
            <button
              key={t.key}
              type="button"
              onClick={() => setSelectedCategory(t.key)}
              className={`px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                effectiveCategory === t.key
                  ? 'bg-primary-500 text-white'
                  : 'border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {filteredCommands.length === 0 ? (
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center text-xs text-[var(--pf-muted)]">
            No commands match &ldquo;{query}&rdquo;.
          </div>
        ) : (
          <>
            {/* Desktop Table */}
            <div className="hidden sm:block overflow-hidden rounded-lg border border-[var(--pf-border)]">
              <table className="w-full text-left border-collapse text-xs">
                <thead>
                  <tr className="bg-[var(--pf-card-alt)] border-b border-[var(--pf-border)] text-[var(--pf-muted)]">
                    <th className="py-2.5 px-3.5 font-semibold w-52">Command</th>
                    <th className="py-2.5 px-3.5 font-semibold">Description</th>
                    <th className="py-2.5 px-3.5 font-semibold text-right w-40">Notes</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--pf-border)]">
                  {filteredCommands.map((cmd) => (
                    <tr key={cmd.command} className="hover:bg-[var(--pf-card-alt)]/60 transition">
                      <td className="py-2.5 px-3.5 align-top">
                        <code className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-primary-600 dark:text-primary-400 font-semibold whitespace-nowrap">
                          {cmd.command}
                        </code>
                      </td>
                      <td className="py-2.5 px-3.5 text-[var(--pf-text)] leading-relaxed">{cmd.description}</td>
                      <td className="py-2.5 px-3.5 text-right align-top">
                        <div className="inline-flex flex-wrap justify-end gap-1">
                          {cmd.adminOnly && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-secondary-500/15 text-secondary-600 dark:text-secondary-300">
                              Admin
                            </span>
                          )}
                          {cmd.premium && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-primary-500/15 text-primary-600 dark:text-primary-400">
                              Premium
                            </span>
                          )}
                          {cmd.ephemeral && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                              Private
                            </span>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {/* Mobile Stacked Cards */}
            <div className="sm:hidden divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden">
              {filteredCommands.map((cmd) => (
                <div key={cmd.command} className="p-3 bg-[var(--pf-card-alt)]/50 space-y-1.5">
                  <div className="flex flex-wrap items-center justify-between gap-1.5">
                    <code className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-xs text-primary-600 dark:text-primary-400 font-semibold">
                      {cmd.command}
                    </code>
                    <div className="flex items-center gap-1">
                      {cmd.adminOnly && (
                        <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-secondary-500/15 text-secondary-600 dark:text-secondary-300">
                          Admin
                        </span>
                      )}
                      {cmd.premium && (
                        <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-primary-500/15 text-primary-600 dark:text-primary-400">
                          Premium
                        </span>
                      )}
                      {cmd.ephemeral && (
                        <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                          Private
                        </span>
                      )}
                    </div>
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{cmd.description}</p>
                </div>
              ))}
            </div>
          </>
        )}
      </div>

      {/* Automated Job Schedules */}
      <div className="pf-card p-5 space-y-3.5">
        <div className="flex items-center gap-2">
          <Clock className="w-4 h-4 text-primary-500" />
          <div>
            <h3 className="pf-display text-sm font-bold">Automated Job Schedules</h3>
            <p className="text-xs text-[var(--pf-muted)]">
              Background tasks currently running for {guild.name}.
            </p>
          </div>
        </div>

        {activeSchedules.length === 0 ? (
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 text-xs text-[var(--pf-muted)]">
            No scheduled background jobs are active for this server — manual bets and leaderboards update instantly on demand.
          </div>
        ) : (
          <div className="divide-y divide-[var(--pf-border)] rounded-lg border border-[var(--pf-border)] overflow-hidden">
            {activeSchedules.map((job) => (
              <div
                key={job.title}
                className="p-3.5 bg-[var(--pf-card-alt)]/50 flex flex-col sm:flex-row sm:items-center justify-between gap-2"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-xs font-semibold text-[var(--pf-text)]">{job.title}</span>
                    {job.module === 'premium' && (
                      <span className="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase bg-primary-500/15 text-primary-600 dark:text-primary-400">
                        Premium
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{job.description}</p>
                </div>
                <div className="shrink-0 sm:text-right">
                  <span className="inline-block px-2.5 py-1 rounded-md bg-[var(--pf-card)] border border-[var(--pf-border)] text-[11px] font-mono font-semibold text-[var(--pf-text)]">
                    {job.cadence}
                  </span>
                  {job.season && (
                    <div className="text-[10px] text-[var(--pf-muted)] mt-0.5">{job.season}</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Privacy & Data Reference */}
      <div className="pf-card p-5 space-y-2.5">
        <div className="flex items-center gap-2">
          <Shield className="w-4 h-4 text-primary-500" />
          <h3 className="pf-display text-sm font-bold">Server Points &amp; Privacy</h3>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs text-[var(--pf-muted)] leading-relaxed">
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-1">
            <div className="font-semibold text-[var(--pf-text)]">Zero Real Money</div>
            <p>
              Every bet, parlay, and card draw uses Server Points (like Twitch Channel Points) purely for
              fun and leaderboard bragging rights.
            </p>
          </div>
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-1">
            <div className="font-semibold text-[var(--pf-text)]">Minimal Data &amp; Full Control</div>
            <p>
              Only Discord User IDs, Guild IDs, bets, card inventories, and watchlist items/ratings are stored. Cross-server
              community reviews strip all usernames and server names, and admins can wipe server data anytime in{' '}
              <strong className="text-[var(--pf-text)]">Settings &rarr; Danger Zone</strong>.
            </p>
          </div>
        </div>
      </div>

      {/* Support & Contact */}
      <div className="pf-card p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Mail className="w-4 h-4 text-primary-500" />
            <h3 className="pf-display text-sm font-bold">Support &amp; Contact</h3>
          </div>
          <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
            Questions, bug reports, feature ideas, or data requests? Email{' '}
            <a
              href={`mailto:${SUPPORT_EMAIL}`}
              className="font-semibold text-primary-600 dark:text-primary-400 hover:underline"
            >
              {SUPPORT_EMAIL}
            </a>{' '}
            or send a message directly to the bot admin.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => void handleCopyEmail()}
            className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-xs font-semibold px-3 py-2 transition cursor-pointer"
          >
            {copiedEmail ? (
              <>
                <Check className="w-3.5 h-3.5 text-emerald-500" /> Copied Email
              </>
            ) : (
              <>
                <Copy className="w-3.5 h-3.5" /> Copy Email
              </>
            )}
          </button>
          {onOpenContact && (
            <button
              type="button"
              onClick={onOpenContact}
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
            >
              <Mail className="w-3.5 h-3.5" /> Contact Us
            </button>
          )}
        </div>
      </div>
    </div>
  );
};
