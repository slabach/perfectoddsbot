package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	QuestEventDailyClaim         = "daily_claim"
	QuestEventChatMessage        = "chat_message"
	QuestEventChatActiveDay      = "chat_active_day"
	QuestEventBetPlaced          = "bet_placed"
	QuestEventBetActiveDay       = "bet_active_day"
	QuestEventBetWagered         = "bet_wagered"
	QuestEventBetWon             = "bet_won"
	QuestEventBetWonPoints       = "bet_won_points"
	QuestEventUnderdogBetWon     = "underdog_bet_won"
	QuestEventParlayPlaced       = "parlay_placed"
	QuestEventParlayWon          = "parlay_won"
	QuestEventDuelPlayed         = "duel_played"
	QuestEventDuelActiveDay      = "duel_active_day"
	QuestEventDuelWon            = "duel_won"
	QuestEventDuelRPSWon         = "duel_rps_won"
	QuestEventDuelLuckWon        = "duel_luck_won"
	QuestEventTipSent            = "tip_sent"
	QuestEventTipPoints          = "tip_points"
	QuestEventStorePurchase      = "store_purchase"
	QuestEventCardDrawn          = "card_drawn"
	QuestEventCardDrawDay        = "card_draw_day"
	QuestEventCardPlayed         = "card_played"
	QuestEventCardRarePulled     = "card_rare_pulled"
	QuestEventWatchlistRated     = "watchlist_rated"
	QuestEventWatchlistAdded     = "watchlist_added"
	QuestEventWatchlistMilestone = "watchlist_milestone"
	QuestEventWatchlistPollVoted = "watchlist_poll_voted"
	QuestEventBracketVoted       = "bracket_voted"
	QuestEventChatDropClaimed    = "chat_drop_claimed"
	QuestEventChatDropFlashWon   = "chat_drop_flash_won"
)

type UserWeeklyQuest struct {
	gorm.Model
	ID            uint       `gorm:"primaryKey"`
	GuildID       string     `gorm:"uniqueIndex:idx_user_weekly_quest;size:64;not null"`
	UserDiscordID string     `gorm:"uniqueIndex:idx_user_weekly_quest;size:64;not null"`
	WeekStart     string     `gorm:"uniqueIndex:idx_user_weekly_quest;size:16;not null"`
	Slot          int        `gorm:"uniqueIndex:idx_user_weekly_quest;not null"` // 1..3 = quests, 0 = Complete-All-3 Bonus
	QuestKey      string     `gorm:"size:48;not null"`
	EventType     string     `gorm:"size:48;index;not null"`
	Title         string     `gorm:"size:120;not null"`
	Description   string     `gorm:"size:250;not null"`
	Target             int        `gorm:"not null;default:1"`
	Progress           int        `gorm:"not null;default:0"`
	Reward             float64    `gorm:"not null;default:25"`
	OncePerDay         bool       `gorm:"default:false"`
	LastProgressedDate string     `gorm:"size:16;default:''"`
	RerollsUsed        int        `gorm:"default:0"`
	CompletedAt        *time.Time
	ClaimedAt          *time.Time
}
