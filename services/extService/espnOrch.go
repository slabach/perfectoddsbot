package extService

import (
	"encoding/json"
	"errors"
	"fmt"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	espnScoreboardCacheTTL     = 25 * time.Second
	espnDateScoreboardCacheTTL = 60 * time.Second
	espnTeamsCacheTTL          = 24 * time.Hour
)

type espnEventsCacheEntry struct {
	events    []external.ESPN_Event
	fetchedAt time.Time
}

type espnTeamsCacheEntry struct {
	teams     []SportTeamOption
	fetchedAt time.Time
}

var (
	espnScoreboardCacheMu sync.RWMutex
	espnScoreboardCache   = make(map[string]espnEventsCacheEntry)
	espnScoreboardFetchMu sync.Map // map[string]*sync.Mutex

	espnTeamsCacheMu sync.RWMutex
	espnTeamsCache   = make(map[string]espnTeamsCacheEntry)
	espnTeamsFetchMu sync.Map // map[string]*sync.Mutex
)

func lockESPNKey(m *sync.Map, key string) func() {
	raw, _ := m.LoadOrStore(key, &sync.Mutex{})
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func parseESPNAmericanOdds(raw string) int {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "OFF") {
		return 0
	}
	if strings.EqualFold(s, "EVEN") || strings.EqualFold(s, "EV") {
		return 100
	}
	v, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
	if err != nil {
		return 0
	}
	return v
}

func firstNonEmptyOdds(primary, fallback string) int {
	if v := parseESPNAmericanOdds(primary); v != 0 {
		return v
	}
	return parseESPNAmericanOdds(fallback)
}

// NormalizeESPNLines copies athlete odds (used by ESPN MMA/UFC) into HomeTeamOdds / AwayTeamOdds
// when team odds are absent so downstream PickESPNLine and bet builders work uniformly.
func NormalizeESPNLines(lines external.ESPN_Lines) external.ESPN_Lines {
	for idx := range lines.Items {
		line := &lines.Items[idx]
		if line.HomeTeamOdds.MoneyLine == 0 && line.HomeAthleteOdds.MoneyLine != 0 {
			line.HomeTeamOdds.MoneyLine = line.HomeAthleteOdds.MoneyLine
			line.HomeTeamOdds.Favorite = line.HomeAthleteOdds.Favorite
			line.HomeTeamOdds.Underdog = line.HomeAthleteOdds.Underdog
		}
		if line.AwayTeamOdds.MoneyLine == 0 && line.AwayAthleteOdds.MoneyLine != 0 {
			line.AwayTeamOdds.MoneyLine = line.AwayAthleteOdds.MoneyLine
			line.AwayTeamOdds.Favorite = line.AwayAthleteOdds.Favorite
			line.AwayTeamOdds.Underdog = line.AwayAthleteOdds.Underdog
		}
		if line.HomeTeamOdds.Team.Ref == "" && line.HomeAthleteOdds.Athlete.Ref != "" {
			line.HomeTeamOdds.Team.Ref = line.HomeAthleteOdds.Athlete.Ref
		}
		if line.AwayTeamOdds.Team.Ref == "" && line.AwayAthleteOdds.Athlete.Ref != "" {
			line.AwayTeamOdds.Team.Ref = line.AwayAthleteOdds.Athlete.Ref
		}
		if line.HomeTeamOdds.MoneyLine == 0 {
			line.HomeTeamOdds.MoneyLine = firstNonEmptyOdds(line.HomeTeamOdds.Current.MoneyLine.American, line.HomeTeamOdds.Close.MoneyLine.American)
			if line.HomeTeamOdds.MoneyLine == 0 {
				line.HomeTeamOdds.MoneyLine = firstNonEmptyOdds(line.HomeAthleteOdds.Current.MoneyLine.American, line.HomeAthleteOdds.Close.MoneyLine.American)
			}
		}
		if line.AwayTeamOdds.MoneyLine == 0 {
			line.AwayTeamOdds.MoneyLine = firstNonEmptyOdds(line.AwayTeamOdds.Current.MoneyLine.American, line.AwayTeamOdds.Close.MoneyLine.American)
			if line.AwayTeamOdds.MoneyLine == 0 {
				line.AwayTeamOdds.MoneyLine = firstNonEmptyOdds(line.AwayAthleteOdds.Current.MoneyLine.American, line.AwayAthleteOdds.Close.MoneyLine.American)
			}
		}
	}
	return lines
}

