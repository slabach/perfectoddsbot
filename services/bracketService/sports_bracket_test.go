package bracketService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestNextPowerOfTwoAndRounds64(t *testing.T) {
	if s := NextPowerOfTwo(33); s != 64 {
		t.Fatalf("NextPowerOfTwo(33) = %d, want 64", s)
	}
	if s := NextPowerOfTwo(64); s != 64 {
		t.Fatalf("NextPowerOfTwo(64) = %d, want 64", s)
	}
	if r := TotalRoundsForSize(64); r != 6 {
		t.Fatalf("TotalRoundsForSize(64) = %d, want 6", r)
	}
	if lbl := models.RoundLabel(1, 6); lbl != "Round of 64" {
		t.Fatalf("RoundLabel(1, 6) = %q, want %q", lbl, "Round of 64")
	}
}

func TestMarchMadnessStructureAndFirstFourResolution(t *testing.T) {
	spec, ok := FindSportsBracketSpec("cbb")
	if !ok {
		t.Fatal("missing cbb sports bracket spec")
	}

	regions := []string{"East", "West", "South", "Midwest"}
	entrants := make([]models.SportsTemplateEntrant, 0, 64)
	slot := 1
	for _, reg := range regions {
		for s := 1; s <= 16; s++ {
			e := models.SportsTemplateEntrant{
				SlotSeed:       slot,
				DisplaySeed:    s,
				Region:         reg,
				Name:           fmt.Sprintf("%s Seed %d", reg, s),
				ExternalTeamID: fmt.Sprintf("cbb-%s-%d", strings.ToLower(reg), s),
			}
			if reg == "East" && s == 16 {
				e.Name = "American / Mount St. Mary's"
				e.PlayInTeamIDs = []string{"ff-american", "ff-msm"}
			}
			entrants = append(entrants, e)
			slot++
		}
	}

	matches := buildTemplateMatchesFromEntrants(spec, entrants)
	if len(matches) != 63 {
		t.Fatalf("got %d March Madness matches, want 63", len(matches))
	}
	r1Count := 0
	for _, m := range matches {
		if m.Round == 1 {
			r1Count++
			if m.Region == "" {
				t.Fatalf("expected Round 1 match %d to have a region", m.MatchNumber)
			}
		}
	}
	if r1Count != 32 {
		t.Fatalf("got %d Round 1 matches, want 32", r1Count)
	}

	// Simulate First Four completion where Mount St. Mary's wins.
	var ev espnPostseasonEvent
	ev.ID = "ev-ff-1"
	ev.Date = time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	ev.Competitions = make([]struct {
		ID           string `json:"id"`
		Date         string `json:"date"`
		TournamentID int    `json:"tournamentId,omitempty"`
		Notes        []struct {
			Type     string `json:"type"`
			Headline string `json:"headline"`
		} `json:"notes"`
		Status struct {
			Type struct {
				State     string `json:"state"`
				Completed bool   `json:"completed"`
			} `json:"type"`
		} `json:"status"`
		Series *struct {
			Type        string `json:"type"`
			Title       string `json:"title"`
			Summary     string `json:"summary"`
			TotalCompet int    `json:"totalCompetitions"`
			Competitors []struct {
				ID   string `json:"id"`
				Wins int    `json:"wins"`
				Ties int    `json:"ties"`
			} `json:"competitors"`
		} `json:"series,omitempty"`
		Competitors []struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		} `json:"competitors"`
	}, 1)
	ev.Competitions[0].Notes = []struct {
		Type     string `json:"type"`
		Headline string `json:"headline"`
	}{{Type: "event", Headline: "First Four - East Region"}}
	ev.Competitions[0].Status.Type.Completed = true
	ev.Competitions[0].Competitors = append(ev.Competitions[0].Competitors,
		struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		}{
			ID:     "ff-msm",
			Winner: true,
			Team: struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			}{
				ID:               "ff-msm",
				ShortDisplayName: "Mount St. Mary's",
				Abbreviation:     "MSM",
				Logo:             "https://example.com/msm.png",
			},
		},
		struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		}{
			ID:     "ff-american",
			Winner: false,
			Team: struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			}{
				ID:               "ff-american",
				ShortDisplayName: "American",
				Abbreviation:     "AMER",
			},
		},
	)

	var locksAt *time.Time
	updates := applyESPNEventsToTemplate(spec, &entrants, &matches, []espnPostseasonEvent{ev}, &locksAt)
	if updates == 0 {
		t.Fatal("expected First Four resolution update")
	}
	if entrants[15].Name != "Mount St. Mary's" || entrants[15].ExternalTeamID != "ff-msm" || entrants[15].SlotSeed != 16 {
		t.Fatalf("unexpected resolved entrant #16: %+v", entrants[15])
	}
}

