package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestHandleCreateWebBet_PermissionModes(t *testing.T) {
	body := `{"description":"Trivia Night Winner","option1":"Team A","option2":"Team B","odds1":-110,"odds2":110}`

	t.Run("non-admin blocked in admins mode", func(t *testing.T) {
		gdb, _, cleanup := openAPITestMockDB(t)
		defer cleanup()
		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets", strings.NewReader(body))
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
			Session: &auth.SessionData{UserID: "u-member", DisplayName: "Member"},
			Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: false},
		})
		rec := httptest.NewRecorder()
		h.HandleCreateWebBet(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden, got %d (%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "web portal") {
			t.Errorf("expected portal hint in error body, got %s", rec.Body.String())
		}
	})

	t.Run("non-admin allowed in everyone mode sets CreatedByDiscordID", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		mock.ExpectExec("INSERT INTO `bets`").WillReturnResult(sqlmock.NewResult(55, 1))
		mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets", strings.NewReader(body))
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeEveryone},
			Session: &auth.SessionData{UserID: "u-member", DisplayName: "Member"},
			Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: false},
		})
		rec := httptest.NewRecorder()
		h.HandleCreateWebBet(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Bet models.Bet `json:"bet"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.Bet.AdminCreated {
			t.Errorf("expected AdminCreated=false for member bet")
		}
		if resp.Bet.CreatedByDiscordID == nil || *resp.Bet.CreatedByDiscordID != "u-member" {
			t.Errorf("expected CreatedByDiscordID=u-member, got %v", resp.Bet.CreatedByDiscordID)
		}
	})
}

func TestHandleResolveWebBet_CreatorScopedInEveryoneMode(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()
	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
		}).AddRow(9, "Member Bet", "Yes", "No", -110, -110, true, false, "g1", "u-creator"))

	req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/9/resolve", bytes.NewBufferString(`{"winningOption":1}`))
	req.SetPathValue("betId", "9")
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeEveryone},
		Session: &auth.SessionData{UserID: "u-other", DisplayName: "Other"},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: false},
	})
	rec := httptest.NewRecorder()
	h.HandleResolveWebBet(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-creator in everyone mode, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestRecordBetIntegrityAlertIfNeeded(t *testing.T) {
	t.Run("skips alert when resolver is admin", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		creator := "u-admin"
		betService.RecordBetIntegrityAlertIfNeeded(
			gdb,
			models.Bet{ID: 1, GuildID: "g1", Description: "Admin Bet", CreatedByDiscordID: &creator},
			1, "Yes", "u-admin", "Admin", true, "web",
		)
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("expected zero DB calls for admin resolution, got: %v", err)
		}
	})

	t.Run("records HIGH severity alert when non-admin created, resolved, and won straight wager", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		creator := "u-bookie"

		mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username"}).
				AddRow(5, "u-bookie", "g1", "Bookie"))
		mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).
				AddRow(12, 5, 1, 1, 100))
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `parlay_entries`").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectExec("INSERT INTO `bet_integrity_alerts`").
			WillReturnResult(sqlmock.NewResult(1, 1))

		betService.RecordBetIntegrityAlertIfNeeded(
			gdb,
			models.Bet{ID: 1, GuildID: "g1", Description: "Sus Bet", Option1: "Yes", Option2: "No", Odds1: 150, Odds2: -170, CreatedByDiscordID: &creator},
			1, "Yes", "u-bookie", "Bookie", false, "web",
		)
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet mock expectations: %v", err)
		}
	})
}

func TestHandleDismissIntegrityAlert(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()
	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	mock.ExpectExec("UPDATE `bet_integrity_alerts` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/integrity-alerts/14/dismiss", nil)
	req.SetPathValue("alertId", "14")
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1"},
		Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
	})
	rec := httptest.NewRecorder()
	h.HandleDismissIntegrityAlert(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestHandleCreateWebBet_AutoLockValidation(t *testing.T) {
	t.Run("accepts valid autoLockHours (48h)", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		mock.ExpectExec("INSERT INTO `bets`").WillReturnResult(sqlmock.NewResult(61, 1))
		mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets", strings.NewReader(
			`{"description":"Weekend Match","option1":"A","option2":"B","autoLockHours":48}`,
		))
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
			Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
			Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
		})
		rec := httptest.NewRecorder()
		h.HandleCreateWebBet(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			ClosesAt *time.Time `json:"closesAt"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.ClosesAt == nil {
			t.Fatalf("expected closesAt to be populated")
		}
		diff := time.Until(*resp.ClosesAt)
		if diff < 47*time.Hour || diff > 49*time.Hour {
			t.Errorf("expected closesAt ~48h ahead, got %v", diff)
		}
	})

	t.Run("rejects autoLockHours below 5 minutes or above 90 days", func(t *testing.T) {
		for _, payload := range []string{
			`{"description":"Too Short","option1":"A","option2":"B","autoLockHours":0.02}`,
			`{"description":"Too Long","option1":"A","option2":"B","autoLockHours":2500}`,
			`{"description":"Past Time","option1":"A","option2":"B","closesAt":"2020-01-01T00:00:00Z"}`,
		} {
			gdb, _, cleanup := openAPITestMockDB(t)
			h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

			req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets", strings.NewReader(payload))
			req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
				Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
				Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
				Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
			})
			rec := httptest.NewRecorder()
			h.HandleCreateWebBet(rec, req)
			cleanup()

			if rec.Code != http.StatusBadRequest {
				t.Errorf("payload %s: expected 400 Bad Request, got %d (%s)", payload, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestHandleLockWebBet_Rules(t *testing.T) {
	t.Run("rejects early lock on custom bet with auto-lock timer", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		lockAt := time.Now().UTC().Add(24 * time.Hour)
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "game_start_date",
			}).AddRow(11, "Auto Bet", "Yes", "No", -110, -110, true, false, "g1", lockAt))

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/11/lock", nil)
		req.SetPathValue("betId", "11")
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
			Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
			Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
		})
		rec := httptest.NewRecorder()
		h.HandleLockWebBet(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for early lock on auto-lock bet, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("allows authorized creator to lock manual custom bet", func(t *testing.T) {
		gdb, mock, cleanup := openAPITestMockDB(t)
		defer cleanup()
		h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
			}).AddRow(12, "Manual Bet", "Yes", "No", -110, -110, true, false, "g1", "u-creator"))
		mock.ExpectExec("UPDATE `bets` SET").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username"}).AddRow(1, "u-creator", "g1", "Creator"))
		mock.ExpectExec("INSERT INTO `watchlist_activities`").
			WillReturnResult(sqlmock.NewResult(1, 1))

		req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/12/lock", nil)
		req.SetPathValue("betId", "12")
		req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
			Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeEveryone},
			Session: &auth.SessionData{UserID: "u-creator", DisplayName: "Creator"},
			Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: false},
		})
		rec := httptest.NewRecorder()
		h.HandleLockWebBet(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d (%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestHandleGuildBets_ReturnsAllLockedUnresolvedBets(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()
	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	// 1. Open bets (none)
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WithArgs("g1", true, false).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id",
		}))

	// 2. Locked unresolved bets (no LIMIT clause — all must be returned)
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WithArgs("g1", false, false).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
		}).AddRow(42, "Locked Custom Bet", "Yes", "No", -110, -110, false, false, "g1", "u-admin"))

	// 3. Recent resolved bets (LIMIT 30)
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WithArgs("g1", true, 30).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
		}).AddRow(41, "Resolved Bet", "A", "B", -110, -110, false, true, "g1", "u-admin"))

	// 4. Current user lookup (not found -> skips myEntries & ticket count queries)
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	// 5. Bet entry counts grouped by bet_id and option
	mock.ExpectQuery("SELECT bet_id, `option`, COUNT\\(\\*\\) AS cnt FROM `bet_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"bet_id", "option", "cnt"}))

	// 6. Spin pools
	mock.ExpectQuery("SELECT \\* FROM `watchlist_spin_pools` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	req := httptest.NewRequest(http.MethodGet, "/api/guilds/g1/bets", nil)
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
		Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
	})
	rec := httptest.NewRecorder()
	h.HandleGuildBets(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d (%s)", rec.Code, rec.Body.String())
	}

	var resp struct {
		Bets []struct {
			ID        uint   `json:"id"`
			Active    bool   `json:"active"`
			Paid      bool   `json:"paid"`
			CanManage bool   `json:"canManage"`
		} `json:"bets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Bets) != 2 {
		t.Fatalf("expected 2 bets (1 locked + 1 resolved), got %d", len(resp.Bets))
	}
	if resp.Bets[0].ID != 42 || resp.Bets[0].Active || resp.Bets[0].Paid || !resp.Bets[0].CanManage {
		t.Fatalf("unexpected locked bet DTO: %+v", resp.Bets[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet mock expectations: %v", err)
	}
}

func TestHandleResolveWebBet_ResolvesLockedCustomBet(t *testing.T) {
	gdb, mock, cleanup := openAPITestMockDB(t)
	defer cleanup()
	h := handlers.New(nil, gdb, nil, "https://bot.perfectfall.com")

	// 1. Handler lookup
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
		}).AddRow(42, "Locked Custom Bet", "Yes", "No", -110, -110, false, false, "g1", "u-admin"))

	// 2. SettleBetByID atomic claim + reloads
	mock.ExpectExec("UPDATE `bets` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id",
		}).AddRow(42, "Locked Custom Bet", "Yes", "No", -110, -110, false, true, "g1", "u-admin"))
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name"}).AddRow(1, "g1", "Test Guild"))
	mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}))

	// 3. ConsumeFixForBet + ClearBetAttachments
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=").
		WillReturnResult(sqlmock.NewResult(0, 0))

	// 4. UpdateParlaysOnBetResolution
	mock.ExpectQuery("SELECT \\* FROM `parlay_entries` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id",
		}).AddRow(42, "Locked Custom Bet", "Yes", "No", -110, -110, false, true, "g1"))

	// 5. Activity log
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodPost, "/api/guilds/g1/bets/42/resolve", bytes.NewBufferString(`{"winningOption":1}`))
	req.SetPathValue("betId", "42")
	req = auth.WithGuildCtx(req, &auth.GuildRequestContext{
		Guild:   &models.Guild{GuildID: "g1", CustomBetsMode: models.CustomBetsModeAdmins},
		Session: &auth.SessionData{UserID: "u-admin", DisplayName: "Admin"},
		Mutual:  auth.MutualGuild{ID: "g1", IsAdmin: true},
	})
	rec := httptest.NewRecorder()
	h.HandleResolveWebBet(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK     bool   `json:"ok"`
		Winner string `json:"winner"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.OK || resp.Winner != "Yes" {
		t.Fatalf("unexpected resolve response: %+v", resp)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet mock expectations: %v", err)
	}
}
