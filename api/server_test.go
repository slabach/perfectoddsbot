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
}
