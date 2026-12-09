export interface UserProfile {
  id: string;
  username: string;
  displayName: string;
  avatarUrl: string;
}

export interface AuthState {
  authenticated: boolean;
  oauthConfigured: boolean;
  isBotAdmin?: boolean;
  unreadContactCount?: number;
  user?: UserProfile;
}

export interface MutualGuild {
  id: string;
  name: string;
  iconUrl: string;
  isOwner: boolean;
  isAdmin: boolean;
}

export interface OverviewMe {
  rank: number;
  totalMembers: number;
  points: number;
  totalBetsWon: number;
  totalBetsLost: number;
  handCount: number;
  openWagersCount: number;
}

export type SportKey = 'nfl' | 'nba' | 'mlb' | 'nhl' | 'epl' | 'mma' | 'cfb' | 'cbb';
export type SubscriptionSportKey = 'nfl' | 'nba' | 'mlb' | 'nhl' | 'epl' | 'college' | 'mma';
export type BetCategory = SportKey | 'rating-ou' | 'custom';
export type PremiumStatus = 'active' | 'trial' | 'none';

export interface SportSubscriptionDTO {
  id: number;
  sport: SubscriptionSportKey;
  teamId: string;
  teamName: string;
  logoUrl: string;
}

export interface OverviewOpenBet {
  id: number;
  description: string;
  option1: string;
  option2: string;
  odds1: number;
  odds2: number;
  betsOption1: number;
  betsOption2: number;
  closesAt?: string | null;
  type: BetCategory;
  myWagerTotal: number;
}

export interface OverviewLeader {
  rank: number;
  username: string;
  points: number;
  totalBetsWon: number;
  totalBetsLost: number;
  isCurrentUser: boolean;
}

export interface OverviewNowWatching {
  id: number;
  title: string;
  releaseYear: number;
  mediaType: string;
  posterUrl: string;
  externalRating: number;
  externalRatingSource: string;
  addedByUsername: string;
}

export interface OverviewActiveEffect {
  name: string;
  expiresAt: string;
}

export type CustomBetsMode = 'admins' | 'roles' | 'everyone';

export interface GuildRoleOption {
  id: string;
  name: string;
  color: number;
  position: number;
}

export interface BetIntegrityAlertDTO {
  id: number;
  betId: number;
  betDescription: string;
  winningOption: number;
  winningOptionName: string;
  createdByDiscordId: string;
  createdByUsername: string;
  resolvedByDiscordId: string;
  resolvedByUsername: string;
  resolverCreatedBet: boolean;
  severity: 'high' | 'medium' | string;
  straightPayoutWon: number;
  winningParlayCount: number;
  source: string;
  reviewed: boolean;
  reviewedByDiscordId?: string;
  reviewedAt?: string | null;
  createdAt: string;
}

export interface GuildOverview {
  guild: {
    id: string;
    name: string;
    iconUrl: string;
    isAdmin: boolean;
    isOwner: boolean;
    premiumEnabled: boolean;
    premiumStatus?: PremiumStatus;
    premiumTrialEndsAt?: string | null;
    premiumTrialAvailable?: boolean;
    watchlistExpansion: boolean;
    cardDrawingEnabled: boolean;
    tarotExpansion?: boolean;
    collegiateExpansion?: boolean;
    syndicateExpansion?: boolean;
    subscribedTeam?: string | null;
    sportSubscriptionsCount?: number;
    betChannelConfigured?: boolean;
    watchlistChannelConfigured?: boolean;
    pointsPerMessage?: number;
    startingPoints?: number;
    cardDrawCost?: number;
    cardDrawCooldownMinutes?: number;
    shareUrl: string;
    customBetsMode?: CustomBetsMode;
    canCreateCustomBets?: boolean;
    canManageAllCustomBets?: boolean;
    hasDesignatedCustomBetRole?: boolean;
    unreviewedIntegrityAlertsCount?: number;
  };
  counts: {
    titles: number;
    lists: number;
    polls: number;
    activeBets: number;
    totalBets?: number;
    members?: number;
    pool?: number;
  };
  me?: OverviewMe | null;
  openBets?: OverviewOpenBet[];
  topLeaders?: OverviewLeader[];
  recentActivity?: ActivityEvent[];
  nowWatching?: OverviewNowWatching[];
  activeEffects?: OverviewActiveEffect[];
}

