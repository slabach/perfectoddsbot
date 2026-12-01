package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	ContactStatusNew      = "new"
	ContactStatusRead     = "read"
	ContactStatusResolved = "resolved"
)

type ContactMessage struct {
	ID              uint           `gorm:"primaryKey"`
	CreatedAt       time.Time      `gorm:"index"`
	UpdatedAt       time.Time
	DeletedAt       gorm.DeletedAt `gorm:"index"`
	Category        string         `gorm:"size:32;not null"` // support | bug | feature | billing | privacy | other
	Subject         string         `gorm:"size:160;not null"`
	Message         string         `gorm:"type:text;not null"`
	ContactName     string         `gorm:"size:128"`
	ContactEmail    string         `gorm:"size:255"`
	DiscordUserID   string         `gorm:"index;size:64"`
	DiscordUsername string         `gorm:"size:128"`
	GuildID         string         `gorm:"size:64"`
	GuildName       string         `gorm:"size:128"`
	Status          string         `gorm:"index;size:16;default:'new'"`
	AdminNotes      string         `gorm:"type:text"`
	LastReplyText   string         `gorm:"type:text"`
	LastRepliedAt   *time.Time
}
