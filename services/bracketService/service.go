package bracketService

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/messageService"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	showdownCloseMu sync.Mutex
	openMatchBetMu  sync.Mutex
)

type CreateBracketEntrantInput struct {
	Name            string  `json:"name"`
	DiscordID       *string `json:"discordId,omitempty"`
	WatchlistItemID *uint   `json:"watchlistItemId,omitempty"`
	ImageURL        string  `json:"imageUrl,omitempty"`
}

type CreateBracketRequest struct {
	Title                string                      `json:"title"`
	Description          string                      `json:"description"`
	Mode                 string                      `json:"mode"`
	SeedMethod           string                      `json:"seedMethod"`
	ChannelID            string                      `json:"channelId"`
	RoundDurationMinutes int                         `json:"roundDurationMinutes"`
	TiebreakMode         string                      `json:"tiebreakMode"`
	ChallengeEnabled     bool                        `json:"challengeEnabled"`
	ChallengeEntryFee    float64                     `json:"challengeEntryFee"`
	ChallengePrize       float64                     `json:"challengePrize"`
	Entrants             []CreateBracketEntrantInput `json:"entrants"`
	WatchlistListID      uint                        `json:"watchlistListId"`
	WatchlistLimit       int                         `json:"watchlistLimit"`
	WatchlistSort        string                      `json:"watchlistSort"`
}

type BracketBetSummaryDTO struct {
	ID            uint     `json:"id"`
	Active        bool     `json:"active"`
	Paid          bool     `json:"paid"`
	Option1       string   `json:"option1"`
	Option2       string   `json:"option2"`
	Odds1         int      `json:"odds1"`
	Odds2         int      `json:"odds2"`
	Spread        *float64 `json:"spread,omitempty"`
	IsMultiOption bool     `json:"isMultiOption"`
}

type BracketEntrantDTO struct {
	ID              uint    `json:"id"`
	Seed            int     `json:"seed"`
	Name            string  `json:"name"`
	DiscordID       *string `json:"discordId,omitempty"`
	WatchlistItemID *uint   `json:"watchlistItemId,omitempty"`
	ImageURL        string  `json:"imageUrl,omitempty"`
	EliminatedRound *int    `json:"eliminatedRound,omitempty"`
	Region          string  `json:"region,omitempty"`
	ConferenceSeed  int     `json:"conferenceSeed,omitempty"`
	ExternalTeamID  string  `json:"externalTeamId,omitempty"`
}

type BracketMatchDTO struct {
	ID             uint                  `json:"id"`
	Round          int                   `json:"round"`
	RoundLabel     string                `json:"roundLabel"`
	MatchNumber    int                   `json:"matchNumber"`
	Entrant1ID     *uint                 `json:"entrant1Id,omitempty"`
	Entrant2ID     *uint                 `json:"entrant2Id,omitempty"`
	WinnerID       *uint                 `json:"winnerId,omitempty"`
	Status         string                `json:"status"`
	BetID          *uint                 `json:"betId,omitempty"`
	Bet            *BracketBetSummaryDTO `json:"bet,omitempty"`
	SpreadBetID    *uint                 `json:"spreadBetId,omitempty"`
	SpreadBet      *BracketBetSummaryDTO `json:"spreadBet,omitempty"`
	ExternalGameID string                `json:"externalGameId,omitempty"`
	SuggestedOdds1 int                   `json:"suggestedOdds1"`
	SuggestedOdds2 int                   `json:"suggestedOdds2"`
	Votes1         int                   `json:"votes1"`
	Votes2         int                   `json:"votes2"`
	MyVote         int                   `json:"myVote,omitempty"`
	ClosedAt       *time.Time            `json:"closedAt,omitempty"`
	Region         string                `json:"region,omitempty"`
	SeriesBestOf   int                   `json:"seriesBestOf,omitempty"`
	SeriesWins1    int                   `json:"seriesWins1,omitempty"`
	SeriesWins2    int                   `json:"seriesWins2,omitempty"`
}

type BracketChallengeEntryDTO struct {
	UserDiscordID string          `json:"userDiscordId"`
	Username      string          `json:"username"`
	Picks         map[string]uint `json:"picks,omitempty"`
	Score         int             `json:"score"`
	CorrectPicks  int             `json:"correctPicks"`
	MaxPossible   int             `json:"maxPossible"`
	EntryFeePaid  float64         `json:"entryFeePaid"`
	PayoutAwarded float64         `json:"payoutAwarded"`
	Won           bool            `json:"won"`
}

type BracketSummaryDTO struct {
	ID                   uint       `json:"id"`
	Title                string     `json:"title"`
	Description          string     `json:"description"`
	Mode                 string     `json:"mode"`
	Status               string     `json:"status"`
	BracketSize          int        `json:"bracketSize"`
	TotalRounds          int        `json:"totalRounds"`
	CurrentRound         int        `json:"currentRound"`
	EntrantCount         int        `json:"entrantCount"`
	ChannelID            string     `json:"channelId"`
	RoundDurationMinutes int        `json:"roundDurationMinutes"`
	CurrentRoundEndsAt   *time.Time `json:"currentRoundEndsAt,omitempty"`
	TiebreakMode         string     `json:"tiebreakMode"`
	FuturesBetID         *uint      `json:"futuresBetId,omitempty"`
	ChallengeEnabled     bool       `json:"challengeEnabled"`
	ChallengeEntryFee    float64    `json:"challengeEntryFee"`
	ChallengePrize       float64    `json:"challengePrize"`
	WinnerEntrantID      *uint      `json:"winnerEntrantId,omitempty"`
	WinnerName           string     `json:"winnerName,omitempty"`
	CreatedAt            time.Time  `json:"createdAt"`
	CompletedAt          *time.Time `json:"completedAt,omitempty"`
	SportsTemplateID     *uint      `json:"sportsTemplateId,omitempty"`
	SportKey             string     `json:"sportKey,omitempty"`
	AutoLockAt           *time.Time `json:"autoLockAt,omitempty"`
	ReseedDivisional     bool       `json:"reseedDivisional,omitempty"`
	HasRegions           bool       `json:"hasRegions,omitempty"`
}

type BracketDetailDTO struct {
	Bracket              BracketSummaryDTO          `json:"bracket"`
	Entrants             []BracketEntrantDTO        `json:"entrants"`
	Matches              []BracketMatchDTO          `json:"matches"`
	FuturesBet           *BracketBetSummaryDTO      `json:"futuresBet,omitempty"`
	AliveCount           int                        `json:"aliveCount"`
	CanOpenFutures       bool                       `json:"canOpenFutures"`
	SuggestedEqualOdds   map[uint]int               `json:"suggestedEqualOdds"`
	SuggestedSeedOdds    map[uint]int               `json:"suggestedSeedOdds"`
	ChallengeEntries     []BracketChallengeEntryDTO `json:"challengeEntries"`
	MyChallengeEntry     *BracketChallengeEntryDTO  `json:"myChallengeEntry,omitempty"`
	ChallengeLocked      bool                       `json:"challengeLocked"`
}

func effectiveEntrantSeed(e models.BracketEntrant) int {
	if e.ConferenceSeed > 0 {
		return e.ConferenceSeed
	}
	return e.Seed
}