// ESPNLinesFromScoreboardOdds converts the odds slice embedded directly in an
// ESPN scoreboard event into the ESPN_Lines shape consumed by PickESPNLine and
// sports bet builders, avoiding redundant per-event calls to sports.core.api.espn.com.
func ESPNLinesFromScoreboardOdds(odds []external.ESPN_Odds) external.ESPN_Lines {
	if len(odds) == 0 {
		return external.ESPN_Lines{}
	}

	items := make([]external.ESPN_Line, 0, len(odds))
	for _, o := range odds {
		var line external.ESPN_Line
		line.Provider.ID = o.Provider.ID
		line.Provider.Name = o.Provider.Name
		line.Provider.Priority = o.Provider.Priority
		line.Details = o.Details
		line.OverUnder = o.OverUnder
		line.Spread = o.Spread

		line.HomeTeamOdds.Favorite = o.HomeTeamOdds.Favorite || o.HomeAthleteOdds.Favorite
		line.HomeTeamOdds.Underdog = o.HomeTeamOdds.Underdog || o.HomeAthleteOdds.Underdog
		line.AwayTeamOdds.Favorite = o.AwayTeamOdds.Favorite || o.AwayAthleteOdds.Favorite
		line.AwayTeamOdds.Underdog = o.AwayTeamOdds.Underdog || o.AwayAthleteOdds.Underdog

		if id := strings.TrimSpace(o.HomeTeamOdds.Team.ID); id != "" {
			line.HomeTeamOdds.Team.Ref = "/teams/" + id
		} else if id := strings.TrimSpace(o.HomeAthleteOdds.Athlete.ID); id != "" {
			line.HomeTeamOdds.Team.Ref = "/athletes/" + id
			line.HomeTeamOdds.Athlete.Ref = "/athletes/" + id
		}
		if id := strings.TrimSpace(o.AwayTeamOdds.Team.ID); id != "" {
			line.AwayTeamOdds.Team.Ref = "/teams/" + id
		} else if id := strings.TrimSpace(o.AwayAthleteOdds.Athlete.ID); id != "" {
			line.AwayTeamOdds.Team.Ref = "/athletes/" + id
			line.AwayTeamOdds.Athlete.Ref = "/athletes/" + id
		}

		homeML := o.HomeTeamOdds.MoneyLine
		if homeML == 0 {
			homeML = o.HomeAthleteOdds.MoneyLine
		}
		if homeML == 0 {
			homeML = firstNonEmptyOdds(o.Moneyline.Home.Close.Odds, o.Moneyline.Home.Open.Odds)
		}
		awayML := o.AwayTeamOdds.MoneyLine
		if awayML == 0 {
			awayML = o.AwayAthleteOdds.MoneyLine
		}
		if awayML == 0 {
			awayML = firstNonEmptyOdds(o.Moneyline.Away.Close.Odds, o.Moneyline.Away.Open.Odds)
		}
		line.HomeTeamOdds.MoneyLine = homeML
		line.AwayTeamOdds.MoneyLine = awayML

		homeSpreadOdds := o.HomeTeamOdds.SpreadOdds
		if homeSpreadOdds == 0 {
			if v := firstNonEmptyOdds(o.PointSpread.Home.Close.Odds, o.PointSpread.Home.Open.Odds); v != 0 {
				homeSpreadOdds = float64(v)
			}
		}
		awaySpreadOdds := o.AwayTeamOdds.SpreadOdds
		if awaySpreadOdds == 0 {
			if v := firstNonEmptyOdds(o.PointSpread.Away.Close.Odds, o.PointSpread.Away.Open.Odds); v != 0 {
				awaySpreadOdds = float64(v)
			}
		}
		line.HomeTeamOdds.SpreadOdds = homeSpreadOdds
		line.AwayTeamOdds.SpreadOdds = awaySpreadOdds

		items = append(items, line)
	}

	return external.ESPN_Lines{
		Count:     len(items),
		PageIndex: 1,
		PageSize:  len(items),
		PageCount: 1,
		Items:     items,
	}
}

