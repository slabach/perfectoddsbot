package extService

import (
	"encoding/json"
	"errors"
	"fmt"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	cbbScoreboardURL       = "https://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard?groups=50&limit=500"
	cbbFeaturedScoreboard  = "https://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard"
	cbbScoreboardCacheTTL  = 25 * time.Second
)

var (
	cbbScoreboardCacheMu sync.RWMutex
	cbbScoreboardFetchMu sync.Mutex
	cbbScoreboardEvents  []external.ESPN_Event
	cbbScoreboardFetched time.Time
)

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

// ESPNLinesFromScoreboardOdds converts the odds slice embedded directly in an
// ESPN scoreboard event into the ESPN_Lines shape consumed by PickESPNLine and
// CBB bet builders, avoiding redundant per-event calls to sports.core.api.espn.com.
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

		line.HomeTeamOdds.Favorite = o.HomeTeamOdds.Favorite
		line.HomeTeamOdds.Underdog = o.HomeTeamOdds.Underdog
		line.AwayTeamOdds.Favorite = o.AwayTeamOdds.Favorite
		line.AwayTeamOdds.Underdog = o.AwayTeamOdds.Underdog

		if id := strings.TrimSpace(o.HomeTeamOdds.Team.ID); id != "" {
			line.HomeTeamOdds.Team.Ref = "/teams/" + id
		}
		if id := strings.TrimSpace(o.AwayTeamOdds.Team.ID); id != "" {
			line.AwayTeamOdds.Team.Ref = "/teams/" + id
		}

		homeML := o.HomeTeamOdds.MoneyLine
		if homeML == 0 {
			homeML = firstNonEmptyOdds(o.Moneyline.Home.Close.Odds, o.Moneyline.Home.Open.Odds)
		}
		awayML := o.AwayTeamOdds.MoneyLine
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

