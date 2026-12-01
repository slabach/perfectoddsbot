package watchlistService

import (
	"perfectOddsBot/models"
	"strings"
	"testing"
)

func TestSampleUniformWithoutReplacement(t *testing.T) {
	items := []models.WatchlistItem{
		{ID: 1, Title: "A"},
		{ID: 2, Title: "B"},
		{ID: 3, Title: "C"},
		{ID: 4, Title: "D"},
		{ID: 5, Title: "E"},
	}

	picked := SampleUniformWithoutReplacement(items, 3)
	if len(picked) != 3 {
		t.Fatalf("expected 3 items, got %d", len(picked))
	}
	seen := make(map[uint]bool)
	for _, it := range picked {
		if seen[it.ID] {
			t.Fatalf("duplicate item %d in sample", it.ID)
		}
		seen[it.ID] = true
	}

	// Asking for more than len(items) returns all items
	all := SampleUniformWithoutReplacement(items, 10)
	if len(all) != 5 {
		t.Fatalf("expected 5 items, got %d", len(all))
	}
}

func TestResolvePollWinner(t *testing.T) {
	id1, id2, id3 := uint(101), uint(102), uint(103)
	options := []models.WatchlistPollOption{
		{ID: 1, WatchlistItemID: &id1, Label: "Dune"},
		{ID: 2, WatchlistItemID: &id2, Label: "Inception"},
		{ID: 3, WatchlistItemID: &id3, Label: "Fight Club"},
	}

	// 0 votes
	noVotes := ResolvePollWinner(options, map[uint]int{})
	if noVotes.WinnerOption != nil || noVotes.TotalVotes != 0 {
		t.Fatalf("expected nil winner for 0 votes, got %+v", noVotes)
	}

	// Clear winner
	clear := ResolvePollWinner(options, map[uint]int{1: 2, 2: 5, 3: 1})
	if clear.WinnerOption == nil || clear.WinnerOption.ID != 2 || clear.WasTie || clear.WinnerVotes != 5 {
		t.Fatalf("expected clear winner ID 2 with 5 votes, got %+v", clear)
	}

	// Tie between Dune (1) and Fight Club (3) — Inception (2) must never win
	seen := map[uint]int{}
	for i := 0; i < 60; i++ {
		tied := ResolvePollWinner(options, map[uint]int{1: 4, 2: 1, 3: 4})
		if !tied.WasTie || tied.WinnerOption == nil {
			t.Fatalf("expected tie-breaker winner, got %+v", tied)
		}
		if tied.WinnerOption.ID == 2 {
			t.Fatalf("non-tied option won tie-breaker!")
		}
		if len(tied.TiedLabels) != 2 {
			t.Errorf("expected 2 tied labels, got %v", tied.TiedLabels)
		}
		seen[tied.WinnerOption.ID]++
	}
	if seen[1] == 0 || seen[3] == 0 {
		t.Errorf("expected both tied leaders to win across 60 tie-breakers, got %v", seen)
	}
}

func TestBuildPollEmbedAndComponents(t *testing.T) {
	id1, id2 := uint(10), uint(20)
	poll := &models.WatchlistPoll{
		ID:    7,
		Title: "Friday Night",
		Options: []models.WatchlistPollOption{
			{ID: 1, WatchlistItemID: &id1, Label: "Dune"},
			{ID: 2, WatchlistItemID: &id2, Label: "Matrix"},
		},
	}

	openRows := BuildPollComponents(poll, nil)
	if len(openRows) != 2 { // 1 option row + 1 close row
		t.Fatalf("expected 2 component rows for open 2-option poll, got %d", len(openRows))
	}

	poll.Closed = true
	res := &PollResolution{
		WinnerOption: &poll.Options[0],
		WinnerVotes:  3,
		WasTie:       true,
		TiedLabels:   []string{"Dune", "Matrix"},
		TotalVotes:   6,
	}
	embed := BuildPollEmbed(poll, "Movie Club", map[uint]int{1: 3, 2: 3}, 6, res)
	if !strings.Contains(embed.Title, "Closed Poll") {
		t.Errorf("expected Closed Poll title, got %q", embed.Title)
	}
	closedRows := BuildPollComponents(poll, res)
	if len(closedRows) != 1 {
		t.Fatalf("expected 1 action row on closed poll with winner, got %d", len(closedRows))
	}
}