export interface WatchlistList {
  ID: number;
  GuildID: string;
  IsDefault: boolean;
  Name: string;
  Slug: string;
  AllowedMediaTypes: string;
  MaxItemsPerUser: number;
  BettingEnabled: boolean;
  ChannelID: string;
  ScheduleType: 'none' | 'monthly' | 'weekly';
  ScheduleDay: number;
  ScheduleHour: number;
  ScheduleTimezone: string;
  AutoCreateThread: boolean;
  ThreadSpoiler: boolean;
  ThreadNameTemplate: string;
  SpinCount: number;
  LastSpunAt?: string | null;
  NextSpinAt?: string | null;
}

export interface WatchlistTag {
  ID: number;
  Name: string;
  Slug: string;
}

export interface ReviewItem {
  userDiscordId: string;
  username: string;
  score: number;
  review: string;
}

export interface CommunityReviewCard {
  score: number;
  review: string;
  ratedMonth: string;
}

export interface CommunityReviewsResponse {
  averageScore: number;
  totalRatings: number;
  serverCount: number;
  reviews: CommunityReviewCard[];
}

export interface WatchlistItem {
  ID: number;
  ListID: number;
  GuildID: string;
  MediaType: 'movie' | 'tv' | 'game';
  ExternalSource: string;
  ExternalID: string;
  IMDbID: string;
  Title: string;
  ReleaseYear: number;
  Overview: string;
  PosterURL: string;
  TrailerURL: string;
  RuntimeMinutes: number;
  ExternalRating: number;
  ExternalRatingSource?: string;
  Status: 'unwatched' | 'watching' | 'watched';
  AddedByDiscordID: string;
  AddedByUsername: string;
  CreatedAt: string;
  Tags?: WatchlistTag[];
  genres: string[];
  providers: Record<string, string[]>;
  serverRating: number;
  ratingCount: number;
  userRating?: number;
  userReview?: string;
  recentReviews: ReviewItem[];
}

export interface MediaSearchHit {
  source: string;
  externalId: string;
  mediaType: string;
  title: string;
  releaseYear: number;
  token: string;
}

export interface PollOption {
  id: number;
  watchlistItemId?: number | null;
  label: string;
  votes: number;
  userVoted: boolean;
}

export interface WatchlistPoll {
  id: number;
  listId: number;
  title: string;
  isQuickCheck: boolean;
  multiVote: boolean;
  closed: boolean;
  expiresAt?: string | null;
  winnerItemId?: number | null;
  createdAt: string;
  totalVotes: number;
  options: PollOption[];
}

export interface InsightsBar {
  label: string;
  count: number;
}

export interface InsightsCardItem {
  id: number;
  title: string;
  releaseYear: number;
  posterUrl: string;
  externalRating: number;
  externalRatingSource: string;
  serverRating: number;
  ratingCount: number;
  addedAt: string;
  addedBy: string;
}

export interface GuildInsights {
  watchedPercent: number;
  totalTitles: number;
  watchedTitles: number;
  moviesCount: number;
  tvCount: number;
  contributorsCount: number;
  serverAverageRating: number;
  serverRatedTitlesCount: number;
  externalAverageRating: number;
  externalRatedTitlesCount: number;
  addedThisMonth: number;
  highestServerRated: InsightsCardItem[];
  highestExternalRated: InsightsCardItem[];
  recentlyAdded: InsightsCardItem[];
  waitingLongest: InsightsCardItem[];
  topGenres: InsightsBar[];
  serverRatingDistribution: InsightsBar[];
  externalRatingDistribution: InsightsBar[];
  topContributors: InsightsBar[];
  topStreaming: InsightsBar[];
  communityStats: {
    TotalTitles: number;
    WatchedTitles: number;
    TotalRatings: number;
    OverallAvgRating: number;
    TopRatedTitles?: Array<{ Title: string; AvgScore: number; Count: number }>;
    BestCurators?: Array<{ Username: string; DiscordID: string; AvgScore: number; Count: number }>;
    HarshestCritics?: Array<{ Username: string; DiscordID: string; AvgScore: number; Count: number }>;
  };
}

export interface ActivityEvent {
  ID: number;
  GuildID: string;
  ListID?: number | null;
  ActorDiscordID: string;
  ActorName: string;
  Category: string;
  Action: string;
  TargetTitle: string;
  Details: string;
  CreatedAt: string;
}

