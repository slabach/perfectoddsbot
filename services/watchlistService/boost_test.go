package watchlistService

import (
	"errors"
	"math"
	"perfectOddsBot/models"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openBoostMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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

func TestComputeListSpinOdds_WeightedAndCapped(t *testing.T) {
	db, mock, cleanup := openBoostMockDB(t)
	defer cleanup()

	list := &models.WatchlistList{
		ID:                 10,
		SpinRiggingEnabled: true,
		WeightPerTicket:    1.0,
		MaxWeightPerItem:   3.0,
		MaxBoostsPerUser:   3,
	}
	candidates := []models.WatchlistItem{
		{ID: 1, Title: "Dune"},
		{ID: 2, Title: "Arrival"},
		{ID: 3, Title: "Blade Runner"},
	}

	// Candidate 1 gets +3.0 boost -> capped to MaxWeightPerItem (3.0)
	// Candidate 2 gets +1.0 -> weight 2.0
	// Candidate 3 unboosted -> weight 1.0
	// Total weight = 6.0 -> odds 50.0%, 33.3%, 16.7%
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_spin_boosts`")).
		WithArgs(uint(10)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "item_id", "user_discord_id", "username", "weight_delta"}).
			AddRow(1, 10, 1, "u1", "Alex", 1.5).
			AddRow(2, 10, 1, "u2", "Sam", 1.5).
			AddRow(3, 10, 2, "u1", "Alex", 1.0))

	oddsMap, totalW, err := ComputeListSpinOdds(db, list, candidates, "u1")
	if err != nil {
		t.Fatalf("ComputeListSpinOdds: %v", err)
	}
	if math.Abs(totalW-6.0) > 0.01 {
		t.Errorf("totalWeight = %v, want 6.0", totalW)
	}
	if oddsMap[1].Weight != 3.0 || oddsMap[1].OddsPct != 50.0 || len(oddsMap[1].Boosters) != 2 || oddsMap[1].UserBoosts != 1 {
		t.Errorf("unexpected odds[1]: %+v", oddsMap[1])
	}
	if oddsMap[2].Weight != 2.0 || math.Abs(oddsMap[2].OddsPct-33.3) > 0.1 {
		t.Errorf("unexpected odds[2]: %+v", oddsMap[2])
	}
	if oddsMap[3].Weight != 1.0 || math.Abs(oddsMap[3].OddsPct-16.7) > 0.1 {
		t.Errorf("unexpected odds[3]: %+v", oddsMap[3])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("sqlmock: %v", err)
	}
}

func TestSelectWeightedCandidate_RespectsWeights(t *testing.T) {
	items := []models.WatchlistItem{
		{ID: 1, Title: "Heavy"},
		{ID: 2, Title: "Light"},
	}
	weights := map[uint]float64{1: 4.0, 2: 1.0}
	heavyWins := 0
	const trials = 500
	for i := 0; i < trials; i++ {
		pick, err := SelectWeightedCandidate(items, weights)
		if err != nil {
			t.Fatalf("SelectWeightedCandidate: %v", err)
		}
		if pick.ID == 1 {
			heavyWins++
		}
	}
	// Expected ~400/500 (80%); wide margin to be 100% deterministic against RNG flakiness
	if heavyWins < 300 || heavyWins > 475 {
		t.Errorf("expected heavyWins near 80%% of %d, got %d", trials, heavyWins)
	}
}

func TestApplyWheelBoostTicket_Guards(t *testing.T) {
	db, _, cleanup := openBoostMockDB(t)
	defer cleanup()

	guild := &models.Guild{GuildID: "g1"}
	personalList := &models.WatchlistList{ID: 1, IsPersonal: true}
	disabledList := &models.WatchlistList{ID: 2, SpinRiggingEnabled: false}
	enabledList := &models.WatchlistList{ID: 3, SpinRiggingEnabled: true}
	watchedItem := &models.WatchlistItem{ID: 9, ListID: 3, Status: models.WatchlistStatusWatched}

	if _, _, err := ApplyWheelBoostTicket(db, guild, personalList, watchedItem, "u1", "A"); !errors.Is(err, ErrBoostPersonalUnsupported) {
		t.Errorf("expected ErrBoostPersonalUnsupported, got %v", err)
	}
	if _, _, err := ApplyWheelBoostTicket(db, guild, disabledList, watchedItem, "u1", "A"); !errors.Is(err, ErrBoostDisabledOnList) {
		t.Errorf("expected ErrBoostDisabledOnList, got %v", err)
	}
	if _, _, err := ApplyWheelBoostTicket(db, guild, enabledList, watchedItem, "u1", "A"); !errors.Is(err, ErrBoostItemNotQueued) {
		t.Errorf("expected ErrBoostItemNotQueued, got %v", err)
	}
}
