package extService

import (
	"encoding/json"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"testing"
	"time"
)

func TestESPNLinesFromScoreboardOdds(t *testing.T) {
	t.Run("converts embedded spread, spread odds, and moneyline", func(t *testing.T) {
		var o external.ESPN_Odds
		o.Provider.ID = "100"
		o.Provider.Name = "DraftKings"
		o.Details = "HARV -5.5"
		o.Spread = 5.5
		o.HomeTeamOdds.Underdog = true
		o.HomeTeamOdds.Team.ID = "160"
		o.AwayTeamOdds.Favorite = true
		o.AwayTeamOdds.Team.ID = "108"
		o.Moneyline.Home.Close.Odds = "+185"
		o.Moneyline.Away.Close.Odds = "-225"
		o.PointSpread.Home.Close.Odds = "-105"
		o.PointSpread.Away.Close.Odds = "-115"

		lines := ESPNLinesFromScoreboardOdds([]external.ESPN_Odds{o})
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.Provider.Name != "DraftKings" || picked.Spread != 5.5 {
			t.Errorf("unexpected provider/spread: %q / %.1f", picked.Provider.Name, picked.Spread)
		}
		if picked.HomeTeamOdds.MoneyLine != 185 || picked.AwayTeamOdds.MoneyLine != -225 {
			t.Errorf("unexpected moneylines: home=%d away=%d", picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine)
		}
		if picked.HomeTeamOdds.SpreadOdds != -105 || picked.AwayTeamOdds.SpreadOdds != -115 {
			t.Errorf("unexpected spread odds: home=%.0f away=%.0f", picked.HomeTeamOdds.SpreadOdds, picked.AwayTeamOdds.SpreadOdds)
		}
		if picked.HomeTeamOdds.Team.Ref != "/teams/160" {
			t.Errorf("unexpected home team ref: %q", picked.HomeTeamOdds.Team.Ref)
		}
	})

	t.Run("handles OFF moneyline and EVEN / open fallback odds", func(t *testing.T) {
		var o external.ESPN_Odds
		o.Provider.Name = "DraftKings"
		o.Details = "HOU -32.5"
		o.Spread = -32.5
		o.Moneyline.Home.Close.Odds = "OFF"
		o.Moneyline.Away.Close.Odds = "OFF"
		o.PointSpread.Home.Open.Odds = "EVEN"
		o.PointSpread.Away.Open.Odds = "-120"

		lines := ESPNLinesFromScoreboardOdds([]external.ESPN_Odds{o})
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.HomeTeamOdds.MoneyLine != 0 || picked.AwayTeamOdds.MoneyLine != 0 {
			t.Errorf("expected OFF moneylines to parse as 0, got %d / %d", picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine)
		}
		if picked.HomeTeamOdds.SpreadOdds != 100 || picked.AwayTeamOdds.SpreadOdds != -120 {
			t.Errorf("expected open fallback spread odds 100/-120, got %.0f/%.0f", picked.HomeTeamOdds.SpreadOdds, picked.AwayTeamOdds.SpreadOdds)
		}
	})

	t.Run("maps UFC athlete odds into moneyline fields", func(t *testing.T) {
		var o external.ESPN_Odds
		o.Provider.Name = "DraftKings"
		o.HomeAthleteOdds.Favorite = true
		o.HomeAthleteOdds.MoneyLine = -180
		o.HomeAthleteOdds.Athlete.ID = "4001"
		o.AwayAthleteOdds.Underdog = true
		o.AwayAthleteOdds.MoneyLine = 150
		o.AwayAthleteOdds.Athlete.ID = "4002"

		lines := ESPNLinesFromScoreboardOdds([]external.ESPN_Odds{o})
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.HomeTeamOdds.MoneyLine != -180 || picked.AwayTeamOdds.MoneyLine != 150 {
			t.Errorf("expected -180/150 athlete moneylines, got %d/%d", picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine)
		}
		if picked.HomeTeamOdds.Team.Ref != "/athletes/4001" {
			t.Errorf("expected athlete ref /athletes/4001, got %q", picked.HomeTeamOdds.Team.Ref)
		}
	})

	t.Run("parses EPL DraftKings pointSpread, 3-way moneyline + drawOdds, and skips null odds", func(t *testing.T) {
		raw := `[null, {
			"provider": {"id": "100", "name": "DraftKings", "priority": 1},
			"details": "LIV -125",
			"overUnder": 2.5,
			"drawOdds": {"moneyLine": 280},
			"pointSpread": {
				"home": {"open": {"line": "-0.5", "odds": "-120"}, "close": {"line": "-0.5", "odds": "-135"}},
				"away": {"open": {"line": "+0.5", "odds": "-110"}, "close": {"line": "+0.5", "odds": "-105"}}
			},
			"moneyline": {
				"home": {"close": {"odds": "-125"}},
				"away": {"close": {"odds": "+310"}},
				"draw": {"close": {"odds": "+280"}}
			}
		}]`
		var odds []external.ESPN_Odds
		if err := json.Unmarshal([]byte(raw), &odds); err != nil {
			t.Fatalf("unmarshal EPL odds: %v", err)
		}
		lines := ESPNLinesFromScoreboardOdds(odds)
		if len(lines.Items) != 1 {
			t.Fatalf("expected 1 non-empty line, got %d", len(lines.Items))
		}
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.Spread != -0.5 {
			t.Errorf("expected spread -0.5 from pointSpread.home.close.line, got %.1f", picked.Spread)
		}
		if picked.HomeTeamOdds.SpreadOdds != -135 || picked.AwayTeamOdds.SpreadOdds != -105 {
			t.Errorf("unexpected spread odds: home=%.0f away=%.0f", picked.HomeTeamOdds.SpreadOdds, picked.AwayTeamOdds.SpreadOdds)
		}
		if picked.HomeTeamOdds.MoneyLine != -125 || picked.AwayTeamOdds.MoneyLine != 310 || picked.DrawOdds.MoneyLine != 280 {
			t.Errorf("unexpected 3-way moneylines: home=%d away=%d draw=%d",
				picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine, picked.DrawOdds.MoneyLine)
		}
	})
}

