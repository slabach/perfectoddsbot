package bracketService

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SportsBracketSpec struct {
	SportKey         string `json:"sportKey"`
	DisplayName      string `json:"displayName"`
	DefaultTitle     string `json:"defaultTitle"`
	BracketSize      int    `json:"bracketSize"`
	TotalRounds      int    `json:"totalRounds"`
	HasRegions       bool   `json:"hasRegions"`
	ReseedDivisional bool   `json:"reseedDivisional"`
	DefaultBestOf    int    `json:"defaultBestOf"`
	FormatSummary    string `json:"formatSummary"`
	ESPNSport        string `json:"-"`
	ESPNLeague       string `json:"-"`
	ScoreboardQuery  string `json:"-"`
}

func SupportedSportsBracketSpecs() []SportsBracketSpec {
	return []SportsBracketSpec{
		{
			SportKey:        "cbb",
			DisplayName:     "March Madness",
			DefaultTitle:    "NCAA March Madness Bracket",
			BracketSize:     64,
			TotalRounds:     6,
			HasRegions:      true,
			DefaultBestOf:   1,
			FormatSummary:   "64 teams · 4 Regions + First Four · Single Elimination",
			ESPNSport:       "basketball",
			ESPNLeague:      "mens-college-basketball",
			ScoreboardQuery: "seasontype=3&groups=100&limit=500",
		},
		{
			SportKey:        "cfb",
			DisplayName:     "College Football Playoff",
			DefaultTitle:    "College Football Playoff Bracket",
			BracketSize:     16,
			TotalRounds:     4,
			DefaultBestOf:   1,
			FormatSummary:   "12 teams (Top-4 Byes) · Single Elimination",
			ESPNSport:       "football",
			ESPNLeague:      "college-football",
			ScoreboardQuery: "seasontype=3&limit=200",
		},
		{
			SportKey:         "nfl",
			DisplayName:      "NFL Playoffs",
			DefaultTitle:     "NFL Playoffs Bracket",
			BracketSize:      16,
			TotalRounds:      4,
			ReseedDivisional: true,
			DefaultBestOf:    1,
			FormatSummary:    "14 teams (#1 Byes + Divisional Re-Seeding) · Single Elimination",
			ESPNSport:        "football",
			ESPNLeague:       "nfl",
			ScoreboardQuery:  "seasontype=3&limit=100",
		},
		{
			SportKey:        "nba",
			DisplayName:     "NBA Playoffs",
			DefaultTitle:    "NBA Playoffs Bracket",
			BracketSize:     16,
			TotalRounds:     4,
			DefaultBestOf:   7,
			FormatSummary:   "16 teams · Best-of-7 Series",
			ESPNSport:       "basketball",
			ESPNLeague:      "nba",
			ScoreboardQuery: "seasontype=3&limit=200",
		},
		{
			SportKey:        "nhl",
			DisplayName:     "NHL Playoffs",
			DefaultTitle:    "NHL Stanley Cup Playoffs Bracket",
			BracketSize:     16,
			TotalRounds:     4,
			DefaultBestOf:   7,
			FormatSummary:   "16 teams · Best-of-7 Series",
			ESPNSport:       "hockey",
			ESPNLeague:      "nhl",
			ScoreboardQuery: "seasontype=3&limit=200",
		},
		{
			SportKey:        "mlb",
			DisplayName:     "MLB Postseason",
			DefaultTitle:    "MLB Postseason Bracket",
			BracketSize:     16,
			TotalRounds:     4,
			DefaultBestOf:   7,
			FormatSummary:   "12 teams (Top-2 Byes) · Best-of-3 / 5 / 7 Series",
			ESPNSport:       "baseball",
			ESPNLeague:      "mlb",
			ScoreboardQuery: "seasontype=3&limit=200",
		},
	}
}

func FindSportsBracketSpec(sportKey string) (SportsBracketSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(sportKey))
	for _, sp := range SupportedSportsBracketSpecs() {
		if sp.SportKey == key {
			return sp, true
		}
	}
	return SportsBracketSpec{}, false
}

type SportsTemplateDTO struct {
	ID               uint                           `json:"id"`
	TemplateKey      string                         `json:"templateKey"`
	SportKey         string                         `json:"sportKey"`
	SeasonYear       int                            `json:"seasonYear"`
	Title            string                         `json:"title"`
	Description      string                         `json:"description"`
	Status           string                         `json:"status"`
	BracketSize      int                            `json:"bracketSize"`
	TotalRounds      int                            `json:"totalRounds"`
	HasRegions       bool                           `json:"hasRegions"`
	ReseedDivisional bool                           `json:"reseedDivisional"`
	LocksAt          *time.Time                     `json:"locksAt,omitempty"`
	LastSyncedAt     *time.Time                     `json:"lastSyncedAt,omitempty"`
	SyncNotes        string                         `json:"syncNotes,omitempty"`
	LinkedGuildCount int64                          `json:"linkedGuildCount"`
	Entrants         []models.SportsTemplateEntrant `json:"entrants,omitempty"`
	Matches          []models.SportsTemplateMatch   `json:"matches,omitempty"`
}

type LaunchSportsBracketRequest struct {
	TemplateID        uint    `json:"templateId"`
	SportKey          string  `json:"sportKey"`
	Title             string  `json:"title"`
	ChannelID         string  `json:"channelId"`
	ChallengeEntryFee float64 `json:"challengeEntryFee"`
	ChallengePrize    float64 `json:"challengePrize"`
}

type espnPostseasonResponse struct {
	Season struct {
		Type int `json:"type"`
		Year int `json:"year"`
	} `json:"season"`
	Events []espnPostseasonEvent `json:"events"`
}

type espnPostseasonEvent struct {
	ID        string `json:"id"`
	Date      string `json:"date"`
	Name      string `json:"name"`
	ShortName string `json:"shortName"`
	Season    struct {
		Type int `json:"type"`
		Year int `json:"year"`
	} `json:"season"`
	Competitions []struct {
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
	} `json:"competitions"`
}

var (
	sportsSyncMu          sync.Mutex
	sportsDiscoveryMu     sync.Mutex
	sportsTemplateMu      sync.Mutex
	lastSportsDiscoveryAt time.Time
	espnPostseasonFetch   = fetchESPNPostseasonJSON
)

func minEntrantsForSpec(spec SportsBracketSpec) int {
	switch spec.SportKey {
	case "cbb":
		return 60
	case "cfb", "mlb":
		return 12
	case "nfl":
		return 14
	case "nba", "nhl":
		return 16
	default:
		return 4
	}
}