func fetchESPNScoreboardEvents(sportKey, dateYYYYMMDD string, ttl time.Duration) ([]external.ESPN_Event, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" {
		return nil, fmt.Errorf("unsupported ESPN sport: %s", sportKey)
	}

	cacheKey := cfg.Key + ":" + strings.TrimSpace(dateYYYYMMDD)
	now := time.Now()

	espnScoreboardCacheMu.RLock()
	if entry, found := espnScoreboardCache[cacheKey]; found && now.Sub(entry.fetchedAt) < ttl {
		cached := make([]external.ESPN_Event, len(entry.events))
		copy(cached, entry.events)
		espnScoreboardCacheMu.RUnlock()
		return cached, nil
	}
	espnScoreboardCacheMu.RUnlock()

	unlock := lockESPNKey(&espnScoreboardFetchMu, cacheKey)
	defer unlock()

	now = time.Now()
	espnScoreboardCacheMu.RLock()
	if entry, found := espnScoreboardCache[cacheKey]; found && now.Sub(entry.fetchedAt) < ttl {
		cached := make([]external.ESPN_Event, len(entry.events))
		copy(cached, entry.events)
		espnScoreboardCacheMu.RUnlock()
		return cached, nil
	}
	espnScoreboardCacheMu.RUnlock()

	scoreboardResp, err := common.ESPNWrapper(cfg.ScoreboardURL(dateYYYYMMDD, false))
	if err != nil {
		return []external.ESPN_Event{}, err
	}
	defer scoreboardResp.Body.Close()

	var scoreboard external.ESPN_Scoreboard
	if err := json.NewDecoder(scoreboardResp.Body).Decode(&scoreboard); err != nil {
		return []external.ESPN_Event{}, err
	}

	espnScoreboardCacheMu.Lock()
	copied := make([]external.ESPN_Event, len(scoreboard.Events))
	copy(copied, scoreboard.Events)
	espnScoreboardCache[cacheKey] = espnEventsCacheEntry{
		events:    copied,
		fetchedAt: time.Now(),
	}
	espnScoreboardCacheMu.Unlock()

	return scoreboard.Events, nil
}

// GetESPNGames returns the current scoreboard events for an ESPN-backed sport.
// Daily-slate sports (NBA, MLB, NHL, CBB) explicitly query today in America/New_York
// so morning lookups never get stuck on yesterday's completed slate.
func GetESPNGames(sportKey string) ([]external.ESPN_Event, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" {
		return nil, fmt.Errorf("unsupported ESPN sport: %s", sportKey)
	}
	dateStr := ""
	if cfg.IsDaily {
		dateStr = EasternDateString(time.Now())
	}
	return fetchESPNScoreboardEvents(cfg.Key, dateStr, espnScoreboardCacheTTL)
}

// GetESPNGamesByDate returns scoreboard events for a specific YYYYMMDD date (used by CheckGameEnd and tomorrow fallback).
func GetESPNGamesByDate(sportKey, dateYYYYMMDD string) ([]external.ESPN_Event, error) {
	return fetchESPNScoreboardEvents(sportKey, dateYYYYMMDD, espnDateScoreboardCacheTTL)
}

// GetESPNGame locates a single event by ID on the current scoreboard (and tomorrow's ET slate for daily sports).
func GetESPNGame(sportKey, eventID string) (external.ESPN_Event, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" {
		return external.ESPN_Event{}, fmt.Errorf("unsupported ESPN sport: %s", sportKey)
	}
	events, err := GetESPNGames(cfg.Key)
	if err != nil {
		return external.ESPN_Event{}, err
	}
	for _, ev := range events {
		if ev.ID == eventID {
			return ev, nil
		}
	}
	if cfg.IsDaily {
		tomorrow := EasternDateString(time.Now().AddDate(0, 0, 1))
		if tomorrowEvents, tErr := GetESPNGamesByDate(cfg.Key, tomorrow); tErr == nil {
			for _, ev := range tomorrowEvents {
				if ev.ID == eventID {
					return ev, nil
				}
			}
		}
	}
	return external.ESPN_Event{}, errors.New("unable to find game")
}

