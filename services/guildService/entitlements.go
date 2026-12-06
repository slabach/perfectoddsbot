package guildService

import (
	"errors"
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

var (
	ErrTrialNotEligible     = errors.New("this server is not eligible for a free trial (already subscribed or trial previously used)")
	ErrSubLimitReached      = errors.New("subscription limit reached for this sport")
	ErrSubAlreadyExists     = errors.New("this server is already subscribed to that team")
	ErrInvalidSubSport      = errors.New("invalid sport for subscription")
)

func isMatchingPremiumEntitlement(ent *discordgo.Entitlement) bool {
	if ent == nil || strings.TrimSpace(ent.GuildID) == "" {
		return false
	}
	skuID := common.PremiumSKUID()
	if skuID == "" {
		return false
	}
	return ent.SKUID == skuID
}

func isEntitlementActiveNow(ent *discordgo.Entitlement, now time.Time) bool {
	if ent == nil || ent.Deleted {
		return false
	}
	if ent.EndsAt != nil && !ent.EndsAt.After(now) {
		return false
	}
	return true
}

func applyEntitlementEvent(s *discordgo.Session, db *gorm.DB, ent *discordgo.Entitlement, forceDisable bool) {
	if db == nil || !isMatchingPremiumEntitlement(ent) {
		return
	}
	active := !forceDisable && isEntitlementActiveNow(ent, time.Now().UTC())

	guild, err := GetGuildInfo(s, db, ent.GuildID, "")
	if err != nil {
		log.Printf("Entitlement sync failed loading guild=%s: %v", ent.GuildID, err)
		return
	}
	if guild.PremiumEnabled == active {
		return
	}
	if err := db.Model(&models.Guild{}).Where("id = ?", guild.ID).Update("premium_enabled", active).Error; err != nil {
		log.Printf("Entitlement sync failed updating guild=%s active=%v: %v", ent.GuildID, active, err)
		return
	}
	log.Printf("Discord entitlement updated guild=%s (%s) premium_enabled=%v", guild.GuildID, guild.GuildName, active)
}

func HandleEntitlementCreate(s *discordgo.Session, db *gorm.DB, e *discordgo.EntitlementCreate) {
	if e == nil {
		return
	}
	applyEntitlementEvent(s, db, e.Entitlement, false)
}

func HandleEntitlementUpdate(s *discordgo.Session, db *gorm.DB, e *discordgo.EntitlementUpdate) {
	if e == nil {
		return
	}
	applyEntitlementEvent(s, db, e.Entitlement, false)
}

func HandleEntitlementDelete(s *discordgo.Session, db *gorm.DB, e *discordgo.EntitlementDelete) {
	if e == nil {
		return
	}
	applyEntitlementEvent(s, db, e.Entitlement, true)
}

// SyncDiscordEntitlements reconciles active Discord Server Subscription entitlements
// against the guilds table while preserving ManualPremiumOverride for comped servers.
func SyncDiscordEntitlements(s *discordgo.Session, db *gorm.DB) error {
	skuID := common.PremiumSKUID()
	if skuID == "" || s == nil || db == nil || s.State == nil || s.State.User == nil {
		return nil
	}

	appID := s.State.User.ID
	ents, err := s.Entitlements(appID, &discordgo.EntitlementFilterOptions{
		ExcludeEnded: true,
		SkuIDs:       []string{skuID},
		Limit:        100,
	})
	if err != nil {
		return fmt.Errorf("fetch discord entitlements: %w", err)
	}

	now := time.Now().UTC()
	activeGuilds := make(map[string]bool)
	for _, ent := range ents {
		if isMatchingPremiumEntitlement(ent) && isEntitlementActiveNow(ent, now) {
			activeGuilds[ent.GuildID] = true
		}
	}

	for gid := range activeGuilds {
		guild, gErr := GetGuildInfo(s, db, gid, "")
		if gErr != nil {
			continue
		}
		if !guild.PremiumEnabled {
			_ = db.Model(&models.Guild{}).Where("id = ?", guild.ID).Update("premium_enabled", true).Error
		}
	}

	// Revoke premium_enabled only for guilds that are NOT in activeGuilds AND NOT manually comped.
	var currentlyEnabled []models.Guild
	if err := db.Where("premium_enabled = ? AND manual_premium_override = ?", true, false).Find(&currentlyEnabled).Error; err != nil {
		return err
	}
	for _, g := range currentlyEnabled {
		if !activeGuilds[g.GuildID] {
			_ = db.Model(&models.Guild{}).Where("id = ?", g.ID).Update("premium_enabled", false).Error
		}
	}

	return nil
}

// StartPremiumTrial activates a guild's one-time 14-day self-serve Premium trial.
func StartPremiumTrial(db *gorm.DB, guild *models.Guild) (time.Time, error) {
	if db == nil || guild == nil {
		return time.Time{}, errors.New("guild is required")
	}
	if !guild.CanStartPremiumTrial() {
		return time.Time{}, ErrTrialNotEligible
	}

	now := time.Now().UTC()
	endsAt := now.Add(models.PremiumTrialDuration)

	res := db.Model(&models.Guild{}).
		Where("id = ? AND premium_trial_used_at IS NULL AND premium_enabled = ? AND manual_premium_override = ?", guild.ID, false, false).
		Updates(map[string]interface{}{
			"premium_trial_used_at":     &now,
			"premium_trial_ends_at":     &endsAt,
			"premium_trial_notified_at": nil,
		})
	if res.Error != nil {
		return time.Time{}, res.Error
	}
	if res.RowsAffected == 0 {
		return time.Time{}, ErrTrialNotEligible
	}

	guild.PremiumTrialUsedAt = &now
	guild.PremiumTrialEndsAt = &endsAt
	guild.PremiumTrialNotifiedAt = nil
	return endsAt, nil
}

// SyncLegacySubscribedTeam mirrors the first "college" GuildSportSubscription onto
// guilds.subscribed_team so legacy code paths and displays stay consistent.
func SyncLegacySubscribedTeam(db *gorm.DB, guildID string) {
	if db == nil || strings.TrimSpace(guildID) == "" {
		return
	}
	var firstCollege models.GuildSportSubscription
	err := db.Where("guild_id = ? AND sport = ?", guildID, "college").Order("id ASC").First(&firstCollege).Error
	if err != nil {
		_ = db.Model(&models.Guild{}).Where("guild_id = ?", guildID).Update("subscribed_team", nil).Error
		return
	}
	name := strings.TrimSpace(firstCollege.TeamName)
	_ = db.Model(&models.Guild{}).Where("guild_id = ?", guildID).Update("subscribed_team", &name).Error
}

// AddGuildSportSubscription adds a team or UFC Main Event auto-bet subscription enforcing
// max 2 teams per team sport and max 1 UFC Main Event subscription per guild.
func AddGuildSportSubscription(db *gorm.DB, guildID, sport, teamID, teamName, logoURL string) (*models.GuildSportSubscription, error) {
	sport = strings.ToLower(strings.TrimSpace(sport))
	switch sport {
	case "college", "nfl", "nba", "mlb", "nhl", "epl", "mma":
	default:
		return nil, ErrInvalidSubSport
	}

	if sport == "mma" {
		teamID = models.UFCModeMainEvent
		teamName = models.UFCMainEventLabel
	} else {
		teamName = strings.TrimSpace(teamName)
		teamID = strings.TrimSpace(teamID)
		if teamID == "" {
			teamID = teamName
		}
		if teamName == "" {
			return nil, errors.New("team name is required")
		}
	}

	var existing []models.GuildSportSubscription
	if err := db.Where("guild_id = ? AND sport = ?", guildID, sport).Find(&existing).Error; err != nil {
		return nil, err
	}
	for _, ex := range existing {
		if strings.EqualFold(ex.TeamID, teamID) || strings.EqualFold(ex.TeamName, teamName) {
			return &ex, ErrSubAlreadyExists
		}
	}

	limit := models.MaxTeamSubsPerSport
	if sport == "mma" {
		limit = models.MaxUFCSubsPerGuild
	}
	if len(existing) >= limit {
		if sport == "mma" {
			return nil, fmt.Errorf("%w: UFC Main Event auto-betting is already enabled", ErrSubLimitReached)
		}
		return nil, fmt.Errorf("%w: maximum of %d teams per sport allowed (remove one first)", ErrSubLimitReached, limit)
	}

	sub := models.GuildSportSubscription{
		GuildID:  guildID,
		Sport:    sport,
		TeamID:   teamID,
		TeamName: teamName,
		LogoURL:  strings.TrimSpace(logoURL),
	}
	if err := db.Create(&sub).Error; err != nil {
		// Re-activate soft-deleted row if unique index collided on a previously removed team.
		var deleted models.GuildSportSubscription
		if findErr := db.Unscoped().Where("guild_id = ? AND sport = ? AND team_id = ?", guildID, sport, teamID).First(&deleted).Error; findErr == nil && deleted.ID > 0 {
			deleted.DeletedAt = gorm.DeletedAt{}
			deleted.TeamName = teamName
			deleted.LogoURL = strings.TrimSpace(logoURL)
			if saveErr := db.Unscoped().Save(&deleted).Error; saveErr == nil {
				SyncLegacySubscribedTeam(db, guildID)
				return &deleted, nil
			}
		}
		return nil, err
	}

	SyncLegacySubscribedTeam(db, guildID)
	return &sub, nil
}

// RemoveGuildSportSubscription deletes a guild's sport subscription by ID and syncs legacy fields.
func RemoveGuildSportSubscription(db *gorm.DB, guildID string, subID uint) error {
	res := db.Unscoped().Where("id = ? AND guild_id = ?", subID, guildID).Delete(&models.GuildSportSubscription{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	SyncLegacySubscribedTeam(db, guildID)
	return nil
}
