package extService

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"
)

var ErrCFBOffseason = errors.New("College Football is currently in the offseason (Aug–Feb)")

type SportConfig struct {
	Key                   string // "nfl", "nba", "mlb", "nhl", "epl", "mma", "cfb", "cbb"
	DisplayName           string // "NFL", "NBA", "MLB", "NHL", "EPL", "UFC", "CFB", "CBB"
	FullName              string // "NFL", "NBA", "MLB", "NHL", "Premier League", "UFC / MMA", "College Football", "Men's College Basketball"
	Provider              string // "espn" or "cfbd"
	ESPNSport             string // "football", "basketball", "baseball", "hockey", "soccer", "mma"
	ESPNLeague            string // "nfl", "nba", "mlb", "nhl", "eng.1", "ufc", "mens-college-basketball"
	ScoreboardQS          string // optional query string (e.g., "groups=50&limit=500" for CBB)
	TeamsQS               string // optional query string for /teams, defaults to "limit=100"
	FeaturedScoreboard    bool   // whether /list uses a featured scoreboard without ScoreboardQS
	SupportsSpread        bool   // false for MMA
	IsCombat              bool   // true for MMA (multi-bout events, athlete competitors, winner bool)
	IsSoccer              bool   // true for soccer leagues (Home vs Away formatting, 2-way ML derived from 3-way odds)
	IsDaily               bool   // true for daily-slate sports (NBA, MLB, NHL, CBB) that need ?dates=YYYYMMDD (ET)
	CalendarLookaheadDays int    // when > 0, merge upcoming matchdays from leagues[0].calendar within N days
	WeeklyLineRefresh     bool   // true for CFB, NFL, EPL, UFC (daily 9 AM line refresh / 7-day subscription horizon)
	SubscriptionSport     string // "nfl", "nba", "mlb", "nhl", "epl", "mma", "college"
	StartNoun             string // "kickoff", "tipoff", "first pitch", "puck drop", "fight start"
}

// SportTeamOption is a normalized team entry returned by /api/teams?sport=... and Discord subscription pickers.
type SportTeamOption struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ShortName    string `json:"shortName,omitempty"`
	Mascot       string `json:"mascot"`
	Conference   string `json:"conference"`
	Abbreviation string `json:"abbreviation"`
	LogoURL      string `json:"logoUrl"`
	Sport        string `json:"sport"`
}

var supportedSportsOrder = []string{"nfl", "nba", "mlb", "nhl", "epl", "mma", "cfb", "cbb"}

var sportRegistry = map[string]SportConfig{
	"nfl": {
		Key:               "nfl",
		DisplayName:       "NFL",
		FullName:          "NFL",
		Provider:          "espn",
		ESPNSport:         "football",
		ESPNLeague:        "nfl",
		SupportsSpread:    true,
		IsCombat:          false,
		WeeklyLineRefresh: true,
		SubscriptionSport: "nfl",
		StartNoun:         "kickoff",
	},
	"nba": {
		Key:               "nba",
		DisplayName:       "NBA",
		FullName:          "NBA",
		Provider:          "espn",
		ESPNSport:         "basketball",
		ESPNLeague:        "nba",
		SupportsSpread:    true,
		IsCombat:          false,
		IsDaily:           true,
		WeeklyLineRefresh: false,
		SubscriptionSport: "nba",
		StartNoun:         "tipoff",
	},
	"mlb": {
		Key:               "mlb",
		DisplayName:       "MLB",
		FullName:          "MLB",
		Provider:          "espn",
		ESPNSport:         "baseball",
		ESPNLeague:        "mlb",
		SupportsSpread:    true,
		IsCombat:          false,
		IsDaily:           true,
		WeeklyLineRefresh: false,
		SubscriptionSport: "mlb",
		StartNoun:         "first pitch",
	},
	"nhl": {
		Key:               "nhl",
		DisplayName:       "NHL",
		FullName:          "NHL",
		Provider:          "espn",
		ESPNSport:         "hockey",
		ESPNLeague:        "nhl",
		SupportsSpread:    true,
		IsCombat:          false,
		IsDaily:           true,
		WeeklyLineRefresh: false,
		SubscriptionSport: "nhl",
		StartNoun:         "puck drop",
	},
	"epl": {
		Key:                   "epl",
		DisplayName:           "EPL",
		FullName:              "Premier League",
		Provider:              "espn",
		ESPNSport:             "soccer",
		ESPNLeague:            "eng.1",
		SupportsSpread:        true,
		IsCombat:              false,
		IsSoccer:              true,
		CalendarLookaheadDays: 14,
		WeeklyLineRefresh:     true,
		SubscriptionSport:     "epl",
		StartNoun:             "kickoff",
	},
	"mma": {
		Key:               "mma",
		DisplayName:       "UFC",
		FullName:          "UFC / MMA",
		Provider:          "espn",
		ESPNSport:         "mma",
		ESPNLeague:        "ufc",
		SupportsSpread:    false,
		IsCombat:          true,
		WeeklyLineRefresh: true,
		SubscriptionSport: "mma",
		StartNoun:         "fight start",
	},
	"cfb": {
		Key:               "cfb",
		DisplayName:       "CFB",
		FullName:          "College Football",
		Provider:          "cfbd",
		SupportsSpread:    true,
		IsCombat:          false,
		WeeklyLineRefresh: true,
		SubscriptionSport: "college",
		StartNoun:         "kickoff",
	},
	"cbb": {
		Key:                "cbb",
		DisplayName:        "CBB",
		FullName:           "Men's College Basketball",
		Provider:           "espn",
		ESPNSport:          "basketball",
		ESPNLeague:         "mens-college-basketball",
		ScoreboardQS:       "groups=50&limit=500",
		TeamsQS:            "groups=50&limit=1000",
		FeaturedScoreboard: true,
		SupportsSpread:     true,
		IsCombat:           false,
		IsDaily:            true,
		WeeklyLineRefresh:  false,
		SubscriptionSport:  "college",
		StartNoun:          "tipoff",
	},
}

