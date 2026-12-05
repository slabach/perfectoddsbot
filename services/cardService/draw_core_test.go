package cardService

import (
	"errors"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
)

func TestComputeSpyKidsInfo(t *testing.T) {
	t.Run("Fresh guild counts from 0", func(t *testing.T) {
		info := ComputeSpyKidsInfo(&models.Guild{TotalCardDraws: 12})
		if info.EpicDrawsRemaining != 88 || info.EpicText != "88 cards" {
			t.Fatalf("unexpected epic info: %+v", info)
		}
		if info.MythicDrawsRemaining != 988 || info.MythicText != "988 cards" {
			t.Fatalf("unexpected mythic info: %+v", info)
		}
	})

	t.Run("Ready on next draw", func(t *testing.T) {
		info := ComputeSpyKidsInfo(&models.Guild{
			TotalCardDraws:   1100,
			LastEpicDrawAt:   1000,
			LastMythicDrawAt: 100,
		})
		if info.EpicDrawsRemaining != 0 || info.EpicText != "Next draw!" {
			t.Fatalf("expected epic Next draw!, got %+v", info)
		}
		if info.MythicDrawsRemaining != 0 || info.MythicText != "Next draw!" {
			t.Fatalf("expected mythic Next draw!, got %+v", info)
		}
	})
}

func TestGetDrawCostPreview(t *testing.T) {
	t.Run("Disabled guild returns CanDraw=false", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatalf("newMockDB: %v", err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u1", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(1, "u1", "g1", 500.0))
		mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnError(gorm.ErrRecordNotFound)
		mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		guild := &models.Guild{
			GuildID:                 "g1",
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
			CardDrawingEnabled:      false,
		}
		prev, err := GetDrawCostPreview(db, nil, guild, "u1")
		if err != nil {
			t.Fatalf("GetDrawCostPreview: %v", err)
		}
		if prev.CanDraw {
			t.Fatalf("expected CanDraw=false when disabled")
		}
		if prev.DisabledReason != ErrCardDrawingDisabled.Error() {
			t.Fatalf("unexpected disabled reason: %q", prev.DisabledReason)
		}
	})

	t.Run("Escalating 10x cycle cost plus Hooch +25% and insufficient points check", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatalf("newMockDB: %v", err)
		}
		defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

		cycleStart := time.Now().Add(-10 * time.Minute)
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u1", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "card_draw_count", "first_card_draw_cycle"}).
				AddRow(1, "u1", "g1", 100.0, 1, cycleStart))
		// Chariot
		mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnError(gorm.ErrRecordNotFound)
		// Modifier items
		mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		// Shopping Spree count
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		// Hooch curse count -> 1
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		// Concrete shoes count -> 0
		mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		guild := &models.Guild{
			GuildID:                 "g1",
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
			CardDrawingEnabled:      true,
		}
		prev, err := GetDrawCostPreview(db, nil, guild, "u1")
		if err != nil {
			t.Fatalf("GetDrawCostPreview: %v", err)
		}
		if prev.NextCost != 125.0 {
			t.Fatalf("expected NextCost=125 (10*10*1.25), got %v", prev.NextCost)
		}
		if !prev.HoochActive {
			t.Fatalf("expected HoochActive=true")
		}
		if prev.CanDraw {
			t.Fatalf("expected CanDraw=false when user has 100 pts and cost is 125")
		}
	})
}

func TestFinalizeCardEffectInTx_HeldCardWithOptionsDoesNotTriggerDrawPrompt(t *testing.T) {
	db, mock, err := newMockDB()
	if err != nil {
		t.Fatalf("newMockDB: %v", err)
	}
	defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

	// Backroom Wiretap is UserPlayable=true AND defines Options for play-time selection.
	var deck []models.Card
	cards.RegisterAllCards(&deck)
	var wiretap *models.Card
	for i := range deck {
		if deck[i].ID == cards.BackroomWiretapCardID {
			wiretap = &deck[i]
			break
		}
	}
	if wiretap == nil {
		t.Fatalf("BackroomWiretapCardID not found in deck")
	}

	user := models.User{ID: 7, DiscordID: "u7", GuildID: "g1", Points: 500}
	guild := models.Guild{ID: 1, GuildID: "g1", Pool: 100}

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_inventories`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT \\* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(7, "u7", "g1", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `guilds`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "pool"}).AddRow(1, "g1", 100.0))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `users`").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `guilds`").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	res, _, pendingKind, err := finalizeCardEffectInTx(nil, db, &user, &guild, wiretap, "u7", "g1")
	if err != nil {
		t.Fatalf("finalizeCardEffectInTx failed: %v", err)
	}
	if pendingKind != "" {
		t.Fatalf("expected BackroomWiretap (UserPlayable=true) to NOT trigger draw-time option selection, got pendingKind=%q", pendingKind)
	}
	if res == nil || res.Message == "" {
		t.Fatalf("expected held card result message")
	}
}

func TestListStoreCards_FiltersExpansionsAndAppliesHooch(t *testing.T) {
	db, mock, err := newMockDB()
	if err != nil {
		t.Fatalf("newMockDB: %v", err)
	}
	defer func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() }()

	mock.ExpectQuery("SELECT \\* FROM `users`").
		WithArgs("u1", "g1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(1, "u1", "g1", 250.0))
	// Concrete Shoes -> 0
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	// Hooch -> 1
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	// Store cards
	mock.ExpectQuery("SELECT \\* FROM `cards`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name", "description", "rarity", "rarity_id", "expansion", "store_cost", "active", "user_playable", "add_to_inventory"}).
			AddRow(25, "SHD", "Shield", "Blocks negative card", "Uncommon", 2, "", 50.0, true, false, true).
			AddRow(10101, "BKN", "Brass Knuckles", "Syndicate card", "Common", 1, cards.ExpansionSyndicate, 40.0, true, true, true))
	mock.ExpectQuery("SELECT \\* FROM `card_rarities`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "color", "icon"}).
			AddRow(1, "Common", "0x95A5A6", "🤍").
			AddRow(2, "Uncommon", "0x2ECC71", "💚"))

	guild := &models.Guild{
		GuildID:            "g1",
		SyndicateExpansion: false,
	}
	catalog, err := ListStoreCards(db, guild, "u1")
	if err != nil {
		t.Fatalf("ListStoreCards: %v", err)
	}
	if !catalog.HoochActive {
		t.Fatalf("expected HoochActive=true")
	}
	if len(catalog.Items) != 1 || catalog.Items[0].CardID != 25 {
		t.Fatalf("expected only Shield (Syndicate disabled), got %+v", catalog.Items)
	}
	if catalog.Items[0].EffectiveCost != cards.HoochCost(50.0) {
		t.Fatalf("expected Hooch-adjusted cost %v, got %v", cards.HoochCost(50.0), catalog.Items[0].EffectiveCost)
	}
	_ = errors.New("")
}
