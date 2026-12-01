package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"perfectOddsBot/models"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openAPITestMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func TestSessionSigningAndVerification(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key-32-bytes-long!!!"),
		BaseURL:       "https://bot.perfectfall.com",
	}

	orig := &auth.SessionData{
		UserID:      "12345",
		Username:    "byron",
		DisplayName: "Byron",
		AccessToken: "tok_abc",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}

	signed, err := mgr.SignSession(orig)
	if err != nil {
		t.Fatalf("SignSession error: %v", err)
	}

	got, err := mgr.VerifySession(signed)
	if err != nil {
		t.Fatalf("VerifySession error: %v", err)
	}
	if got.UserID != orig.UserID || got.DisplayName != orig.DisplayName {
		t.Errorf("round-trip mismatch: got %+v", got)
	}

	if _, err := mgr.VerifySession(signed + "x"); err == nil {
		t.Errorf("expected error for tampered session token")
	}

	expired := &auth.SessionData{UserID: "1", ExpiresAt: time.Now().Add(-time.Minute).Unix()}
	expTok, _ := mgr.SignSession(expired)
	if _, err := mgr.VerifySession(expTok); err == nil {
		t.Errorf("expected error for expired session")
	}
}

func TestHealthAndAuthMiddleware(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		ClientID:      "cid",
		ClientSecret:  "csec",
		BaseURL:       "https://bot.perfectfall.com",
	}
	srv := &Server{
		Auth:     mgr,
		Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL),
	}
	handler := srv.Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	var meResp map[string]interface{}
	_ = json.NewDecoder(rec.Body).Decode(&meResp)
	if meResp["authenticated"] != false || meResp["oauthConfigured"] != true {
		t.Errorf("unexpected unauthenticated /api/me: %+v", meResp)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/guilds", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("/api/guilds without cookie = %d, want 401", rec.Code)
	}

	tok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "999",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	meResp = map[string]interface{}{}
	_ = json.NewDecoder(rec.Body).Decode(&meResp)
	if meResp["authenticated"] != true {
		t.Errorf("expected authenticated=true with valid cookie, got %+v", meResp)
	}
}

func TestComputeGuildInsights(t *testing.T) {
	now := time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC)
	items := []models.WatchlistItem{
		{
			ID: 1, Title: "Fight Club", MediaType: models.MediaTypeMovie, Status: models.WatchlistStatusWatched,
			ExternalRating: 8.8, GenresJSON: `["Drama","Thriller"]`, ProvidersJSON: `{"flatrate":["Hulu"]}`,
			AddedByUsername: "Byron",
		},
		{
			ID: 2, Title: "Dune", MediaType: models.MediaTypeMovie, Status: models.WatchlistStatusUnwatched,
			ExternalRating: 8.1, GenresJSON: `["Sci-Fi","Drama"]`, ProvidersJSON: `{"flatrate":["Max","Hulu"]}`,
			AddedByUsername: "Byron",
		},
		{
			ID: 3, Title: "Breaking Bad", MediaType: models.MediaTypeTV, Status: models.WatchlistStatusUnwatched,
			ExternalRating: 9.2, GenresJSON: `["Crime","Drama"]`, ProvidersJSON: `{"flatrate":["Netflix"]}`,
			AddedByUsername: "Frog",
		},
	}
	items[0].CreatedAt = time.Date(2026, time.November, 18, 0, 0, 0, 0, time.UTC)
	items[1].CreatedAt = time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	items[2].CreatedAt = time.Date(2026, time.November, 5, 0, 0, 0, 0, time.UTC)

	ratings := []models.WatchlistRating{
		{WatchlistItemID: 1, UserDiscordID: "u1", Username: "Byron", Score: 9.5},
	}

	ins := handlers.ComputeGuildInsights(items, ratings, now)
	if ins.TotalTitles != 3 || ins.WatchedTitles != 1 || ins.WatchedPercent != 33 {
		t.Errorf("unexpected totals: %+v", ins)
	}
	if ins.MoviesCount != 2 || ins.TVCount != 1 || ins.ContributorsCount != 2 || ins.AddedThisMonth != 2 {
		t.Errorf("unexpected breakdown: movies=%d tv=%d contrib=%d month=%d", ins.MoviesCount, ins.TVCount, ins.ContributorsCount, ins.AddedThisMonth)
	}
	if len(ins.TopGenres) == 0 || ins.TopGenres[0].Label != "Drama" || ins.TopGenres[0].Count != 3 {
		t.Errorf("expected Drama as top genre (3), got %+v", ins.TopGenres)
	}
	if len(ins.TopStreaming) == 0 || ins.TopStreaming[0].Label != "Hulu" || ins.TopStreaming[0].Count != 2 {
		t.Errorf("expected Hulu as top streaming service (2), got %+v", ins.TopStreaming)
	}
	if len(ins.WaitingLongest) != 2 || ins.WaitingLongest[0].Title != "Dune" {
		t.Errorf("expected Dune as oldest unwatched, got %+v", ins.WaitingLongest)
	}
	if ins.ServerRatedTitlesCount != 1 || ins.ServerAverageRating != 9.5 || len(ins.HighestServerRated) != 1 || ins.HighestServerRated[0].Title != "Fight Club" {
		t.Errorf("unexpected server rating insights: count=%d avg=%v top=%+v", ins.ServerRatedTitlesCount, ins.ServerAverageRating, ins.HighestServerRated)
	}
	if ins.ExternalRatedTitlesCount != 3 || len(ins.HighestExternalRated) != 3 || ins.HighestExternalRated[0].Title != "Breaking Bad" {
		t.Errorf("unexpected external rating insights: count=%d top=%+v", ins.ExternalRatedTitlesCount, ins.HighestExternalRated)
	}
}

