import React, { useMemo, useState } from 'react';
import {
  Check,
  Clock,
  Coins,
  Copy,
  ExternalLink,
  Film,
  GitBranch,
  Globe,
  Mail,
  Search,
  Shield,
  ShoppingBag,
  Sparkles,
  Terminal,
  Trophy,
  Zap,
} from 'lucide-react';
import { handleExternalLinkClick } from '../../discordActivity';
import { GuildOverview } from '../../types';
import { formatCurrency } from '../../utils/currency';
import { SUPPORT_EMAIL } from '../ContactModal';

interface Props {
  overview: GuildOverview;
  onOpenContact?: () => void;
}

type CommandCategory = 'betting' | 'economy' | 'cards' | 'watchlist' | 'admin';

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
  module: 'core' | 'premium' | 'cards' | 'watchlist';
  season?: string;
}

const BOT_DISCOVERY_URL = 'https://discord.com/discovery/applications/1277792972418711632';
const BOT_STORE_URL = 'https://discord.com/discovery/applications/1277792972418711632/store';

const PRO_PERKS: string[] = [
  'Automated live sports lines, auto-locking & auto-payouts for NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB',
  'Official Auto-Synced Playoff & March Madness brackets with live score advancement',
  '16, 32 & 64-entrant Mega Brackets, Bracket Challenges & Overall Winner Futures',
  'Multi-option custom bets (3–10 outcomes) for trivia, awards nights & group picks',
  'Custom server currency name & emoji branding across Discord and the console',
  'Unlimited Server Store catalog items (Role Rewards, Vouchers & Utilities)',
  'Up to 25 Custom Server Cards mixed into /draw-card',
];

const SLASH_COMMANDS: SlashCommandDoc[] = [
  // Betting & Competitions
  {
    command: '/help',
    description: 'Browse all available PerfectOddsBot commands by category inside Discord.',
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
    description: 'Display the top members on this server ranked by balance.',
    category: 'betting',
  },
  {
    command: '/my-bets',
    description: 'View your active, unresolved straight bets and multi-leg parlays.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/create-parlay',
    description: 'Combine multiple open 2-option bets into a single parlay with multiplied odds.',
    category: 'betting',
  },
  {
    command: '/create-bet',
    description: 'Create a custom wager with options, American odds, and an optional auto-lock timer (30m–90d). Admin-only by default; configurable in Server Settings.',
    category: 'betting',
  },
  {
    command: '/bracket',
    description: 'Inspect an active Showdown, Player Tournament, or Official Sports bracket, vote, and open the Brackets tab.',
    category: 'betting',
    ephemeral: true,
  },
  {
    command: '/competition status',
    description: 'Check the active Points Competition, remaining countdown, and top 5 standings.',
    category: 'betting',
  },
  {
    command: '/competition start',
    description: 'Start a timed Points Competition with optional start/end resets, tiebreak mode, and automatic winner role.',
    category: 'betting',
    adminOnly: true,
  },
  // Pro Automated Sports
  {
    command: '/sports-bet',
    description: 'Post a live spread or moneyline bet for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB to your server.',
    category: 'betting',
    premium: true,
    ephemeral: true,
  },
  {
    command: '/sports-lines',
    description: 'List upcoming matchups and live sportsbook lines for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB.',
    category: 'betting',
    premium: true,
    ephemeral: true,
  },
  // Economy, Store & Social
  {
    command: '/daily',
    description: 'Claim your daily check-in reward and grow your consecutive streak.',
    category: 'economy',
  },
  {
    command: '/tip',
    description: 'Send server currency directly to another member with 0% tax.',
    category: 'economy',
  },
  {
    command: '/duel',
    description: 'Challenge a member to a 0%-rake Coin Flip, Dice High Roll, or Rock-Paper-Scissors wager duel.',
    category: 'economy',
  },
  {
    command: '/quests',
    description: 'View your 3 personalized Weekly Quests (with 1 free weekly reroll) and claim rewards + Weekly Sweep Bonus.',
    category: 'economy',
    ephemeral: true,
  },
  {
    command: '/store',
    description: 'Browse the Server Store (Role Rewards, Custom Vouchers, Streak Freeze, Wheel Boost Tickets & Cards).',
    category: 'economy',
    ephemeral: true,
  },
  {
    command: '/my-inventory',
    description: 'View your server balance, owned store items/vouchers, active boosters, and collectible cards.',
    category: 'economy',
    ephemeral: true,
  },
  // Collectible Card Game
  {
    command: '/draw-card',
    description: 'Draw a random card from enabled decks (+ Custom Server Cards if Pro); cost scales per cycle and feeds the Server Pool.',
    category: 'cards',
  },
  {
    command: '/play-card',
    description: 'Activate a playable card from your hand (STOP THE STEAL, Pool Boy, The Emperor, and Syndicate cards).',
    category: 'cards',
    ephemeral: true,
  },
  {
    command: '/recap',
    description: 'Review your recent card draw and card-attack history.',
    category: 'cards',
    ephemeral: true,
  },
  // Movie, TV & Book Clubs / Watchlist
  {
    command: '/watchlist view',
    description: 'Browse and filter server lists or your cross-server personal watchlist.',
    category: 'watchlist',
    ephemeral: true,
  },
  {
    command: '/watchlist add',
    description: 'Add a movie, TV show, or book with posters, trailers, episode/reading info & streaming providers.',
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
    description: 'Run a weighted wheel spin to pick the next watch/read (personal lists for all; server lists for admins).',
    category: 'watchlist',
  },
  {
    command: '/watchlist poll',
    description: 'Start an interactive multi-title voting poll or quick interest check.',
    category: 'watchlist',
    adminOnly: true,
  },
  // Portal / Setup
  {
    command: '/config',
    description: 'Launch the native Discord Activity or open the Web Portal for settings, team subscriptions, Store items, Brackets, and Clubs.',
    category: 'admin',
    adminOnly: false,
    ephemeral: true,
  },
];

