package interactionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ResolveBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betID, err := strconv.Atoi(strings.TrimPrefix(customID, "resolve_bet_"))
	if err != nil {
		return err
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
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to resolve this bet.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending unauthorized message: %v", err))
		}
		return nil
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			Title:    "Resolve Bet",
			CustomID: fmt.Sprintf("resolve_bet_confirm_%d", betID),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "winning_option",
							Label:       "Enter Winning Option (1 or 2)",
							Style:       discordgo.TextInputShort,
							Placeholder: "1 or 2",
							Required:    true,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return err
	}
	return nil
}
