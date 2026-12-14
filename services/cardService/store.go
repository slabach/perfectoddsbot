package cardService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ShowStore(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	userID := i.Member.User.ID
	guildID := i.GuildID

	guild, err := guildService.GetGuildInfo(s, db, guildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, fmt.Errorf("error getting guild info: %v", err), db)
		return
	}

	if !guild.CardDrawingEnabled {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Card drawing is currently disabled for this server.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guildID})
	if result.Error != nil {
		common.SendError(s, i, fmt.Errorf("error fetching user: %v", result.Error), db)
		return
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
		db.Save(&user)
	}

	username := common.GetUsernameFromUser(i.Member.User)
	common.UpdateUserUsername(db, &user, username)

	var purchasableCards []models.Card
	err = db.Where("store_cost IS NOT NULL AND active = ?", true).
		Preload("CardRarity").
		Order("rarity_id, name").
		Find(&purchasableCards).Error
	if err != nil {
		common.SendError(s, i, fmt.Errorf("error fetching purchasable cards: %v", err), db)
		return
	}
	filteredCards := make([]models.Card, 0, len(purchasableCards))
	for _, card := range purchasableCards {
		if !guild.SyndicateExpansion && card.Expansion == cards.ExpansionSyndicate {
			continue
		}
		if !guild.TarotExpansion && card.Expansion == "Tarot" {
			continue
		}
		if !guild.CollegiateExpansion && card.Expansion == "Collegiate" {
			continue
		}
		filteredCards = append(filteredCards, card)
	}
	purchasableCards = filteredCards

	shoed, shoesErr := cards.ConcreteShoesActive(db, user.ID, guildID)
	if shoesErr != nil {
		common.SendError(s, i, shoesErr, db)
		return
	}
	if shoed {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Concrete Shoes keep you out of the store.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
	hooch, hoochErr := cards.HasHoochCurse(db, user.ID, guildID)
	if hoochErr != nil {
		common.SendError(s, i, hoochErr, db)
		return
	}

	if len(purchasableCards) == 0 {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "There are no cards available for purchase in the store right now.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	maxOptions := 25
	if len(purchasableCards) > maxOptions {
		purchasableCards = purchasableCards[:maxOptions]
	}

	rarityOrder := []string{"Mythic", "Epic", "Rare", "Uncommon", "Common"}
	cardsByRarity := make(map[string][]models.Card)
	for _, card := range purchasableCards {
		rarityName := "Common"
		if card.CardRarity.ID != 0 {
			rarityName = card.CardRarity.Name
		}
		cardsByRarity[rarityName] = append(cardsByRarity[rarityName], card)
	}

	const discordFieldValueLimit = 1024
	var fields []*discordgo.MessageEmbedField
	for _, rarity := range rarityOrder {
		cardsInRarity, exists := cardsByRarity[rarity]
		if !exists || len(cardsInRarity) == 0 {
			continue
		}

		var fieldValue string
		for _, card := range cardsInRarity {
			cost := 0.0
			if card.StoreCost != nil {
				cost = *card.StoreCost
			}
			if hooch {
				cost = cards.HoochCost(cost)
			}
			cardEntry := fmt.Sprintf("**%s** - %s\n%s\n\n", card.Name, common.FormatCurrency(guild, cost), card.Description)
			// Truncate fieldValue to Discord's 1024 character limit per field
			if len(fieldValue)+len(cardEntry) > discordFieldValueLimit {
				// If adding this card would exceed the limit, truncate and break
				remaining := discordFieldValueLimit - len(fieldValue)
				if remaining > 0 {
					fieldValue += cardEntry[:remaining]
				}
				break
			}
			fieldValue += cardEntry
		}

		// Ensure fieldValue doesn't exceed limit (safety check)
		if len(fieldValue) > discordFieldValueLimit {
			fieldValue = fieldValue[:discordFieldValueLimit]
		}

		var rarityEmoji string = "🤍"
		if len(cardsInRarity) > 0 && cardsInRarity[0].CardRarity.ID != 0 {
			rarityEmoji = cardsInRarity[0].CardRarity.Icon
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("%s %s", rarityEmoji, rarity),
			Value:  fieldValue,
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       "🛒 Card Store",
		Description: "Purchase specific cards directly from the store. Spent funds go into the pool.",
		Fields:      fields,
		Color:       0x3498DB,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Your balance: %s", common.FormatCurrency(guild, user.Points)),
		},
	}

	var selectOptions []discordgo.SelectMenuOption
	for _, card := range purchasableCards {
		cost := 0.0
		if card.StoreCost != nil {
			cost = *card.StoreCost
		}
		if hooch {
			cost = cards.HoochCost(cost)
		}

		label := card.Name
		if len(label) == 0 {
			label = fmt.Sprintf("Card %d", card.ID)
		}
		if len(label) > 25 {
			label = label[:22] + "..."
		}

		costLabel := common.FormatCurrency(guild, cost)
		description := costLabel
		if len(card.Description) > 80 {
			description = fmt.Sprintf("%s - %s", costLabel, card.Description[:77]+"...")
		} else {
			description = fmt.Sprintf("%s - %s", costLabel, card.Description)
		}
		if len(description) > 100 {
			description = description[:97] + "..."
		}

		selectOptions = append(selectOptions, discordgo.SelectMenuOption{
			Label:       label,
			Value:       fmt.Sprintf("%d", card.ID),
			Description: description,
		})
	}

	minValues := 1
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("store_select_%s_%s", userID, guildID),
							Placeholder: "Choose a card to purchase...",
							MinValues:   &minValues,
							MaxValues:   1,
							Options:     selectOptions,
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Purchase Selected Card",
							Style:    discordgo.PrimaryButton,
							CustomID: fmt.Sprintf("store_purchase_%s_%s", userID, guildID),
							Emoji:    &discordgo.ComponentEmoji{Name: "🛒"},
						},
					},
				},
			},
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
	}
}

