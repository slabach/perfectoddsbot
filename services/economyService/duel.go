package economyService

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	DuelMinWager = 10.0
	DuelExpiry   = 5 * time.Minute
)

var (
	ErrDuelSelf                = errors.New("you cannot duel yourself")
	ErrDuelBot                 = errors.New("you cannot duel a bot")
	ErrDuelInvalidGame         = errors.New("invalid duel game")
	ErrDuelMinWager            = errors.New("minimum duel wager is 10")
	ErrDuelChallengerFunds     = errors.New("you do not have enough balance for that duel wager")
	ErrDuelOpponentFunds       = errors.New("your opponent does not have enough balance for that duel wager")
	ErrDuelNotFound            = errors.New("duel challenge not found")
	ErrDuelExpired             = errors.New("this duel challenge has expired")
	ErrDuelAlreadyFinished     = errors.New("this duel challenge is already finished")
	ErrDuelNotParticipant      = errors.New("only the challenged player can respond to this duel")
	ErrDuelInvalidMove         = errors.New("invalid Rock-Paper-Scissors move")
)

var randIntN = func(n int64) (int64, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		return 0, err
	}
	return v.Int64(), nil
}

func DuelGameLabel(gameType string) string {
	switch gameType {
	case models.DuelGameCoinFlip:
		return "🪙 Coin Flip"
	case models.DuelGameDiceRoll:
		return "🎲 Dice High Roll (1–100)"
	case models.DuelGameRPS:
		return "✊✋✌️ Rock-Paper-Scissors"
	default:
		return gameType
	}
}

// ResolveRPS returns 0 for tie, 1 for challenger win, 2 for opponent win.
func ResolveRPS(challengerMove, opponentMove string) int {
	c := strings.ToLower(strings.TrimSpace(challengerMove))
	o := strings.ToLower(strings.TrimSpace(opponentMove))
	if c == o {
		return 0
	}
	if (c == "rock" && o == "scissors") ||
		(c == "paper" && o == "rock") ||
		(c == "scissors" && o == "paper") {
		return 1
	}
	return 2
}

func rpsEmoji(move string) string {
	switch strings.ToLower(strings.TrimSpace(move)) {
	case "rock":
		return "🪨 Rock"
	case "paper":
		return "📄 Paper"
	case "scissors":
		return "✂️ Scissors"
	default:
		return move
	}
}

func CreateDuelChallenge(
	db *gorm.DB,
	guild *models.Guild,
	channelID string,
	challengerID, challengerName string,
	opponentID, opponentName string,
	opponentIsBot bool,
	gameType string,
	wager float64,
) (*models.DuelChallenge, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	switch gameType {
	case models.DuelGameCoinFlip, models.DuelGameDiceRoll, models.DuelGameRPS:
	default:
		return nil, ErrDuelInvalidGame
	}
	if opponentIsBot {
		return nil, ErrDuelBot
	}
	if challengerID == "" || opponentID == "" {
		return nil, errors.New("challenger and opponent are required")
	}
	if challengerID == opponentID {
		return nil, ErrDuelSelf
	}
	if math.IsNaN(wager) || math.IsInf(wager, 0) || wager < DuelMinWager {
		return nil, ErrDuelMinWager
	}
	wager = math.Floor(wager)

	var challenge models.DuelChallenge
	err := db.Transaction(func(tx *gorm.DB) error {
		challenger, opponent, err := lockTwoUsers(tx, guild, challengerID, challengerName, opponentID, opponentName)
		if err != nil {
			return err
		}
		if challenger.BetLockoutUntil != nil && time.Now().Before(*challenger.BetLockoutUntil) {
			return fmt.Errorf("you are currently locked out from betting and duels until %s", challenger.BetLockoutUntil.Format(time.Kitchen))
		}
		if challenger.Points < wager {
			return ErrDuelChallengerFunds
		}
		if opponent.Points < wager {
			return ErrDuelOpponentFunds
		}

		oppIDCopy := opponentID
		challenge = models.DuelChallenge{
			GuildID:             guild.GuildID,
			ChannelID:           channelID,
			ChallengerDiscordID: challengerID,
			ChallengerName:      challengerName,
			OpponentDiscordID:   &oppIDCopy,
			OpponentName:        opponentName,
			GameType:            gameType,
			Wager:               wager,
			Status:              models.DuelStatusPending,
			ExpiresAt:           time.Now().UTC().Add(DuelExpiry),
		}
		return tx.Create(&challenge).Error
	})
	if err != nil {
		return nil, err
	}
	return &challenge, nil
}