func filterPostseasonEvents(spec SportsBracketSpec, events []espnPostseasonEvent) []espnPostseasonEvent {
	out := make([]espnPostseasonEvent, 0, len(events))
	for _, ev := range events {
		if ev.Season.Type > 0 && ev.Season.Type != 3 {
			continue
		}
		headline := ""
		if len(ev.Competitions) > 0 && len(ev.Competitions[0].Notes) > 0 {
			headline = ev.Competitions[0].Notes[0].Headline
		}
		combined := strings.ToLower(headline + " " + ev.Name + " " + ev.ShortName)

		switch spec.SportKey {
		case "cfb":
			if !strings.Contains(combined, "playoff") {
				continue
			}
		case "nfl":
			if strings.Contains(combined, "pro bowl") || strings.Contains(combined, "hall of fame") {
				continue
			}
		case "nba", "nhl", "mlb":
			if strings.Contains(combined, "all-star") || strings.Contains(combined, "all star") || strings.Contains(combined, "preseason") {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func fetchESPNPostseasonJSON(url string) (*espnPostseasonResponse, error) {
	resp, err := common.ESPNWrapper(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var parsed espnPostseasonResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return &parsed, nil
}

func parseESPNTime(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z", "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized ESPN timestamp: %q", raw)
}

func defaultSeasonYearForSport(sportKey string, now time.Time) int {
	// Football/NBA/NHL/CBB seasons start in fall and finish in winter/spring; use calendar year cleanly.
	_ = sportKey
	return now.UTC().Year()
}

func BuildTemplateDTO(db *gorm.DB, tmpl *models.SportsBracketTemplate, includeTree bool) SportsTemplateDTO {
	var linked int64
	if db != nil {
		db.Model(&models.Bracket{}).
			Where("sports_template_id = ? AND status <> ?", tmpl.ID, models.BracketStatusCancelled).
			Count(&linked)
	}
	dto := SportsTemplateDTO{
		ID:               tmpl.ID,
		TemplateKey:      tmpl.TemplateKey,
		SportKey:         tmpl.SportKey,
		SeasonYear:       tmpl.SeasonYear,
		Title:            tmpl.Title,
		Description:      tmpl.Description,
		Status:           tmpl.Status,
		BracketSize:      tmpl.BracketSize,
		TotalRounds:      tmpl.TotalRounds,
		HasRegions:       tmpl.HasRegions,
		ReseedDivisional: tmpl.ReseedDivisional,
		LocksAt:          tmpl.LocksAt,
		LastSyncedAt:     tmpl.LastSyncedAt,
		SyncNotes:        tmpl.SyncNotes,
		LinkedGuildCount: linked,
	}
	if includeTree {
		_ = json.Unmarshal([]byte(tmpl.EntrantsJSON), &dto.Entrants)
		_ = json.Unmarshal([]byte(tmpl.MatchesJSON), &dto.Matches)
	}
	return dto
}

func ListSportsBracketTemplates(db *gorm.DB, includeTree bool) ([]SportsTemplateDTO, error) {
	var rows []models.SportsBracketTemplate
	if err := db.Order("season_year DESC, updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]SportsTemplateDTO, 0, len(rows))
	for idx := range rows {
		out = append(out, BuildTemplateDTO(db, &rows[idx], includeTree))
	}
	return out, nil
}

func upsertSportsTemplate(db *gorm.DB, tmpl *models.SportsBracketTemplate) error {
	var existing models.SportsBracketTemplate
	err := db.Where("template_key = ?", tmpl.TemplateKey).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return db.Create(tmpl).Error
	}
	if err != nil {
		return err
	}
	tmpl.Model = existing.Model
	return db.Save(tmpl).Error
}

func roundBestOfForSpec(spec SportsBracketSpec, round int) int {
	if spec.SportKey == "mlb" {
		switch round {
		case 1:
			return 3
		case 2:
			return 5
		default:
			return 7
		}
	}
	if spec.DefaultBestOf > 1 {
		return spec.DefaultBestOf
	}
	return 1
}

// buildTemplateMatchesFromEntrants constructs the clean round tree for a template entrant slice.
func buildTemplateMatchesFromEntrants(spec SportsBracketSpec, entrants []models.SportsTemplateEntrant) []models.SportsTemplateMatch {
	totalRounds := TotalRoundsForSize(spec.BracketSize)
	bySlot := make(map[int]models.SportsTemplateEntrant, len(entrants))
	for _, e := range entrants {
		bySlot[e.SlotSeed] = e
	}

	// Build empty grid [round][matchNum] 1-based.
	grid := make([][]models.SportsTemplateMatch, totalRounds+1)
	regions4 := []string{"East", "West", "South", "Midwest"}

	for r := 1; r <= totalRounds; r++ {
		count := spec.BracketSize / (1 << r)
		grid[r] = make([]models.SportsTemplateMatch, count+1)
		bestOf := roundBestOfForSpec(spec, r)
		for m := 1; m <= count; m++ {
			reg := ""
			if spec.HasRegions {
				if r <= 4 {
					perReg := count / 4
					if perReg > 0 {
						reg = regions4[(m-1)/perReg]
					}
				} else {
					reg = "Final Four"
				}
			} else if spec.SportKey == "nfl" {
				if r <= 3 {
					if m <= count/2 {
						reg = "AFC"
					} else {
						reg = "NFC"
					}
				} else {
					reg = "Super Bowl"
				}
			} else if spec.SportKey == "nba" || spec.SportKey == "nhl" {
				if r <= 3 {
					if m <= count/2 {
						reg = "East"
					} else {
						reg = "West"
					}
				} else {
					reg = "Finals"
				}
			} else if spec.SportKey == "mlb" {
				if r <= 3 {
					if m <= count/2 {
						reg = "AL"
					} else {
						reg = "NL"
					}
				} else {
					reg = "World Series"
				}
			}
			grid[r][m] = models.SportsTemplateMatch{
				Round:        r,
				MatchNumber:  m,
				Region:       reg,
				Status:       models.BracketMatchStatusPending,
				SeriesBestOf: bestOf,
			}
		}
	}

	// Populate Round 1 pairings.
	if spec.HasRegions && spec.BracketSize == 64 {
		// Each region has 16 teams with SlotSeeds 1..16 (East), 17..32 (West), 33..48 (South), 49..64 (Midwest).
		order16 := StandardSeedOrder(16)
		for regIdx := 0; regIdx < 4; regIdx++ {
			offset := regIdx * 16
			for m := 1; m <= 8; m++ {
				gm := regIdx*8 + m
				s1 := offset + order16[(m-1)*2]
				s2 := offset + order16[(m-1)*2+1]
				if _, ok := bySlot[s1]; ok {
					s1c := s1
					grid[1][gm].Entrant1Slot = &s1c
				}
				if _, ok := bySlot[s2]; ok {
					s2c := s2
					grid[1][gm].Entrant2Slot = &s2c
				}
				if grid[1][gm].Entrant1Slot != nil && grid[1][gm].Entrant2Slot != nil {
					grid[1][gm].Status = models.BracketMatchStatusOpen
				}
			}
		}
	} else {
		order := StandardSeedOrder(spec.BracketSize)
		// For 16-slot split-conference playoffs (NFL, NBA, NHL, MLB), half1 = slots 1..8, half2 = slots 9..16.
		if spec.BracketSize == 16 && (spec.SportKey == "nfl" || spec.SportKey == "nba" || spec.SportKey == "nhl" || spec.SportKey == "mlb") {
			order8 := StandardSeedOrder(8)
			order = make([]int, 0, 16)
			for _, s := range order8 {
				order = append(order, s)
			}
			for _, s := range order8 {
				order = append(order, s+8)
			}
		}
		r1Count := spec.BracketSize / 2
		for m := 1; m <= r1Count; m++ {
			s1 := order[(m-1)*2]
			s2 := order[(m-1)*2+1]
			var p1, p2 *int
			if _, ok := bySlot[s1]; ok {
				c := s1
				p1 = &c
			}
			if _, ok := bySlot[s2]; ok {
				c := s2
				p2 = &c
			}
			grid[1][m].Entrant1Slot = p1
			grid[1][m].Entrant2Slot = p2
			switch {
			case p1 != nil && p2 != nil:
				grid[1][m].Status = models.BracketMatchStatusOpen
			case p1 != nil || p2 != nil:
				w := p1
				if w == nil {
					w = p2
				}
				grid[1][m].Status = models.BracketMatchStatusBye
				grid[1][m].WinnerSlot = w
				if totalRounds >= 2 {
					nextM := (m + 1) / 2
					if m%2 == 1 {
						grid[2][nextM].Entrant1Slot = w
					} else {
						grid[2][nextM].Entrant2Slot = w
					}
				}
			default:
				grid[1][m].Status = models.BracketMatchStatusBye
			}
		}
	}

	out := make([]models.SportsTemplateMatch, 0, spec.BracketSize-1)
	for r := 1; r <= totalRounds; r++ {
		for m := 1; m < len(grid[r]); m++ {
			out = append(out, grid[r][m])
		}
	}
	return out
}

// SeedDemoSportsTemplate builds a complete realistic template for any of the 6 sports
// (including March Madness First Four play-in combo slots, CFB top-4 byes, NFL AFC/NFC #1 byes,
// NBA/NHL best-of-7 series, and MLB best-of-3/5/7 series) for preview, testing, and offseason setup.
func SeedDemoSportsTemplate(s *discordgo.Session, db *gorm.DB, sportKey string, seasonYear int) (*models.SportsBracketTemplate, error) {
	spec, ok := FindSportsBracketSpec(sportKey)
	if !ok {
		return nil, fmt.Errorf("unsupported sports bracket key: %s", sportKey)
	}
	now := time.Now().UTC()
	if seasonYear <= 0 {
		seasonYear = defaultSeasonYearForSport(spec.SportKey, now)
	}

	var entrants []models.SportsTemplateEntrant
	switch spec.SportKey {
	case "cbb":
		regions := []string{"East", "West", "South", "Midwest"}
		sampleTeams := map[string][]string{
			"East":    {"Duke", "Alabama", "Wisconsin", "Arizona", "Oregon", "BYU", "Saint Mary's", "Mississippi St", "Baylor", "Vanderbilt", "VCU", "Liberty", "Akron", "Montana", "Robert Morris", "American / Mount St. Mary's"},
			"West":    {"Florida", "St. John's", "Texas Tech", "Maryland", "Memphis", "Missouri", "Kansas", "UConn", "Oklahoma", "Arkansas", "Drake", "Colorado St", "Grand Canyon", "UNCW", "Omaha", "Norfolk St"},
			"South":   {"Auburn", "Michigan St", "Iowa St", "Texas A&M", "Michigan", "Ole Miss", "Marquette", "Louisville", "Creighton", "New Mexico", "Texas / Xavier", "UC San Diego", "Yale", "Lipscomb", "Bryant", "Alabama St / St. Francis"},
			"Midwest": {"Houston", "Tennessee", "Kentucky", "Purdue", "Clemson", "Illinois", "UCLA", "Gonzaga", "Georgia", "Utah St", "North Carolina / SDSU", "McNeese", "High Point", "Troy", "Wofford", "SIUE"},
		}
		slot := 1
		for _, reg := range regions {
			names := sampleTeams[reg]
			for i, nm := range names {
				e := models.SportsTemplateEntrant{
					SlotSeed:       slot,
					DisplaySeed:    i + 1,
					Region:         reg,
					Name:           nm,
					ShortName:      nm,
					ExternalTeamID: fmt.Sprintf("demo-cbb-%s-%d", strings.ToLower(reg), i+1),
				}
				if strings.Contains(nm, "/") {
					e.PlayInTeamIDs = []string{
						fmt.Sprintf("demo-cbb-%s-%d-a", strings.ToLower(reg), i+1),
						fmt.Sprintf("demo-cbb-%s-%d-b", strings.ToLower(reg), i+1),
					}
				}
				entrants = append(entrants, e)
				slot++
			}
		}
	case "cfb":
		teams := []string{"Oregon", "Georgia", "Boise State", "Arizona State", "Texas", "Penn State", "Notre Dame", "Ohio State", "Tennessee", "Indiana", "SMU", "Clemson"}
		for i, nm := range teams {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       i + 1,
				DisplaySeed:    i + 1,
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-cfb-%d", i+1),
			})
		}
	case "nfl":
		afc := []string{"Chiefs", "Bills", "Ravens", "Texans", "Chargers", "Steelers", "Broncos"}
		nfc := []string{"Lions", "Eagles", "Buccaneers", "Rams", "Vikings", "Commanders", "Packers"}
		for i, nm := range afc {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       i + 1,
				DisplaySeed:    i + 1,
				Region:         "AFC",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nfl-afc-%d", i+1),
			})
		}
		for i, nm := range nfc {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       8 + i + 1,
				DisplaySeed:    i + 1,
				Region:         "NFC",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nfl-nfc-%d", i+1),
			})
		}
	case "nba":
		east := []string{"Cavaliers", "Celtics", "Knicks", "Pacers", "Bucks", "Pistons", "Magic", "Heat"}
		west := []string{"Thunder", "Rockets", "Lakers", "Nuggets", "Clippers", "Timberwolves", "Warriors", "Grizzlies"}
		for i, nm := range east {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       i + 1,
				DisplaySeed:    i + 1,
				Region:         "East",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nba-e-%d", i+1),
			})
		}
		for i, nm := range west {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       8 + i + 1,
				DisplaySeed:    i + 1,
				Region:         "West",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nba-w-%d", i+1),
			})
		}
	case "nhl":
		east := []string{"Capitals", "Maple Leafs", "Hurricanes", "Panthers", "Lightning", "Devils", "Senators", "Canadiens"}
		west := []string{"Jets", "Golden Knights", "Stars", "Avalanche", "Kings", "Oilers", "Wild", "Blues"}
		for i, nm := range east {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       i + 1,
				DisplaySeed:    i + 1,
				Region:         "East",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nhl-e-%d", i+1),
			})
		}
		for i, nm := range west {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       8 + i + 1,
				DisplaySeed:    i + 1,
				Region:         "West",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-nhl-w-%d", i+1),
			})
		}
	case "mlb":
		al := []string{"Yankees", "Guardians", "Astros", "Orioles", "Royals", "Tigers"}
		nl := []string{"Dodgers", "Phillies", "Brewers", "Padres", "Braves", "Mets"}
		for i, nm := range al {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       i + 1,
				DisplaySeed:    i + 1,
				Region:         "AL",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-mlb-al-%d", i+1),
			})
		}
		for i, nm := range nl {
			entrants = append(entrants, models.SportsTemplateEntrant{
				SlotSeed:       8 + i + 1,
				DisplaySeed:    i + 1,
				Region:         "NL",
				Name:           nm,
				ShortName:      nm,
				ExternalTeamID: fmt.Sprintf("demo-mlb-nl-%d", i+1),
			})
		}
	}

	matches := buildTemplateMatchesFromEntrants(spec, entrants)
	locksAt := now.Add(7 * 24 * time.Hour)
	entRaw, _ := json.Marshal(entrants)
	matRaw, _ := json.Marshal(matches)

	tmpl := models.SportsBracketTemplate{
		TemplateKey:      fmt.Sprintf("%s-%d", spec.SportKey, seasonYear),
		SportKey:         spec.SportKey,
		SeasonYear:       seasonYear,
		Title:            fmt.Sprintf("%d %s", seasonYear, spec.DefaultTitle),
		Description:      spec.FormatSummary,
		Status:           models.BracketStatusOpen,
		BracketSize:      spec.BracketSize,
		TotalRounds:      spec.TotalRounds,
		HasRegions:       spec.HasRegions,
		ReseedDivisional: spec.ReseedDivisional,
		LocksAt:          &locksAt,
		EntrantsJSON:     string(entRaw),
		MatchesJSON:      string(matRaw),
		LastSyncedAt:     &now,
		SyncNotes:        fmt.Sprintf("Seeded %d entrants (preview/test template)", len(entrants)),
	}
	if err := upsertSportsTemplate(db, &tmpl); err != nil {
		return nil, err
	}
	if _, err := SyncTemplateToGuildBrackets(s, db, &tmpl); err != nil {
		log.Printf("bracketService: demo sync fan-out warning: %v", err)
	}
	return &tmpl, nil
}

