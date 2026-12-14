package models

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	CompetitionStatusActive     = "active"
	CompetitionStatusCompleting = "completing"
	CompetitionStatusCompleted  = "completed"
	CompetitionStatusCancelled  = "cancelled"

	CompetitionTiebreakCoWinners = "co_winners"
	CompetitionTiebreakBetsWon   = "bets_won"
)

type CompetitionStanding struct {
	Rank               int     `json:"rank"`
	DiscordID          string  `json:"discordId"`
	Username           string  `json:"username"`
	Points             float64 `json:"points"`
	CompetitionBetsWon int     `json:"competitionBetsWon"`
	IsWinner           bool    `json:"isWinner"`
}

type CompetitionAward struct {
	Key             string `json:"key"`
	Emoji           string `json:"emoji"`
	Title           string `json:"title"`
	WinnerDiscordID string `json:"winnerDiscordId"`
	WinnerName      string `json:"winnerName"`
	Detail          string `json:"detail"`
}

type PointsCompetition struct {
	gorm.Model
	ID                       uint       `gorm:"primaryKey"`
	GuildID                  string     `gorm:"size:64;index;not null"`
	Name                     string     `gorm:"size:120;not null"`
	ChannelID                string     `gorm:"size:64"`
	StartMessageID           *string    `gorm:"size:64"`
	StartedByDiscordID       string     `gorm:"size:64"`
	StartsAt                 time.Time
	EndsAt                   time.Time  `gorm:"index"`
	TiebreakMode             string     `gorm:"size:32;default:'co_winners'"`
	ResetOnStart             bool       `gorm:"default:false"`
	ResetOnEnd               bool       `gorm:"default:false"`
	WinnerRoleID             *string    `gorm:"size:64"`
	WinnerRoleName           string     `gorm:"size:100"`
	RemoveRoleFromPrevWinner bool       `gorm:"default:true"`
	Status                   string     `gorm:"size:24;default:'active';index"`
	IsLegacy                 bool       `gorm:"default:false;index"`
	PeriodLabel              string     `gorm:"size:80"`
	WinnerDiscordID          *string    `gorm:"size:64"`
	WinnerDiscordIDsJSON     string     `gorm:"type:json"`
	WinnerNameFallback       string     `gorm:"size:120"`
	WinnerPoints             float64    `gorm:"default:0"`
	Notes                    string     `gorm:"size:500"`
	FinalStandingsJSON       string     `gorm:"type:json"`
	AwardsJSON               string     `gorm:"type:json"`
	CompletedAt              *time.Time
}

func NormalizeCompetitionTiebreakMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CompetitionTiebreakBetsWon, "bets-won", "betswon":
		return CompetitionTiebreakBetsWon
	default:
		return CompetitionTiebreakCoWinners
	}
}

func (c *PointsCompetition) normalizeFields() {
	if c == nil {
		return
	}
	c.TiebreakMode = NormalizeCompetitionTiebreakMode(c.TiebreakMode)
	if strings.TrimSpace(c.Status) == "" {
		c.Status = CompetitionStatusActive
	}
	if strings.TrimSpace(c.WinnerDiscordIDsJSON) == "" {
		c.WinnerDiscordIDsJSON = "[]"
	}
	if strings.TrimSpace(c.FinalStandingsJSON) == "" {
		c.FinalStandingsJSON = "[]"
	}
	if strings.TrimSpace(c.AwardsJSON) == "" {
		c.AwardsJSON = "[]"
	}
}

func (c *PointsCompetition) BeforeCreate(tx *gorm.DB) error {
	c.normalizeFields()
	return nil
}

func (c *PointsCompetition) BeforeSave(tx *gorm.DB) error {
	c.normalizeFields()
	return nil
}

func (c *PointsCompetition) WinnerDiscordIDsSlice() []string {
	if c == nil {
		return []string{}
	}
	raw := strings.TrimSpace(c.WinnerDiscordIDsJSON)
	if raw != "" && raw != "[]" {
		var ids []string
		if err := json.Unmarshal([]byte(raw), &ids); err == nil && len(ids) > 0 {
			return ids
		}
	}
	if c.WinnerDiscordID != nil && strings.TrimSpace(*c.WinnerDiscordID) != "" {
		return []string{strings.TrimSpace(*c.WinnerDiscordID)}
	}
	return []string{}
}

func (c *PointsCompetition) SetWinnerDiscordIDs(ids []string) {
	if c == nil {
		return
	}
	cleaned := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	if len(cleaned) > 0 {
		first := cleaned[0]
		c.WinnerDiscordID = &first
	} else {
		c.WinnerDiscordID = nil
	}
	if b, err := json.Marshal(cleaned); err == nil {
		c.WinnerDiscordIDsJSON = string(b)
	} else {
		c.WinnerDiscordIDsJSON = "[]"
	}
}

func (c *PointsCompetition) FinalStandingsSlice() []CompetitionStanding {
	if c == nil || strings.TrimSpace(c.FinalStandingsJSON) == "" {
		return []CompetitionStanding{}
	}
	var out []CompetitionStanding
	if err := json.Unmarshal([]byte(c.FinalStandingsJSON), &out); err != nil {
		return []CompetitionStanding{}
	}
	return out
}

func (c *PointsCompetition) SetFinalStandings(standings []CompetitionStanding) {
	if c == nil {
		return
	}
	if standings == nil {
		standings = []CompetitionStanding{}
	}
	if b, err := json.Marshal(standings); err == nil {
		c.FinalStandingsJSON = string(b)
	} else {
		c.FinalStandingsJSON = "[]"
	}
}

func (c *PointsCompetition) AwardsSlice() []CompetitionAward {
	if c == nil || strings.TrimSpace(c.AwardsJSON) == "" {
		return []CompetitionAward{}
	}
	var out []CompetitionAward
	if err := json.Unmarshal([]byte(c.AwardsJSON), &out); err != nil {
		return []CompetitionAward{}
	}
	return out
}

func (c *PointsCompetition) SetAwards(awards []CompetitionAward) {
	if c == nil {
		return
	}
	if awards == nil {
		awards = []CompetitionAward{}
	}
	if b, err := json.Marshal(awards); err == nil {
		c.AwardsJSON = string(b)
	} else {
		c.AwardsJSON = "[]"
	}
}
