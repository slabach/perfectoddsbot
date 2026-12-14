package interactionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/messageService"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ResolveBetSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betIDStr := strings.TrimPrefix(customID, "resolve_bet_select_")
	betID, err := strconv.Atoi(betIDStr)
	if err != nil {
		return fmt.Errorf("error parsing bet ID: %w", err)
	}
	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return fmt.Errorf("no winning option selected")
	}
	guild := resolveGuildForHelp(i, db)
	loc := i18n.InteractionLocale(i, guild)
	guildLoc := i18n.GuildLocale(guild)

	winningOption, err := strconv.Atoi(strings.TrimSpace(values[0]))
	if err != nil || winningOption < 1 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_invalid_option"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID).Error; err != nil || bet.ID == 0 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_not_found"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	betService.LoadBetOptions(db, &bet)
	if !bet.HasOption(winningOption) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_invalid_option"),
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
				Content: i18n.T(loc, "bet.resolve_not_authorized"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	if !betService.ResolveBetByID(s, i, betID, winningOption, db) {
		return nil
	}
	messageService.CloseBetMessages(s, db, bet, i18n.T(guildLoc, "bet.resolved_banner", map[string]any{"option": bet.OptionLabel(winningOption)}))
	return nil
}

func ResolveBetConfirm(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betIDStr := strings.TrimPrefix(customID, "resolve_bet_confirm_")
	betID, err := strconv.Atoi(betIDStr)
	if err != nil {
		return errors.New(fmt.Sprintf("Error parsing bet ID: %v", err))
	}

	guild := resolveGuildForHelp(i, db)
	loc := i18n.InteractionLocale(i, guild)

	selectedOption := strings.TrimSpace(i.ModalSubmitData().Components[0].(*discordgo.ActionsRow).Components[0].(*discordgo.TextInput).Value)
	winningOption, err := strconv.Atoi(selectedOption)
	if err != nil || (winningOption != 1 && winningOption != 2) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.resolve_err_option"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID).Error; err != nil || bet.ID == 0 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_not_found"),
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
				Content: i18n.T(loc, "bet.resolve_not_authorized"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	if !betService.ResolveBetByID(s, i, betID, winningOption, db) {
		return nil
	}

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
