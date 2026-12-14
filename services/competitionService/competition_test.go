package competitionService

import (
	"errors"
	"perfectOddsBot/models"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openCompetitionMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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
		_ = sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func TestParseCompetitionEndDate(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		input   string
		wantUTC time.Time
		wantErr bool
	}{
		{
			name:    "relative days",
			input:   "7d",
			wantUTC: now.Add(7 * 24 * time.Hour),
		},
		{
			name:    "relative weeks",
			input:   "2w",
			wantUTC: now.Add(14 * 24 * time.Hour),
		},
		{
			name:    "relative compound",
			input:   "1d 12h",
			wantUTC: now.Add(36 * time.Hour),
		},
		{
			name:    "date only UTC",
			input:   "2026-12-31",
			wantUTC: time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC),
		},
		{
			name:    "date time with EST",
			input:   "2026-12-31 20:00 EST",
			wantUTC: time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC),
		},
		{
			name:    "date time with JST",
			input:   "2026-12-20 09:00 JST",
			wantUTC: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "RFC3339",
			input:   "2026-12-25T18:30:00Z",
			wantUTC: time.Date(2026, 12, 25, 18, 30, 0, 0, time.UTC),
		},
		{
			name:    "past date rejected",
			input:   "2026-12-09",
			wantErr: true,
		},
		{
			name:    "too short rejected",
			input:   "30s",
			wantErr: true,
		},
		{
			name:    "over 365 days rejected",
			input:   "400d",
			wantErr: true,
		},
		{
			name:    "date time with CEST uses fixed UTC+2",
			input:   "2026-12-20 12:00 CEST",
			wantUTC: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
		},
		{
			name:    "duration overflow rejected",
			input:   "9999999999d",
			wantErr: true,
		},
		{
			name:    "invalid string",
			input:   "next tuesday",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCompetitionEndDate(tc.input, now)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if !got.Equal(tc.wantUTC) {
				t.Fatalf("ParseCompetitionEndDate(%q) = %v, want %v", tc.input, got, tc.wantUTC)
			}
		})
	}
}

func TestSelectCompetitionWinners_TiebreakAndCoWinners(t *testing.T) {
	users := []models.User{
		{DiscordID: "u1", Points: 2500},
		{DiscordID: "u2", Points: 2500},
		{DiscordID: "u3", Points: 1800},
	}

	// Co-winners mode returns both tied #1 users.
	coIDs, pts := SelectCompetitionWinners(users, models.CompetitionTiebreakCoWinners, map[string]int{"u1": 1, "u2": 5})
	if pts != 2500 || len(coIDs) != 2 || coIDs[0] != "u1" || coIDs[1] != "u2" {
		t.Fatalf("co-winners got (%v, %.0f), want ([u1 u2], 2500)", coIDs, pts)
	}

	// Bets-won tiebreak picks u2 (5 wins > 1 win).
	tbIDs, _ := SelectCompetitionWinners(users, models.CompetitionTiebreakBetsWon, map[string]int{"u1": 1, "u2": 5})
	if len(tbIDs) != 1 || tbIDs[0] != "u2" {
		t.Fatalf("bets_won tiebreak got %v, want [u2]", tbIDs)
	}

	// If competition wins are also tied, falls back to co-winners.
	stillTiedIDs, _ := SelectCompetitionWinners(users, models.CompetitionTiebreakBetsWon, map[string]int{"u1": 3, "u2": 3})
	if len(stillTiedIDs) != 2 {
		t.Fatalf("bets_won still-tied fallback got %v, want 2 co-winners", stillTiedIDs)
	}
}

