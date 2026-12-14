package services

import (
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ShowLeaderboard(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guildID := i.GuildID
	guild, _ := guildService.GetGuildInfo(s, db, guildID, i.ChannelID)
	locale := i18n.GuildLocale(guild)

	var users []models.User
	db.Where("guild_id = ?", guildID).Order("points desc").Limit(10).Find(&users)

	if len(users) == 0 {
		response := i18n.T(locale, "leaderboard.empty")
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: response,
			},
		})
		if err != nil {
			return
		}
		return
	}

	description := ""
	for idx, user := range users {
		username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
		description += i18n.T(locale, "leaderboard.entry", map[string]any{
			"rank":     idx + 1,
			"username": username,
			"amount":   common.FormatCurrency(guild, user.Points),
		}) + "\n"
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(locale, "leaderboard.title"),
		Description: description,
		Color:       0x00ff00,
	}

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
	if err != nil {
		return
	}
}
