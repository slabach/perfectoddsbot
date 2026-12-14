package interactionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func SubmitBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	var betID uint
	var option string
	var optionVal int

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	loc := i18n.InteractionLocale(i, guild)

	_, err = fmt.Sscanf(customID, "submit_bet_%d_%s", &betID, &option)
	if err != nil {
		return errors.New(fmt.Sprintf("Error parsing modal customID for placing a bet: %v", err))
	} else {
		_, err = fmt.Sscanf(option, "option%d", &optionVal)
	}

	amountStr := i.ModalSubmitData().Components[0].(*discordgo.ActionsRow).Components[0].(*discordgo.TextInput).Value
	amount, err := strconv.Atoi(amountStr)
	if err != nil || amount <= 0 {
		response := i18n.T(loc, "bet.err_invalid_amount")
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: response,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error placing bet: %v", err))
		}
		return nil
	}

	userID := i.Member.User.ID
	guildID := i.GuildID

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guildID})
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
	}

	username := common.GetUsernameFromUser(i.Member.User)
	common.UpdateUserUsername(db, &user, username)

	if result.RowsAffected == 1 {
		db.Save(&user)
	}

	if user.Points < float64(amount) {
		response := i18n.T(loc, "bet.err_insufficient")
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: response,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending message: %v", err))
		}
		return nil
	}

	var bet models.Bet
	result = db.First(&bet, "id = ? AND guild_id = ? AND active = ?", betID, guildID, true)
	if result.Error != nil || bet.ID == 0 || (bet.GameStartDate != nil && time.Now().UTC().After(*bet.GameStartDate)) {
		response := i18n.T(loc, "bet.err_bet_closed_short")
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: response,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending message: %v", err))
		}
		return nil
	}
	betService.LoadBetOptions(db, &bet)
	if !bet.HasOption(optionVal) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_invalid_option"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	betEntry := models.BetEntry{
		UserID: user.ID,
		BetID:  betID,
		Option: optionVal,
		Amount: amount,
	}
	if bet.Spread != nil {
		sVal := *bet.Spread
		betEntry.Spread = &sVal
	}
	if entryOdds := common.GetOddsFromBet(bet, optionVal); entryOdds != 0 {
		betEntry.Odds = &entryOdds
	}
	db.Create(&betEntry)

	if optionVal == 1 || optionVal == 2 {
		col := "bets_option1"
		if optionVal == 2 {
			col = "bets_option2"
		}
		db.Model(&models.Bet{}).Where("id = ?", betID).UpdateColumn(col, gorm.Expr(col+" + 1"))
	}
	if bet.IsMultiOption() {
		db.Model(&models.BetOption{}).
			Where("bet_id = ? AND option_number = ?", betID, optionVal).
			UpdateColumn("bet_count", gorm.Expr("bet_count + 1"))
	}

	now := time.Now()
	user.LastActiveAt = &now
	user.Points -= float64(amount)
	db.Save(&user)
	economyService.RecordQuestEvent(db, guild.GuildID, user.DiscordID, models.QuestEventBetPlaced, 1)
	economyService.RecordQuestEvent(db, guild.GuildID, user.DiscordID, models.QuestEventBetWagered, amount)

	optionName := bet.OptionLabel(optionVal)

	potentialPayout := common.CalculatePayout(amount, optionVal, bet)

	embed := &discordgo.MessageEmbed{
		Title: i18n.T(loc, "bet.placed_title"),
		Description: i18n.T(loc, "bet.placed_desc", map[string]any{
			"amount": common.FormatCurrency(guild, float64(amount)),
			"option": optionName,
		}),
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   i18n.T(loc, "bet.placed_remaining"),
				Value:  common.FormatCurrency(guild, user.Points),
				Inline: true,
			},
			{
				Name:   i18n.T(loc, "bet.placed_payout"),
				Value:  common.FormatCurrency(guild, potentialPayout),
				Inline: true,
			},
		},
		Color: 0x00ff00,
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		return errors.New(fmt.Sprintf("Error sending message: %v", err))
	}
	return nil
}
