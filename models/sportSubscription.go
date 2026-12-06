package models

import "gorm.io/gorm"

const (
	MaxTeamSubsPerSport = 2
	MaxUFCSubsPerGuild  = 1
	UFCModeMainEvent    = "main_event"
	UFCMainEventLabel   = "UFC Main Event"
)

// GuildSportSubscription tracks automated sports bet subscriptions for a guild.
// Team sports ("college", "nfl", "nba", "mlb", "nhl", "epl") allow up to MaxTeamSubsPerSport entries per sport.
// Combat sports ("mma") allow a single "main_event" subscription per guild.
type GuildSportSubscription struct {
	gorm.Model
	GuildID  string `gorm:"uniqueIndex:idx_guild_sport_team,priority:1;size:64;not null"`
	Sport    string `gorm:"uniqueIndex:idx_guild_sport_team,priority:2;size:16;not null"`
	TeamID   string `gorm:"uniqueIndex:idx_guild_sport_team,priority:3;size:64;not null"`
	TeamName string `gorm:"size:128;not null"`
	LogoURL  string `gorm:"size:255"`
}
