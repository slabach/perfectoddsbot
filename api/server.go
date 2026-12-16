package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"perfectOddsBot/api/analytics"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type Server struct {
	Auth     *auth.Manager
	Handlers *handlers.Handler
}

func cleanEnv(key string) string {
	return strings.Trim(strings.TrimSpace(os.Getenv(key)), `"'`)
}

func NewServer(s *discordgo.Session, db *gorm.DB) *Server {
	secret := cleanEnv("SESSION_SECRET")
	if secret == "" {
		secret = auth.RandomHex(32)
		log.Println("Warning: SESSION_SECRET not set; using ephemeral in-memory secret for web sessions")
	}

	baseURL := strings.TrimRight(cleanEnv("WEB_BASE_URL"), "/")

	authMgr := &auth.Manager{
		Session:       s,
		DB:            db,
		HTTPClient:    &http.Client{Timeout: 10 * time.Second},
		BaseURL:       baseURL,
		ClientID:      cleanEnv("DISCORD_CLIENT_ID"),
		ClientSecret:  cleanEnv("DISCORD_CLIENT_SECRET"),
		SessionSecret: []byte(secret),
		BotAdminIDs:   auth.ParseBotAdminIDs(cleanEnv("BOT_ADMIN_DISCORD_ID")),
	}

	h := handlers.New(s, db, authMgr, baseURL)
	if h.Tracker != nil && db != nil {
		h.Tracker.StartBackgroundFlush(analytics.DefaultFlushEvery)
		authMgr.OnLogin = func(userID, username string) {
			h.Tracker.RecordLogin(userID, username)
		}
	}

	return &Server{
		Auth:     authMgr,
		Handlers: h,
	}
}