export interface GuildMemberOption {
  discordId: string;
  username: string;
  points?: number;
}

export interface TeamOption {
  id?: string;
  name: string;
  shortName?: string;
  mascot: string;
  conference: string;
  abbreviation: string;
  logoUrl: string;
  sport?: string;
}

export interface GuildSettingsPayload {
  settings: {
    watchlistExpansion: boolean;
    watchlistChannelId: string;
    watchlistRegion: string;
    watchlistRewardAdd: number;
    watchlistRewardVote: number;
    watchlistRewardRate: number;
    shareUrl: string;
    betChannelId: string;
    cardChannelId: string;
    pointsPerMessage: number;
    startingPoints: number;
    cardDrawingEnabled: boolean;
    premiumEnabled: boolean;
    premiumStatus?: PremiumStatus;
    premiumTrialEndsAt?: string | null;
    premiumTrialAvailable?: boolean;
    subscribedTeam: string;
    tarotExpansion: boolean;
    collegiateExpansion: boolean;
    syndicateExpansion: boolean;
    broadcastAnnouncementsEnabled: boolean;
    customBetsMode: CustomBetsMode;
    customBetRoleIds: string[];
  };
  sportSubscriptions?: SportSubscriptionDTO[];
  channels: Array<{ id: string; name: string }>;
  roles: GuildRoleOption[];
  betIntegrityAlerts: BetIntegrityAlertDTO[];
}

export interface LeaderboardRow {
  rank: number;
  discordId: string;
  username: string;
  points: number;
  totalBetsWon: number;
  totalBetsLost: number;
  totalPointsWon: number;
  totalPointsLost: number;
  totalCardsDrawn: number;
  isCurrentUser: boolean;
}

export interface BetDTO {
  id: number;
  description: string;
  option1: string;
  option2: string;
  odds1: number;
  odds2: number;
  active: boolean;
  paid: boolean;
  betsOption1: number;
  betsOption2: number;
  watchlistItemId?: number | null;
  ratingOverUnder?: number | null;
  sport?: string | null;
  cfbdId?: string | null;
  espnId?: string | null;
  createdByDiscordId?: string | null;
  canManage?: boolean;
  closesAt?: string | null;
  createdAt: string;
  myEntries: Array<{ id: number; option: number; amount: number }>;
}

export interface ParlayLegDTO {
  id: number;
  betId: number;
  description: string;
  selectedOption: 1 | 2;
  selectedOptionName: string;
  americanOdds: number;
  spread?: number | null;
  resolved: boolean;
  won?: boolean | null;
  pushed?: boolean;
  betActive: boolean;
  betPaid: boolean;
}

export interface ParlayTicketDTO {
  id: number;
  amount: number;
  totalOdds: number;
  americanOdds: number;
  formattedOdds: string;
  potentialPayout: number;
  status: 'pending' | 'partial' | 'won' | 'lost' | string;
  insured: boolean;
  wonLegs: number;
  lostLegs: number;
  pendingLegs: number;
  createdAt: string;
  legs: ParlayLegDTO[];
}

export interface StraightTicketDTO {
  id: number;
  betId: number;
  description: string;
  option: 1 | 2;
  optionName: string;
  odds: number;
  spread?: number | null;
  amount: number;
  potentialPayout: number;
  status: 'open' | 'locked' | 'resolved';
  betType: BetCategory;
  closesAt?: string | null;
  createdAt: string;
}

export interface MyBetsResponse {
  straightBets: StraightTicketDTO[];
  parlays: ParlayTicketDTO[];
  userPoints: number;
}

export interface SlipLeg {
  betId: number;
  option: 1 | 2;
  optionName: string;
  odds: number;
  description: string;
  betType: BetCategory;
}

export interface SportsGameOption {
  sport: SportKey;
  gameId: string;
  competitionId?: string;
  eventName?: string;
  weightClass?: string;
  isMainEvent?: boolean;
  isCombat?: boolean;
  isSoccer?: boolean;
  supportsSpread?: boolean;
  homeTeam: string;
  awayTeam: string;
  homeConference?: string;
  awayConference?: string;
  isPowerConf?: boolean;
  homeRank?: number;
  awayRank?: number;
  startTime: string;
  broadcast?: string;
  provider?: string;
  spread?: number | null;
  formattedSpread?: string;
  homeSpreadOption?: string;
  awaySpreadOption?: string;
  homeSpreadOdds: number;
  awaySpreadOdds: number;
  homeMoneyline?: number | null;
  awayMoneyline?: number | null;
  existingAtsBetId?: number | null;
  existingMlBetId?: number | null;
}

