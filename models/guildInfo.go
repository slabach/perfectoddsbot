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
	WatchlistRewardAdd     float64 `gorm:"default:5"`
	WatchlistRewardVote    float64 `gorm:"default:2"`
	WatchlistRewardRate    float64 `gorm:"default:10"`
	WatchlistRewardEpisode float64 `gorm:"default:5"`
	WatchlistShareToken *string `gorm:"uniqueIndex;size:64"`
	WatchlistClubName   string  `gorm:"size:48;default:''"`

	// Cross-server bot announcement opt-in/opt-out
	BroadcastAnnouncementsEnabled bool `gorm:"default:true"`

	// Custom bet permission policy: "admins" (default), "roles", or "everyone"
	CustomBetsMode   string `gorm:"size:16;default:'admins'"`
	CustomBetRoleIDs string `gorm:"type:json"`

	// Onboarding welcome message tracking (set once posted on initial server join)
	WelcomeSentAt *time.Time

	// Localization & Server Currency Branding
	Language      string `gorm:"size:16;default:'en-US'"`
	CurrencyName  string `gorm:"size:32;default:''"`
	CurrencyEmoji string `gorm:"size:32;default:''"`

	// Store 2.0 & Daily Check-In settings
	DailyBaseReward           float64 `gorm:"default:25"`
	StoreFulfillmentChannelID string  `gorm:"size:64;default:''"`
	CardStorePriceMultiplier  float64 `gorm:"default:1"`

	// Opt-In Active Chat Drops (default off) & Weekly Quests (default on)
	ChatDropsEnabled            bool    `gorm:"default:false"`
	ChatDropChannelIDs          string  `gorm:"type:json"`
	ChatDropMode                string  `gorm:"size:16;default:'quick_claim'"`
	ChatDropCooldownMinutes     int     `gorm:"default:60"`
	ChatDropMessageThreshold    int     `gorm:"default:15"`
	ChatDropRewardMin           float64 `gorm:"default:15"`
	ChatDropRewardMax           float64 `gorm:"default:50"`
	ChatDropMaxClaims           int     `gorm:"default:1"`
	WeeklyQuestsEnabled         bool    `gorm:"default:true"`
	WeeklyQuestRewardMultiplier float64 `gorm:"default:1"`
}

const (
	CustomBetsModeAdmins   = "admins"
	CustomBetsModeRoles    = "roles"
	CustomBetsModeEveryone = "everyone"

	ChatDropModeQuickClaim     = "quick_claim"
	ChatDropModeFlashChallenge = "flash_challenge"
	ChatDropModeMixed          = "mixed"

	DefaultGuildLanguage = "en-US"
)

// EffectiveDailyBaseReward returns the server's configured Day-1 daily reward (defaulting to 25).
func (g *Guild) EffectiveDailyBaseReward() float64 {
	if g == nil || g.DailyBaseReward <= 0 {
		return 25
	}
	return g.DailyBaseReward
}

// EffectiveCardStoreMultiplier returns the server's card store multiplier (defaulting to 1.0).
func (g *Guild) EffectiveCardStoreMultiplier() float64 {
	if g == nil || g.CardStorePriceMultiplier <= 0 {
		return 1.0
	}
	return g.CardStorePriceMultiplier
}

func NormalizeChatDropMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ChatDropModeFlashChallenge:
		return ChatDropModeFlashChallenge
	case ChatDropModeMixed:
		return ChatDropModeMixed
	default:
		return ChatDropModeQuickClaim
	}
}

func (g *Guild) EffectiveChatDropMode() string {
	if g == nil {
		return ChatDropModeQuickClaim
	}
	return NormalizeChatDropMode(g.ChatDropMode)
}

func (g *Guild) EffectiveChatDropCooldown() time.Duration {
	if g == nil || g.ChatDropCooldownMinutes <= 0 {
		return 60 * time.Minute
	}
	return time.Duration(g.ChatDropCooldownMinutes) * time.Minute
}