func truncateStr(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func buildEntrantsFromWatchlist(db *gorm.DB, guildID string, listID uint, limit int, sortMode string) ([]CreateBracketEntrantInput, error) {
	if listID == 0 {
		return nil, errors.New("please select a watchlist to import from")
	}
	var list models.WatchlistList
	if err := db.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, guildID, false).First(&list).Error; err != nil {
		return nil, errors.New("watchlist not found")
	}
	var items []models.WatchlistItem
	if err := db.Where("list_id = ?", list.ID).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	if len(items) < 4 {
		return nil, fmt.Errorf("watchlist **%s** needs at least 4 titles to seed a bracket (has %d)", list.Name, len(items))
	}

	out := make([]CreateBracketEntrantInput, 0, len(items))
	if sortMode == "rating" {
		itemIDs := make([]uint, 0, len(items))
		for _, it := range items {
			itemIDs = append(itemIDs, it.ID)
		}
		var ratings []models.WatchlistRating
		db.Where("watchlist_item_id IN ?", itemIDs).Find(&ratings)
		sums := make(map[uint]float64)
		cnts := make(map[uint]int)
		for _, r := range ratings {
			sums[r.WatchlistItemID] += r.Score
			cnts[r.WatchlistItemID]++
		}
		scoreFor := func(it models.WatchlistItem) float64 {
			if c := cnts[it.ID]; c > 0 {
				return sums[it.ID] / float64(c)
			}
			return it.ExternalRating
		}
		sort.SliceStable(items, func(i, j int) bool {
			return scoreFor(items[i]) > scoreFor(items[j])
		})
	}

	for _, it := range items {
		idCopy := it.ID
		out = append(out, CreateBracketEntrantInput{
			Name:            truncateStr(it.Title, 100),
			WatchlistItemID: &idCopy,
			ImageURL:        strings.TrimSpace(it.PosterURL),
		})
	}
	if sortMode != "rating" {
		if err := cryptoShuffleEntrantInputs(out); err != nil {
			return nil, err
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func CreateBracket(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	actorID string,
	actorName string,
	req CreateBracketRequest,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	title := truncateStr(req.Title, 120)
	if title == "" {
		return nil, errors.New("bracket title is required")
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != models.BracketModePlayer && mode != models.BracketModeShowdown {
		mode = models.BracketModeShowdown
	}
	seedMethod := strings.ToLower(strings.TrimSpace(req.SeedMethod))
	if seedMethod != models.BracketSeedRandom && seedMethod != models.BracketSeedManual && seedMethod != models.BracketSeedWatchlist {
		seedMethod = models.BracketSeedRandom
	}
	tiebreak := strings.ToLower(strings.TrimSpace(req.TiebreakMode))
	if tiebreak != models.BracketTiebreakCoinFlip {
		tiebreak = models.BracketTiebreakHigherSeed
	}

	entrantsIn := req.Entrants
	if len(entrantsIn) == 0 && req.WatchlistListID > 0 {
		limit := req.WatchlistLimit
		if limit <= 0 {
			limit = 8
		}
		if limit > 32 {
			limit = 32
		}
		var err error
		entrantsIn, err = buildEntrantsFromWatchlist(db, guild.GuildID, req.WatchlistListID, limit, req.WatchlistSort)
		if err != nil {
			return nil, err
		}
	}

	cleanEntrants := make([]CreateBracketEntrantInput, 0, len(entrantsIn))
	for _, e := range entrantsIn {
		name := truncateStr(e.Name, 100)
		if name == "" {
			continue
		}
		imgURL := strings.TrimSpace(e.ImageURL)
		if imgURL != "" && !strings.HasPrefix(imgURL, "https://") && !strings.HasPrefix(imgURL, "http://") {
			imgURL = ""
		}
		if len([]rune(imgURL)) > 512 {
			imgURL = ""
		}
		cleanEntrants = append(cleanEntrants, CreateBracketEntrantInput{
			Name:            name,
			DiscordID:       e.DiscordID,
			WatchlistItemID: e.WatchlistItemID,
			ImageURL:        imgURL,
		})
	}
	if len(cleanEntrants) < 4 || len(cleanEntrants) > 32 {
		return nil, errors.New("brackets require between 4 and 32 entrants")
	}
	if len(cleanEntrants) > 8 && !guild.HasPremiumAccess() {
		return nil, errors.New("brackets with 9–32 entrants require PerfectOdds Pro")
	}
	if req.ChallengeEnabled && !guild.HasPremiumAccess() {
		return nil, errors.New("Bracket Challenge requires PerfectOdds Pro")
	}
	if req.ChallengeEntryFee < 0 || req.ChallengePrize < 0 || math.IsNaN(req.ChallengeEntryFee) || math.IsNaN(req.ChallengePrize) {
		return nil, errors.New("challenge fee and prize cannot be negative")
	}
	if req.RoundDurationMinutes != 0 && (req.RoundDurationMinutes < 5 || req.RoundDurationMinutes > 10080) {
		return nil, errors.New("round timer must be 0 (manual) or between 5 minutes and 7 days")
	}

	if seedMethod == models.BracketSeedRandom {
		if err := cryptoShuffleEntrantInputs(cleanEntrants); err != nil {
			return nil, err
		}
	}

	channelID := strings.TrimSpace(req.ChannelID)
	if channelID == "" {
		channelID = guild.BetChannelID
	}
	if channelID == "" && mode == models.BracketModeShowdown {
		channelID = guild.WatchlistChannelID
	}

	bracketSize := NextPowerOfTwo(len(cleanEntrants))
	totalRounds := TotalRoundsForSize(bracketSize)
	startActive := !req.ChallengeEnabled

	initialStatus := models.BracketStatusActive
	var roundEndsAt *time.Time
	if !startActive {
		initialStatus = models.BracketStatusOpen
	} else if mode == models.BracketModeShowdown && req.RoundDurationMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(req.RoundDurationMinutes) * time.Minute)
		roundEndsAt = &t
	}

	bracket := models.Bracket{
		GuildID:              guild.GuildID,
		Title:                title,
		Description:          truncateStr(req.Description, 500),
		Mode:                 mode,
		Status:               initialStatus,
		SeedMethod:           seedMethod,
		BracketSize:          bracketSize,
		TotalRounds:          totalRounds,
		CurrentRound:         1,
		ChannelID:            channelID,
		CreatedByDiscordID:   actorID,
		CreatedByName:        actorName,
		RoundDurationMinutes: req.RoundDurationMinutes,
		CurrentRoundEndsAt:   roundEndsAt,
		TiebreakMode:         tiebreak,
		ChallengeEnabled:     req.ChallengeEnabled,
		ChallengeEntryFee:    math.Round(req.ChallengeEntryFee*10) / 10,
		ChallengePrize:       math.Round(req.ChallengePrize*10) / 10,
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&bracket).Error; err != nil {
			return err
		}
		entrants := make([]models.BracketEntrant, 0, len(cleanEntrants))
		for idx, e := range cleanEntrants {
			entrants = append(entrants, models.BracketEntrant{
				BracketID:       bracket.ID,
				Seed:            idx + 1,
				Name:            e.Name,
				DiscordID:       e.DiscordID,
				WatchlistItemID: e.WatchlistItemID,
				ImageURL:        e.ImageURL,
			})
		}
		if err := tx.Create(&entrants).Error; err != nil {
			return err
		}
		matches := BuildInitialMatches(bracket.ID, entrants, bracketSize, startActive)
		if err := tx.Create(&matches).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s != nil && channelID != "" {
		postBracketCreatedEmbed(s, guild, &bracket, len(cleanEntrants))
		if startActive && mode == models.BracketModeShowdown {
			postShowdownRoundVoteCards(s, db, guild, &bracket)
		}
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
}

func StartBracketRound1(s *discordgo.Session, db *gorm.DB, guild *models.Guild, bracketID uint) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	var bracket models.Bracket
	now := time.Now().UTC()

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).
			First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if bracket.Status != models.BracketStatusOpen {
			return errors.New("bracket is already started or completed")
		}

		var roundEndsAt *time.Time
		if bracket.Mode == models.BracketModeShowdown && bracket.RoundDurationMinutes > 0 {
			t := now.Add(time.Duration(bracket.RoundDurationMinutes) * time.Minute)
			roundEndsAt = &t
		}
		bracket.Status = models.BracketStatusActive
		bracket.ChallengeLockedAt = &now
		bracket.CurrentRoundEndsAt = roundEndsAt

		if err := tx.Save(&bracket).Error; err != nil {
			return err
		}

		if err := tx.Model(&models.BracketMatch{}).
			Where("bracket_id = ? AND round = 1 AND status = ? AND entrant1_id IS NOT NULL AND entrant2_id IS NOT NULL",
				bracket.ID, models.BracketMatchStatusPending).
			Update("status", models.BracketMatchStatusOpen).Error; err != nil {
			return err
		}
		if bracket.Mode == models.BracketModePlayer {
			if err := tx.Model(&models.BracketMatch{}).
				Where("bracket_id = ? AND round = 2 AND status = ? AND entrant1_id IS NOT NULL AND entrant2_id IS NOT NULL",
					bracket.ID, models.BracketMatchStatusPending).
				Update("status", models.BracketMatchStatusOpen).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s != nil && bracket.Mode == models.BracketModeShowdown && bracket.ChannelID != "" {
		postShowdownRoundVoteCards(s, db, guild, &bracket)
	}
	return GetBracketDetail(db, guild.GuildID, bracket.ID, "")
}

func CastMatchVote(s *discordgo.Session, db *gorm.DB, guild *models.Guild, bracketID uint, matchID uint, userID string, choice int) (*models.BracketMatch, error) {
	if db == nil || guild == nil || strings.TrimSpace(userID) == "" {
		return nil, errors.New("invalid vote request")
	}
	if choice != 1 && choice != 2 {
		return nil, errors.New("choice must be 1 or 2")
	}

	var bracket models.Bracket
	var match models.BracketMatch
	var isNewVote bool
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if bracket.Mode != models.BracketModeShowdown || bracket.Status != models.BracketStatusActive {
			return errors.New("this bracket is not accepting Showdown votes")
		}
		if bracket.CurrentRoundEndsAt != nil && !time.Now().UTC().Before(*bracket.CurrentRoundEndsAt) {
			return errors.New("voting for this round has ended")
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND bracket_id = ?", matchID, bracket.ID).
			First(&match).Error; err != nil {
			return errors.New("matchup not found")
		}
		if match.Status != models.BracketMatchStatusOpen || match.Entrant1ID == nil || match.Entrant2ID == nil {
			return errors.New("voting is closed for this matchup")
		}

		var vote models.BracketVote
		res := tx.Where("match_id = ? AND user_discord_id = ?", match.ID, userID).First(&vote)
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			isNewVote = true
			vote = models.BracketVote{
				BracketID:     bracket.ID,
				MatchID:       match.ID,
				UserDiscordID: userID,
				Choice:        choice,
			}
			if err := tx.Create(&vote).Error; err != nil {
				return err
			}
		} else if res.Error != nil {
			return res.Error
		} else if vote.Choice != choice {
			if err := tx.Model(&vote).Update("choice", choice).Error; err != nil {
				return err
			}
		}

		var c1, c2 int64
		tx.Model(&models.BracketVote{}).Where("match_id = ? AND choice = 1", match.ID).Count(&c1)
		tx.Model(&models.BracketVote{}).Where("match_id = ? AND choice = 2", match.ID).Count(&c2)
		match.Votes1 = int(c1)
		match.Votes2 = int(c2)
		return tx.Model(&match).Updates(map[string]any{"votes1": match.Votes1, "votes2": match.Votes2}).Error
	})
	if err != nil {
		return nil, err
	}

	if isNewVote {
		economyService.RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventBracketVoted, 1)
	}

	if s != nil && match.DiscordMessageID != nil && *match.DiscordMessageID != "" && bracket.ChannelID != "" {
		updateShowdownMatchDiscordCard(s, db, guild, &bracket, &match, false)
	}
	return &match, nil
}

