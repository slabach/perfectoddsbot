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
	ErrPremiumRequired        = errors.New("your server must have a Premium subscription (or active 14-day trial) to use automated sports betting")
	ErrSportsBetAlreadyExists = errors.New("a bet of this type already exists for this game")
)

const (
	sportsCacheTTL        = 2 * time.Minute
	sportsRefreshCooldown = 30 * time.Second
)

type SportsGameOption struct {
	Sport            string    `json:"sport"` // "nfl", "nba", "mlb", "nhl", "epl", "mma", "cfb", "cbb"
	GameID           string    `json:"gameId"`
	CompetitionID    string    `json:"competitionId,omitempty"`
	EventName        string    `json:"eventName,omitempty"`
	WeightClass      string    `json:"weightClass,omitempty"`
	IsMainEvent      bool      `json:"isMainEvent,omitempty"`
	IsCombat         bool      `json:"isCombat,omitempty"`
	IsSoccer         bool      `json:"isSoccer,omitempty"`
	SupportsSpread   bool      `json:"supportsSpread"`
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
	sportsCacheMu    sync.RWMutex
	sportsGamesCache = make(map[string]sportsCacheEntry)
	sportsFetchMu    sync.Map // map[string]*sync.Mutex keyed by sport
	sportsCreateMu   sync.Map // map[string]*sync.Mutex keyed by guild:sport:gameId:compId:betType
)

func lockSportsKey(m *sync.Map, key string) func() {
	raw, _ := m.LoadOrStore(key, &sync.Mutex{})
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func lockSportsBetCreation(key string) func() {
	return lockSportsKey(&sportsCreateMu, key)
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
		SupportsSpread:   true,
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

func americanToImpliedProb(ml int) (float64, bool) {
	if ml == 0 || (ml > -100 && ml < 100) {
		return 0, false
	}
	if ml > 0 {
		return 100.0 / (float64(ml) + 100.0), true
	}
	return float64(-ml) / (float64(-ml) + 100.0), true
}

func probToAmericanNearest5(p float64) int {
	if p < 0.005 {
		p = 0.005
	} else if p > 0.995 {
		p = 0.995
	}
	var raw float64
	if p >= 0.5 {
		raw = -100.0 * p / (1.0 - p)
	} else {
		raw = 100.0 * (1.0 - p) / p
	}
	rounded := int(math.Round(raw/5.0) * 5)
	if rounded > -100 && rounded < 100 {
		if p >= 0.5 {
			return -105
		}
		return 100
	}
	return rounded
}

// DeriveTwoWayMoneylineOdds converts 3-way soccer moneyline odds (Home / Draw / Away)
// into fair 2-way Moneyline odds where draws push and refund, using conditional win
// probabilities with a standard power-vig (k = 0.935).
func DeriveTwoWayMoneylineOdds(homeML, awayML int) (int, int, bool) {
	pH, okH := americanToImpliedProb(homeML)
	pA, okA := americanToImpliedProb(awayML)
	if !okH || !okA {
		return 0, 0, false
	}
	sum := pH + pA
	if sum <= 0 {
		return 0, 0, false
	}
	qH := pH / sum
	qA := pA / sum
	const powerVigK = 0.935
	vH := math.Pow(qH, powerVigK)
	vA := math.Pow(qA, powerVigK)
	if vH < 0.005 {
		vH = 0.005
	} else if vH > 0.995 {
		vH = 0.995
	}
	if vA < 0.005 {
		vA = 0.005
	} else if vA > 0.995 {
		vA = 0.995
	}
	return probToAmericanNearest5(vH), probToAmericanNearest5(vA), true
}

func extractESPNTeamsAndRanks(sportKey string, event external.ESPN_Event, line *external.ESPN_Line) (homeTeam, awayTeam string, homeRank, awayRank int) {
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

		name := extService.CompetitorNameForSport(sportKey, competitor)
		if isHome {
			homeTeam = name
			homeRank = rank
		} else {
			awayTeam = name
			awayRank = rank
		}
	}

	if homeTeam == "" || awayTeam == "" {
		for _, competitor := range comps {
			rank := 0
			if competitor.CuratedRank.Current >= 1 && competitor.CuratedRank.Current <= 25 {
				rank = competitor.CuratedRank.Current
			}
			name := extService.CompetitorNameForSport(sportKey, competitor)
			if competitor.HomeAway == "home" {
				homeTeam = name
				homeRank = rank
			} else if competitor.HomeAway == "away" {
				awayTeam = name
				awayRank = rank
			}
		}
	}
	return homeTeam, awayTeam, homeRank, awayRank
}

func buildESPNTeamGameOption(sportKey string, event external.ESPN_Event, line *external.ESPN_Line, now time.Time) (*SportsGameOption, bool) {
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

	cfg, _ := extService.GetSportConfig(sportKey)
	homeTeam, awayTeam, homeRank, awayRank := extractESPNTeamsAndRanks(sportKey, event, line)
	if homeTeam == "" || awayTeam == "" {
		return nil, false
	}

	hasSpread := hasValidESPNSpread(line)
	hasML := line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0
	if cfg.IsSoccer && hasML {
		if _, _, ok := DeriveTwoWayMoneylineOdds(line.HomeTeamOdds.MoneyLine, line.AwayTeamOdds.MoneyLine); !ok {
			hasML = false
		}
	}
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
		Sport:          sportKey,
		GameID:         event.ID,
		IsSoccer:       cfg.IsSoccer,
		SupportsSpread: true,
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
		if cfg.IsSoccer {
			if dH, dA, ok := DeriveTwoWayMoneylineOdds(hml, aml); ok {
				hml, aml = dH, dA
			}
		}
		opt.HomeMoneyline = &hml
		opt.AwayMoneyline = &aml
	}

	return opt, true
}