const SCHEDULED_JOBS: ScheduleDoc[] = [
  {
    cadence: 'Every minute',
    season: 'Always On',
    title: 'Competitions, Chat Drops & Marketplace Expiry',
    description: 'Auto-completes ended Points Competitions (crowning winners, roles & superlatives), expires unclaimed Active Chat Drops after 2 minutes, and returns expired 7-day Card Marketplace listings.',
    module: 'core',
  },
  {
    cadence: 'Mondays 00:00 UTC',
    season: 'Weekly',
    title: 'Weekly Quests Rollover',
    description: 'Generates 3 fresh randomized quests per active member tailored to enabled server modules and resets weekly reroll allowances.',
    module: 'core',
  },
  {
    cadence: 'Every 5 minutes',
    season: 'Year-Round',
    title: 'Auto-Lock Sports Bets',
    description: 'Checks start times (and live UFC bout states) and automatically locks open NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB bets.',
    module: 'premium',
  },
  {
    cadence: 'Every 15–30 minutes',
    season: 'Year-Round',
    title: 'Auto-Resolve Sports Payouts & Official Brackets',
    description: 'Checks final scores across all 8 leagues, settles straight/parlay payouts & pushes, and advances Official Sports Playoff & March Madness brackets.',
    module: 'premium',
  },
  {
    cadence: 'Daily at 9:00 AM ET',
    season: 'Aug – Feb (CFB/NFL) • Aug – May (EPL) • Year-Round (UFC)',
    title: 'Weekly Line Refresh & Subscribed Matchups',
    description: 'Refreshes open CFB, NFL, EPL & UFC lines and posts upcoming matchups/Main Events for subscribed teams.',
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
    description: 'Collects matured Loan Shark debts, runs Leech, Hanged Man & Tag effects, expires timed cards, refreshes the deck, and prunes old card logs.',
    module: 'cards',
  },
  {
    cadence: 'Every minute',
    title: 'Club Spins, Polls & Rating O/U Cutoffs',
    description: 'Triggers scheduled weekly/monthly Movie, TV & Book Club wheel spins, closes expired polls, and locks Rating Over/Under bets at cutoff.',
    module: 'watchlist',
  },
];