func AdvanceMatchWinner(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	matchID uint,
	winnerEntrantID uint,
	actorID string,
	actorName string,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}

	var bracket models.Bracket
	var match models.BracketMatch
	var roundAdvancedTo int
	var completedBracket bool
	var championEntrant models.BracketEntrant
	var settleMatchBetID uint
	var settleMatchWinOption int
	var settleFuturesBetID uint
	var settleFuturesWinOption int
	var challengeWinners []string
	var challengeTopScore int
	var challengeEachPrize float64

	now := time.Now().UTC()

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).
			First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if bracket.Status != models.BracketStatusActive {
			return errors.New("bracket must be active to advance a winner")
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND bracket_id = ?", matchID, bracket.ID).
			First(&match).Error; err != nil {
			return errors.New("matchup not found")
		}
		if match.Status == models.BracketMatchStatusCompleted || match.Status == models.BracketMatchStatusBye {
			return errors.New("matchup is already completed")
		}
		if match.Entrant1ID == nil || match.Entrant2ID == nil {
			return errors.New("both entrants must be determined before advancing")
		}

		var loserID uint
		switch winnerEntrantID {
		case *match.Entrant1ID:
			loserID = *match.Entrant2ID
			settleMatchWinOption = 1
		case *match.Entrant2ID:
			loserID = *match.Entrant1ID
			settleMatchWinOption = 2
		default:
			return errors.New("selected winner is not part of this matchup")
		}

		match.Status = models.BracketMatchStatusCompleted
		wCopy := winnerEntrantID
		match.WinnerID = &wCopy
		match.ClosedAt = &now
		if err := tx.Save(&match).Error; err != nil {
			return err
		}

		elimRound := match.Round
		if err := tx.Model(&models.BracketEntrant{}).
			Where("id = ? AND bracket_id = ?", loserID, bracket.ID).
			Update("eliminated_round", &elimRound).Error; err != nil {
			return err
		}

		if match.BetID != nil && *match.BetID > 0 {
			var linkedBet models.Bet
			if tx.Select("id, espn_id, cfbd_id, spread").First(&linkedBet, *match.BetID).Error == nil &&
				linkedBet.EspnID == nil && linkedBet.CfbdID == nil && linkedBet.Spread == nil {
				settleMatchBetID = *match.BetID
			}
		}

		if match.Round < bracket.TotalRounds {
			nextRound := match.Round + 1
			nextMatchNum := (match.MatchNumber + 1) / 2
			var parent models.BracketMatch
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("bracket_id = ? AND round = ? AND match_number = ?", bracket.ID, nextRound, nextMatchNum).
				First(&parent).Error; err != nil {
				return err
			}
			if match.MatchNumber%2 == 1 {
				parent.Entrant1ID = &wCopy
			} else {
				parent.Entrant2ID = &wCopy
			}
			if ((bracket.Mode == models.BracketModePlayer || bracket.Mode == models.BracketModeSports) && !(bracket.ReseedDivisional && match.Round == 1)) &&
				parent.Entrant1ID != nil && parent.Entrant2ID != nil && parent.Status == models.BracketMatchStatusPending {
				parent.Status = models.BracketMatchStatusOpen
			}
			if err := tx.Save(&parent).Error; err != nil {
				return err
			}

			if bracket.ReseedDivisional && match.Round == 1 {
				if err := ApplyNFLDivisionalReseed(tx, bracket.ID); err != nil {
					return err
				}
			}

			var remainingInRound int64
			tx.Model(&models.BracketMatch{}).
				Where("bracket_id = ? AND round = ? AND status NOT IN ?", bracket.ID, bracket.CurrentRound,
					[]string{models.BracketMatchStatusCompleted, models.BracketMatchStatusBye}).
				Count(&remainingInRound)
			if remainingInRound == 0 && bracket.CurrentRound < bracket.TotalRounds {
				bracket.CurrentRound++
				roundAdvancedTo = bracket.CurrentRound
				if bracket.Mode == models.BracketModeShowdown && bracket.RoundDurationMinutes > 0 {
					nextEnd := now.Add(time.Duration(bracket.RoundDurationMinutes) * time.Minute)
					bracket.CurrentRoundEndsAt = &nextEnd
				} else {
					bracket.CurrentRoundEndsAt = nil
				}
				if err := tx.Save(&bracket).Error; err != nil {
					return err
				}
				if bracket.Mode == models.BracketModeShowdown || bracket.Mode == models.BracketModeSports {
					if err := tx.Model(&models.BracketMatch{}).
						Where("bracket_id = ? AND round = ? AND status = ? AND entrant1_id IS NOT NULL AND entrant2_id IS NOT NULL",
							bracket.ID, bracket.CurrentRound, models.BracketMatchStatusPending).
						Update("status", models.BracketMatchStatusOpen).Error; err != nil {
						return err
					}
				}
			}
		} else {
			// Championship decided!
			completedBracket = true
			wCopy := winnerEntrantID
			bracket.Status = models.BracketStatusCompleted
			bracket.WinnerEntrantID = &wCopy
			bracket.CompletedAt = &now
			bracket.CurrentRoundEndsAt = nil

			tx.Where("id = ?", winnerEntrantID).First(&championEntrant)

			if bracket.FuturesBetID != nil && *bracket.FuturesBetID > 0 {
				var opts []models.BetOption
				tx.Where("bet_id = ?", *bracket.FuturesBetID).Order("option_number ASC").Find(&opts)
				plainName := truncateStr(championEntrant.Name, 75)
				seededLabel := truncateStr(fmt.Sprintf("#%d %s", championEntrant.Seed, championEntrant.Name), 75)
				confSeededLabel := truncateStr(fmt.Sprintf("#%d %s", effectiveEntrantSeed(championEntrant), championEntrant.Name), 75)
				for _, opt := range opts {
					if opt.Label == plainName || opt.Label == seededLabel || opt.Label == confSeededLabel {
						settleFuturesBetID = *bracket.FuturesBetID
						settleFuturesWinOption = opt.OptionNumber
						break
					}
				}
			}

			if bracket.ChallengeEnabled && !bracket.ChallengeSettled {
				cWinners, cScore, cPrize, cErr := settleChallengeEntriesTx(tx, guild, &bracket)
				if cErr != nil {
					return cErr
				}
				bracket.ChallengeSettled = true
				challengeWinners = cWinners
				challengeTopScore = cScore
				challengeEachPrize = cPrize
			}

			if err := tx.Save(&bracket).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Update Showdown Discord card for completed matchup
	if s != nil && match.DiscordMessageID != nil && *match.DiscordMessageID != "" && bracket.ChannelID != "" {
		updateShowdownMatchDiscordCard(s, db, guild, &bracket, &match, true)
	}

	// Settle linked bets outside the bracket tx (SettleBetByID manages its own tx & side effects)
	if settleMatchBetID > 0 && settleMatchWinOption > 0 {
		settleAndAnnounceLinkedBet(s, db, guild, settleMatchBetID, settleMatchWinOption)
	}
	if settleFuturesBetID > 0 && settleFuturesWinOption > 0 {
		settleAndAnnounceLinkedBet(s, db, guild, settleFuturesBetID, settleFuturesWinOption)
	}

	if s != nil && roundAdvancedTo > 0 && bracket.Mode == models.BracketModeShowdown && bracket.ChannelID != "" {
		postShowdownRoundVoteCards(s, db, guild, &bracket)
	}
	if s != nil && completedBracket && bracket.ChannelID != "" {
		postBracketChampionEmbed(s, guild, &bracket, &championEntrant, challengeWinners, challengeTopScore, challengeEachPrize)
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
}

func settleChallengeEntriesTx(
	tx *gorm.DB,
	guild *models.Guild,
	bracket *models.Bracket,
) ([]string, int, float64, error) {
	var entries []models.BracketChallengeEntry
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("bracket_id = ?", bracket.ID).Find(&entries).Error; err != nil {
		return nil, 0, 0, err
	}
	if len(entries) == 0 {
		return nil, 0, 0, nil
	}

	var matches []models.BracketMatch
	tx.Where("bracket_id = ?", bracket.ID).Find(&matches)
	var entrants []models.BracketEntrant
	tx.Where("bracket_id = ?", bracket.ID).Find(&entrants)

	topScore := -1
	for idx := range entries {
		picks := make(map[string]uint)
		_ = json.Unmarshal([]byte(entries[idx].PicksJSON), &picks)
		score, correct, maxPos := ScoreChallengePicksForBracket(picks, matches, entrants, bracket.TotalRounds, bracket.ReseedDivisional)
		entries[idx].Score = score
		entries[idx].CorrectPicks = correct
		entries[idx].MaxPossible = maxPos
		if score > topScore {
			topScore = score
		}
	}

	var winnersIdx []int
	if topScore > 0 {
		for idx := range entries {
			if entries[idx].Score == topScore {
				winnersIdx = append(winnersIdx, idx)
			}
		}
	}

	eachPrize := 0.0
	if len(winnersIdx) > 0 && bracket.ChallengePrize > 0 {
		eachPrize = math.Round((bracket.ChallengePrize/float64(len(winnersIdx)))*10) / 10
	}

	var winnerMentions []string
	for _, idx := range winnersIdx {
		entries[idx].Won = true
		entries[idx].PayoutAwarded = eachPrize
		winnerMentions = append(winnerMentions, fmt.Sprintf("<@%s>", entries[idx].UserDiscordID))
		if eachPrize > 0 {
			var u models.User
			res := tx.Where(models.User{DiscordID: entries[idx].UserDiscordID, GuildID: guild.GuildID}).
				Attrs(models.User{Points: guild.StartingPoints}).
				FirstOrCreate(&u)
			if res.Error != nil {
				return nil, 0, 0, res.Error
			}
			if err := tx.Model(&models.User{}).Where("id = ?", u.ID).
				UpdateColumn("points", gorm.Expr("points + ?", eachPrize)).Error; err != nil {
				return nil, 0, 0, err
			}
		}
	}

	for idx := range entries {
		if err := tx.Save(&entries[idx]).Error; err != nil {
			return nil, 0, 0, err
		}
	}
	return winnerMentions, topScore, eachPrize, nil
}

func settleAndAnnounceLinkedBet(s *discordgo.Session, db *gorm.DB, guild *models.Guild, betID uint, winningOption int) {
	settled, err := betService.SettleBetByID(s, db, guild.GuildID, betID, winningOption)
	if err != nil {
		if !errors.Is(err, betService.ErrBetAlreadyResolved) {
			log.Printf("bracketService: error settling linked bet %d: %v", betID, err)
		}
		return
	}
	guildLoc := i18n.GuildLocale(guild)
	messageService.CloseBetMessages(s, db, settled.Bet, i18n.T(guildLoc, "bet.resolved_banner", map[string]any{"option": settled.WinningOptionName}))
	if s != nil && settled.Bet.ChannelID != "" {
		embed := messageService.BuildBetResolutionEmbedForLocale(
			settled.Bet.Description,
			i18n.T(guildLoc, "bet.resolved_subtitle", map[string]any{"option": settled.WinningOptionName}),
			settled.TotalPayout,
			settled.WinnersList,
			settled.LosersList,
			guildLoc,
		)
		_, _ = s.ChannelMessageSendEmbed(settled.Bet.ChannelID, embed)
	}
}

func CloseShowdownRound(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	actorID string,
	actorName string,
) (*BracketDetailDTO, error) {
	showdownCloseMu.Lock()
	defer showdownCloseMu.Unlock()

	var bracket models.Bracket
	if err := db.Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).First(&bracket).Error; err != nil {
		return nil, errors.New("bracket not found")
	}
	if bracket.Mode != models.BracketModeShowdown || bracket.Status != models.BracketStatusActive {
		return nil, errors.New("bracket is not an active Showdown")
	}

	var openMatches []models.BracketMatch
	db.Where("bracket_id = ? AND round = ? AND status = ?",
		bracket.ID, bracket.CurrentRound, models.BracketMatchStatusOpen).
		Order("match_number ASC").Find(&openMatches)
	if len(openMatches) == 0 {
		return nil, errors.New("no open matchups in the current round")
	}

	var entrants []models.BracketEntrant
	db.Where("bracket_id = ?", bracket.ID).Find(&entrants)
	entrantByID := make(map[uint]models.BracketEntrant, len(entrants))
	for _, e := range entrants {
		entrantByID[e.ID] = e
	}

	var lastDTO *BracketDetailDTO
	for _, mStub := range openMatches {
		var m models.BracketMatch
		if err := db.Where("id = ? AND bracket_id = ?", mStub.ID, bracket.ID).First(&m).Error; err != nil {
			continue
		}
		if m.Status != models.BracketMatchStatusOpen || m.Entrant1ID == nil || m.Entrant2ID == nil {
			continue
		}
		var winnerID uint
		switch {
		case m.Votes1 > m.Votes2:
			winnerID = *m.Entrant1ID
		case m.Votes2 > m.Votes1:
			winnerID = *m.Entrant2ID
		default:
			if bracket.TiebreakMode == models.BracketTiebreakCoinFlip {
				nBig, rErr := rand.Int(rand.Reader, big.NewInt(2))
				if rErr == nil && nBig.Int64() == 1 {
					winnerID = *m.Entrant2ID
				} else {
					winnerID = *m.Entrant1ID
				}
			} else {
				e1 := entrantByID[*m.Entrant1ID]
				e2 := entrantByID[*m.Entrant2ID]
				if e1.Seed <= e2.Seed {
					winnerID = e1.ID
				} else {
					winnerID = e2.ID
				}
			}
		}

		dto, err := AdvanceMatchWinner(s, db, guild, bracket.ID, m.ID, winnerID, actorID, actorName)
		if err != nil {
			if strings.Contains(err.Error(), "already completed") {
				continue
			}
			return nil, err
		}
		lastDTO = dto
	}
	if lastDTO == nil {
		return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
	}
	return lastDTO, nil
}

// CheckExpiredShowdownRounds runs every minute in the scheduler to auto-close due Showdown rounds.
func CheckExpiredShowdownRounds(s *discordgo.Session, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	var due []models.Bracket
	if err := db.Where(
		"mode = ? AND status = ? AND current_round_ends_at IS NOT NULL AND current_round_ends_at <= ?",
		models.BracketModeShowdown, models.BracketStatusActive, now,
	).Find(&due).Error; err != nil {
		return err
	}

	for _, b := range due {
		var g models.Guild
		if err := db.Where("guild_id = ?", b.GuildID).First(&g).Error; err != nil {
			continue
		}
		if _, err := CloseShowdownRound(s, db, &g, b.ID, "scheduler", "Round Timer"); err != nil {
			log.Printf("bracketService: error auto-closing round for bracket %d: %v", b.ID, err)
		}
	}
	return nil
}

func normalizeBracketSportsBetType(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "ats", "spread":
		return "spread", nil
	case "ml", "moneyline":
		return "moneyline", nil
	case "both":
		return "both", nil
	default:
		return "", fmt.Errorf("invalid betType %q (expected spread, moneyline, or both)", raw)
	}
}