func TestParseWatchlistImportJSON(t *testing.T) {
	raw := []byte(`{
		"type": "watchlist_full_export",
		"version": 1,
		"watchlist": [
			{
				"Name": "Blade Runner 2049",
				"URL": "https://www.imdb.com/title/tt1856101/",
				"Requester": "<@177889504701448192>",
				"RequestTime": "16 Nov 2026",
				"Tags": ["Movie", "Action"],
				"PosterURL": "https://example.com/poster.jpg",
				"Release Date": "06 Oct 2017",
				"Runtime": "164 min",
				"Rating": "8.0",
				"Rating Source": "imdb",
				"Description": "Young Blade Runner K...",
				"Watched": "No",
				"Available On": "Amazon Prime Video, Plex",
				"TMDB ID": 335984,
				"TMDB Media Type": "movie",
				"Trailer URL": "https://www.youtube.com/watch?v=gCcx85zbxz4"
			},
			{
				"Name": "The Usual Suspects",
				"URL": "https://www.imdb.com/title/tt0114814/",
				"Requester": "<@999999999999999999>",
				"Tags": ["Movie", "Crime"],
				"Release Date": "16 Aug 1995",
				"Runtime": "106 min",
				"Rating": "8.5",
				"Watched": "Yes",
				"TMDB ID": 629,
				"TMDB Media Type": "movie"
			}
		],
		"member_names": {
			"177889504701448192": "Byron"
		}
	}`)

	entries, err := handlers.ParseWatchlistImportJSON(raw)
	if err != nil {
		t.Fatalf("ParseWatchlistImportJSON failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}

	e0 := entries[0]
	if e0.Title != "Blade Runner 2049" || e0.IMDbID != "tt1856101" || e0.ExternalSource != "tmdb" || e0.ExternalID != "335984" {
		t.Errorf("unexpected identifiers: %+v", e0)
	}
	if e0.ReleaseYear != 2017 || e0.RuntimeMinutes != 164 || e0.ExternalRating != 8.0 || e0.ExternalRatingSource != "imdb" || e0.Status != models.WatchlistStatusUnwatched {
		t.Errorf("unexpected metadata: year=%d runtime=%d rating=%v source=%q status=%s", e0.ReleaseYear, e0.RuntimeMinutes, e0.ExternalRating, e0.ExternalRatingSource, e0.Status)
	}
	if e0.RequesterID != "177889504701448192" || e0.RequesterHint != "Byron" {
		t.Errorf("unexpected requester: id=%q hint=%q", e0.RequesterID, e0.RequesterHint)
	}
	if len(e0.Genres) != 1 || e0.Genres[0] != "Action" {
		t.Errorf("expected [Action] genre (without Movie tag), got %v", e0.Genres)
	}
	if len(e0.Providers["flatrate"]) != 2 {
		t.Errorf("expected 2 streaming providers, got %v", e0.Providers)
	}

	e1 := entries[1]
	if e1.Status != models.WatchlistStatusWatched || e1.RequesterID != "999999999999999999" || e1.RequesterHint != "" {
		t.Errorf("unexpected second entry: %+v", e1)
	}
}

func TestSanitizeHTTPURLAndAmericanOdds(t *testing.T) {
	if got := handlers.SanitizeHTTPURL("javascript:alert(1)"); got != "" {
		t.Errorf("expected javascript: URI to be stripped, got %q", got)
	}
	if got := handlers.SanitizeHTTPURL("data:text/html,<script>alert(1)</script>"); got != "" {
		t.Errorf("expected data: URI to be stripped, got %q", got)
	}
	if got := handlers.SanitizeHTTPURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ"); got == "" {
		t.Errorf("expected valid https URL to be preserved")
	}

	for _, invalid := range []int{-99, -1, 0, 1, 50, 99, 200000} {
		if handlers.ValidateAmericanOdds(invalid) {
			t.Errorf("expected %d to be invalid American odds", invalid)
		}
	}
	for _, valid := range []int{-110, -100, -2500, 100, 150, 4500} {
		if !handlers.ValidateAmericanOdds(valid) {
			t.Errorf("expected %d to be valid American odds", valid)
		}
	}
}

func TestCSRFOriginCheck(t *testing.T) {
	srv := NewServer(nil, nil)
	h := srv.Handler()

	// Cross-site Origin on POST must be blocked with 403
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "bot.perfectfall.com"
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site Origin POST returned %d, want 403", rec.Code)
	}

	// Matching Origin via Vite X-Forwarded-Host must pass CSRF check
	req2 := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req2.Host = "localhost:8080"
	req2.Header.Set("X-Forwarded-Host", "localhost:5173")
	req2.Header.Set("X-Forwarded-Proto", "http")
	req2.Header.Set("Origin", "http://localhost:5173")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Errorf("matching Vite proxy Origin POST returned %d, want 200", rec2.Code)
	}

	// GET /auth/logout must no longer be accepted (405 Method Not Allowed)
	req3 := httptest.NewRequest(http.MethodGet, "/auth/logout", nil)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code == http.StatusOK || rec3.Code == http.StatusFound {
		t.Errorf("GET /auth/logout should be rejected, got %d", rec3.Code)
	}
}

func TestHandlePlaceWebBetWager_LocksSnapshotsAndCutoffs(t *testing.T) {
	t.Run("rejects post-kickoff bet via GameStartDate cutoff", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		past := time.Now().UTC().Add(-5 * time.Minute)

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE .* FOR UPDATE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "active", "paid", "game_start_date", "spread",
			}).AddRow(50, "g1", true, false, past, -3.5))
		mock.ExpectRollback()

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/50/wager", bytes.NewBufferString(`{"option":1,"amount":100}`))
		req.SetPathValue("betId", "50")
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Session: &auth.SessionData{UserID: "u1", DisplayName: "Alice"},
			Guild:   &models.Guild{GuildID: "g1", StartingPoints: 1000},
		})
		rec := httptest.NewRecorder()
		h.HandlePlaceWebBetWager(rec, req)

		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "closed") {
			t.Fatalf("expected 400 closed, got %d body=%s", rec.Code, rec.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("locks bet and user, deducts atomically, snapshots ATS spread, increments counter", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		future := time.Now().UTC().Add(2 * time.Hour)

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE .* FOR UPDATE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "active", "paid", "game_start_date", "spread",
			}).AddRow(51, "g1", true, false, future, -3.5))
		// FirstOrCreate lookup finds existing user
		mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
				AddRow(10, "u1", "g1", 500.0))
		// Row lock on user
		mock.ExpectQuery("SELECT \\* FROM `users` WHERE .* FOR UPDATE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
				AddRow(10, "u1", "g1", 500.0))
		// Atomic balance deduction (now also updates last_active_at)
		mock.ExpectExec("UPDATE `users` SET").
			WithArgs(sqlmock.AnyArg(), float64(100), "Alice", sqlmock.AnyArg(), uint(10), float64(100)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		// Insert BetEntry with snapshotted spread (-3.5)
		mock.ExpectExec("INSERT INTO `bet_entries`").
			WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), uint(10), uint(51), 1, 100, float64(-3.5), false).
			WillReturnResult(sqlmock.NewResult(99, 1))
		// Atomic bets_option1 increment
		mock.ExpectExec("UPDATE `bets` SET `bets_option1`=bets_option1 \\+ 1").
			WithArgs(uint(51)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/51/wager", bytes.NewBufferString(`{"option":1,"amount":100}`))
		req.SetPathValue("betId", "51")
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Session: &auth.SessionData{UserID: "u1", DisplayName: "Alice"},
			Guild:   &models.Guild{GuildID: "g1", StartingPoints: 1000},
		})
		rec := httptest.NewRecorder()
		h.HandlePlaceWebBetWager(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}
		var resp map[string]interface{}
		_ = json.NewDecoder(rec.Body).Decode(&resp)
		if resp["ok"] != true || resp["userPoints"] != float64(400) {
			t.Errorf("unexpected response: %+v", resp)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("rejects insufficient balance and rolls back", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		future := time.Now().UTC().Add(2 * time.Hour)

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE .* FOR UPDATE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "active", "paid", "game_start_date"}).
				AddRow(52, "g1", true, false, future))
		mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
				AddRow(10, "u1", "g1", 25.0))
		mock.ExpectQuery("SELECT \\* FROM `users` WHERE .* FOR UPDATE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
				AddRow(10, "u1", "g1", 25.0))
		mock.ExpectRollback()

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/52/wager", bytes.NewBufferString(`{"option":2,"amount":100}`))
		req.SetPathValue("betId", "52")
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Session: &auth.SessionData{UserID: "u1", DisplayName: "Alice"},
			Guild:   &models.Guild{GuildID: "g1", StartingPoints: 1000},
		})
		rec := httptest.NewRecorder()
		h.HandlePlaceWebBetWager(rec, req)

		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "insufficient points") {
			t.Fatalf("expected 400 insufficient points, got %d body=%s", rec.Code, rec.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}


func TestHandleResolveWebBet_BlocksSportsAndRatingOU(t *testing.T) {
	cases := []struct {
		name            string
		cfbdID          interface{}
		espnID          interface{}
		watchlistItemID interface{}
		ratingOU        interface{}
	}{
		{"CFB bet blocked", "401628341", nil, nil, nil},
		{"CBB bet blocked", nil, "401700123", nil, nil},
		{"Rating O/U bet blocked", nil, nil, uint(7), 8.1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := openAPITestMockDB(t)
			defer cleanup()

			h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
			mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
				WillReturnRows(sqlmock.NewRows([]string{
					"id", "guild_id", "active", "paid", "cfbd_id", "espn_id", "watchlist_item_id", "rating_over_under",
				}).AddRow(60, "g1", true, false, tc.cfbdID, tc.espnID, tc.watchlistItemID, tc.ratingOU))

			req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/60/resolve", bytes.NewBufferString(`{"winningOption":1}`))
			req.SetPathValue("betId", "60")
			req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
				Session: &auth.SessionData{UserID: "u1", DisplayName: "Admin"},
				Guild:   &models.Guild{GuildID: "g1"},
				Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
			})
			rec := httptest.NewRecorder()
			h.HandleResolveWebBet(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: expected 400, got %d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandlePublicShare_RedactsPIIReviewsAndRespectsToggle(t *testing.T) {
	t.Run("returns 404 when WatchlistExpansion is disabled", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "watchlist_expansion", "watchlist_share_token"}).
				AddRow(1, "g-secret-id", "Secret Guild", false, "tok123"))

		req := httptest.NewRequest(http.MethodGet, "/api/share/tok123", nil)
		req.SetPathValue("token", "tok123")
		rec := httptest.NewRecorder()
		h.HandlePublicShare(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 when WatchlistExpansion=false, got %d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("redacts Discord IDs, guild IDs, channel IDs, and private member review text", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "watchlist_expansion", "watchlist_share_token"}).
				AddRow(1, "guild-secret-999", "Movie Club", true, "tok123"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_lists` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "is_default", "is_personal", "name", "slug", "channel_id", "allowed_media_types"}).
				AddRow(5, "guild-secret-999", true, false, "Friday Nights", "friday-nights", "chan-secret-888", "movie"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "guild_id", "title", "media_type", "status", "added_by_discord_id", "added_by_username"}).
				AddRow(10, 5, "guild-secret-999", "Dune", "movie", "watched", "discord-secret-777", "Byron"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_item_tags` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"watchlist_item_id", "watchlist_tag_id"}))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_ratings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "watchlist_item_id", "user_discord_id", "username", "score", "review"}).
				AddRow(1, 10, "discord-secret-777", "Byron", 9.0, "PRIVATE_MEMBER_REVIEW_DO_NOT_LEAK"))
		// buildItemDTOs queries ratings again
		mock.ExpectQuery("SELECT \\* FROM `watchlist_ratings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "watchlist_item_id", "user_discord_id", "username", "score", "review"}).
				AddRow(1, 10, "discord-secret-777", "Byron", 9.0, "PRIVATE_MEMBER_REVIEW_DO_NOT_LEAK"))

		req := httptest.NewRequest(http.MethodGet, "/api/share/tok123", nil)
		req.SetPathValue("token", "tok123")
		rec := httptest.NewRecorder()
		h.HandlePublicShare(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, secret := range []string{"guild-secret-999", "chan-secret-888", "discord-secret-777", "PRIVATE_MEMBER_REVIEW_DO_NOT_LEAK"} {
			if strings.Contains(body, secret) {
				t.Errorf("public share response leaked sensitive value %q: %s", secret, body)
			}
		}
		if !strings.Contains(body, "Movie Club") || !strings.Contains(body, "Dune") {
			t.Errorf("expected public share response to contain guildName and item title: %s", body)
		}
	})
}