func buildCBBGameOption(event external.ESPN_Event, line *external.ESPN_Line, now time.Time) (*SportsGameOption, bool) {
	return buildESPNTeamGameOption("cbb", event, line, now)
}

func extractUFCFightersAndOdds(comp external.ESPN_Comp, line *external.ESPN_Line) (fighter1, fighter2 string, odds1, odds2 int) {
	if len(comp.Competitors) < 2 {
		return "", "", 0, 0
	}

	c0 := comp.Competitors[0]
	c1 := comp.Competitors[1]
	fighter1 = extService.CompetitorDisplayName(c0)
	fighter2 = extService.CompetitorDisplayName(c1)

	if line == nil {
		return fighter1, fighter2, 0, 0
	}

	// Match athlete ref if ESPN specifies which fighter corresponds to home/away odds.
	homeRef := line.HomeTeamOdds.Team.Ref
	if homeRef == "" {
		homeRef = line.HomeAthleteOdds.Athlete.Ref
	}
	homeML := line.HomeTeamOdds.MoneyLine
	awayML := line.AwayTeamOdds.MoneyLine
	if homeML == 0 {
		homeML = line.HomeAthleteOdds.MoneyLine
	}
	if awayML == 0 {
		awayML = line.AwayAthleteOdds.MoneyLine
	}

	c0Token := "/" + c0.ID
	c1Token := "/" + c1.ID
	if homeRef != "" && (strings.HasSuffix(homeRef, c1Token) || strings.Contains(homeRef, c1Token+"?")) {
		return fighter1, fighter2, awayML, homeML
	}
	if homeRef != "" && (strings.HasSuffix(homeRef, c0Token) || strings.Contains(homeRef, c0Token+"?")) {
		return fighter1, fighter2, homeML, awayML
	}
	if strings.EqualFold(c1.HomeAway, "home") && !strings.EqualFold(c0.HomeAway, "home") {
		return fighter1, fighter2, awayML, homeML
	}
	return fighter1, fighter2, homeML, awayML
}

func buildUFCGameOption(event external.ESPN_Event, comp external.ESPN_Comp, isMainEvent bool, line *external.ESPN_Line, now time.Time) (*SportsGameOption, bool) {
	if len(comp.Competitors) < 2 || line == nil {
		return nil, false
	}
	if !isPreGameESPNComp(comp) {
		return nil, false
	}

	dateStr := comp.Date
	if strings.TrimSpace(dateStr) == "" {
		dateStr = comp.StartDate
	}
	if strings.TrimSpace(dateStr) == "" {
		dateStr = event.Date
	}
	startTime, err := parseCBBGameStartTime(dateStr)
	if err != nil || !startTime.After(now) {
		return nil, false
	}

	f1, f2, ml1, ml2 := extractUFCFightersAndOdds(comp, line)
	if f1 == "" || f2 == "" || ml1 == 0 || ml2 == 0 {
		return nil, false
	}

	weightClass := strings.TrimSpace(comp.Type.Text)
	if weightClass == "" {
		weightClass = strings.TrimSpace(comp.Type.Abbreviation)
	}

	return &SportsGameOption{
		Sport:           "mma",
		GameID:          event.ID,
		CompetitionID:   comp.ID,
		EventName:       strings.TrimSpace(event.Name),
		WeightClass:     weightClass,
		IsMainEvent:     isMainEvent,
		IsCombat:        true,
		SupportsSpread:  false,
		HomeTeam:        f1,
		AwayTeam:        f2,
		StartTime:       startTime.UTC(),
		Broadcast:       comp.Broadcast,
		Provider:        line.Provider.Name,
		FormattedSpread: fmt.Sprintf("%s (%s) vs %s (%s)", f1, common.FormatOdds(float64(ml1)), f2, common.FormatOdds(float64(ml2))),
		HomeMoneyline:   &ml1,
		AwayMoneyline:   &ml2,
	}, true
}

func sportsBetLookupKey(gameID, compID string) string {
	if compID != "" {
		return gameID + ":" + compID
	}
	return gameID
}