func GetSportsMatchLinePreview(
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	matchID uint,
) (*betService.SportsBracketMatchLinePreview, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Official Sports Playoff Brackets require PerfectOdds Pro")
	}

	var bracket models.Bracket
	if err := db.Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).First(&bracket).Error; err != nil {
		return nil, errors.New("bracket not found")
	}
	if bracket.Mode != models.BracketModeSports {
		return nil, errors.New("sports lines are only available for Official Sports brackets")
	}

	var match models.BracketMatch
	if err := db.Where("id = ? AND bracket_id = ?", matchID, bracket.ID).First(&match).Error; err != nil {
		return nil, errors.New("matchup not found")
	}

	var team1Name, team2Name string
	if match.Entrant1ID != nil {
		var e1 models.BracketEntrant
		if db.First(&e1, *match.Entrant1ID).Error == nil {
			team1Name = e1.Name
		}
	}
	if match.Entrant2ID != nil {
		var e2 models.BracketEntrant
		if db.First(&e2, *match.Entrant2ID).Error == nil {
			team2Name = e2.Name
		}
	}

	preview := betService.GetSportsBracketMatchLinePreview(db, guild.GuildID, bracket.SportKey, match.ExternalGameID, team1Name, team2Name)
	if match.SpreadBetID != nil && *match.SpreadBetID > 0 && preview.ExistingATSBetID == nil {
		v := *match.SpreadBetID
		preview.ExistingATSBetID = &v
	}
	if match.BetID != nil && *match.BetID > 0 && preview.ExistingMLBetID == nil {
		v := *match.BetID
		preview.ExistingMLBetID = &v
	}
	return &preview, nil
}

