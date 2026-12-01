package models

import (
	"time"

	"gorm.io/gorm"
)

type CardDrawHistory struct {
	ID            uint           `gorm:"primaryKey"`
	CreatedAt     time.Time      `gorm:"index"`
	UpdatedAt     time.Time
	DeletedAt     gorm.DeletedAt `gorm:"index"`
	GuildID       string         `gorm:"index;size:64;not null"`
	UserDiscordID string         `gorm:"index;size:64;not null"`
	Username      string         `gorm:"size:128"`
	CardID        uint           `gorm:"index"`
	CardCode      string         `gorm:"size:64"`
	CardName      string         `gorm:"size:255"`
	Rarity        string         `gorm:"size:64"`
	Expansion     string         `gorm:"size:64"`
	Cost          float64        `gorm:"default:0"`
}