// SyncSportsBracketFromESPN queries ESPN's postseason scoreboard and updates the matching
// SportsBracketTemplate, resolving First Four play-ins, series wins, round outcomes,
// and fanning out results across all linked guild brackets.
func SyncSportsBracketFromESPN(s *discordgo.Session, db *gorm.DB, sportKey string, seasonYear int) (*models.SportsBracketTemplate, error) {
	spec, ok := FindSportsBracketSpec(sportKey)
	if !ok {
		return nil, fmt.Errorf("unsupported sports bracket key: %s", sportKey)
	}
	now := time.Now().UTC()

	url := fmt.Sprintf("https://site.api.espn.com/apis/site/v2/sports/%s/%s/scoreboard?%s",
		spec.ESPNSport, spec.ESPNLeague, spec.ScoreboardQuery)
	resp, err := espnPostseasonFetch(url)
	if err != nil {
		return nil, fmt.Errorf("ESPN %s fetch failed: %w", spec.DisplayName, err)
	}
	if seasonYear <= 0 && resp.Season.Year > 0 {
		seasonYear = resp.Season.Year
	}
	if seasonYear <= 0 {
		seasonYear = defaultSeasonYearForSport(spec.SportKey, now)
	}
	filteredEvents := filterPostseasonEvents(spec, resp.Events)

	templateKey := fmt.Sprintf("%s-%d", spec.SportKey, seasonYear)
	sportsTemplateMu.Lock()
	var tmpl models.SportsBracketTemplate
	findErr := db.Where("template_key = ?", templateKey).First(&tmpl).Error
	exists := findErr == nil
	if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
		sportsTemplateMu.Unlock()
		return nil, findErr
	}

	if !exists {
		if len(filteredEvents) == 0 {
			sportsTemplateMu.Unlock()
			return nil, fmt.Errorf("ESPN currently lists 0 postseason %s events (use Seed Demo to preview offseason)", spec.DisplayName)
		}
		entrants, locksAt := buildInitialEntrantsFromESPNEvents(spec, filteredEvents)
		minReq := minEntrantsForSpec(spec)
		if len(entrants) < minReq {
			sportsTemplateMu.Unlock()
			return nil, fmt.Errorf("ESPN returned only %d seeded %s postseason teams (need %d) — field not yet full", len(entrants), spec.DisplayName, minReq)
		}
		matches := buildTemplateMatchesFromEntrants(spec, entrants)
		tmpl = models.SportsBracketTemplate{
			TemplateKey:      templateKey,
			SportKey:         spec.SportKey,
			SeasonYear:       seasonYear,
			Title:            fmt.Sprintf("%d %s", seasonYear, spec.DefaultTitle),
			Description:      spec.FormatSummary,
			Status:           models.BracketStatusOpen,
			BracketSize:      spec.BracketSize,
			TotalRounds:      spec.TotalRounds,
			HasRegions:       spec.HasRegions,
			ReseedDivisional: spec.ReseedDivisional,
			LocksAt:          locksAt,
		}
		applyESPNEventsToTemplate(spec, &entrants, &matches, filteredEvents, &tmpl.LocksAt)
		if tmpl.ReseedDivisional && applyTemplateNFLDivisionalReseed(entrants, matches) {
			applyESPNEventsToTemplate(spec, &entrants, &matches, filteredEvents, &tmpl.LocksAt)
		}
		if len(matches) > 0 && matches[len(matches)-1].WinnerSlot != nil {
			tmpl.Status = models.BracketStatusCompleted
		} else if tmpl.LocksAt != nil && !now.Before(*tmpl.LocksAt) {
			tmpl.Status = models.BracketStatusActive
		}
		entRaw, _ := json.Marshal(entrants)
		matRaw, _ := json.Marshal(matches)
		tmpl.EntrantsJSON = string(entRaw)
		tmpl.MatchesJSON = string(matRaw)
		tmpl.LastSyncedAt = &now
		tmpl.SyncNotes = fmt.Sprintf("Synced %d ESPN events (%d teams)", len(filteredEvents), len(entrants))
		if err := db.Create(&tmpl).Error; err != nil {
			sportsTemplateMu.Unlock()
			return nil, err
		}
	} else {
		var entrants []models.SportsTemplateEntrant
		var matches []models.SportsTemplateMatch
		_ = json.Unmarshal([]byte(tmpl.EntrantsJSON), &entrants)
		_ = json.Unmarshal([]byte(tmpl.MatchesJSON), &matches)
		updated := applyESPNEventsToTemplate(spec, &entrants, &matches, filteredEvents, &tmpl.LocksAt)
		if tmpl.ReseedDivisional && applyTemplateNFLDivisionalReseed(entrants, matches) {
			updated += applyESPNEventsToTemplate(spec, &entrants, &matches, filteredEvents, &tmpl.LocksAt)
		}
		if len(matches) > 0 && matches[len(matches)-1].WinnerSlot != nil {
			tmpl.Status = models.BracketStatusCompleted
		} else if tmpl.LocksAt != nil && !now.Before(*tmpl.LocksAt) {
			tmpl.Status = models.BracketStatusActive
		}
		entRaw, _ := json.Marshal(entrants)
		matRaw, _ := json.Marshal(matches)
		tmpl.EntrantsJSON = string(entRaw)
		tmpl.MatchesJSON = string(matRaw)
		tmpl.LastSyncedAt = &now
		tmpl.SyncNotes = fmt.Sprintf("Synced %d ESPN events (%d updates)", len(filteredEvents), updated)
		if err := db.Save(&tmpl).Error; err != nil {
			sportsTemplateMu.Unlock()
			return nil, err
		}
	}
	sportsTemplateMu.Unlock()

	if _, err := SyncTemplateToGuildBrackets(s, db, &tmpl); err != nil {
		log.Printf("bracketService: fan-out sync failed for %s: %v", tmpl.TemplateKey, err)
	}
	return &tmpl, nil
}