func openSingleSportsMatchBet(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracket *models.Bracket,
	match *models.BracketMatch,
	e1 models.BracketEntrant,
	e2 models.BracketEntrant,
	singleType string, // "spread" or "moneyline"
	isAdmin bool,
) (bool, error) {
	if singleType == "spread" && match.SpreadBetID != nil && *match.SpreadBetID > 0 {
		var existing models.Bet
		if db.Where("id = ? AND paid = 0", *match.SpreadBetID).First(&existing).Error == nil && existing.ID > 0 {
			return false, errors.New("an ATS bet is already open for this matchup")
		}
	}
	if singleType == "moneyline" && match.BetID != nil && *match.BetID > 0 {
		var existing models.Bet
		if db.Where("id = ? AND paid = 0", *match.BetID).First(&existing).Error == nil && existing.ID > 0 {
			return false, errors.New("a Moneyline bet is already open for this matchup")
		}
	}

	var bet *models.Bet
	var err error
	if bracket.SportKey == "cfb" {
		gameOpt, gErr := betService.ResolveCFBDGameForBracketMatch(db, guild.GuildID, match.ExternalGameID, e1.Name, e2.Name)
		if gErr != nil {
			return false, gErr
		}
		if gameOpt == nil {
			return false, errors.New("Lines not available yet from CFBD")
		}
		cfbdID, parseErr := strconv.Atoi(gameOpt.GameID)
		if parseErr != nil || cfbdID <= 0 {
			return false, errors.New("invalid CFBD game ID")
		}
		bet, err = betService.CreateCFBBetForGuild(s, db, guild, cfbdID, singleType, isAdmin)
	} else {
		bet, err = betService.CreateSportsBetForGuild(s, db, guild, bracket.SportKey, match.ExternalGameID, "", singleType, isAdmin)
	}

	alreadyExisted := false
	if err != nil {
		if errors.Is(err, betService.ErrSportsBetAlreadyExists) && bet != nil && bet.ID > 0 {
			alreadyExisted = true
		} else {
			return false, err
		}
	}
	if bet == nil || bet.ID == 0 {
		return false, errors.New("failed to create sports bet")
	}

	bID := bracket.ID
	mID := match.ID
	if bet.BracketID == nil || bet.BracketMatchID == nil {
		_ = db.Model(&models.Bet{}).Where("id = ?", bet.ID).Updates(map[string]any{
			"bracket_id":       bID,
			"bracket_match_id": mID,
		}).Error
	}

	if singleType == "spread" {
		betIDCopy := bet.ID
		match.SpreadBetID = &betIDCopy
		_ = db.Model(&models.BracketMatch{}).Where("id = ?", match.ID).Update("spread_bet_id", betIDCopy).Error
	} else {
		betIDCopy := bet.ID
		match.BetID = &betIDCopy
		_ = db.Model(&models.BracketMatch{}).Where("id = ?", match.ID).Update("bet_id", betIDCopy).Error
	}
	return !alreadyExisted, nil
}

func resolveBracketBetChannel(guild *models.Guild, bracket *models.Bracket) (string, error) {
	if guild != nil {
		if ch := strings.TrimSpace(guild.BetChannelID); ch != "" {
			return ch, nil
		}
	}
	if bracket != nil {
		if ch := strings.TrimSpace(bracket.ChannelID); ch != "" {
			return ch, nil
		}
	}
	return "", errors.New("no betting or announcement channel configured for this server")
}

func OpenMatchupBet(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	matchID uint,
	odds1 int,
	odds2 int,
	oddsPreset string,
	betType string,
	isAdmin bool,
	actorID string,
	actorName string,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	openMatchBetMu.Lock()
	defer openMatchBetMu.Unlock()

	var bracket models.Bracket
	if err := db.Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).First(&bracket).Error; err != nil {
		return nil, errors.New("bracket not found")
	}
	if bracket.Status == models.BracketStatusCompleted || bracket.Status == models.BracketStatusCancelled {
		return nil, errors.New("bracket is already closed")
	}

	var match models.BracketMatch
	if err := db.Where("id = ? AND bracket_id = ?", matchID, bracket.ID).First(&match).Error; err != nil {
		return nil, errors.New("matchup not found")
	}
	if match.Status == models.BracketMatchStatusCompleted || match.Status == models.BracketMatchStatusBye {
		return nil, errors.New("matchup is already settled")
	}
	if match.Entrant1ID == nil || match.Entrant2ID == nil {
		return nil, errors.New("both entrants must be known before opening a bet")
	}

	var e1, e2 models.BracketEntrant
	db.First(&e1, *match.Entrant1ID)
	db.First(&e2, *match.Entrant2ID)

	if bracket.Mode == models.BracketModeSports {
		if !guild.HasPremiumAccess() {
			return nil, errors.New("Official Sports Playoff Brackets require PerfectOdds Pro")
		}
		if bracket.SportKey != "cfb" && strings.TrimSpace(match.ExternalGameID) == "" {
			return nil, errors.New("ESPN has not scheduled this matchup yet")
		}
		normType, err := normalizeBracketSportsBetType(betType)
		if err != nil {
			return nil, err
		}

		if normType == "both" {
			var errs []error
			openedOrLinked := 0
			if match.SpreadBetID == nil {
				if _, sErr := openSingleSportsMatchBet(s, db, guild, &bracket, &match, e1, e2, "spread", isAdmin); sErr != nil {
					errs = append(errs, sErr)
				} else {
					openedOrLinked++
				}
			}
			if match.BetID == nil {
				if _, mErr := openSingleSportsMatchBet(s, db, guild, &bracket, &match, e1, e2, "moneyline", isAdmin); mErr != nil {
					errs = append(errs, mErr)
				} else {
					openedOrLinked++
				}
			}
			if openedOrLinked == 0 {
				if len(errs) > 0 {
					return nil, errs[0]
				}
				return nil, errors.New("both ATS and Moneyline bets are already open for this matchup")
			}
			return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
		}

		if _, err := openSingleSportsMatchBet(s, db, guild, &bracket, &match, e1, e2, normType, isAdmin); err != nil {
			return nil, err
		}
		return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
	}

	if !isAdmin {
		return nil, errors.New("only server admins can open custom bracket bets")
	}
	if match.BetID != nil && *match.BetID > 0 {
		return nil, errors.New("a bet is already open for this matchup")
	}

	if odds1 == 0 && odds2 == 0 {
		odds1, odds2 = SuggestedMatchupOdds(effectiveEntrantSeed(e1), effectiveEntrantSeed(e2), oddsPreset)
	}
	if !betService.ValidateAmericanOdds(odds1) || !betService.ValidateAmericanOdds(odds2) {
		return nil, errors.New("odds must be valid American odds (<= -100 or >= +100)")
	}

	channelID, chErr := resolveBracketBetChannel(guild, &bracket)
	if chErr != nil {
		return nil, chErr
	}

	desc := truncateStr(fmt.Sprintf("%s (%s): #%d %s vs #%d %s",
		bracket.Title, models.RoundLabel(match.Round, bracket.TotalRounds), effectiveEntrantSeed(e1), e1.Name, effectiveEntrantSeed(e2), e2.Name), 250)

	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		a := actorID
		actorPtr = &a
	}

	bet := models.Bet{
		Description:        desc,
		Option1:            truncateStr(e1.Name, 75),
		Option2:            truncateStr(e2.Name, 75),
		Odds1:              odds1,
		Odds2:              odds2,
		Active:             true,
		GuildID:            guild.GuildID,
		ChannelID:          channelID,
		AdminCreated:       true,
		CreatedByDiscordID: actorPtr,
		BracketID:          &bracket.ID,
		BracketMatchID:     &match.ID,
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedMatch models.BracketMatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND bracket_id = ?", match.ID, bracket.ID).
			First(&lockedMatch).Error; err != nil {
			return err
		}
		if lockedMatch.Status == models.BracketMatchStatusCompleted || lockedMatch.Status == models.BracketMatchStatusBye {
			return errors.New("matchup is already settled")
		}
		if lockedMatch.BetID != nil && *lockedMatch.BetID > 0 {
			return errors.New("a bet is already open for this matchup")
		}
		if err := tx.Create(&bet).Error; err != nil {
			return err
		}
		return tx.Model(&models.BracketMatch{}).Where("id = ?", match.ID).Update("bet_id", bet.ID).Error
	})
	if err != nil {
		return nil, err
	}

	if s != nil && channelID != "" {
		guildLoc := i18n.GuildLocale(guild)
		footer := ""
		if actorName != "" {
			footer = i18n.T(guildLoc, "bet.created_by", map[string]any{"user": actorName})
		}
		embed := betService.BuildCustomBetEmbedForLocale(bet, footer, false, 0x3498db, guildLoc)
		comps := betService.GetCustomBetComponentsForLocale(bet, false, guildLoc)
		if msg, sendErr := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		}); sendErr == nil && msg != nil {
			db.Model(&bet).Update("message_id", msg.ID)
		}
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
}