// GetESPNEventSummary fetches a single event via ESPN's summary endpoint as a fallback
// when an unresolved bet has rolled off the current day's scoreboard.
func GetESPNEventSummary(sportKey, eventID string) (external.ESPN_Event, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" {
		return external.ESPN_Event{}, fmt.Errorf("unsupported ESPN sport: %s", sportKey)
	}

	resp, err := common.ESPNWrapper(cfg.SummaryURL(eventID))
	if err != nil {
		return external.ESPN_Event{}, err
	}
	defer resp.Body.Close()

	var summary external.ESPN_SummaryResponse
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		return external.ESPN_Event{}, err
	}
	if len(summary.Header.Competitions) == 0 {
		return external.ESPN_Event{}, errors.New("summary returned no competition data")
	}

	ev := external.ESPN_Event{
		ID:           summary.Header.ID,
		Competitions: summary.Header.Competitions,
	}
	if ev.ID == "" {
		ev.ID = eventID
	}
	ev.Status = summary.Header.Competitions[0].Status
	ev.Date = summary.Header.Competitions[0].Date
	return ev, nil
}

func getESPNLinesFromScoreboard(sportKey, eventID, compID string) (external.ESPN_Lines, bool) {
	event, err := GetESPNGame(sportKey, eventID)
	if err != nil || len(event.Competitions) == 0 {
		return external.ESPN_Lines{}, false
	}
	for _, comp := range event.Competitions {
		if compID != "" && comp.ID != compID {
			continue
		}
		lines := ESPNLinesFromScoreboardOdds(comp.Odds)
		if len(lines.Items) > 0 {
			return lines, true
		}
		if compID == "" {
			break
		}
	}
	return external.ESPN_Lines{}, false
}

// GetESPNLines fetches betting lines for an ESPN event/competition, preferring embedded
// scoreboard odds and falling back to sports.core.api.espn.com.
func GetESPNLines(sportKey, eventID, compID string) (external.ESPN_Lines, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" {
		return external.ESPN_Lines{}, fmt.Errorf("unsupported ESPN sport: %s", sportKey)
	}

	if embedded, ok := getESPNLinesFromScoreboard(cfg.Key, eventID, compID); ok {
		return embedded, nil
	}

	linesResp, err := common.ESPNWrapper(cfg.CoreOddsURL(eventID, compID))
	if err != nil {
		return external.ESPN_Lines{}, err
	}
	defer linesResp.Body.Close()

	var bettingLines external.ESPN_Lines
	if err := json.NewDecoder(linesResp.Body).Decode(&bettingLines); err != nil {
		return external.ESPN_Lines{}, fmt.Errorf("error parsing json err: %v", err)
	}
	bettingLines = NormalizeESPNLines(bettingLines)
	if len(bettingLines.Items) > 0 {
		return bettingLines, nil
	}

	return external.ESPN_Lines{}, errors.New("bet not found")
}

// GetESPNTeams returns the cached team roster for an ESPN team sport (nfl, nba, mlb, nhl).
func GetESPNTeams(sportKey string) ([]SportTeamOption, error) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" || cfg.IsCombat {
		return nil, fmt.Errorf("team list not supported for sport: %s", sportKey)
	}

	now := time.Now()
	espnTeamsCacheMu.RLock()
	if entry, found := espnTeamsCache[cfg.Key]; found && len(entry.teams) > 0 && now.Sub(entry.fetchedAt) < espnTeamsCacheTTL {
		out := make([]SportTeamOption, len(entry.teams))
		copy(out, entry.teams)
		espnTeamsCacheMu.RUnlock()
		return out, nil
	}
	espnTeamsCacheMu.RUnlock()

	unlock := lockESPNKey(&espnTeamsFetchMu, cfg.Key)
	defer unlock()

	now = time.Now()
	espnTeamsCacheMu.RLock()
	if entry, found := espnTeamsCache[cfg.Key]; found && len(entry.teams) > 0 && now.Sub(entry.fetchedAt) < espnTeamsCacheTTL {
		out := make([]SportTeamOption, len(entry.teams))
		copy(out, entry.teams)
		espnTeamsCacheMu.RUnlock()
		return out, nil
	}
	espnTeamsCacheMu.RUnlock()

	resp, err := common.ESPNWrapper(cfg.TeamsURL())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var raw external.ESPN_TeamsResponse
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	teams := make([]SportTeamOption, 0, 32)
	for _, sp := range raw.Sports {
		for _, lg := range sp.Leagues {
			for _, item := range lg.Teams {
				t := item.Team
				display := strings.TrimSpace(t.DisplayName)
				if display == "" {
					display = strings.TrimSpace(t.ShortDisplayName)
				}
				if display == "" {
					continue
				}
				logo := ""
				if len(t.Logos) > 0 {
					logo = strings.TrimSpace(t.Logos[0].Href)
				}
				short := strings.TrimSpace(t.ShortDisplayName)
				if short == "" {
					short = display
				}
				teams = append(teams, SportTeamOption{
					ID:           strings.TrimSpace(t.ID),
					Name:         display,
					ShortName:    short,
					Mascot:       strings.TrimSpace(t.Name),
					Conference:   cfg.DisplayName,
					Abbreviation: strings.TrimSpace(t.Abbreviation),
					LogoURL:      logo,
					Sport:        cfg.Key,
				})
			}
		}
	}
	sort.Slice(teams, func(i, j int) bool {
		return strings.ToLower(teams[i].Name) < strings.ToLower(teams[j].Name)
	})

	espnTeamsCacheMu.Lock()
	espnTeamsCache[cfg.Key] = espnTeamsCacheEntry{
		teams:     teams,
		fetchedAt: time.Now(),
	}
	espnTeamsCacheMu.Unlock()

	out := make([]SportTeamOption, len(teams))
	copy(out, teams)
	return out, nil
}

