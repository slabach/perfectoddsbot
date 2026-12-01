package api

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"strings"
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
	}

	return &Server{
		Auth:     authMgr,
		Handlers: handlers.New(s, db, authMgr, baseURL),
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

	// Discord OAuth2 routes
	mux.HandleFunc("GET /auth/discord/login", a.HandleDiscordLogin)
	mux.HandleFunc("GET /auth/discord/callback", a.HandleDiscordCallback)
	mux.HandleFunc("GET /auth/logout", a.HandleLogout)
	mux.HandleFunc("POST /auth/logout", a.HandleLogout)
	mux.HandleFunc("GET /api/me", a.HandleMe)

	// Public read-only share endpoint (opt-in per server)
	mux.HandleFunc("GET /api/share/{token}", h.HandlePublicShare)

	// Authenticated user routes
	mux.HandleFunc("GET /api/guilds", a.RequireAuth(h.HandleListGuilds))
	mux.HandleFunc("GET /api/search", a.RequireAuth(h.HandleMediaSearch))
	mux.HandleFunc("GET /api/teams", a.RequireAuth(h.HandleListTeams))

	// Watchlist Console API
	mux.HandleFunc("GET /api/guilds/{id}/overview", a.RequireGuildMember(h.HandleGuildOverview))
	mux.HandleFunc("GET /api/guilds/{id}/lists", a.RequireGuildMember(h.HandleGetLists))
	mux.HandleFunc("POST /api/guilds/{id}/lists", a.RequireGuildAdmin(h.HandleCreateList))
	mux.HandleFunc("PATCH /api/guilds/{id}/lists/{listId}", a.RequireGuildAdmin(h.HandleUpdateList))
	mux.HandleFunc("DELETE /api/guilds/{id}/lists/{listId}", a.RequireGuildAdmin(h.HandleDeleteList))

	mux.HandleFunc("GET /api/guilds/{id}/items", a.RequireGuildMember(h.HandleGetItems))
	mux.HandleFunc("POST /api/guilds/{id}/items", a.RequireGuildMember(h.HandleAddItem))
	mux.HandleFunc("PATCH /api/guilds/{id}/items/{itemId}", a.RequireGuildAdmin(h.HandleUpdateItem))
	mux.HandleFunc("DELETE /api/guilds/{id}/items/{itemId}", a.RequireGuildMember(h.HandleDeleteItem))
	mux.HandleFunc("POST /api/guilds/{id}/items/{itemId}/rate", a.RequireGuildMember(h.HandleRateItem))

	mux.HandleFunc("POST /api/guilds/{id}/lists/{listId}/spin", a.RequireGuildAdmin(h.HandleTriggerSpin))

	mux.HandleFunc("GET /api/guilds/{id}/polls", a.RequireGuildMember(h.HandleGetPolls))
	mux.HandleFunc("POST /api/guilds/{id}/polls", a.RequireGuildAdmin(h.HandleCreatePoll))
	mux.HandleFunc("POST /api/guilds/{id}/polls/{pollId}/vote", a.RequireGuildMember(h.HandleVotePoll))
	mux.HandleFunc("POST /api/guilds/{id}/polls/{pollId}/close", a.RequireGuildAdmin(h.HandleClosePoll))

	mux.HandleFunc("GET /api/guilds/{id}/insights", a.RequireGuildMember(h.HandleGuildInsights))
	mux.HandleFunc("GET /api/guilds/{id}/activity", a.RequireGuildMember(h.HandleGuildActivity))

	// Admin Utilities: Export, Import, Members, Share Link, Danger Zone, Unified Settings
	mux.HandleFunc("GET /api/guilds/{id}/members", a.RequireGuildAdmin(h.HandleListGuildMembers))
	mux.HandleFunc("GET /api/guilds/{id}/export", a.RequireGuildAdmin(h.HandleExportWatchlist))
	mux.HandleFunc("POST /api/guilds/{id}/import", a.RequireGuildAdmin(h.HandleImportWatchlist))
	mux.HandleFunc("POST /api/guilds/{id}/share-link", a.RequireGuildAdmin(h.HandleGenerateShareLink))
	mux.HandleFunc("DELETE /api/guilds/{id}/share-link", a.RequireGuildAdmin(h.HandleRevokeShareLink))
	mux.HandleFunc("DELETE /api/guilds/{id}/danger/watchlist", a.RequireGuildAdmin(h.HandleDangerWipeWatchlist))
	mux.HandleFunc("GET /api/guilds/{id}/settings", a.RequireGuildAdmin(h.HandleGetSettings))
	mux.HandleFunc("PATCH /api/guilds/{id}/settings", a.RequireGuildAdmin(h.HandleUpdateSettings))

	// Existing PerfectOddsBot Console API (Leaderboard, Betting, Cards)
	mux.HandleFunc("GET /api/guilds/{id}/leaderboard", a.RequireGuildMember(h.HandleGuildLeaderboard))
	mux.HandleFunc("GET /api/guilds/{id}/bets", a.RequireGuildMember(h.HandleGuildBets))
	mux.HandleFunc("POST /api/guilds/{id}/bets", a.RequireGuildAdmin(h.HandleCreateWebBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/rating-ou", a.RequireGuildAdmin(h.HandleCreateRatingOUBet))
	mux.HandleFunc("GET /api/guilds/{id}/sports/cfb/games", a.RequireGuildMember(h.HandleListCFBGames))
	mux.HandleFunc("GET /api/guilds/{id}/sports/cbb/games", a.RequireGuildMember(h.HandleListCBBGames))
	mux.HandleFunc("POST /api/guilds/{id}/bets/cfb", a.RequireGuildMember(h.HandleCreateCFBBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/cbb", a.RequireGuildMember(h.HandleCreateCBBBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/wager", a.RequireGuildMember(h.HandlePlaceWebBetWager))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/resolve", a.RequireGuildAdmin(h.HandleResolveWebBet))
	mux.HandleFunc("POST /api/guilds/{id}/bets/{betId}/auto-resolve", a.RequireGuildAdmin(h.HandleAutoResolveRatingBet))
	mux.HandleFunc("GET /api/guilds/{id}/cards", a.RequireGuildMember(h.HandleGuildCards))

	// Embedded React SPA fallback
	mux.Handle("/", spaHandler())

	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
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
	}

	go func() {
		log.Printf("PerfectOddsBot API & web console listening on :%s", port)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("API server error: %v", err)
		}
	}()
}
