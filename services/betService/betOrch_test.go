package betService

import (
	"database/sql/driver"
	"errors"
	"math"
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

func openBetTestMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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

func TestSettleBetByID_AlreadyResolved_BlocksDoublePayout(t *testing.T) {
	db, mock, cleanup := openBetTestMockDB(t)
	defer cleanup()

	// Atomic claim matches 0 rows (bet already paid or missing) -> must abort immediately with zero payouts.
	mock.ExpectExec("UPDATE `bets` SET").
		WithArgs(false, true, sqlmock.AnyArg(), 1, sqlmock.AnyArg(), uint(42), "guild-1", false).
		WillReturnResult(sqlmock.NewResult(0, 0))

	res, err := SettleBetByID(nil, db, "guild-1", 42, 1)
	if !errors.Is(err, ErrBetAlreadyResolved) {
		t.Fatalf("expected ErrBetAlreadyResolved, got res=%+v err=%v", res, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations (must not run any payout queries after 0-row claim): %v", err)
	}
}

func TestSettleBetByID_WinnerAndLoser_UpdatesBalancesPoolAndParlays(t *testing.T) {
	db, mock, cleanup := openBetTestMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)

	// 1. Atomic bet claim succeeds (1 row affected)
	mock.ExpectExec("UPDATE `bets` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	// 2. Load claimed bet (SettleBetByID + UpdateParlaysOnBetResolution)
	for k := 0; k < 2; k++ {
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2",
				"active", "paid", "guild_id", "channel_id",
			}).AddRow(42, "Purdue @ Indiana", "Purdue -3.5", "Indiana +3.5", -110, -110, false, true, "guild-1", "chan-1"))
	}
	mock.ExpectQuery("SELECT \\* FROM `bet_options` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bet_id", "option_number", "label", "odds", "bet_count"}))

	// 3. Load guild (initial load + ApplyTheDevil + ApplyTheEmperor)
	for k := 0; k < 3; k++ {
		mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "pool"}).
				AddRow(7, "guild-1", "Test Guild", 100.0))
	}

	// 4. Load bet entries (Alice wins 110 @ -110 => 210.0; Bob loses 50)
	mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).
			AddRow(1, 10, 42, 1, 110).
			AddRow(2, 20, 42, 2, 50))

	// 5. Load users by explicit ID (scoped with WithArgs so MatchExpectationsInOrder(false) cannot mix them up)
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE id = \\?").
		WithArgs(uint(10), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(10, "u-alice", "guild-1", "Alice", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE id = \\?").
		WithArgs(uint(20), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(20, "u-bob", "guild-1", "Bob", 300.0))

	// Username lookups (GetUsernameWithDB queries users by discord_id & guild_id)
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u-alice", "guild-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(10, "u-alice", "guild-1", "Alice", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u-bob", "guild-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(20, "u-bob", "guild-1", "Bob", 300.0))

	// Card & inventory queries return empty (no active cards)
	emptyInv := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "user_id", "card_id", "guild_id"})
	}
	for k := 0; k < 25; k++ {
		mock.ExpectQuery("SELECT .* FROM `user_inventories`").WillReturnRows(emptyInv())
	}
	for k := 0; k < 10; k++ {
		mock.ExpectQuery("SELECT .* FROM `cards`").WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}))
	}
	for k := 0; k < 5; k++ {
		mock.ExpectExec("UPDATE `user_inventories`").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("DELETE FROM `user_inventories`").WillReturnResult(sqlmock.NewResult(0, 0))
	}

	// Atomic user balance/stat updates:
	// Alice (id=10): points + 210, total_bets_won + 1, total_points_won + 210
	mock.ExpectExec("UPDATE `users` SET").
		WithArgs(float64(210), float64(210), sqlmock.AnyArg(), uint(10)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `bet_entries` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	// Bob (id=20): total_bets_lost + 1, total_points_lost + 50
	mock.ExpectExec("UPDATE `users` SET").
		WithArgs(float64(50), sqlmock.AnyArg(), uint(20)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `bet_entries` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	// Guild pool credited with Bob's 50 lost points
	mock.ExpectExec("UPDATE `guilds` SET `pool`=pool \\+ \\?").
		WithArgs(float64(50), uint(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	// Parlay lookup (no parlays on this bet)
	mock.ExpectQuery("SELECT .* FROM `parlay_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "parlay_id", "bet_id"}))

	res, err := SettleBetByID(nil, db, "guild-1", 42, 1)
	if err != nil {
		t.Fatalf("SettleBetByID failed: %v", err)
	}
	if res.WinningOptionName != "Purdue -3.5" {
		t.Errorf("WinningOptionName = %q, want Purdue -3.5", res.WinningOptionName)
	}
	if math.Abs(res.TotalPayout-210.0) > 0.01 {
		t.Errorf("TotalPayout = %.2f, want 210.00", res.TotalPayout)
	}
	if !strings.Contains(res.WinnersList, "Alice") || !strings.Contains(res.WinnersList, "210 pts") {
		t.Errorf("WinnersList missing Alice payout: %q", res.WinnersList)
	}
	if !strings.Contains(res.LosersList, "Bob") || !strings.Contains(res.LosersList, "50 pts") {
		t.Errorf("LosersList missing Bob loss: %q", res.LosersList)
	}
	if !res.Bet.Paid || res.Bet.Active {
		t.Errorf("expected Bet Paid=true Active=false, got Paid=%v Active=%v", res.Bet.Paid, res.Bet.Active)
	}
}

func TestSettleBetByID_Option2Wins_PositiveOdds_NoPoolUpdate(t *testing.T) {
	db, mock, cleanup := openBetTestMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)

	mock.ExpectExec("UPDATE `bets` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	for k := 0; k < 2; k++ {
		mock.ExpectQuery("SELECT \\* FROM `bets` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2",
				"active", "paid", "guild_id", "channel_id",
			}).AddRow(99, "Underdog ML", "Favorite", "Underdog", -250, 200, false, true, "guild-1", "chan-1"))
	}
	mock.ExpectQuery("SELECT \\* FROM `bet_options` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bet_id", "option_number", "label", "odds", "bet_count"}))

	for k := 0; k < 3; k++ {
		mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "pool"}).
				AddRow(7, "guild-1", "Test Guild", 50.0))
	}

	// Single winning entry on Option 2: 100 @ +200 => payout 300.0, 0 losers => no guild pool update
	mock.ExpectQuery("SELECT \\* FROM `bet_entries` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "bet_id", "option", "amount"}).
			AddRow(5, 30, 99, 2, 100))

	mock.ExpectQuery("SELECT \\* FROM `users` WHERE id = \\?").
		WithArgs(uint(30), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(30, "u-carol", "guild-1", "Carol", 200.0))

	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .*discord_id = \\?").
		WithArgs("u-carol", "guild-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "username", "points"}).
			AddRow(30, "u-carol", "guild-1", "Carol", 200.0))

	for k := 0; k < 25; k++ {
		mock.ExpectQuery("SELECT .* FROM `user_inventories`").
			WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "card_id", "guild_id"}))
	}
	for k := 0; k < 10; k++ {
		mock.ExpectQuery("SELECT .* FROM `cards`").
			WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}))
	}
	for k := 0; k < 5; k++ {
		mock.ExpectExec("UPDATE `user_inventories`").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("DELETE FROM `user_inventories`").WillReturnResult(sqlmock.NewResult(0, 0))
	}

	// Carol (id=30): points + 300, total_bets_won + 1, total_points_won + 300
	mock.ExpectExec("UPDATE `users` SET").
		WithArgs(float64(300), float64(300), sqlmock.AnyArg(), uint(30)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `bet_entries` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	// NOTE: intentionally NO guild pool UPDATE expectation — if lostPoolAmount > 0 ran, sqlmock would fail!

	mock.ExpectQuery("SELECT .* FROM `parlay_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "parlay_id", "bet_id"}))

	res, err := SettleBetByID(nil, db, "guild-1", 99, 2)
	if err != nil {
		t.Fatalf("SettleBetByID failed: %v", err)
	}
	if res.WinningOptionName != "Underdog" {
		t.Errorf("WinningOptionName = %q, want Underdog", res.WinningOptionName)
	}
	if math.Abs(res.TotalPayout-300.0) > 0.01 {
		t.Errorf("TotalPayout = %.2f, want 300.00", res.TotalPayout)
	}
	if !strings.Contains(res.WinnersList, "Carol") || !strings.Contains(res.WinnersList, "300 pts") {
		t.Errorf("WinnersList = %q, expected Carol with 300 pts", res.WinnersList)
	}
	if res.LosersList != "" {
		t.Errorf("LosersList = %q, want empty", res.LosersList)
	}
}

// Compile-time check that driver.Value is usable if we add custom matchers.
var _ driver.Value

func TestParseAutoLockDuration(t *testing.T) {
	tests := []struct {
		input   string
		want    time.Duration
		wantErr bool
	}{
		{"", 0, false},
		{"none", 0, false},
		{"manual", 0, false},
		{"30m", 30 * time.Minute, false},
		{"2h", 2 * time.Hour, false},
		{"1.5h", 90 * time.Minute, false},
		{"2d", 48 * time.Hour, false},
		{"1w", 7 * 24 * time.Hour, false},
		{"1d 12h", 36 * time.Hour, false},
		{"2h30m", 150 * time.Minute, false},
		{"48", 48 * time.Hour, false},
		{"90d", 90 * 24 * time.Hour, false},
		{"4m", 0, true},
		{"91d", 0, true},
		{"-2h", 0, true},
		{"tomorrow", 0, true},
		{"2month", 0, true},
		{"2d foo", 0, true},
	}

	for _, tc := range tests {
		got, err := ParseAutoLockDuration(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseAutoLockDuration(%q): expected error, got %v", tc.input, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseAutoLockDuration(%q): unexpected error: %v", tc.input, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseAutoLockDuration(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestCustomBetEmbedAndComponents_AutoLockVsManual(t *testing.T) {
	lockAt := time.Date(2026, 12, 4, 19, 0, 0, 0, time.UTC)

	autoBet := models.Bet{
		ID:            10,
		Description:   "Trivia Night",
		Option1:       "Team A",
		Option2:       "Team B",
		Odds1:         -110,
		Odds2:         120,
		GameStartDate: &lockAt,
	}
	openEmbed := BuildCustomBetEmbed(autoBet, "Created by Alice", false, 0x3498db)
	if len(openEmbed.Fields) != 3 || !strings.Contains(openEmbed.Fields[2].Name, "Betting Closes") {
		t.Fatalf("expected 3 fields with Betting Closes on auto-lock open embed, got %+v", openEmbed.Fields)
	}
	if !strings.Contains(openEmbed.Fields[2].Value, "<t:") {
		t.Errorf("expected Discord dynamic timestamp in Betting Closes field, got %q", openEmbed.Fields[2].Value)
	}

	// Open auto-lock bet MUST omit Close Betting button (2 wager buttons + 1 resolve button = 3)
	autoComps := GetCustomBetComponents(autoBet, false)
	row := autoComps[0].(discordgo.ActionsRow)
	if len(row.Components) != 3 {
		t.Fatalf("expected 3 buttons (no Close Betting) on auto-lock custom bet, got %d", len(row.Components))
	}

	// Open manual-lock bet MUST include Close Betting button (2 wager + 1 lock + 1 resolve = 4)
	manualBet := autoBet
	manualBet.GameStartDate = nil
	manualComps := GetCustomBetComponents(manualBet, false)
	manualRow := manualComps[0].(discordgo.ActionsRow)
	if len(manualRow.Components) != 4 {
		t.Fatalf("expected 4 buttons (including Close Betting) on manual custom bet, got %d", len(manualRow.Components))
	}

	// Locked custom bet keeps ONLY Resolve Bet button (1) and locked title
	lockedEmbed := BuildCustomBetEmbed(autoBet, "Created by Alice", true, 0x3498db)
	if !strings.Contains(lockedEmbed.Title, "Betting Closed") {
		t.Errorf("expected locked title, got %q", lockedEmbed.Title)
	}
	lockedComps := GetCustomBetComponents(autoBet, true)
	lockedRow := lockedComps[0].(discordgo.ActionsRow)
	if len(lockedRow.Components) != 1 {
		t.Fatalf("expected only Resolve Bet button on locked custom bet, got %d", len(lockedRow.Components))
	}
}

func TestLockCustomBet_AtomicAndIdempotent(t *testing.T) {
	db, mock, cleanup := openBetTestMockDB(t)
	defer cleanup()

	bet := models.Bet{ID: 77, GuildID: "g1", Description: "Test", Active: true, Paid: false}
	mock.ExpectExec("UPDATE `bets` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))

	locked, err := LockCustomBet(nil, db, &bet, "Created by Tester")
	if err != nil || !locked || bet.Active {
		t.Fatalf("expected first LockCustomBet to succeed and flip Active=false, got locked=%v active=%v err=%v", locked, bet.Active, err)
	}

	// Second attempt matches 0 rows -> idempotent no-op
	mock.ExpectExec("UPDATE `bets` SET").
		WillReturnResult(sqlmock.NewResult(0, 0))
	locked2, err := LockCustomBet(nil, db, &bet, "Created by Tester")
	if err != nil || locked2 {
		t.Fatalf("expected second LockCustomBet to be idempotent no-op, got locked=%v err=%v", locked2, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestCustomBetEmbedAndComponents_MultiOption(t *testing.T) {
	multiBet := models.Bet{
		ID:          88,
		Description: "Who wins the Oscar for Best Picture?",
		Option1:     "Movie A",
		Option2:     "Movie B",
		Odds1:       280,
		Odds2:       280,
		Options: []models.BetOption{
			{OptionNumber: 1, Label: "Movie A", Odds: 280},
			{OptionNumber: 2, Label: "Movie B", Odds: 280},
			{OptionNumber: 3, Label: "Movie C", Odds: 300},
			{OptionNumber: 4, Label: "Movie D", Odds: 450},
		},
	}

	embed := BuildCustomBetEmbed(multiBet, "Created by Admin", false, 0)
	if len(embed.Fields) != 4 {
		t.Fatalf("expected 4 fields on 4-option embed, got %d", len(embed.Fields))
	}
	if !embed.Fields[0].Inline || !strings.Contains(embed.Fields[3].Value, "+450") {
		t.Fatalf("expected inline fields with formatted odds, got %+v", embed.Fields[3])
	}

	openComps := GetCustomBetComponents(multiBet, false)
	if len(openComps) != 2 {
		t.Fatalf("expected 2 ActionRows (SelectMenu + admin buttons), got %d", len(openComps))
	}
	row0 := openComps[0].(discordgo.ActionsRow)
	menu, ok := row0.Components[0].(discordgo.SelectMenu)
	if !ok || menu.CustomID != "bet_select_88" || len(menu.Options) != 4 {
		t.Fatalf("unexpected SelectMenu on multi-option bet: %+v", row0.Components)
	}
	row1 := openComps[1].(discordgo.ActionsRow)
	if len(row1.Components) != 2 {
		t.Fatalf("expected Lock + Resolve buttons in row 2, got %d", len(row1.Components))
	}

	lockedComps := GetCustomBetComponents(multiBet, true)
	if len(lockedComps) != 1 || len(lockedComps[0].(discordgo.ActionsRow).Components) != 1 {
		t.Fatalf("expected single Resolve Bet button when locked, got %+v", lockedComps)
	}
}