func OpenRoundMatchupBets(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	round int,
	oddsPreset string,
	betType string,
	actorID string,
	actorName string,
) (int, *BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return 0, nil, errors.New("db and guild are required")
	}

	var bracket models.Bracket
	if err := db.Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).First(&bracket).Error; err != nil {
		return 0, nil, errors.New("bracket not found")
	}
	if bracket.Status != models.BracketStatusActive && !(bracket.Mode == models.BracketModeSports && bracket.Status == models.BracketStatusOpen) {
		return 0, nil, errors.New("bracket must be open or active to post round bets")
	}

	// Enforce Round of 16 cap (<= 8 matchups) across ALL bracket types to avoid channel spam.
	if bracket.TotalRounds-round+1 > 4 {
		return 0, nil, errors.New("Bulk round bet posting is only available starting at the Round of 16 (8 or fewer matchups). Post individual matchups from the bracket tree instead.")
	}

	targetType := ""
	if bracket.Mode == models.BracketModeSports {
		if !guild.HasPremiumAccess() {
			return 0, nil, errors.New("Official Sports Playoff Brackets require PerfectOdds Pro")
		}
		normType, err := normalizeBracketSportsBetType(betType)
		if err != nil {
			return 0, nil, err
		}
		if normType == "both" {
			return 0, nil, errors.New("Bulk round posting supports one bet type at a time (ATS or Moneyline) to avoid channel spam")
		}
		targetType = normType
	}

	q := db.Where("bracket_id = ? AND round = ? AND status IN ? AND entrant1_id IS NOT NULL AND entrant2_id IS NOT NULL",
		bracketID, round, []string{models.BracketMatchStatusOpen, models.BracketMatchStatusPending})
	if bracket.Mode == models.BracketModeSports {
		if bracket.SportKey != "cfb" {
			q = q.Where("external_game_id <> ''")
		}
		if targetType == "spread" {
			q = q.Where("spread_bet_id IS NULL")
		} else {
			q = q.Where("bet_id IS NULL")
		}
	} else {
		q = q.Where("bet_id IS NULL")
	}

	var matches []models.BracketMatch
	q.Order("match_number ASC").Find(&matches)

	opened := 0
	var firstErr error
	for _, m := range matches {
		if _, err := OpenMatchupBet(s, db, guild, bracketID, m.ID, 0, 0, oddsPreset, targetType, true, actorID, actorName); err == nil {
			opened++
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if opened == 0 && firstErr != nil {
		return 0, nil, firstErr
	}
	dto, err := GetBracketDetail(db, guild.GuildID, bracketID, actorID)
	return opened, dto, err
}

func OpenFuturesBet(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	oddsPreset string,
	customOdds map[uint]int,
	actorID string,
	actorName string,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Overall Winner Futures bets require PerfectOdds Pro")
	}

	var bracket models.Bracket
	var bet models.Bet
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).
			First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if bracket.Status == models.BracketStatusCompleted || bracket.Status == models.BracketStatusCancelled {
			return errors.New("bracket is already closed")
		}
		if bracket.FuturesBetID != nil && *bracket.FuturesBetID > 0 {
			return errors.New("an Overall Winner Futures bet is already open for this bracket")
		}

		var alive []models.BracketEntrant
		tx.Where("bracket_id = ? AND eliminated_round IS NULL", bracket.ID).Order("seed ASC").Find(&alive)
		if len(alive) < 2 {
			return errors.New("at least 2 remaining entrants are required for a Futures bet")
		}
		if len(alive) > 16 {
			return fmt.Errorf("Futures bets support up to 16 alive entrants (currently %d remaining — open Futures after Round 1 narrows the field)", len(alive))
		}

		suggested := SuggestedFuturesOdds(alive, oddsPreset)
		opts := make([]models.BetOption, 0, len(alive))
		for idx, e := range alive {
			odds := suggested[e.ID]
			if customOdds != nil {
				if cOdds, ok := customOdds[e.ID]; ok && cOdds != 0 {
					odds = cOdds
				}
			}
			if !betService.ValidateAmericanOdds(odds) {
				return fmt.Errorf("invalid American odds (%d) for %s", odds, e.Name)
			}
			opts = append(opts, models.BetOption{
				OptionNumber: idx + 1,
				Label:        truncateStr(fmt.Sprintf("#%d %s", effectiveEntrantSeed(e), e.Name), 75),
				Odds:         odds,
			})
		}

		channelID, err := resolveBracketBetChannel(guild, &bracket)
		if err != nil {
			return err
		}
		var actorPtr *string
		if actorID != "" {
			a := actorID
			actorPtr = &a
		}

		bet = models.Bet{
			Description:        truncateStr(fmt.Sprintf("🏆 %s — Overall Winner Futures", bracket.Title), 250),
			Option1:            opts[0].Label,
			Option2:            opts[1].Label,
			Odds1:              opts[0].Odds,
			Odds2:              opts[1].Odds,
			Active:             true,
			GuildID:            guild.GuildID,
			ChannelID:          channelID,
			AdminCreated:       true,
			CreatedByDiscordID: actorPtr,
			BracketID:          &bracket.ID,
		}
		if err := tx.Create(&bet).Error; err != nil {
			return err
		}
		for idx := range opts {
			opts[idx].BetID = bet.ID
		}
		if err := tx.Create(&opts).Error; err != nil {
			return err
		}
		bet.Options = opts
		return tx.Model(&models.Bracket{}).Where("id = ?", bracket.ID).Update("futures_bet_id", bet.ID).Error
	})
	if err != nil {
		return nil, err
	}

	if s != nil && bet.ChannelID != "" {
		guildLoc := i18n.GuildLocale(guild)
		footer := ""
		if actorName != "" {
			footer = i18n.T(guildLoc, "bet.created_by", map[string]any{"user": actorName})
		}
		embed := betService.BuildCustomBetEmbedForLocale(bet, footer, false, 0xf59e0b, guildLoc)
		comps := betService.GetCustomBetComponentsForLocale(bet, false, guildLoc)
		if msg, sendErr := s.ChannelMessageSendComplex(bet.ChannelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		}); sendErr != nil {
			log.Printf("bracketService: failed posting Futures bet %d to Discord: %v", bet.ID, sendErr)
		} else if msg != nil {
			db.Model(&models.Bet{}).Where("id = ?", bet.ID).Update("message_id", msg.ID)
		}
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, actorID)
}

func SubmitChallengePicks(
	db *gorm.DB,
	guild *models.Guild,
	bracketID uint,
	userID string,
	username string,
	picks map[string]uint,
) (*BracketDetailDTO, error) {
	if db == nil || guild == nil || strings.TrimSpace(userID) == "" {
		return nil, errors.New("invalid request")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Bracket Challenge requires PerfectOdds Pro")
	}

	var bracket models.Bracket
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).
			First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if !bracket.ChallengeEnabled {
			return errors.New("Bracket Challenge is not enabled on this bracket")
		}
		if bracket.Status != models.BracketStatusOpen || bracket.ChallengeLockedAt != nil {
			return errors.New("Bracket Challenge picks are already locked")
		}
		if bracket.AutoLockAt != nil && !time.Now().UTC().Before(*bracket.AutoLockAt) {
			return errors.New("Bracket Challenge picks are already locked")
		}

		var entrants []models.BracketEntrant
		tx.Where("bracket_id = ?", bracket.ID).Find(&entrants)
		validEntrant := make(map[uint]bool, len(entrants))
		for _, e := range entrants {
			validEntrant[e.ID] = true
		}

		var matches []models.BracketMatch
		tx.Where("bracket_id = ?", bracket.ID).Order("round ASC, match_number ASC").Find(&matches)

		cleanPicks := make(map[string]uint, len(matches))
		predictedWinner := make(map[string]uint, len(matches))
		seenInRound := make(map[int]map[uint]bool)

		for _, m := range matches {
			key := models.MatchKey(m.Round, m.MatchNumber)
			if seenInRound[m.Round] == nil {
				seenInRound[m.Round] = make(map[uint]bool)
			}
			if m.Status == models.BracketMatchStatusBye {
				if m.WinnerID != nil && *m.WinnerID > 0 {
					predictedWinner[key] = *m.WinnerID
				} else if m.Round > 1 {
					f1 := predictedWinner[models.MatchKey(m.Round-1, m.MatchNumber*2-1)]
					f2 := predictedWinner[models.MatchKey(m.Round-1, m.MatchNumber*2)]
					if f1 > 0 {
						predictedWinner[key] = f1
					} else if f2 > 0 {
						predictedWinner[key] = f2
					}
				}
				continue
			}

			eid := picks[key]
			if !validEntrant[eid] {
				return fmt.Errorf("missing or invalid winner pick for matchup %s", key)
			}
			if seenInRound[m.Round][eid] {
				return fmt.Errorf("duplicate team pick in round %d for matchup %s", m.Round, key)
			}

			if m.Round == 1 {
				e1Match := m.Entrant1ID != nil && *m.Entrant1ID == eid
				e2Match := m.Entrant2ID != nil && *m.Entrant2ID == eid
				if !e1Match && !e2Match {
					return fmt.Errorf("picked team is not an entrant in matchup %s", key)
				}
			} else if bracket.ReseedDivisional && m.Round == 2 {
				r1Start := 1
				if m.MatchNumber > 2 {
					r1Start = 5
				}
				allowedHalf := false
				for mn := r1Start; mn < r1Start+4; mn++ {
					if predictedWinner[models.MatchKey(1, mn)] == eid {
						allowedHalf = true
						break
					}
				}
				if !allowedHalf {
					return fmt.Errorf("picked team for %s cannot advance from Round 1 in that conference", key)
				}
			} else {
				f1 := predictedWinner[models.MatchKey(m.Round-1, m.MatchNumber*2-1)]
				f2 := predictedWinner[models.MatchKey(m.Round-1, m.MatchNumber*2)]
				if eid != f1 && eid != f2 {
					return fmt.Errorf("picked team for %s must come from your feeder round picks", key)
				}
			}

			seenInRound[m.Round][eid] = true
			cleanPicks[key] = eid
			predictedWinner[key] = eid
		}
		picksRaw, _ := json.Marshal(cleanPicks)

		var entry models.BracketChallengeEntry
		res := tx.Where("bracket_id = ? AND user_discord_id = ?", bracket.ID, userID).First(&entry)
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			fee := bracket.ChallengeEntryFee
			if fee > 0 {
				var u models.User
				uRes := tx.Where(models.User{DiscordID: userID, GuildID: guild.GuildID}).
					Attrs(models.User{Points: guild.StartingPoints}).
					FirstOrCreate(&u)
				if uRes.Error != nil {
					return uRes.Error
				}
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err != nil {
					return err
				}
				if u.Points < fee {
					return fmt.Errorf("insufficient points for challenge entry fee (%s)", common.FormatCurrency(guild, fee))
				}
				u.Points -= fee
				if err := tx.Save(&u).Error; err != nil {
					return err
				}
			}
			entry = models.BracketChallengeEntry{
				BracketID:     bracket.ID,
				GuildID:       guild.GuildID,
				UserDiscordID: userID,
				Username:      username,
				PicksJSON:     string(picksRaw),
				EntryFeePaid:  fee,
			}
			return tx.Create(&entry).Error
		} else if res.Error != nil {
			return res.Error
		}

		return tx.Model(&entry).Updates(map[string]any{
			"username":   username,
			"picks_json": string(picksRaw),
		}).Error
	})
	if err != nil {
		return nil, err
	}

	return GetBracketDetail(db, guild.GuildID, bracket.ID, userID)
}

