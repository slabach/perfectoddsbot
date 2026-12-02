package betService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/messageService"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

var (
	ErrPremiumRequired        = errors.New("your server must have a Premium subscription to use CFB & CBB betting")
	ErrSportsBetAlreadyExists = errors.New("a bet of this type already exists for this game")
)

const (
	sportsCacheTTL          = 2 * time.Minute
	sportsRefreshCooldown   = 30 * time.Second
)

type SportsGameOption struct {
	Sport            string    `json:"sport"` // "cfb" or "cbb"
	GameID           string    `json:"gameId"`
	HomeTeam         string    `json:"homeTeam"`
	AwayTeam         string    `json:"awayTeam"`
	HomeConference   string    `json:"homeConference,omitempty"`
	AwayConference   string    `json:"awayConference,omitempty"`
	IsPowerConf      bool      `json:"isPowerConf,omitempty"`
	HomeRank         int       `json:"homeRank,omitempty"`
	AwayRank         int       `json:"awayRank,omitempty"`
	StartTime        time.Time `json:"startTime"`
	Broadcast        string    `json:"broadcast,omitempty"`
	Provider         string    `json:"provider,omitempty"`
	Spread           *float64  `json:"spread,omitempty"`
	FormattedSpread  string    `json:"formattedSpread,omitempty"`
	HomeSpreadOption string    `json:"homeSpreadOption,omitempty"`
	AwaySpreadOption string    `json:"awaySpreadOption,omitempty"`
	HomeSpreadOdds   int       `json:"homeSpreadOdds"`
	AwaySpreadOdds   int       `json:"awaySpreadOdds"`
	HomeMoneyline    *int      `json:"homeMoneyline,omitempty"`
	AwayMoneyline    *int      `json:"awayMoneyline,omitempty"`
	ExistingATSBetID *uint     `json:"existingAtsBetId,omitempty"`
	ExistingMLBetID  *uint     `json:"existingMlBetId,omitempty"`
}

type sportsCacheEntry struct {
	games     []SportsGameOption
	fetchedAt time.Time
}

var (
	sportsCacheMu  sync.RWMutex
	cfbGamesCache  sportsCacheEntry
	cbbGamesCache  sportsCacheEntry
	cfbFetchMu     sync.Mutex
	cbbFetchMu     sync.Mutex
	sportsCreateMu sync.Map // map[string]*sync.Mutex keyed by guild:sport:gameId:betType
)

