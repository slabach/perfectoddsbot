package models

import (
	"sort"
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
	CreatedByDiscordID *string     `gorm:"size:64;index"`
	Spread             *float64
	OpeningSpread      *float64
	WatchlistItemID    *uint       `gorm:"index"`
	RatingOverUnder    *float64
	BracketID          *uint       `gorm:"index"`
	BracketMatchID     *uint       `gorm:"index"`
	WinningOption      *int
	ResolvedAt         *time.Time  `gorm:"index"`
	Options            []BetOption `gorm:"foreignKey:BetID"`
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

// IsMultiOption reports whether this bet has 3 or more outcomes stored in BetOption.
func (b Bet) IsMultiOption() bool {
	return len(b.Options) >= 3
}

// OptionCount returns the number of betting options (2 for legacy binary bets).
func (b Bet) OptionCount() int {
	if len(b.Options) >= 2 {
		return len(b.Options)
	}
	return 2
}

// NormalizedOptions returns all options sorted by OptionNumber ascending, synthesizing
// the 2 legacy Option1/Option2 entries when Bet.Options has fewer than 2 rows.
func (b Bet) NormalizedOptions() []BetOption {
	if len(b.Options) >= 2 {
		out := make([]BetOption, len(b.Options))
		copy(out, b.Options)
		sort.Slice(out, func(i, j int) bool {
			return out[i].OptionNumber < out[j].OptionNumber
		})
		return out
	}
	return []BetOption{
		{BetID: b.ID, OptionNumber: 1, Label: b.Option1, Odds: b.Odds1, BetCount: b.BetsOption1},
		{BetID: b.ID, OptionNumber: 2, Label: b.Option2, Odds: b.Odds2, BetCount: b.BetsOption2},
	}
}

// OptionLabel returns the display label for the 1-based option index.
func (b Bet) OptionLabel(option int) string {
	for _, opt := range b.Options {
		if opt.OptionNumber == option {
			return opt.Label
		}
	}
	if option == 1 {
		return b.Option1
	}
	if option == 2 {
		return b.Option2
	}
	return ""
}

// OptionOdds returns the American odds for the 1-based option index.
func (b Bet) OptionOdds(option int) int {
	for _, opt := range b.Options {
		if opt.OptionNumber == option {
			return opt.Odds
		}
	}
	if option == 1 {
		return b.Odds1
	}
	if option == 2 {
		return b.Odds2
	}
	return -110
}

// HasOption reports whether option is a valid 1-based option index on this bet.
func (b Bet) HasOption(option int) bool {
	if len(b.Options) >= 2 {
		for _, opt := range b.Options {
			if opt.OptionNumber == option {
				return true
			}
		}
		return false
	}
	return option == 1 || option == 2
}
