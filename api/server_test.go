package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"perfectOddsBot/models"
	"testing"
	"time"
)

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