func TestRequireWatchlistEnabled_Middleware(t *testing.T) {
	called := false
	next := requireWatchlistEnabled(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	reqDisabled := auth.WithGuildCtx(httptest.NewRequest(http.MethodGet, "/api/guilds/g1/lists", nil), &auth.GuildRequestContext{
		Guild: &models.Guild{GuildID: "g1", WatchlistExpansion: false},
	})
	recDisabled := httptest.NewRecorder()
	next(recDisabled, reqDisabled)
	if recDisabled.Code != http.StatusForbidden || called {
		t.Fatalf("expected 403 when WatchlistExpansion=false, got code=%d called=%v", recDisabled.Code, called)
	}

	reqEnabled := auth.WithGuildCtx(httptest.NewRequest(http.MethodGet, "/api/guilds/g1/lists", nil), &auth.GuildRequestContext{
		Guild: &models.Guild{GuildID: "g1", WatchlistExpansion: true},
	})
	recEnabled := httptest.NewRecorder()
	next(recEnabled, reqEnabled)
	if recEnabled.Code != http.StatusOK || !called {
		t.Fatalf("expected 200 when WatchlistExpansion=true, got code=%d called=%v", recEnabled.Code, called)
	}
}

func TestHandleUpdateSettings_ValidationAndPremiumGuard(t *testing.T) {
	h := handlers.New(nil, nil, nil, "https://bot.perfectfall.com")

	// 1-letter region must be rejected with 400
	req := httptest.NewRequest(http.MethodPatch, "/api/guilds/g1/settings", bytes.NewBufferString(`{"watchlistRegion":"U"}`))
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Admin"},
		Guild:   &models.Guild{GuildID: "g1", WatchlistRegion: "US"},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
	})
	rec := httptest.NewRecorder()
	h.HandleUpdateSettings(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 1-char region, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Non-premium guild attempting to set subscribedTeam must be rejected with 403
	req2 := httptest.NewRequest(http.MethodPatch, "/api/guilds/g1/settings", bytes.NewBufferString(`{"subscribedTeam":"Purdue"}`))
	req2 = auth.WithGuildCtx(req2, &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Admin"},
		Guild:   &models.Guild{GuildID: "g1", PremiumEnabled: false},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
	})
	rec2 := httptest.NewRecorder()
	h.HandleUpdateSettings(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-premium subscribedTeam, got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestParseWatchlistImportJSON_BareArrayAndXSSStripped(t *testing.T) {
	raw := []byte(`[
		{
			"Name": "Alien",
			"PosterURL": "javascript:alert(1)",
			"Trailer URL": "data:text/html,evil",
			"TMDB ID": 348,
			"TMDB Media Type": "movie",
			"Watched": "No"
		}
	]`)
	entries, err := handlers.ParseWatchlistImportJSON(raw)
	if err != nil {
		t.Fatalf("bare array import failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Title != "Alien" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	if entries[0].PosterURL != "" || entries[0].TrailerURL != "" {
		t.Errorf("expected unsafe URLs to be stripped, got poster=%q trailer=%q", entries[0].PosterURL, entries[0].TrailerURL)
	}
}

func TestHandleDangerWipeServer(t *testing.T) {
	t.Run("rejects mismatched confirmation server name with 400", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
		req := httptest.NewRequest(http.MethodDelete, "/api/guilds/g1/danger/server", bytes.NewBufferString(`{"confirmName":"Wrong Name"}`))
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Session: &auth.SessionData{UserID: "u1", DisplayName: "Owner"},
			Guild:   &models.Guild{GuildID: "g1", GuildName: "My Server"},
			Mutual:  auth.MutualGuild{ID: "g1", Name: "My Server", IsAdmin: true},
		})
		rec := httptest.NewRecorder()
		h.HandleDangerWipeServer(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on mismatched confirmName, got %d body=%s", rec.Code, rec.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("expected zero DB queries on mismatch: %v", err)
		}
	})

	t.Run("deletes all guild tables in FK-safe order and resets guild runtime state", func(t *testing.T) {
		db, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")

		mock.ExpectBegin()
		// 1. Watchlist children -> parents
		for _, tbl := range []string{
			"watchlist_poll_votes",
			"watchlist_poll_options",
			"watchlist_spin_wagers",
			"watchlist_item_tags",
			"watchlist_ratings",
			"watchlist_polls",
			"watchlist_spin_pools",
			"watchlist_items",
			"watchlist_tags",
			"watchlist_lists",
			"watchlist_activities",
		} {
			mock.ExpectExec("DELETE FROM `" + tbl + "`").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		// 2. Betting & Parlays children -> parents
		for _, tbl := range []string{
			"parlay_entries",
			"parlays",
			"bet_entries",
			"bet_messages",
			"bets",
		} {
			mock.ExpectExec("DELETE FROM `" + tbl + "`").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		// 3. Cards, Users & Error Logs
		for _, tbl := range []string{
			"user_inventories",
			"card_play_histories",
			"card_draw_histories",
			"users",
			"error_logs",
		} {
			mock.ExpectExec("DELETE FROM `" + tbl + "`").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		// 4. Reset guild runtime state & config
		mock.ExpectExec("UPDATE `guilds` SET").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		req := httptest.NewRequest(http.MethodDelete, "/api/guilds/g1/danger/server", bytes.NewBufferString(`{"confirmName":"my server"}`))
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Session: &auth.SessionData{UserID: "u1", DisplayName: "Owner"},
			Guild:   &models.Guild{GuildID: "g1", GuildName: "My Server", PremiumEnabled: true},
			Mutual:  auth.MutualGuild{ID: "g1", Name: "My Server", IsAdmin: true},
		})
		rec := httptest.NewRecorder()
		h.HandleDangerWipeServer(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}


func TestHandleGuildOverview_EnrichedPayload(t *testing.T) {
	db, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
	future := time.Now().Add(2 * time.Hour)
	team := "Purdue"

	// Counts (Watchlist disabled -> skips watchlist_items / lists / polls counts)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bets`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bets`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(10))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))

	// Top 5 leaders
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "username", "points", "total_bets_won", "total_bets_lost"}).
			AddRow(1, "u1", "Byron", 2500.5, 8, 2).
			AddRow(2, "u2", "Kaleb", 1200.0, 4, 5))

	// Current user lookup + rank + open wagers + hand count
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "username", "points", "total_bets_won", "total_bets_lost"}).
			AddRow(1, "u1", "Byron", 2500.5, 8, 2))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bet_entries`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	// Open bets + user's wager lookup
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "bets_option1", "bets_option2", "cfbd_id",
		}).AddRow(77, "Purdue @ Indiana", "Purdue -3.5", "Indiana +3.5", -110, -110, 2, 1, "401628341"))
	mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).
			AddRow(9, 1, 77, 1, 150))

	// Recent activity (Watchlist disabled -> filters by category IN ('bet','console'))
	mock.ExpectQuery("SELECT \\* FROM `watchlist_activities` WHERE .*category IN").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "category", "action", "actor_name", "target_title"}).
			AddRow(1, "g1", "bet", "create_cfb_bet", "Byron", "Purdue @ Indiana"))

	req := httptest.NewRequest(http.MethodGet, "/api/guilds/g1/overview", nil)
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Byron"},
		Guild: &models.Guild{
			GuildID:                 "g1",
			GuildName:               "Test Server",
			PremiumEnabled:          true,
			WatchlistExpansion:      false,
			CardDrawingEnabled:      true,
			BetChannelID:            "ch-1",
			SubscribedTeam:          &team,
			Pool:                    125.0,
			PointsPerMessage:        0.5,
			StartingPoints:          1000,
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
			EmperorActiveUntil:      &future,
		},
		Mutual: auth.MutualGuild{ID: "g1", Name: "Test Server", IsAdmin: true},
	})
	rec := httptest.NewRecorder()
	h.HandleGuildOverview(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode overview payload: %v", err)
	}
	guildObj := payload["guild"].(map[string]interface{})
	if guildObj["pointsPerMessage"].(float64) != 0.5 ||
		guildObj["startingPoints"].(float64) != 1000 ||
		guildObj["cardDrawCost"].(float64) != 10 ||
		guildObj["cardDrawCooldownMinutes"].(float64) != 60 {
		t.Errorf("unexpected guild economy rules: %+v", guildObj)
	}
	me := payload["me"].(map[string]interface{})
	if me["rank"].(float64) != 1 || me["handCount"].(float64) != 3 || me["openWagersCount"].(float64) != 1 {
		t.Errorf("unexpected me payload: %+v", me)
	}
	openBets := payload["openBets"].([]interface{})
	if len(openBets) != 1 || openBets[0].(map[string]interface{})["myWagerTotal"].(float64) != 150 {
		t.Errorf("unexpected openBets payload: %+v", openBets)
	}
	effects := payload["activeEffects"].([]interface{})
	if len(effects) != 1 || effects[0].(map[string]interface{})["name"] != "The Emperor" {
		t.Errorf("unexpected activeEffects payload: %+v", effects)
	}
	nowWatching := payload["nowWatching"].([]interface{})
	if len(nowWatching) != 0 {
		t.Errorf("expected empty nowWatching when WatchlistExpansion=false, got %+v", nowWatching)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestHandleGetCommunityReviews_UnifiedPoolAndAnonymization(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*id = \\? AND guild_id = \\?").
		WithArgs(42, "g1", 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "media_type", "external_source", "external_id", "im_db_id", "title", "release_year",
		}).AddRow(42, "g1", "movie", "tmdb", "1417", "tt0457430", "Pan's Labyrinth", 2006))

	tNov := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	tDec := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	tOct := time.Date(2026, time.October, 10, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT watchlist_ratings\\.user_discord_id, watchlist_ratings\\.guild_id, watchlist_ratings\\.score, watchlist_ratings\\.review, watchlist_ratings\\.created_at FROM `watchlist_ratings` JOIN watchlist_items").
		WithArgs("tt0457430", "tmdb", "1417", "movie").
		WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "guild_id", "score", "review", "created_at"}).
			AddRow("user-2", "g2", 8.0, "", tDec).
			AddRow("user-1", "g1", 9.0, "Masterpiece!", tNov).
			AddRow("user-2", "g3", 8.5, "Loved it", tNov.Add(-time.Hour)).
			AddRow("user-3", "g2", 7.5, "", tOct))

	req := httptest.NewRequest(http.MethodGet, "/api/guilds/g1/items/42/community-reviews", nil)
	req.SetPathValue("itemId", "42")
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "user-1", DisplayName: "Byron"},
		Guild:   &models.Guild{GuildID: "g1", GuildName: "Test Server", WatchlistExpansion: true},
		Mutual:  auth.MutualGuild{ID: "g1", Name: "Test Server", IsAdmin: false},
	})
	rec := httptest.NewRecorder()
	h.HandleGetCommunityReviews(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	for _, forbidden := range []string{"user-1", "user-2", "user-3", "g1", "g2", "g3", "Byron", "username", "guildId", "userDiscordId"} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("community reviews leaked forbidden identifier %q in body: %s", forbidden, rawBody)
		}
	}

	var payload struct {
		AverageScore float64 `json:"averageScore"`
		TotalRatings int     `json:"totalRatings"`
		ServerCount  int     `json:"serverCount"`
		Reviews      []struct {
			Score      float64 `json:"score"`
			Review     string  `json:"review"`
			RatedMonth string  `json:"ratedMonth"`
		} `json:"reviews"`
	}
	if err := json.Unmarshal([]byte(rawBody), &payload); err != nil {
		t.Fatalf("decode community reviews: %v", err)
	}
	if payload.TotalRatings != 3 || payload.ServerCount != 3 || payload.AverageScore != 8.3 {
		t.Fatalf("unexpected aggregate stats: %+v", payload)
	}
	if len(payload.Reviews) != 3 {
		t.Fatalf("expected 3 deduplicated cards, got %d", len(payload.Reviews))
	}
	// Written reviews should sort ahead of score-only cards
	if payload.Reviews[0].Review != "Masterpiece!" || payload.Reviews[1].Review != "Loved it" || payload.Reviews[2].Review != "" {
		t.Fatalf("unexpected review ordering: %+v", payload.Reviews)
	}
	if payload.Reviews[0].RatedMonth != "Nov 2026" || payload.Reviews[2].RatedMonth != "Oct 2026" {
		t.Fatalf("unexpected ratedMonth formatting: %+v", payload.Reviews)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestHandleGuildCards_FiltersToAffectingOthersAndResolvesPlayer(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	// Current user lookup (no inventory)
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*guild_id = \\? AND discord_id = \\?").
		WithArgs("g1", "u1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "discord_id", "username"}).
			AddRow(1, "g1", "u1", "Byron"))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories` WHERE").
		WithArgs(1, "g1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "guild_id", "card_id", "card_code"}))

	// History query MUST filter by target_user_id = u1 AND played_by_user_id <> u1
	playedAt := time.Date(2026, time.November, 29, 15, 36, 35, 0, time.UTC)
	mock.ExpectQuery("SELECT \\* FROM `card_play_histories` WHERE .*guild_id = \\? AND target_user_id = \\? AND played_by_user_id <> \\?").
		WithArgs("g1", "u1", "u1", 40).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "created_at", "guild_id", "target_user_id", "played_by_user_id",
			"card_name", "points_before", "points_after", "points_delta",
			"hand_cards_gained", "hand_cards_lost", "bets_resolved",
		}).AddRow(10, playedAt, "g1", "u1", "u2", "Robin Hood", 1000.0, 800.0, -200.0, "null", `["The Fool"]`, "null"))

	// Batch username lookup for played_by_user_id
	mock.ExpectQuery("SELECT .*discord_id.*username.* FROM `users` WHERE").
		WithArgs("g1", "u2").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "username"}).AddRow("u2", "Kaleb"))

	req := httptest.NewRequest(http.MethodGet, "/api/guilds/g1/cards", nil)
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Byron"},
		Guild:   &models.Guild{GuildID: "g1", GuildName: "Test Server", CardDrawingEnabled: true, CardDrawCost: 10, Pool: 500},
		Mutual:  auth.MutualGuild{ID: "g1", Name: "Test Server"},
	})
	rec := httptest.NewRecorder()
	h.HandleGuildCards(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}

	var payload struct {
		History []struct {
			ID               uint     `json:"id"`
			CardName         string   `json:"cardName"`
			PlayedByUsername string   `json:"playedByUsername"`
			PointsBefore     float64  `json:"pointsBefore"`
			PointsAfter      float64  `json:"pointsAfter"`
			PointsDelta      float64  `json:"pointsDelta"`
			HandCardsLost    []string `json:"handCardsLost"`
		} `json:"history"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode cards payload: %v", err)
	}
	if len(payload.History) != 1 {
		t.Fatalf("expected 1 history item, got %d", len(payload.History))
	}
	got := payload.History[0]
	if got.PlayedByUsername != "Kaleb" || got.CardName != "Robin Hood" || got.PointsDelta != -200 || got.PointsBefore != 1000 || got.PointsAfter != 800 {
		t.Fatalf("unexpected history item: %+v", got)
	}
	if len(got.HandCardsLost) != 1 || got.HandCardsLost[0] != "The Fool" {
		t.Fatalf("unexpected handCardsLost: %+v", got.HandCardsLost)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestBotAdminAuth_FailsClosedAndRestrictsAccess(t *testing.T) {
	t.Run("fails closed when BOT_ADMIN_DISCORD_ID is unset", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			ClientID:      "cid",
			ClientSecret:  "csec",
			BaseURL:       "https://bot.perfectfall.com",
			BotAdminIDs:   nil,
		}
		srv := &Server{
			Auth:     mgr,
			Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL),
		}
		h := srv.Handler()

		tok, _ := mgr.SignSession(&auth.SessionData{
			UserID:      "177889504701448192",
			Username:    "owner",
			DisplayName: "Owner",
			ExpiresAt:   time.Now().Add(time.Hour).Unix(),
		})

		// /api/me must NOT expose isBotAdmin when unset
		reqMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		reqMe.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: tok})
		recMe := httptest.NewRecorder()
		h.ServeHTTP(recMe, reqMe)
		var meResp map[string]interface{}
		_ = json.NewDecoder(recMe.Body).Decode(&meResp)
		if _, exists := meResp["isBotAdmin"]; exists {
			t.Fatalf("expected isBotAdmin to be omitted when BOT_ADMIN_DISCORD_ID unset, got %+v", meResp)
		}

		// /api/bot-admin/feeds must return 403
		reqAdmin := httptest.NewRequest(http.MethodGet, "/api/bot-admin/feeds", nil)
		reqAdmin.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: tok})
		recAdmin := httptest.NewRecorder()
		h.ServeHTTP(recAdmin, reqAdmin)
		if recAdmin.Code != http.StatusForbidden {
			t.Fatalf("expected 403 when unset, got %d body=%s", recAdmin.Code, recAdmin.Body.String())
		}
	})

	t.Run("allows only configured owner and hides flag from everyone else", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			ClientID:      "cid",
			ClientSecret:  "csec",
			BaseURL:       "https://bot.perfectfall.com",
			BotAdminIDs:   auth.ParseBotAdminIDs(" 177889504701448192 "),
		}
		srv := &Server{
			Auth:     mgr,
			Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL),
		}
		h := srv.Handler()

		// Unauthenticated -> 401
		recUnauth := httptest.NewRecorder()
		h.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/feeds", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		// Non-owner -> 403 and no isBotAdmin in /api/me
		otherTok, _ := mgr.SignSession(&auth.SessionData{
			UserID:      "999999999",
			Username:    "someone",
			DisplayName: "Someone",
			ExpiresAt:   time.Now().Add(time.Hour).Unix(),
		})
		reqOtherMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		reqOtherMe.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOtherMe := httptest.NewRecorder()
		h.ServeHTTP(recOtherMe, reqOtherMe)
		var otherMe map[string]interface{}
		_ = json.NewDecoder(recOtherMe.Body).Decode(&otherMe)
		if _, exists := otherMe["isBotAdmin"]; exists {
			t.Fatalf("non-owner /api/me should omit isBotAdmin, got %+v", otherMe)
		}

		reqOtherAdmin := httptest.NewRequest(http.MethodGet, "/api/bot-admin/feeds", nil)
		reqOtherAdmin.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOtherAdmin := httptest.NewRecorder()
		h.ServeHTTP(recOtherAdmin, reqOtherAdmin)
		if recOtherAdmin.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-owner, got %d", recOtherAdmin.Code)
		}

		// Owner -> isBotAdmin=true in /api/me and 200 on /api/bot-admin/feeds
		ownerTok, _ := mgr.SignSession(&auth.SessionData{
			UserID:      "177889504701448192",
			Username:    "byron",
			DisplayName: "Byron",
			ExpiresAt:   time.Now().Add(time.Hour).Unix(),
		})
		reqOwnerMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		reqOwnerMe.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
		recOwnerMe := httptest.NewRecorder()
		h.ServeHTTP(recOwnerMe, reqOwnerMe)
		var ownerMe map[string]interface{}
		_ = json.NewDecoder(recOwnerMe.Body).Decode(&ownerMe)
		if ownerMe["isBotAdmin"] != true {
			t.Fatalf("expected isBotAdmin=true for owner, got %+v", ownerMe)
		}

		reqOwnerFeeds := httptest.NewRequest(http.MethodGet, "/api/bot-admin/feeds", nil)
		reqOwnerFeeds.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
		recOwnerFeeds := httptest.NewRecorder()
		h.ServeHTTP(recOwnerFeeds, reqOwnerFeeds)
		if recOwnerFeeds.Code != http.StatusOK {
			t.Fatalf("expected 200 for owner feeds, got %d body=%s", recOwnerFeeds.Code, recOwnerFeeds.Body.String())
		}
	})
}

func TestHandleBotAdminFeeds(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
	now := time.Date(2026, time.December, 1, 13, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE `bets`\\.`deleted_at` IS NULL ORDER BY created_at DESC LIMIT \\?").
		WithArgs(10).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "created_at", "guild_id", "description", "option1", "option2",
			"odds1", "odds2", "active", "paid", "bets_option1", "bets_option2", "cfbd_id",
		}).AddRow(101, now, "g1", "Purdue @ Indiana", "Purdue -3.5", "Indiana +3.5", -110, -110, true, false, 3, 2, "401628341"))

	mock.ExpectQuery("SELECT \\* FROM `card_draw_histories` WHERE `card_draw_histories`\\.`deleted_at` IS NULL ORDER BY created_at DESC LIMIT \\?").
		WithArgs(10).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "created_at", "guild_id", "user_discord_id", "username",
			"card_id", "card_code", "card_name", "rarity", "expansion", "cost",
		}).AddRow(201, now, "g2", "u1", "Byron", 7, "the_moon", "The Moon", "Epic", "Tarot", 10.0))

	mock.ExpectQuery("SELECT \\* FROM `error_logs` WHERE `error_logs`\\.`deleted_at` IS NULL ORDER BY created_at DESC LIMIT \\?").
		WithArgs(20).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "guild_id", "message"}).
			AddRow(301, now, "", "rate limit hit"))

	mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
		WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).
			AddRow("g1", "Boilermakers").
			AddRow("g2", "Movie Club"))

	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `contact_messages` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))

	req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/feeds", nil)
	rec := httptest.NewRecorder()
	h.HandleBotAdminFeeds(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}

	var payload struct {
		RecentBets []struct {
			GuildName   string `json:"guildName"`
			BetType     string `json:"betType"`
			TotalWagers int    `json:"totalWagers"`
		} `json:"recentBets"`
		RecentCardDraws []struct {
			GuildName string `json:"guildName"`
			CardName  string `json:"cardName"`
			Rarity    string `json:"rarity"`
			Username  string `json:"username"`
		} `json:"recentCardDraws"`
		RecentErrors []struct {
			GuildName string `json:"guildName"`
			Message   string `json:"message"`
		} `json:"recentErrors"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode feeds: %v", err)
	}
	if len(payload.RecentBets) != 1 || payload.RecentBets[0].GuildName != "Boilermakers" || payload.RecentBets[0].BetType != "cfb" || payload.RecentBets[0].TotalWagers != 5 {
		t.Fatalf("unexpected recentBets: %+v", payload.RecentBets)
	}
	if len(payload.RecentCardDraws) != 1 || payload.RecentCardDraws[0].GuildName != "Movie Club" || payload.RecentCardDraws[0].CardName != "The Moon" || payload.RecentCardDraws[0].Rarity != "Epic" {
		t.Fatalf("unexpected recentCardDraws: %+v", payload.RecentCardDraws)
	}
	if len(payload.RecentErrors) != 1 || payload.RecentErrors[0].GuildName != "Global" {
		t.Fatalf("unexpected recentErrors: %+v", payload.RecentErrors)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestHandleBotAdminOverview_WindowAndMetrics(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	// Summary counts
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `guilds`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))
	mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`discord_id`\\)\\) FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(20))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bets` WHERE .*created_at >=").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(6))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bets` WHERE .*active =").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bets`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(50))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `card_draw_histories` WHERE .*created_at >=").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
	mock.ExpectQuery("SELECT COALESCE\\(SUM\\(total_card_draws\\), 0\\) AS total FROM `guilds`").WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(500))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `error_logs` WHERE .*created_at >=").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `contact_messages` WHERE").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	// Active guilds across 6 sources (union = g1, g2 => 2/4 = 50%)
	mock.ExpectQuery("SELECT DISTINCT .*guild_id.* FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}).AddRow("g1"))
	mock.ExpectQuery("SELECT DISTINCT .*guild_id.* FROM `bets`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}).AddRow("g2"))
	mock.ExpectQuery("SELECT DISTINCT .*bets\\.guild_id.* FROM `bet_entries`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}))
	mock.ExpectQuery("SELECT DISTINCT .*guild_id.* FROM `card_draw_histories`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}).AddRow("g1"))
	mock.ExpectQuery("SELECT DISTINCT .*guild_id.* FROM `card_play_histories`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}))
	mock.ExpectQuery("SELECT DISTINCT .*guild_id.* FROM `watchlist_activities`").WillReturnRows(sqlmock.NewRows([]string{"guild_id"}))

	// Active users across 5 sources (union = u1, u2, u3 => 3/20 = 15%)
	mock.ExpectQuery("SELECT DISTINCT .*discord_id.* FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"discord_id"}).AddRow("u1").AddRow("u2"))
	mock.ExpectQuery("SELECT DISTINCT .*users\\.discord_id.* FROM `bet_entries`").WillReturnRows(sqlmock.NewRows([]string{"discord_id"}).AddRow("u2"))
	mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `card_draw_histories`").WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u3"))
	mock.ExpectQuery("SELECT DISTINCT .*played_by_user_id.* FROM `card_play_histories`").WillReturnRows(sqlmock.NewRows([]string{"played_by_user_id"}))
	mock.ExpectQuery("SELECT DISTINCT .*actor_discord_id.* FROM `watchlist_activities`").WillReturnRows(sqlmock.NewRows([]string{"actor_discord_id"}))

	// Initial feeds (empty)
	mock.ExpectQuery("SELECT \\* FROM `bets`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `card_draw_histories`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `error_logs`").WillReturnRows(sqlmock.NewRows([]string{"id"}))

	req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/overview?window=30d", nil)
	rec := httptest.NewRecorder()
	h.HandleBotAdminOverview(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if resp["window"] != "30d" {
		t.Fatalf("expected window=30d, got %v", resp["window"])
	}
	srvs := resp["servers"].(map[string]interface{})
	if srvs["active"].(float64) != 2 || srvs["total"].(float64) != 4 || srvs["activePercent"].(float64) != 50 {
		t.Fatalf("unexpected server metrics: %+v", srvs)
	}
	usrs := resp["users"].(map[string]interface{})
	if usrs["active"].(float64) != 3 || usrs["total"].(float64) != 20 || usrs["activePercent"].(float64) != 15 {
		t.Fatalf("unexpected user metrics: %+v", usrs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestHandleBotAdminUpdateEntitlements(t *testing.T) {
	t.Run("rejects empty payload with 400", func(t *testing.T) {
		gdb, _, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
		req := httptest.NewRequest(http.MethodPatch, "/api/bot-admin/servers/g1/entitlements", bytes.NewBufferString(`{}`))
		req.SetPathValue("guildId", "g1")
		rec := httptest.NewRecorder()
		h.HandleBotAdminUpdateEntitlements(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for empty payload, got %d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("updates entitlement flags and returns updated snapshot", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
		mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\?").
			WithArgs("g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "guild_name", "premium_enabled",
				"tarot_expansion", "collegiate_expansion", "syndicate_expansion", "watchlist_expansion",
			}).AddRow(5, "g1", "Test Server", false, true, false, true, true))

		mock.ExpectExec("UPDATE `guilds` SET").
			WillReturnResult(sqlmock.NewResult(0, 1))

		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/bot-admin/servers/g1/entitlements",
			bytes.NewBufferString(`{"premiumEnabled":true,"collegiateExpansion":true}`),
		)
		req.SetPathValue("guildId", "g1")
		rec := httptest.NewRecorder()
		h.HandleBotAdminUpdateEntitlements(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}
		var out map[string]interface{}
		_ = json.NewDecoder(rec.Body).Decode(&out)
		if out["premiumEnabled"] != true || out["collegiateExpansion"] != true || out["tarotExpansion"] != true {
			t.Fatalf("unexpected updated entitlements: %+v", out)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}


func TestHandleBotAdminBroadcastValidation(t *testing.T) {
	h := handlers.New(nil, nil, nil, "https://bot.perfectfall.com")

	cases := []struct {
		name     string
		endpoint string
		body     string
		wantCode int
	}{
		{
			name:     "rejects missing SEND confirmation",
			endpoint: "/api/bot-admin/broadcast/send",
			body:     `{"format":"embed","title":"Hello","message":"World","guildIds":["g1"],"confirmText":"yes"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "rejects empty guildIds",
			endpoint: "/api/bot-admin/broadcast/send",
			body:     `{"format":"text","message":"Hello","guildIds":[],"confirmText":"SEND"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "rejects invalid hex color",
			endpoint: "/api/bot-admin/broadcast/send",
			body:     `{"format":"embed","title":"Hi","message":"Body","color":"nothex","guildIds":["g1"],"confirmText":"SEND"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "rejects embed missing title",
			endpoint: "/api/bot-admin/broadcast/send",
			body:     `{"format":"embed","title":"","message":"Body","guildIds":["g1"],"confirmText":"SEND"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "rejects test send missing guildId",
			endpoint: "/api/bot-admin/broadcast/test",
			body:     `{"format":"text","message":"Hello"}`,
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.endpoint, bytes.NewBufferString(tc.body))
			req = auth.WithSession(req, &auth.SessionData{UserID: "owner-1", DisplayName: "Byron"})
			rec := httptest.NewRecorder()
			if strings.HasSuffix(tc.endpoint, "/test") {
				h.HandleBotAdminBroadcastTest(rec, req)
			} else {
				h.HandleBotAdminBroadcastSend(rec, req)
			}
			if rec.Code != tc.wantCode {
				t.Fatalf("%s: got %d want %d body=%s", tc.name, rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestBroadcastOptOutEnforcement(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	dg := &discordgo.Session{
		State: discordgo.NewState(),
	}
	dg.State.Guilds = []*discordgo.Guild{
		{
			ID:   "g-opted-out",
			Name: "Quiet Server",
			Channels: []*discordgo.Channel{
				{ID: "ch-1", GuildID: "g-opted-out", Name: "betting", Type: discordgo.ChannelTypeGuildText},
			},
		},
		{
			ID:   "g-opted-in",
			Name: "Active Server",
			Channels: []*discordgo.Channel{
				{ID: "ch-2", GuildID: "g-opted-in", Name: "betting", Type: discordgo.ChannelTypeGuildText},
			},
		},
		{
			ID:          "g-unavailable",
			Name:        "Unavailable Server",
			Unavailable: true,
			Channels: []*discordgo.Channel{
				{ID: "ch-3", GuildID: "g-unavailable", Name: "betting", Type: discordgo.ChannelTypeGuildText},
			},
		},
	}

	h := handlers.New(dg, gdb, nil, "https://bot.perfectfall.com")

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id IN").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "guild_name", "bet_channel_id", "broadcast_announcements_enabled",
		}).
			AddRow(1, "g-opted-out", "Quiet Server", "ch-1", false).
			AddRow(2, "g-opted-in", "Active Server", "ch-2", true))

	req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/broadcast/targets", nil)
	req = auth.WithSession(req, &auth.SessionData{UserID: "owner-1", DisplayName: "Byron"})
	rec := httptest.NewRecorder()
	h.HandleBotAdminBroadcastTargets(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Targets []struct {
			GuildID    string `json:"guildId"`
			Status     string `json:"status"`
			SkipReason string `json:"skipReason"`
		} `json:"targets"`
		Summary struct {
			Ready   int `json:"ready"`
			Skipped int `json:"skipped"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode targets: %v", err)
	}
	if payload.Summary.Ready != 1 || payload.Summary.Skipped != 1 {
		t.Fatalf("expected 1 ready and 1 skipped, got %+v", payload.Summary)
	}

	var foundOptedOut bool
	for _, tgt := range payload.Targets {
		if tgt.GuildID == "g-opted-out" {
			foundOptedOut = true
			if tgt.Status != "skipped" || !strings.Contains(strings.ToLower(tgt.SkipReason), "opted out") {
				t.Fatalf("expected opted-out server to be skipped with opt-out reason, got %+v", tgt)
			}
		}
		if tgt.GuildID == "g-opted-in" && tgt.Status != "ready" {
			t.Fatalf("expected opted-in server to be ready, got %+v", tgt)
		}
	}
	if !foundOptedOut {
		t.Fatalf("expected g-opted-out in targets response")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestHandleSubmitContact_ValidationHoneypotAndRateLimit(t *testing.T) {
	t.Run("rejects invalid subject, short message, and logged-out missing email", func(t *testing.T) {
		h := handlers.New(nil, nil, nil, "https://bot.perfectfall.com")

		cases := []struct {
			name string
			body string
		}{
			{"short subject", `{"subject":"a","message":"This is a valid message body.","contactEmail":"a@b.com"}`},
			{"short message", `{"subject":"Help","message":"short","contactEmail":"a@b.com"}`},
			{"missing email when logged out", `{"subject":"Help please","message":"This is a valid message body."}`},
			{"invalid email", `{"subject":"Help please","message":"This is a valid message body.","contactEmail":"notanemail"}`},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(http.MethodPost, "/api/contact", bytes.NewBufferString(tc.body))
			req.RemoteAddr = "198.51.100.10:1234"
			rec := httptest.NewRecorder()
			h.HandleSubmitContact(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: expected 400, got %d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("silently accepts honeypot submission with zero DB writes", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
		req := httptest.NewRequest(http.MethodPost, "/api/contact", bytes.NewBufferString(`{"subject":"Spam","message":"Buy cheap stuff now!!","contactEmail":"bot@spam.example","website":"http://spam.example"}`))
		req.RemoteAddr = "198.51.100.11:1234"
		rec := httptest.NewRecorder()
		h.HandleSubmitContact(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for honeypot, got %d body=%s", rec.Code, rec.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("expected zero DB calls on honeypot: %v", err)
		}
	})

	t.Run("saves valid public submission and rate-limits after 5 requests per IP", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
		for i := 0; i < 5; i++ {
			mock.ExpectExec("INSERT INTO `contact_messages`").WillReturnResult(sqlmock.NewResult(int64(i+1), 1))
			req := httptest.NewRequest(http.MethodPost, "/api/contact", bytes.NewBufferString(`{"category":"bug","subject":"Bet button issue","message":"Clicking place bet does not respond on mobile.","contactEmail":"user@example.com"}`))
			req.RemoteAddr = "203.0.113.55:4321"
			rec := httptest.NewRecorder()
			h.HandleSubmitContact(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("request %d: expected 201, got %d body=%s", i+1, rec.Code, rec.Body.String())
			}
		}

		// 6th request from the same IP must be rate-limited with 429
		req6 := httptest.NewRequest(http.MethodPost, "/api/contact", bytes.NewBufferString(`{"category":"bug","subject":"Another message","message":"Rate limit should block this sixth request.","contactEmail":"user@example.com"}`))
		req6.RemoteAddr = "203.0.113.55:4321"
		rec6 := httptest.NewRecorder()
		h.HandleSubmitContact(rec6, req6)
		if rec6.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 on 6th request, got %d body=%s", rec6.Code, rec6.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}


func TestBotAdminContactInbox_AuthUpdateReplyAndDelete(t *testing.T) {
	t.Run("inbox endpoints reject unauthenticated and non-owner requests", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/contact", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/contact", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("updates status & notes, validates reply-dm without DiscordUserID, and soft-deletes", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// PATCH status + notes
		mock.ExpectQuery("SELECT \\* FROM `contact_messages` WHERE `contact_messages`\\.`id` = \\?").
			WithArgs(7, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status", "subject", "message", "contact_email"}).
				AddRow(7, "new", "Need help", "Question body here", "a@b.com"))
		mock.ExpectExec("UPDATE `contact_messages` SET").WillReturnResult(sqlmock.NewResult(0, 1))

		reqPatch := httptest.NewRequest(http.MethodPatch, "/api/bot-admin/contact/7", bytes.NewBufferString(`{"status":"resolved","adminNotes":"Handled via email"}`))
		reqPatch.SetPathValue("id", "7")
		recPatch := httptest.NewRecorder()
		h.HandleBotAdminUpdateContact(recPatch, reqPatch)
		if recPatch.Code != http.StatusOK {
			t.Fatalf("expected 200 PATCH, got %d body=%s", recPatch.Code, recPatch.Body.String())
		}

		// POST reply-dm rejects ticket with no DiscordUserID
		mock.ExpectQuery("SELECT \\* FROM `contact_messages` WHERE `contact_messages`\\.`id` = \\?").
			WithArgs(7, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status", "subject", "discord_user_id"}).
				AddRow(7, "new", "Need help", ""))
		reqReply := httptest.NewRequest(http.MethodPost, "/api/bot-admin/contact/7/reply-dm", bytes.NewBufferString(`{"reply":"Thanks!"}`))
		reqReply.SetPathValue("id", "7")
		recReply := httptest.NewRecorder()
		h.HandleBotAdminReplyContactDM(recReply, reqReply)
		if recReply.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when ticket has no DiscordUserID, got %d body=%s", recReply.Code, recReply.Body.String())
		}

		// DELETE soft-deletes ticket
		mock.ExpectExec("UPDATE `contact_messages` SET `deleted_at`=\\? WHERE `contact_messages`\\.`id` = \\?").
			WillReturnResult(sqlmock.NewResult(0, 1))
		reqDel := httptest.NewRequest(http.MethodDelete, "/api/bot-admin/contact/7", nil)
		reqDel.SetPathValue("id", "7")
		recDel := httptest.NewRecorder()
		h.HandleBotAdminDeleteContact(recDel, reqDel)
		if recDel.Code != http.StatusOK {
			t.Fatalf("expected 200 DELETE, got %d body=%s", recDel.Code, recDel.Body.String())
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestHandlePortalTrack_ExcludesOwnerAndTracksOnlineNow(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		BotAdminIDs:   []string{"owner-1"},
		BaseURL:       "https://bot.perfectfall.com",
	}
	h := handlers.New(nil, nil, mgr, mgr.BaseURL)
	srv := &Server{Auth: mgr, Handlers: h}
	handler := srv.Handler()

	// 1. Unknown tab must return 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"not-a-real-tab"}`))
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tab, got %d", recBad.Code)
	}

	// 2. Owner traffic must be completely ignored (204, OnlineCounts remains 0)
	ownerTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "owner-1",
		Username:    "byron",
		DisplayName: "Byron",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqOwner := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server"}`))
	reqOwner.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: ownerTok})
	recOwner := httptest.NewRecorder()
	handler.ServeHTTP(recOwner, reqOwner)
	if recOwner.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for owner track, got %d", recOwner.Code)
	}
	if got := h.Tracker.OnlineCounts(); got.Total != 0 {
		t.Fatalf("expected owner traffic to be excluded from OnlineCounts, got %+v", got)
	}

	// 3. Regular signed-in user increments SignedIn
	userTok, _ := mgr.SignSession(&auth.SessionData{
		UserID:      "user-42",
		Username:    "kaleb",
		DisplayName: "Kaleb",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	reqUser := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"betting","guildId":"g1","guildName":"My Server","device":"mobile"}`))
	reqUser.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userTok})
	reqUser.RemoteAddr = "198.51.100.20:1111"
	recUser := httptest.NewRecorder()
	handler.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for regular user track, got %d", recUser.Code)
	}

	// 4. Logged-out public visitor increments PublicVisitor
	reqPub := httptest.NewRequest(http.MethodPost, "/api/portal/track", bytes.NewBufferString(`{"kind":"view","tab":"landing","device":"desktop"}`))
	reqPub.RemoteAddr = "203.0.113.99:2222"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for public visitor track, got %d", recPub.Code)
	}

	online := h.Tracker.OnlineCounts()
	if online.Total != 2 || online.SignedIn != 1 || online.PublicVisitor != 1 {
		t.Fatalf("unexpected OnlineCounts: got %+v, want total=2 signedIn=1 public=1", online)
	}
	if !h.Tracker.IsUserOnline("user-42") || h.Tracker.IsUserOnline("owner-1") {
		t.Fatalf("unexpected IsUserOnline state")
	}
}

func TestHandleBotAdminPortalUsage_AuthAndMetrics(t *testing.T) {
	t.Run("enforces RequireBotAdmin on /api/bot-admin/portal-usage", func(t *testing.T) {
		mgr := &auth.Manager{
			SessionSecret: []byte("test-secret-key"),
			BotAdminIDs:   []string{"owner-1"},
			BaseURL:       "https://bot.perfectfall.com",
		}
		srv := &Server{Auth: mgr, Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL)}
		handler := srv.Handler()

		recUnauth := httptest.NewRecorder()
		handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
		}

		otherTok, _ := mgr.SignSession(&auth.SessionData{UserID: "other-2", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		reqOther := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage", nil)
		reqOther.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: otherTok})
		recOther := httptest.NewRecorder()
		handler.ServeHTTP(recOther, reqOther)
		if recOther.Code != http.StatusForbidden {
			t.Fatalf("expected 403 non-owner, got %d", recOther.Code)
		}
	})

	t.Run("returns 7d daily metrics, stickiness, new/returning, tabs, servers, and device split", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()

		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		// DAU, WAU, MAU, All-time
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day = \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))
		mock.ExpectQuery("SELECT COUNT\\(DISTINCT\\(`user_discord_id`\\)\\) FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(40))

		// New vs returning
		mock.ExpectQuery("SELECT DISTINCT .*user_discord_id.* FROM `portal_user_dailies` WHERE day >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id"}).AddRow("u1").AddRow("u2"))
		mock.ExpectQuery("SELECT user_discord_id, MIN\\(day\\) AS first_day FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "first_day"}).
				AddRow("u1", "2020-01-01").
				AddRow("u2", "2099-01-01"))

		// 7d daily active users & hourly stats
		mock.ExpectQuery("SELECT day, COUNT\\(DISTINCT user_discord_id\\) AS users FROM `portal_user_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"day", "users"}))
		mock.ExpectQuery("SELECT \\* FROM `portal_hourly_stats` WHERE hour_bucket >= \\?").
			WillReturnRows(sqlmock.NewRows([]string{"id", "hour_bucket", "active_users", "page_views", "actions_count", "logins", "public_share_views"}))

		// Feature aggregations (tabs, guilds, devices)
		mock.ExpectQuery("SELECT metric_type, metric_key, MAX\\(label\\) AS label, SUM\\(views\\) AS total_views FROM `portal_feature_dailies`").
			WillReturnRows(sqlmock.NewRows([]string{"metric_type", "metric_key", "label", "total_views"}).
				AddRow("tab", "betting", "betting", 60).
				AddRow("tab", "watchlist", "watchlist", 40).
				AddRow("guild", "g1", "Boilermakers", 75).
				AddRow("device", "mobile", "mobile", 70).
				AddRow("device", "desktop", "desktop", 30))

		// Recent portal users & guild name lookup
		mock.ExpectQuery("SELECT \\* FROM `portal_user_dailies` ORDER BY last_seen_at DESC").
			WillReturnRows(sqlmock.NewRows([]string{"id", "day", "user_discord_id", "username", "last_guild_id", "last_guild_name", "page_views", "actions_count", "last_seen_at"}).
				AddRow(1, "2026-12-01", "u1", "Kaleb", "g1", "Boilermakers", 8, 2, time.Now()))
		mock.ExpectQuery("SELECT guild_id, guild_name FROM `guilds` WHERE guild_id IN").
			WillReturnRows(sqlmock.NewRows([]string{"guild_id", "guild_name"}).AddRow("g1", "Boilermakers"))

		req := httptest.NewRequest(http.MethodGet, "/api/bot-admin/portal-usage?window=7d", nil)
		rec := httptest.NewRecorder()
		h.HandleBotAdminPortalUsage(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
		}

		var out struct {
			Window  string `json:"window"`
			Summary struct {
				DAU               int `json:"dau"`
				WAU               int `json:"wau"`
				MAU               int `json:"mau"`
				StickinessPercent int `json:"stickinessPercent"`
				NewUsers          int `json:"newUsersInWindow"`
				ReturningUsers    int `json:"returningUsersInWindow"`
			} `json:"summary"`
			Series  []interface{} `json:"series"`
			TopTabs []struct {
				Key     string `json:"key"`
				Label   string `json:"label"`
				Percent int    `json:"percent"`
			} `json:"topTabs"`
			Devices struct {
				MobilePercent  int `json:"mobilePercent"`
				DesktopPercent int `json:"desktopPercent"`
			} `json:"devices"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode portal usage: %v", err)
		}
		if out.Window != "7d" || len(out.Series) != 7 {
			t.Fatalf("expected 7d with 7 series points, got window=%s len=%d", out.Window, len(out.Series))
		}
		if out.Summary.DAU != 5 || out.Summary.WAU != 12 || out.Summary.MAU != 25 || out.Summary.StickinessPercent != 20 {
			t.Fatalf("unexpected summary: %+v", out.Summary)
		}
		if out.Summary.NewUsers != 1 || out.Summary.ReturningUsers != 1 {
			t.Fatalf("unexpected new/returning: %+v", out.Summary)
		}
		if len(out.TopTabs) != 2 || out.TopTabs[0].Key != "betting" || out.TopTabs[0].Label != "Betting" || out.TopTabs[0].Percent != 60 {
			t.Fatalf("unexpected topTabs: %+v", out.TopTabs)
		}
		if out.Devices.MobilePercent != 70 || out.Devices.DesktopPercent != 30 {
			t.Fatalf("unexpected devices: %+v", out.Devices)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}