func NormalizeSportKey(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	switch k {
	case "ufc":
		return "mma"
	case "premier-league", "premierleague", "soccer":
		return "epl"
	}
	return k
}

func GetSportConfig(sportKey string) (SportConfig, bool) {
	cfg, ok := sportRegistry[NormalizeSportKey(sportKey)]
	return cfg, ok
}

func SupportedSports() []SportConfig {
	out := make([]SportConfig, 0, len(supportedSportsOrder))
	for _, k := range supportedSportsOrder {
		out = append(out, sportRegistry[k])
	}
	return out
}

func IsValidSubscriptionSport(sport string) bool {
	switch strings.ToLower(strings.TrimSpace(sport)) {
	case "college", "nfl", "nba", "mlb", "nhl", "epl", "mma":
		return true
	default:
		return false
	}
}

func SubscriptionSportLabel(sport string) string {
	switch strings.ToLower(strings.TrimSpace(sport)) {
	case "college":
		return "College (CFB & CBB)"
	case "nfl":
		return "NFL"
	case "nba":
		return "NBA"
	case "mlb":
		return "MLB"
	case "nhl":
		return "NHL"
	case "epl":
		return "Premier League (EPL)"
	case "mma":
		return "UFC / MMA"
	default:
		return strings.ToUpper(sport)
	}
}

func (c SportConfig) ScoreboardURL(dateYYYYMMDD string, featured bool) string {
	base := fmt.Sprintf("https://site.api.espn.com/apis/site/v2/sports/%s/%s/scoreboard", c.ESPNSport, c.ESPNLeague)
	params := make([]string, 0, 2)
	if !featured && c.ScoreboardQS != "" {
		params = append(params, c.ScoreboardQS)
	}
	if strings.TrimSpace(dateYYYYMMDD) != "" {
		params = append(params, "dates="+strings.TrimSpace(dateYYYYMMDD))
	}
	if len(params) == 0 {
		return base
	}
	return base + "?" + strings.Join(params, "&")
}

func (c SportConfig) CoreOddsURL(eventID, compID string) string {
	if strings.TrimSpace(compID) == "" {
		compID = eventID
	}
	return fmt.Sprintf("https://sports.core.api.espn.com/v2/sports/%s/leagues/%s/events/%s/competitions/%s/odds",
		c.ESPNSport, c.ESPNLeague, eventID, compID)
}

func (c SportConfig) SummaryURL(eventID string) string {
	return fmt.Sprintf("https://site.api.espn.com/apis/site/v2/sports/%s/%s/summary?event=%s",
		c.ESPNSport, c.ESPNLeague, eventID)
}

func (c SportConfig) TeamsURL() string {
	qs := strings.TrimSpace(c.TeamsQS)
	if qs == "" {
		qs = "limit=100"
	}
	return fmt.Sprintf("https://site.api.espn.com/apis/site/v2/sports/%s/%s/teams?%s",
		c.ESPNSport, c.ESPNLeague, qs)
}

// EasternDateString formats t as YYYYMMDD in America/New_York (ESPN's scoreboard slate timezone).
func EasternDateString(t time.Time) string {
	if loc, err := time.LoadLocation("America/New_York"); err == nil {
		t = t.In(loc)
	}
	return t.Format("20060102")
}

// IsCFBInSeason returns true during College Football's active window (August–February in America/New_York),
// matching the paid CFBD cron schedule so zero paid CFBD requests are ever fired in March–July.
func IsCFBInSeason(now time.Time) bool {
	if loc, err := time.LoadLocation("America/New_York"); err == nil {
		now = now.In(loc)
	}
	m := now.Month()
	return m >= time.August || m <= time.February
}
