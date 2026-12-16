export type PortalTabKey =
  | 'overview'
  | 'activity'
  | 'betting'
  | 'leaderboard'
  | 'cards'
  | 'store'
  | 'brackets'
  | 'watchlist'
  | 'settings'
  | 'bot-info';

export type WatchlistSubTabKey = 'lists' | 'polls' | 'insights';

export type ParsedPortalRoute =
  | { kind: 'root' }
  | { kind: 'servers' }
  | { kind: 'admin'; section?: string | null; ticketId?: number | null }
  | { kind: 'inbox'; ticketId: number | null }
  | {
      kind: 'guild';
      guildId: string;
      tab: PortalTabKey;
      watchlistSubTab: WatchlistSubTabKey;
      bracketId: number | null;
    }
  | {
      kind: 'shorthand';
      tab: PortalTabKey;
      watchlistSubTab: WatchlistSubTabKey;
      bracketId: number | null;
    };

const VALID_PORTAL_TABS: readonly PortalTabKey[] = [
  'overview',
  'activity',
  'betting',
  'leaderboard',
  'cards',
  'store',
  'brackets',
  'watchlist',
  'settings',
  'bot-info',
];

const LAST_GUILD_KEY = 'pob_last_guild_id';
const PENDING_ROUTE_KEY = 'pob_pending_route';

function isPortalTabKey(value: string): value is PortalTabKey {
  return (VALID_PORTAL_TABS as readonly string[]).includes(value);
}

function parsePositiveInt(raw?: string | null): number | null {
  if (!raw || !/^\d{1,20}$/.test(raw)) return null;
  const n = Number(raw);
  return Number.isSafeInteger(n) && n > 0 ? n : null;
}

function normalizeTabSegment(rawTab?: string | null): {
  tab: PortalTabKey | null;
  watchlistSubTab: WatchlistSubTabKey;
} {
  if (!rawTab) return { tab: null, watchlistSubTab: 'lists' };
  if (rawTab === 'polls' || rawTab === 'insights') {
    return { tab: 'watchlist', watchlistSubTab: rawTab };
  }
  if (isPortalTabKey(rawTab)) {
    return { tab: rawTab, watchlistSubTab: 'lists' };
  }
  return { tab: null, watchlistSubTab: 'lists' };
}

export function parsePortalLocation(pathname: string, search: string): ParsedPortalRoute {
  const cleanPath = pathname.replace(/\/+$/, '') || '/';
  const segs = cleanPath === '/' ? [] : cleanPath.slice(1).split('/');
  const params = new URLSearchParams(search);

  if (segs.length === 1 && segs[0] === 'admin') {
    const rawSection = params.get('section')?.trim() || null;
    const ticketId = parsePositiveInt(params.get('ticket'));
    return { kind: 'admin', section: rawSection, ticketId };
  }

  if (segs[0] === 'inbox') {
    if (segs.length === 1) {
      return { kind: 'inbox', ticketId: null };
    }
    if (segs.length === 2) {
      return { kind: 'inbox', ticketId: parsePositiveInt(segs[1]) };
    }
    return { kind: 'inbox', ticketId: null };
  }

  if (segs.length === 1 && segs[0] === 'servers') {
    return { kind: 'servers' };
  }

  if (segs[0] === 'servers' && segs.length >= 2 && segs[1]) {
    const guildId = segs[1];
    if (segs.length === 2) {
      return {
        kind: 'guild',
        guildId,
        tab: 'overview',
        watchlistSubTab: 'lists',
        bracketId: null,
      };
    }
    if (segs.length === 3) {
      const { tab, watchlistSubTab } = normalizeTabSegment(segs[2]);
      return {
        kind: 'guild',
        guildId,
        tab: tab ?? 'overview',
        watchlistSubTab,
        bracketId: null,
      };
    }
    if (segs.length === 4 && segs[2] === 'watchlist' && (segs[3] === 'polls' || segs[3] === 'insights')) {
      return {
        kind: 'guild',
        guildId,
        tab: 'watchlist',
        watchlistSubTab: segs[3],
        bracketId: null,
      };
    }
    if (segs.length === 4 && segs[2] === 'brackets') {
      return {
        kind: 'guild',
        guildId,
        tab: 'brackets',
        watchlistSubTab: 'lists',
        bracketId: parsePositiveInt(segs[3]),
      };
    }
    return {
      kind: 'guild',
      guildId,
      tab: 'overview',
      watchlistSubTab: 'lists',
      bracketId: null,
    };
  }

  if (segs.length === 1 && segs[0] !== 'index.html') {
    const { tab, watchlistSubTab } = normalizeTabSegment(segs[0]);
    if (tab) {
      return { kind: 'shorthand', tab, watchlistSubTab, bracketId: null };
    }
  }

  if (segs.length === 2 && segs[0] === 'watchlist' && (segs[1] === 'polls' || segs[1] === 'insights')) {
    return {
      kind: 'shorthand',
      tab: 'watchlist',
      watchlistSubTab: segs[1],
      bracketId: null,
    };
  }

  if (segs.length === 2 && segs[0] === 'brackets') {
    return {
      kind: 'shorthand',
      tab: 'brackets',
      watchlistSubTab: 'lists',
      bracketId: parsePositiveInt(segs[1]),
    };
  }

  // Legacy query-parameter deep links (e.g. /?guild=<id>&tab=<tab>&bracket=<id>)
  const queryGuild = params.get('guild');
  const queryTabRaw = params.get('tab');
  const queryBracket = parsePositiveInt(params.get('bracket'));
  const { tab: normalizedTab, watchlistSubTab } = normalizeTabSegment(queryTabRaw);

  if (queryGuild) {
    const resolvedTab = normalizedTab ?? (queryBracket ? 'brackets' : 'overview');
    return {
      kind: 'guild',
      guildId: queryGuild,
      tab: resolvedTab,
      watchlistSubTab,
      bracketId: resolvedTab === 'brackets' ? queryBracket : null,
    };
  }

  if (normalizedTab || queryBracket) {
    const resolvedTab = normalizedTab ?? 'brackets';
    return {
      kind: 'shorthand',
      tab: resolvedTab,
      watchlistSubTab,
      bracketId: resolvedTab === 'brackets' ? queryBracket : null,
    };
  }

  return { kind: 'root' };
}

