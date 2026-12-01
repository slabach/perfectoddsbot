package models

import "time"

// PortalUserDaily stores 1 aggregated row per (Eastern Time day, signed-in Discord user).
type PortalUserDaily struct {
	ID            uint      `gorm:"primaryKey"`
	Day           string    `gorm:"uniqueIndex:idx_portal_day_user;size:10;not null"` // YYYY-MM-DD (America/New_York)
	UserDiscordID string    `gorm:"uniqueIndex:idx_portal_day_user;index;size:64;not null"`
	Username      string    `gorm:"size:128"`
	LastGuildID   string    `gorm:"size:64"`
	LastGuildName string    `gorm:"size:128"`
	PageViews     int       `gorm:"default:0"`
	ActionsCount  int       `gorm:"default:0"`
	LoginCount    int       `gorm:"default:0"`
	FirstSeenAt   time.Time
	LastSeenAt    time.Time `gorm:"index"`
}

// PortalHourlyStat stores 1 aggregated row per Eastern Time hour (24 rows/day).
type PortalHourlyStat struct {
	ID               uint   `gorm:"primaryKey"`
	HourBucket       string `gorm:"uniqueIndex;size:13;not null"` // YYYY-MM-DDTHH (America/New_York)
	ActiveUsers      int    `gorm:"default:0"`
	PageViews        int    `gorm:"default:0"`
	ActionsCount     int    `gorm:"default:0"`
	Logins           int    `gorm:"default:0"`
	PublicShareViews int    `gorm:"default:0"`
}

// PortalFeatureDaily stores daily counts by tab name, guild ID, or device type.
type PortalFeatureDaily struct {
	ID         uint   `gorm:"primaryKey"`
	Day        string `gorm:"uniqueIndex:idx_portal_feat_day;size:10;not null"`
	MetricType string `gorm:"uniqueIndex:idx_portal_feat_day;size:16;not null"` // "tab" | "guild" | "device"
	MetricKey  string `gorm:"uniqueIndex:idx_portal_feat_day;size:64;not null"` // tab key, guild_id, or "mobile"|"desktop"
	Label      string `gorm:"size:128"`
	Views      int    `gorm:"default:0"`
}
