package interactionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"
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

func LockBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betID, err := strconv.Atoi(strings.TrimPrefix(customID, "lock_bet_"))
	if err != nil {
		return errors.New(fmt.Sprintf("Error parsing bet ID: %v", err))
	}

	var bet models.Bet
	result := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID)
	if result.Error != nil || bet.ID == 0 {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Bet not found.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending bet not found message: %v", err))
		}
		return nil
	}

	allowed, permErr := canManageBetInteraction(s, i, db, bet)
	if permErr != nil {
		return permErr
	}
	if !allowed {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to lock this bet.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending unauthorized message: %v", err))
		}
		return nil
	}

	if bet.GameStartDate != nil && bet.CfbdID == nil && bet.EspnID == nil && (bet.WatchlistItemID == nil || bet.RatingOverUnder == nil) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "This bet has an automatic lock timer and cannot be locked early.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending auto-lock guard message: %v", err))
		}
		return nil
	}

	if !bet.Active || bet.Paid {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "This bet is already locked or resolved.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending already-locked message: %v", err))
		}
		return nil
	}

	bet.Active = false
	db.Save(&bet)

	_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:      i.Message.ID,
		Channel: i.ChannelID,
		Components: &[]discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{messageService.GetResolveButton(bet.ID)},
			},
		},
	})
	if err != nil {
		return errors.New(fmt.Sprintf("Error removing buttons from the message: %v", err))
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Bet '%s' has been locked and is no longer accepting new bets.", bet.Description),
		},
	})
	if err != nil {
		return errors.New(fmt.Sprintf("Error sending bet locked message: %v", err))
	}

	return nil
}