export interface CardInventoryItem {
  id: number;
  cardId: number;
  code: string;
  name: string;
  description: string;
  rarity: string;
  rarityColor?: string;
  rarityIcon?: string;
  expansion: string;
  flavorText?: string;
  expiresAt?: string | null;
  timesApplied?: number;
  userPlayable?: boolean;
  isEffect?: boolean;
  attachmentLabel?: string;
}

export interface CardChoiceOption {
  value: string;
  label: string;
  sublabel?: string;
  badge?: string;
  rarity?: string;
  rarityColor?: string;
  rarityIcon?: string;
}

export interface PendingCardSelection {
  token: string;
  cardId: number;
  cardCode: string;
  cardName: string;
  cardDescription: string;
  rarity: string;
  rarityColor: string;
  rarityIcon: string;
  expansion: string;
  flavorText: string;
  source: 'draw' | 'store' | string;
  kind: 'user' | 'user_range' | 'user_transfer_portal' | 'bet' | 'option' | 'magician_card' | string;
  prompt: string;
  magicianNote?: string;
  choices: CardChoiceOption[];
  expiresAt: string;
}

export interface CardDrawStatus {
  userPoints: number;
  baseCost: number;
  nextCost: number;
  drawCountInCycle: number;
  cooldownMinutes: number;
  cycleResetsAt?: string | null;
  timeoutUntil?: string | null;
  costModifiers: string[];
  canDraw: boolean;
  disabledReason?: string;
  concreteShoesActive?: boolean;
  hoochActive?: boolean;
  pendingDraw?: PendingCardSelection | null;
}

export interface SpyKidsInfo {
  epicDrawsRemaining: number;
  mythicDrawsRemaining: number;
  epicText: string;
  mythicText: string;
}

export interface PrivateRevealItem {
  name: string;
  rarity: string;
  count: number;
}

export interface PrivateInventoryReveal {
  title: string;
  targetUsername?: string;
  empty: boolean;
  items: PrivateRevealItem[];
  summary?: string;
}

export interface CardInfoDTO {
  id: number;
  code: string;
  name: string;
  description: string;
  rarity: string;
  rarityColor: string;
  rarityIcon: string;
  expansion: string;
  flavorText: string;
  userPlayable?: boolean;
  addToInventory?: boolean;
}

export interface CardDrawResultDTO {
  message: string;
  pointsDelta: number;
  poolDelta: number;
  targetUsername?: string;
  targetPointsDelta: number;
}

export interface CardDrawResponse {
  card: CardInfoDTO;
  source: 'draw' | 'store' | string;
  drawCost: number;
  poolShare: number;
  bagmanCut: number;
  donorName?: string;
  result?: CardDrawResultDTO;
  userPoints: number;
  pool: number;
  pending?: PendingCardSelection | null;
  spyKidsInfo?: SpyKidsInfo | null;
  rickRollUrl?: string;
  discordPosted?: boolean;
  discordWarning?: string;
  nextDrawStatus?: CardDrawStatus;
}

export interface CardResolveResponse {
  message?: string;
  pointsDelta?: number;
  poolDelta?: number;
  targetUsername?: string;
  targetPointsDelta?: number;
  userPoints?: number;
  pool?: number;
  privateReveal?: PrivateInventoryReveal | null;
  pending?: PendingCardSelection | null;
  cancelled?: boolean;
  forfeited?: boolean;
  discordPosted?: boolean;
  discordWarning?: string;
  nextDrawStatus?: CardDrawStatus;
}

export interface StoreCardItem {
  cardId: number;
  code: string;
  name: string;
  description: string;
  rarity: string;
  rarityColor: string;
  rarityIcon: string;
  expansion: string;
  flavorText: string;
  baseCost: number;
  effectiveCost: number;
  userPlayable: boolean;
  addToInventory: boolean;
}

export interface StoreCatalog {
  items: StoreCardItem[];
  concreteShoesActive: boolean;
  hoochActive: boolean;
  userPoints: number;
}