func inferRegionFromHeadline(spec SportsBracketSpec, headline string) string {
	lower := strings.ToLower(headline)
	if spec.HasRegions {
		switch {
		case strings.Contains(lower, "east"):
			return "East"
		case strings.Contains(lower, "west") && !strings.Contains(lower, "midwest"):
			return "West"
		case strings.Contains(lower, "south"):
			return "South"
		case strings.Contains(lower, "midwest"):
			return "Midwest"
		}
	}
	switch spec.SportKey {
	case "nfl":
		if strings.Contains(lower, "afc") {
			return "AFC"
		}
		if strings.Contains(lower, "nfc") {
			return "NFC"
		}
	case "nba", "nhl":
		if strings.Contains(lower, "east") {
			return "East"
		}
		if strings.Contains(lower, "west") {
			return "West"
		}
	case "mlb":
		if strings.Contains(lower, "al ") || strings.Contains(lower, "alds") || strings.Contains(lower, "alcs") || strings.Contains(lower, "american") {
			return "AL"
		}
		if strings.Contains(lower, "nl ") || strings.Contains(lower, "nlds") || strings.Contains(lower, "nlcs") || strings.Contains(lower, "national") {
			return "NL"
		}
	}
	return ""
}

func buildInitialEntrantsFromESPNEvents(spec SportsBracketSpec, events []espnPostseasonEvent) ([]models.SportsTemplateEntrant, *time.Time) {
	byKey := make(map[string]models.SportsTemplateEntrant)
	var earliest *time.Time

	regions4 := map[string]int{"East": 0, "West": 16, "South": 32, "Midwest": 48}
	fallbackOrder := make([]models.SportsTemplateEntrant, 0)
	isProLeague := spec.SportKey == "nfl" || spec.SportKey == "nba" || spec.SportKey == "nhl" || spec.SportKey == "mlb"

	for _, ev := range events {
		if len(ev.Competitions) == 0 {
			continue
		}
		comp := ev.Competitions[0]
		headline := ""
		if len(comp.Notes) > 0 {
			headline = comp.Notes[0].Headline
		}
		lowerHead := strings.ToLower(headline + " " + ev.Name + " " + ev.ShortName)
		isPlayIn := strings.Contains(lowerHead, "first four") || strings.Contains(lowerHead, "play-in")
		reg := inferRegionFromHeadline(spec, headline)

		if !isPlayIn {
			if t, err := parseESPNTime(ev.Date); err == nil {
				if earliest == nil || t.Before(*earliest) {
					utc := t.UTC()
					earliest = &utc
				}
			}
		}

		for _, c := range comp.Competitors {
			tid := strings.TrimSpace(c.Team.ID)
			name := strings.TrimSpace(c.Team.ShortDisplayName)
			if name == "" {
				name = strings.TrimSpace(c.Team.DisplayName)
			}
			upperName := strings.ToUpper(name)
			if tid == "" || tid == "0" || strings.HasPrefix(tid, "-") || name == "" || upperName == "TBD" || upperName == "TBA" {
				continue
			}
			seed := c.CuratedRank.Current
			if seed <= 0 || seed >= 99 {
				if !isProLeague {
					continue
				}
				seed = 0
			}
			slot := 0
			if spec.HasRegions && seed > 0 && seed <= 16 {
				if base, ok := regions4[reg]; ok {
					slot = base + seed
				}
			} else if !spec.HasRegions && seed > 0 && seed <= spec.BracketSize {
				if isProLeague {
					if reg == "AFC" || reg == "East" || reg == "AL" {
						slot = seed
					} else if reg == "NFC" || reg == "West" || reg == "NL" {
						slot = 8 + seed
					}
				} else {
					slot = seed
				}
			}

			ent := models.SportsTemplateEntrant{
				SlotSeed:       slot,
				DisplaySeed:    seed,
				Region:         reg,
				Name:           name,
				ShortName:      c.Team.Abbreviation,
				ExternalTeamID: tid,
				ImageURL:       c.Team.Logo,
			}
			if _, exists := byKey[tid]; !exists {
				byKey[tid] = ent
				fallbackOrder = append(fallbackOrder, ent)
			}
		}
	}

	// Merge First Four / Play-In teams that share a target slot into one combined entrant.
	merged := make([]models.SportsTemplateEntrant, 0, len(fallbackOrder))
	slotIdx := make(map[int]int)
	for _, e := range fallbackOrder {
		if e.SlotSeed > 0 {
			if existingIdx, ok := slotIdx[e.SlotSeed]; ok {
				existing := &merged[existingIdx]
				if len(existing.PlayInTeamIDs) == 0 {
					existing.PlayInTeamIDs = []string{existing.ExternalTeamID}
				}
				existing.PlayInTeamIDs = append(existing.PlayInTeamIDs, e.ExternalTeamID)
				if !strings.Contains(existing.Name, e.Name) {
					existing.Name = truncateStr(existing.Name+" / "+e.Name, 95)
				}
				continue
			}
			slotIdx[e.SlotSeed] = len(merged)
		}
		merged = append(merged, e)
	}

	sort.SliceStable(merged, func(i, j int) bool {
		si, sj := merged[i].SlotSeed, merged[j].SlotSeed
		if (si > 0) != (sj > 0) {
			return si > 0
		}
		if si != sj {
			return si < sj
		}
		if merged[i].DisplaySeed != merged[j].DisplaySeed {
			return merged[i].DisplaySeed < merged[j].DisplaySeed
		}
		return merged[i].ExternalTeamID < merged[j].ExternalTeamID
	})

	usedSlots := make(map[int]bool)
	nextSlot := 1
	out := make([]models.SportsTemplateEntrant, 0, spec.BracketSize)
	for _, e := range merged {
		if len(out) >= spec.BracketSize {
			break
		}
		if e.SlotSeed <= 0 || usedSlots[e.SlotSeed] {
			for usedSlots[nextSlot] {
				nextSlot++
			}
			if nextSlot > spec.BracketSize {
				continue
			}
			e.SlotSeed = nextSlot
			if e.DisplaySeed <= 0 {
				e.DisplaySeed = nextSlot
			}
		}
		usedSlots[e.SlotSeed] = true
		out = append(out, e)
	}
	return out, earliest
}