type DuelResolution struct {
	Challenge *models.DuelChallenge
	Outcome   string // "challenger", "opponent", "tie", "picking", "declined"
	Summary   string
}

func AcceptOrDeclineDuel(
	db *gorm.DB,
	guild *models.Guild,
	challengeID uint,
	actorID, actorName string,
	accept bool,
) (*DuelResolution, error) {
	if db == nil || guild == nil || strings.TrimSpace(actorID) == "" {
		return nil, errors.New("db, guild, and actorID are required")
	}
	var out DuelResolution
	var bizErr error
	err := db.Transaction(func(tx *gorm.DB) error {
		var d models.DuelChallenge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ? AND deleted_at IS NULL", challengeID, guild.GuildID).
			First(&d).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDuelNotFound
			}
			return err
		}
		if d.Status != models.DuelStatusPending {
			return ErrDuelAlreadyFinished
		}
		if time.Now().UTC().After(d.ExpiresAt) {
			d.Status = models.DuelStatusExpired
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			bizErr = ErrDuelExpired
			return nil
		}
		if d.OpponentDiscordID != nil && *d.OpponentDiscordID != "" {
			if actorID != *d.OpponentDiscordID {
				return ErrDuelNotParticipant
			}
		} else if actorID == d.ChallengerDiscordID {
			return ErrDuelSelf
		}

		if !accept {
			d.Status = models.DuelStatusDeclined
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			out = DuelResolution{Challenge: &d, Outcome: "declined"}
			return nil
		}

		oppID := actorID
		if d.OpponentDiscordID == nil || *d.OpponentDiscordID == "" {
			d.OpponentDiscordID = &oppID
			d.OpponentName = actorName
		}

		challenger, opponent, err := lockTwoUsers(tx, guild, d.ChallengerDiscordID, d.ChallengerName, oppID, actorName)
		if err != nil {
			return err
		}
		if opponent.BetLockoutUntil != nil && time.Now().Before(*opponent.BetLockoutUntil) {
			return fmt.Errorf("you are currently locked out from betting and duels until %s", opponent.BetLockoutUntil.Format(time.Kitchen))
		}
		if challenger.BetLockoutUntil != nil && time.Now().Before(*challenger.BetLockoutUntil) {
			return fmt.Errorf("the challenger is currently locked out from betting and duels until %s", challenger.BetLockoutUntil.Format(time.Kitchen))
		}
		if challenger.Points < d.Wager {
			return ErrDuelChallengerFunds
		}
		if opponent.Points < d.Wager {
			return ErrDuelOpponentFunds
		}

		if d.GameType == models.DuelGameRPS {
			d.Status = models.DuelStatusPicking
			d.ExpiresAt = time.Now().UTC().Add(DuelExpiry)
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			out = DuelResolution{Challenge: &d, Outcome: "picking"}
			return nil
		}

		outcome, summary, rErr := resolveInstantDuelGame(&d, challenger, opponent)
		if rErr != nil {
			return rErr
		}
		if err := tx.Save(challenger).Error; err != nil {
			return err
		}
		if err := tx.Save(opponent).Error; err != nil {
			return err
		}
		if err := tx.Save(&d).Error; err != nil {
			return err
		}
		out = DuelResolution{Challenge: &d, Outcome: outcome, Summary: summary}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if bizErr != nil {
		return nil, bizErr
	}
	if out.Challenge != nil && out.Challenge.Status == models.DuelStatusCompleted {
		RecordQuestEvent(db, guild.GuildID, out.Challenge.ChallengerDiscordID, models.QuestEventDuelPlayed, 1)
		if out.Challenge.OpponentDiscordID != nil && *out.Challenge.OpponentDiscordID != "" {
			RecordQuestEvent(db, guild.GuildID, *out.Challenge.OpponentDiscordID, models.QuestEventDuelPlayed, 1)
		}
		if out.Challenge.WinnerDiscordID != nil && *out.Challenge.WinnerDiscordID != "" {
			winnerID := *out.Challenge.WinnerDiscordID
			RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelWon, 1)
			if out.Challenge.GameType == models.DuelGameRPS {
				RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelRPSWon, 1)
			} else {
				RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelLuckWon, 1)
			}
		}
	}
	return &out, nil
}