func DeleteOrCancelBracket(s *discordgo.Session, db *gorm.DB, guild *models.Guild, bracketID uint) error {
	if db == nil || guild == nil {
		return errors.New("db and guild are required")
	}
	var bracket models.Bracket
	var wasCancelled bool

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", bracketID, guild.GuildID).
			First(&bracket).Error; err != nil {
			return errors.New("bracket not found")
		}
		if bracket.Status == models.BracketStatusOpen || bracket.Status == models.BracketStatusActive {
			wasCancelled = true
			if bracket.Status == models.BracketStatusOpen && bracket.ChallengeEnabled && bracket.ChallengeEntryFee > 0 {
				var entries []models.BracketChallengeEntry
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("bracket_id = ? AND entry_fee_paid > 0", bracket.ID).
					Find(&entries).Error; err != nil {
					return err
				}
				for _, e := range entries {
					if err := tx.Model(&models.User{}).
						Where("guild_id = ? AND discord_id = ? AND deleted_at IS NULL", guild.GuildID, e.UserDiscordID).
						UpdateColumn("points", gorm.Expr("points + ?", e.EntryFeePaid)).Error; err != nil {
						return err
					}
					if err := tx.Model(&models.BracketChallengeEntry{}).
						Where("id = ?", e.ID).
						Update("entry_fee_paid", 0).Error; err != nil {
						return err
					}
				}
			}
			return tx.Model(&models.Bracket{}).Where("id = ?", bracket.ID).Update("status", models.BracketStatusCancelled).Error
		}
		return tx.Delete(&bracket).Error
	})
	if err != nil {
		return err
	}

	if wasCancelled && s != nil && bracket.ChannelID != "" {
		var openMatches []models.BracketMatch
		db.Where("bracket_id = ? AND discord_message_id IS NOT NULL", bracket.ID).Find(&openMatches)
		for i := range openMatches {
			if openMatches[i].DiscordMessageID != nil && *openMatches[i].DiscordMessageID != "" {
				_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
					ID:         *openMatches[i].DiscordMessageID,
					Channel:    bracket.ChannelID,
					Components: &[]discordgo.MessageComponent{},
				})
			}
		}
	}
	return nil
}

func ListGuildBrackets(db *gorm.DB, guildID string) ([]BracketSummaryDTO, error) {
	var brackets []models.Bracket
	if err := db.Where("guild_id = ?", guildID).Order("created_at DESC").Limit(50).Find(&brackets).Error; err != nil {
		return nil, err
	}
	if len(brackets) == 0 {
		return []BracketSummaryDTO{}, nil
	}

	ids := make([]uint, 0, len(brackets))
	for _, b := range brackets {
		ids = append(ids, b.ID)
	}
	var entrants []models.BracketEntrant
	db.Where("bracket_id IN ?", ids).Find(&entrants)
	counts := make(map[uint]int)
	entrantByID := make(map[uint]models.BracketEntrant, len(entrants))
	for _, e := range entrants {
		counts[e.BracketID]++
		entrantByID[e.ID] = e
	}

	out := make([]BracketSummaryDTO, 0, len(brackets))
	for _, b := range brackets {
		winnerName := ""
		if b.WinnerEntrantID != nil {
			if w, ok := entrantByID[*b.WinnerEntrantID]; ok {
				winnerName = w.Name
			}
		}
		out = append(out, BracketSummaryDTO{
			ID:                   b.ID,
			Title:                b.Title,
			Description:          b.Description,
			Mode:                 b.Mode,
			Status:               b.Status,
			BracketSize:          b.BracketSize,
			TotalRounds:          b.TotalRounds,
			CurrentRound:         b.CurrentRound,
			EntrantCount:         counts[b.ID],
			ChannelID:            b.ChannelID,
			RoundDurationMinutes: b.RoundDurationMinutes,
			CurrentRoundEndsAt:   b.CurrentRoundEndsAt,
			TiebreakMode:         b.TiebreakMode,
			FuturesBetID:         b.FuturesBetID,
			ChallengeEnabled:     b.ChallengeEnabled,
			ChallengeEntryFee:    b.ChallengeEntryFee,
			ChallengePrize:       b.ChallengePrize,
			WinnerEntrantID:      b.WinnerEntrantID,
			WinnerName:           winnerName,
			CreatedAt:            b.CreatedAt,
			CompletedAt:          b.CompletedAt,
			SportsTemplateID:     b.SportsTemplateID,
			SportKey:             b.SportKey,
			AutoLockAt:           b.AutoLockAt,
			ReseedDivisional:     b.ReseedDivisional,
			HasRegions:           b.HasRegions,
		})
	}
	return out, nil
}

