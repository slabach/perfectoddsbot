package models

import (
	"time"

	"gorm.io/gorm"
)

type BroadcastLog struct {
	ID           uint           `gorm:"primaryKey"`
	CreatedAt    time.Time      `gorm:"index"`
	UpdatedAt    time.Time
	DeletedAt    gorm.DeletedAt `gorm:"index"`
	SenderID     string         `gorm:"size:64;not null"`
	SenderName   string         `gorm:"size:128"`
	Format       string         `gorm:"size:16;not null"` // "embed" | "text"
	Title        string         `gorm:"size:256"`
	Message      string         `gorm:"type:text;not null"`
	Color        string         `gorm:"size:16"`
	Footer       string         `gorm:"size:256"`
	TotalTargets int            `gorm:"default:0"`
	SentCount    int            `gorm:"default:0"`
	FailedCount  int            `gorm:"default:0"`
	SkippedCount int            `gorm:"default:0"`
}
