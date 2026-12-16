package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	ContactStatusNew      = "new"
	ContactStatusRead     = "read"
	ContactStatusResolved = "resolved"

	ContactAuthorUser  = "user"
	ContactAuthorAdmin = "admin"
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
	Locked          bool           `gorm:"default:false"`
	AdminUnread     bool           `gorm:"index;default:true"`
	UserUnread      bool           `gorm:"index;default:false"`
	AdminNotes      string         `gorm:"type:text"`
	LastReplyText   string         `gorm:"type:text"`
	LastRepliedAt   *time.Time
	LastMessageAt   *time.Time     `gorm:"index"`
	LastMessageBy   string         `gorm:"size:16"`
}

type ContactReply struct {
	ID               uint           `gorm:"primaryKey"`
	CreatedAt        time.Time      `gorm:"index"`
	DeletedAt        gorm.DeletedAt `gorm:"index"`
	ContactMessageID uint           `gorm:"index;not null"`
	AuthorRole       string         `gorm:"size:16;not null"` // "user" | "admin"
	AuthorDiscordID  string         `gorm:"size:64"`
	AuthorName       string         `gorm:"size:128"`
	Body             string         `gorm:"type:text;not null"`
	SentViaDM        bool           `gorm:"default:false"`
}

type ContactAttachment struct {
	ID                uint           `gorm:"primaryKey"`
	CreatedAt         time.Time
	DeletedAt         gorm.DeletedAt `gorm:"index"`
	ContactMessageID  uint           `gorm:"index;not null"`
	ContactReplyID    *uint          `gorm:"index"` // nil = attached to initial ticket post
	UploaderDiscordID string         `gorm:"size:64"`
	Filename          string         `gorm:"size:255;not null"`
	ContentType       string         `gorm:"size:64;not null"`
	SizeBytes         int64          `gorm:"not null"`
	Data              []byte         `gorm:"type:mediumblob;not null"`
}