func (srv *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	h := srv.Handlers
	a := srv.Auth

	// Health check (for Railway)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// Discord OAuth2 & Activity routes
	mux.HandleFunc("GET /auth/discord/login", a.HandleDiscordLogin)
	mux.HandleFunc("GET /auth/discord/callback", a.HandleDiscordCallback)
	mux.HandleFunc("POST /auth/logout", a.HandleLogout)
	mux.HandleFunc("GET /api/me", a.HandleMe)
	mux.HandleFunc("GET /api/activity/config", a.HandleActivityConfig)
	mux.HandleFunc("POST /api/auth/activity/token", a.HandleActivityToken)
	mux.HandleFunc("GET /api/media-proxy", h.HandleMediaProxy)

	// Public read-only share endpoint (opt-in per server), public stats, Contact form & portal telemetry beacon
	mux.HandleFunc("GET /api/share/{token}", h.HandlePublicShare)
	mux.HandleFunc("GET /api/public/stats", h.HandlePublicStats)
	mux.HandleFunc("POST /api/contact", h.HandleSubmitContact)
	mux.HandleFunc("POST /api/portal/track", h.HandlePortalTrack)

	// Authenticated user routes
	mux.HandleFunc("GET /api/guilds", a.RequireAuth(h.HandleListGuilds))
	mux.HandleFunc("GET /api/search", a.RequireAuth(h.HandleMediaSearch))
	mux.HandleFunc("GET /api/teams", a.RequireAuth(h.HandleListTeams))

	// Authenticated User Support Tickets / Inbox
	mux.HandleFunc("GET /api/tickets", a.RequireAuth(h.HandleListMyTickets))
	mux.HandleFunc("GET /api/tickets/{id}", a.RequireAuth(h.HandleGetMyTicket))
	mux.HandleFunc("POST /api/tickets/{id}/replies", a.RequireAuth(h.HandleReplyMyTicket))
	mux.HandleFunc("PATCH /api/tickets/{id}", a.RequireAuth(h.HandleUpdateMyTicket))
	mux.HandleFunc("GET /api/tickets/{id}/attachments/{attachmentId}", a.RequireAuth(h.HandleGetTicketAttachment))

	// Watchlist Console API (gated on guild.WatchlistExpansion)
	mux.HandleFunc("GET /api/guilds/{id}/overview", a.RequireGuildMember(h.HandleGuildOverview))
	mux.HandleFunc("GET /api/guilds/{id}/lists", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGetLists)))
	mux.HandleFunc("POST /api/guilds/{id}/lists", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleCreateList)))
	mux.HandleFunc("PATCH /api/guilds/{id}/lists/{listId}", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleUpdateList)))
	mux.HandleFunc("DELETE /api/guilds/{id}/lists/{listId}", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleDeleteList)))

	mux.HandleFunc("GET /api/guilds/{id}/items", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGetItems)))
	mux.HandleFunc("POST /api/guilds/{id}/items", a.RequireGuildMember(requireWatchlistEnabled(h.HandleAddItem)))
	mux.HandleFunc("PATCH /api/guilds/{id}/items/{itemId}", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleUpdateItem)))
	mux.HandleFunc("DELETE /api/guilds/{id}/items/{itemId}", a.RequireGuildMember(requireWatchlistEnabled(h.HandleDeleteItem)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/rate", a.RequireGuildMember(requireWatchlistEnabled(h.HandleRateItem)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/boost", a.RequireGuildMember(requireWatchlistEnabled(h.HandleBoostWatchlistItem)))
	mux.HandleFunc("GET /api/guilds/{id}/items/{itemId}/community-reviews", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGetCommunityReviews)))
	mux.HandleFunc("GET /api/guilds/{id}/items/{itemId}/club", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGetItemClub)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/club/sync-season", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleSyncTVSeason)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/club/checkpoints", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleCreateBookCheckpoints)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/club/advance", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleAdvanceClubMilestone)))
	mux.HandleFunc("PATCH /api/guilds/{id}/items/{itemId}/club/schedule", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleUpdateClubSchedule)))
	mux.HandleFunc("POST /api/guilds/{id}/milestones/{milestoneId}/progress", a.RequireGuildMember(requireWatchlistEnabled(h.HandleMilestoneProgress)))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/reading-progress", a.RequireGuildMember(requireWatchlistEnabled(h.HandleUpdateReadingProgress)))

	mux.HandleFunc("POST /api/guilds/{id}/lists/{listId}/spin", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleTriggerSpin)))

	mux.HandleFunc("GET /api/guilds/{id}/polls", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGetPolls)))
	mux.HandleFunc("POST /api/guilds/{id}/polls", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleCreatePoll)))
	mux.HandleFunc("POST /api/guilds/{id}/polls/{pollId}/vote", a.RequireGuildMember(requireWatchlistEnabled(h.HandleVotePoll)))
	mux.HandleFunc("POST /api/guilds/{id}/polls/{pollId}/close", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleClosePoll)))

	mux.HandleFunc("GET /api/guilds/{id}/insights", a.RequireGuildMember(requireWatchlistEnabled(h.HandleGuildInsights)))
	mux.HandleFunc("GET /api/guilds/{id}/activity", a.RequireGuildMember(h.HandleGuildActivity))

	// Admin Utilities: Export, Import, Members, Share Link, Danger Zone, Unified Settings
	mux.HandleFunc("GET /api/guilds/{id}/members", a.RequireGuildAdmin(h.HandleListGuildMembers))
	mux.HandleFunc("GET /api/guilds/{id}/export", a.RequireGuildAdmin(h.HandleExportWatchlist))
	mux.HandleFunc("POST /api/guilds/{id}/import", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleImportWatchlist)))
	mux.HandleFunc("POST /api/guilds/{id}/share-link", a.RequireGuildAdmin(h.HandleGenerateShareLink))
	mux.HandleFunc("DELETE /api/guilds/{id}/share-link", a.RequireGuildAdmin(h.HandleRevokeShareLink))
	mux.HandleFunc("DELETE /api/guilds/{id}/danger/watchlist", a.RequireGuildAdmin(h.HandleDangerWipeWatchlist))
	mux.HandleFunc("DELETE /api/guilds/{id}/danger/server", a.RequireGuildAdmin(h.HandleDangerWipeServer))
	mux.HandleFunc("GET /api/guilds/{id}/settings", a.RequireGuildAdmin(h.HandleGetSettings))
	mux.HandleFunc("PATCH /api/guilds/{id}/settings", a.RequireGuildAdmin(h.HandleUpdateSettings))
	mux.HandleFunc("POST /api/guilds/{id}/sport-subscriptions", a.RequireGuildAdmin(h.HandleAddSportSubscription))
	mux.HandleFunc("DELETE /api/guilds/{id}/sport-subscriptions/{subId}", a.RequireGuildAdmin(h.HandleRemoveSportSubscription))
	mux.HandleFunc("POST /api/guilds/{id}/points/give", a.RequireGuildAdmin(h.HandleGivePoints))
	mux.HandleFunc("POST /api/guilds/{id}/points/reset", a.RequireGuildAdmin(h.HandleResetPoints))
	mux.HandleFunc("POST /api/guilds/{id}/premium/start-trial", a.RequireGuildAdmin(h.HandleStartPremiumTrial))
	mux.HandleFunc("POST /api/guilds/{id}/integrity-alerts/{alertId}/dismiss", a.RequireGuildAdmin(h.HandleDismissIntegrityAlert))
	mux.HandleFunc("POST /api/guilds/{id}/integrity-alerts/dismiss-all", a.RequireGuildAdmin(h.HandleDismissAllIntegrityAlerts))

	// Existing PerfectOddsBot Console API (Leaderboard, Competitions, Betting, Cards)
	mux.HandleFunc("GET /api/guilds/{id}/leaderboard", a.RequireGuildMember(h.HandleGuildLeaderboard))
	mux.HandleFunc("GET /api/guilds/{id}/roles", a.RequireGuildAdmin(h.HandleGetGuildRoles))
	mux.HandleFunc("GET /api/guilds/{id}/competitions", a.RequireGuildMember(h.HandleGetCompetitions))
	mux.HandleFunc("POST /api/guilds/{id}/competitions", a.RequireGuildAdmin(h.HandleStartCompetition))
	mux.HandleFunc("POST /api/guilds/{id}/competitions/legacy", a.RequireGuildAdmin(h.HandleAddLegacyCompetition))
	mux.HandleFunc("PATCH /api/guilds/{id}/competitions/legacy/{compId}", a.RequireGuildAdmin(h.HandleUpdateLegacyCompetition))
	mux.HandleFunc("POST /api/guilds/{id}/competitions/{compId}/end", a.RequireGuildAdmin(h.HandleEndCompetition))
	mux.HandleFunc("DELETE /api/guilds/{id}/competitions/{compId}", a.RequireGuildAdmin(h.HandleDeleteOrCancelCompetition))
	mux.HandleFunc("GET /api/guilds/{id}/bets", a.RequireGuildMember(h.HandleGuildBets))
	mux.HandleFunc("GET /api/guilds/{id}/my-bets", a.RequireGuildMember(h.HandleMyBets))
	mux.HandleFunc("POST /api/guilds/{id}/parlays", a.RequireGuildMember(h.HandleCreateWebParlay))
	mux.HandleFunc("POST /api/guilds/{id}/bets", a.RequireGuildMember(h.HandleCreateWebBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/rating-ou", a.RequireGuildAdmin(requireWatchlistEnabled(h.HandleCreateRatingOUBet)))
	mux.HandleFunc("GET /api/guilds/{id}/sports/cfb/games", a.RequireGuildMember(h.HandleListCFBGames))
	mux.HandleFunc("GET /api/guilds/{id}/sports/cbb/games", a.RequireGuildMember(h.HandleListCBBGames))
	mux.HandleFunc("GET /api/guilds/{id}/sports/{sport}/games", a.RequireGuildMember(h.HandleListSportsGames))
	mux.HandleFunc("POST /api/guilds/{id}/sports/{sport}/bets", a.RequireGuildMember(h.HandleCreateSportsBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/cfb", a.RequireGuildMember(h.HandleCreateCFBBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/cbb", a.RequireGuildMember(h.HandleCreateCBBBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/wager", a.RequireGuildMember(h.HandlePlaceWebBetWager))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/lock", a.RequireGuildMember(h.HandleLockWebBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/resolve", a.RequireGuildMember(h.HandleResolveWebBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/auto-resolve", a.RequireGuildAdmin(h.HandleAutoResolveRatingBet))
	mux.HandleFunc("GET /api/guilds/{id}/cards", a.RequireGuildMember(h.HandleGuildCards))
	mux.HandleFunc("POST /api/guilds/{id}/cards/draw", a.RequireGuildMember(h.HandleDrawCard))
	mux.HandleFunc("POST /api/guilds/{id}/cards/draw/resolve", a.RequireGuildMember(h.HandleResolveCardDraw))
	mux.HandleFunc("POST /api/guilds/{id}/cards/store/buy", a.RequireGuildMember(h.HandleBuyStoreCard))
	mux.HandleFunc("GET /api/guilds/{id}/cards/play-options/{cardId}", a.RequireGuildMember(h.HandleGetPlayCardOptions))
	mux.HandleFunc("POST /api/guilds/{id}/cards/play", a.RequireGuildMember(h.HandlePlayCard))
	mux.HandleFunc("GET /api/guilds/{id}/marketplace", a.RequireGuildMember(h.HandleGetMarketplace))
	mux.HandleFunc("POST /api/guilds/{id}/marketplace/listings", a.RequireGuildMember(h.HandleCreateMarketListing))
	mux.HandleFunc("POST /api/guilds/{id}/marketplace/listings/{listingId}/buy", a.RequireGuildMember(h.HandleBuyMarketListing))
	mux.HandleFunc("DELETE /api/guilds/{id}/marketplace/listings/{listingId}", a.RequireGuildMember(h.HandleCancelMarketListing))
	mux.HandleFunc("GET /api/guilds/{id}/cards/custom", a.RequireGuildMember(h.HandleListCustomCards))
	mux.HandleFunc("POST /api/guilds/{id}/cards/custom", a.RequireGuildAdmin(h.HandleCreateCustomCard))
	mux.HandleFunc("PATCH /api/guilds/{id}/cards/custom/{customCardId}", a.RequireGuildAdmin(h.HandleUpdateCustomCard))
	mux.HandleFunc("DELETE /api/guilds/{id}/cards/custom/{customCardId}", a.RequireGuildAdmin(h.HandleDeleteCustomCard))

	// Store 2.0 & Core Economy (Daily Check-In, Tip)
	mux.HandleFunc("GET /api/guilds/{id}/store", a.RequireGuildMember(h.HandleGetStore))
	mux.HandleFunc("POST /api/guilds/{id}/store/buy", a.RequireGuildMember(h.HandleBuyStoreItem))
	mux.HandleFunc("POST /api/guilds/{id}/store/items", a.RequireGuildAdmin(h.HandleCreateStoreItem))
	mux.HandleFunc("PATCH /api/guilds/{id}/store/items/{itemId}", a.RequireGuildAdmin(h.HandleUpdateStoreItem))
	mux.HandleFunc("DELETE /api/guilds/{id}/store/items/{itemId}", a.RequireGuildAdmin(h.HandleDeleteStoreItem))
	mux.HandleFunc("PUT /api/guilds/{id}/store/utilities/{refKey}", a.RequireGuildAdmin(h.HandleUpdateUtility))
	mux.HandleFunc("PUT /api/guilds/{id}/store/cards/{cardId}", a.RequireGuildAdmin(h.HandleUpdateCardOverride))
	mux.HandleFunc("GET /api/guilds/{id}/store/purchases", a.RequireGuildMember(h.HandleListStorePurchases))

	// Two-Mode Server Brackets + Auto-Synced Sports Playoff Brackets [Pro]
	mux.HandleFunc("GET /api/guilds/{id}/brackets", a.RequireGuildMember(h.HandleListBrackets))
	mux.HandleFunc("POST /api/guilds/{id}/brackets", a.RequireGuildAdmin(h.HandleCreateBracket))
	mux.HandleFunc("GET /api/guilds/{id}/brackets/sports-templates", a.RequireGuildMember(h.HandleListSportsBracketTemplates))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/sports", a.RequireGuildAdmin(h.HandleLaunchSportsBracket))
	mux.HandleFunc("GET /api/guilds/{id}/brackets/{bracketId}", a.RequireGuildMember(h.HandleGetBracket))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/start", a.RequireGuildAdmin(h.HandleStartBracket))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/matches/{matchId}/vote", a.RequireGuildMember(h.HandleVoteBracketMatch))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/matches/{matchId}/advance", a.RequireGuildAdmin(h.HandleAdvanceBracketMatch))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/close-round", a.RequireGuildAdmin(h.HandleCloseBracketRound))
	mux.HandleFunc("GET /api/guilds/{id}/brackets/{bracketId}/matches/{matchId}/sports-lines", a.RequireGuildMember(h.HandleGetBracketMatchSportsLines))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/matches/{matchId}/bet", a.RequireGuildMember(h.HandleOpenBracketMatchBet))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/rounds/{round}/bets", a.RequireGuildAdmin(h.HandleOpenBracketRoundBets))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/futures", a.RequireGuildAdmin(h.HandleOpenBracketFutures))
	mux.HandleFunc("POST /api/guilds/{id}/brackets/{bracketId}/challenge", a.RequireGuildMember(h.HandleSubmitBracketChallenge))
	mux.HandleFunc("DELETE /api/guilds/{id}/brackets/{bracketId}", a.RequireGuildAdmin(h.HandleDeleteBracket))
	mux.HandleFunc("POST /api/guilds/{id}/store/purchases/{purchaseId}/fulfill", a.RequireGuildAdmin(h.HandleFulfillPurchase))
	mux.HandleFunc("POST /api/guilds/{id}/store/purchases/{purchaseId}/refund", a.RequireGuildAdmin(h.HandleRefundPurchase))
	mux.HandleFunc("GET /api/guilds/{id}/daily", a.RequireGuildMember(h.HandleGetDaily))
	mux.HandleFunc("POST /api/guilds/{id}/daily/claim", a.RequireGuildMember(h.HandleClaimDaily))
	mux.HandleFunc("POST /api/guilds/{id}/tip", a.RequireGuildMember(h.HandleTip))
	mux.HandleFunc("GET /api/guilds/{id}/quests", a.RequireGuildMember(h.HandleGetWeeklyQuests))
	mux.HandleFunc("POST /api/guilds/{id}/quests/{questId}/claim", a.RequireGuildMember(h.HandleClaimWeeklyQuest))
	mux.HandleFunc("POST /api/guilds/{id}/quests/{questId}/reroll", a.RequireGuildMember(h.HandleRerollWeeklyQuest))
	mux.HandleFunc("POST /api/guilds/{id}/economy/test-drop", a.RequireGuildAdmin(h.HandleTestChatDrop))

	// Owner-only Bot Admin Dashboard API (fails closed unless BOT_ADMIN_DISCORD_ID matches)
	mux.HandleFunc("GET /api/bot-admin/overview", a.RequireBotAdmin(h.HandleBotAdminOverview))
	mux.HandleFunc("GET /api/bot-admin/feeds", a.RequireBotAdmin(h.HandleBotAdminFeeds))
	mux.HandleFunc("GET /api/bot-admin/servers", a.RequireBotAdmin(h.HandleBotAdminServers))
	mux.HandleFunc("GET /api/bot-admin/servers/{guildId}/channels", a.RequireBotAdmin(h.HandleBotAdminServerChannels))
	mux.HandleFunc("PATCH /api/bot-admin/servers/{guildId}/entitlements", a.RequireBotAdmin(h.HandleBotAdminUpdateEntitlements))
	mux.HandleFunc("POST /api/bot-admin/welcome/test", a.RequireBotAdmin(h.HandleBotAdminWelcomeTest))
	mux.HandleFunc("GET /api/bot-admin/broadcast/targets", a.RequireBotAdmin(h.HandleBotAdminBroadcastTargets))
	mux.HandleFunc("POST /api/bot-admin/broadcast/test", a.RequireBotAdmin(h.HandleBotAdminBroadcastTest))
	mux.HandleFunc("POST /api/bot-admin/broadcast/send", a.RequireBotAdmin(h.HandleBotAdminBroadcastSend))
	mux.HandleFunc("GET /api/bot-admin/broadcast/jobs/{jobId}", a.RequireBotAdmin(h.HandleBotAdminBroadcastJobStatus))
	mux.HandleFunc("GET /api/bot-admin/broadcast/history", a.RequireBotAdmin(h.HandleBotAdminBroadcastHistory))
	mux.HandleFunc("GET /api/bot-admin/contact", a.RequireBotAdmin(h.HandleBotAdminListContact))
	mux.HandleFunc("GET /api/bot-admin/contact/{id}", a.RequireBotAdmin(h.HandleBotAdminGetContact))
	mux.HandleFunc("PATCH /api/bot-admin/contact/{id}", a.RequireBotAdmin(h.HandleBotAdminUpdateContact))
	mux.HandleFunc("POST /api/bot-admin/contact/{id}/replies", a.RequireBotAdmin(h.HandleBotAdminReplyContact))
	mux.HandleFunc("POST /api/bot-admin/contact/{id}/reply-dm", a.RequireBotAdmin(h.HandleBotAdminReplyContactDM))
	mux.HandleFunc("GET /api/bot-admin/contact/{id}/attachments/{attachmentId}", a.RequireBotAdmin(h.HandleGetTicketAttachment))
	mux.HandleFunc("DELETE /api/bot-admin/contact/{id}", a.RequireBotAdmin(h.HandleBotAdminDeleteContact))
	mux.HandleFunc("GET /api/bot-admin/portal-usage", a.RequireBotAdmin(h.HandleBotAdminPortalUsage))
	mux.HandleFunc("GET /api/bot-admin/sports-brackets", a.RequireBotAdmin(h.HandleBotAdminListSportsBrackets))
	mux.HandleFunc("POST /api/bot-admin/sports-brackets/sync", a.RequireBotAdmin(h.HandleBotAdminSyncSportsBracket))
	mux.HandleFunc("POST /api/bot-admin/sports-brackets/demo", a.RequireBotAdmin(h.HandleBotAdminSeedDemoSportsBracket))
	mux.HandleFunc("POST /api/bot-admin/sports-brackets/{templateId}/match", a.RequireBotAdmin(h.HandleBotAdminUpdateSportsBracketMatch))
	mux.HandleFunc("DELETE /api/bot-admin/sports-brackets/{templateId}", a.RequireBotAdmin(h.HandleBotAdminDeleteSportsBracket))

	var db *gorm.DB
	var baseURL, clientID string
	var tracker *analytics.Tracker
	if h != nil {
		db = h.DB
		tracker = h.Tracker
	}
	if a != nil {
		baseURL = a.BaseURL
		clientID = a.ClientID
	}

	// Embedded React SPA fallback
	mux.Handle("/", spaHandler(db, baseURL))

	return gzipMiddleware(securityHeaders(csrfOriginCheck(baseURL, clientID, portalActivityMiddleware(a, tracker, mux))))
}

func portalActivityMiddleware(a *auth.Manager, tracker *analytics.Tracker, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tracker != nil && a != nil &&
			(r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodDelete) &&
			strings.HasPrefix(r.URL.Path, "/api/guilds/") {
			if sess, vErr := a.SessionFromRequest(r); vErr == nil && sess != nil && !a.IsBotAdmin(sess.UserID) {
				// Path shape: /api/guilds/{guildId}/...
				rest := strings.TrimPrefix(r.URL.Path, "/api/guilds/")
				guildID := strings.SplitN(rest, "/", 2)[0]
				name := sess.DisplayName
				if name == "" {
					name = sess.Username
				}
				tracker.RecordAction(sess.UserID, name, guildID)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func requireWatchlistEnabled(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		gCtx := auth.GetGuildCtx(r)
		if gCtx != nil && gCtx.Guild != nil && !gCtx.Guild.WatchlistExpansion {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Watchlist features are disabled for this server"}`))
			return
		}
		next(w, r)
	}
}

func hasSessionCookie(r *http.Request) bool {
	if r == nil {
		return false
	}
	cookie, err := r.Cookie(auth.SessionCookieName)
	return err == nil && cookie != nil && cookie.Value != ""
}

func csrfOriginCheck(baseURL string, clientID string, next http.Handler) http.Handler {
	activityOrigin := ""
	if cid := strings.TrimSpace(clientID); cid != "" {
		activityOrigin = "https://" + cid + ".discordsays.com"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodDelete || r.Method == http.MethodPut {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			isActivityOrigin := activityOrigin != "" && origin != "" && strings.EqualFold(origin, activityOrigin)
			isBearerOnly := auth.HasBearerToken(r) && !hasSessionCookie(r)

			if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" && sfs != "none" && !isActivityOrigin && !isBearerOnly {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"Cross-site request blocked"}`))
				return
			}
			if origin != "" && !isActivityOrigin {
				expected := strings.TrimRight(auth.RequestBaseURL(r, baseURL), "/")
				if origURL, err := url.Parse(origin); err != nil || origURL.Scheme == "" || origURL.Host == "" ||
					!strings.EqualFold(origURL.Scheme+"://"+origURL.Host, expected) {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"error":"Invalid request origin"}`))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		return gzip.NewWriter(io.Discard)
	},
}

func isCompressibleContentType(ct string) bool {
	if ct == "" {
		return false
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	return strings.HasPrefix(mediaType, "text/") ||
		mediaType == "application/javascript" ||
		mediaType == "application/json" ||
		mediaType == "application/xml" ||
		mediaType == "image/svg+xml"
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	decided     bool
	compress    bool
	acceptsGzip bool
}

func (g *gzipResponseWriter) decide(statusCode int, sniff []byte) {
	if g.decided {
		return
	}
	g.decided = true

	ct := g.Header().Get("Content-Type")
	if ct == "" && len(sniff) > 0 {
		ct = http.DetectContentType(sniff)
		g.Header().Set("Content-Type", ct)
	}

	if !isCompressibleContentType(ct) {
		return
	}

	// Mark Vary: Accept-Encoding on compressible responses for caches/proxies.
	if !strings.Contains(strings.ToLower(g.Header().Get("Vary")), "accept-encoding") {
		g.Header().Add("Vary", "Accept-Encoding")
	}

	if !g.acceptsGzip ||
		statusCode == http.StatusNoContent ||
		statusCode == http.StatusNotModified ||
		g.Header().Get("Content-Encoding") != "" {
		return
	}

	g.compress = true
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	gz := gzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(g.ResponseWriter)
	g.gz = gz
}

func (g *gzipResponseWriter) WriteHeader(statusCode int) {
	g.decide(statusCode, nil)
	g.ResponseWriter.WriteHeader(statusCode)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.decided {
		g.decide(http.StatusOK, b)
	}
	if g.compress && g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if g.compress && g.gz != nil {
		_ = g.gz.Flush()
	}
	if flusher, ok := g.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		acceptsGzip := strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip")
		gw := &gzipResponseWriter{
			ResponseWriter: w,
			acceptsGzip:    acceptsGzip,
		}
		defer func() {
			if gw.gz != nil {
				_ = gw.gz.Close()
				gw.gz.Reset(io.Discard)
				gzipWriterPool.Put(gw.gz)
			}
		}()
		next.ServeHTTP(gw, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "frame-ancestors https://discord.com https://*.discord.com https://*.discordsays.com")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// StartServer launches the embedded API & web console HTTP server in the background on :$PORT (default :8080).
func StartServer(s *discordgo.Session, db *gorm.DB) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("WEB_ENABLED")), "false") {
		log.Println("Web console explicitly disabled via WEB_ENABLED=false")
		return
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	srv := NewServer(s, db)
	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("PerfectOddsBot API & web console listening on :%s", port)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("API server error: %v", err)
		}
	}()
}
