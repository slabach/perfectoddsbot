package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	IntegritySeverityHigh   = "high"
	IntegritySeverityMedium = "medium"
)

// BetIntegrityAlert flags custom bet resolutions performed by a non-admin who had a winning
// straight wager or winning parlay leg on that bet so server admins can audit potential farming.
type BetIntegrityAlert struct {
	gorm.Model
	ID                  uint   `gorm:"primaryKey"`
	GuildID             string `gorm:"size:64;index;not null"`
	BetID               uint   `gorm:"index;not null"`
	BetDescription      string
	WinningOption       int
	WinningOptionName   string
	CreatedByDiscordID  string `gorm:"size:64"`
	CreatedByUsername   string
	ResolvedByDiscordID string `gorm:"size:64;index;not null"`
	ResolvedByUsername  string
	ResolverCreatedBet  bool
	Severity            string `gorm:"size:16;not null"` // "high" (creator==resolver) or "medium"
	StraightPayoutWon   float64
	WinningParlayCount  int
	Source              string `gorm:"size:16"` // "discord" or "web"
	Reviewed            bool   `gorm:"default:false;index"`
	ReviewedByDiscordID string `gorm:"size:64"`
	ReviewedAt          *time.Time
}
