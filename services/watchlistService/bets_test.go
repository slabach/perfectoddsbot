package watchlistService

import (
	"errors"
	"strings"
	"testing"
	"time"

	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

func openWatchlistMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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

func TestCloseRatingOUBetWagering_SkipsAlreadyPaidOrClosed(t *testing.T) {
	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	// Already paid in-memory short-circuits with zero DB calls
	paidBet := &models.Bet{ID: 10, Paid: true, Active: false}
	if err := CloseRatingOUBetWagering(nil, db, paidBet); err != nil {
		t.Fatalf("unexpected error for paid bet: %v", err)
	}

	// Concurrent worker already closed/paid in DB (RowsAffected == 0) -> no further queries
	mock.ExpectExec("UPDATE `bets` SET `active`=\\?").
		WithArgs(false, sqlmock.AnyArg(), uint(11), false, true).
		WillReturnResult(sqlmock.NewResult(0, 0))

	racedBet := &models.Bet{ID: 11, GuildID: "g1", Paid: false, Active: true}
	if err := CloseRatingOUBetWagering(nil, db, racedBet); err != nil {
		t.Fatalf("unexpected error on 0-row close race: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestCloseRatingOUBetWagering_ClosesActiveBet(t *testing.T) {
	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	line := 8.1
	itemID := uint(5)
	bet := &models.Bet{
		ID:              12,
		GuildID:         "g1",
		Description:     "Server Avg Rating for The Big Lebowski — Over or Under 8.1?",
		Option1:         "Over 8.1",
		Option2:         "Under 8.1",
		Odds1:           -110,
		Odds2:           -110,
		Active:          true,
		Paid:            false,
		WatchlistItemID: &itemID,
		RatingOverUnder: &line,
	}

	mock.ExpectExec("UPDATE `bets` SET `active`=\\?").
		WithArgs(false, sqlmock.AnyArg(), uint(12), false, true).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}).AddRow(5, 3, "The Big Lebowski"))
	mock.ExpectQuery("SELECT \\* FROM `watchlist_lists` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(3, "Movie Night"))
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := CloseRatingOUBetWagering(nil, db, bet); err != nil {
		t.Fatalf("CloseRatingOUBetWagering failed: %v", err)
	}
	if bet.Active {
		t.Errorf("expected bet.Active=false after close")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestRefundBinaryBetPush_AlreadyResolved_BlocksDoubleRefund(t *testing.T) {
	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	bet := &models.Bet{ID: 21, Active: true, Paid: false}

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `bets` SET").
		WithArgs(false, true, sqlmock.AnyArg(), uint(21), false).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	err := RefundBinaryBetPush(db, bet)
	if !errors.Is(err, betService.ErrBetAlreadyResolved) {
		t.Fatalf("expected ErrBetAlreadyResolved, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestRefundBinaryBetPush_RefundsAllEntriesAtomically(t *testing.T) {
	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	bet := &models.Bet{ID: 22, Active: true, Paid: false}

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `bets` SET").
		WithArgs(false, true, sqlmock.AnyArg(), uint(22), false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
		WithArgs(uint(22)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).
			AddRow(1, 100, 22, 1, 75).
			AddRow(2, 200, 22, 2, 125))
	mock.ExpectExec("UPDATE `users` SET `points`=points \\+ \\? WHERE id = \\?").
		WithArgs(float64(75), uint(100)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `users` SET `points`=points \\+ \\? WHERE id = \\?").
		WithArgs(float64(125), uint(200)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := RefundBinaryBetPush(db, bet); err != nil {
		t.Fatalf("RefundBinaryBetPush failed: %v", err)
	}
	if bet.Active || !bet.Paid {
		t.Errorf("expected bet Active=false Paid=true, got Active=%v Paid=%v", bet.Active, bet.Paid)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAutoResolveRatingBet_NoRatingsAndExactPush(t *testing.T) {
	t.Run("no ratings with refundIfNoRatings=false returns ErrNoRatingsSubmitted", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		itemID := uint(8)
		line := 7.5
		bet := &models.Bet{
			ID:              30,
			GuildID:         "g1",
			WatchlistItemID: &itemID,
			RatingOverUnder: &line,
		}

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}).AddRow(8, 2, "Dune"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_ratings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "watchlist_item_id", "score"}))

		_, err := AutoResolveRatingBet(nil, db, bet, "", "u1", "Admin", "", false)
		if !errors.Is(err, ErrNoRatingsSubmitted) {
			t.Fatalf("expected ErrNoRatingsSubmitted, got %v", err)
		}
	})

	t.Run("no ratings with refundIfNoRatings=true refunds and marks NoRatings", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		itemID := uint(8)
		line := 7.5
		bet := &models.Bet{
			ID:              31,
			GuildID:         "g1",
			Description:     "Dune O/U 7.5",
			WatchlistItemID: &itemID,
			RatingOverUnder: &line,
		}

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}).AddRow(8, 2, "Dune"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_ratings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "watchlist_item_id", "score"}))
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE `bets` SET").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).AddRow(1, 50, 31, 1, 40))
		mock.ExpectExec("UPDATE `users` SET `points`=points \\+ \\? WHERE id = \\?").
			WithArgs(float64(40), uint(50)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))

		res, err := AutoResolveRatingBet(nil, db, bet, "", "scheduler", "Wheel Spin", "next spin", true)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !res.Pushed || !res.NoRatings {
			t.Errorf("expected Pushed=true NoRatings=true, got %+v", res)
		}
	})

	t.Run("exact average tie pushes and refunds", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		itemID := uint(9)
		line := 8.0
		bet := &models.Bet{
			ID:              32,
			GuildID:         "g1",
			Description:     "Arrival O/U 8.0",
			WatchlistItemID: &itemID,
			RatingOverUnder: &line,
		}

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}).AddRow(9, 2, "Arrival"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_ratings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "watchlist_item_id", "score"}).
				AddRow(1, 9, 7.5).
				AddRow(2, 9, 8.5))
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE `bets` SET").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).AddRow(1, 60, 32, 2, 100))
		mock.ExpectExec("UPDATE `users` SET `points`=points \\+ \\? WHERE id = \\?").
			WithArgs(float64(100), uint(60)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))

		res, err := AutoResolveRatingBet(nil, db, bet, "", "u1", "Admin", "", false)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !res.Pushed || res.NoRatings || res.AverageRating != 8.0 || res.RatingCount != 2 {
			t.Errorf("unexpected push result: %+v", res)
		}
	})
}