func lockSportsBetCreation(key string) func() {
	raw, _ := sportsCreateMu.LoadOrStore(key, &sync.Mutex{})
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func hasValidESPNSpread(line *external.ESPN_Line) bool {
	if line == nil {
		return false
	}
	return line.Spread != 0 ||
		strings.EqualFold(strings.TrimSpace(line.Details), "EVEN") ||
		line.HomeTeamOdds.SpreadOdds != 0 ||
		line.AwayTeamOdds.SpreadOdds != 0
}

func isPreGameESPNComp(comp external.ESPN_Comp) bool {
	state := strings.ToLower(strings.TrimSpace(comp.Status.Type.State))
	if state != "" {
		return state == "pre"
	}
	name := strings.ToUpper(strings.TrimSpace(comp.Status.Type.Name))
	if name == "" {
		return true
	}
	return name == "STATUS_SCHEDULED"
}

var cfbPowerConferences = []string{"Big Ten", "ACC", "SEC", "Big 12", "Pac-12"}

func adjustHalfPointSpread(lineValue float64) float64 {
	if lineValue == math.Trunc(lineValue) {
		return lineValue + 0.5
	}
	return lineValue
}

func formatAdjustedSpreadLabel(homeTeam, awayTeam string, spread float64) string {
	if spread < 0 {
		return fmt.Sprintf("%s %s", homeTeam, common.FormatOdds(spread))
	}
	return fmt.Sprintf("%s %s", awayTeam, common.FormatOdds(spread*-1))
}

func buildCFBGameOption(game external.CFBD_BettingLines, now time.Time) (*SportsGameOption, bool) {
	if game.HomeScore != nil || game.AwayScore != nil || !game.StartDate.After(now) {
		return nil, false
	}

	line, err := common.PickLine(game.Lines)
	if err != nil || line == nil || line.Spread == nil {
		return nil, false
	}

	adjSpread := adjustHalfPointSpread(*line.Spread)
	homeOpt := fmt.Sprintf("%s %s", game.HomeTeam, common.FormatOdds(adjSpread))
	awayOpt := fmt.Sprintf("%s %s", game.AwayTeam, common.FormatOdds(adjSpread*-1))

	opt := &SportsGameOption{
		Sport:            "cfb",
		GameID:           strconv.Itoa(game.ID),
		HomeTeam:         game.HomeTeam,
		AwayTeam:         game.AwayTeam,
		HomeConference:   game.HomeConference,
		AwayConference:   game.AwayConference,
		IsPowerConf:      common.Contains(cfbPowerConferences, game.HomeConference) || common.Contains(cfbPowerConferences, game.AwayConference),
		StartTime:        game.StartDate.UTC(),
		Provider:         line.Provider,
		Spread:           &adjSpread,
		FormattedSpread:  formatAdjustedSpreadLabel(game.HomeTeam, game.AwayTeam, adjSpread),
		HomeSpreadOption: homeOpt,
		AwaySpreadOption: awayOpt,
		HomeSpreadOdds:   -110,
		AwaySpreadOdds:   -110,
	}

	if line.HomeMoneyline != nil && line.AwayMoneyline != nil {
		hml := *line.HomeMoneyline
		aml := *line.AwayMoneyline
		opt.HomeMoneyline = &hml
		opt.AwayMoneyline = &aml
	}

	return opt, true
}

func extractCBBTeamsAndRanks(event external.ESPN_Event, line *external.ESPN_Line) (homeTeam, awayTeam string, homeRank, awayRank int) {
	if len(event.Competitions) == 0 {
		return "", "", 0, 0
	}
	comps := event.Competitions[0].Competitors
	for _, competitor := range comps {
		isHome := false
		if line != nil && line.HomeTeamOdds.Team.Ref != "" {
			teamToken := fmt.Sprintf("/teams/%s", competitor.ID)
			if strings.Contains(line.HomeTeamOdds.Team.Ref, teamToken+"?") || strings.HasSuffix(line.HomeTeamOdds.Team.Ref, teamToken) {
				isHome = true
			}
		} else if competitor.HomeAway == "home" {
			isHome = true
		}

		rank := 0
		if competitor.CuratedRank.Current >= 1 && competitor.CuratedRank.Current <= 25 {
			rank = competitor.CuratedRank.Current
		}

		if isHome {
			homeTeam = competitor.Team.ShortDisplayName
			homeRank = rank
		} else {
			awayTeam = competitor.Team.ShortDisplayName
			awayRank = rank
		}
	}

	if homeTeam == "" || awayTeam == "" {
		for _, competitor := range comps {
			rank := 0
			if competitor.CuratedRank.Current >= 1 && competitor.CuratedRank.Current <= 25 {
				rank = competitor.CuratedRank.Current
			}
			if competitor.HomeAway == "home" {
				homeTeam = competitor.Team.ShortDisplayName
				homeRank = rank
			} else if competitor.HomeAway == "away" {
				awayTeam = competitor.Team.ShortDisplayName
				awayRank = rank
			}
		}
	}
	return homeTeam, awayTeam, homeRank, awayRank
}

func buildCBBGameOption(event external.ESPN_Event, line *external.ESPN_Line, now time.Time) (*SportsGameOption, bool) {
	if len(event.Competitions) == 0 || line == nil {
		return nil, false
	}
	comp := event.Competitions[0]
	if !isPreGameESPNComp(comp) {
		return nil, false
	}

	startTime, err := parseCBBGameStartTime(event.Date)
	if err != nil || !startTime.After(now) {
		return nil, false
	}

	homeTeam, awayTeam, homeRank, awayRank := extractCBBTeamsAndRanks(event, line)
	if homeTeam == "" || awayTeam == "" {
		return nil, false
	}

	hasSpread := hasValidESPNSpread(line)
	hasML := line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0
	if !hasSpread && !hasML {
		return nil, false
	}

	homeSpreadOdds := -110
	awaySpreadOdds := -110
	if line.HomeTeamOdds.SpreadOdds != 0 {
		homeSpreadOdds = int(line.HomeTeamOdds.SpreadOdds)
	}
	if line.AwayTeamOdds.SpreadOdds != 0 {
		awaySpreadOdds = int(line.AwayTeamOdds.SpreadOdds)
	}

	opt := &SportsGameOption{
		Sport:          "cbb",
		GameID:         event.ID,
		HomeTeam:       homeTeam,
		AwayTeam:       awayTeam,
		HomeRank:       homeRank,
		AwayRank:       awayRank,
		StartTime:      startTime.UTC(),
		Broadcast:      comp.Broadcast,
		Provider:       line.Provider.Name,
		HomeSpreadOdds: homeSpreadOdds,
		AwaySpreadOdds: awaySpreadOdds,
	}

	if hasSpread {
		adjSpread := adjustHalfPointSpread(line.Spread)
		opt.Spread = &adjSpread
		opt.FormattedSpread = formatAdjustedSpreadLabel(homeTeam, awayTeam, adjSpread)
		opt.HomeSpreadOption = fmt.Sprintf("%s %s", homeTeam, common.FormatOdds(adjSpread))
		opt.AwaySpreadOption = fmt.Sprintf("%s %s", awayTeam, common.FormatOdds(adjSpread*-1))
	} else {
		opt.FormattedSpread = "Moneyline only"
	}

	if hasML {
		hml := line.HomeTeamOdds.MoneyLine
		aml := line.AwayTeamOdds.MoneyLine
		opt.HomeMoneyline = &hml
		opt.AwayMoneyline = &aml
	}

	return opt, true
}

func attachExistingSportsBets(db *gorm.DB, guildID string, sport string, base []SportsGameOption) []SportsGameOption {
	out := make([]SportsGameOption, len(base))
	copy(out, base)
	if db == nil || guildID == "" || len(out) == 0 {
		return out
	}

	col := "cfbd_id"
	if sport == "cbb" {
		col = "espn_id"
	}

	var existing []models.Bet
	if err := db.Where(fmt.Sprintf("%s IS NOT NULL AND guild_id = ? AND paid = 0", col), guildID).Find(&existing).Error; err != nil {
		return out
	}

	atsMap := make(map[string]uint)
	mlMap := make(map[string]uint)
	for _, b := range existing {
		var gid string
		if sport == "cbb" && b.EspnID != nil {
			gid = *b.EspnID
		} else if sport == "cfb" && b.CfbdID != nil {
			gid = *b.CfbdID
		}
		if gid == "" {
			continue
		}
		if b.Spread != nil {
			atsMap[gid] = b.ID
		} else {
			mlMap[gid] = b.ID
		}
	}

	for i := range out {
		if id, ok := atsMap[out[i].GameID]; ok {
			v := id
			out[i].ExistingATSBetID = &v
		}
		if id, ok := mlMap[out[i].GameID]; ok {
			v := id
			out[i].ExistingMLBetID = &v
		}
	}
	return out
}

func sortSportsGames(games []SportsGameOption) {
	sort.Slice(games, func(i, j int) bool {
		if !games[i].StartTime.Equal(games[j].StartTime) {
			return games[i].StartTime.Before(games[j].StartTime)
		}
		if games[i].AwayTeam != games[j].AwayTeam {
			return games[i].AwayTeam < games[j].AwayTeam
		}
		return games[i].HomeTeam < games[j].HomeTeam
	})
}

// ListUpcomingCFBGames returns upcoming College Football games with live lines,
// cached for 2 minutes, with live per-guild duplicate bet annotations.
func ListUpcomingCFBGames(db *gorm.DB, guildID string, forceRefresh bool) ([]SportsGameOption, error) {
	now := time.Now().UTC()

	tryCached := func() ([]SportsGameOption, bool) {
		sportsCacheMu.RLock()
		cached := cfbGamesCache
		sportsCacheMu.RUnlock()
		if cached.fetchedAt.IsZero() {
			return nil, false
		}
		age := now.Sub(cached.fetchedAt)
		if (!forceRefresh && age < sportsCacheTTL) || (forceRefresh && age < sportsRefreshCooldown) {
			filtered := make([]SportsGameOption, 0, len(cached.games))
			for _, g := range cached.games {
				if g.StartTime.After(now) {
					filtered = append(filtered, g)
				}
			}
			return attachExistingSportsBets(db, guildID, "cfb", filtered), true
		}
		return nil, false
	}

	if res, ok := tryCached(); ok {
		return res, nil
	}

	cfbFetchMu.Lock()
	defer cfbFetchMu.Unlock()
	now = time.Now().UTC()
	if res, ok := tryCached(); ok {
		return res, nil
	}

	rawGames, err := extService.GetCFBGames()
	if err != nil {
		return nil, err
	}

	games := make([]SportsGameOption, 0, len(rawGames))
	for _, g := range rawGames {
		if opt, ok := buildCFBGameOption(g, now); ok {
			games = append(games, *opt)
		}
	}
	sortSportsGames(games)

	sportsCacheMu.Lock()
	cfbGamesCache = sportsCacheEntry{games: games, fetchedAt: now}
	sportsCacheMu.Unlock()

	return attachExistingSportsBets(db, guildID, "cfb", games), nil
}

// ListUpcomingCBBGames returns today's upcoming Men's CBB games with live ESPN lines,
// fetched concurrently via a bounded worker pool and cached for 2 minutes.
func ListUpcomingCBBGames(db *gorm.DB, guildID string, forceRefresh bool) ([]SportsGameOption, error) {
	now := time.Now().UTC()

	tryCached := func() ([]SportsGameOption, bool) {
		sportsCacheMu.RLock()
		cached := cbbGamesCache
		sportsCacheMu.RUnlock()
		if cached.fetchedAt.IsZero() {
			return nil, false
		}
		age := now.Sub(cached.fetchedAt)
		if (!forceRefresh && age < sportsCacheTTL) || (forceRefresh && age < sportsRefreshCooldown) {
			filtered := make([]SportsGameOption, 0, len(cached.games))
			for _, g := range cached.games {
				if g.StartTime.After(now) {
					filtered = append(filtered, g)
				}
			}
			return attachExistingSportsBets(db, guildID, "cbb", filtered), true
		}
		return nil, false
	}

	if res, ok := tryCached(); ok {
		return res, nil
	}

	cbbFetchMu.Lock()
	defer cbbFetchMu.Unlock()
	now = time.Now().UTC()
	if res, ok := tryCached(); ok {
		return res, nil
	}

	events, err := extService.GetCbbGames()
	if err != nil {
		// ESPN returns an empty events slice on off-days which GetCbbGames wraps as an error.
		if strings.Contains(strings.ToLower(err.Error()), "unable to fetch list of cbb games") {
			sportsCacheMu.Lock()
			cbbGamesCache = sportsCacheEntry{games: []SportsGameOption{}, fetchedAt: now}
			sportsCacheMu.Unlock()
			return []SportsGameOption{}, nil
		}
		return nil, err
	}

	// Prefer odds embedded directly in the scoreboard response to avoid hammering
	// sports.core.api.espn.com with dozens of concurrent per-event requests.
	type candidateEvent struct {
		event   external.ESPN_Event
		eventID int
	}
	games := make([]SportsGameOption, 0, len(events))
	fallbackCandidates := make([]candidateEvent, 0)
	for _, ev := range events {
		if len(ev.Competitions) == 0 || !isPreGameESPNComp(ev.Competitions[0]) {
			continue
		}
		startTime, parseErr := parseCBBGameStartTime(ev.Date)
		if parseErr != nil || !startTime.After(now) {
			continue
		}
		if embedded := extService.ESPNLinesFromScoreboardOdds(ev.Competitions[0].Odds); len(embedded.Items) > 0 {
			if picked, pickErr := common.PickESPNLine(embedded); pickErr == nil && picked != nil {
				if opt, ok := buildCBBGameOption(ev, picked, now); ok {
					games = append(games, *opt)
					continue
				}
			}
		}
		evID, convErr := strconv.Atoi(ev.ID)
		if convErr != nil {
			continue
		}
		fallbackCandidates = append(fallbackCandidates, candidateEvent{event: ev, eventID: evID})
	}

	// Only fall back to per-event sports.core.api.espn.com calls when the
	// scoreboard payload itself did not include embedded odds for any game.
	// When embedded odds are present, events without them (e.g., non-D1
	// matchups) have no posted sportsbook lines and querying them wastes
	// requests and risks hitting HTTP server write timeouts / ESPN WAF limits.
	if len(games) == 0 && len(fallbackCandidates) > 0 {
		const maxWorkers = 4
		jobs := make(chan candidateEvent, len(fallbackCandidates))
		for _, c := range fallbackCandidates {
			jobs <- c
		}
		close(jobs)

		var (
			wg          sync.WaitGroup
			mu          sync.Mutex
			coreBlocked atomic.Bool
		)
		workerCount := maxWorkers
		if len(fallbackCandidates) < workerCount {
			workerCount = len(fallbackCandidates)
		}
		for w := 0; w < workerCount; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobs {
					if coreBlocked.Load() {
						continue
					}
					linesList, linesErr := extService.GetCbbLines(job.eventID)
					if linesErr != nil {
						errMsg := linesErr.Error()
						if strings.Contains(errMsg, "HTTP 403") || strings.Contains(errMsg, "HTTP 429") {
							coreBlocked.Store(true)
						}
						continue
					}
					picked, pickErr := common.PickESPNLine(linesList)
					if pickErr != nil || picked == nil {
						continue
					}
					if opt, ok := buildCBBGameOption(job.event, picked, now); ok {
						mu.Lock()
						games = append(games, *opt)
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
	}

	sortSportsGames(games)

	sportsCacheMu.Lock()
	cbbGamesCache = sportsCacheEntry{games: games, fetchedAt: now}
	sportsCacheMu.Unlock()

	return attachExistingSportsBets(db, guildID, "cbb", games), nil
}

func resolveSportsBetChannel(guild *models.Guild) (string, error) {
	if guild == nil {
		return "", errors.New("guild is required")
	}
	ch := strings.TrimSpace(guild.BetChannelID)
	if ch == "" {
		ch = strings.TrimSpace(guild.WatchlistChannelID)
	}
	if ch == "" {
		return "", errors.New("no Betting Channel is configured for this server — ask an admin to set one in Settings first")
	}
	return ch, nil
}

func postSportsBetToDiscord(s *discordgo.Session, db *gorm.DB, channelID string, sportLabel string, bet *models.Bet) {
	if s == nil || channelID == "" || bet == nil {
		return
	}
	betTypeLabel := "ATS"
	if bet.Spread == nil {
		betTypeLabel = "Moneyline"
	}
	buttons := messageService.GetBetOnlyButtonsList(bet.Option1, bet.Option2, bet.ID)
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📢 New %s %s Bet Created (Will Auto Close & Resolve)", sportLabel, betTypeLabel),
		Description: bet.Description,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  fmt.Sprintf("1️⃣ %s", bet.Option1),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds1))),
			},
			{
				Name:  fmt.Sprintf("2️⃣ %s", bet.Option2),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds2))),
			},
		},
		Color: 0x3498db,
	}

	msg, err := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
		Components: []discordgo.MessageComponent{
			discordgo.ActionsRow{Components: buttons},
		},
	})
	if err != nil {
		log.Printf("Error posting %s bet #%d to Discord channel %s: %v", sportLabel, bet.ID, channelID, err)
		return
	}
	if msg != nil {
		msgID := msg.ID
		bet.MessageID = &msgID
		bet.ChannelID = msg.ChannelID
		db.Save(bet)
	}
}

