package watchlistService

import (
	"perfectOddsBot/models"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Movie Club":        "movie-club",
		"  Sci-Fi & Noir! ": "sci-fi-noir",
		"2026_Top_Picks":    "2026-top-picks",
		"   ":               "watchlist",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTags(t *testing.T) {
	got := ParseTags("sci-fi, Classic, sci-fi,  , mindbender")
	if len(got) != 3 {
		t.Fatalf("expected 3 deduplicated tags, got %v", got)
	}
	if got[0] != "sci-fi" || got[1] != "Classic" || got[2] != "mindbender" {
		t.Errorf("unexpected tags: %v", got)
	}
}

func TestNormalizeMediaTypesInput(t *testing.T) {
	got, err := NormalizeMediaTypesInput("movies, tv")
	if err != nil || got != "movie,tv" {
		t.Fatalf("expected movie,tv; got %q err=%v", got, err)
	}
	got, err = NormalizeMediaTypesInput("movie")
	if err != nil || got != "movie" {
		t.Fatalf("expected movie; got %q err=%v", got, err)
	}
	if _, err := NormalizeMediaTypesInput("podcasts"); err == nil {
		t.Errorf("expected error for unsupported media type")
	}
}

func TestComputeNextSpinAt(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("failed loading America/New_York: %v", err)
	}

	// None schedule returns nil
	noneAt, err := ComputeNextSpinAt(models.ScheduleTypeNone, 1, 12, "America/New_York", time.Now())
	if err != nil || noneAt != nil {
		t.Fatalf("expected nil for none schedule, got %v err=%v", noneAt, err)
	}

	// Monthly: 1st of month at 12:00 when now is 1st at 10:00 -> same day 12:00
	nowBefore := time.Date(2026, time.May, 1, 10, 0, 0, 0, loc)
	next, err := ComputeNextSpinAt(models.ScheduleTypeMonthly, 1, 12, "America/New_York", nowBefore)
	if err != nil || next == nil {
		t.Fatalf("monthly before-hour error: %v", err)
	}
	if got := next.In(loc); got.Month() != time.May || got.Day() != 1 || got.Hour() != 12 {
		t.Errorf("expected May 1 12:00, got %v", got)
	}

	// Monthly: Dec 1 at 13:00 -> rolls to Jan 1 next year at 12:00
	nowAfterDec := time.Date(2026, time.December, 1, 13, 0, 0, 0, loc)
	nextDec, err := ComputeNextSpinAt(models.ScheduleTypeMonthly, 1, 12, "America/New_York", nowAfterDec)
	if err != nil || nextDec == nil {
		t.Fatalf("monthly Dec rollover error: %v", err)
	}
	if got := nextDec.In(loc); got.Year() != 2027 || got.Month() != time.January || got.Day() != 1 || got.Hour() != 12 {
		t.Errorf("expected Jan 1 2027 12:00, got %v", got)
	}

	// Weekly: Wednesday (3) -> target Friday (5) at 19:00
	wed := time.Date(2026, time.May, 6, 10, 0, 0, 0, loc) // May 6, 2026 is Wednesday
	nextFri, err := ComputeNextSpinAt(models.ScheduleTypeWeekly, 5, 19, "America/New_York", wed)
	if err != nil || nextFri == nil {
		t.Fatalf("weekly error: %v", err)
	}
	if got := nextFri.In(loc); got.Weekday() != time.Friday || got.Day() != 8 || got.Hour() != 19 {
		t.Errorf("expected Fri May 8 19:00, got %v", got)
	}

	// Invalid inputs
	if _, err := ComputeNextSpinAt(models.ScheduleTypeMonthly, 31, 12, "UTC", wed); err == nil {
		t.Errorf("expected error for monthly day 31")
	}
	if _, err := ComputeNextSpinAt(models.ScheduleTypeMonthly, 1, 12, "Mars/Olympus", wed); err == nil {
		t.Errorf("expected error for invalid timezone")
	}
}