func TestNBAAndMLBSeriesSync(t *testing.T) {
	nbaSpec, _ := FindSportsBracketSpec("nba")
	nbaEntrants := make([]models.SportsTemplateEntrant, 0, 16)
	for i := 1; i <= 16; i++ {
		reg := "East"
		ds := i
		if i > 8 {
			reg = "West"
			ds = i - 8
		}
		nbaEntrants = append(nbaEntrants, models.SportsTemplateEntrant{
			SlotSeed:       i,
			DisplaySeed:    ds,
			Region:         reg,
			Name:           fmt.Sprintf("%s #%d", reg, ds),
			ExternalTeamID: fmt.Sprintf("nba-%d", i),
		})
	}
	nbaMatches := buildTemplateMatchesFromEntrants(nbaSpec, nbaEntrants)
	if nbaMatches[0].SeriesBestOf != 7 {
		t.Fatalf("NBA BestOf = %d, want 7", nbaMatches[0].SeriesBestOf)
	}

	// Build an ESPN series event for slot 1 vs slot 8 at 3-2 (open), then 4-2 (completed).
	makeSeriesEvent := func(w1, w2 int) espnPostseasonEvent {
		var ev espnPostseasonEvent
		ev.ID = "nba-g6"
		ev.Date = time.Now().UTC().Format(time.RFC3339)
		ev.Competitions = make([]struct {
			ID           string `json:"id"`
			Date         string `json:"date"`
			TournamentID int    `json:"tournamentId,omitempty"`
			Notes        []struct {
				Type     string `json:"type"`
				Headline string `json:"headline"`
			} `json:"notes"`
			Status struct {
				Type struct {
					State     string `json:"state"`
					Completed bool   `json:"completed"`
				} `json:"type"`
			} `json:"status"`
			Series *struct {
				Type        string `json:"type"`
				Title       string `json:"title"`
				Summary     string `json:"summary"`
				TotalCompet int    `json:"totalCompetitions"`
				Competitors []struct {
					ID   string `json:"id"`
					Wins int    `json:"wins"`
					Ties int    `json:"ties"`
				} `json:"competitors"`
			} `json:"series,omitempty"`
			Competitors []struct {
				ID          string `json:"id"`
				Order       int    `json:"order"`
				HomeAway    string `json:"homeAway"`
				Winner      bool   `json:"winner"`
				Score       string `json:"score"`
				CuratedRank struct {
					Current int `json:"current"`
				} `json:"curatedRank"`
				Team struct {
					ID               string `json:"id"`
					DisplayName      string `json:"displayName"`
					ShortDisplayName string `json:"shortDisplayName"`
					Abbreviation     string `json:"abbreviation"`
					Logo             string `json:"logo"`
				} `json:"team"`
			} `json:"competitors"`
		}, 1)
		ev.Competitions[0].Series = &struct {
			Type        string `json:"type"`
			Title       string `json:"title"`
			Summary     string `json:"summary"`
			TotalCompet int    `json:"totalCompetitions"`
			Competitors []struct {
				ID   string `json:"id"`
				Wins int    `json:"wins"`
				Ties int    `json:"ties"`
			} `json:"competitors"`
		}{
			Competitors: []struct {
				ID   string `json:"id"`
				Wins int    `json:"wins"`
				Ties int    `json:"ties"`
			}{
				{ID: "nba-1", Wins: w1},
				{ID: "nba-8", Wins: w2},
			},
		}
		ev.Competitions[0].Competitors = make([]struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		}, 2)
		ev.Competitions[0].Competitors[0].Team.ID = "nba-1"
		ev.Competitions[0].Competitors[1].Team.ID = "nba-8"
		return ev
	}

	var locksAt *time.Time
	applyESPNEventsToTemplate(nbaSpec, &nbaEntrants, &nbaMatches, []espnPostseasonEvent{makeSeriesEvent(3, 2)}, &locksAt)
	if nbaMatches[0].WinnerSlot != nil || nbaMatches[0].SeriesWins1 != 3 || nbaMatches[0].SeriesWins2 != 2 {
		t.Fatalf("at 3-2 series should remain open: %+v", nbaMatches[0])
	}

	applyESPNEventsToTemplate(nbaSpec, &nbaEntrants, &nbaMatches, []espnPostseasonEvent{makeSeriesEvent(4, 2)}, &locksAt)
	if nbaMatches[0].WinnerSlot == nil || *nbaMatches[0].WinnerSlot != 1 || nbaMatches[0].Status != models.BracketMatchStatusCompleted {
		t.Fatalf("at 4-2 slot 1 should clinch series: %+v", nbaMatches[0])
	}

	// Verify MLB round-specific BestOf (Wild Card Bo3, LDS Bo5, LCS/WS Bo7) + 4 top-2 byes.
	mlbSpec, _ := FindSportsBracketSpec("mlb")
	mlbEntrants := make([]models.SportsTemplateEntrant, 0, 12)
	for i := 1; i <= 6; i++ {
		mlbEntrants = append(mlbEntrants, models.SportsTemplateEntrant{SlotSeed: i, DisplaySeed: i, Region: "AL", Name: fmt.Sprintf("AL%d", i)})
		mlbEntrants = append(mlbEntrants, models.SportsTemplateEntrant{SlotSeed: 8 + i, DisplaySeed: i, Region: "NL", Name: fmt.Sprintf("NL%d", i)})
	}
	mlbMatches := buildTemplateMatchesFromEntrants(mlbSpec, mlbEntrants)
	byeCount := 0
	for _, m := range mlbMatches {
		if m.Round == 1 && m.Status == models.BracketMatchStatusBye {
			byeCount++
		}
		if m.Round == 1 && m.SeriesBestOf != 3 {
			t.Fatalf("MLB Round 1 BestOf = %d, want 3", m.SeriesBestOf)
		}
		if m.Round == 2 && m.SeriesBestOf != 5 {
			t.Fatalf("MLB Round 2 BestOf = %d, want 5", m.SeriesBestOf)
		}
		if m.Round >= 3 && m.SeriesBestOf != 7 {
			t.Fatalf("MLB Round %d BestOf = %d, want 7", m.Round, m.SeriesBestOf)
		}
	}
	if byeCount != 4 {
		t.Fatalf("MLB Wild Card byes = %d, want 4", byeCount)
	}
}

