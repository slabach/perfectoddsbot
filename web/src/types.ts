export interface UserProfile {
  id: string;
  username: string;
  displayName: string;
  avatarUrl: string;
}

export interface AuthState {
  authenticated: boolean;
  oauthConfigured: boolean;
  user?: UserProfile;
}

export interface MutualGuild {
  id: string;
  name: string;
  iconUrl: string;
  isOwner: boolean;
  isAdmin: boolean;
}

export interface GuildOverview {
  guild: {
    id: string;
    name: string;
    iconUrl: string;
    isAdmin: boolean;
    isOwner: boolean;
    premiumEnabled: boolean;
    watchlistExpansion: boolean;
    shareUrl: string;
  };
  counts: {
    titles: number;
    lists: number;
    polls: number;
    activeBets: number;
  };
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
}

export interface TeamOption {
  name: string;
  mascot: string;
  conference: string;
  abbreviation: string;
  logoUrl: string;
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
    pointsPerMessage: number;
    startingPoints: number;
    cardDrawingEnabled: boolean;
    premiumEnabled: boolean;
    subscribedTeam: string;
    tarotExpansion: boolean;
    collegiateExpansion: boolean;
    syndicateExpansion: boolean;
  };
  channels: Array<{ id: string; name: string }>;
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
  cfbdId?: string | null;
  espnId?: string | null;
  closesAt?: string | null;
  createdAt: string;
  myEntries: Array<{ id: number; option: number; amount: number }>;
}

export interface SportsGameOption {
  sport: 'cfb' | 'cbb';
  gameId: string;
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
  expansion: string;
  expiresAt?: string | null;
}

export interface CardHistoryItem {
  ID: number;
  CardName: string;
  PlayedByUserID: string;
  TargetUserID: string;
  PointsDelta: number;
  CreatedAt: string;
}