func TestClosePoll_AlreadyClosedRace_ReturnsError(t *testing.T) {
	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	poll := &models.WatchlistPoll{Model: gorm.Model{ID: 77}}

	// Initial load shows open poll
	mock.ExpectQuery("SELECT \\* FROM `watchlist_polls` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "list_id", "question", "closed"}).
			AddRow(77, "g1", 3, "What to watch?", false))
	mock.ExpectQuery("SELECT \\* FROM `watchlist_poll_options` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "poll_id", "label"}).
			AddRow(1, 77, "Dune").
			AddRow(2, 77, "Arrival"))
	mock.ExpectQuery("SELECT \\* FROM `watchlist_poll_votes` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "poll_id", "option_id", "user_discord_id"}).
			AddRow(1, 77, 1, "u1"))

	// Atomic close loses race (RowsAffected == 0)
	mock.ExpectExec("UPDATE `watchlist_polls` SET").
		WillReturnResult(sqlmock.NewResult(0, 0))

	_, err := ClosePoll(nil, db, poll, "u1", "Admin", false)
	if err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected 'already closed' error on race, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestBuildRatingOUBetEmbedAndComponents(t *testing.T) {
	closesAt := time.Now().UTC().Add(12 * time.Hour)
	item := &models.WatchlistItem{Title: "The Big Lebowski", ExternalRating: 8.1, ExternalRatingSource: "imdb"}

	openEmbed := BuildRatingOUBetEmbed(item, "Movie Night", 8.1, -110, -110, &closesAt, false)
	if !strings.Contains(openEmbed.Title, "Over/Under") || len(openEmbed.Fields) != 3 {
		t.Errorf("unexpected open embed: title=%q fields=%d", openEmbed.Title, len(openEmbed.Fields))
	}

	openRows := GetRatingOUBetComponents("Over 8.1", "Under 8.1", 55, false)
	if len(openRows) != 1 {
		t.Fatalf("expected single ActionsRow for open Rating O/U bet, got %d rows", len(openRows))
	}
	row := openRows[0].(discordgo.ActionsRow)
	if len(row.Components) != 3 {
		t.Fatalf("expected 3 buttons (Over, Under, Resolve Bet), got %d", len(row.Components))
	}
	for _, c := range row.Components {
		btn := c.(discordgo.Button)
		if strings.Contains(strings.ToLower(btn.Label), "close") {
			t.Errorf("unexpected Close Betting button on Rating O/U bet: %q", btn.Label)
		}
	}

	closedEmbed := BuildRatingOUBetEmbed(item, "Movie Night", 8.1, -110, -110, &closesAt, true)
	if !strings.Contains(closedEmbed.Title, "Closed") || len(closedEmbed.Fields) != 2 {
		t.Errorf("unexpected closed embed: title=%q fields=%d", closedEmbed.Title, len(closedEmbed.Fields))
	}

	closedRows := GetRatingOUBetComponents("Over 8.1", "Under 8.1", 55, true)
	if len(closedRows) != 1 {
		t.Fatalf("expected 1 ActionsRow when closed, got %d", len(closedRows))
	}
	cRow := closedRows[0].(discordgo.ActionsRow)
	if len(cRow.Components) != 1 {
		t.Fatalf("expected only Resolve Bet button when wagering closed, got %d", len(cRow.Components))
	}
	if btn := cRow.Components[0].(discordgo.Button); btn.CustomID != "wl_bet_autoresolve_55" {
		t.Errorf("unexpected button CustomID: %q", btn.CustomID)
	}
}

func TestFindDuplicateOnList_UsesGORMColumnIMDbID(t *testing.T) {
	// Verify GORM's actual NamingStrategy column name for WatchlistItem.IMDbID
	if col := (schema.NamingStrategy{}).ColumnName("", "IMDbID"); col != "im_db_id" {
		t.Fatalf("unexpected GORM column name for IMDbID: got %q, want im_db_id", col)
	}

	db, mock, cleanup := openWatchlistMockDB(t)
	defer cleanup()

	// 1. External ID lookup misses
	mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*external_source = \\? AND external_id = \\?").
		WillReturnRows(sqlmock.NewRows([]string{"id", "title"}))

	// 2. IMDb ID lookup MUST query `im_db_id` (not `imdb_id`) and finds duplicate
	mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*LOWER\\(im_db_id\\) = LOWER\\(\\?\\)").
		WithArgs(uint(3), "tt16311594", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title", "im_db_id"}).
			AddRow(44, 3, "F1", "tt16311594"))

	dup, err := FindDuplicateOnList(db, 3, "movie", "tmdb", "911430", "tt16311594", "F1", 2025, 0)
	if err != nil {
		t.Fatalf("FindDuplicateOnList returned error: %v", err)
	}
	if dup == nil || dup.ID != 44 {
		t.Fatalf("expected duplicate item #44, got %+v", dup)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestLookupListItem_NumericIDNeverMatchesSubstringTitle(t *testing.T) {
	t.Run("autocomplete id:49 on wrong list returns cross-list error and never runs LIKE", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*id = \\? AND list_id = \\?").
			WithArgs(uint64(49), uint(9), 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE `watchlist_items`.`id` = \\?").
			WithArgs(uint64(49), 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}).AddRow(49, 1, "Top Gun"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_lists` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "Watchlist"))

		_, err := lookupListItem(db, 9, "id:49")
		if err == nil || !strings.Contains(err.Error(), "Top Gun") || !strings.Contains(err.Error(), "Watchlist") {
			t.Fatalf("expected cross-list error mentioning Top Gun & Watchlist, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("plain numeric 49 never falls through to LIKE '%49%' (Blade Runner 2049)", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*id = \\? AND list_id = \\?").
			WithArgs(uint64(49), uint(9), 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE .*LOWER\\(title\\) = LOWER\\(\\?\\)").
			WithArgs(uint(9), "49", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE `watchlist_items`.`id` = \\?").
			WithArgs(uint64(49), 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title"}))

		_, err := lookupListItem(db, 9, "49")
		if err == nil || !strings.Contains(err.Error(), "could not find") {
			t.Fatalf("expected not-found error without LIKE match, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("resolveListAndItem with blank listArg resolves autocomplete id directly to its owning list", func(t *testing.T) {
		db, mock, cleanup := openWatchlistMockDB(t)
		defer cleanup()

		mock.ExpectQuery("SELECT \\* FROM `watchlist_items` WHERE `watchlist_items`.`id` = \\?").
			WithArgs(uint64(88), 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "guild_id", "title"}).
				AddRow(88, 9, "g1", "Top Gun"))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_lists` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "name", "is_personal"}).
				AddRow(9, "g1", "test list", false))
		mock.ExpectQuery("SELECT \\* FROM `watchlist_item_tags` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"watchlist_item_id", "watchlist_tag_id"}))

		list, item, err := resolveListAndItem(db, &models.Guild{GuildID: "g1"}, "u1", "", "id:88")
		if err != nil {
			t.Fatalf("resolveListAndItem failed: %v", err)
		}
		if list.Name != "test list" || item.Title != "Top Gun" {
			t.Fatalf("unexpected resolution: list=%q item=%q", list.Name, item.Title)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}