func TestNFLDivisionalReseedAndScoring(t *testing.T) {
	nflSpec, _ := FindSportsBracketSpec("nfl")
	nflEntrants := make([]models.SportsTemplateEntrant, 0, 14)
	for i := 1; i <= 7; i++ {
		nflEntrants = append(nflEntrants, models.SportsTemplateEntrant{SlotSeed: i, DisplaySeed: i, Region: "AFC", Name: fmt.Sprintf("AFC#%d", i)})
		nflEntrants = append(nflEntrants, models.SportsTemplateEntrant{SlotSeed: 8 + i, DisplaySeed: i, Region: "NFC", Name: fmt.Sprintf("NFC#%d", i)})
	}
	nflMatches := buildTemplateMatchesFromEntrants(nflSpec, nflEntrants)
	idxMap := make(map[string]int, len(nflMatches))
	for i, m := range nflMatches {
		idxMap[models.MatchKey(m.Round, m.MatchNumber)] = i
	}

	// Simulate AFC Wild Card upsets:
	// M1: #1 bye -> Winner = 1
	// M2: #4 vs #5 -> Winner = 5
	// M3: #2 vs #7 -> Upset Winner = 7
	// M4: #3 vs #6 -> Winner = 3
	advanceTemplateMatch(&nflEntrants, &nflMatches, idxMap, &nflMatches[idxMap["R1M2"]], 5, true)
	advanceTemplateMatch(&nflEntrants, &nflMatches, idxMap, &nflMatches[idxMap["R1M3"]], 7, true)
	advanceTemplateMatch(&nflEntrants, &nflMatches, idxMap, &nflMatches[idxMap["R1M4"]], 3, true)
	applyTemplateNFLDivisionalReseed(nflEntrants, nflMatches)

	r2m1 := nflMatches[idxMap["R2M1"]]
	r2m2 := nflMatches[idxMap["R2M2"]]
	if r2m1.Entrant1Slot == nil || r2m1.Entrant2Slot == nil || *r2m1.Entrant1Slot != 1 || *r2m1.Entrant2Slot != 7 {
		t.Fatalf("expected Divisional M1 = #1 vs lowest seed #7, got %v vs %v", r2m1.Entrant1Slot, r2m1.Entrant2Slot)
	}
	if r2m2.Entrant1Slot == nil || r2m2.Entrant2Slot == nil || *r2m2.Entrant1Slot != 3 || *r2m2.Entrant2Slot != 5 {
		t.Fatalf("expected Divisional M2 = #3 vs #5, got %v vs %v", r2m2.Entrant1Slot, r2m2.Entrant2Slot)
	}

	// Also verify ScoreChallengePicksForBracket scores round-advancing winners cleanly for re-seeded brackets.
	gmEntrants := make([]models.BracketEntrant, 0, len(nflEntrants))
	for _, te := range nflEntrants {
		gmEntrants = append(gmEntrants, models.BracketEntrant{
			Model:          gorm.Model{ID: uint(te.SlotSeed)},
			Seed:           te.SlotSeed,
			ConferenceSeed: te.DisplaySeed,
			Name:           te.Name,
		})
	}
	win1, win7, win3 := uint(1), uint(7), uint(3)
	gmMatches := []models.BracketMatch{
		{Round: 1, MatchNumber: 1, Status: models.BracketMatchStatusBye, WinnerID: &win1},
		{Round: 1, MatchNumber: 3, Status: models.BracketMatchStatusCompleted, WinnerID: &win7},
		{Round: 1, MatchNumber: 4, Status: models.BracketMatchStatusCompleted, WinnerID: &win3},
		{Round: 2, MatchNumber: 1, Status: models.BracketMatchStatusCompleted, WinnerID: &win1},
		{Round: 2, MatchNumber: 2, Status: models.BracketMatchStatusOpen},
	}
	picks := map[string]uint{
		"R1M3": 7, // correct Round 1 pick (+1)
		"R2M1": 1, // picked #1 to win Divisional (+2)
	}
	score, correct, _ := ScoreChallengePicksForBracket(picks, gmMatches, gmEntrants, 4, true)
	if score != 3 || correct != 2 {
		t.Fatalf("re-seeded challenge scoring got score=%d correct=%d, want score=3 correct=2", score, correct)
	}
}