// applyESPNEventsToTemplate matches ESPN events onto template entrants & matches and returns update count.
func applyESPNEventsToTemplate(
	spec SportsBracketSpec,
	entrants *[]models.SportsTemplateEntrant,
	matches *[]models.SportsTemplateMatch,
	events []espnPostseasonEvent,
	locksAt **time.Time,
) int {
	updates := 0
	slotByTeamID := make(map[string]int, len(*entrants))
	entrantIdxBySlot := make(map[int]int, len(*entrants))
	for i, e := range *entrants {
		entrantIdxBySlot[e.SlotSeed] = i
		if e.ExternalTeamID != "" {
			slotByTeamID[e.ExternalTeamID] = e.SlotSeed
		}
		for _, pid := range e.PlayInTeamIDs {
			slotByTeamID[pid] = e.SlotSeed
		}
	}

	// Step A: Resolve completed First Four / Play-In games if applicable.
	for _, ev := range events {
		if len(ev.Competitions) == 0 {
			continue
		}
		comp := ev.Competitions[0]
		headline := ""
		if len(comp.Notes) > 0 {
			headline = strings.ToLower(comp.Notes[0].Headline)
		}
		if !strings.Contains(headline, "first four") && !strings.Contains(headline, "play-in") {
			continue
		}
		if !comp.Status.Type.Completed {
			continue
		}
		var winTeamID, winName, winAbbr, winLogo string
		var loseTeamID string
		for _, c := range comp.Competitors {
			nm := strings.TrimSpace(c.Team.ShortDisplayName)
			if nm == "" {
				nm = strings.TrimSpace(c.Team.DisplayName)
			}
			if c.Winner {
				winTeamID = c.Team.ID
				winName = nm
				winAbbr = c.Team.Abbreviation
				winLogo = c.Team.Logo
			} else {
				loseTeamID = c.Team.ID
			}
		}
		if winTeamID == "" {
			continue
		}
		slot, ok := slotByTeamID[winTeamID]
		if !ok && loseTeamID != "" {
			slot, ok = slotByTeamID[loseTeamID]
		}
		if ok {
			idx := entrantIdxBySlot[slot]
			if (*entrants)[idx].ExternalTeamID != winTeamID || (*entrants)[idx].Name != winName {
				(*entrants)[idx].ExternalTeamID = winTeamID
				(*entrants)[idx].Name = winName
				(*entrants)[idx].ShortName = winAbbr
				if winLogo != "" {
					(*entrants)[idx].ImageURL = winLogo
				}
				slotByTeamID[winTeamID] = slot
				updates++
			}
		}
	}

	// Step B: Match events onto active/pending template matches (chronological so series track the next upcoming game).
	sortedEvents := make([]espnPostseasonEvent, len(events))
	copy(sortedEvents, events)
	sort.SliceStable(sortedEvents, func(i, j int) bool {
		ti, errI := parseESPNTime(sortedEvents[i].Date)
		tj, errJ := parseESPNTime(sortedEvents[j].Date)
		if errI == nil && errJ == nil && !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return sortedEvents[i].ID < sortedEvents[j].ID
	})

	matchIdxByRoundNum := make(map[string]int, len(*matches))
	for i, m := range *matches {
		matchIdxByRoundNum[models.MatchKey(m.Round, m.MatchNumber)] = i
	}
	assignedPreGameByMatch := make(map[int]bool)

	for _, ev := range sortedEvents {
		if len(ev.Competitions) == 0 {
			continue
		}
		comp := ev.Competitions[0]
		if len(comp.Competitors) < 2 {
			continue
		}
		t1ID := comp.Competitors[0].Team.ID
		t2ID := comp.Competitors[1].Team.ID
		s1, ok1 := slotByTeamID[t1ID]
		s2, ok2 := slotByTeamID[t2ID]
		if !ok1 || !ok2 || s1 == s2 {
			continue
		}

		// Find earliest open/pending match pairing s1 and s2.
		for i := range *matches {
			m := &(*matches)[i]
			if m.Entrant1Slot == nil || m.Entrant2Slot == nil {
				continue
			}
			e1, e2 := *m.Entrant1Slot, *m.Entrant2Slot
			var compIdx1, compIdx2 int
			if e1 == s1 && e2 == s2 {
				compIdx1, compIdx2 = 0, 1
			} else if e1 == s2 && e2 == s1 {
				compIdx1, compIdx2 = 1, 0
			} else {
				continue
			}

			compHeadline := ""
			if len(comp.Notes) > 0 {
				compHeadline = strings.ToLower(comp.Notes[0].Headline)
			}
			isPlayInEvent := strings.Contains(compHeadline, "first four") || strings.Contains(compHeadline, "play-in")
			if evStart, err := parseESPNTime(ev.Date); err == nil {
				utc := evStart.UTC()
				m.StartsAt = &utc
				if !isPlayInEvent && m.Round == 1 && (*locksAt == nil || utc.Before(**locksAt)) {
					*locksAt = &utc
				}
			}
			isPreGame := strings.EqualFold(strings.TrimSpace(comp.Status.Type.State), "pre")
			if m.SeriesBestOf > 1 && isPreGame && !assignedPreGameByMatch[i] {
				if m.ExternalGameID != ev.ID {
					m.ExternalGameID = ev.ID
					updates++
				}
				assignedPreGameByMatch[i] = true
			} else if m.ExternalGameID == "" {
				m.ExternalGameID = ev.ID
				updates++
			}

			// Update series score if present (NBA/NHL/MLB).
			if comp.Series != nil && len(comp.Series.Competitors) >= 2 && m.SeriesBestOf > 1 {
				winsByTeam := make(map[string]int, 2)
				for _, sc := range comp.Series.Competitors {
					winsByTeam[sc.ID] = sc.Wins
				}
				w1 := winsByTeam[comp.Competitors[compIdx1].Team.ID]
				w2 := winsByTeam[comp.Competitors[compIdx2].Team.ID]
				if w1 != m.SeriesWins1 || w2 != m.SeriesWins2 {
					m.SeriesWins1 = w1
					m.SeriesWins2 = w2
					updates++
				}
				needed := (m.SeriesBestOf / 2) + 1
				if m.WinnerSlot == nil {
					if w1 >= needed {
						winSlot := e1
						advanceTemplateMatch(entrants, matches, matchIdxByRoundNum, m, winSlot, spec.ReseedDivisional)
						updates++
					} else if w2 >= needed {
						winSlot := e2
						advanceTemplateMatch(entrants, matches, matchIdxByRoundNum, m, winSlot, spec.ReseedDivisional)
						updates++
					}
				}
			} else if m.SeriesBestOf <= 1 && comp.Status.Type.Completed && m.WinnerSlot == nil {
				if comp.Competitors[compIdx1].Winner {
					winSlot := e1
					advanceTemplateMatch(entrants, matches, matchIdxByRoundNum, m, winSlot, spec.ReseedDivisional)
					updates++
				} else if comp.Competitors[compIdx2].Winner {
					winSlot := e2
					advanceTemplateMatch(entrants, matches, matchIdxByRoundNum, m, winSlot, spec.ReseedDivisional)
					updates++
				}
			}
			break
		}
	}
	return updates
}

func advanceTemplateMatch(
	entrants *[]models.SportsTemplateEntrant,
	matches *[]models.SportsTemplateMatch,
	matchIdxByRoundNum map[string]int,
	m *models.SportsTemplateMatch,
	winSlot int,
	reseedDivisional bool,
) {
	wCopy := winSlot
	m.WinnerSlot = &wCopy
	m.Status = models.BracketMatchStatusCompleted
	if entrants != nil {
		loseSlot := 0
		if m.Entrant1Slot != nil && *m.Entrant1Slot != winSlot {
			loseSlot = *m.Entrant1Slot
		} else if m.Entrant2Slot != nil && *m.Entrant2Slot != winSlot {
			loseSlot = *m.Entrant2Slot
		}
		if loseSlot > 0 {
			elim := m.Round
			for i := range *entrants {
				if (*entrants)[i].SlotSeed == loseSlot {
					(*entrants)[i].EliminatedRound = &elim
					break
				}
			}
		}
	}
	nextKey := models.MatchKey(m.Round+1, (m.MatchNumber+1)/2)
	if nextIdx, ok := matchIdxByRoundNum[nextKey]; ok {
		parent := &(*matches)[nextIdx]
		if m.MatchNumber%2 == 1 {
			parent.Entrant1Slot = &wCopy
		} else {
			parent.Entrant2Slot = &wCopy
		}
		if !(reseedDivisional && m.Round == 1) && parent.Entrant1Slot != nil && parent.Entrant2Slot != nil && parent.Status == models.BracketMatchStatusPending {
			parent.Status = models.BracketMatchStatusOpen
		}
	}
}

