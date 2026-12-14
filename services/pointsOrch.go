package services

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ShowStats(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	userID := i.Member.User.ID
	guildID := i.GuildID

	guild, err := guildService.GetGuildInfo(s, db, guildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, fmt.Errorf("error getting guild info: %v", err), db)
		return
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guildID})
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
		db.Save(&user)
	}

	totalBets := user.TotalBetsWon + user.TotalBetsLost
	netPoints := user.TotalPointsWon - user.TotalPointsLost

	var winRate float64
	if totalBets > 0 {
		winRate = float64(user.TotalBetsWon) / float64(totalBets) * 100
	}

	locale := i18n.InteractionLocale(i, guild)
	userMention := fmt.Sprintf("<@%s>", userID)
	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(locale, "points.stats_title"),
		Description: i18n.T(locale, "points.stats_desc", map[string]any{"user": userMention}),
		Color:       0xe67e22,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   i18n.T(locale, "points.bets_won"),
				Value:  fmt.Sprintf("%d", user.TotalBetsWon),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.bets_lost"),
				Value:  fmt.Sprintf("%d", user.TotalBetsLost),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.total_bets"),
				Value:  fmt.Sprintf("%d", totalBets),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.win_rate"),
				Value:  fmt.Sprintf("%.1f%%", winRate),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.points_won"),
				Value:  common.FormatCurrency(guild, user.TotalPointsWon),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.points_lost"),
				Value:  common.FormatCurrency(guild, user.TotalPointsLost),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.net_points"),
				Value:  common.FormatCurrency(guild, netPoints),
				Inline: true,
			},
			{
				Name:   i18n.T(locale, "points.current_points"),
				Value:  common.FormatCurrency(guild, user.Points),
				Inline: true,
			},
		},
	}

	if totalBets == 0 {
		embed.Description = i18n.T(locale, "points.stats_no_bets", map[string]any{"user": userMention})
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}