func ProcessStorePurchase(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, cardID uint, userID string, guildID string) error {
	guild, err := guildService.GetGuildInfo(s, db, guildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, fmt.Errorf("error getting guild info: %v", err), db)
		return err
	}

	username := common.GetUsernameFromUser(i.Member.User)
	outcome, err := ExecuteStorePurchase(s, db, guild, userID, username, cardID)
	if err != nil {
		var timeoutErr *DrawTimedOutError
		var ptsErr *InsufficientPointsError
		switch {
		case errors.Is(err, ErrCardDrawingDisabled):
			respondEphemeralError(s, i, db, "Card drawing is currently disabled for this server.")
		case errors.Is(err, ErrStoreCardUnavailable):
			respondEphemeralError(s, i, db, "This card is not available for purchase or no longer exists.")
		case errors.Is(err, ErrConcreteShoesBlocked):
			respondEphemeralError(s, i, db, "Concrete Shoes keep you out of the store.")
		case errors.As(err, &timeoutErr):
			respondEphemeralError(s, i, db, timeoutErr.Error())
		case errors.As(err, &ptsErr):
			respondEphemeralError(s, i, db, ptsErr.Error())
		default:
			common.SendError(s, i, err, db)
		}
		return err
	}

	if outcome.PendingKind != "" {
		switch outcome.PendingKind {
		case "user_transfer_portal":
			ShowTransferPortalUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "user_range":
			ShowPointRangeUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db, 500.0)
		case "user":
			ShowUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "bet":
			ShowBetSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "option":
			ShowCardOptionsMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db, outcome.Card.Options)
		}
		return nil
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: outcome.RickRollURL,
			Embeds:  []*discordgo.MessageEmbed{outcome.Embed},
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	if outcome.SpyKidsInfo != nil {
		sendSpyKidsFollowup(s, i, outcome.SpyKidsInfo)
	}

	return nil
}
