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
		// Atomic balance deduction
		mock.ExpectExec("UPDATE `users` SET").
			WithArgs(float64(100), "Alice", sqlmock.AnyArg(), uint(10), float64(100)).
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