// PickUFCMainEventComp selects the Main Event bout from an ESPN UFC fight-card event.
// ESPN orders scoreboard bouts bottom-to-top (prelims first, main event last) and in
// core payloads tags the main event with CardSegment.Name == "main" and MatchNumber == 1.
func PickUFCMainEventComp(event external.ESPN_Event) (external.ESPN_Comp, bool) {
	if len(event.Competitions) == 0 {
		return external.ESPN_Comp{}, false
	}

	// 1. Prefer MatchNumber == 1 explicitly tagged on the "main" card segment.
	for _, c := range event.Competitions {
		if len(c.Competitors) < 2 {
			continue
		}
		if c.CardSegment != nil && strings.EqualFold(strings.TrimSpace(c.CardSegment.Name), "main") && c.MatchNumber == 1 {
			return c, true
		}
	}

	// 2. Fall back to the last bout in the "main" card segment.
	lastMainIdx := -1
	for i, c := range event.Competitions {
		if len(c.Competitors) < 2 {
			continue
		}
		if c.CardSegment != nil && strings.EqualFold(strings.TrimSpace(c.CardSegment.Name), "main") {
			lastMainIdx = i
		}
	}
	if lastMainIdx >= 0 {
		return event.Competitions[lastMainIdx], true
	}

	// 3. Final fallback: last bout with 2 competitors (ESPN orders prelims -> co-main -> main event).
	for i := len(event.Competitions) - 1; i >= 0; i-- {
		if len(event.Competitions[i].Competitors) >= 2 {
			return event.Competitions[i], true
		}
	}
	return external.ESPN_Comp{}, false
}

// CompetitorDisplayName extracts the best human-readable name for either a team or an MMA fighter.
func CompetitorDisplayName(c external.ESPN_Competitor) string {
	if c.Athlete != nil {
		if n := strings.TrimSpace(c.Athlete.DisplayName); n != "" {
			return n
		}
		if n := strings.TrimSpace(c.Athlete.FullName); n != "" {
			return n
		}
		if n := strings.TrimSpace(c.Athlete.ShortName); n != "" {
			return n
		}
	}
	if n := strings.TrimSpace(c.Team.ShortDisplayName); n != "" {
		return n
	}
	if n := strings.TrimSpace(c.Team.DisplayName); n != "" {
		return n
	}
	return strings.TrimSpace(c.Team.Name)
}