func attachExistingSportsBets(db *gorm.DB, guildID string, sport string, base []SportsGameOption) []SportsGameOption {
	out := make([]SportsGameOption, len(base))
	copy(out, base)
	if db == nil || guildID == "" || len(out) == 0 {
		return out
	}

	sport = extService.NormalizeSportKey(sport)
	var existing []models.Bet
	var err error
	if sport == "cfb" {
		err = db.Where("cfbd_id IS NOT NULL AND guild_id = ? AND paid = 0", guildID).Find(&existing).Error
	} else if sport == "cbb" {
		err = db.Where("espn_id IS NOT NULL AND guild_id = ? AND paid = 0 AND (sport = '' OR sport = 'cbb' OR sport IS NULL)", guildID).Find(&existing).Error
	} else {
		err = db.Where("espn_id IS NOT NULL AND guild_id = ? AND paid = 0 AND sport = ?", guildID, sport).Find(&existing).Error
	}
	if err != nil {
		return out
	}

	atsMap := make(map[string]uint)
	mlMap := make(map[string]uint)
	for _, b := range existing {
		var gid, cid string
		if sport == "cfb" && b.CfbdID != nil {
			gid = *b.CfbdID
		} else if b.EspnID != nil {
			gid = *b.EspnID
			if b.ExternalSubID != nil {
				cid = *b.ExternalSubID
			}
		}
		if gid == "" {
			continue
		}
		key := sportsBetLookupKey(gid, cid)
		if b.Spread != nil {
			atsMap[key] = b.ID
		} else {
			mlMap[key] = b.ID
		}
	}

	for i := range out {
		key := sportsBetLookupKey(out[i].GameID, out[i].CompetitionID)
		if id, ok := atsMap[key]; ok {
			v := id
			out[i].ExistingATSBetID = &v
		}
		if id, ok := mlMap[key]; ok {
			v := id
			out[i].ExistingMLBetID = &v
		}
	}
	return out
}

func sortSportsGames(games []SportsGameOption) {
	sort.Slice(games, func(i, j int) bool {
		if games[i].IsCombat && games[j].IsCombat {
			if games[i].IsMainEvent != games[j].IsMainEvent {
				return games[i].IsMainEvent
			}
		}
		if !games[i].StartTime.Equal(games[j].StartTime) {
			return games[i].StartTime.Before(games[j].StartTime)
		}
		if games[i].AwayTeam != games[j].AwayTeam {
			return games[i].AwayTeam < games[j].AwayTeam
		}
		return games[i].HomeTeam < games[j].HomeTeam
	})
}

func tryCachedSportsGames(db *gorm.DB, guildID, sportKey string, now time.Time, forceRefresh bool) ([]SportsGameOption, bool) {
	sportsCacheMu.RLock()
	cached, ok := sportsGamesCache[sportKey]
	sportsCacheMu.RUnlock()
	if !ok || cached.fetchedAt.IsZero() {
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
		return attachExistingSportsBets(db, guildID, sportKey, filtered), true
	}
	return nil, false
}

// ListUpcomingSportsGames returns upcoming games/fights with live odds for any supported sport.
func ListUpcomingSportsGames(db *gorm.DB, guildID, sportKey string, forceRefresh bool) ([]SportsGameOption, error) {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		return nil, fmt.Errorf("unsupported sport: %s", sportKey)
	}
	if cfg.Key == "cfb" {
		return ListUpcomingCFBGames(db, guildID, forceRefresh)
	}
	if cfg.IsCombat {
		return listUpcomingUFCGames(db, guildID, cfg, forceRefresh)
	}
	return listUpcomingESPNTeamGames(db, guildID, cfg, forceRefresh)
}

// ListUpcomingCFBGames returns upcoming College Football games with live lines,
// strictly guarded to Aug–Feb so zero paid CFBD requests fire in the offseason.
func ListUpcomingCFBGames(db *gorm.DB, guildID string, forceRefresh bool) ([]SportsGameOption, error) {
	now := time.Now().UTC()
	if !extService.IsCFBInSeason(now) {
		return []SportsGameOption{}, nil
	}

	if res, ok := tryCachedSportsGames(db, guildID, "cfb", now, forceRefresh); ok {
		return res, nil
	}

	unlock := lockSportsKey(&sportsFetchMu, "cfb")
	defer unlock()
	now = time.Now().UTC()
	if res, ok := tryCachedSportsGames(db, guildID, "cfb", now, forceRefresh); ok {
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
	sportsGamesCache["cfb"] = sportsCacheEntry{games: games, fetchedAt: now}
	sportsCacheMu.Unlock()

	return attachExistingSportsBets(db, guildID, "cfb", games), nil
}

func collectESPNTeamGames(cfg extService.SportConfig, events []external.ESPN_Event, now time.Time) []SportsGameOption {
	if len(events) == 0 {
		return []SportsGameOption{}
	}

	type candidateEvent struct {
		event external.ESPN_Event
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
				if opt, ok := buildESPNTeamGameOption(cfg.Key, ev, picked, now); ok {
					games = append(games, *opt)
					continue
				}
			}
		}
		fallbackCandidates = append(fallbackCandidates, candidateEvent{event: ev})
	}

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
					compID := job.event.ID
					if len(job.event.Competitions) > 0 && job.event.Competitions[0].ID != "" {
						compID = job.event.Competitions[0].ID
					}
					linesList, linesErr := extService.GetESPNLines(cfg.Key, job.event.ID, compID)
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
					if opt, ok := buildESPNTeamGameOption(cfg.Key, job.event, picked, now); ok {
						mu.Lock()
						games = append(games, *opt)
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
	}

	return games
}