export interface RecentCardDrawItem {
  id: number;
  userDiscordId: string;
  username: string;
  cardId: number;
  cardName: string;
  rarity: string;
  rarityColor: string;
  rarityIcon: string;
  expansion: string;
  cost: number;
  createdAt: string;
}

export interface GuildCardsConfig {
  cardDrawingEnabled: boolean;
  cardDrawCost: number;
  cardDrawCooldownMinutes?: number;
  pool: number;
  tarotExpansion: boolean;
  collegiateExpansion: boolean;
  syndicateExpansion: boolean;
  cardChannelConfigured?: boolean;
  betChannelConfigured?: boolean;
  poolDrainActive?: boolean;
}

export interface GuildCardsPayload {
  inventory: CardInventoryItem[];
  drawStatus: CardDrawStatus;
  store: StoreCatalog;
  recentDraws: RecentCardDrawItem[];
  history: CardHistoryItem[];
  config: GuildCardsConfig;
}

export interface PlayCardOptionsResponse {
  cardId: number;
  cardName: string;
  cardDescription: string;
  stepKind: 'immediate' | 'user' | 'bet' | 'entry' | 'parlay' | 'wiretap_mode' | 'knuckles_opponent' | string;
  prompt: string;
  choices: CardChoiceOption[];
  emptyMessage?: string;
}

export interface PlayCardResponse {
  message: string;
  fizzled: boolean;
  privateReveal?: PrivateInventoryReveal | null;
  pointsDelta: number;
  userPoints: number;
  pool: number;
}

export interface CardHistoryItem {
  id: number;
  cardName: string;
  playedByUserId: string;
  playedByUsername: string;
  pointsBefore: number;
  pointsAfter: number;
  pointsDelta: number;
  handCardsGained?: string[];
  handCardsLost?: string[];
  betsResolved?: number[];
  createdAt: string;
}

export type AdminActivityWindow = '24h' | '7d' | '30d';

export interface BotAdminRecentBet {
  id: number;
  guildId: string;
  guildName: string;
  description: string;
  option1: string;
  option2: string;
  odds1: number;
  odds2: number;
  betsOption1: number;
  betsOption2: number;
  totalWagers: number;
  active: boolean;
  paid: boolean;
  status: 'open' | 'locked' | 'resolved';
  betType: BetCategory;
  createdAt: string;
}

export interface BotAdminRecentCardDraw {
  id: number;
  guildId: string;
  guildName: string;
  userDiscordId: string;
  username: string;
  cardId: number;
  cardCode: string;
  cardName: string;
  rarity: string;
  expansion: string;
  cost: number;
  createdAt: string;
}

export interface BotAdminErrorLog {
  id: number;
  guildId: string;
  guildName: string;
  message: string;
  createdAt: string;
}

export interface BotAdminOverview {
  window: AdminActivityWindow;
  servers: {
    active: number;
    total: number;
    dbTotal: number;
    activePercent: number;
  };
  users: {
    active: number;
    total: number;
    totalMemberships: number;
    activePercent: number;
  };
  bets: {
    createdInWindow: number;
    openNow: number;
    totalAllTime: number;
  };
  cards: {
    drawnInWindow: number;
    totalAllTime: number;
  };
  errors: {
    inWindow: number;
  };
  recentBets: BotAdminRecentBet[];
  recentCardDraws: BotAdminRecentCardDraw[];
  recentErrors: BotAdminErrorLog[];
  unreadContactCount?: number;
  portalOnlineNow?: number;
  generatedAt: string;
}

export interface BotAdminFeedsResponse {
  recentBets: BotAdminRecentBet[];
  recentCardDraws: BotAdminRecentCardDraw[];
  recentErrors: BotAdminErrorLog[];
  unreadContactCount?: number;
  portalOnlineNow?: number;
  fetchedAt: string;
}

export interface BotAdminServerRow {
  guildId: string;
  name: string;
  iconUrl: string;
  isLive: boolean;
  isActive: boolean;
  ownerInServer: boolean;
  userCount: number;
  totalBets: number;
  totalCardDraws: number;
  subscribedTeam: string;
  premiumEnabled: boolean;
  tarotExpansion: boolean;
  collegiateExpansion: boolean;
  syndicateExpansion: boolean;
  watchlistExpansion: boolean;
  broadcastAnnouncementsEnabled: boolean;
}