func applyTemplateNFLDivisionalReseed(entrants []models.SportsTemplateEntrant, matches []models.SportsTemplateMatch) bool {
	changed := false
	entBySlot := make(map[int]models.SportsTemplateEntrant, len(entrants))
	for _, e := range entrants {
		entBySlot[e.SlotSeed] = e
	}
	r1 := make(map[int]models.SportsTemplateMatch)
	r2 := make(map[int]int)
	for i, m := range matches {
		if m.Round == 1 {
			r1[m.MatchNumber] = m
		} else if m.Round == 2 {
			r2[m.MatchNumber] = i
		}
	}
	for confIdx := 0; confIdx < 2; confIdx++ {
		r1Start := confIdx*4 + 1
		r2Start := confIdx*2 + 1
		idxA, okA := r2[r2Start]
		idxB, okB := r2[r2Start+1]
		if !okA || !okB {
			continue
		}
		if matches[idxA].Status == models.BracketMatchStatusCompleted || matches[idxB].Status == models.BracketMatchStatusCompleted {
			continue
		}
		survivors := make([]int, 0, 4)
		allDone := true
		for mn := r1Start; mn < r1Start+4; mn++ {
			rm, ok := r1[mn]
			if !ok || (rm.Status != models.BracketMatchStatusCompleted && rm.Status != models.BracketMatchStatusBye) || rm.WinnerSlot == nil {
				allDone = false
				break
			}
			survivors = append(survivors, *rm.WinnerSlot)
		}
		if !allDone || len(survivors) != 4 {
			continue
		}
		sort.Slice(survivors, func(i, j int) bool {
			ei, ej := entBySlot[survivors[i]], entBySlot[survivors[j]]
			di, dj := ei.DisplaySeed, ej.DisplaySeed
			if di <= 0 {
				di = ei.SlotSeed
			}
			if dj <= 0 {
				dj = ej.SlotSeed
			}
			return di < dj
		})
		s0, s1, s2, s3 := survivors[0], survivors[1], survivors[2], survivors[3]
		if matches[idxA].Entrant1Slot == nil || *matches[idxA].Entrant1Slot != s0 ||
			matches[idxA].Entrant2Slot == nil || *matches[idxA].Entrant2Slot != s3 {
			matches[idxA].ExternalGameID = ""
			changed = true
		}
		if matches[idxB].Entrant1Slot == nil || *matches[idxB].Entrant1Slot != s1 ||
			matches[idxB].Entrant2Slot == nil || *matches[idxB].Entrant2Slot != s2 {
			matches[idxB].ExternalGameID = ""
			changed = true
		}
		matches[idxA].Entrant1Slot = &s0
		matches[idxA].Entrant2Slot = &s3
		matches[idxB].Entrant1Slot = &s1
		matches[idxB].Entrant2Slot = &s2
		if matches[idxA].Status == models.BracketMatchStatusPending {
			matches[idxA].Status = models.BracketMatchStatusOpen
		}
		if matches[idxB].Status == models.BracketMatchStatusPending {
			matches[idxB].Status = models.BracketMatchStatusOpen
		}
	}
	return changed
}

// BotAdminUpdateTemplateMatch updates series score, winner, or First Four resolved entrant name
// on a global SportsBracketTemplate and immediately fans out changes to all linked guild brackets.
func BotAdminUpdateTemplateMatch(
	s *discordgo.Session,
	db *gorm.DB,
	templateID uint,
	round int,
	matchNumber int,
	winnerSide int, // 0 = unset/auto from series, 1 = entrant1, 2 = entrant2
	seriesWins1 int,
	seriesWins2 int,
	resolvedSlot int,
	resolvedName string,
) (*models.SportsBracketTemplate, error) {
	sportsTemplateMu.Lock()
	var tmpl models.SportsBracketTemplate
	if err := db.First(&tmpl, templateID).Error; err != nil {
		sportsTemplateMu.Unlock()
		return nil, errors.New("sports bracket template not found")
	}

	var entrants []models.SportsTemplateEntrant
	var matches []models.SportsTemplateMatch
	_ = json.Unmarshal([]byte(tmpl.EntrantsJSON), &entrants)
	_ = json.Unmarshal([]byte(tmpl.MatchesJSON), &matches)

	if resolvedSlot > 0 && strings.TrimSpace(resolvedName) != "" {
		cleanName := truncateStr(resolvedName, 95)
		for i := range entrants {
			if entrants[i].SlotSeed == resolvedSlot {
				entrants[i].Name = cleanName
				entrants[i].ShortName = cleanName
				break
			}
		}
	}

	matchIdxByRoundNum := make(map[string]int, len(matches))
	for i, m := range matches {
		matchIdxByRoundNum[models.MatchKey(m.Round, m.MatchNumber)] = i
	}

	if round > 0 && matchNumber > 0 {
		idx, ok := matchIdxByRoundNum[models.MatchKey(round, matchNumber)]
		if !ok {
			sportsTemplateMu.Unlock()
			return nil, errors.New("matchup not found on template")
		}
		m := &matches[idx]
		if m.Entrant1Slot == nil || m.Entrant2Slot == nil {
			sportsTemplateMu.Unlock()
			return nil, errors.New("both entrants must be seeded before updating this matchup")
		}
		if m.SeriesBestOf > 1 {
			m.SeriesWins1 = seriesWins1
			m.SeriesWins2 = seriesWins2
			needed := (m.SeriesBestOf / 2) + 1
			if winnerSide == 0 {
				if seriesWins1 >= needed {
					winnerSide = 1
				} else if seriesWins2 >= needed {
					winnerSide = 2
				}
			}
		}
		if winnerSide == 1 && m.WinnerSlot == nil {
			advanceTemplateMatch(&entrants, &matches, matchIdxByRoundNum, m, *m.Entrant1Slot, tmpl.ReseedDivisional)
		} else if winnerSide == 2 && m.WinnerSlot == nil {
			advanceTemplateMatch(&entrants, &matches, matchIdxByRoundNum, m, *m.Entrant2Slot, tmpl.ReseedDivisional)
		}
	}

	if tmpl.ReseedDivisional {
		applyTemplateNFLDivisionalReseed(entrants, matches)
	}
	if len(matches) > 0 && matches[len(matches)-1].WinnerSlot != nil {
		tmpl.Status = models.BracketStatusCompleted
	} else {
		now := time.Now().UTC()
		if tmpl.LocksAt != nil && !now.Before(*tmpl.LocksAt) {
			tmpl.Status = models.BracketStatusActive
		}
	}

	entRaw, _ := json.Marshal(entrants)
	matRaw, _ := json.Marshal(matches)
	now := time.Now().UTC()
	tmpl.EntrantsJSON = string(entRaw)
	tmpl.MatchesJSON = string(matRaw)
	tmpl.LastSyncedAt = &now
	tmpl.SyncNotes = fmt.Sprintf("Updated R%dM%d via Bot Admin", round, matchNumber)

	if err := db.Save(&tmpl).Error; err != nil {
		sportsTemplateMu.Unlock()
		return nil, err
	}
	sportsTemplateMu.Unlock()
	if _, err := SyncTemplateToGuildBrackets(s, db, &tmpl); err != nil {
		log.Printf("bracketService: BotAdmin fan-out warning: %v", err)
	}
	return &tmpl, nil
}