func TestLaunchSportsBracketRequiresPro(t *testing.T) {
	freeGuild := &models.Guild{GuildID: "g1", PremiumEnabled: false}
	_, err := LaunchSportsBracketForGuild(nil, &gorm.DB{}, freeGuild, "u1", "tester", LaunchSportsBracketRequest{SportKey: "cbb"})
	if err == nil || !strings.Contains(err.Error(), "PerfectOdds Pro") {
		t.Fatalf("expected PerfectOdds Pro error, got %v", err)
	}
}

type testTeamSeed struct {
	id   string
	name string
	rank int
}

func makeTestESPNEvent(id, date, name, headline string, teams []testTeamSeed) espnPostseasonEvent {
	var ev espnPostseasonEvent
	ev.ID = id
	ev.Date = date
	ev.Name = name
	ev.Season.Type = 3
	ev.Season.Year = 2026
	ev.Competitions = make([]struct {
		ID           string `json:"id"`
		Date         string `json:"date"`
		TournamentID int    `json:"tournamentId,omitempty"`
		Notes        []struct {
			Type     string `json:"type"`
			Headline string `json:"headline"`
		} `json:"notes"`
		Status struct {
			Type struct {
				State     string `json:"state"`
				Completed bool   `json:"completed"`
			} `json:"type"`
		} `json:"status"`
		Series *struct {
			Type        string `json:"type"`
			Title       string `json:"title"`
			Summary     string `json:"summary"`
			TotalCompet int    `json:"totalCompetitions"`
			Competitors []struct {
				ID   string `json:"id"`
				Wins int    `json:"wins"`
				Ties int    `json:"ties"`
			} `json:"competitors"`
		} `json:"series,omitempty"`
		Competitors []struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		} `json:"competitors"`
	}, 1)
	if headline != "" {
		ev.Competitions[0].Notes = []struct {
			Type     string `json:"type"`
			Headline string `json:"headline"`
		}{{Type: "event", Headline: headline}}
	}
	for _, tm := range teams {
		ev.Competitions[0].Competitors = append(ev.Competitions[0].Competitors, struct {
			ID          string `json:"id"`
			Order       int    `json:"order"`
			HomeAway    string `json:"homeAway"`
			Winner      bool   `json:"winner"`
			Score       string `json:"score"`
			CuratedRank struct {
				Current int `json:"current"`
			} `json:"curatedRank"`
			Team struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			} `json:"team"`
		}{
			ID: tm.id,
			CuratedRank: struct {
				Current int `json:"current"`
			}{Current: tm.rank},
			Team: struct {
				ID               string `json:"id"`
				DisplayName      string `json:"displayName"`
				ShortDisplayName string `json:"shortDisplayName"`
				Abbreviation     string `json:"abbreviation"`
				Logo             string `json:"logo"`
			}{
				ID:               tm.id,
				ShortDisplayName: tm.name,
			},
		})
	}
	return ev
}