export const BotInfoTab: React.FC<Props> = ({ overview, onOpenContact }) => {
  const { guild } = overview;
  const isAdmin = Boolean(guild.isAdmin);
  const premiumOn = Boolean(guild.premiumEnabled);
  const cardsOn = guild.cardDrawingEnabled !== false;
  const watchlistOn = Boolean(guild.watchlistExpansion);
  const questsOn = guild.weeklyQuestsEnabled !== false;
  const dropsOn = Boolean(guild.chatDropsEnabled);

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

  const clubLabel = (guild.watchlistClubName || '').trim() || 'Clubs & Watchlist';

  const categoryTabs = useMemo(() => {
    const tabs: Array<{ key: 'all' | CommandCategory; label: string }> = [{ key: 'all', label: 'All' }];
    tabs.push({ key: 'betting', label: 'Betting & Brackets' });
    tabs.push({ key: 'economy', label: 'Economy & Store' });
    if (cardsOn) tabs.push({ key: 'cards', label: 'Cards' });
    if (watchlistOn) tabs.push({ key: 'watchlist', label: clubLabel });
    if (isAdmin) tabs.push({ key: 'admin', label: 'Setup' });
    return tabs;
  }, [cardsOn, watchlistOn, isAdmin, clubLabel]);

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
  const serverLang = (guild.language || 'en-US').trim();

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
                Server betting, competitions, store &amp; quests, brackets, collectible cards, and Movie, TV &amp; Book Clubs—tailored
                below to what&apos;s active in <strong className="text-[var(--pf-text)] font-semibold">{guild.name}</strong>.
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 shrink-0">
            {!premiumOn && (
              <a
                href={BOT_STORE_URL}
                target="_blank"
                rel="noopener noreferrer"
                onClick={(e) => handleExternalLinkClick(e, BOT_STORE_URL)}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3 py-2 transition"
              >
                <Sparkles className="w-3.5 h-3.5" /> PerfectOdds Pro <ExternalLink className="w-3.5 h-3.5" />
              </a>
            )}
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
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
            <ShoppingBag className="w-3 h-3" /> Store &amp; Economy
          </span>
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
            <GitBranch className="w-3 h-3" /> Brackets &amp; Competitions
          </span>
          {questsOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Check className="w-3 h-3" /> Weekly Quests
            </span>
          )}
          {dropsOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Zap className="w-3 h-3" /> Chat Drops
            </span>
          )}
          {cardsOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Sparkles className="w-3 h-3" /> Cards &amp; Marketplace
              {activeDecks.length > 0 ? ` (${activeDecks.join(', ')})` : ''}
            </span>
          )}
          {watchlistOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
              <Film className="w-3 h-3" /> {clubLabel}
            </span>
          )}
          {premiumOn && (
            <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-primary-500/15 text-primary-600 dark:text-primary-400 font-semibold">
              <Trophy className="w-3 h-3" /> PerfectOdds Pro
              {guild.subscribedTeam ? ` • ${guild.subscribedTeam}` : ''}
            </span>
          )}
          <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] font-medium">
            <Globe className="w-3 h-3" /> {serverLang}
          </span>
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
            <div className="text-base font-bold font-mono mt-0.5">{formatCurrency(startingPoints, guild)}</div>
            <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">Given to new members automatically</div>
          </div>

          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
            <div className="text-[11px] text-[var(--pf-muted)]">Chat Message Reward</div>
            <div className="text-base font-bold font-mono mt-0.5">+{formatCurrency(pointsPerMessage, guild)}</div>
            <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">Earned per message sent in server</div>
          </div>

          {cardsOn && (
            <>
              <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5">
                <div className="text-[11px] text-[var(--pf-muted)]">Card Draw Scaling</div>
                <div className="text-base font-bold font-mono mt-0.5">
                  {formatCurrency(cardDrawCost, guild)}
                </div>
                <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                  1x / 10x / 50x per cycle ({formatCurrency(cardDrawCost * 10, guild)}, {formatCurrency(cardDrawCost * 50, guild)})
                </div>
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

      {/* PerfectOdds Pro Perks (shown when Pro is not active on this server) */}
      {!premiumOn && (
        <div className="pf-card p-5 border border-primary-500/35 bg-gradient-to-br from-primary-500/10 via-[var(--pf-card)] to-[var(--pf-card)] space-y-3.5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <div className="inline-flex items-center gap-1.5 text-[11px] font-bold uppercase tracking-wider text-primary-600 dark:text-primary-400">
                <Sparkles className="w-3.5 h-3.5" /> PerfectOdds Pro
              </div>
              <h3 className="text-sm font-bold mt-0.5">Unlock Pro features for everyone in {guild.name}</h3>
              <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                Managed via Discord Server Subscriptions — all core betting, competitions, store, cards, quests, drops, and clubs remain free.
              </p>
            </div>
            <a
              href={BOT_STORE_URL}
              target="_blank"
              rel="noopener noreferrer"
              onClick={(e) => handleExternalLinkClick(e, BOT_STORE_URL)}
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition shrink-0 self-start sm:self-center"
            >
              View PerfectOdds Pro in Discord Store <ExternalLink className="w-3.5 h-3.5" />
            </a>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs text-[var(--pf-text)]/90">
            {PRO_PERKS.map((perk) => (
              <div key={perk} className="flex items-start gap-2 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)]/80 px-3 py-2">
                <Check className="w-3.5 h-3.5 text-primary-500 shrink-0 mt-0.5" />
                <span>{perk}</span>
              </div>
            ))}
          </div>
        </div>
      )}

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
              Every wager, duel, competition, store purchase, and card draw uses virtual Server Points (like Twitch Channel Points) purely
              for server fun, rewards, and leaderboard bragging rights.
            </p>
          </div>
          <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 space-y-1">
            <div className="font-semibold text-[var(--pf-text)]">Minimal Data &amp; Full Control</div>
            <p>
              Only Discord User IDs, Guild IDs, bets, competition/bracket records, store vouchers, card inventories &amp; market listings, and
              watchlist items/ratings are stored. Cross-server reviews strip all usernames and server names, and admins can wipe server data
              anytime in <strong className="text-[var(--pf-text)]">Settings &rarr; Danger Zone</strong>.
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