// ListSportsGames handles /sports-lines (and legacy /list-cbb-games / /list-cfb-games).
func ListSportsGames(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, sportKey string) {
	cfg, ok := GetSportConfig(sportKey)
	if !ok {
		common.SendError(s, i, fmt.Errorf("unsupported sport: %s", sportKey), db)
		return
	}
	if cfg.Provider == "cfbd" {
		ListCFBGames(s, i, db)
		return
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if !guild.HasPremiumAccess() {
		common.SendPremiumRequired(s, i, db, guild)
		return
	}

	dateStr := ""
	if cfg.IsDaily {
		dateStr = EasternDateString(time.Now())
	}
	scoreboardResp, err := common.ESPNWrapper(cfg.ScoreboardURL(dateStr, cfg.FeaturedScoreboard))
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	defer scoreboardResp.Body.Close()

	var scoreboard external.ESPN_Scoreboard
	if err := json.NewDecoder(scoreboardResp.Body).Decode(&scoreboard); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	var b strings.Builder
	if len(scoreboard.Events) == 0 {
		b.WriteString(fmt.Sprintf("There are no upcoming %s games to list right now.", cfg.DisplayName))
	} else {
		header := fmt.Sprintf("**%s Lines**", cfg.DisplayName)
		if strings.TrimSpace(scoreboard.Day.Date) != "" {
			header = fmt.Sprintf("**%s Lines (%s)**", cfg.DisplayName, scoreboard.Day.Date)
		}
		b.WriteString(header + "\n")
		for _, event := range scoreboard.Events {
			if cfg.IsCombat {
				b.WriteString(fmt.Sprintf("\n__%s__\n", event.Name))
				for idx := len(event.Competitions) - 1; idx >= 0; idx-- {
					comp := event.Competitions[idx]
					if len(comp.Competitors) < 2 {
						continue
					}
					f1 := CompetitorDisplayName(comp.Competitors[0])
					f2 := CompetitorDisplayName(comp.Competitors[1])
					if comp.Status.Type.Completed || comp.Status.Type.Name == "STATUS_FINAL" {
						b.WriteString(fmt.Sprintf("* `%s vs %s` — FINAL\n", f1, f2))
						continue
					}
					lines := ESPNLinesFromScoreboardOdds(comp.Odds)
					line, lineErr := common.PickESPNLine(lines)
					if lineErr != nil {
						if fetched, fetchErr := GetESPNLines(cfg.Key, event.ID, comp.ID); fetchErr == nil {
							line, lineErr = common.PickESPNLine(fetched)
						}
					}
					lineText := "No Line Available"
					if lineErr == nil && line != nil {
						if line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0 {
							lineText = fmt.Sprintf("%s (%s) vs %s (%s)",
								f1, common.FormatOdds(float64(line.HomeTeamOdds.MoneyLine)),
								f2, common.FormatOdds(float64(line.AwayTeamOdds.MoneyLine)))
						} else if strings.TrimSpace(line.Details) != "" {
							lineText = line.Details
						}
					}
					b.WriteString(fmt.Sprintf("* `%s vs %s`: %s\n", f1, f2, lineText))
					if b.Len() > 1750 {
						b.WriteString("…use `/sports-bet` or `/config` to browse all matchups.")
						break
					}
				}
				continue
			}

			for _, game := range event.Competitions {
				if game.Status.Type.Name != "STATUS_FINAL" && !game.Status.Type.Completed {
					lines := ESPNLinesFromScoreboardOdds(game.Odds)
					line, lineErr := common.PickESPNLine(lines)
					if lineErr != nil {
						if fetched, fetchErr := GetESPNLines(cfg.Key, event.ID, game.ID); fetchErr == nil {
							line, lineErr = common.PickESPNLine(fetched)
						}
					}
					lineText := "No Line Available"
					if lineErr == nil && line != nil && strings.TrimSpace(line.Details) != "" {
						lineText = line.Details
					}
					b.WriteString(fmt.Sprintf("* `%s`: %s\n", event.Name, lineText))
				} else {
					b.WriteString(fmt.Sprintf("* `%s` — FINAL\n", event.Name))
				}
				if b.Len() > 1750 {
					b.WriteString("…use `/sports-bet` or `/config` to browse all matchups.")
					break
				}
			}
			if b.Len() > 1750 {
				break
			}
		}
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: b.String(),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

// Legacy CBB wrappers kept for backwards compatibility with existing callers and tests.
func ListCBBGames(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	ListSportsGames(s, i, db, "cbb")
}

func GetCbbGames() ([]external.ESPN_Event, error) {
	events, err := GetESPNGames("cbb")
	if err != nil {
		return []external.ESPN_Event{}, err
	}
	if len(events) > 0 {
		return events, nil
	}
	return []external.ESPN_Event{}, errors.New("Unable to fetch list of CBB games")
}

func GetCbbLines(betid int) (external.ESPN_Lines, error) {
	id := strconv.Itoa(betid)
	return GetESPNLines("cbb", id, id)
}

func GetCbbGame(eventId string) (external.ESPN_Event, error) {
	return GetESPNGame("cbb", eventId)
}