func (g *Guild) EffectiveChatDropThreshold() int {
	if g == nil || g.ChatDropMessageThreshold < 3 {
		return 15
	}
	return g.ChatDropMessageThreshold
}

func (g *Guild) EffectiveChatDropRewardRange() (float64, float64) {
	if g == nil {
		return 15, 50
	}
	minR := g.ChatDropRewardMin
	maxR := g.ChatDropRewardMax
	if minR <= 0 {
		minR = 15
	}
	if maxR <= 0 {
		maxR = 50
	}
	if maxR < minR {
		maxR = minR
	}
	return minR, maxR
}

func (g *Guild) EffectiveChatDropMaxClaims() int {
	if g == nil || g.ChatDropMaxClaims <= 0 {
		return 1
	}
	if g.ChatDropMaxClaims > 3 {
		return 3
	}
	return g.ChatDropMaxClaims
}

func (g *Guild) EffectiveWeeklyQuestMultiplier() float64 {
	if g == nil || g.WeeklyQuestRewardMultiplier <= 0 {
		return 1.0
	}
	return g.WeeklyQuestRewardMultiplier
}

// NormalizeGuildLanguage maps raw or Discord/browser locale tags onto one of the
// 8 canonical supported bot languages, defaulting to "en-US".
func NormalizeGuildLanguage(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	switch clean {
	case "ja", "ja-jp":
		return "ja"
	case "ko", "ko-kr":
		return "ko"
	case "es", "es-es", "es-419", "es-mx":
		return "es"
	case "pt", "pt-br", "pt-pt":
		return "pt-BR"
	case "de", "de-de", "de-at", "de-ch":
		return "de"
	case "fr", "fr-fr", "fr-ca":
		return "fr"
	case "zh", "zh-tw", "zh-hk", "zh-hant", "zh-cn":
		return "zh-TW"
	case "en", "en-us", "en-gb", "en-au", "en-ca":
		return "en-US"
	default:
		switch {
		case strings.HasPrefix(clean, "ja-"):
			return "ja"
		case strings.HasPrefix(clean, "ko-"):
			return "ko"
		case strings.HasPrefix(clean, "es-"):
			return "es"
		case strings.HasPrefix(clean, "pt-"):
			return "pt-BR"
		case strings.HasPrefix(clean, "de-"):
			return "de"
		case strings.HasPrefix(clean, "fr-"):
			return "fr"
		case strings.HasPrefix(clean, "zh-"):
			return "zh-TW"
		default:
			return DefaultGuildLanguage
		}
	}
}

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
	if strings.TrimSpace(g.ChatDropChannelIDs) == "" {
		g.ChatDropChannelIDs = "[]"
	}
	g.CustomBetsMode = NormalizeCustomBetsMode(g.CustomBetsMode)
	g.ChatDropMode = NormalizeChatDropMode(g.ChatDropMode)
	g.Language = NormalizeGuildLanguage(g.Language)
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

func marshalCleanedIDSlice(ids []string) string {
	seen := make(map[string]bool, len(ids))
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		cleaned = append(cleaned, trimmed)
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func (g *Guild) SetCustomBetRoleIDs(roleIDs []string) {
	if g == nil {
		return
	}
	g.CustomBetRoleIDs = marshalCleanedIDSlice(roleIDs)
}

func (g *Guild) ChatDropChannelIDsSlice() []string {
	if g == nil || strings.TrimSpace(g.ChatDropChannelIDs) == "" {
		return []string{}
	}
	var ids []string
	if err := json.Unmarshal([]byte(g.ChatDropChannelIDs), &ids); err != nil || ids == nil {
		return []string{}
	}
	return ids
}

func (g *Guild) SetChatDropChannelIDs(channelIDs []string) {
	if g == nil {
		return
	}
	g.ChatDropChannelIDs = marshalCleanedIDSlice(channelIDs)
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