func TestCFPPostseasonFilteringAndTBDPlaceholders(t *testing.T) {
	spec, ok := FindSportsBracketSpec("cfb")
	if !ok {
		t.Fatal("missing cfb spec")
	}

	events := []espnPostseasonEvent{
		// Non-CFP Bowl game must be filtered out completely:
		makeTestESPNEvent("bowl-1", "2026-12-18T17:00Z", "Famous Idaho Potato Bowl", "Famous Idaho Potato Bowl", []testTeamSeed{{"901", "Random Team A", 25}, {"902", "Random Team B", 25}}),
		// CFP First Round games (using ESPN's no-seconds timestamp format):
		makeTestESPNEvent("cfp-r1-1", "2026-12-19T01:00Z", "CFP First Round", "College Football Playoff First Round Game", []testTeamSeed{{"252", "BYU", 8}, {"84", "Indiana", 9}}),
		makeTestESPNEvent("cfp-r1-2", "2026-12-19T17:00Z", "CFP First Round", "College Football Playoff First Round Game", []testTeamSeed{{"2633", "Tennessee", 6}, {"2294", "Iowa", 11}}),
		makeTestESPNEvent("cfp-r1-3", "2026-12-19T20:30Z", "CFP First Round", "College Football Playoff First Round Game", []testTeamSeed{{"251", "Texas", 5}, {"68", "Boise St", 12}}),
		makeTestESPNEvent("cfp-r1-4", "2026-12-20T00:30Z", "CFP First Round", "College Football Playoff First Round Game", []testTeamSeed{{"2390", "Miami", 7}, {"2641", "Texas Tech", 10}}),
		// CFP Quarterfinals with #1-#4 + ESPN ("TBD", "-2", rank=99) placeholders:
		makeTestESPNEvent("cfp-qf-1", "2026-12-31T00:30Z", "Fiesta Bowl", "College Football Playoff Quarterfinal at the Vrbo Fiesta Bowl", []testTeamSeed{{"254", "Utah", 2}, {"-2", "TBD", 99}}),
		makeTestESPNEvent("cfp-qf-2", "2027-01-01T17:00Z", "Cotton Bowl", "College Football Playoff Quarterfinal at the Goodyear Cotton Bowl Classic", []testTeamSeed{{"87", "Notre Dame", 3}, {"-2", "TBD", 99}}),
		makeTestESPNEvent("cfp-qf-3", "2027-01-01T21:00Z", "Peach Bowl", "College Football Playoff Quarterfinal at the Chick-fil-A Peach Bowl", []testTeamSeed{{"61", "Georgia", 1}, {"-2", "TBD", 99}}),
		makeTestESPNEvent("cfp-qf-4", "2027-01-02T01:00Z", "Rose Bowl", "College Football Playoff Quarterfinal at the Rose Bowl Presented by Prudential", []testTeamSeed{{"154", "Wake Forest", 4}, {"-2", "TBD", 99}}),
		// CFP Semis & Natty (all TBD placeholders):
		makeTestESPNEvent("cfp-sf-1", "2027-01-15T00:30Z", "Orange Bowl", "College Football Playoff Semifinal", []testTeamSeed{{"-1", "TBD", 99}, {"-2", "TBD", 99}}),
	}

	filtered := filterPostseasonEvents(spec, events)
	if len(filtered) != 9 {
		t.Fatalf("filtered %d events, want 9 CFP events (excluding non-CFP bowl)", len(filtered))
	}

	entrants, locksAt := buildInitialEntrantsFromESPNEvents(spec, filtered)
	if len(entrants) != 12 {
		t.Fatalf("got %d CFP entrants, want 12 real teams (no TBD placeholders or bowl teams)", len(entrants))
	}
	if locksAt == nil || locksAt.Format(time.RFC3339) != "2026-12-19T01:00:00Z" {
		t.Fatalf("LocksAt = %v, want earliest CFP First Round kickoff 2026-12-19T01:00:00Z", locksAt)
	}

	matches := buildTemplateMatchesFromEntrants(spec, entrants)
	// Verify top-4 seeds received Round 1 byes directly into Round 2 Quarterfinals.
	r2Slot1 := make(map[int]int)
	for _, m := range matches {
		if m.Round == 2 && m.Entrant1Slot != nil {
			r2Slot1[m.MatchNumber] = *m.Entrant1Slot
		}
	}
	if r2Slot1[1] != 1 || r2Slot1[2] != 4 || r2Slot1[3] != 2 || r2Slot1[4] != 3 {
		t.Fatalf("unexpected Quarterfinal bye slots: %+v", r2Slot1)
	}
}