func GetBracketDetail(db *gorm.DB, guildID string, bracketID uint, currentUserID string) (*BracketDetailDTO, error) {
	var b models.Bracket
	if err := db.Where("id = ? AND guild_id = ?", bracketID, guildID).First(&b).Error; err != nil {
		return nil, errors.New("bracket not found")
	}

	var entrants []models.BracketEntrant
	db.Where("bracket_id = ?", b.ID).Order("seed ASC").Find(&entrants)
	entrantByID := make(map[uint]models.BracketEntrant, len(entrants))
	entrantDTOs := make([]BracketEntrantDTO, 0, len(entrants))
	var aliveEntrants []models.BracketEntrant
	winnerName := ""
	for _, e := range entrants {
		entrantByID[e.ID] = e
		if b.WinnerEntrantID != nil && *b.WinnerEntrantID == e.ID {
			winnerName = e.Name
		}
		if e.EliminatedRound == nil {
			aliveEntrants = append(aliveEntrants, e)
		}
		entrantDTOs = append(entrantDTOs, BracketEntrantDTO{
			ID:              e.ID,
			Seed:            e.Seed,
			Name:            e.Name,
			DiscordID:       e.DiscordID,
			WatchlistItemID: e.WatchlistItemID,
			ImageURL:        e.ImageURL,
			EliminatedRound: e.EliminatedRound,
			Region:          e.Region,
			ConferenceSeed:  e.ConferenceSeed,
			ExternalTeamID:  e.ExternalTeamID,
		})
	}

	var matches []models.BracketMatch
	db.Where("bracket_id = ?", b.ID).Order("round ASC, match_number ASC").Find(&matches)

	var betIDs []uint
	extIDs := make([]string, 0, len(matches))
	for _, m := range matches {
		if m.BetID != nil && *m.BetID > 0 {
			betIDs = append(betIDs, *m.BetID)
		}
		if m.SpreadBetID != nil && *m.SpreadBetID > 0 {
			betIDs = append(betIDs, *m.SpreadBetID)
		}
		if strings.TrimSpace(m.ExternalGameID) != "" {
			extIDs = append(extIDs, strings.TrimSpace(m.ExternalGameID))
		}
	}
	if b.FuturesBetID != nil && *b.FuturesBetID > 0 {
		betIDs = append(betIDs, *b.FuturesBetID)
	}

	toSummaryDTO := func(br models.Bet) BracketBetSummaryDTO {
		return BracketBetSummaryDTO{
			ID:            br.ID,
			Active:        br.Active,
			Paid:          br.Paid,
			Option1:       br.Option1,
			Option2:       br.Option2,
			Odds1:         br.Odds1,
			Odds2:         br.Odds2,
			Spread:        br.Spread,
			IsMultiOption: br.IsMultiOption(),
		}
	}

	betMap := make(map[uint]BracketBetSummaryDTO)
	if len(betIDs) > 0 {
		var betRows []models.Bet
		db.Preload("Options").Where("id IN ?", betIDs).Find(&betRows)
		for _, br := range betRows {
			betMap[br.ID] = toSummaryDTO(br)
		}
	}

	extMLMap := make(map[string]BracketBetSummaryDTO)
	extATSMap := make(map[string]BracketBetSummaryDTO)
	if b.Mode == models.BracketModeSports && len(extIDs) > 0 {
		var extBets []models.Bet
		db.Where("guild_id = ? AND paid = 0 AND espn_id IN ?", b.GuildID, extIDs).Find(&extBets)
		for _, br := range extBets {
			if br.EspnID == nil {
				continue
			}
			key := strings.TrimSpace(*br.EspnID)
			dto := toSummaryDTO(br)
			if br.Spread != nil {
				extATSMap[key] = dto
			} else {
				extMLMap[key] = dto
			}
		}
	}

	myVoteMap := make(map[uint]int)
	if currentUserID != "" {
		var votes []models.BracketVote
		db.Where("bracket_id = ? AND user_discord_id = ?", b.ID, currentUserID).Find(&votes)
		for _, v := range votes {
			myVoteMap[v.MatchID] = v.Choice
		}
	}

	matchDTOs := make([]BracketMatchDTO, 0, len(matches))
	for _, m := range matches {
		var betDTO *BracketBetSummaryDTO
		var betIDPtr *uint
		if m.BetID != nil {
			betIDPtr = m.BetID
			if bm, ok := betMap[*m.BetID]; ok {
				copyBM := bm
				betDTO = &copyBM
			}
		} else if b.Mode == models.BracketModeSports && m.ExternalGameID != "" {
			if bm, ok := extMLMap[strings.TrimSpace(m.ExternalGameID)]; ok {
				copyBM := bm
				betDTO = &copyBM
				idCopy := bm.ID
				betIDPtr = &idCopy
			}
		}

		var spreadBetDTO *BracketBetSummaryDTO
		var spreadBetIDPtr *uint
		if m.SpreadBetID != nil {
			spreadBetIDPtr = m.SpreadBetID
			if sbm, ok := betMap[*m.SpreadBetID]; ok {
				copySBM := sbm
				spreadBetDTO = &copySBM
			}
		} else if b.Mode == models.BracketModeSports && m.ExternalGameID != "" {
			if sbm, ok := extATSMap[strings.TrimSpace(m.ExternalGameID)]; ok {
				copySBM := sbm
				spreadBetDTO = &copySBM
				idCopy := sbm.ID
				spreadBetIDPtr = &idCopy
			}
		}

		sOdds1, sOdds2 := -110, -110
		if m.Entrant1ID != nil && m.Entrant2ID != nil {
			sOdds1, sOdds2 = SuggestedMatchupOdds(effectiveEntrantSeed(entrantByID[*m.Entrant1ID]), effectiveEntrantSeed(entrantByID[*m.Entrant2ID]), "seed_weighted")
		}
		matchDTOs = append(matchDTOs, BracketMatchDTO{
			ID:             m.ID,
			Round:          m.Round,
			RoundLabel:     models.RoundLabel(m.Round, b.TotalRounds),
			MatchNumber:    m.MatchNumber,
			Entrant1ID:     m.Entrant1ID,
			Entrant2ID:     m.Entrant2ID,
			WinnerID:       m.WinnerID,
			Status:         m.Status,
			BetID:          betIDPtr,
			Bet:            betDTO,
			SpreadBetID:    spreadBetIDPtr,
			SpreadBet:      spreadBetDTO,
			ExternalGameID: m.ExternalGameID,
			SuggestedOdds1: sOdds1,
			SuggestedOdds2: sOdds2,
			Votes1:         m.Votes1,
			Votes2:         m.Votes2,
			MyVote:         myVoteMap[m.ID],
			ClosedAt:       m.ClosedAt,
			Region:         m.Region,
			SeriesBestOf:   m.SeriesBestOf,
			SeriesWins1:    m.SeriesWins1,
			SeriesWins2:    m.SeriesWins2,
		})
	}

	var futuresBetDTO *BracketBetSummaryDTO
	if b.FuturesBetID != nil {
		if fb, ok := betMap[*b.FuturesBetID]; ok {
			copyFB := fb
			futuresBetDTO = &copyFB
		}
	}

	var challengeEntries []BracketChallengeEntryDTO
	var myChallengeEntry *BracketChallengeEntryDTO
	if b.ChallengeEnabled {
		var cRows []models.BracketChallengeEntry
		db.Where("bracket_id = ?", b.ID).Order("score DESC, correct_picks DESC, id ASC").Find(&cRows)
		locked := b.ChallengeLockedAt != nil || b.Status != models.BracketStatusOpen
		for _, row := range cRows {
			picks := make(map[string]uint)
			_ = json.Unmarshal([]byte(row.PicksJSON), &picks)
			score, correct, maxPos := ScoreChallengePicksForBracket(picks, matches, entrants, b.TotalRounds, b.ReseedDivisional)
			if b.ChallengeSettled {
				score = row.Score
				correct = row.CorrectPicks
				maxPos = row.MaxPossible
			}
			isMe := currentUserID != "" && row.UserDiscordID == currentUserID
			var exposedPicks map[string]uint
			if locked || isMe {
				exposedPicks = picks
			}
			dto := BracketChallengeEntryDTO{
				UserDiscordID: row.UserDiscordID,
				Username:      row.Username,
				Picks:         exposedPicks,
				Score:         score,
				CorrectPicks:  correct,
				MaxPossible:   maxPos,
				EntryFeePaid:  row.EntryFeePaid,
				PayoutAwarded: row.PayoutAwarded,
				Won:           row.Won,
			}
			challengeEntries = append(challengeEntries, dto)
			if isMe {
				copyDTO := dto
				myChallengeEntry = &copyDTO
			}
		}
		sort.SliceStable(challengeEntries, func(i, j int) bool {
			if challengeEntries[i].Score != challengeEntries[j].Score {
				return challengeEntries[i].Score > challengeEntries[j].Score
			}
			return challengeEntries[i].MaxPossible > challengeEntries[j].MaxPossible
		})
	}
	if challengeEntries == nil {
		challengeEntries = []BracketChallengeEntryDTO{}
	}

	var guild models.Guild
	_ = db.Where("guild_id = ?", guildID).First(&guild).Error
	canFutures := guild.HasPremiumAccess() &&
		b.FuturesBetID == nil &&
		b.Status != models.BracketStatusCompleted &&
		b.Status != models.BracketStatusCancelled &&
		len(aliveEntrants) >= 2 &&
		len(aliveEntrants) <= 16

	return &BracketDetailDTO{
		Bracket: BracketSummaryDTO{
			ID:                   b.ID,
			Title:                b.Title,
			Description:          b.Description,
			Mode:                 b.Mode,
			Status:               b.Status,
			BracketSize:          b.BracketSize,
			TotalRounds:          b.TotalRounds,
			CurrentRound:         b.CurrentRound,
			EntrantCount:         len(entrants),
			ChannelID:            b.ChannelID,
			RoundDurationMinutes: b.RoundDurationMinutes,
			CurrentRoundEndsAt:   b.CurrentRoundEndsAt,
			TiebreakMode:         b.TiebreakMode,
			FuturesBetID:         b.FuturesBetID,
			ChallengeEnabled:     b.ChallengeEnabled,
			ChallengeEntryFee:    b.ChallengeEntryFee,
			ChallengePrize:       b.ChallengePrize,
			WinnerEntrantID:      b.WinnerEntrantID,
			WinnerName:           winnerName,
			CreatedAt:            b.CreatedAt,
			CompletedAt:          b.CompletedAt,
			SportsTemplateID:     b.SportsTemplateID,
			SportKey:             b.SportKey,
			AutoLockAt:           b.AutoLockAt,
			ReseedDivisional:     b.ReseedDivisional,
			HasRegions:           b.HasRegions,
		},
		Entrants:           entrantDTOs,
		Matches:            matchDTOs,
		FuturesBet:         futuresBetDTO,
		AliveCount:         len(aliveEntrants),
		CanOpenFutures:     canFutures,
		SuggestedEqualOdds: SuggestedFuturesOdds(aliveEntrants, "equal"),
		SuggestedSeedOdds:  SuggestedFuturesOdds(aliveEntrants, "seed_weighted"),
		ChallengeEntries:   challengeEntries,
		MyChallengeEntry:   myChallengeEntry,
		ChallengeLocked:    b.ChallengeLockedAt != nil || b.Status != models.BracketStatusOpen,
	}, nil
}