func TestExtractUpcomingCalendarDatesAndCompetitorName(t *testing.T) {
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC)
	sb := external.ESPN_Scoreboard{}
	sb.Day.Date = "2026-12-06"
	sb.Leagues = make([]struct {
		ID           string `json:"id"`
		UID          string `json:"uid"`
		Name         string `json:"name"`
		Abbreviation string `json:"abbreviation"`
		MidsizeName  string `json:"midsizeName"`
		Slug         string `json:"slug"`
		Season       struct {
			Year        int    `json:"year"`
			StartDate   string `json:"startDate"`
			EndDate     string `json:"endDate"`
			DisplayName string `json:"displayName"`
			Type        struct {
				ID           string `json:"id"`
				Type         int    `json:"type"`
				Name         string `json:"name"`
				Abbreviation string `json:"abbreviation"`
			} `json:"type"`
		} `json:"season"`
		Logos []struct {
			Href        string   `json:"href"`
			Width       int      `json:"width"`
			Height      int      `json:"height"`
			Alt         string   `json:"alt"`
			Rel         []string `json:"rel"`
			LastUpdated string   `json:"lastUpdated"`
		} `json:"logos"`
		CalendarType        string `json:"calendarType"`
		CalendarIsWhitelist bool   `json:"calendarIsWhitelist"`
		CalendarStartDate   string `json:"calendarStartDate"`
		CalendarEndDate     string `json:"calendarEndDate"`
		Calendar            []any  `json:"calendar"`
	}, 1)
	sb.Leagues[0].Calendar = []any{
		"2026-12-05T08:00Z", // past -> excluded
		"2026-12-06T08:00Z", // loaded Day.Date -> skipped
		"2026-12-12T08:00Z",
		"2026-12-12T15:00Z", // duplicate date -> deduped
		"2026-12-13T08:00Z",
		"2026-12-14T08:00Z",
		"2026-12-19T08:00Z",
		"2026-12-20T08:00Z", // within 14d, matches cap 5
		"2026-12-21T08:00Z", // exceeds maxDates 5
		"2026-12-26T08:00Z", // beyond 14d
	}

	got := extractUpcomingCalendarDates(sb, now, 14, 5)
	want := []string{"20261212", "20261213", "20261214", "20261219", "20261220"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("date[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	spurs := external.ESPN_Competitor{
		Team: external.ESPN_Team{
			DisplayName:      "Tottenham Hotspur",
			ShortDisplayName: "Spurs",
			Name:             "Tottenham Hotspur",
		},
	}
	if n := CompetitorNameForSport("epl", spurs); n != "Tottenham Hotspur" {
		t.Errorf("expected full DisplayName for epl, got %q", n)
	}
	if n := CompetitorNameForSport("nfl", spurs); n != "Spurs" {
		t.Errorf("expected ShortDisplayName for non-soccer, got %q", n)
	}
}

