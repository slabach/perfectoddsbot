package interactionService

import (
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func PlaceBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	var betID uint
	var option string
	_, err := fmt.Sscanf(customID, "bet_%d_%s", &betID, &option)
	if err != nil {
		return err
	}
	return openBetWagerModal(s, i, db, betID, option)
}

func PlaceBetSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	var betID uint
	if _, err := fmt.Sscanf(customID, "bet_select_%d", &betID); err != nil {
		return err
	}
	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return fmt.Errorf("no option selected")
	}
	return openBetWagerModal(s, i, db, betID, values[0])
}

func openBetWagerModal(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, betID uint, option string) error {
	var guild models.Guild
	var guildPtr *models.Guild
	if db != nil && i != nil && i.GuildID != "" {
		if gErr := db.Where("guild_id = ?", i.GuildID).First(&guild).Error; gErr == nil {
			guildPtr = &guild
		}
	}
	loc := i18n.InteractionLocale(i, guildPtr)

	var bet models.Bet
	betRes := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID)
	if betRes.Error != nil || bet.ID == 0 || !bet.Active || bet.Paid || (bet.GameStartDate != nil && time.Now().UTC().After(*bet.GameStartDate)) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_closed"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: i.Member.User.ID, GuildID: i.GuildID})
	if result.Error != nil {
		return result.Error
	}

	username := common.GetUsernameFromUser(i.Member.User)
	common.UpdateUserUsername(db, &user, username)

	if user.BetLockoutUntil != nil && user.BetLockoutUntil.After(time.Now()) {
		timeLeft := time.Until(*user.BetLockoutUntil).Round(time.Minute)
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_frozen", map[string]any{"time": timeLeft.String()}),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			Title:    i18n.T(loc, "bet.modal_title"),
			CustomID: fmt.Sprintf("submit_bet_%d_%s", betID, option),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "bet_amount",
							Label:       i18n.T(loc, "bet.modal_label", map[string]any{"max": fmt.Sprintf("%.0f", math.Floor(user.Points))}),
							Style:       discordgo.TextInputShort,
							Placeholder: i18n.T(loc, "bet.modal_placeholder"),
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