export type PortalBuildTarget =
  | { kind: 'root' }
  | { kind: 'servers' }
  | { kind: 'admin'; section?: string | null; ticketId?: number | null }
  | { kind: 'inbox'; ticketId?: number | null }
  | {
      kind: 'guild';
      guildId: string;
      tab?: PortalTabKey;
      watchlistSubTab?: WatchlistSubTabKey;
      bracketId?: number | null;
    };

export function buildPortalPath(target: PortalBuildTarget): string {
  if (target.kind === 'root') return '/';
  if (target.kind === 'servers') return '/servers';
  if (target.kind === 'admin') {
    const qp = new URLSearchParams();
    if (target.section) qp.set('section', target.section);
    if (target.ticketId && target.ticketId > 0) qp.set('ticket', String(target.ticketId));
    const qs = qp.toString();
    return qs ? `/admin?${qs}` : '/admin';
  }
  if (target.kind === 'inbox') {
    if (target.ticketId && target.ticketId > 0) {
      return `/inbox/${target.ticketId}`;
    }
    return '/inbox';
  }

  const tab = target.tab ?? 'overview';
  if (tab === 'watchlist' && target.watchlistSubTab && target.watchlistSubTab !== 'lists') {
    return `/servers/${target.guildId}/watchlist/${target.watchlistSubTab}`;
  }
  if (tab === 'brackets' && target.bracketId && target.bracketId > 0) {
    return `/servers/${target.guildId}/brackets/${target.bracketId}`;
  }
  return `/servers/${target.guildId}/${tab}`;
}

export function readLastGuildId(): string | null {
  try {
    const val = window.localStorage.getItem(LAST_GUILD_KEY);
    return val && val.trim() ? val.trim() : null;
  } catch {
    return null;
  }
}

export function writeLastGuildId(guildId: string | null): void {
  try {
    if (guildId && guildId.trim()) {
      window.localStorage.setItem(LAST_GUILD_KEY, guildId.trim());
    } else {
      window.localStorage.removeItem(LAST_GUILD_KEY);
    }
  } catch {
    // Ignore storage errors in restricted contexts
  }
}

export function savePendingRoute(route: ParsedPortalRoute): void {
  if (route.kind !== 'guild' && route.kind !== 'shorthand' && route.kind !== 'admin' && route.kind !== 'inbox') {
    return;
  }
  try {
    window.sessionStorage.setItem(PENDING_ROUTE_KEY, JSON.stringify(route));
  } catch {
    // Ignore storage errors in restricted contexts
  }
}

function isValidWatchlistSubTab(value: unknown): value is WatchlistSubTabKey {
  return value === 'lists' || value === 'polls' || value === 'insights';
}

function isValidBracketId(value: unknown): value is number | null {
  return (
    value === null ||
    (typeof value === 'number' && Number.isSafeInteger(value) && value > 0)
  );
}

export function consumePendingRoute(): ParsedPortalRoute | null {
  try {
    const raw = window.sessionStorage.getItem(PENDING_ROUTE_KEY);
    window.sessionStorage.removeItem(PENDING_ROUTE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Record<string, unknown> | null;
    if (!parsed || typeof parsed !== 'object') return null;

    if (parsed.kind === 'admin') {
      const section = typeof parsed.section === 'string' && parsed.section.trim() ? parsed.section.trim() : null;
      const ticketId = isValidBracketId(parsed.ticketId) ? parsed.ticketId : null;
      return { kind: 'admin', section, ticketId };
    }
    if (parsed.kind === 'inbox') {
      const ticketId = isValidBracketId(parsed.ticketId) ? parsed.ticketId : null;
      return { kind: 'inbox', ticketId };
    }
    if (parsed.kind === 'shorthand') {
      if (
        typeof parsed.tab === 'string' &&
        isPortalTabKey(parsed.tab) &&
        isValidWatchlistSubTab(parsed.watchlistSubTab) &&
        isValidBracketId(parsed.bracketId)
      ) {
        return {
          kind: 'shorthand',
          tab: parsed.tab,
          watchlistSubTab: parsed.watchlistSubTab,
          bracketId: parsed.bracketId,
        };
      }
      return null;
    }
    if (parsed.kind === 'guild') {
      if (
        typeof parsed.guildId === 'string' &&
        parsed.guildId.trim().length > 0 &&
        typeof parsed.tab === 'string' &&
        isPortalTabKey(parsed.tab) &&
        isValidWatchlistSubTab(parsed.watchlistSubTab) &&
        isValidBracketId(parsed.bracketId)
      ) {
        return {
          kind: 'guild',
          guildId: parsed.guildId.trim(),
          tab: parsed.tab,
          watchlistSubTab: parsed.watchlistSubTab,
          bracketId: parsed.bracketId,
        };
      }
      return null;
    }
    return null;
  } catch {
    return null;
  }
}
