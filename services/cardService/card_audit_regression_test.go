package cardService

import (
	"errors"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
)

func TestAllRegisteredCardsMetadataAndHandlers(t *testing.T) {
	var deck []models.Card
	cards.RegisterAllCards(&deck)
	if len(deck) < 60 {
		t.Fatalf("expected full registered deck (>=60 cards), got %d", len(deck))
	}

	validRarities := map[string]bool{
		"Common": true, "Uncommon": true, "Rare": true, "Epic": true, "Mythic": true,
	}
	seenIDs := make(map[uint]string, len(deck))

	for _, c := range deck {
		if c.ID == 0 {
			t.Errorf("card %q has ID=0", c.Name)
		}
		if prev, dup := seenIDs[c.ID]; dup {
			t.Errorf("duplicate card ID %d: %q and %q", c.ID, prev, c.Name)
		}
		seenIDs[c.ID] = c.Name

		if strings.TrimSpace(c.Code) == "" {
			t.Errorf("card %d (%q) has empty Code", c.ID, c.Name)
		}
		if strings.TrimSpace(c.Name) == "" {
			t.Errorf("card %d has empty Name", c.ID)
		}
		if c.Rarity != "" && !validRarities[c.Rarity] {
			t.Errorf("card %d (%q) has invalid Rarity %q", c.ID, c.Name, c.Rarity)
		}
		if c.Handler == nil {
			t.Errorf("card %d (%q) has nil Handler", c.ID, c.Name)
		}
	}
}

func TestUnoReverseTwoOptionCheck(t *testing.T) {
	t.Run("Legacy 2-option bet (0 option rows) returns true", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bet_options` WHERE").
			WithArgs(uint(10)).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		isTwo, err := IsTwoOptionBet(db, 10)
		if err != nil || !isTwo {
			t.Fatalf("IsTwoOptionBet = (%v, %v), want (true, nil)", isTwo, err)
		}
	})

	t.Run("Modern 2-option bet returns true", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bet_options` WHERE").
			WithArgs(uint(11)).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))

		isTwo, err := IsTwoOptionBet(db, 11)
		if err != nil || !isTwo {
			t.Fatalf("IsTwoOptionBet = (%v, %v), want (true, nil)", isTwo, err)
		}
	})

	t.Run("3+ option / Bracket Futures bet returns false", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `bet_options` WHERE").
			WithArgs(uint(12)).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(8))

		isTwo, err := IsTwoOptionBet(db, 12)
		if err != nil || isTwo {
			t.Fatalf("IsTwoOptionBet = (%v, %v), want (false, nil)", isTwo, err)
		}
	})
}

func TestEmotionalHedgeGuards(t *testing.T) {
	db, mock, err := newMockDB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

	// Option >= 3 must exit immediately before querying inventory or consuming.
	consumed := false
	consumer := func(db *gorm.DB, user models.User, cardID uint) error {
		consumed = true
		return nil
	}
	bet := models.Bet{GuildID: "g1", Option1: "Team A", Option2: "Team B"}
	refund, applied, err := ApplyEmotionalHedgeIfApplicable(db, consumer, models.User{ID: 1, GuildID: "g1"}, bet, 3, 100, -5)
	if err != nil || applied || refund != 0 || consumed {
		t.Fatalf("expected (0, false, nil, unconsumed) for multi-option pick, got (%v, %v, %v, %v)", refund, applied, err, consumed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected DB query for multi-option Emotional Hedge: %v", err)
	}
}

func TestConcreteShoesBlocksCardMarketplacePurchase(t *testing.T) {
	t.Run("BuyMarketListing fails with ErrConcreteShoesBlocked", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		guild := &models.Guild{GuildID: "g1", StartingPoints: 1000}
		future := time.Now().UTC().Add(24 * time.Hour)

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `card_market_listings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "seller_user_id", "seller_discord_id", "card_id", "price", "status", "expires_at",
			}).AddRow(5, "g1", 1, "seller-1", cards.ShieldCardID, 100.0, models.CardMarketStatusActive, future))

		mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
				AddRow(2, "buyer-1", "g1", 500.0))

		// ConcreteShoesActive check returns 1 active curse row.
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectRollback()

		_, _, buyErr := BuyMarketListing(db, guild, "buyer-1", "Buyer", 5)
		if !errors.Is(buyErr, ErrConcreteShoesBlocked) {
			t.Fatalf("expected ErrConcreteShoesBlocked, got %v", buyErr)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("CancelMarketListing succeeds without checking Concrete Shoes", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		guild := &models.Guild{GuildID: "g1"}
		future := time.Now().UTC().Add(24 * time.Hour)

		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `card_market_listings` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "seller_user_id", "seller_discord_id", "card_id", "card_code", "status", "expires_at",
			}).AddRow(5, "g1", 1, "seller-1", cards.ShieldCardID, "SHD", models.CardMarketStatusActive, future))
		mock.ExpectExec("INSERT INTO `user_inventories`").
			WillReturnResult(sqlmock.NewResult(9, 1))
		mock.ExpectExec("UPDATE `card_market_listings` SET").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		if err := CancelMarketListing(db, guild, "seller-1", false, 5); err != nil {
			t.Fatalf("CancelMarketListing failed: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestClearActiveCardEffectsOnSeasonReset(t *testing.T) {
	db, mock, err := newMockDB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

	// 1. Soft-delete timed rows (expires_at IS NOT NULL)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND expires_at IS NOT NULL AND deleted_at IS NULL\\)").
		WithArgs(sqlmock.AnyArg(), "g1").
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	// 2. Soft-delete non-held draw/active debuff & effect cards (Loan Shark, Leech, Vampire, etc.)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND card_id IN").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// 3. Soft-delete active/targeted Syndicate curses ONLY (target_user_id IS NOT NULL OR expires_at IS NOT NULL), preserving unplayed held cards
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_inventories` SET `deleted_at`=\\? WHERE \\(guild_id = \\? AND card_id IN .*target_user_id IS NOT NULL OR expires_at IS NOT NULL").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// 4. Clear user bet/duel lockouts
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `users` SET `bet_lockout_until`=\\?,`updated_at`=\\? WHERE \\(guild_id = \\? AND bet_lockout_until IS NOT NULL\\)").
		WithArgs(nil, sqlmock.AnyArg(), "g1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	// 5. Clear server-wide active card timers (Emperor, Bagman, PoolDrain) without zeroing Pool or canceling marketplace listings
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `guilds` SET .*`bagman_active_until`=\\?,`bagman_holder_discord_id`=\\?,`emperor_active_until`=\\?,`emperor_holder_discord_id`=\\?,`pool_drain_until`=\\?,`updated_at`=\\? WHERE guild_id = \\?").
		WithArgs(nil, nil, nil, nil, nil, sqlmock.AnyArg(), "g1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := ClearActiveCardEffectsOnSeasonReset(db, "g1"); err != nil {
		t.Fatalf("ClearActiveCardEffectsOnSeasonReset failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
