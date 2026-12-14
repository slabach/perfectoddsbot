package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	StoreItemTypeCardOverride  = "card_override"
	StoreItemTypeUtility       = "utility"
	StoreItemTypeDiscordRole   = "discord_role"
	StoreItemTypeCustomVoucher = "custom_voucher"

	UtilityStreakFreeze        = "streak_freeze"
	UtilityDoubleTimeBoost     = "double_time_boost"
	UtilityDrawCooldownReset   = "draw_cooldown_reset"
	UtilityExtraNominationSlot = "extra_nomination_slot"
	UtilityCustomBetPass       = "custom_bet_pass"
	UtilityWheelBoostTicket    = "wheel_boost_ticket"

	StorePurchaseAutoFulfilled = "auto_fulfilled"
	StorePurchasePending       = "pending"
	StorePurchaseFulfilled     = "fulfilled"
	StorePurchaseRefunded      = "refunded"
)

type GuildStoreItem struct {
	gorm.Model
	ID                uint    `gorm:"primaryKey"`
	GuildID           string  `gorm:"size:64;index;not null"`
	ItemType          string  `gorm:"size:24;index;not null"`
	RefKey            string  `gorm:"size:64;index"`
	Name              string  `gorm:"size:100;not null"`
	Description       string  `gorm:"size:300"`
	Emoji             string  `gorm:"size:32"`
	Price             float64 `gorm:"default:0"`
	Enabled           bool    `gorm:"default:true"`
	StockRemaining    *int
	MaxPerUser        int     `gorm:"default:0"`
	CooldownHours     int     `gorm:"default:0"`
	RoleID            *string `gorm:"size:64"`
	RoleName          string  `gorm:"size:100"`
	RoleDurationHours int     `gorm:"default:0"`
	SendPointsToPool  bool    `gorm:"default:false"`
	SortOrder         int     `gorm:"default:0"`
}

type StorePurchase struct {
	gorm.Model
	ID                   uint       `gorm:"primaryKey"`
	GuildID              string     `gorm:"size:64;index;not null"`
	UserID               uint       `gorm:"index;not null"`
	DiscordID            string     `gorm:"size:64;index;not null"`
	Username             string     `gorm:"size:128"`
	StoreItemID          uint       `gorm:"index"`
	RefKey               string     `gorm:"size:64;index"`
	ItemType             string     `gorm:"size:24;not null"`
	ItemNameSnapshot     string     `gorm:"size:100;not null"`
	PricePaid            float64    `gorm:"default:0"`
	Status               string     `gorm:"size:24;index;not null"`
	SendPointsToPool     bool       `gorm:"default:false"`
	RoleID               *string    `gorm:"size:64"`
	RoleExpired          bool       `gorm:"default:false;index"`
	ExpiresAt            *time.Time `gorm:"index"`
	ChannelID            string     `gorm:"size:64"`
	MessageID            *string    `gorm:"size:64"`
	FulfilledByDiscordID *string    `gorm:"size:64"`
	FulfilledAt          *time.Time
}

type UserStoreItem struct {
	gorm.Model
	ID            uint   `gorm:"primaryKey"`
	GuildID       string `gorm:"uniqueIndex:idx_user_store_item;size:64;not null"`
	UserDiscordID string `gorm:"uniqueIndex:idx_user_store_item;size:64;not null"`
	RefKey        string `gorm:"uniqueIndex:idx_user_store_item;size:64;not null"`
	Quantity      int    `gorm:"default:0"`
}