// LaunchSportsBracketForGuild clones a global SportsBracketTemplate into a Pro guild's bracket workspace.
func LaunchSportsBracketForGuild(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	actorID string,
	actorName string,
	req LaunchSportsBracketRequest,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Official Sports Playoff Brackets require PerfectOdds Pro")
	}
	if req.ChallengeEntryFee < 0 || req.ChallengePrize < 0 {
		return nil, errors.New("Challenge entry fee and prize cannot be negative")
	}

	var tmpl models.SportsBracketTemplate
	if req.TemplateID > 0 {
		if err := db.First(&tmpl, req.TemplateID).Error; err != nil {
			return nil, errors.New("sports bracket template not found")
		}
	} else if strings.TrimSpace(req.SportKey) != "" {
		if err := db.Where("sport_key = ?", strings.ToLower(strings.TrimSpace(req.SportKey))).
			Order("season_year DESC, id DESC").First(&tmpl).Error; err != nil {
			return nil, errors.New("no synced bracket template found for that sport yet")
		}
	} else {
		return nil, errors.New("templateId or sportKey is required")
	}

	var tEntrants []models.SportsTemplateEntrant
	var tMatches []models.SportsTemplateMatch
	_ = json.Unmarshal([]byte(tmpl.EntrantsJSON), &tEntrants)
	_ = json.Unmarshal([]byte(tmpl.MatchesJSON), &tMatches)
	if len(tEntrants) < 4 || len(tMatches) == 0 {
		return nil, errors.New("sports template does not have a complete bracket field yet")
	}

	derivedElim := make(map[int]int)
	hasCompletedMatch := false
	minActiveRound := tmpl.TotalRounds
	for _, tm := range tMatches {
		if tm.Status == models.BracketMatchStatusCompleted && tm.WinnerSlot != nil {
			hasCompletedMatch = true
			if tm.Entrant1Slot != nil && *tm.Entrant1Slot != *tm.WinnerSlot {
				derivedElim[*tm.Entrant1Slot] = tm.Round
			} else if tm.Entrant2Slot != nil && *tm.Entrant2Slot != *tm.WinnerSlot {
				derivedElim[*tm.Entrant2Slot] = tm.Round
			}
		} else if tm.Status != models.BracketMatchStatusBye && tm.Round < minActiveRound {
			minActiveRound = tm.Round
		}
	}
	if minActiveRound < 1 {
		minActiveRound = 1
	}

	now := time.Now().UTC()
	alreadyLocked := (tmpl.LocksAt != nil && !now.Before(*tmpl.LocksAt)) || hasCompletedMatch

	title := truncateStr(req.Title, 115)
	if title == "" {
		title = truncateStr(tmpl.Title, 115)
	}
	channelID := strings.TrimSpace(req.ChannelID)
	if channelID == "" {
		channelID = guild.BetChannelID
	}

	initialStatus := models.BracketStatusOpen
	var lockAt *time.Time
	if alreadyLocked {
		initialStatus = models.BracketStatusActive
		lockAt = &now
	}

	tmplID := tmpl.ID
	bracket := models.Bracket{
		GuildID:            guild.GuildID,
		Title:              title,
		Description:        truncateStr(tmpl.Description, 500),
		Mode:               models.BracketModeSports,
		Status:             initialStatus,
		SeedMethod:         models.BracketSeedSports,
		BracketSize:        tmpl.BracketSize,
		TotalRounds:        tmpl.TotalRounds,
		CurrentRound:       minActiveRound,
		ChannelID:          channelID,
		CreatedByDiscordID: actorID,
		CreatedByName:      actorName,
		TiebreakMode:       models.BracketTiebreakHigherSeed,
		ChallengeEnabled:   true,
		ChallengeEntryFee:  math.Round(req.ChallengeEntryFee*10) / 10,
		ChallengePrize:     math.Round(req.ChallengePrize*10) / 10,
		ChallengeLockedAt:  lockAt,
		SportsTemplateID:   &tmplID,
		SportKey:           tmpl.SportKey,
		AutoLockAt:         tmpl.LocksAt,
		ReseedDivisional:   tmpl.ReseedDivisional,
		HasRegions:         tmpl.HasRegions,
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedGuild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ?", guild.GuildID).
			First(&lockedGuild).Error; err != nil {
			return err
		}
		var existingActive int64
		if err := tx.Model(&models.Bracket{}).
			Where("guild_id = ? AND sports_template_id = ? AND status IN ?",
				guild.GuildID, tmpl.ID, []string{models.BracketStatusOpen, models.BracketStatusActive}).
			Count(&existingActive).Error; err != nil {
			return err
		}
		if existingActive > 0 {
			return errors.New("your server already has an active bracket for this tournament")
		}

		if err := tx.Create(&bracket).Error; err != nil {
			return err
		}

		entrants := make([]models.BracketEntrant, 0, len(tEntrants))
		for _, te := range tEntrants {
			elim := te.EliminatedRound
			if elim == nil {
				if r, ok := derivedElim[te.SlotSeed]; ok {
					rc := r
					elim = &rc
				}
			}
			entrants = append(entrants, models.BracketEntrant{
				BracketID:       bracket.ID,
				Seed:            te.SlotSeed,
				Name:            truncateStr(te.Name, 98),
				ImageURL:        te.ImageURL,
				ExternalTeamID:  te.ExternalTeamID,
				Region:          te.Region,
				ConferenceSeed:  te.DisplaySeed,
				EliminatedRound: elim,
			})
		}
		if err := tx.Create(&entrants).Error; err != nil {
			return err
		}

		slotToEntrantID := make(map[int]uint, len(entrants))
		for _, e := range entrants {
			slotToEntrantID[e.Seed] = e.ID
		}

		matches := make([]models.BracketMatch, 0, len(tMatches))
		for _, tm := range tMatches {
			var e1Ptr, e2Ptr, winPtr *uint
			if tm.Entrant1Slot != nil {
				if id := slotToEntrantID[*tm.Entrant1Slot]; id > 0 {
					v := id
					e1Ptr = &v
				}
			}
			if tm.Entrant2Slot != nil {
				if id := slotToEntrantID[*tm.Entrant2Slot]; id > 0 {
					v := id
					e2Ptr = &v
				}
			}
			if tm.WinnerSlot != nil {
				if id := slotToEntrantID[*tm.WinnerSlot]; id > 0 {
					v := id
					winPtr = &v
				}
			}
			st := tm.Status
			if !alreadyLocked && st == models.BracketMatchStatusOpen {
				st = models.BracketMatchStatusPending
			}
			matches = append(matches, models.BracketMatch{
				BracketID:      bracket.ID,
				Round:          tm.Round,
				MatchNumber:    tm.MatchNumber,
				Entrant1ID:     e1Ptr,
				Entrant2ID:     e2Ptr,
				WinnerID:       winPtr,
				Status:         st,
				Region:         tm.Region,
				SeriesBestOf:   tm.SeriesBestOf,
				SeriesWins1:    tm.SeriesWins1,
				SeriesWins2:    tm.SeriesWins2,
				ExternalGameID: tm.ExternalGameID,
			})
		}
		if err := tx.Create(&matches).Error; err != nil {
			return err
		}

		if bracket.WinnerEntrantID == nil && len(matches) > 0 && matches[len(matches)-1].WinnerID != nil {
			bracket.WinnerEntrantID = matches[len(matches)-1].WinnerID
			bracket.Status = models.BracketStatusCompleted
			bracket.CompletedAt = &now
			_ = tx.Save(&bracket).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s != nil && channelID != "" {
		lockTxt := "Open now until Round 1 starts"
		if tmpl.LocksAt != nil {
			lockTxt = fmt.Sprintf("Picks auto-lock <t:%d:R> (<t:%d:f>)", tmpl.LocksAt.Unix(), tmpl.LocksAt.Unix())
		}
		prizeTxt := common.FormatCurrency(guild, bracket.ChallengePrize)
		if bracket.ChallengeEntryFee > 0 {
			prizeTxt += fmt.Sprintf(" (Entry: %s)", common.FormatCurrency(guild, bracket.ChallengeEntryFee))
		}
		embed := &discordgo.MessageEmbed{
			Title:       fmt.Sprintf("🏆 %s", bracket.Title),
			Description: fmt.Sprintf("%s\n\nFill out your Bracket Challenge in the **Brackets** tab of the Web Portal / Discord Activity!\n• **Lock:** %s\n• **Challenge Prize:** %s", bracket.Description, lockTxt, prizeTxt),
			Color:       0xFF7346,
			Footer:      &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("Started by %s · /bracket", actorName)},
		}
		loc := i18n.GuildLocale(guild)
		_, _ = s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: bracketPortalButtons(loc, guild.GuildID, bracket.ID),
		})
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
}

