package models

import "gorm.io/gorm"

type BetOption struct {
	gorm.Model
	ID           uint   `gorm:"primaryKey"`
	BetID        uint   `gorm:"uniqueIndex:idx_bet_option_num;not null"`
	OptionNumber int    `gorm:"uniqueIndex:idx_bet_option_num;not null"`
	Label        string `gorm:"size:75;not null"`
	Odds         int    `gorm:"not null;default:-110"`
	BetCount     int    `gorm:"default:0"`
}
