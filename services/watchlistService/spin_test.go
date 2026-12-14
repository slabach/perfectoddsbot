package watchlistService

import (
	"perfectOddsBot/models"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestSelectUniformCandidate(t *testing.T) {
	if _, err := SelectUniformCandidate(nil); err == nil {
		t.Fatalf("expected error on empty candidate slice")
	}

	single := []models.WatchlistItem{{ID: 1, Title: "Dune"}}
	got, err := SelectUniformCandidate(single)
	if err != nil || got.ID != 1 {
		t.Fatalf("expected single candidate ID 1, got %+v err=%v", got, err)
	}

	candidates := []models.WatchlistItem{
		{ID: 1, Title: "Dune"},
		{ID: 2, Title: "Inception"},
		{ID: 3, Title: "Blade Runner 2049"},
		{ID: 4, Title: "Fight Club"},
	}

	seen := make(map[uint]int)
	for i := 0; i < 200; i++ {
		pick, err := SelectUniformCandidate(candidates)
		if err != nil {
			t.Fatalf("SelectUniformCandidate error: %v", err)
		}
		seen[pick.ID]++
	}
	for _, c := range candidates {
		if seen[c.ID] == 0 {
			t.Errorf("candidate %d (%s) was never selected across 200 fair draws", c.ID, c.Title)
		}
	}
}

func TestBuildSpinAnimationFrames(t *testing.T) {
	if frames := buildSpinAnimationFrames([]models.WatchlistItem{{ID: 1, Title: "Only One"}}, &models.WatchlistItem{ID: 1}); len(frames) != 0 {
		t.Errorf("expected 0 animation frames for 1 item, got %d", len(frames))
	}

	two := []models.WatchlistItem{
		{ID: 1, Title: "Dune", ReleaseYear: 2021},
		{ID: 2, Title: "Matrix", ReleaseYear: 1999},
	}
	frames := buildSpinAnimationFrames(two, &two[0])
	if len(frames) != 3 {
		t.Fatalf("expected 3 frames for 2 items, got %d", len(frames))
	}
	for i := 1; i < len(frames); i++ {
		if frames[i] == frames[i-1] {
			t.Errorf("adjacent frames should not repeat: %v", frames)
		}
	}
}

func TestBuildSpinWinnerEmbed(t *testing.T) {
	nextSpin := time.Date(2026, time.June, 1, 16, 0, 0, 0, time.UTC)
	list := &models.WatchlistList{
		Name:            "Movie Club",
		MaxItemsPerUser: 2,
		IsPersonal:      false,
		NextSpinAt:      &nextSpin,
	}
	winner := &models.WatchlistItem{
		ID:               42,
		Title:            "Pan's Labyrinth",
		ReleaseYear:      2006,
		MediaType:        models.MediaTypeMovie,
		RuntimeMinutes:   118,
		ExternalRating:   8.2,
		PosterURL:        "https://image.tmdb.org/t/p/w500/test.jpg",
		AddedByDiscordID: "12345",
		Overview:         "A dark fantasy set in post-Civil War Spain.",
	}

	embed := BuildSpinWinnerEmbed(list, winner, 6, []string{"Fight Club"}, true)
	if !strings.Contains(embed.Title, "Scheduled Spin Winner: Pan's Labyrinth (2006)") {
		t.Errorf("unexpected title: %q", embed.Title)
	}
	if embed.Image == nil || embed.Image.URL != winner.PosterURL {
		t.Errorf("expected poster image URL %q", winner.PosterURL)
	}

	joined := ""
	for _, f := range embed.Fields {
		joined += f.Name + ":" + f.Value + "\n"
	}
	for _, want := range []string{"1 in 6", "<@12345>", "+1 open slot freed up", "Fight Club", "<t:"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected winner embed fields to contain %q; got:\n%s", want, joined)
		}
	}
}

func TestApplySpinSelection_SQLMock(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("failed creating sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed opening gorm with sqlmock: %v", err)
	}

	now := time.Date(2026, time.May, 1, 16, 0, 0, 0, time.UTC)
	list := &models.WatchlistList{
		ID:               10,
		Name:             "Movie Club",
		ScheduleType:     models.ScheduleTypeMonthly,
		ScheduleDay:      1,
		ScheduleHour:     12,
		ScheduleTimezone: "America/New_York",
	}
	winner := &models.WatchlistItem{
		ID:     55,
		ListID: 10,
		Title:  "Dune",
		Status: models.WatchlistStatusUnwatched,
	}

	mock.ExpectBegin()
	// 0. Lock list row
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_lists`")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "spin_count", "is_personal"}).
			AddRow(10, 0, false))
	// 1. Find prior watching items on list 10
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_items`")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title", "status"}).
			AddRow(40, 10, "Old Pick", models.WatchlistStatusWatching))
	// 2. Graduate prior watching items to watched
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `watchlist_items` SET")).
		WillReturnResult(sqlmock.NewResult(0, 1))
	// 2b. Lock winner row
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `watchlist_items`")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "list_id", "title", "status"}).
			AddRow(55, 10, "Dune", models.WatchlistStatusUnwatched))
	// 3. Promote winner to watching
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `watchlist_items` SET")).
		WillReturnResult(sqlmock.NewResult(0, 1))
	// 4. Update list last_spun_at and next_spin_at
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `watchlist_lists` SET")).
		WillReturnResult(sqlmock.NewResult(0, 1))
	// 5. Consume unconsumed spin boosts on the list
	mock.ExpectExec(regexp.QuoteMeta("UPDATE `watchlist_spin_boosts` SET")).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	graduated, err := ApplySpinSelection(gormDB, list, winner, now)
	if err != nil {
		t.Fatalf("ApplySpinSelection error: %v", err)
	}
	if len(graduated) != 1 || graduated[0] != "Old Pick" {
		t.Errorf("expected graduated=[Old Pick], got %v", graduated)
	}
	if winner.Status != models.WatchlistStatusWatching || winner.SelectedAt == nil {
		t.Errorf("expected winner status=watching with SelectedAt set, got %+v", winner)
	}
	if list.NextSpinAt == nil || !list.NextSpinAt.After(now) {
		t.Errorf("expected list.NextSpinAt after %v, got %v", now, list.NextSpinAt)
	}
	if list.SpinCount != 1 {
		t.Errorf("expected list.SpinCount=1, got %d", list.SpinCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestFormatSpinThreadName(t *testing.T) {
	list := &models.WatchlistList{
		Name:               "Watchlist",
		ThreadNameTemplate: "DPF Movie Club #{num} -- {title}",
	}
	winner := &models.WatchlistItem{
		Title:       "Blade Runner 2049",
		ReleaseYear: 2017,
	}
	got := FormatSpinThreadName(list, winner, 2)
	want := "DPF Movie Club #2 -- Blade Runner 2049"
	if got != want {
		t.Errorf("FormatSpinThreadName = %q, want %q", got, want)
	}

	// Default template fallback & 100-char clamp
	longList := &models.WatchlistList{Name: "Movie Club"}
	longWinner := &models.WatchlistItem{Title: strings.Repeat("Very Long Title ", 10)}
	clamped := FormatSpinThreadName(longList, longWinner, 1)
	if len([]rune(clamped)) > 100 {
		t.Errorf("expected thread name <= 100 chars, got %d", len([]rune(clamped)))
	}
}
