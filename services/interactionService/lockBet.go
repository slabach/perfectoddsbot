package interactionService

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/watchlistService"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func canManageBetInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, bet models.Bet) (bool, error) {
	isAdmin := common.IsAdmin(s, i)
	if isAdmin {
		return true, nil
	}
	// Sports & Movie Rating O/U bets always remain admin-only to lock/resolve.
	if bet.CfbdID != nil || bet.EspnID != nil || (bet.WatchlistItemID != nil && bet.RatingOverUnder != nil) {
		return false, nil
	}
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return false, err
	}
	var userID string
	var roles []string
	if i.Member != nil {
		roles = i.Member.Roles
		if i.Member.User != nil {
			userID = i.Member.User.ID
		}
	}
	return guild.CanManageCustomBet(false, userID, roles, bet.CreatedByDiscordID), nil
}

func respondLockEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, deferred bool, content string) {
	if s == nil || i == nil || i.Interaction == nil {
		return
	}
	if deferred {
		if _, err := s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: content,
			Flags:   discordgo.MessageFlagsEphemeral,
		}); err != nil {
			log.Printf("LockBet: error sending ephemeral followup: %v", err)
		}
		return
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: content,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Printf("LockBet: error sending ephemeral response: %v", err)
	}
}

func LockBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betID, err := strconv.Atoi(strings.TrimPrefix(customID, "lock_bet_"))
	if err != nil {
		return fmt.Errorf("Error parsing bet ID: %w", err)
	}

	// Acknowledge immediately so Discord never times out (10062) while DB/role/message calls run.
	deferred := false
	if s != nil && i != nil && i.Interaction != nil {
		if deferErr := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredMessageUpdate,
		}); deferErr != nil {
			log.Printf("LockBet: error deferring interaction for bet %d: %v", betID, deferErr)
		} else {
			deferred = true
		}
	}

	guild := resolveGuildForHelp(i, db)
	loc := i18n.InteractionLocale(i, guild)

	var bet models.Bet
	result := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID)
	if result.Error != nil || bet.ID == 0 {
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.err_not_found"))
		return nil
	}

	allowed, permErr := canManageBetInteraction(s, i, db, bet)
	if permErr != nil {
		log.Printf("LockBet: error checking permissions for bet %d: %v", betID, permErr)
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_failed"))
		return nil
	}
	if !allowed {
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_not_authorized"))
		return nil
	}

	if bet.GameStartDate != nil && bet.CfbdID == nil && bet.EspnID == nil && (bet.WatchlistItemID == nil || bet.RatingOverUnder == nil) {
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_auto_timer"))
		return nil
	}

	if !bet.Active || bet.Paid {
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_already"))
		return nil
	}
	betService.LoadBetOptions(db, &bet)

	creatorFooter := ""
	if i.Message != nil {
		if len(i.Message.Embeds) > 0 && i.Message.Embeds[0] != nil && i.Message.Embeds[0].Footer != nil {
			creatorFooter = strings.TrimSpace(i.Message.Embeds[0].Footer.Text)
		}
		if bet.MessageID == nil && i.Message.ID != "" {
			msgID := i.Message.ID
			bet.MessageID = &msgID
		}
		if bet.ChannelID == "" {
			bet.ChannelID = i.ChannelID
		}
	}

	locked, lockErr := betService.LockCustomBet(s, db, &bet, creatorFooter)
	if lockErr != nil {
		log.Printf("LockBet: error locking bet %d: %v", bet.ID, lockErr)
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_failed"))
		return nil
	}
	if !locked {
		respondLockEphemeral(s, i, deferred, i18n.T(loc, "bet.lock_already"))
		return nil
	}

	var actorID, actorName string
	if i.Member != nil && i.Member.User != nil {
		actorID = i.Member.User.ID
		actorName = common.GetUsernameFromUser(i.Member.User)
	}
	watchlistService.LogActivity(
		db,
		bet.GuildID,
		nil,
		actorID,
		actorName,
		models.ActivityCategoryBet,
		"lock_bet",
		bet.Description,
		"Locked from Discord",
	)

	return nil
}