func resolveInstantDuelGame(d *models.DuelChallenge, challenger, opponent *models.User) (string, string, error) {
	d.Status = models.DuelStatusCompleted
	switch d.GameType {
	case models.DuelGameCoinFlip:
		flip, err := randIntN(2)
		if err != nil {
			return "", "", err
		}
		if flip == 0 {
			d.ChallengerMove = "Heads"
			d.OpponentMove = "Tails"
			challenger.Points += d.Wager
			opponent.Points -= d.Wager
			w := challenger.DiscordID
			d.WinnerDiscordID = &w
			return "challenger", "🪙 Coin landed on **Heads**!", nil
		}
		d.ChallengerMove = "Heads"
		d.OpponentMove = "Tails"
		opponent.Points += d.Wager
		challenger.Points -= d.Wager
		w := opponent.DiscordID
		d.WinnerDiscordID = &w
		return "opponent", "🪙 Coin landed on **Tails**!", nil

	case models.DuelGameDiceRoll:
		r1, err := randIntN(100)
		if err != nil {
			return "", "", err
		}
		r2, err := randIntN(100)
		if err != nil {
			return "", "", err
		}
		roll1 := int(r1) + 1
		roll2 := int(r2) + 1
		d.ChallengerMove = fmt.Sprintf("%d", roll1)
		d.OpponentMove = fmt.Sprintf("%d", roll2)
		summary := fmt.Sprintf("🎲 <@%s> rolled **%d** vs <@%s> rolled **%d**",
			challenger.DiscordID, roll1, opponent.DiscordID, roll2)
		if roll1 == roll2 {
			return "tie", summary, nil
		}
		if roll1 > roll2 {
			challenger.Points += d.Wager
			opponent.Points -= d.Wager
			w := challenger.DiscordID
			d.WinnerDiscordID = &w
			return "challenger", summary, nil
		}
		opponent.Points += d.Wager
		challenger.Points -= d.Wager
		w := opponent.DiscordID
		d.WinnerDiscordID = &w
		return "opponent", summary, nil
	}
	return "", "", ErrDuelInvalidGame
}

type RPSMoveResult struct {
	Challenge      *models.DuelChallenge
	ReadyToResolve bool
	AlreadyMoved   bool
	Outcome        string
	Summary        string
}