// CreateCFBBetForGuild creates an auto-closing/auto-resolving CFB bet (ATS or Moneyline)
// from the web portal and posts it to the guild's configured betting channel.
func CreateCFBBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, gameID int, betType string, isAdmin bool) (*models.Bet, error) {
	if guild == nil || !guild.PremiumEnabled {
		return nil, ErrPremiumRequired
	}
	channelID, err := resolveSportsBetChannel(guild)
	if err != nil {
		return nil, err
	}

	isML := strings.EqualFold(betType, "moneyline") || strings.EqualFold(betType, "ml")
	lockKey := fmt.Sprintf("%s:cfb:%d:%v", guild.GuildID, gameID, isML)
	unlock := lockSportsBetCreation(lockKey)
	defer unlock()

	var existing models.Bet
	q := db.Where("cfbd_id = ? AND guild_id = ? AND paid = 0", strconv.Itoa(gameID), guild.GuildID)
	if isML {
		q = q.Where("spread IS NULL")
	} else {
		q = q.Where("spread IS NOT NULL")
	}
	if err := q.First(&existing).Error; err == nil && existing.ID > 0 {
		return &existing, ErrSportsBetAlreadyExists
	}

	cfbdBet, err := extService.GetCfbdBet(gameID)
	if err != nil {
		return nil, err
	}
	if !isFutureCFBGame(cfbdBet.StartDate) {
		return nil, errors.New("cannot create a bet for a game that has already started or finished")
	}

	line, err := common.PickLine(cfbdBet.Lines)
	if err != nil {
		return nil, err
	}

	var option1, option2 string
	var odds1, odds2 int
	var spreadValue *float64

	if isML {
		if line.HomeMoneyline == nil || line.AwayMoneyline == nil {
			return nil, errors.New("moneyline odds are not available for this game")
		}
		option1 = cfbdBet.HomeTeam
		option2 = cfbdBet.AwayTeam
		odds1 = *line.HomeMoneyline
		odds2 = *line.AwayMoneyline
	} else {
		if line.Spread == nil {
			return nil, errors.New("no spread available for this game")
		}
		adj := adjustHalfPointSpread(*line.Spread)
		option1 = fmt.Sprintf("%s %s", cfbdBet.HomeTeam, common.FormatOdds(adj))
		option2 = fmt.Sprintf("%s %s", cfbdBet.AwayTeam, common.FormatOdds(adj*-1))
		odds1 = -110
		odds2 = -110
		spreadValue = &adj
	}

	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	formattedTime := cfbdBet.StartDate.In(loc).Format("Mon 03:04 pm MST")
	cfbdIDStr := strconv.Itoa(cfbdBet.ID)

	bet := models.Bet{
		Description:   fmt.Sprintf("%s @ %s (%s)", cfbdBet.AwayTeam, cfbdBet.HomeTeam, formattedTime),
		Option1:       option1,
		Option2:       option2,
		Odds1:         odds1,
		Odds2:         odds2,
		Active:        true,
		GuildID:       guild.GuildID,
		ChannelID:     channelID,
		GameStartDate: &cfbdBet.StartDate,
		CfbdID:        &cfbdIDStr,
		AdminCreated:  isAdmin,
		Spread:        spreadValue,
	}
	if bet.Spread != nil {
		opening := *bet.Spread
		bet.OpeningSpread = &opening
	}

	if err := db.Create(&bet).Error; err != nil {
		return nil, err
	}

	postSportsBetToDiscord(s, db, channelID, "CFB", &bet)
	return &bet, nil
}