func TestCompleteCompetition_AtomicClaimPreventsDoubleRun(t *testing.T) {
	db, mock, cleanup := openCompetitionMockDB(t)
	defer cleanup()

	mock.ExpectExec("UPDATE `points_competitions` SET `status`=\\?,`updated_at`=\\? WHERE").
		WithArgs(models.CompetitionStatusCompleting, sqlmock.AnyArg(), uint(9), models.CompetitionStatusActive, false).
		WillReturnResult(sqlmock.NewResult(0, 0))

	_, err := CompleteCompetition(nil, db, 9, "admin-1")
	if !errors.Is(err, ErrCompetitionNotActive) {
		t.Fatalf("expected ErrCompetitionNotActive, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestCompleteCompetition_ResetOnEndOnlyResetsPoints(t *testing.T) {
	db, mock, cleanup := openCompetitionMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)
	starts := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ends := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

	mock.ExpectExec("UPDATE `points_competitions` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("SELECT \\* FROM `points_competitions` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "name", "starts_at", "ends_at", "tiebreak_mode",
			"reset_on_start", "reset_on_end", "status", "is_legacy",
		}).AddRow(5, "g1", "Dec Sprint", starts, ends, "bets_won", false, true, "completing", false))

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "starting_points", "language"}).
			AddRow(1, "g1", 1500.0, "en-US"))

	nameAlice := "Alice"
	nameBob := "Bob"
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(5, "u-bob", "g1", nameBob, 3000.0).
			AddRow(10, "u-alice", "g1", nameAlice, 3000.0))

	// Competition wins query (Alice=4, Bob=2)
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, COUNT\\(\\*\\) AS cnt FROM `bet_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "cnt"}).
			AddRow("u-alice", 4).
			AddRow("u-bob", 2))

	// Superlatives queries return empty (all 6 categories omitted)
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, COALESCE").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "total", "cnt"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, COALESCE\\(SUM\\(parlays\\.amount\\)").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "total", "cnt"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.amount").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "amount", "final_payout", "description"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, parlays\\.amount").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "amount"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.won").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "won"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.option").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "option", "entry_odds", "odds1", "odds2", "description"}))
	mock.ExpectQuery("SELECT user_discord_id, COUNT\\(\\*\\) AS cnt FROM `card_draw_histories`").
		WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "cnt"}))
	mock.ExpectQuery("SELECT user_discord_id, COUNT\\(\\*\\) AS cnt FROM `watchlist_ratings`").
		WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "cnt"}))

	// ResetOnEnd resets users.points to 1500.0 and clears active card curses/timers (keeping held cards) atomically with saving competition.
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `users` SET `points`=\\?,`updated_at`=\\? WHERE guild_id = \\?").
		WithArgs(1500.0, sqlmock.AnyArg(), "g1").
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND expires_at IS NOT NULL").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND card_id IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND card_id IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE `users` SET `bet_lockout_until`=\\?,`updated_at`=\\? WHERE \\(guild_id = \\? AND bet_lockout_until IS NOT NULL\\)").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE `guilds` SET .*`bagman_active_until`.*WHERE guild_id = \\?").
		WillReturnResult(sqlmock.NewResult(0, 1))

	// Save completed competition
	mock.ExpectExec("UPDATE `points_competitions` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// LogActivity insert
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	comp, err := CompleteCompetition(nil, db, 5, "admin-1")
	if err != nil {
		t.Fatalf("CompleteCompetition failed: %v", err)
	}
	if comp.Status != models.CompetitionStatusCompleted {
		t.Errorf("Status = %q, want completed", comp.Status)
	}
	winners := comp.WinnerDiscordIDsSlice()
	if len(winners) != 1 || winners[0] != "u-alice" {
		t.Errorf("winners = %v, want [u-alice] via bets_won tiebreak", winners)
	}
	standings := comp.FinalStandingsSlice()
	if len(standings) < 2 || standings[0].DiscordID != "u-alice" || !standings[0].IsWinner || standings[0].Rank != 1 {
		t.Errorf("expected u-alice ranked #1 as winner in standings, got %+v", standings)
	}
	if len(comp.AwardsSlice()) != 0 {
		t.Errorf("expected 0 awards when activity is empty, got %+v", comp.AwardsSlice())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestComputeSuperlatives_MinThresholdAndChaosDrawHistory(t *testing.T) {
	db, mock, cleanup := openCompetitionMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)
	guild := &models.Guild{GuildID: "g1", Language: "en-US"}
	starts := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ends := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

	// 1. Degenerate
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, COALESCE\\(SUM\\(bet_entries\\.amount\\)").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "total", "cnt"}).AddRow("u1", 800.0, 4))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, COALESCE\\(SUM\\(parlays\\.amount\\)").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "total", "cnt"}).AddRow("u1", 200.0, 1))

	// 2. Bad beat empty
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.amount").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "amount", "final_payout", "description"}))
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, parlays\\.amount").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "amount"}))

	// 3. Sharpshooter: u2 has 2/2 (100%, below min 3!) while u1 has 3/4 (75%, qualifies!)
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.won").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "won"}).
			AddRow("u2", true).AddRow("u2", true).
			AddRow("u1", true).AddRow("u1", true).AddRow("u1", true).AddRow("u1", false))

	// 4. Underdog: empty
	mock.ExpectQuery("SELECT users\\.discord_id AS discord_id, bet_entries\\.option").
		WillReturnRows(sqlmock.NewRows([]string{"discord_id", "option", "entry_odds", "odds1", "odds2", "description"}))

	// 5. Chaos Agent from card_draw_histories
	mock.ExpectQuery("SELECT user_discord_id, COUNT\\(\\*\\) AS cnt FROM `card_draw_histories`").
		WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "cnt"}).AddRow("u3", 11))

	// 6. Top Critic empty
	mock.ExpectQuery("SELECT user_discord_id, COUNT\\(\\*\\) AS cnt FROM `watchlist_ratings`").
		WillReturnRows(sqlmock.NewRows([]string{"user_discord_id", "cnt"}))

	// Username lookups
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u1", "g1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username"}).AddRow(1, "u1", "g1", "Alice"))
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u1", "g1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username"}).AddRow(1, "u1", "g1", "Alice"))
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u3", "g1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username"}).AddRow(3, "u3", "g1", "Charlie"))

	awards := ComputeSuperlatives(db, nil, guild, starts, ends)
	if len(awards) != 3 {
		t.Fatalf("expected 3 awards (degenerate, sharpshooter, chaos_agent), got %d: %+v", len(awards), awards)
	}
	if awards[0].Key != "biggest_degenerate" || !strings.Contains(awards[0].Detail, "1,000 pts") {
		t.Errorf("unexpected award[0]: %+v", awards[0])
	}
	if awards[1].Key != "sharpshooter" || awards[1].WinnerDiscordID != "u1" {
		t.Errorf("expected u1 for sharpshooter (>=3 bets), got %+v", awards[1])
	}
	if awards[2].Key != "chaos_agent" || awards[2].WinnerDiscordID != "u3" {
		t.Errorf("expected u3 for chaos_agent, got %+v", awards[2])
	}
}

func TestLegacyPermissionsAndHallOfFame(t *testing.T) {
	db, mock, cleanup := openCompetitionMockDB(t)
	defer cleanup()

	// Updating/deleting a non-legacy competition returns ErrNotLegacyCompetition.
	mock.ExpectQuery("SELECT \\* FROM `points_competitions` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "name", "is_legacy", "status"}).
			AddRow(12, "g1", "Season 1", false, "completed"))

	if err := DeleteLegacyWinner(db, "g1", 12); !errors.Is(err, ErrNotLegacyCompetition) {
		t.Fatalf("expected ErrNotLegacyCompetition, got %v", err)
	}

	u1 := "u-alex"
	history := []models.PointsCompetition{
		{
			Status:               models.CompetitionStatusCompleted,
			IsLegacy:             false,
			WinnerDiscordIDsJSON: `["u-alex","u-sam"]`,
			WinnerPoints:         4200,
		},
		{
			Status:             models.CompetitionStatusCompleted,
			IsLegacy:           true,
			WinnerDiscordID:    &u1,
			WinnerNameFallback: "Alex",
			WinnerPoints:       3100,
		},
		{
			Status:             models.CompetitionStatusCompleted,
			IsLegacy:           true,
			WinnerNameFallback: "FormerMember",
			WinnerPoints:       2900,
		},
	}
	hof := BuildHallOfFame(nil, nil, "g1", history)
	if len(hof) != 3 {
		t.Fatalf("expected 3 HOF entries, got %d: %+v", len(hof), hof)
	}
	if hof[0].DiscordID != "u-alex" || hof[0].Wins != 2 || hof[0].LegacyWins != 1 || hof[0].BestPoints != 4200 {
		t.Errorf("unexpected top HOF entry: %+v", hof[0])
	}
}

func TestParseLegacyEndDate(t *testing.T) {
	if got, err := ParseLegacyEndDate("   "); err != nil || got != nil {
		t.Fatalf("empty input: got (%v, %v), want (nil, nil)", got, err)
	}

	gotDate, err := ParseLegacyEndDate("2024-04-09")
	if err != nil || gotDate == nil {
		t.Fatalf("YYYY-MM-DD parse failed: (%v, %v)", gotDate, err)
	}
	wantDate := time.Date(2024, 4, 9, 12, 0, 0, 0, time.UTC)
	if !gotDate.Equal(wantDate) {
		t.Fatalf("YYYY-MM-DD got %v, want %v", gotDate, wantDate)
	}

	gotRFC, err := ParseLegacyEndDate("2025-04-08T19:30:00-04:00")
	if err != nil || gotRFC == nil {
		t.Fatalf("RFC3339 parse failed: (%v, %v)", gotRFC, err)
	}
	wantRFC := time.Date(2025, 4, 8, 23, 30, 0, 0, time.UTC)
	if !gotRFC.Equal(wantRFC) {
		t.Fatalf("RFC3339 got %v, want %v", gotRFC, wantRFC)
	}

	if _, err := ParseLegacyEndDate("not-a-date"); err == nil {
		t.Fatal("expected error for invalid end date, got nil")
	}
}