func listUpcomingESPNTeamGames(db *gorm.DB, guildID string, cfg extService.SportConfig, forceRefresh bool) ([]SportsGameOption, error) {
	now := time.Now().UTC()

	if res, ok := tryCachedSportsGames(db, guildID, cfg.Key, now, forceRefresh); ok {
		return res, nil
	}

	unlock := lockSportsKey(&sportsFetchMu, cfg.Key)
	defer unlock()
	now = time.Now().UTC()
	if res, ok := tryCachedSportsGames(db, guildID, cfg.Key, now, forceRefresh); ok {
		return res, nil
	}

	events, err := extService.GetESPNGames(cfg.Key)
	if err != nil {
		return nil, err
	}

	games := collectESPNTeamGames(cfg, events, now)

	// For daily-slate sports (NBA, MLB, NHL, CBB), if today's ET slate has no remaining
	// upcoming games with posted lines (e.g., late night after tipoff or an off-day),
	// check tomorrow's ET slate once so the user can already see and post tomorrow's matchups.
	if cfg.IsDaily && len(games) == 0 {
		tomorrow := extService.EasternDateString(now.AddDate(0, 0, 1))
		if tomorrowEvents, tErr := extService.GetESPNGamesByDate(cfg.Key, tomorrow); tErr == nil && len(tomorrowEvents) > 0 {
			games = collectESPNTeamGames(cfg, tomorrowEvents, now)
		}
	}

	sortSportsGames(games)

	sportsCacheMu.Lock()
	sportsGamesCache[cfg.Key] = sportsCacheEntry{games: games, fetchedAt: now}
	sportsCacheMu.Unlock()

	return attachExistingSportsBets(db, guildID, cfg.Key, games), nil
}

