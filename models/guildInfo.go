package models

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

type Guild struct {
	gorm.Model
	ID                      uint   `gorm:"primaryKey"`
	GuildID                 string `gorm:"uniqueIndex;size:64;not null"`
	GuildName               string
	BetChannelID            string
	CardChannelID           string
	CardThreadID            string
	PointsPerMessage        float64
	StartingPoints          float64
	PremiumEnabled          bool
	ManualPremiumOverride   bool `gorm:"default:false"`
	PremiumTrialEndsAt      *time.Time
	PremiumTrialUsedAt      *time.Time
	PremiumTrialNotifiedAt  *time.Time
	SubscribedTeam          *string
	Pool                    float64 `gorm:"default:0"`
	CardDrawCost            float64 `gorm:"default:10"`
	CardDrawCooldownMinutes int     `gorm:"default:60"`
	CardDrawingEnabled      bool    `gorm:"default:true"`
	RestrictedDrawEnabled   bool    `gorm:"default:false"`
	RestrictedDrawUserIDs   string  `gorm:"type:json"`
	RestrictedDrawCardIDs   string  `gorm:"type:json"`
	PoolDrainUntil          *time.Time
	EmperorActiveUntil      *time.Time
	EmperorHolderDiscordID  *string
	BagmanActiveUntil       *time.Time
	BagmanHolderDiscordID   *string
	TotalCardDraws          int `gorm:"default:0"`
	LastEpicDrawAt          int `gorm:"default:0"`
	LastMythicDrawAt        int `gorm:"default:0"`

	// Expansions
	TarotExpansion      bool `gorm:"default:true"`
	CollegiateExpansion bool `gorm:"default:true"`
	SyndicateExpansion  bool `gorm:"default:true"`

	// Watchlist settings
	WatchlistExpansion  bool    `gorm:"default:true"`
	WatchlistChannelID  string
	WatchlistRegion     string  `gorm:"size:8;default:'US'"`
	WatchlistRewardAdd  float64 `gorm:"default:5"`
	WatchlistRewardVote float64 `gorm:"default:2"`
	WatchlistRewardRate float64 `gorm:"default:10"`
	WatchlistShareToken *string `gorm:"uniqueIndex;size:64"`

	// Cross-server bot announcement opt-in/opt-out
	BroadcastAnnouncementsEnabled bool `gorm:"default:true"`

	// Custom bet permission policy: "admins" (default), "roles", or "everyone"
	CustomBetsMode   string `gorm:"size:16;default:'admins'"`
	CustomBetRoleIDs string `gorm:"type:json"`

	// Onboarding welcome message tracking (set once posted on initial server join)
	WelcomeSentAt *time.Time
}

const (
	CustomBetsModeAdmins   = "admins"
	CustomBetsModeRoles    = "roles"
	CustomBetsModeEveryone = "everyone"
)

func NormalizeCustomBetsMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case CustomBetsModeRoles:
		return CustomBetsModeRoles
	case CustomBetsModeEveryone:
		return CustomBetsModeEveryone
	default:
		return CustomBetsModeAdmins
	}
}

func (g *Guild) normalizeRestrictedDrawJSONFields() {
	if g == nil {
		return
	}
	if strings.TrimSpace(g.RestrictedDrawUserIDs) == "" {
		g.RestrictedDrawUserIDs = "[]"
	}
	if strings.TrimSpace(g.RestrictedDrawCardIDs) == "" {
		g.RestrictedDrawCardIDs = "[]"
	}
	if strings.TrimSpace(g.CustomBetRoleIDs) == "" {
		g.CustomBetRoleIDs = "[]"
	}
	g.CustomBetsMode = NormalizeCustomBetsMode(g.CustomBetsMode)
}

func (g *Guild) NormalizedCustomBetsMode() string {
	if g == nil {
		return CustomBetsModeAdmins
	}
	return NormalizeCustomBetsMode(g.CustomBetsMode)
}

func (g *Guild) CustomBetRoleIDsSlice() []string {
	if g == nil || strings.TrimSpace(g.CustomBetRoleIDs) == "" {
		return []string{}
	}
	var ids []string
	if err := json.Unmarshal([]byte(g.CustomBetRoleIDs), &ids); err != nil || ids == nil {
		return []string{}
	}
	return ids
}

func (g *Guild) SetCustomBetRoleIDs(roleIDs []string) {
	if g == nil {
		return
	}
	seen := make(map[string]bool, len(roleIDs))
	cleaned := make([]string, 0, len(roleIDs))
	for _, id := range roleIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		cleaned = append(cleaned, trimmed)
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		g.CustomBetRoleIDs = "[]"
		return
	}
	g.CustomBetRoleIDs = string(raw)
}

