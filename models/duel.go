package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	DuelGameCoinFlip = "coin_flip"
	DuelGameDiceRoll = "dice_roll"
	DuelGameRPS      = "rps"

	DuelStatusPending   = "pending"
	DuelStatusPicking   = "picking"
	DuelStatusCompleted = "completed"
	DuelStatusDeclined  = "declined"
	DuelStatusExpired   = "expired"
)

type DuelChallenge struct {
	gorm.Model
	ID                  uint      `gorm:"primaryKey"`
	GuildID             string    `gorm:"size:64;index;not null"`
	ChannelID           string    `gorm:"size:64"`
	MessageID           *string   `gorm:"size:64"`
	ChallengerDiscordID string    `gorm:"size:64;index;not null"`
	ChallengerName      string    `gorm:"size:128"`
	OpponentDiscordID   *string   `gorm:"size:64"`
	OpponentName        string    `gorm:"size:128"`
	GameType            string    `gorm:"size:24;not null"`
	Wager               float64   `gorm:"not null"`
	ChallengerMove      string    `gorm:"size:16"`
	OpponentMove        string    `gorm:"size:16"`
	Status              string    `gorm:"size:24;index;not null"`
	WinnerDiscordID     *string   `gorm:"size:64"`
	ExpiresAt           time.Time `gorm:"index"`
}