func TestWatchlistModelHelpers(t *testing.T) {
	list := &models.WatchlistList{AllowedMediaTypes: "movie"}
	if !list.AllowsMediaType(models.MediaTypeMovie) {
		t.Errorf("expected movie to be allowed")
	}
	if list.AllowsMediaType(models.MediaTypeTV) {
		t.Errorf("expected tv to be disallowed")
	}

	item := &models.WatchlistItem{}
	_ = item.BeforeCreate(nil)
	if item.GenresJSON != "[]" || item.ProvidersJSON != "{}" || item.Status != models.WatchlistStatusUnwatched {
		t.Errorf("unexpected normalized defaults: genres=%q providers=%q status=%q", item.GenresJSON, item.ProvidersJSON, item.Status)
	}

	item.GenresJSON = `["Action","Sci-Fi"]`
	if len(item.GenresSlice()) != 2 {
		t.Errorf("expected 2 genres, got %v", item.GenresSlice())
	}
}

func TestBuildItemAddedEmbedFooter(t *testing.T) {
	list := &models.WatchlistList{
		Name:            "Movie Club",
		MaxItemsPerUser: 2,
		IsPersonal:      false,
	}
	item := &models.WatchlistItem{
		Title:           "Inception",
		ReleaseYear:     2010,
		MediaType:       models.MediaTypeMovie,
		RuntimeMinutes:  148,
		ExternalRating:  8.4,
		AddedByUsername: "Byron",
	}

	embed := BuildItemAddedEmbed(list, item, 2, 5)
	if !strings.Contains(embed.Title, "Inception (2010)") {
		t.Errorf("unexpected embed title: %q", embed.Title)
	}
	if !strings.Contains(embed.Footer.Text, "Slots used: 2/2") || !strings.Contains(embed.Footer.Text, "+5 pts") {
		t.Errorf("unexpected embed footer: %q", embed.Footer.Text)
	}
}

func TestBuildListViewComponentsUniqueCustomIDs(t *testing.T) {
	for _, tc := range []struct {
		page       int
		totalPages int
	}{
		{1, 1},
		{1, 3},
		{2, 3},
		{3, 3},
	} {
		rows := BuildListViewComponents(1, models.WatchlistStatusUnwatched, "all", "", tc.page, tc.totalPages)
		seen := make(map[string]bool)
		for _, rowComp := range rows {
			row, ok := rowComp.(discordgo.ActionsRow)
			if !ok {
				continue
			}
			for _, comp := range row.Components {
				var id string
				switch c := comp.(type) {
				case discordgo.Button:
					id = c.CustomID
				case discordgo.SelectMenu:
					id = c.CustomID
				}
				if id == "" {
					t.Fatalf("empty CustomID for page=%d/%d", tc.page, tc.totalPages)
				}
				if seen[id] {
					t.Errorf("duplicate CustomID %q for page=%d/%d", id, tc.page, tc.totalPages)
				}
				seen[id] = true
			}
		}
	}
}

func TestTruncateRuneSafeAndCustomIDBounds(t *testing.T) {
	emojiTitle := "🎬🍿 Amélie — 東京物語 — Café — Very Long International Title"
	out := truncate(emojiTitle, 15)
	if !utf8.ValidString(out) {
		t.Fatalf("truncate produced invalid UTF-8: %q", out)
	}
	if len([]rune(out)) != 15 {
		t.Errorf("expected 15 runes, got %d (%q)", len([]rune(out)), out)
	}

	longTag := strings.Repeat("a", 80)
	rows := BuildListViewComponents(12345, models.WatchlistStatusUnwatched, "movie", longTag, 1, 5)
	row := rows[0].(discordgo.ActionsRow)
	for _, c := range row.Components {
		btn := c.(discordgo.Button)
		if len(btn.CustomID) > 100 {
			t.Errorf("CustomID exceeded Discord's 100-char limit (%d): %q", len(btn.CustomID), btn.CustomID)
		}
	}
}