func (g *Guild) HasDesignatedCustomBetRole(memberRoleIDs []string) bool {
	if g == nil || len(memberRoleIDs) == 0 {
		return false
	}
	allowed := g.CustomBetRoleIDsSlice()
	if len(allowed) == 0 {
		return false
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, r := range allowed {
		allowedSet[r] = true
	}
	for _, r := range memberRoleIDs {
		if allowedSet[r] {
			return true
		}
	}
	return false
}

// CanCreateCustomBet checks whether a user is allowed to create custom bets in this guild.
func (g *Guild) CanCreateCustomBet(isAdmin bool, memberRoleIDs []string) bool {
	if isAdmin {
		return true
	}
	switch g.NormalizedCustomBetsMode() {
	case CustomBetsModeEveryone:
		return true
	case CustomBetsModeRoles:
		return g.HasDesignatedCustomBetRole(memberRoleIDs)
	default:
		return false
	}
}

// CanManageAllCustomBets reports whether a user can lock/resolve any custom bet in this guild.
func (g *Guild) CanManageAllCustomBets(isAdmin bool, memberRoleIDs []string) bool {
	if isAdmin {
		return true
	}
	if g.NormalizedCustomBetsMode() == CustomBetsModeRoles {
		return g.HasDesignatedCustomBetRole(memberRoleIDs)
	}
	return false
}

// CanManageCustomBet checks whether a user is allowed to lock/resolve a specific custom bet.
// Admins and Designated Roles (in "roles" mode) can manage any custom bet.
// In "everyone" mode, non-admins can only manage custom bets they themselves created.
func (g *Guild) CanManageCustomBet(isAdmin bool, userDiscordID string, memberRoleIDs []string, betCreatedByDiscordID *string) bool {
	if g.CanManageAllCustomBets(isAdmin, memberRoleIDs) {
		return true
	}
	if g.NormalizedCustomBetsMode() == CustomBetsModeEveryone &&
		userDiscordID != "" &&
		betCreatedByDiscordID != nil &&
		*betCreatedByDiscordID == userDiscordID {
		return true
	}
	return false
}

func (g *Guild) BeforeCreate(tx *gorm.DB) error {
	g.normalizeRestrictedDrawJSONFields()
	return nil
}

func (g *Guild) BeforeSave(tx *gorm.DB) error {
	g.normalizeRestrictedDrawJSONFields()
	return nil
}

func (g *Guild) RestrictedDrawUserIDsSlice() ([]string, error) {
	if g == nil || g.RestrictedDrawUserIDs == "" {
		return []string{}, nil
	}

	var userIDs []string
	if err := json.Unmarshal([]byte(g.RestrictedDrawUserIDs), &userIDs); err != nil {
		return []string{}, err
	}

	return userIDs, nil
}

func (g *Guild) RestrictedDrawCardIDsSlice() ([]uint, error) {
	if g == nil || g.RestrictedDrawCardIDs == "" {
		return []uint{}, nil
	}

	var cardIDs []uint
	if err := json.Unmarshal([]byte(g.RestrictedDrawCardIDs), &cardIDs); err != nil {
		return []uint{}, err
	}

	return cardIDs, nil
}

const (
	PremiumTrialDuration = 14 * 24 * time.Hour

	PremiumStatusActive = "active"
	PremiumStatusTrial  = "trial"
	PremiumStatusNone   = "none"
)

// IsPremiumTrialActive reports whether the guild's 14-day self-serve trial is currently active.
func (g *Guild) IsPremiumTrialActive(now time.Time) bool {
	if g == nil || g.PremiumTrialEndsAt == nil {
		return false
	}
	return now.Before(*g.PremiumTrialEndsAt)
}

// HasPremiumAccess reports whether the guild can use Premium sports features
// via a paid Discord entitlement, a manual bot-owner override, or an active 14-day trial.
func (g *Guild) HasPremiumAccess() bool {
	if g == nil {
		return false
	}
	if g.PremiumEnabled || g.ManualPremiumOverride {
		return true
	}
	return g.IsPremiumTrialActive(time.Now().UTC())
}

// CanStartPremiumTrial reports whether this guild is eligible to activate its 1-time 14-day trial.
func (g *Guild) CanStartPremiumTrial() bool {
	if g == nil {
		return false
	}
	return !g.HasPremiumAccess() && g.PremiumTrialUsedAt == nil
}

// PremiumStatus returns "active" (paid/comped), "trial" (14-day trial), or "none".
func (g *Guild) PremiumStatus() string {
	if g == nil {
		return PremiumStatusNone
	}
	if g.PremiumEnabled || g.ManualPremiumOverride {
		return PremiumStatusActive
	}
	if g.IsPremiumTrialActive(time.Now().UTC()) {
		return PremiumStatusTrial
	}
	return PremiumStatusNone
}