func TestIsCFBInSeasonAndSportRegistry(t *testing.T) {
	inSeason := []time.Month{time.August, time.September, time.October, time.November, time.December, time.January, time.February}
	for _, m := range inSeason {
		dt := time.Date(2026, m, 15, 12, 0, 0, 0, time.UTC)
		if !IsCFBInSeason(dt) {
			t.Errorf("expected %s to be CFB in-season", m)
		}
	}
	offSeason := []time.Month{time.March, time.April, time.May, time.June, time.July}
	for _, m := range offSeason {
		dt := time.Date(2026, m, 15, 12, 0, 0, 0, time.UTC)
		if IsCFBInSeason(dt) {
			t.Errorf("expected %s to be CFB offseason (zero paid CFBD calls)", m)
		}
	}

	for _, key := range []string{"nfl", "nba", "mlb", "nhl", "epl", "soccer", "premier-league", "mma", "ufc", "cfb", "cbb"} {
		cfg, ok := GetSportConfig(key)
		if !ok {
			t.Errorf("expected sport %q in registry", key)
		}
		if cfg.Provider == "espn" && cfg.ScoreboardURL("", false) == "" {
			t.Errorf("expected non-empty scoreboard URL for %q", key)
		}
	}
}

func TestPickUFCMainEventComp(t *testing.T) {
	// Scoreboard order: prelims first, main event last (no cardSegment/matchNumber).
	ev := external.ESPN_Event{
		ID:   "60001",
		Name: "UFC 320",
		Competitions: []external.ESPN_Comp{
			{
				ID:          "bout-prelim",
				Competitors: []external.ESPN_Competitor{{ID: "1"}, {ID: "2"}},
			},
			{
				ID:          "bout-main",
				Competitors: []external.ESPN_Competitor{{ID: "3"}, {ID: "4"}},
			},
		},
	}
	main, ok := PickUFCMainEventComp(ev)
	if !ok || main.ID != "bout-main" {
		t.Fatalf("expected bout-main, got ok=%v id=%q", ok, main.ID)
	}

	// Core schema: CardSegment.Name == "main" and MatchNumber == 1 marks the main event.
	evCore := external.ESPN_Event{
		ID: "60002",
		Competitions: []external.ESPN_Comp{
			{
				ID:          "bout-main-core",
				MatchNumber: 1,
				CardSegment: &struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Description string `json:"description"`
				}{ID: "173", Name: "main", Description: "Main Card"},
				Competitors: []external.ESPN_Competitor{{ID: "1"}, {ID: "2"}},
			},
			{
				ID:          "bout-comain-core",
				MatchNumber: 2,
				CardSegment: &struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Description string `json:"description"`
				}{ID: "173", Name: "main", Description: "Main Card"},
				Competitors: []external.ESPN_Competitor{{ID: "3"}, {ID: "4"}},
			},
		},
	}
	mainCore, ok := PickUFCMainEventComp(evCore)
	if !ok || mainCore.ID != "bout-main-core" {
		t.Fatalf("expected bout-main-core, got ok=%v id=%q", ok, mainCore.ID)
	}
}

func TestESPNScoreboardCalendarObjectUnmarshal(t *testing.T) {
	// NFL and UFC scoreboards return leagues[].calendar as an array of objects,
	// whereas NBA/CBB return strings. Both must unmarshal cleanly.
	raw := `{"leagues":[{"id":"28","name":"NFL","calendar":[{"label":"Week 13","value":"13"}]}],"events":[]}`
	var sb external.ESPN_Scoreboard
	if err := json.Unmarshal([]byte(raw), &sb); err != nil {
		t.Fatalf("expected object calendar to unmarshal cleanly, got: %v", err)
	}
	if len(sb.Leagues) != 1 || len(sb.Leagues[0].Calendar) != 1 {
		t.Fatalf("expected 1 league with 1 calendar entry, got %+v", sb.Leagues)
	}
}
