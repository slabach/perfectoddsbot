package models

import "gorm.io/gorm"

const (
	CustomCardEffectGainPoints     = "gain_points"
	CustomCardEffectLosePointsPool = "lose_points_pool"
	CustomCardEffectStealRandom    = "steal_random"
	CustomCardEffectGiftRandom     = "gift_random"
	CustomCardEffectPoolSlice      = "pool_slice"
	CustomCardEffectFlavorOnly     = "flavor_only"

	MaxCustomCardsPerGuild = 25
)

type GuildCustomCard struct {
	gorm.Model
	ID                 uint    `gorm:"primaryKey"`
	GuildID            string  `gorm:"index;size:64;not null"`
	Name               string  `gorm:"size:80;not null"`
	Description        string  `gorm:"size:280;not null"`
	FlavorText         string  `gorm:"size:220"`
	Rarity             string  `gorm:"size:16;not null;default:'Common'"`
	EffectType         string  `gorm:"size:32;not null;default:'flavor_only'"`
	EffectValue        float64 `gorm:"not null;default:0"`
	Weight             int     `gorm:"not null;default:10"`
	Enabled            bool    `gorm:"default:true"`
	CreatedByDiscordID string  `gorm:"size:64"`
}