func listUpcomingUFCGames(db *gorm.DB, guildID string, cfg extService.SportConfig, forceRefresh bool) ([]SportsGameOption, error) {
	now := time.Now().UTC()

	if res, ok := tryCachedSportsGames(db, guildID, cfg.Key, now, forceRefresh); ok {
		return res, nil
	}

	unlock := lockSportsKey(&sportsFetchMu, cfg.Key)
	defer unlock()
	now = time.Now().UTC()
	if res, ok := tryCachedSportsGames(db, guildID, cfg.Key, now, forceRefresh); ok {
		return res, nil
	}

	events, err := extService.GetESPNGames(cfg.Key)
	if err != nil {
		return nil, err
	}

	type boutCandidate struct {
		event       external.ESPN_Event
		comp        external.ESPN_Comp
		isMainEvent bool
	}
	games := make([]SportsGameOption, 0)
	fallback := make([]boutCandidate, 0)

	for _, ev := range events {
		mainComp, hasMain := extService.PickUFCMainEventComp(ev)
		// Iterate reverse so main card appears first.
		for idx := len(ev.Competitions) - 1; idx >= 0; idx-- {
			comp := ev.Competitions[idx]
			if len(comp.Competitors) < 2 || !isPreGameESPNComp(comp) {
				continue
			}
			isMain := hasMain && comp.ID == mainComp.ID
			if embedded := extService.ESPNLinesFromScoreboardOdds(comp.Odds); len(embedded.Items) > 0 {
				if picked, pickErr := common.PickESPNLine(embedded); pickErr == nil && picked != nil {
					if opt, ok := buildUFCGameOption(ev, comp, isMain, picked, now); ok {
						games = append(games, *opt)
						continue
					}
				}
			}
			fallback = append(fallback, boutCandidate{event: ev, comp: comp, isMainEvent: isMain})
		}
	}

	if len(games) == 0 && len(fallback) > 0 {
		// Cap core odds requests to the top 10 bouts (main card + featured prelims) with low concurrency
		// so we stay well below ESPN WAF/rate-limit thresholds on sports.core.api.espn.com.
		if len(fallback) > 10 {
			fallback = fallback[:10]
		}
		const maxWorkers = 2
		jobs := make(chan boutCandidate, len(fallback))
		for _, c := range fallback {
			jobs <- c
		}
		close(jobs)

		var (
			wg          sync.WaitGroup
			mu          sync.Mutex
			coreBlocked atomic.Bool
		)
		workerCount := maxWorkers
		if len(fallback) < workerCount {
			workerCount = len(fallback)
		}
		for w := 0; w < workerCount; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobs {
					if coreBlocked.Load() {
						continue
					}
					linesList, linesErr := extService.GetESPNLines(cfg.Key, job.event.ID, job.comp.ID)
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
					if opt, ok := buildUFCGameOption(job.event, job.comp, job.isMainEvent, picked, now); ok {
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
	sportsGamesCache[cfg.Key] = sportsCacheEntry{games: games, fetchedAt: now}
	sportsCacheMu.Unlock()

	return attachExistingSportsBets(db, guildID, cfg.Key, games), nil
}

// ListUpcomingCBBGames returns today's upcoming Men's CBB games with live ESPN lines.
func ListUpcomingCBBGames(db *gorm.DB, guildID string, forceRefresh bool) ([]SportsGameOption, error) {
	return ListUpcomingSportsGames(db, guildID, "cbb", forceRefresh)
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

// CreateSportsBetForGuild creates an auto-closing/auto-resolving bet for any supported sport
// and posts it to the guild's configured betting channel.
func CreateSportsBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, sportKey, gameID, compID, betType string, isAdmin bool) (*models.Bet, error) {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		return nil, fmt.Errorf("unsupported sport: %s", sportKey)
	}
	if guild == nil || !guild.HasPremiumAccess() {
		return nil, ErrPremiumRequired
	}
	if cfg.Key == "cfb" {
		idInt, err := strconv.Atoi(strings.TrimSpace(gameID))
		if err != nil || idInt <= 0 {
			return nil, errors.New("valid CFB gameId is required")
		}
		return CreateCFBBetForGuild(s, db, guild, idInt, betType, isAdmin)
	}
	if cfg.IsCombat {
		return createUFCBetForGuild(s, db, guild, cfg, strings.TrimSpace(gameID), strings.TrimSpace(compID), isAdmin)
	}
	return createESPNTeamBetForGuild(s, db, guild, cfg, strings.TrimSpace(gameID), betType, isAdmin)
}

// CreateCFBBetForGuild creates an auto-closing/auto-resolving CFB bet (ATS or Moneyline)
// from the web portal and posts it to the guild's configured betting channel.
func CreateCFBBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, gameID int, betType string, isAdmin bool) (*models.Bet, error) {
	if guild == nil || !guild.HasPremiumAccess() {
		return nil, ErrPremiumRequired
	}
	if !extService.IsCFBInSeason(time.Now().UTC()) {
		return nil, extService.ErrCFBOffseason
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
		Sport:         "cfb",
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

func createESPNTeamBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, cfg extService.SportConfig, espnIDStr, betType string, isAdmin bool) (*models.Bet, error) {
	if guild == nil || !guild.HasPremiumAccess() {
		return nil, ErrPremiumRequired
	}
	channelID, err := resolveSportsBetChannel(guild)
	if err != nil {
		return nil, err
	}

	isML := strings.EqualFold(betType, "moneyline") || strings.EqualFold(betType, "ml")
	lockKey := fmt.Sprintf("%s:%s:%s:%v", guild.GuildID, cfg.Key, espnIDStr, isML)
	unlock := lockSportsBetCreation(lockKey)
	defer unlock()

	var existing models.Bet
	q := db.Where("espn_id = ? AND paid = 0 AND guild_id = ?", espnIDStr, guild.GuildID)
	if cfg.Key == "cbb" {
		q = q.Where("(sport = '' OR sport = 'cbb' OR sport IS NULL)")
	} else {
		q = q.Where("sport = ?", cfg.Key)
	}
	if isML {
		q = q.Where("spread IS NULL")
	} else {
		q = q.Where("spread IS NOT NULL")
	}
	if err := q.First(&existing).Error; err == nil && existing.ID > 0 {
		return &existing, ErrSportsBetAlreadyExists
	}

	ev, err := extService.GetESPNGame(cfg.Key, espnIDStr)
	if err != nil {
		return nil, err
	}
	if len(ev.Competitions) == 0 {
		return nil, errors.New("no competition data available for this game")
	}
	if !isPreGameESPNComp(ev.Competitions[0]) {
		return nil, errors.New("cannot create a bet for a game that has already started, been postponed, or finished")
	}

	compID := ev.Competitions[0].ID
	if compID == "" {
		compID = espnIDStr
	}
	linesList, err := extService.GetESPNLines(cfg.Key, espnIDStr, compID)
	if err != nil {
		return nil, err
	}
	line, err := common.PickESPNLine(linesList)
	if err != nil {
		return nil, err
	}

	gameStartTime, err := parseCBBGameStartTime(ev.Date)
	if err != nil {
		return nil, err
	}
	if !isFutureCBBGame(gameStartTime) {
		return nil, errors.New("cannot create a bet for a game that has already started or finished")
	}

	homeTeam, awayTeam, _, _ := extractESPNTeamsAndRanks(cfg.Key, ev, line)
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
		if cfg.IsSoccer {
			dH, dA, ok := DeriveTwoWayMoneylineOdds(odds1, odds2)
			if !ok {
				return nil, errors.New("moneyline odds are not available for this match")
			}
			odds1, odds2 = dH, dA
		}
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
	if cfg.IsSoccer {
		desc = fmt.Sprintf("%s vs %s (%s)", homeTeam, awayTeam, formattedTime)
		if isML {
			desc += "\n- Draw = Refund"
		}
	}
	if bcast := strings.TrimSpace(ev.Competitions[0].Broadcast); bcast != "" {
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
		Sport:         cfg.Key,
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

	postSportsBetToDiscord(s, db, channelID, cfg.DisplayName, &bet)
	return &bet, nil
}

func createUFCBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, cfg extService.SportConfig, eventID, compID string, isAdmin bool) (*models.Bet, error) {
	if guild == nil || !guild.HasPremiumAccess() {
		return nil, ErrPremiumRequired
	}
	channelID, err := resolveSportsBetChannel(guild)
	if err != nil {
		return nil, err
	}
	if eventID == "" {
		return nil, errors.New("valid UFC event ID is required")
	}

	ev, err := extService.GetESPNGame(cfg.Key, eventID)
	if err != nil {
		return nil, err
	}
	var targetComp *external.ESPN_Comp
	if compID != "" {
		for idx := range ev.Competitions {
			if ev.Competitions[idx].ID == compID {
				targetComp = &ev.Competitions[idx]
				break
			}
		}
	} else if mainComp, ok := extService.PickUFCMainEventComp(ev); ok {
		targetComp = &mainComp
		compID = mainComp.ID
	}
	if targetComp == nil {
		return nil, errors.New("unable to find that UFC bout")
	}
	if !isPreGameESPNComp(*targetComp) {
		return nil, errors.New("cannot create a bet for a fight that has already started or finished")
	}

	lockKey := fmt.Sprintf("%s:mma:%s:%s:ml", guild.GuildID, eventID, compID)
	unlock := lockSportsBetCreation(lockKey)
	defer unlock()

	var existing models.Bet
	if err := db.Where("espn_id = ? AND external_sub_id = ? AND sport = 'mma' AND paid = 0 AND guild_id = ?", eventID, compID, guild.GuildID).
		First(&existing).Error; err == nil && existing.ID > 0 {
		return &existing, ErrSportsBetAlreadyExists
	}

	linesList, err := extService.GetESPNLines(cfg.Key, eventID, compID)
	if err != nil {
		return nil, err
	}
	line, err := common.PickESPNLine(linesList)
	if err != nil {
		return nil, err
	}

	dateStr := targetComp.Date
	if strings.TrimSpace(dateStr) == "" {
		dateStr = targetComp.StartDate
	}
	if strings.TrimSpace(dateStr) == "" {
		dateStr = ev.Date
	}
	startTime, err := parseCBBGameStartTime(dateStr)
	if err != nil {
		return nil, err
	}
	if !isFutureCBBGame(startTime) {
		return nil, errors.New("cannot create a bet for a fight that has already started or finished")
	}

	f1, f2, ml1, ml2 := extractUFCFightersAndOdds(*targetComp, line)
	if f1 == "" || f2 == "" || ml1 == 0 || ml2 == 0 {
		return nil, errors.New("moneyline odds are not available for this fight")
	}

	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	formattedTime := startTime.In(loc).Format("Mon 03:04 pm MST")
	eventPrefix := strings.TrimSpace(ev.Name)
	desc := fmt.Sprintf("%s vs %s (%s)", f1, f2, formattedTime)
	if eventPrefix != "" {
		desc = fmt.Sprintf("%s: %s vs %s (%s)", eventPrefix, f1, f2, formattedTime)
	}
	if wt := strings.TrimSpace(targetComp.Type.Text); wt != "" {
		desc += fmt.Sprintf("\n- %s", wt)
	}

	subID := compID
	bet := models.Bet{
		Description:   desc,
		Option1:       f1,
		Option2:       f2,
		Odds1:         ml1,
		Odds2:         ml2,
		Active:        true,
		GuildID:       guild.GuildID,
		ChannelID:     channelID,
		Sport:         "mma",
		GameStartDate: &startTime,
		EspnID:        &eventID,
		ExternalSubID: &subID,
		AdminCreated:  isAdmin,
		Spread:        nil,
	}
	if err := db.Create(&bet).Error; err != nil {
		return nil, err
	}

	postSportsBetToDiscord(s, db, channelID, "UFC", &bet)
	return &bet, nil
}

// CreateCBBBetForGuild creates an auto-closing/auto-resolving CBB bet (ATS or Moneyline)
// from the web portal and posts it to the guild's configured betting channel.
func CreateCBBBetForGuild(s *discordgo.Session, db *gorm.DB, guild *models.Guild, gameID int, betType string, isAdmin bool) (*models.Bet, error) {
	return CreateSportsBetForGuild(s, db, guild, "cbb", strconv.Itoa(gameID), "", betType, isAdmin)
}

// AutoCreateSportsBet is used by scheduled team/UFC subscription jobs to post Spread (team sports)
// or Moneyline (UFC Main Event) bets straight to the guild's Betting Payout Channel.
func AutoCreateSportsBet(s *discordgo.Session, db *gorm.DB, guild *models.Guild, sportKey, gameID, compID string) error {
	if guild == nil || !guild.HasPremiumAccess() {
		return ErrPremiumRequired
	}
	if strings.TrimSpace(guild.BetChannelID) == "" {
		return fmt.Errorf("no betting channel configured for guild %s", guild.GuildID)
	}
	betType := "ats"
	if extService.NormalizeSportKey(sportKey) == "mma" {
		betType = "moneyline"
	}
	_, err := CreateSportsBetForGuild(s, db, guild, sportKey, gameID, compID, betType, true)
	if errors.Is(err, ErrSportsBetAlreadyExists) {
		return nil
	}
	return err
}

type SportsBracketMatchLinePreview struct {
	Available        bool       `json:"available"`
	Reason           string     `json:"reason,omitempty"`
	Sport            string     `json:"sport"`
	GameID           string     `json:"gameId"`
	HomeTeam         string     `json:"homeTeam,omitempty"`
	AwayTeam         string     `json:"awayTeam,omitempty"`
	StartTime        *time.Time `json:"startTime,omitempty"`
	Provider         string     `json:"provider,omitempty"`
	HasSpread        bool       `json:"hasSpread"`
	Spread           *float64   `json:"spread,omitempty"`
	FormattedSpread  string     `json:"formattedSpread,omitempty"`
	HomeSpreadOption string     `json:"homeSpreadOption,omitempty"`
	AwaySpreadOption string     `json:"awaySpreadOption,omitempty"`
	HomeSpreadOdds   int        `json:"homeSpreadOdds,omitempty"`
	AwaySpreadOdds   int        `json:"awaySpreadOdds,omitempty"`
	HasMoneyline     bool       `json:"hasMoneyline"`
	HomeMoneyline    *int       `json:"homeMoneyline,omitempty"`
	AwayMoneyline    *int       `json:"awayMoneyline,omitempty"`
	ExistingATSBetID *uint      `json:"existingAtsBetId,omitempty"`
	ExistingMLBetID  *uint      `json:"existingMlBetId,omitempty"`
}

func normalizeSportsTeamKey(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(lower))
	lastSpace := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
		} else if r == ' ' || r == '-' || r == '/' {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	tokens := strings.Fields(b.String())
	for i := range tokens {
		if i > 0 && tokens[i] == "st" {
			tokens[i] = "state"
		}
	}
	joined := strings.Join(tokens, " ")
	switch joined {
	case "miami fl", "miami hurricanes":
		return "miami"
	case "ole miss", "mississippi":
		return "ole miss"
	case "uconn", "connecticut":
		return "uconn"
	case "umass", "massachusetts":
		return "umass"
	case "pitt", "pittsburgh":
		return "pitt"
	}
	return joined
}

func matchSportsTeamNames(a, b string) bool {
	na := normalizeSportsTeamKey(a)
	nb := normalizeSportsTeamKey(b)
	return na != "" && nb != "" && na == nb
}

// ResolveCFBDGameForBracketMatch locates a College Football game in PerfectFall/CFBD
// matching either the external game ID directly or the unordered team pair.
func ResolveCFBDGameForBracketMatch(db *gorm.DB, guildID, externalGameID, team1Name, team2Name string) (*SportsGameOption, error) {
	games, err := ListUpcomingCFBGames(db, guildID, false)
	if err != nil {
		return nil, err
	}
	extID := strings.TrimSpace(externalGameID)
	for i := range games {
		if extID != "" && games[i].GameID == extID {
			g := games[i]
			return &g, nil
		}
	}
	if strings.TrimSpace(team1Name) == "" || strings.TrimSpace(team2Name) == "" {
		return nil, nil
	}
	for i := range games {
		h, a := games[i].HomeTeam, games[i].AwayTeam
		if (matchSportsTeamNames(h, team1Name) && matchSportsTeamNames(a, team2Name)) ||
			(matchSportsTeamNames(h, team2Name) && matchSportsTeamNames(a, team1Name)) {
			g := games[i]
			return &g, nil
		}
	}
	return nil, nil
}

// GetSportsBracketMatchLinePreview returns live pre-game ATS & Moneyline lines for an Official Sports bracket matchup.
func GetSportsBracketMatchLinePreview(db *gorm.DB, guildID, sportKey, externalGameID, team1Name, team2Name string) SportsBracketMatchLinePreview {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     sportKey,
			GameID:    externalGameID,
			Reason:    fmt.Sprintf("Unsupported sport: %s", sportKey),
		}
	}

	if cfg.Key == "cfb" {
		if !extService.IsCFBInSeason(time.Now().UTC()) {
			return SportsBracketMatchLinePreview{
				Available: false,
				Sport:     "cfb",
				GameID:    externalGameID,
				Reason:    extService.ErrCFBOffseason.Error(),
			}
		}
		gameOpt, err := ResolveCFBDGameForBracketMatch(db, guildID, externalGameID, team1Name, team2Name)
		if err != nil {
			return SportsBracketMatchLinePreview{
				Available: false,
				Sport:     "cfb",
				GameID:    externalGameID,
				Reason:    fmt.Sprintf("CFBD lines unavailable right now: %v", err),
			}
		}
		if gameOpt == nil {
			return SportsBracketMatchLinePreview{
				Available: false,
				Sport:     "cfb",
				GameID:    externalGameID,
				Reason:    "Lines not available yet from CFBD",
			}
		}
		st := gameOpt.StartTime
		return SportsBracketMatchLinePreview{
			Available:        true,
			Sport:            "cfb",
			GameID:           gameOpt.GameID,
			HomeTeam:         gameOpt.HomeTeam,
			AwayTeam:         gameOpt.AwayTeam,
			StartTime:        &st,
			Provider:         gameOpt.Provider,
			HasSpread:        gameOpt.Spread != nil,
			Spread:           gameOpt.Spread,
			FormattedSpread:  gameOpt.FormattedSpread,
			HomeSpreadOption: gameOpt.HomeSpreadOption,
			AwaySpreadOption: gameOpt.AwaySpreadOption,
			HomeSpreadOdds:   gameOpt.HomeSpreadOdds,
			AwaySpreadOdds:   gameOpt.AwaySpreadOdds,
			HasMoneyline:     gameOpt.HomeMoneyline != nil && gameOpt.AwayMoneyline != nil,
			HomeMoneyline:    gameOpt.HomeMoneyline,
			AwayMoneyline:    gameOpt.AwayMoneyline,
			ExistingATSBetID: gameOpt.ExistingATSBetID,
			ExistingMLBetID:  gameOpt.ExistingMLBetID,
		}
	}

	extID := strings.TrimSpace(externalGameID)
	if extID == "" {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			Reason:    "ESPN has not scheduled a game for this matchup yet",
		}
	}

	ev, err := extService.GetESPNGame(cfg.Key, extID)
	if err != nil || len(ev.Competitions) == 0 {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			Reason:    "Game details not available from ESPN yet",
		}
	}
	if !isPreGameESPNComp(ev.Competitions[0]) {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			Reason:    "This game has already started, been postponed, or finished",
		}
	}
	startTime, parseErr := parseCBBGameStartTime(ev.Date)
	if parseErr != nil || !isFutureCBBGame(startTime) {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			Reason:    "This game has already started or finished",
		}
	}

	compID := ev.Competitions[0].ID
	if compID == "" {
		compID = extID
	}
	linesList, err := extService.GetESPNLines(cfg.Key, extID, compID)
	if err != nil {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			StartTime: &startTime,
			Reason:    "Betting lines are not posted on ESPN for this game yet",
		}
	}
	line, err := common.PickESPNLine(linesList)
	if err != nil || line == nil {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			StartTime: &startTime,
			Reason:    "Betting lines are not posted on ESPN for this game yet",
		}
	}

	opt, ok := buildESPNTeamGameOption(cfg.Key, ev, line, time.Now().UTC())
	if !ok || opt == nil {
		return SportsBracketMatchLinePreview{
			Available: false,
			Sport:     cfg.Key,
			GameID:    extID,
			StartTime: &startTime,
			Reason:    "No spread or moneyline odds are available for this game yet",
		}
	}

	attached := attachExistingSportsBets(db, guildID, cfg.Key, []SportsGameOption{*opt})
	resOpt := attached[0]
	st := resOpt.StartTime
	return SportsBracketMatchLinePreview{
		Available:        true,
		Sport:            cfg.Key,
		GameID:           extID,
		HomeTeam:         resOpt.HomeTeam,
		AwayTeam:         resOpt.AwayTeam,
		StartTime:        &st,
		Provider:         resOpt.Provider,
		HasSpread:        resOpt.Spread != nil,
		Spread:           resOpt.Spread,
		FormattedSpread:  resOpt.FormattedSpread,
		HomeSpreadOption: resOpt.HomeSpreadOption,
		AwaySpreadOption: resOpt.AwaySpreadOption,
		HomeSpreadOdds:   resOpt.HomeSpreadOdds,
		AwaySpreadOdds:   resOpt.AwaySpreadOdds,
		HasMoneyline:     resOpt.HomeMoneyline != nil && resOpt.AwayMoneyline != nil,
		HomeMoneyline:    resOpt.HomeMoneyline,
		AwayMoneyline:    resOpt.AwayMoneyline,
		ExistingATSBetID: resOpt.ExistingATSBetID,
		ExistingMLBetID:  resOpt.ExistingMLBetID,
	}
}
