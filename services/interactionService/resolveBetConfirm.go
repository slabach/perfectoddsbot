package interactionService

import (
	"errors"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"strconv"
	"strings"
)

func ResolveBetConfirm(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betIDStr := strings.TrimPrefix(customID, "resolve_bet_confirm_")
	betID, err := strconv.Atoi(betIDStr)
	if err != nil {
		return errors.New(fmt.Sprintf("Error parsing bet ID: %v", err))
	}

	selectedOption := strings.TrimSpace(i.ModalSubmitData().Components[0].(*discordgo.ActionsRow).Components[0].(*discordgo.TextInput).Value)
	winningOption, err := strconv.Atoi(selectedOption)
	if err != nil || (winningOption != 1 && winningOption != 2) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Please enter 1 or 2 for the winning option.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID).Error; err != nil || bet.ID == 0 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Bet not found.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	allowed, permErr := canManageBetInteraction(s, i, db, bet)
	if permErr != nil {
		return permErr
	}
	if !allowed {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to resolve this bet.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	betService.ResolveBetByID(s, i, betID, winningOption, db)

	if i.Message != nil {
		_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         i.Message.ID,
			Channel:    i.ChannelID,
			Components: &[]discordgo.MessageComponent{},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error removing buttons from the message: %v", err))
		}
	}

	var secondaryMsgs []models.BetMessage
	secondaryResult := db.Where("active = 1 AND bet_id = ?", betID).Find(&secondaryMsgs)
	if secondaryResult.Error != nil {
		return errors.New(fmt.Sprintf("Error finding secondary messageService: %v", secondaryResult.Error))
	}
	if len(secondaryMsgs) > 0 {
		for _, msg := range secondaryMsgs {
			msg.Active = false
			db.Save(&msg)

			_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:         *msg.MessageID,
				Channel:    msg.ChannelID,
				Components: &[]discordgo.MessageComponent{},
			})
			if err != nil {
				continue
			}
		}
	}

	return nil
}