func ListCBBGames(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if !guild.PremiumEnabled {
		common.SendError(s, i, fmt.Errorf("Your server must have the premium subscription in order to enable this feature"), db)
		return
	}

	scoreboardResp, err := common.ESPNWrapper(cbbFeaturedScoreboard)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	defer scoreboardResp.Body.Close()

	var scoreboard external.ESPN_Scoreboard
	err = json.NewDecoder(scoreboardResp.Body).Decode(&scoreboard)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	var response string
	if len(scoreboard.Events) == 0 {
		response = "There are no games to list"
	} else {
		response = fmt.Sprintf("Lines for %s - \n", scoreboard.Day)
		for _, event := range scoreboard.Events {
			for _, game := range event.Competitions {
				if game.Status.Type.Name != "STATUS_FINAL" {
					lines := ESPNLinesFromScoreboardOdds(game.Odds)
					line, lineErr := common.PickESPNLine(lines)
					if lineErr != nil {
						if eventID, convErr := strconv.Atoi(event.ID); convErr == nil {
							if fetched, fetchErr := GetCbbLines(eventID); fetchErr == nil {
								line, lineErr = common.PickESPNLine(fetched)
							}
						}
					}

					lineText := "No Line Available"
					if lineErr == nil && line != nil && strings.TrimSpace(line.Details) != "" {
						lineText = line.Details
					}

					response += fmt.Sprintf("* `%s` (%s): %s\n", event.Name, event.ID, lineText)
				} else {
					response += fmt.Sprintf("* `%s` - FINAL\n", event.Name)
				}
			}
		}
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: response,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
}

func fetchCbbScoreboardEvents() ([]external.ESPN_Event, error) {
	now := time.Now()
	cbbScoreboardCacheMu.RLock()
	if !cbbScoreboardFetched.IsZero() && now.Sub(cbbScoreboardFetched) < cbbScoreboardCacheTTL {
		cached := make([]external.ESPN_Event, len(cbbScoreboardEvents))
		copy(cached, cbbScoreboardEvents)
		cbbScoreboardCacheMu.RUnlock()
		return cached, nil
	}
	cbbScoreboardCacheMu.RUnlock()

	cbbScoreboardFetchMu.Lock()
	defer cbbScoreboardFetchMu.Unlock()

	now = time.Now()
	cbbScoreboardCacheMu.RLock()
	if !cbbScoreboardFetched.IsZero() && now.Sub(cbbScoreboardFetched) < cbbScoreboardCacheTTL {
		cached := make([]external.ESPN_Event, len(cbbScoreboardEvents))
		copy(cached, cbbScoreboardEvents)
		cbbScoreboardCacheMu.RUnlock()
		return cached, nil
	}
	cbbScoreboardCacheMu.RUnlock()

	scoreboardResp, err := common.ESPNWrapper(cbbScoreboardURL)
	if err != nil {
		return []external.ESPN_Event{}, err
	}
	defer scoreboardResp.Body.Close()

	var scoreboard external.ESPN_Scoreboard
	err = json.NewDecoder(scoreboardResp.Body).Decode(&scoreboard)
	if err != nil {
		return []external.ESPN_Event{}, err
	}

	cbbScoreboardCacheMu.Lock()
	cbbScoreboardEvents = make([]external.ESPN_Event, len(scoreboard.Events))
	copy(cbbScoreboardEvents, scoreboard.Events)
	cbbScoreboardFetched = time.Now()
	cbbScoreboardCacheMu.Unlock()

	return scoreboard.Events, nil
}

func GetCbbGames() ([]external.ESPN_Event, error) {
	events, err := fetchCbbScoreboardEvents()
	if err != nil {
		return []external.ESPN_Event{}, err
	}

	if len(events) > 0 {
		return events, nil
	}

	return []external.ESPN_Event{}, errors.New("Unable to fetch list of CBB games")
}

func getCbbLinesFromScoreboard(betid int) (external.ESPN_Lines, bool) {
	event, err := GetCbbGame(strconv.Itoa(betid))
	if err != nil || len(event.Competitions) == 0 {
		return external.ESPN_Lines{}, false
	}
	lines := ESPNLinesFromScoreboardOdds(event.Competitions[0].Odds)
	if len(lines.Items) == 0 {
		return external.ESPN_Lines{}, false
	}
	return lines, true
}

func GetCbbLines(betid int) (external.ESPN_Lines, error) {
	linesUrl := fmt.Sprintf("https://sports.core.api.espn.com/v2/sports/basketball/leagues/mens-college-basketball/events/%s/competitions/%s/odds", strconv.Itoa(betid), strconv.Itoa(betid))

	linesResp, err := common.ESPNWrapper(linesUrl)
	if err != nil {
		if fallback, ok := getCbbLinesFromScoreboard(betid); ok {
			return fallback, nil
		}
		return external.ESPN_Lines{}, err
	}
	defer linesResp.Body.Close()

	var bettingLines external.ESPN_Lines
	err = json.NewDecoder(linesResp.Body).Decode(&bettingLines)
	if err != nil {
		if fallback, ok := getCbbLinesFromScoreboard(betid); ok {
			return fallback, nil
		}
		return external.ESPN_Lines{}, fmt.Errorf("error parsing json err: %v", err)
	}

	if len(bettingLines.Items) > 0 {
		return bettingLines, nil
	}

	if fallback, ok := getCbbLinesFromScoreboard(betid); ok {
		return fallback, nil
	}

	return external.ESPN_Lines{}, errors.New("bet not found")
}

func GetCbbGame(eventId string) (external.ESPN_Event, error) {
	events, err := fetchCbbScoreboardEvents()
	if err != nil {
		return external.ESPN_Event{}, err
	}

	if len(events) == 0 {
		return external.ESPN_Event{}, errors.New("There are no games to list")
	}

	for _, event := range events {
		if event.ID == eventId {
			return event, nil
		}
	}

	return external.ESPN_Event{}, errors.New("Unable to find game")
}