func TestParseESPNTime(t *testing.T) {
	t1, err := parseESPNTime("2026-12-19T01:00Z")
	if err != nil || t1.Format(time.RFC3339) != "2026-12-19T01:00:00Z" {
		t.Fatalf("parseESPNTime(no seconds) failed: %v %v", t1, err)
	}
	t2, err := parseESPNTime("2026-12-19T01:00:30Z")
	if err != nil || t2.Format(time.RFC3339) != "2026-12-19T01:00:30Z" {
		t.Fatalf("parseESPNTime(RFC3339) failed: %v %v", t2, err)
	}
}

func TestDiscoverUpcomingSportsBracketsErrorReporting(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)

	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	origFetch := espnPostseasonFetch
	origLastDiscovery := lastSportsDiscoveryAt
	t.Cleanup(func() {
		espnPostseasonFetch = origFetch
		lastSportsDiscoveryAt = origLastDiscovery
	})
	lastSportsDiscoveryAt = time.Time{}

	// Expect initial count query plus template lookup queries for offseason (empty events) sports.
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `sports_bracket_templates`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	for i := 0; i < 6; i++ {
		mock.ExpectQuery("SELECT \\* FROM `sports_bracket_templates`").
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}

	// Simulate CFB returning HTTP 403, NFL returning too few teams ("field not yet full"),
	// and the remaining sports returning 0 postseason events (expected offseason).
	espnPostseasonFetch = func(url string) (*espnPostseasonResponse, error) {
		if strings.Contains(url, "college-football") {
			return nil, errors.New("ESPN request failed with HTTP 403")
		}
		if strings.Contains(url, "/nfl/") {
			ev := makeTestESPNEvent("nfl-1", "2027-01-10T18:00Z", "Wild Card", "AFC Wild Card", []testTeamSeed{
				{"12", "Chiefs", 1},
				{"2", "Bills", 2},
			})
			return &espnPostseasonResponse{Events: []espnPostseasonEvent{ev}}, nil
		}
		return &espnPostseasonResponse{}, nil
	}

	syncErrors := DiscoverUpcomingSportsBrackets(nil, gdb, true)
	if len(syncErrors) != 1 {
		t.Fatalf("got %d syncErrors %v, want exactly 1 (the HTTP 403 fetch error)", len(syncErrors), syncErrors)
	}
	if !strings.Contains(syncErrors[0], "HTTP 403") {
		t.Fatalf("unexpected syncError message: %q", syncErrors[0])
	}
}

func newTestMockBracketDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock
}

func TestOpenRoundMatchupBetsEnforcesRoundOf16Cap(t *testing.T) {
	gdb, mock := newTestMockBracketDB(t)
	proGuild := &models.Guild{GuildID: "g-r16", PremiumEnabled: true}

	// March Madness Round of 64 (totalRounds=6, round=1 -> 32 games) must reject bulk posting.
	mock.ExpectQuery("SELECT \\* FROM `brackets`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "mode", "status", "total_rounds"}).
			AddRow(10, "g-r16", models.BracketModeSports, models.BracketStatusOpen, 6))
	if _, _, err := OpenRoundMatchupBets(nil, gdb, proGuild, 10, 1, "", "spread", "u1", "host"); err == nil || !strings.Contains(err.Error(), "Round of 16") {
		t.Fatalf("expected Round of 16 cap error for CBB R64, got %v", err)
	}

	// Showdown Round of 32 (totalRounds=5, round=1 -> 16 games) must also reject bulk posting.
	mock.ExpectQuery("SELECT \\* FROM `brackets`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "mode", "status", "total_rounds"}).
			AddRow(11, "g-r16", models.BracketModeShowdown, models.BracketStatusActive, 5))
	if _, _, err := OpenRoundMatchupBets(nil, gdb, proGuild, 11, 1, "equal", "", "u1", "host"); err == nil || !strings.Contains(err.Error(), "Round of 16") {
		t.Fatalf("expected Round of 16 cap error for Showdown R32, got %v", err)
	}

	// Sports bracket in Round of 16 (totalRounds=6, round=3 -> 8 games) passes Round of 16 check,
	// and rejects betType="both" in bulk to avoid channel spam.
	mock.ExpectQuery("SELECT \\* FROM `brackets`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "mode", "status", "total_rounds"}).
			AddRow(12, "g-r16", models.BracketModeSports, models.BracketStatusActive, 6))
	if _, _, err := OpenRoundMatchupBets(nil, gdb, proGuild, 12, 3, "", "both", "u1", "host"); err == nil || !strings.Contains(err.Error(), "one bet type at a time") {
		t.Fatalf("expected single bet type error for sports bulk 'both', got %v", err)
	}
}

func TestOpenMatchupBetAdminGuardForNonSports(t *testing.T) {
	gdb, mock := newTestMockBracketDB(t)
	proGuild := &models.Guild{GuildID: "g-admin", PremiumEnabled: true}

	e1, e2 := uint(101), uint(102)
	mock.ExpectQuery("SELECT \\* FROM `brackets`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "mode", "status", "total_rounds"}).
			AddRow(20, "g-admin", models.BracketModeShowdown, models.BracketStatusActive, 3))
	mock.ExpectQuery("SELECT \\* FROM `bracket_matches`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bracket_id", "status", "entrant1_id", "entrant2_id"}).
			AddRow(200, 20, models.BracketMatchStatusOpen, e1, e2))
	mock.ExpectQuery("SELECT \\* FROM `bracket_entrants`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "seed"}).AddRow(e1, "Alpha", 1))
	mock.ExpectQuery("SELECT \\* FROM `bracket_entrants`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "seed"}).AddRow(e2, "Beta", 2))

	if _, err := OpenMatchupBet(nil, gdb, proGuild, 20, 200, -110, -110, "equal", "", false, "member-1", "Member"); err == nil || !strings.Contains(err.Error(), "only server admins") {
		t.Fatalf("expected admin-only error for non-sports bracket, got %v", err)
	}
}
