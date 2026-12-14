package watchlistService

import (
	"perfectOddsBot/models"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openClubMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func TestFormatBatchThreadTitle_SingleAndMulti(t *testing.T) {
	show := &models.WatchlistItem{Title: "Severance"}
	single := []models.WatchlistMilestone{
		{Kind: models.MilestoneKindEpisode, SeasonNumber: 1, EpisodeNumber: 3, Title: "In Perpetuity"},
	}
	if got := formatBatchThreadTitle(show, single); got != "Severance S01E03 -- In Perpetuity" {
		t.Errorf("single thread title = %q", got)
	}

	multi := []models.WatchlistMilestone{
		{Kind: models.MilestoneKindEpisode, SeasonNumber: 1, EpisodeNumber: 1, Title: "Ep 1"},
		{Kind: models.MilestoneKindEpisode, SeasonNumber: 1, EpisodeNumber: 2, Title: "Ep 2"},
		{Kind: models.MilestoneKindEpisode, SeasonNumber: 1, EpisodeNumber: 3, Title: "Ep 3"},
	}
	if got := formatBatchThreadTitle(show, multi); got != "Severance S01E01-E03" {
		t.Errorf("multi thread title = %q", got)
	}

	book := &models.WatchlistItem{Title: "Dune"}
	bookDrop := []models.WatchlistMilestone{
		{Kind: models.MilestoneKindReadingCheckpoint, Title: "Week 1: p. 1–150"},
	}
	if got := formatBatchThreadTitle(book, bookDrop); got != "Dune -- Week 1: p. 1–150" {
		t.Errorf("book thread title = %q", got)
	}
}

func TestNormalizeReadingProgress(t *testing.T) {
	u, page, ch, pct := NormalizeReadingProgress("page", 150, 0, 0, 300, 0)
	if u != "page" || page != 150 || pct != 50.0 {
		t.Errorf("unexpected page normalize: %s p=%d ch=%d pct=%v", u, page, ch, pct)
	}

	u2, page2, _, pct2 := NormalizeReadingProgress("percent", 0, 0, 75, 400, 0)
	if u2 != "percent" || page2 != 300 || pct2 != 75.0 {
		t.Errorf("unexpected pct normalize: %s p=%d pct=%v", u2, page2, pct2)
	}
}

func TestAutoSplitBookCheckpoints_SQLMock(t *testing.T) {
	db, mock, cleanup := openClubMockDB(t)
	defer cleanup()

	book := &models.WatchlistItem{
		ID:           7,
		GuildID:      "g1",
		MediaType:    models.MediaTypeBook,
		Title:        "The Hobbit",
		MetadataJSON: `{"pageCount": 300}`,
	}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_items`")).
		WithArgs(uint(7), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "media_type", "title"}).AddRow(7, "g1", models.MediaTypeBook, "The Hobbit"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_milestones`")).
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "sort_order"}))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `watchlist_milestones` SET `deleted_at`=")).
		WillReturnResult(sqlmock.NewResult(0, 0))
	for i := 0; i < 3; i++ {
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO `watchlist_milestones`")).
			WillReturnResult(sqlmock.NewResult(int64(i+1), 1))
	}
	mock.ExpectCommit()

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_milestones`")).
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "page_start", "page_end"}).
			AddRow(1, "Week 1: p. 1–100", 1, 100).
			AddRow(2, "Week 2: p. 101–200", 101, 200).
			AddRow(3, "Week 3: p. 201–300", 201, 300))

	rows, err := AutoSplitBookCheckpoints(db, book, 3, "page", 0, nil)
	if err != nil {
		t.Fatalf("AutoSplitBookCheckpoints: %v", err)
	}
	if len(rows) != 3 || rows[0].PageStart != 1 || rows[2].PageEnd != 300 {
		t.Errorf("unexpected split rows: %+v", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("sqlmock: %v", err)
	}
}
