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
)

func TestHandleCreateWebParlay_InputValidation(t *testing.T) {
	gdb, _, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
	gCtx := &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1", StartingPoints: 1000},
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Tester"},
	}

	cases := []struct {
		name string
		body string
	}{
		{"invalid json", `{not-json`},
		{"non-positive amount", `{"amount":0,"legs":[{"betId":1,"option":1},{"betId":2,"option":2}]}`},
		{"too few legs", `{"amount":50,"legs":[{"betId":1,"option":1}]}`},
		{"too many legs", `{"amount":50,"legs":[{"betId":1,"option":1},{"betId":2,"option":1},{"betId":3,"option":1},{"betId":4,"option":1},{"betId":5,"option":1},{"betId":6,"option":1},{"betId":7,"option":1},{"betId":8,"option":1},{"betId":9,"option":1}]}`},
		{"duplicate betId", `{"amount":50,"legs":[{"betId":1,"option":1},{"betId":1,"option":2}]}`},
		{"invalid option", `{"amount":50,"legs":[{"betId":1,"option":3},{"betId":2,"option":1}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/parlays", strings.NewReader(tc.body))
			req = auth.WithGuildCtx(req, gCtx)
			rec := httptest.NewRecorder()

			h.HandleCreateWebParlay(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected 400 Bad Request, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandleCreateWebParlay_HappyPath(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
	gCtx := &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1", StartingPoints: 1000},
		Session: &auth.SessionData{UserID: "u1", DisplayName: "Byron"},
	}

	future := time.Now().UTC().Add(4 * time.Hour)
	spread1 := -6.5

	mock.ExpectBegin()
	// 1. Lock target bets
	mock.ExpectQuery("SELECT .* FROM `bets`").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "spread", "game_start_date",
		}).
			AddRow(10, "Ohio State @ Michigan", "Ohio State -6.5", "Michigan +6.5", -110, -110, true, false, "g1", spread1, future).
			AddRow(11, "Duke @ UNC", "Duke ML", "UNC ML", 145, -170, true, false, "g1", nil, future))

	// 2. FirstOrCreate user -> found
	mock.ExpectQuery("SELECT .* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
			AddRow(42, "u1", "g1", 500.0))

	// 3. Lock user row
	mock.ExpectQuery("SELECT .* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
			AddRow(42, "u1", "g1", 500.0))

	// 4. Atomic point deduction
	mock.ExpectExec("UPDATE `users` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	// 5. Insert Parlay
	mock.ExpectExec("INSERT INTO `parlays`").
		WillReturnResult(sqlmock.NewResult(77, 1))

	// 6. Insert 2 ParlayEntries
	mock.ExpectExec("INSERT INTO `parlay_entries`").
		WillReturnResult(sqlmock.NewResult(101, 1))
	mock.ExpectExec("INSERT INTO `parlay_entries`").
		WillReturnResult(sqlmock.NewResult(102, 1))

	mock.ExpectCommit()

	// 7. Activity log insert (best-effort)
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	payload := map[string]interface{}{
		"amount": 100,
		"legs": []map[string]interface{}{
			{"betId": 10, "option": 1},
			{"betId": 11, "option": 1},
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/parlays", bytes.NewReader(raw))
	req = auth.WithGuildCtx(req, gCtx)
	rec := httptest.NewRecorder()

	h.HandleCreateWebParlay(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OK         bool    `json:"ok"`
		UserPoints float64 `json:"userPoints"`
		Parlay     struct {
			ID              uint    `json:"id"`
			Amount          int     `json:"amount"`
			FormattedOdds   string  `json:"formattedOdds"`
			PotentialPayout float64 `json:"potentialPayout"`
			Status          string  `json:"status"`
			Legs            []struct {
				BetID              uint   `json:"betId"`
				SelectedOptionName string `json:"selectedOptionName"`
				AmericanOdds       int    `json:"americanOdds"`
			} `json:"legs"`
		} `json:"parlay"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed decoding response: %v", err)
	}
	if !resp.OK || resp.UserPoints != 400.0 || resp.Parlay.Amount != 100 || resp.Parlay.Status != "pending" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if len(resp.Parlay.Legs) != 2 || resp.Parlay.Legs[0].SelectedOptionName != "Ohio State -6.5" || resp.Parlay.Legs[1].SelectedOptionName != "Duke ML" {
		t.Errorf("unexpected legs: %+v", resp.Parlay.Legs)
	}
	if !strings.Contains(resp.Parlay.FormattedOdds, "+") || !strings.Contains(resp.Parlay.FormattedOdds, "x)") {
		t.Errorf("expected American + multiplier formatted odds, got %q", resp.Parlay.FormattedOdds)
	}
}

func TestHandleMyBets_EmptyWhenUserNotYetCreated(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()

	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")
	gCtx := &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1"},
		Session: &auth.SessionData{UserID: "new-user", DisplayName: "New"},
	}

	mock.ExpectQuery("SELECT .* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}))

	req := httptest.NewRequest(http.MethodGet, "/api/guilds/g1/my-bets", nil)
	req = auth.WithGuildCtx(req, gCtx)
	rec := httptest.NewRecorder()

	h.HandleMyBets(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		StraightBets []interface{} `json:"straightBets"`
		Parlays      []interface{} `json:"parlays"`
		UserPoints   float64       `json:"userPoints"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed decoding response: %v", err)
	}
	if len(resp.StraightBets) != 0 || len(resp.Parlays) != 0 || resp.UserPoints != 0 {
		t.Errorf("expected empty tickets and 0 points, got %+v", resp)
	}
}