export interface BotAdminServersResponse {
  window: AdminActivityWindow;
  servers: BotAdminServerRow[];
  liveCount: number;
  disconnectedCount: number;
}

export interface BotAdminEntitlementUpdate {
  premiumEnabled?: boolean;
  tarotExpansion?: boolean;
  collegiateExpansion?: boolean;
  syndicateExpansion?: boolean;
  watchlistExpansion?: boolean;
}

export interface BroadcastTarget {
  guildId: string;
  guildName: string;
  iconUrl: string;
  ownerInServer: boolean;
  status: 'ready' | 'skipped';
  channelId: string;
  channelName: string;
  channelSource: 'bet' | 'watchlist' | 'system' | 'none';
  skipReason?: string;
}

export interface BroadcastTargetsResponse {
  targets: BroadcastTarget[];
  summary: {
    total: number;
    ready: number;
    skipped: number;
    bySource: {
      bet: number;
      watchlist: number;
      system: number;
    };
  };
}

export interface BroadcastJobResult {
  guildId: string;
  guildName: string;
  channelId: string;
  channelName: string;
  channelSource: string;
  status: 'sent' | 'failed' | 'skipped';
  error?: string;
}

export interface BroadcastJobStatus {
  jobId: string;
  status: 'running' | 'completed';
  format: 'embed' | 'text';
  title?: string;
  total: number;
  sent: number;
  failed: number;
  skipped: number;
  startedAt: string;
  completedAt?: string;
  results: BroadcastJobResult[];
}

export interface BroadcastHistoryItem {
  id: number;
  senderName: string;
  format: 'embed' | 'text';
  title: string;
  message: string;
  color: string;
  footer: string;
  totalTargets: number;
  sentCount: number;
  failedCount: number;
  skippedCount: number;
  createdAt: string;
}

export type ContactCategory = 'support' | 'bug' | 'feature' | 'billing' | 'privacy' | 'other';
export type ContactStatus = 'new' | 'read' | 'resolved';

export interface ContactMessageItem {
  id: number;
  category: ContactCategory;
  subject: string;
  message: string;
  contactName: string;
  contactEmail: string;
  discordUserId: string;
  discordUsername: string;
  guildId: string;
  guildName: string;
  status: ContactStatus;
  adminNotes: string;
  lastReplyText: string;
  lastRepliedAt?: string | null;
  createdAt: string;
}

export interface BotAdminContactResponse {
  messages: ContactMessageItem[];
  counts: {
    total: number;
    unread: number;
    open: number;
    resolved: number;
  };
}

export interface PortalOnlineNow {
  total: number;
  signedIn: number;
  publicVisitors: number;
  windowMinutes: number;
}

export interface PortalUsageSummary {
  dau: number;
  wau: number;
  mau: number;
  stickinessPercent: number;
  allTimeUsers: number;
  newUsersInWindow: number;
  returningUsersInWindow: number;
  loginsInWindow: number;
  pageViewsInWindow: number;
  actionsInWindow: number;
  publicShareViewsInWindow: number;
}

export interface PortalSeriesPoint {
  bucket: string;
  label: string;
  activeUsers: number;
  pageViews: number;
  actions: number;
  logins: number;
  publicShareViews: number;
}

export interface PortalTabStat {
  key: string;
  label: string;
  views: number;
  percent: number;
}

export interface PortalServerStat {
  guildId: string;
  guildName: string;
  views: number;
}

export interface PortalDeviceBreakdown {
  mobile: number;
  desktop: number;
  mobilePercent: number;
  desktopPercent: number;
}

export interface PortalRecentUser {
  userDiscordId: string;
  username: string;
  lastGuildId: string;
  lastGuildName: string;
  pageViewsToday: number;
  actionsToday: number;
  lastSeenAt: string;
  isOnline: boolean;
}

export interface BotAdminPortalUsage {
  window: AdminActivityWindow;
  timezone: string;
  onlineNow: PortalOnlineNow;
  summary: PortalUsageSummary;
  series: PortalSeriesPoint[];
  topTabs: PortalTabStat[];
  topServers: PortalServerStat[];
  devices: PortalDeviceBreakdown;
  recentPortalUsers: PortalRecentUser[];
  generatedAt: string;
}

export interface PublicStats {
  servers: number;
  users: number;
  liveDiscord: boolean;
  updatedAt: string;
}
