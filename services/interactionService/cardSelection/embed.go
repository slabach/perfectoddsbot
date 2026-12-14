package cardSelection

import (
	"fmt"
	"perfectOddsBot/models"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"

	"github.com/bwmarrin/discordgo"
)

func BuildCardResultEmbed(card *models.Card, result *models.CardResult, user models.User, targetUsername string, poolBalance float64) *discordgo.MessageEmbed {
	return BuildCardResultEmbedForGuild(nil, card, result, user, targetUsername, poolBalance)
}

func BuildCardResultEmbedForGuild(guild *models.Guild, card *models.Card, result *models.CardResult, user models.User, targetUsername string, poolBalance float64) *discordgo.MessageEmbed {
	var color int
	if card.CardRarity.ID != 0 {
		color = cardService.ParseHexColor(card.CardRarity.Color)
	} else {
		color = 0x95A5A6
	}

	if result == nil {
		result = &models.CardResult{}
	}
	desc := common.FormatCardCurrencyText(guild, result.Message)

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎴 Card Effect: %s", card.Name),
		Description: desc,
		Color:       color,
		Fields:      []*discordgo.MessageEmbedField{},
	}

	if result.PointsDelta != 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "Points Change",
			Value:  fmt.Sprintf("<@%s>: %s (Total: %s)", user.DiscordID, common.FormatSignedCurrency(guild, result.PointsDelta), common.FormatCurrency(guild, user.Points)),
			Inline: true,
		})
	}

	if result.TargetUserID != nil && result.TargetPointsDelta != 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "Target Change",
			Value:  fmt.Sprintf("<@%s>: %s", *result.TargetUserID, common.FormatSignedCurrency(guild, result.TargetPointsDelta)),
			Inline: true,
		})
	}

	if poolBalance >= 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "Pool Balance",
			Value:  common.FormatCurrency(guild, poolBalance),
			Inline: true,
		})
	}

	return embed
}