func TestParseAndValidateScore(t *testing.T) {
	valid := map[string]float64{
		"1":    1.0,
		"7.5":  7.5,
		"8.46": 8.5,
		"10":   10.0,
		" 9.2": 9.2,
	}
	for in, want := range valid {
		got, err := ParseAndValidateScore(in)
		if err != nil {
			t.Errorf("ParseAndValidateScore(%q) unexpected error: %v", in, err)
		}
		if got != want {
			t.Errorf("ParseAndValidateScore(%q) = %.1f, want %.1f", in, got, want)
		}
	}

	invalid := []string{"", "0", "0.9", "10.1", "-5", "abc", "NaN", "Inf"}
	for _, in := range invalid {
		if _, err := ParseAndValidateScore(in); err == nil {
			t.Errorf("ParseAndValidateScore(%q) expected error, got nil", in)
		}
	}
}

func TestAggregateWatchlistStats(t *testing.T) {
	items := []models.WatchlistItem{
		{ID: 1, Title: "Dune", ReleaseYear: 2021, Status: models.WatchlistStatusWatched, AddedByDiscordID: "u1", AddedByUsername: "Byron"},
		{ID: 2, Title: "Sharknado", ReleaseYear: 2013, Status: models.WatchlistStatusWatched, AddedByDiscordID: "u2", AddedByUsername: "Frog"},
		{ID: 3, Title: "Matrix", ReleaseYear: 1999, Status: models.WatchlistStatusUnwatched, AddedByDiscordID: "u1", AddedByUsername: "Byron"},
	}
	ratings := []models.WatchlistRating{
		{WatchlistItemID: 1, UserDiscordID: "u1", Username: "Byron", Score: 9.0},
		{WatchlistItemID: 1, UserDiscordID: "u2", Username: "Frog", Score: 8.0},
		{WatchlistItemID: 2, UserDiscordID: "u1", Username: "Byron", Score: 4.0},
		{WatchlistItemID: 2, UserDiscordID: "u2", Username: "Frog", Score: 2.0},
		{WatchlistItemID: 2, UserDiscordID: "u3", Username: "Solo", Score: 1.0}, // only 1 rating, excluded from harshest since u1 & u2 have >=2
	}

	stats := AggregateWatchlistStats(items, ratings)
	if stats.TotalTitles != 3 || stats.WatchedTitles != 2 || stats.TotalRatings != 5 {
		t.Fatalf("unexpected counts: %+v", stats)
	}
	if len(stats.TopRatedTitles) != 2 || stats.TopRatedTitles[0].Title != "Dune" || stats.TopRatedTitles[0].AvgScore != 8.5 {
		t.Errorf("unexpected top rated titles: %+v", stats.TopRatedTitles)
	}
	if len(stats.BestCurators) != 2 || stats.BestCurators[0].Username != "Byron" || stats.BestCurators[0].AvgScore != 8.5 {
		t.Errorf("unexpected best curators: %+v", stats.BestCurators)
	}
	if len(stats.HarshestCritics) != 2 || stats.HarshestCritics[0].Username != "Frog" || stats.HarshestCritics[0].AvgScore != 5.0 {
		t.Errorf("expected Frog (avg 5.0, >=2 ratings) as harshest critic, got %+v", stats.HarshestCritics)
	}

	embed := BuildWatchlistStatsEmbed("Movie Club", stats)
	if !strings.Contains(embed.Title, "Movie Club") || len(embed.Fields) < 5 {
		t.Errorf("unexpected stats embed: title=%q fields=%d", embed.Title, len(embed.Fields))
	}
}