// CreateCBBBetForGuild creates an auto-closing/auto-resolving CBB bet (ATS or Moneyline)
// from the web portal and posts it to the guild's configured betting channel.
func CreateCBBBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, gameID int, betType string, isAdmin bool) (*models.Bet, error) {
	if guild == nil || !guild.PremiumEnabled {
		return nil, ErrPremiumRequired
	}
	channelID, err := resolveSportsBetChannel(guild)
	if err != nil {
		return nil, err
	}

	isML := strings.EqualFold(betType, "moneyline") || strings.EqualFold(betType, "ml")
	espnIDStr := strconv.Itoa(gameID)
	lockKey := fmt.Sprintf("%s:cbb:%s:%v", guild.GuildID, espnIDStr, isML)
	unlock := lockSportsBetCreation(lockKey)
	defer unlock()

	var existing models.Bet
	q := db.Where("espn_id = ? AND paid = 0 AND guild_id = ?", espnIDStr, guild.GuildID)
	if isML {
		q = q.Where("spread IS NULL")
	} else {
		q = q.Where("spread IS NOT NULL")
	}
	if err := q.First(&existing).Error; err == nil && existing.ID > 0 {
		return &existing, ErrSportsBetAlreadyExists
	}

	linesList, err := extService.GetCbbLines(gameID)
	if err != nil {
		return nil, err
	}
	line, err := common.PickESPNLine(linesList)
	if err != nil {
		return nil, err
	}

	cbbEvent, err := extService.GetCbbGame(espnIDStr)
	if err != nil {
		return nil, err
	}
	if len(cbbEvent.Competitions) == 0 {
		return nil, errors.New("no competition data available for this game")
	}
	if !isPreGameESPNComp(cbbEvent.Competitions[0]) {
		return nil, errors.New("cannot create a bet for a game that has already started, been postponed, or finished")
	}

	gameStartTime, err := parseCBBGameStartTime(cbbEvent.Date)
	if err != nil {
		return nil, err
	}
	if !isFutureCBBGame(gameStartTime) {
		return nil, errors.New("cannot create a bet for a game that has already started or finished")
	}

	homeTeam, awayTeam, _, _ := extractCBBTeamsAndRanks(cbbEvent, line)
	if homeTeam == "" || awayTeam == "" {
		return nil, errors.New("unable to identify teams for this game")
	}

	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	formattedTime := gameStartTime.In(loc).Format("Mon 03:04 pm MST")

	var option1, option2 string
	var odds1, odds2 int
	var spreadValue *float64

	if isML {
		if line.HomeTeamOdds.MoneyLine == 0 || line.AwayTeamOdds.MoneyLine == 0 {
			return nil, errors.New("moneyline odds are not available for this game")
		}
		option1 = homeTeam
		option2 = awayTeam
		odds1 = line.HomeTeamOdds.MoneyLine
		odds2 = line.AwayTeamOdds.MoneyLine
	} else {
		if !hasValidESPNSpread(line) {
			return nil, errors.New("no spread is available for this game")
		}
		adj := adjustHalfPointSpread(line.Spread)
		option1 = fmt.Sprintf("%s %s", homeTeam, common.FormatOdds(adj))
		option2 = fmt.Sprintf("%s %s", awayTeam, common.FormatOdds(adj*-1))
		odds1 = -110
		odds2 = -110
		if line.HomeTeamOdds.SpreadOdds != 0 {
			odds1 = int(line.HomeTeamOdds.SpreadOdds)
		}
		if line.AwayTeamOdds.SpreadOdds != 0 {
			odds2 = int(line.AwayTeamOdds.SpreadOdds)
		}
		spreadValue = &adj
	}

	desc := fmt.Sprintf("%s @ %s (%s)", awayTeam, homeTeam, formattedTime)
	if bcast := strings.TrimSpace(cbbEvent.Competitions[0].Broadcast); bcast != "" {
		desc += fmt.Sprintf("\n- Broadcast: %s", bcast)
	}

	bet := models.Bet{
		Description:   desc,
		Option1:       option1,
		Option2:       option2,
		Odds1:         odds1,
		Odds2:         odds2,
		Active:        true,
		GuildID:       guild.GuildID,
		ChannelID:     channelID,
		GameStartDate: &gameStartTime,
		EspnID:        &espnIDStr,
		AdminCreated:  isAdmin,
		Spread:        spreadValue,
	}
	if bet.Spread != nil {
		opening := *bet.Spread
		bet.OpeningSpread = &opening
	}

	if err := db.Create(&bet).Error; err != nil {
		return nil, err
	}

	postSportsBetToDiscord(s, db, channelID, "CBB", &bet)
	return &bet, nil
}