func SubmitRPSMove(db *gorm.DB, guild *models.Guild, challengeID uint, actorID, move string) (*RPSMoveResult, error) {
	if db == nil || guild == nil || strings.TrimSpace(actorID) == "" {
		return nil, errors.New("db, guild, and actorID are required")
	}
	move = strings.ToLower(strings.TrimSpace(move))
	if move != "rock" && move != "paper" && move != "scissors" {
		return nil, ErrDuelInvalidMove
	}
	var out RPSMoveResult
	var bizErr error
	err := db.Transaction(func(tx *gorm.DB) error {
		var d models.DuelChallenge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ? AND deleted_at IS NULL", challengeID, guild.GuildID).
			First(&d).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDuelNotFound
			}
			return err
		}
		if d.Status != models.DuelStatusPicking || d.GameType != models.DuelGameRPS {
			return ErrDuelAlreadyFinished
		}
		if time.Now().UTC().After(d.ExpiresAt) {
			d.Status = models.DuelStatusExpired
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			bizErr = ErrDuelExpired
			return nil
		}
		oppID := ""
		if d.OpponentDiscordID != nil {
			oppID = *d.OpponentDiscordID
		}
		if actorID == d.ChallengerDiscordID {
			if d.ChallengerMove != "" {
				out = RPSMoveResult{Challenge: &d, AlreadyMoved: true}
				return nil
			}
			d.ChallengerMove = move
		} else if actorID == oppID {
			if d.OpponentMove != "" {
				out = RPSMoveResult{Challenge: &d, AlreadyMoved: true}
				return nil
			}
			d.OpponentMove = move
		} else {
			return ErrDuelNotParticipant
		}

		if d.ChallengerMove == "" || d.OpponentMove == "" {
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			out = RPSMoveResult{Challenge: &d}
			return nil
		}

		challenger, opponent, err := lockTwoUsers(tx, guild, d.ChallengerDiscordID, d.ChallengerName, oppID, d.OpponentName)
		if err != nil {
			return err
		}
		if challenger.Points < d.Wager {
			d.Status = models.DuelStatusExpired
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			bizErr = ErrDuelChallengerFunds
			return nil
		}
		if opponent.Points < d.Wager {
			d.Status = models.DuelStatusExpired
			if err := tx.Save(&d).Error; err != nil {
				return err
			}
			bizErr = ErrDuelOpponentFunds
			return nil
		}

		d.Status = models.DuelStatusCompleted
		res := ResolveRPS(d.ChallengerMove, d.OpponentMove)
		summary := fmt.Sprintf("<@%s> chose **%s** vs <@%s> chose **%s**",
			challenger.DiscordID, rpsEmoji(d.ChallengerMove), opponent.DiscordID, rpsEmoji(d.OpponentMove))

		outcome := "tie"
		if res == 1 {
			outcome = "challenger"
			challenger.Points += d.Wager
			opponent.Points -= d.Wager
			w := challenger.DiscordID
			d.WinnerDiscordID = &w
		} else if res == 2 {
			outcome = "opponent"
			opponent.Points += d.Wager
			challenger.Points -= d.Wager
			w := opponent.DiscordID
			d.WinnerDiscordID = &w
		}
		if err := tx.Save(challenger).Error; err != nil {
			return err
		}
		if err := tx.Save(opponent).Error; err != nil {
			return err
		}
		if err := tx.Save(&d).Error; err != nil {
			return err
		}
		out = RPSMoveResult{
			Challenge:      &d,
			ReadyToResolve: true,
			Outcome:        outcome,
			Summary:        summary,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if bizErr != nil {
		return nil, bizErr
	}
	if out.ReadyToResolve && out.Challenge != nil {
		RecordQuestEvent(db, guild.GuildID, out.Challenge.ChallengerDiscordID, models.QuestEventDuelPlayed, 1)
		if out.Challenge.OpponentDiscordID != nil && *out.Challenge.OpponentDiscordID != "" {
			RecordQuestEvent(db, guild.GuildID, *out.Challenge.OpponentDiscordID, models.QuestEventDuelPlayed, 1)
		}
		if out.Challenge.WinnerDiscordID != nil && *out.Challenge.WinnerDiscordID != "" {
			winnerID := *out.Challenge.WinnerDiscordID
			RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelWon, 1)
			if out.Challenge.GameType == models.DuelGameRPS {
				RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelRPSWon, 1)
			} else {
				RecordQuestEvent(db, guild.GuildID, winnerID, models.QuestEventDuelLuckWon, 1)
			}
		}
	}
	return &out, nil
}
