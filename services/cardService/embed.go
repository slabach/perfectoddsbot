package cardService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"

	"github.com/bwmarrin/discordgo"
)

func ParseHexColor(colorStr string) int {
	if colorStr == "" {
		return 0x95A5A6
	}
	colorStrLower := strings.ToLower(colorStr)
	if len(colorStrLower) > 2 && colorStrLower[0:2] == "0x" {
		colorStr = colorStr[2:]
	}
	var color int
	_, err := fmt.Sscanf(colorStr, "%x", &color)
	if err != nil {
		return 0x95A5A6
	}
	return color
}

func buildCardEmbed(card *models.Card, result *models.CardResult, user models.User, username string, targetUsername string, poolBalance float64, drawCardCost float64) *discordgo.MessageEmbed {
	return buildCardEmbedForGuild(nil, card, result, user, username, targetUsername, poolBalance, drawCardCost)
}

func buildCardEmbedForGuild(guild *models.Guild, card *models.Card, result *models.CardResult, user models.User, username string, targetUsername string, poolBalance float64, drawCardCost float64) *discordgo.MessageEmbed {
	var color int
	if card.CardRarity.ID != 0 {
		color = ParseHexColor(card.CardRarity.Color)
	} else {
		color = 0x95A5A6 // Default to Common color
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎴 %s Drew: %s", username, card.Name),
		Description: card.Description,
		Color:       color,
		Fields:      []*discordgo.MessageEmbedField{},
	}

	rarityName := "Common"
	if card.CardRarity.ID != 0 {
		rarityName = card.CardRarity.Name
	}
	embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
		Name:   "Rarity",
		Value:  rarityName,
		Inline: true,
	})

	if result.Message != "" {
		effectValue := result.Message
		const discordFieldValueLimit = 1024
		if len(effectValue) > discordFieldValueLimit {
			effectValue = effectValue[:discordFieldValueLimit-3] + "..."
		}
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "Effect",
			Value:  effectValue,
			Inline: false,
		})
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

	embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
		Name:   "Pool Balance",
		Value:  common.FormatCurrency(guild, poolBalance),
		Inline: true,
	})

	embed.Footer = &discordgo.MessageEmbedFooter{
		Text: fmt.Sprintf("Cost: -%s | Added %s to pool", common.FormatCurrency(guild, drawCardCost), common.FormatCurrency(guild, drawCardCost)),
	}
	if card.FlavorText != "" {
		embed.Footer.Text = card.FlavorText + " · " + embed.Footer.Text
	}

	return embed
}
