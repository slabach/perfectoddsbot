package models

import (
	"time"

	"gorm.io/gorm"
)

type SportsTemplateEntrant struct {
	SlotSeed        int      `json:"slotSeed"`
	DisplaySeed     int      `json:"displaySeed"`
	Region          string   `json:"region,omitempty"`
	Name            string   `json:"name"`
	ShortName       string   `json:"shortName,omitempty"`
	ExternalTeamID  string   `json:"externalTeamId,omitempty"`
	PlayInTeamIDs   []string `json:"playInTeamIds,omitempty"`
	ImageURL        string   `json:"imageUrl,omitempty"`
	EliminatedRound *int     `json:"eliminatedRound,omitempty"`
}

type SportsTemplateMatch struct {
	Round          int        `json:"round"`
	MatchNumber    int        `json:"matchNumber"`
	Region         string     `json:"region,omitempty"`
	Entrant1Slot   *int       `json:"entrant1Slot,omitempty"`
	Entrant2Slot   *int       `json:"entrant2Slot,omitempty"`
	WinnerSlot     *int       `json:"winnerSlot,omitempty"`
	Status         string     `json:"status"`
	SeriesBestOf   int        `json:"seriesBestOf"`
	SeriesWins1    int        `json:"seriesWins1"`
	SeriesWins2    int        `json:"seriesWins2"`
	ExternalGameID string     `json:"externalGameId,omitempty"`
	StartsAt       *time.Time `json:"startsAt,omitempty"`
}

type SportsBracketTemplate struct {
	gorm.Model
	TemplateKey      string     `gorm:"size:64;uniqueIndex;not null"`
	SportKey         string     `gorm:"size:16;index;not null"`
	SeasonYear       int        `gorm:"not null"`
	Title            string     `gorm:"size:120;not null"`
	Description      string     `gorm:"size:500"`
	Status           string     `gorm:"size:24;index;not null;default:'open'"`
	BracketSize      int        `gorm:"not null;default:16"`
	TotalRounds      int        `gorm:"not null;default:4"`
	HasRegions       bool       `gorm:"not null;default:false"`
	ReseedDivisional bool       `gorm:"not null;default:false"`
	LocksAt          *time.Time
	EntrantsJSON     string `gorm:"type:longtext"`
	MatchesJSON      string `gorm:"type:longtext"`
	LastSyncedAt     *time.Time
	SyncNotes        string `gorm:"size:500"`
}