// SyncTemplateToGuildBrackets pushes template updates (resolved play-ins, auto-lock, series wins,
// and finished match winners) into all active/open guild brackets linked to tmpl.ID.
func SyncTemplateToGuildBrackets(s *discordgo.Session, db *gorm.DB, tmpl *models.SportsBracketTemplate) (int, error) {
	if db == nil || tmpl == nil {
		return 0, nil
	}
	var tEntrants []models.SportsTemplateEntrant
	var tMatches []models.SportsTemplateMatch
	_ = json.Unmarshal([]byte(tmpl.EntrantsJSON), &tEntrants)
	_ = json.Unmarshal([]byte(tmpl.MatchesJSON), &tMatches)

	var guildBrackets []models.Bracket
	if err := db.Where("sports_template_id = ? AND status IN ?",
		tmpl.ID, []string{models.BracketStatusOpen, models.BracketStatusActive}).
		Find(&guildBrackets).Error; err != nil {
		return 0, err
	}
	if len(guildBrackets) == 0 {
		return 0, nil
	}

	now := time.Now().UTC()
	hasAnyWinner := false
	for _, tm := range tMatches {
		if tm.WinnerSlot != nil && tm.Status == models.BracketMatchStatusCompleted {
			hasAnyWinner = true
			break
		}
	}
	shouldBeActive := (tmpl.LocksAt != nil && !now.Before(*tmpl.LocksAt)) || hasAnyWinner

	tEntrantBySlot := make(map[int]models.SportsTemplateEntrant, len(tEntrants))
	for _, te := range tEntrants {
		tEntrantBySlot[te.SlotSeed] = te
	}

	syncedCount := 0
	for _, gb := range guildBrackets {
		var guild models.Guild
		if err := db.Where("guild_id = ?", gb.GuildID).First(&guild).Error; err != nil {
			continue
		}

		// Sync AutoLockAt & resolved play-in names/logos on entrants.
		if tmpl.LocksAt != nil && (gb.AutoLockAt == nil || !gb.AutoLockAt.Equal(*tmpl.LocksAt)) {
			_ = db.Model(&gb).Update("auto_lock_at", tmpl.LocksAt).Error
		}
		var gEntrants []models.BracketEntrant
		db.Where("bracket_id = ?", gb.ID).Find(&gEntrants)
		slotToEntrant := make(map[int]models.BracketEntrant, len(gEntrants))
		for _, ge := range gEntrants {
			if te, ok := tEntrantBySlot[ge.Seed]; ok {
				updates := map[string]any{}
				cleanName := truncateStr(te.Name, 98)
				if cleanName != "" && ge.Name != cleanName {
					updates["name"] = cleanName
					ge.Name = cleanName
				}
				if te.ExternalTeamID != "" && ge.ExternalTeamID != te.ExternalTeamID {
					updates["external_team_id"] = te.ExternalTeamID
					ge.ExternalTeamID = te.ExternalTeamID
				}
				if te.ImageURL != "" && ge.ImageURL != te.ImageURL {
					updates["image_url"] = te.ImageURL
					ge.ImageURL = te.ImageURL
				}
				if len(updates) > 0 {
					_ = db.Model(&ge).Updates(updates).Error
				}
			}
			slotToEntrant[ge.Seed] = ge
		}

		if shouldBeActive && gb.Status == models.BracketStatusOpen {
			if _, err := StartBracketRound1(s, db, &guild, gb.ID); err == nil {
				gb.Status = models.BracketStatusActive
			}
		}

		// Sync series scores + advance finished rounds in chronological round order.
		sort.SliceStable(tMatches, func(i, j int) bool {
			if tMatches[i].Round != tMatches[j].Round {
				return tMatches[i].Round < tMatches[j].Round
			}
			return tMatches[i].MatchNumber < tMatches[j].MatchNumber
		})
		for _, tm := range tMatches {
			var gm models.BracketMatch
			if err := db.Where("bracket_id = ? AND round = ? AND match_number = ?", gb.ID, tm.Round, tm.MatchNumber).
				First(&gm).Error; err != nil {
				continue
			}

			if tm.ExternalGameID != "" && gm.ExternalGameID != tm.ExternalGameID {
				matchUpdates := map[string]any{"external_game_id": tm.ExternalGameID}
				if gm.SeriesBestOf > 1 && gm.ExternalGameID != "" {
					matchUpdates["bet_id"] = nil
					matchUpdates["spread_bet_id"] = nil
					gm.BetID = nil
					gm.SpreadBetID = nil
				}
				_ = db.Model(&gm).Updates(matchUpdates).Error
				gm.ExternalGameID = tm.ExternalGameID
			}

			if tm.SeriesBestOf > 1 && (gm.SeriesWins1 != tm.SeriesWins1 || gm.SeriesWins2 != tm.SeriesWins2) {
				_ = db.Model(&gm).Updates(map[string]any{
					"series_wins1": tm.SeriesWins1,
					"series_wins2": tm.SeriesWins2,
				}).Error
			}

			if tm.WinnerSlot != nil && tm.Status == models.BracketMatchStatusCompleted && gm.Status != models.BracketMatchStatusCompleted && gm.Status != models.BracketMatchStatusBye {
				winEnt, ok := slotToEntrant[*tm.WinnerSlot]
				if !ok || winEnt.ID == 0 {
					continue
				}
				if gb.Status == models.BracketStatusOpen {
					if _, err := StartBracketRound1(s, db, &guild, gb.ID); err == nil {
						gb.Status = models.BracketStatusActive
					}
				}
				// Re-fetch match to ensure latest entrants are populated from earlier round or reseed.
				_ = db.First(&gm, gm.ID).Error
				if gm.Entrant1ID != nil && gm.Entrant2ID != nil {
					if _, err := AdvanceMatchWinner(s, db, &guild, gb.ID, gm.ID, winEnt.ID, "", "ESPN Auto-Sync"); err != nil {
						log.Printf("bracketService: failed advancing guild %s match %d: %v", gb.GuildID, gm.ID, err)
					}
				}
			}
		}
		syncedCount++
	}
	return syncedCount, nil
}

// CheckAutoLockSportsBrackets runs on the 1-minute ticker and auto-starts open sports brackets
// whose AutoLockAt timestamp has arrived (locking Bracket Challenge picks right at tipoff/kickoff).
func CheckAutoLockSportsBrackets(s *discordgo.Session, db *gorm.DB) {
	if db == nil {
		return
	}
	now := time.Now().UTC()
	var openSports []models.Bracket
	if err := db.Where("mode = ? AND status = ? AND auto_lock_at IS NOT NULL AND auto_lock_at <= ?",
		models.BracketModeSports, models.BracketStatusOpen, now).Find(&openSports).Error; err != nil {
		return
	}
	for _, b := range openSports {
		var guild models.Guild
		if err := db.Where("guild_id = ?", b.GuildID).First(&guild).Error; err != nil {
			continue
		}
		if _, err := StartBracketRound1(s, db, &guild, b.ID); err != nil {
			log.Printf("bracketService: auto-lock sports bracket %d failed: %v", b.ID, err)
		}
	}
}

// SyncActiveSportsBrackets runs on the 5-minute ticker and only queries ESPN for sports that
// currently have open/active guild brackets linked to a template.
func SyncActiveSportsBrackets(s *discordgo.Session, db *gorm.DB) {
	if db == nil {
		return
	}
	sportsSyncMu.Lock()
	defer sportsSyncMu.Unlock()

	type activeRow struct {
		SportKey   string
		SeasonYear int
	}
	var rows []activeRow
	if err := db.Table("brackets").
		Select("DISTINCT sports_bracket_templates.sport_key, sports_bracket_templates.season_year").
		Joins("JOIN sports_bracket_templates ON sports_bracket_templates.id = brackets.sports_template_id").
		Where("brackets.mode = ? AND brackets.status IN ?",
			models.BracketModeSports, []string{models.BracketStatusOpen, models.BracketStatusActive}).
		Scan(&rows).Error; err != nil {
		return
	}
	for _, row := range rows {
		if _, err := SyncSportsBracketFromESPN(s, db, row.SportKey, row.SeasonYear); err != nil {
			log.Printf("bracketService: periodic ESPN sync (%s %d) note: %v", row.SportKey, row.SeasonYear, err)
		}
	}
}

// DiscoverUpcomingSportsBrackets sweeps all supported ESPN postseason scoreboards (with a 15-min
// cache cooldown unless force=true, or 30s when 0 templates exist yet) so newly announced playoff fields
// like CFP appear automatically in New Bracket -> Official Sports without manual Bot Admin intervention.
// Unexpected ESPN fetch or persistence errors are returned for caller visibility; expected offseason
// messages ("0 postseason" / "field not yet full") are omitted.
func DiscoverUpcomingSportsBrackets(s *discordgo.Session, db *gorm.DB, force bool) []string {
	if db == nil {
		return nil
	}
	sportsDiscoveryMu.Lock()
	defer sportsDiscoveryMu.Unlock()

	var existingCount int64
	db.Model(&models.SportsBracketTemplate{}).Count(&existingCount)
	cooldown := 15 * time.Minute
	if existingCount == 0 {
		cooldown = 30 * time.Second
	}
	if !force && !lastSportsDiscoveryAt.IsZero() && time.Since(lastSportsDiscoveryAt) < cooldown {
		return nil
	}

	specs := SupportedSportsBracketSpecs()
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var syncErrors []string
	for _, spec := range specs {
		wg.Add(1)
		go func(sp SportsBracketSpec) {
			defer wg.Done()
			tmpl, err := SyncSportsBracketFromESPN(s, db, sp.SportKey, 0)
			if err != nil {
				log.Printf("bracketService: discovery %s: %v", sp.SportKey, err)
				msg := err.Error()
				if !strings.Contains(msg, "0 postseason") && !strings.Contains(msg, "field not yet full") {
					errMu.Lock()
					syncErrors = append(syncErrors, msg)
					errMu.Unlock()
				}
				return
			}
			if tmpl != nil {
				log.Printf("bracketService: discovery synced %s (%s)", tmpl.Title, tmpl.SyncNotes)
			}
		}(spec)
	}
	wg.Wait()
	lastSportsDiscoveryAt = time.Now().UTC()
	sort.Strings(syncErrors)
	return syncErrors
}
