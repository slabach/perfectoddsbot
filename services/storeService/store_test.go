package storeService

import (
	"errors"
	"perfectOddsBot/models"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openStoreMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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

func TestShouldShowUtility_SmartModuleFiltering(t *testing.T) {
	allOff := &models.Guild{
		CardDrawingEnabled: false,
		WatchlistExpansion: false,
		CustomBetsMode:     models.CustomBetsModeEveryone,
	}
	if ShouldShowUtility(allOff, models.UtilityDrawCooldownReset) {
		t.Error("draw_cooldown_reset should hide when CardDrawingEnabled=false")
	}
	if ShouldShowUtility(allOff, models.UtilityExtraNominationSlot) {
		t.Error("extra_nomination_slot should hide when WatchlistExpansion=false")
	}
	if ShouldShowUtility(allOff, models.UtilityCustomBetPass) {
		t.Error("custom_bet_pass should hide when CustomBetsMode=everyone")
	}
	if !ShouldShowUtility(allOff, models.UtilityStreakFreeze) || !ShouldShowUtility(allOff, models.UtilityDoubleTimeBoost) {
		t.Error("streak_freeze and double_time_boost should remain visible")
	}
	if ShouldShowUtility(allOff, models.UtilityWheelBoostTicket) {
		t.Error("wheel_boost_ticket should hide when WatchlistExpansion=false")
	}

	wlOn := &models.Guild{WatchlistExpansion: true}
	if visible, reason := UtilityVisibility(wlOn, models.UtilityWheelBoostTicket, UtilityModuleContext{}); visible || reason == "" {
		t.Errorf("wheel_boost_ticket should hide with reason when no list enables Wheel Boosts, got (%v, %q)", visible, reason)
	}
	if visible, reason := UtilityVisibility(wlOn, models.UtilityExtraNominationSlot, UtilityModuleContext{}); visible || reason == "" {
		t.Errorf("extra_nomination_slot should hide with reason when no list sets MaxItemsPerUser, got (%v, %q)", visible, reason)
	}
	if !ShouldShowUtilityWithContext(wlOn, models.UtilityWheelBoostTicket, UtilityModuleContext{HasRiggedWatchlistList: true}) {
		t.Error("wheel_boost_ticket should show when WatchlistExpansion=true and a list enables Wheel Boosts")
	}
	if !ShouldShowUtilityWithContext(wlOn, models.UtilityExtraNominationSlot, UtilityModuleContext{HasCappedWatchlistList: true}) {
		t.Error("extra_nomination_slot should show when WatchlistExpansion=true and a list caps items per user")
	}

	spec, ok := FindUtilitySpec(models.UtilityCustomBetPass)
	if !ok {
		t.Fatal("expected UtilityCustomBetPass in default specs")
	}
	if spec.DefaultEnabled {
		t.Error("custom_bet_pass should default to disabled so admins opt in")
	}
}

func TestCreateStoreItem_FreeLimitsAndProRoleGate(t *testing.T) {
	db, mock, cleanup := openStoreMockDB(t)
	defer cleanup()

	freeGuild := &models.Guild{GuildID: "g1", PremiumEnabled: false}

	// Creating discord_role on Free guild must return ErrRoleRewardRequiresPro
	_, err := CreateStoreItem(nil, db, freeGuild, UpsertCustomItemParams{
		GuildID:  "g1",
		ItemType: models.StoreItemTypeDiscordRole,
		Name:     "VIP Role",
		Price:    500,
		RoleID:   "role-1",
	})
	if !errors.Is(err, ErrRoleRewardRequiresPro) {
		t.Fatalf("expected ErrRoleRewardRequiresPro, got %v", err)
	}

	// Creating a 4th custom_voucher on Free guild must return ErrVoucherLimitReached
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `guild_store_items`").
		WithArgs("g1", models.StoreItemTypeCustomVoucher).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	_, err = CreateStoreItem(nil, db, freeGuild, UpsertCustomItemParams{
		GuildID:  "g1",
		ItemType: models.StoreItemTypeCustomVoucher,
		Name:     "4th Voucher",
		Price:    100,
	})
	if !errors.Is(err, ErrVoucherLimitReached) {
		t.Fatalf("expected ErrVoucherLimitReached, got %v", err)
	}
}

func TestBuyStoreItem_DoubleTimeBoostBurnsByDefault(t *testing.T) {
	db, mock, cleanup := openStoreMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)
	guild := &models.Guild{GuildID: "g1", StartingPoints: 1000, CardDrawingEnabled: true}

	mock.ExpectBegin()
	// Utility row exists
	mock.ExpectQuery("SELECT \\* FROM `guild_store_items` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "item_type", "ref_key", "name", "price", "enabled", "send_points_to_pool",
		}).AddRow(5, "g1", models.StoreItemTypeUtility, models.UtilityDoubleTimeBoost, "Double-Time Boost (24h)", 200.0, true, false))

	// User lookup + row lock
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(10, "u1", "g1", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE .* FOR UPDATE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(10, "u1", "g1", 500.0))

	// User update (points deducted, double_points_until set) — NO guild pool update expected!
	mock.ExpectExec("UPDATE `users` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO `store_purchases`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	// LogActivity
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	res, err := BuyStoreItem(nil, db, guild, "u1", "Alice", 0, models.UtilityDoubleTimeBoost)
	if err != nil {
		t.Fatalf("BuyStoreItem failed: %v", err)
	}
	if res.NewBalance != 300.0 {
		t.Errorf("NewBalance = %.1f, want 300.0", res.NewBalance)
	}
	if res.Purchase.Status != models.StorePurchaseAutoFulfilled {
		t.Errorf("Status = %q, want auto_fulfilled", res.Purchase.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestRefundPurchase_AtomicClaimAndCreditsUser(t *testing.T) {
	db, mock, cleanup := openStoreMockDB(t)
	defer cleanup()

	mock.MatchExpectationsInOrder(false)
	guild := &models.Guild{GuildID: "g1"}

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `store_purchases` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT \\* FROM `store_purchases` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "user_id", "discord_id", "username", "store_item_id", "item_name_snapshot", "price_paid", "status", "send_points_to_pool",
		}).AddRow(12, "g1", 10, "u1", "Alice", 0, "Game Night Pick", 250.0, models.StorePurchaseRefunded, false))
	mock.ExpectExec("UPDATE `users` SET `points`=points \\+ \\?").
		WithArgs(250.0, sqlmock.AnyArg(), uint(10)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	p, err := RefundPurchase(nil, db, guild, 12, "admin1", "Mod")
	if err != nil {
		t.Fatalf("RefundPurchase failed: %v", err)
	}
	if p.Status != models.StorePurchaseRefunded {
		t.Errorf("Status = %q, want refunded", p.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
