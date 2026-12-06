package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

type Bet struct {
	gorm.Model
	ID                 uint `gorm:"primaryKey"`
	Description        string
	Option1            string
	Option2            string
	Odds1              int
	Odds2              int
	Active             bool
	Paid               bool `gorm:"default:false"`
	GuildID            string
	BetsOption1        int
	BetsOption2        int
	MessageID          *string
	ChannelID          string
	Sport              string  `gorm:"size:16;index"`
	CfbdID             *string
	EspnID             *string
	ExternalSubID      *string `gorm:"size:64;index"`
	GameStartDate      *time.Time
	AdminCreated       bool
	CreatedByDiscordID *string  `gorm:"size:64;index"`
	Spread             *float64
	OpeningSpread      *float64
	WatchlistItemID    *uint    `gorm:"index"`
	RatingOverUnder    *float64
}

// EffectiveSport returns the normalized sport key ("cfb", "cbb", "nfl", "nba", "mlb", "nhl", "epl", "mma")
// for a sports bet, or "" for custom / watchlist bets.
func (b Bet) EffectiveSport() string {
	s := strings.ToLower(strings.TrimSpace(b.Sport))
	if s != "" {
		return s
	}
	if b.CfbdID != nil && strings.TrimSpace(*b.CfbdID) != "" {
		return "cfb"
	}
	if b.EspnID != nil && strings.TrimSpace(*b.EspnID) != "" {
		return "cbb"
	}
	return ""
}

// IsSportsBet reports whether this bet is tied to an automated external sports event.
func (b Bet) IsSportsBet() bool {
	return b.EffectiveSport() != ""
}
