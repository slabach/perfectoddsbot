package models

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	gorm.Model
	ID                   uint   `gorm:"primaryKey"`
	DiscordID            string `gorm:"uniqueIndex:user_guild_idx; size:64"`
	GuildID              string `gorm:"uniqueIndex:user_guild_idx; size:64"`
	Points               float64
	Username             *string
	TotalBetsWon         int     `gorm:"default:0"`
	TotalBetsLost        int     `gorm:"default:0"`
	TotalPointsWon       float64 `gorm:"default:0"`
	TotalPointsLost      float64 `gorm:"default:0"`
	FirstCardDrawCycle   *time.Time
	CardDrawCount        int `gorm:"default:0"`
	CardDrawTimeoutUntil *time.Time
	BetLockoutUntil      *time.Time
	LastActiveAt         *time.Time
	TotalCardsDrawn      int `gorm:"default:0"`
	DailyStreak          int `gorm:"default:0"`
	LastDailyClaimDate   string `gorm:"size:16;default:''"`
	DoublePointsUntil    *time.Time
}
