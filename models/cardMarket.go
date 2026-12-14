package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	CardMarketStatusActive    = "active"
	CardMarketStatusSold      = "sold"
	CardMarketStatusCancelled = "cancelled"
	CardMarketStatusExpired   = "expired"
)

type CardMarketListing struct {
	gorm.Model
	ID              uint       `gorm:"primaryKey"`
	GuildID         string     `gorm:"index;size:64;not null"`
	SellerUserID    uint       `gorm:"index;not null"`
	SellerDiscordID string     `gorm:"index;size:64;not null"`
	SellerUsername  string     `gorm:"size:128"`
	CardID          uint       `gorm:"index;not null"`
	CardCode        string     `gorm:"size:64;not null"`
	CardName        string     `gorm:"size:120;not null"`
	Description     string     `gorm:"size:300"`
	FlavorText      string     `gorm:"size:220"`
	Rarity          string     `gorm:"size:32;not null"`
	Expansion       string     `gorm:"size:64"`
	Price           float64    `gorm:"not null"`
	Status          string     `gorm:"index;size:24;not null;default:'active'"`
	BuyerDiscordID  *string    `gorm:"size:64"`
	BuyerUsername   *string    `gorm:"size:128"`
	PoolFee         float64    `gorm:"default:0"`
	SellerNet       float64    `gorm:"default:0"`
	ExpiresAt       time.Time  `gorm:"index;not null"`
	SoldAt          *time.Time
}
