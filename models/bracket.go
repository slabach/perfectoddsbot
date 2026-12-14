package models

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

const (
	BracketModePlayer   = "player"
	BracketModeShowdown = "showdown"
	BracketModeSports   = "sports"

	BracketStatusOpen      = "open"
	BracketStatusActive    = "active"
	BracketStatusCompleted = "completed"
	BracketStatusCancelled = "cancelled"

	BracketSeedRandom    = "random"
	BracketSeedManual    = "manual"
	BracketSeedWatchlist = "watchlist"
	BracketSeedSports    = "sports"

	BracketTiebreakHigherSeed = "higher_seed"
	BracketTiebreakCoinFlip   = "coin_flip"

	BracketMatchStatusPending   = "pending"
	BracketMatchStatusOpen      = "open"
	BracketMatchStatusBye       = "bye"
	BracketMatchStatusCompleted = "completed"
)

type Bracket struct {
	gorm.Model
	GuildID              string                  `gorm:"size:64;index;not null"`
	Title                string                  `gorm:"size:120;not null"`
	Description          string                  `gorm:"size:500"`
	Mode                 string                  `gorm:"size:24;not null;default:'showdown'"`
	Status               string                  `gorm:"size:24;index;not null;default:'active'"`
	SeedMethod           string                  `gorm:"size:24;default:'random'"`
	BracketSize          int                     `gorm:"not null;default:8"`
	TotalRounds          int                     `gorm:"not null;default:3"`
	CurrentRound         int                     `gorm:"not null;default:1"`
	ChannelID            string                  `gorm:"size:64"`
	CreatedByDiscordID   string                  `gorm:"size:64"`
	CreatedByName        string                  `gorm:"size:128"`
	RoundDurationMinutes int                     `gorm:"not null;default:0"`
	CurrentRoundEndsAt   *time.Time              `gorm:"index"`
	TiebreakMode         string                  `gorm:"size:24;not null;default:'higher_seed'"`
	FuturesBetID         *uint                   `gorm:"index"`
	ChallengeEnabled     bool                    `gorm:"not null;default:false"`
	ChallengeEntryFee    float64                 `gorm:"not null;default:0"`
	ChallengePrize       float64                 `gorm:"not null;default:0"`
	ChallengeLockedAt    *time.Time
	ChallengeSettled     bool                    `gorm:"not null;default:false"`
	WinnerEntrantID      *uint
	CompletedAt          *time.Time
	SportsTemplateID     *uint                   `gorm:"index"`
	SportKey             string                  `gorm:"size:16;index"`
	AutoLockAt           *time.Time              `gorm:"index"`
	ReseedDivisional     bool                    `gorm:"not null;default:false"`
	HasRegions           bool                    `gorm:"not null;default:false"`
	Entrants             []BracketEntrant        `gorm:"foreignKey:BracketID"`
	Matches              []BracketMatch          `gorm:"foreignKey:BracketID"`
	ChallengeEntries     []BracketChallengeEntry `gorm:"foreignKey:BracketID"`
}

type BracketEntrant struct {
	gorm.Model
	BracketID       uint    `gorm:"index;not null"`
	Seed            int     `gorm:"not null"`
	Name            string  `gorm:"size:100;not null"`
	DiscordID       *string `gorm:"size:64"`
	WatchlistItemID *uint
	ImageURL        string `gorm:"size:512"`
	EliminatedRound *int
	ExternalTeamID  string `gorm:"size:64;index"`
	Region          string `gorm:"size:32"`
	ConferenceSeed  int    `gorm:"not null;default:0"`
}

type BracketMatch struct {
	gorm.Model
	BracketID        uint       `gorm:"index;not null"`
	Round            int        `gorm:"not null"`
	MatchNumber      int        `gorm:"not null"`
	Entrant1ID       *uint
	Entrant2ID       *uint
	WinnerID         *uint
	Status           string     `gorm:"size:24;index;not null;default:'pending'"`
	BetID            *uint      `gorm:"index"`
	SpreadBetID      *uint      `gorm:"index"`
	DiscordMessageID *string    `gorm:"size:64"`
	Votes1           int        `gorm:"not null;default:0"`
	Votes2           int        `gorm:"not null;default:0"`
	ClosedAt         *time.Time
	Region           string     `gorm:"size:32"`
	SeriesBestOf     int        `gorm:"not null;default:1"`
	SeriesWins1      int        `gorm:"not null;default:0"`
	SeriesWins2      int        `gorm:"not null;default:0"`
	ExternalGameID   string     `gorm:"size:64"`
}

type BracketVote struct {
	gorm.Model
	BracketID     uint   `gorm:"index;not null"`
	MatchID       uint   `gorm:"uniqueIndex:idx_bracket_vote_match_user;not null"`
	UserDiscordID string `gorm:"size:64;uniqueIndex:idx_bracket_vote_match_user;not null"`
	Choice        int    `gorm:"not null"`
}

type BracketChallengeEntry struct {
	gorm.Model
	BracketID     uint    `gorm:"uniqueIndex:idx_bracket_challenge_user;not null"`
	GuildID       string  `gorm:"size:64;index;not null"`
	UserDiscordID string  `gorm:"size:64;uniqueIndex:idx_bracket_challenge_user;not null"`
	Username      string  `gorm:"size:128"`
	PicksJSON     string  `gorm:"type:text"`
	Score         int     `gorm:"not null;default:0"`
	CorrectPicks  int     `gorm:"not null;default:0"`
	MaxPossible   int     `gorm:"not null;default:0"`
	EntryFeePaid  float64 `gorm:"not null;default:0"`
	PayoutAwarded float64 `gorm:"not null;default:0"`
	Won           bool    `gorm:"not null;default:false"`
}

// MatchKey returns the canonical prediction map key (e.g., "R1M1").
func MatchKey(round, matchNumber int) string {
	return fmt.Sprintf("R%dM%d", round, matchNumber)
}

// RoundLabel returns a human-friendly tournament round label.
func RoundLabel(round, totalRounds int) string {
	remaining := totalRounds - round + 1
	switch remaining {
	case 1:
		return "Finals"
	case 2:
		return "Semifinals"
	case 3:
		return "Quarterfinals"
	case 4:
		return "Round of 16"
	case 5:
		return "Round of 32"
	case 6:
		return "Round of 64"
	default:
		return fmt.Sprintf("Round %d", round)
	}
}
