package cardService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func PlayCardFromInventory(s *discordgo.Session, db *gorm.DB, user models.User, cardID uint) error {
	return PlayCardFromInventoryWithMessage(s, db, user, cardID, "")
}

func PlayCardFromInventoryInTransaction(tx *gorm.DB, user models.User, cardID uint) error {
	var inventory models.UserInventory
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL", user.ID, user.GuildID, cardID).
		First(&inventory)

	if result.Error != nil {
		return result.Error
	}

	delRes := tx.Delete(&inventory)
	if delRes.Error != nil {
		return delRes.Error
	}
	if delRes.RowsAffected == 0 {
		return errors.New("card copy is no longer in inventory")
	}
	return nil
}

func PlayCardFromInventoryWithMessage(s *discordgo.Session, db *gorm.DB, user models.User, cardID uint, customMessage string) error {
	card := GetCardByID(cardID)
	if card == nil {
		return fmt.Errorf("card definition not found for ID %d", cardID)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		var inventory models.UserInventory
		result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL", user.ID, user.GuildID, cardID).
			First(&inventory)

		if result.Error != nil {
			return result.Error
		}

		delRes := tx.Delete(&inventory)
		if delRes.Error != nil {
			return delRes.Error
		}
		if delRes.RowsAffected == 0 {
			return errors.New("card copy is no longer in inventory")
		}
		return nil
	}); err != nil {
		return err
	}
	economyService.RecordQuestEvent(db, user.GuildID, user.DiscordID, models.QuestEventCardPlayed, 1)
	return NotifyCardPlayedWithMessage(s, db, user, card, customMessage)
}

func NotifyCardPlayed(s *discordgo.Session, db *gorm.DB, user models.User, card *models.Card) error {
	return NotifyCardPlayedWithMessage(s, db, user, card, "")
}

func NotifyCardPlayedWithMessage(s *discordgo.Session, db *gorm.DB, user models.User, card *models.Card, customMessage string) error {
	guild, err := guildService.GetGuildInfo(s, db, user.GuildID, "")
	if err != nil {
		return fmt.Errorf("error getting guild info: %v", err)
	}

	if s == nil {
		return nil
	}
	var color int
	if card.CardRarity.ID != 0 {
		colorStr := card.CardRarity.Color
		if len(colorStr) > 2 && colorStr[0:2] == "0x" {
			colorStr = colorStr[2:]
		}
		_, err := fmt.Sscanf(colorStr, "%x", &color)
		if err != nil {
			color = 0x95A5A6
		}
	} else {
		color = 0x95A5A6
	}

	description := fmt.Sprintf("<@%s> played **%s**", user.DiscordID, card.Name)
	if customMessage != "" {
		description = customMessage
	}

	embed := &discordgo.MessageEmbed{
		Title:       "🎴 Card Played!",
		Description: description,
		Color:       color,
	}

	if customMessage == "" {
		embed.Fields = []*discordgo.MessageEmbedField{
			{
				Name:   "Effect",
				Value:  card.Description,
				Inline: false,
			},
		}
	}

	PostCardMessage(s, db, guild, "", embed)

	return nil
}
