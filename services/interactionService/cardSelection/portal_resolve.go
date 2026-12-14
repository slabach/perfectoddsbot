package cardSelection

import (
	"fmt"
	"math"
	"math/rand"
	"perfectOddsBot/models"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/historyService"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PrivateRevealItem struct {
	Name   string `json:"name"`
	Rarity string `json:"rarity"`
	Count  int    `json:"count"`
}

type PrivateInventoryReveal struct {
	Title          string              `json:"title"`
	TargetUsername string              `json:"targetUsername,omitempty"`
	Empty          bool                `json:"empty"`
	Items          []PrivateRevealItem `json:"items"`
	Summary        string              `json:"summary,omitempty"`
}

type PortalResolveResult struct {
	Card              *models.Card
	Message           string
	PointsDelta       float64
	PoolDelta         float64
	TargetUsername    string
	TargetPointsDelta float64
	UserPoints        float64
	Pool              float64
	Embed             *discordgo.MessageEmbed
	SkipPublicPost    bool
	PrivateReveal     *PrivateInventoryReveal
	NextPending       *PendingDraw
	NextChoices       []PortalChoice
	Cancelled         bool
}

type PortalValidationError struct {
	Message string
}

func (e *PortalValidationError) Error() string {
	return e.Message
}

func cardRarityMeta(card *models.Card) (rarity, colorHex, icon string) {
	rarity = "Common"
	if card != nil {
		if card.CardRarity.ID != 0 && card.CardRarity.Name != "" {
			rarity = card.CardRarity.Name
		} else if card.Rarity != "" {
			rarity = card.Rarity
		}
	}
	colorHex, icon = cardService.DefaultRarityMeta(rarity)
	if card != nil && card.CardRarity.ID != 0 {
		if card.CardRarity.Color != "" {
			colorHex = cardService.RarityColorHex(card.CardRarity.Color)
		}
		if card.CardRarity.Icon != "" {
			icon = card.CardRarity.Icon
		}
	}
	return rarity, colorHex, icon
}

func userDisplayName(db *gorm.DB, s *discordgo.Session, guildID string, u models.User) string {
	if u.Username != nil && strings.TrimSpace(*u.Username) != "" {
		return strings.TrimSpace(*u.Username)
	}
	name := common.GetUsernameWithDB(db, s, guildID, u.DiscordID)
	if name != "" {
		return name
	}
	return "User " + u.DiscordID
}

func BuildPendingChoices(db *gorm.DB, s *discordgo.Session, guildID, userID string, card *models.Card, pendingKind string, targetUserID string) (prompt string, choices []PortalChoice, fizzleMessage string, err error) {
	if card == nil {
		return "", nil, "", fmt.Errorf("card is required")
	}

	var guild models.Guild
	var guildPtr *models.Guild
	if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err == nil {
		guildPtr = &guild
	}

	switch pendingKind {
	case "user":
		var allUsers []models.User
		if err := db.Where("guild_id = ? AND discord_id != ? AND deleted_at IS NULL", guildID, userID).
			Order("points DESC").Find(&allUsers).Error; err != nil {
			return "", nil, "", err
		}
		if len(allUsers) == 0 {
			return "", nil, "No other players found in this server. This card fizzles out.", nil
		}
		choices = make([]PortalChoice, 0, len(allUsers))
		for _, u := range allUsers {
			choices = append(choices, PortalChoice{
				Value:    u.DiscordID,
				Label:    userDisplayName(db, s, guildID, u),
				Sublabel: common.FormatCurrency(guildPtr, u.Points),
			})
		}
		return "Select a player to target:", choices, "", nil

	case "user_range":
		var drawer models.User
		if err := db.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(&drawer).Error; err != nil {
			return "", nil, "", err
		}
		var allUsers []models.User
		if err := db.Where("guild_id = ? AND discord_id != ? AND deleted_at IS NULL", guildID, userID).
			Order("points DESC").Find(&allUsers).Error; err != nil {
			return "", nil, "", err
		}
		choices = make([]PortalChoice, 0)
		for _, u := range allUsers {
			if math.Abs(drawer.Points-u.Points) <= 500.0 {
				choices = append(choices, PortalChoice{
					Value:    u.DiscordID,
					Label:    userDisplayName(db, s, guildID, u),
					Sublabel: common.FormatCurrency(guildPtr, u.Points),
				})
			}
		}
		if len(choices) == 0 {
			return "", nil, fmt.Sprintf("No users found within %s of you (you have %s). This card fizzles out.", common.FormatCurrency(guildPtr, 500), common.FormatCurrency(guildPtr, drawer.Points)), nil
		}
		return fmt.Sprintf("Select a player within %s of you (you have %s):", common.FormatCurrency(guildPtr, 500), common.FormatCurrency(guildPtr, drawer.Points)), choices, "", nil

	case "user_transfer_portal":
		var drawer models.User
		if err := db.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(&drawer).Error; err != nil {
			return "", nil, "", err
		}
		if shoed, shoesErr := cards.ConcreteShoesActive(db, drawer.ID, guildID); shoesErr != nil {
			return "", nil, "", shoesErr
		} else if shoed {
			return "", nil, "Concrete Shoes keep you out of the Transfer Portal. This card fizzles out.", nil
		}
		hasTradeable, err := cardService.HasTradeableCard(db, drawer.ID, guildID)
		if err != nil {
			return "", nil, "", err
		}
		if !hasTradeable {
			return "", nil, "You have no tradeable cards in your inventory. This card fizzles out.", nil
		}
		eligible, err := cardService.GetEligibleUsersWithTradeableCards(db, guildID, userID)
		if err != nil {
			return "", nil, "", err
		}
		if len(eligible) == 0 {
			return "", nil, "No other players have tradeable cards. This card fizzles out.", nil
		}
		choices = make([]PortalChoice, 0, len(eligible))
		for _, u := range eligible {
			choices = append(choices, PortalChoice{
				Value:    u.DiscordID,
				Label:    userDisplayName(db, s, guildID, u),
				Sublabel: common.FormatCurrency(guildPtr, u.Points),
			})
		}
		return "Select a player who has a tradeable card to swap with:", choices, "", nil

	case "bet":
		var results []struct {
			BetID       uint
			Description string
			Option      int
			Option1     string
			Option2     string
		}
		q := db.Table("bet_entries").
			Select("bets.id as bet_id, bets.description, bet_entries.option, bets.option1, bets.option2").
			Joins("JOIN bets ON bets.id = bet_entries.bet_id").
			Where("bet_entries.user_id = (SELECT id FROM users WHERE discord_id = ? AND guild_id = ?) AND bets.active = ? AND bets.paid = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL", userID, guildID, true, false)
		if card != nil && card.ID == cards.UnoReverseCardID {
			q = q.Where(cardService.TwoOptionBetWhereSQL)
		}
		err := q.Limit(25).Scan(&results).Error
		if err != nil {
			return "", nil, "", err
		}
		if len(results) == 0 {
			if card != nil && card.ID == cards.UnoReverseCardID {
				return "", nil, "You have no active 2-option bets to use Uno Reverse on! The card fizzles out.", nil
			}
			return "", nil, "You have no active bets to use this card on! The card fizzles out.", nil
		}
		choices = make([]PortalChoice, 0, len(results))
		for _, res := range results {
			picked := common.ResolveBetOptionLabel(db, res.BetID, res.Option, res.Option1, res.Option2)
			choices = append(choices, PortalChoice{
				Value:    fmt.Sprintf("%d", res.BetID),
				Label:    res.Description,
				Sublabel: fmt.Sprintf("Your pick: %s", picked),
			})
		}
		return "Select an active bet to target:", choices, "", nil

	case "option":
		if len(card.Options) == 0 {
			return "", nil, "No valid options available for this card.", nil
		}
		choices = make([]PortalChoice, 0, len(card.Options))
		for _, opt := range card.Options {
			choices = append(choices, PortalChoice{
				Value:    fmt.Sprintf("%d", opt.ID),
				Label:    opt.Name,
				Sublabel: opt.Description,
			})
		}
		return "Choose an option:", choices, "", nil

	case "magician_card":
		return buildMagicianTargetCardChoices(db, s, guildID, targetUserID)

	default:
		return "", nil, "", fmt.Errorf("unsupported pending kind: %s", pendingKind)
	}
}

func buildMagicianTargetCardChoices(db *gorm.DB, s *discordgo.Session, guildID, targetUserID string) (string, []PortalChoice, string, error) {
	var targetUser models.User
	if err := db.Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).First(&targetUser).Error; err != nil {
		return "", nil, "", fmt.Errorf("target user not found")
	}
	var inventory []models.UserInventory
	if err := db.Where("user_id = ? AND guild_id = ? AND deleted_at IS NULL", targetUser.ID, guildID).Find(&inventory).Error; err != nil {
		return "", nil, "", err
	}
	choices := make([]PortalChoice, 0)
	for _, item := range inventory {
		c := cardService.GetCardByID(item.CardID)
		if c == nil {
			continue
		}
		rarity, colorHex, icon := cardRarityMeta(c)
		if rarity == "Mythic" {
			continue
		}
		choices = append(choices, PortalChoice{
			Value:       strconv.FormatUint(uint64(item.ID), 10),
			Label:       c.Name,
			Sublabel:    c.Description,
			Rarity:      rarity,
			RarityColor: colorHex,
			RarityIcon:  icon,
		})
	}
	targetName := userDisplayName(db, s, guildID, targetUser)
	if len(choices) == 0 {
		return "", nil, fmt.Sprintf("%s has no eligible cards to borrow (Mythic cards are excluded). The card fizzles out.", targetName), nil
	}
	return fmt.Sprintf("Select a card to borrow from %s (Mythic cards excluded):", targetName), choices, "", nil
}

func attachDrawFooter(embed *discordgo.MessageEmbed, card *models.Card, pending *PendingDraw) {
	if embed == nil || pending == nil {
		return
	}
	var footerText string
	if pending.Source == "store" {
		footerText = fmt.Sprintf("Store Purchase: -%.0f points | Added %.0f to pool%s", pending.DrawCost, pending.PoolShare, cardService.BagmanNote(pending.BagmanCut))
	} else {
		footerText = fmt.Sprintf("Cost: -%.0f points | Added %.0f to pool%s", pending.DrawCost, pending.PoolShare, cardService.BagmanNote(pending.BagmanCut))
	}
	if card != nil && card.FlavorText != "" {
		footerText = card.FlavorText + " · " + footerText
	}
	if pending.DonorName != "" {
		footerText = fmt.Sprintf("%s | Paid for by generous donation from %s!", footerText, pending.DonorName)
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: footerText}
}

func ResolvePortalDrawSelection(s *discordgo.Session, db *gorm.DB, pending *PendingDraw, selection string, cancel bool) (*PortalResolveResult, error) {
	if pending == nil {
		return nil, fmt.Errorf("pending draw not found")
	}

	if pending.PendingKind == "magician_card" && cancel {
		return &PortalResolveResult{
			Message:        "The Magician selection was cancelled.",
			SkipPublicPost: true,
			Cancelled:      true,
		}, nil
	}

	selection = strings.TrimSpace(selection)
	if selection == "" {
		return nil, &PortalValidationError{Message: "Please make a selection."}
	}

	userID := pending.UserID
	card := cardService.GetCardByID(pending.CardID)
	if card == nil {
		return nil, fmt.Errorf("card not found")
	}

	switch pending.PendingKind {
	case "user", "user_range", "user_transfer_portal":
		if selection == userID {
			return nil, &PortalValidationError{Message: "You cannot target yourself!"}
		}
		return resolvePortalUserSelection(s, db, pending, card, selection)
	case "magician_card":
		return resolvePortalMagicianCardStep(s, db, pending, card, selection)
	case "bet":
		return resolvePortalBetSelection(s, db, pending, card, selection)
	case "option":
		return resolvePortalOptionSelection(s, db, pending, card, selection)
	default:
		return nil, fmt.Errorf("unsupported pending selection type: %s", pending.PendingKind)
	}
}

func resolvePortalUserSelection(s *discordgo.Session, db *gorm.DB, pending *PendingDraw, card *models.Card, targetUserID string) (*PortalResolveResult, error) {
	userID := pending.UserID
	guildID := pending.GuildID

	// Special-case intel & multi-step cards first
	if card.ID == cards.TheHighPriestessCardID {
		return resolveHighPriestessPortal(s, db, card, userID, targetUserID, guildID)
	}
	if card.ID == cards.TheMagicianCardID {
		prompt, choices, fizzleMsg, err := buildMagicianTargetCardChoices(db, s, guildID, targetUserID)
		if err != nil {
			return nil, &PortalValidationError{Message: err.Error()}
		}
		if fizzleMsg != "" {
			return &PortalResolveResult{
				Card:           card,
				Message:        fizzleMsg,
				SkipPublicPost: true,
			}, nil
		}
		next := *pending
		next.PendingKind = "magician_card"
		next.TargetUserID = targetUserID
		next.Prompt = prompt
		return &PortalResolveResult{
			Card:        card,
			NextPending: &next,
			NextChoices: choices,
		}, nil
	}

	var out *PortalResolveResult
	err := db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("discord_id = ? AND guild_id = ?", userID, guildID).
			First(&user).Error; err != nil {
			return err
		}

		var guild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ?", guildID).
			First(&guild).Error; err != nil {
			return err
		}

		var result *models.CardResult
		var customEmbedFields []*discordgo.MessageEmbedField

		switch card.ID {
		case cards.PettyTheftCardID:
			res, err := cards.ExecutePickpocketSteal(tx, userID, targetUserID, guildID, 50.0)
			if err != nil {
				return err
			}
			result = res
		case cards.JesterCardID:
			res, err := cards.ExecuteJesterMute(s, tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.BetFreezeCardID:
			res, err := cards.ExecuteBetFreeze(s, tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.GrandLarcenyCardID:
			res, err := cards.ExecutePickpocketSteal(tx, userID, targetUserID, guildID, 150.0)
			if err != nil {
				return err
			}
			if res.PointsDelta > 0 {
				targetName := common.GetUsernameWithDB(tx, s, guildID, targetUserID)
				if res.TargetUserID != nil {
					targetName = fmt.Sprintf("<@%s>", *res.TargetUserID)
				}
				res.Message = fmt.Sprintf("Grand Larceny successful! <@%s> stole %.0f points from %s!", userID, res.PointsDelta, targetName)
			}
			result = res
		case cards.TheGossipCardID:
			res, err := cards.ExecuteTheGossip(s, tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.DuelCardID:
			res, err := cards.ExecuteDuel(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.TagCardID:
			res, err := cards.ExecuteTag(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.AlleyOopCardID:
			res, err := cards.ExecuteAlleyOop(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.BlindsideBlockCardID:
			res, err := cards.ExecuteBlindsideBlock(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.BountyHunterCardID:
			res, err := cards.ExecuteBountyHunter(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.SocialDistancingCardID:
			res, err := cards.ExecuteSocialDistancing(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.TheLoversCardID:
			res, err := cards.ExecuteTheLovers(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.AntiAntiBetCardID:
			var betAmount float64
			if user.Points >= 100.0 {
				betAmount = 100.0
			} else {
				betAmount = math.Round(user.Points / 2.0)
			}
			user.Points -= betAmount
			if user.Points < 0 {
				user.Points = 0
			}
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
			inventory := models.UserInventory{
				UserID:       user.ID,
				GuildID:      guildID,
				CardID:       cards.AntiAntiBetCardID,
				CardCode:     card.Code,
				TargetUserID: &targetUserID,
				BetAmount:    betAmount,
			}
			if err := tx.Create(&inventory).Error; err != nil {
				return err
			}
			result = &models.CardResult{
				Message:     fmt.Sprintf("Anti-Anti-Bet active! <@%s> bet %.0f points that <@%s> will lose their next bet. If they lose, they'll get %.0f points at even odds (+100).", user.DiscordID, betAmount, targetUserID, betAmount*2),
				PointsDelta: -betAmount,
				PoolDelta:   0,
			}
		case cards.HostileTakeoverCardID:
			var target models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).
				First(&target).Error; err != nil {
				return &PortalValidationError{Message: "Target user not found in this server."}
			}
			if math.Abs(user.Points-target.Points) > 500.0 {
				return &PortalValidationError{Message: "Selected user is not within 500 points of you."}
			}
			drawerBefore := user.Points
			targetBefore := target.Points
			res, err := cards.ExecuteHostileTakeover(tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
			var drawerAfter, targetAfter models.User
			_ = tx.First(&drawerAfter, user.ID).Error
			_ = tx.First(&targetAfter, target.ID).Error
			customEmbedFields = []*discordgo.MessageEmbedField{
				{
					Name:   "You",
					Value:  fmt.Sprintf("<@%s>: %.1f → %.1f points", drawerAfter.DiscordID, drawerBefore, drawerAfter.Points),
					Inline: true,
				},
				{
					Name:   "Target",
					Value:  fmt.Sprintf("<@%s>: %.1f → %.1f points", targetAfter.DiscordID, targetBefore, targetAfter.Points),
					Inline: true,
				},
			}
		case cards.JusticeCardID:
			var target models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).
				First(&target).Error; err != nil {
				return &PortalValidationError{Message: "Target user not found in this server."}
			}
			if math.Abs(user.Points-target.Points) > 500.0 {
				return &PortalValidationError{Message: "Selected user is not within 500 points of you."}
			}
			res, err := cards.ExecuteJustice(s, tx, userID, targetUserID, guildID)
			if err != nil {
				return err
			}
			result = res
		case cards.TransferPortalCardID:
			if shoed, shoesErr := cards.ConcreteShoesActive(tx, user.ID, guildID); shoesErr != nil {
				return shoesErr
			} else if shoed {
				result = &models.CardResult{Message: "Concrete Shoes keep you out of the Transfer Portal."}
				break
			}
			var targetUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).
				First(&targetUser).Error; err != nil {
				return &PortalValidationError{Message: "Target user not found in this server."}
			}
			drawerItems, err := cardService.GetTradeableInventoryForUser(tx, user.ID, guildID)
			if err != nil {
				return err
			}
			targetItems, err := cardService.GetTradeableInventoryForUser(tx, targetUser.ID, guildID)
			if err != nil {
				return err
			}
			if len(drawerItems) == 0 || len(targetItems) == 0 {
				result = &models.CardResult{Message: "You or the target no longer have tradeable cards. This card fizzles out."}
				break
			}
			fromDrawer := cardService.PickWeightedTradeable(drawerItems)
			fromTarget := cardService.PickWeightedTradeable(targetItems)
			if fromDrawer == nil || fromTarget == nil {
				result = &models.CardResult{Message: "Could not pick cards to swap. This card fizzles out."}
				break
			}
			fromDrawer.Inventory.UserID = targetUser.ID
			fromTarget.Inventory.UserID = user.ID
			if err := tx.Save(&fromDrawer.Inventory).Error; err != nil {
				return err
			}
			if err := tx.Save(&fromTarget.Inventory).Error; err != nil {
				return err
			}
			targetUsername := common.GetUsernameWithDB(tx, s, guildID, targetUserID)
			drawerCardName, targetCardName := "Unknown", "Unknown"
			if fromDrawer.Card != nil {
				drawerCardName = fromDrawer.Card.Name
			}
			if fromTarget.Card != nil {
				targetCardName = fromTarget.Card.Name
			}
			result = &models.CardResult{
				Message:      fmt.Sprintf("<@%s> swapped **%s** for **%s** with %s!", user.DiscordID, drawerCardName, targetCardName, targetUsername),
				TargetUserID: &targetUserID,
			}
			if targetUserID != userID {
				if err := historyService.RecordCardPlayHistory(
					tx, guildID, targetUserID, targetUser.ID, card.ID, card.Name, userID,
					targetUser.Points, targetUser.Points, 0,
					[]string{drawerCardName}, []string{targetCardName}, nil,
				); err != nil {
					return err
				}
			}
		case cards.BracketBusterCardID:
			var targetUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).
				First(&targetUser).Error; err != nil {
				return &PortalValidationError{Message: "Target user not found in this server."}
			}
			var activeBetIDs []uint
			if err := tx.Model(&models.Bet{}).Where("guild_id = ? AND paid = ? AND deleted_at IS NULL", guildID, false).Pluck("id", &activeBetIDs).Error; err != nil {
				return err
			}
			if len(activeBetIDs) == 0 {
				result = &models.CardResult{Message: "There are no active (unpaid) bets in this server. Bracket Buster fizzles out."}
				break
			}
			var entry models.BetEntry
			if err := tx.Where("user_id = ? AND bet_id IN ? AND deleted_at IS NULL", targetUser.ID, activeBetIDs).
				Order("amount ASC").First(&entry).Error; err != nil {
				if err == gorm.ErrRecordNotFound {
					result = &models.CardResult{Message: fmt.Sprintf("<@%s> has no active bet entries. Bracket Buster fizzles out.", targetUserID)}
					break
				}
				return err
			}
			wagerAmount := float64(entry.Amount)
			var bet models.Bet
			if err := tx.First(&bet, entry.BetID).Error; err != nil {
				return err
			}
			if err := tx.Delete(&entry).Error; err != nil {
				return err
			}
			if err := cardService.ClearEntryAttachments(tx, []uint{entry.ID}); err != nil {
				return err
			}
			guild.Pool += wagerAmount
			if err := tx.Save(&guild).Error; err != nil {
				return err
			}
			result = &models.CardResult{
				Message:      fmt.Sprintf("Bracket Buster! <@%s> cancelled <@%s>'s smallest active bet on \"%s\" (%.0f points). %.0f points have been added to the pool.", userID, targetUserID, bet.Description, wagerAmount, wagerAmount),
				PoolDelta:    wagerAmount,
				TargetUserID: &targetUserID,
			}
			if targetUserID != userID {
				if err := historyService.RecordCardPlayHistory(
					tx, guildID, targetUserID, targetUser.ID, card.ID, card.Name, userID,
					targetUser.Points, targetUser.Points, 0, nil, nil, []uint{bet.ID},
				); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("card %d does not support user selection", card.ID)
		}

		// Record target history for standard user-target cards (TransferPortal & BracketBuster handle their own custom fields)
		if card.ID != cards.TransferPortalCardID && card.ID != cards.BracketBusterCardID && card.ID != cards.AntiAntiBetCardID {
			if err := recordAffectedTargetHistory(tx, guildID, userID, card, result); err != nil {
				return err
			}
		}

		var refreshedUser models.User
		if err := tx.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(&refreshedUser).Error; err == nil {
			user = refreshedUser
		}
		var refreshedGuild models.Guild
		if err := tx.Where("guild_id = ?", guildID).First(&refreshedGuild).Error; err == nil {
			guild = refreshedGuild
		}

		targetUsername := common.GetUsernameWithDB(tx, s, guildID, targetUserID)
		if result.TargetUserID != nil && *result.TargetUserID != "" {
			targetUsername = common.GetUsernameWithDB(tx, s, guildID, *result.TargetUserID)
		}

		embed := BuildCardResultEmbedForGuild(&guild, card, result, user, targetUsername, guild.Pool)
		if len(customEmbedFields) > 0 {
			embed.Fields = customEmbedFields
		}
		attachDrawFooter(embed, card, pending)

		out = &PortalResolveResult{
			Card:              card,
			Message:           common.FormatCardCurrencyText(&guild, result.Message),
			PointsDelta:       result.PointsDelta,
			PoolDelta:         result.PoolDelta,
			TargetUsername:    targetUsername,
			TargetPointsDelta: result.TargetPointsDelta,
			UserPoints:        user.Points,
			Pool:              guild.Pool,
			Embed:             embed,
		}
		return nil
	})
	return out, err
}

func resolveHighPriestessPortal(s *discordgo.Session, db *gorm.DB, card *models.Card, userID, targetUserID, guildID string) (*PortalResolveResult, error) {
	var out *PortalResolveResult
	err := db.Transaction(func(tx *gorm.DB) error {
		var drawer models.User
		_ = tx.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(&drawer).Error
		var guild models.Guild
		_ = tx.Where("guild_id = ?", guildID).First(&guild).Error

		var targetUser models.User
		if err := tx.Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).First(&targetUser).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return &PortalValidationError{Message: "Target user not found in this server."}
			}
			return err
		}

		var inventory []models.UserInventory
		if err := tx.Where("user_id = ? AND guild_id = ? AND deleted_at IS NULL", targetUser.ID, guildID).Find(&inventory).Error; err != nil {
			return err
		}

		if err := recordAffectedTargetHistory(tx, guildID, userID, card, &models.CardResult{
			TargetUserID:      &targetUserID,
			TargetPointsDelta: 0,
		}); err != nil {
			return err
		}

		targetName := userDisplayName(tx, s, guildID, targetUser)
		cardCounts := make(map[uint]int)
		for _, item := range inventory {
			cardCounts[item.CardID]++
		}

		rarityOrder := []string{"Mythic", "Epic", "Rare", "Uncommon", "Common"}
		byRarity := make(map[string][]PrivateRevealItem)
		for cid, cnt := range cardCounts {
			c := cardService.GetCardByID(cid)
			if c == nil {
				continue
			}
			r, _, _ := cardRarityMeta(c)
			byRarity[r] = append(byRarity[r], PrivateRevealItem{
				Name:   c.Name,
				Rarity: r,
				Count:  cnt,
			})
		}
		ordered := make([]PrivateRevealItem, 0)
		for _, r := range rarityOrder {
			if items, ok := byRarity[r]; ok {
				ordered = append(ordered, items...)
			}
		}

		reveal := &PrivateInventoryReveal{
			Title:          "🔮 The High Priestess - Hidden Knowledge",
			TargetUsername: targetName,
			Empty:          len(ordered) == 0,
			Items:          ordered,
		}
		msg := fmt.Sprintf("The High Priestess reveals %s's inventory.", targetName)
		if reveal.Empty {
			msg = fmt.Sprintf("The High Priestess reveals that %s's inventory is empty.", targetName)
		}

		out = &PortalResolveResult{
			Card:           card,
			Message:        msg,
			TargetUsername: targetName,
			UserPoints:     drawer.Points,
			Pool:           guild.Pool,
			SkipPublicPost: true,
			PrivateReveal:  reveal,
		}
		return nil
	})
	return out, err
}

func resolvePortalMagicianCardStep(s *discordgo.Session, db *gorm.DB, pending *PendingDraw, magicianCard *models.Card, inventoryIDStr string) (*PortalResolveResult, error) {
	invID64, err := strconv.ParseUint(inventoryIDStr, 10, 64)
	if err != nil {
		return nil, &PortalValidationError{Message: "Invalid card selection."}
	}
	invID := uint(invID64)
	drawerUserID := pending.UserID
	targetUserID := pending.TargetUserID
	guildID := pending.GuildID

	var out *PortalResolveResult
	err = db.Transaction(func(tx *gorm.DB) error {
		var targetUser models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("discord_id = ? AND guild_id = ?", targetUserID, guildID).
			First(&targetUser).Error; err != nil {
			return &PortalValidationError{Message: "Target player not found."}
		}

		var inventoryItem models.UserInventory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ? AND guild_id = ? AND deleted_at IS NULL", invID, targetUser.ID, guildID).
			First(&inventoryItem).Error; err != nil {
			return &PortalValidationError{Message: "That card is no longer in their inventory. Please select another card."}
		}

		borrowedCard := cardService.GetCardByID(inventoryItem.CardID)
		if borrowedCard == nil {
			return fmt.Errorf("card definition not found")
		}
		if borrowedCard.CardRarity.ID != 0 && borrowedCard.CardRarity.Name == "Mythic" {
			return &PortalValidationError{Message: "Cannot borrow Mythic cards."}
		}

		var drawerUser models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("discord_id = ? AND guild_id = ?", drawerUserID, guildID).
			First(&drawerUser).Error; err != nil {
			return err
		}

		var guild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ?", guildID).
			First(&guild).Error; err != nil {
			return err
		}

		targetPointsBeforeBorrow := targetUser.Points
		if err := tx.Delete(&inventoryItem).Error; err != nil {
			return err
		}

		if targetUser.DiscordID != drawerUserID {
			if err := historyService.RecordCardPlayHistory(
				tx, guildID, targetUser.DiscordID, targetUser.ID,
				cards.TheMagicianCardID, "The Magician", drawerUserID,
				targetPointsBeforeBorrow, targetPointsBeforeBorrow, 0,
				nil, []string{borrowedCard.Name}, nil,
			); err != nil {
				return err
			}
		}

		cardResult, err := borrowedCard.Handler(s, tx, drawerUserID, guildID)
		if err != nil {
			return fmt.Errorf("error executing borrowed card: %v", err)
		}
		if cardResult == nil {
			cardResult = &models.CardResult{}
		}

		if err := tx.Where("discord_id = ? AND guild_id = ?", drawerUserID, guildID).First(&drawerUser).Error; err != nil {
			return err
		}
		if err := tx.First(&guild, guild.ID).Error; err != nil {
			return err
		}

		drawerUser.Points += cardResult.PointsDelta
		if drawerUser.Points < 0 {
			drawerUser.Points = 0
		}
		guild.Pool += cardResult.PoolDelta
		if guild.Pool < 0 {
			guild.Pool = 0
		}
		if err := tx.Save(&drawerUser).Error; err != nil {
			return err
		}
		if err := tx.Save(&guild).Error; err != nil {
			return err
		}

		if cardResult.TargetUserID != nil && cardResult.TargetPointsDelta != 0 {
			var affectedUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", *cardResult.TargetUserID, guildID).
				First(&affectedUser).Error; err == nil {
				tBefore := affectedUser.Points
				affectedUser.Points += cardResult.TargetPointsDelta
				if affectedUser.Points < 0 {
					affectedUser.Points = 0
				}
				if err := tx.Save(&affectedUser).Error; err != nil {
					return err
				}
				if affectedUser.DiscordID != drawerUserID {
					_ = historyService.RecordCardPlayHistory(
						tx, guildID, affectedUser.DiscordID, affectedUser.ID,
						borrowedCard.ID, borrowedCard.Name, drawerUserID,
						tBefore, affectedUser.Points, affectedUser.Points-tBefore,
						nil, nil, nil,
					)
				}
			}
		}

		if borrowedCard.AddToInventory || borrowedCard.UserPlayable {
			inv := models.UserInventory{
				UserID:    drawerUser.ID,
				GuildID:   guildID,
				CardID:    borrowedCard.ID,
				CardCode:  borrowedCard.Code,
				ExpiresAt: cardService.GetExpiresAtForNewCard(borrowedCard.ID),
			}
			if err := tx.Create(&inv).Error; err != nil {
				return err
			}
		}

		targetUsername := common.GetUsernameWithDB(tx, s, guildID, targetUserID)

		// If the borrowed card itself requires a selection, chain smoothly to that step!
		nextPendingKind := ""
		if cardResult.RequiresSelection {
			if cardResult.SelectionType == "user" {
				switch borrowedCard.ID {
				case cards.TransferPortalCardID:
					nextPendingKind = "user_transfer_portal"
				case cards.HostileTakeoverCardID, cards.JusticeCardID:
					nextPendingKind = "user_range"
				default:
					nextPendingKind = "user"
				}
			} else if cardResult.SelectionType == "bet" {
				nextPendingKind = "bet"
			}
		} else if !borrowedCard.UserPlayable && len(borrowedCard.Options) > 0 {
			nextPendingKind = "option"
		}

		if nextPendingKind != "" {
			prompt, choices, fizzleMsg, bErr := BuildPendingChoices(tx, s, guildID, drawerUserID, borrowedCard, nextPendingKind, "")
			if bErr != nil {
				return bErr
			}
			if fizzleMsg != "" {
				embed := BuildCardResultEmbedForGuild(&guild, borrowedCard, &models.CardResult{Message: fizzleMsg}, drawerUser, targetUsername, guild.Pool)
				embed.Description = fmt.Sprintf("🎴 The Magician (**<@%s>**) borrowed **%s** from <@%s>!\n\n%s", drawerUser.DiscordID, borrowedCard.Name, targetUserID, common.FormatCardCurrencyText(&guild, fizzleMsg))
				attachDrawFooter(embed, magicianCard, pending)
				out = &PortalResolveResult{
					Card:           borrowedCard,
					Message:        embed.Description,
					TargetUsername: targetUsername,
					UserPoints:     drawerUser.Points,
					Pool:           guild.Pool,
					Embed:          embed,
				}
				return nil
			}
			rName, rColor, rIcon := cardRarityMeta(borrowedCard)
			next := PendingDraw{
				Token:           pending.Token,
				GuildID:         guildID,
				UserID:          drawerUserID,
				CardID:          borrowedCard.ID,
				CardCode:        borrowedCard.Code,
				CardName:        borrowedCard.Name,
				CardDescription: borrowedCard.Description,
				Rarity:          rName,
				RarityColor:     rColor,
				RarityIcon:      rIcon,
				Expansion:       borrowedCard.Expansion,
				FlavorText:      borrowedCard.FlavorText,
				Source:          pending.Source,
				PendingKind:     nextPendingKind,
				Prompt:          prompt,
				MagicianNote:    fmt.Sprintf("Borrowed from %s via The Magician", targetUsername),
				DrawCost:        pending.DrawCost,
				PoolShare:       pending.PoolShare,
				BagmanCut:       pending.BagmanCut,
				DonorName:       pending.DonorName,
			}
			out = &PortalResolveResult{
				Card:        borrowedCard,
				NextPending: &next,
				NextChoices: choices,
			}
			return nil
		}

		embed := BuildCardResultEmbedForGuild(&guild, borrowedCard, cardResult, drawerUser, targetUsername, guild.Pool)
		embed.Description = fmt.Sprintf("🎴 The Magician (**<@%s>**) borrowed **%s** from <@%s>!\n\n%s", drawerUser.DiscordID, borrowedCard.Name, targetUserID, common.FormatCardCurrencyText(&guild, cardResult.Message))
		attachDrawFooter(embed, magicianCard, pending)

		out = &PortalResolveResult{
			Card:              borrowedCard,
			Message:           embed.Description,
			PointsDelta:       cardResult.PointsDelta,
			PoolDelta:         cardResult.PoolDelta,
			TargetUsername:    targetUsername,
			TargetPointsDelta: cardResult.TargetPointsDelta,
			UserPoints:        drawerUser.Points,
			Pool:              guild.Pool,
			Embed:             embed,
		}
		return nil
	})
	return out, err
}

func resolvePortalBetSelection(s *discordgo.Session, db *gorm.DB, pending *PendingDraw, card *models.Card, betIDStr string) (*PortalResolveResult, error) {
	betID64, err := strconv.ParseUint(betIDStr, 10, 64)
	if err != nil {
		return nil, &PortalValidationError{Message: "Invalid bet ID."}
	}
	targetBetID := uint(betID64)
	userID := pending.UserID
	guildID := pending.GuildID

	var out *PortalResolveResult
	err = db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("discord_id = ? AND guild_id = ?", userID, guildID).
			First(&user).Error; err != nil {
			return err
		}

		var bet models.Bet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ? AND active = ? AND paid = ? AND deleted_at IS NULL", targetBetID, guildID, true, false).
			First(&bet).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return &PortalValidationError{Message: "That bet is no longer active or has already been paid. Please select an active unpaid bet."}
			}
			return err
		}

		if card.ID == cards.UnoReverseCardID {
			isTwo, twoErr := cardService.IsTwoOptionBet(tx, bet.ID)
			if twoErr != nil {
				return twoErr
			}
			if !isTwo {
				return &PortalValidationError{Message: "Uno Reverse can only be used on 2-option bets."}
			}
		}

		var betEntry models.BetEntry
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("bet_id = ? AND user_id = ? AND deleted_at IS NULL", bet.ID, user.ID).
			First(&betEntry).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return &PortalValidationError{Message: "Selected bet is no longer eligible."}
			}
			return err
		}

		inventory := models.UserInventory{
			UserID:      user.ID,
			GuildID:     guildID,
			CardID:      card.ID,
			CardCode:    card.Code,
			TargetBetID: &targetBetID,
		}
		if err := tx.Create(&inventory).Error; err != nil {
			return err
		}

		var guild models.Guild
		if err := tx.Where("guild_id = ?", guildID).First(&guild).Error; err != nil {
			return err
		}

		res := &models.CardResult{
			Message: fmt.Sprintf("<@%s> has the Uno Reverse card active! If they lose on '%s', they win (and vice versa)!", user.DiscordID, bet.Description),
		}
		embed := BuildCardResultEmbedForGuild(&guild, card, res, user, "", guild.Pool)
		attachDrawFooter(embed, card, pending)

		out = &PortalResolveResult{
			Card:       card,
			Message:    common.FormatCardCurrencyText(&guild, res.Message),
			UserPoints: user.Points,
			Pool:       guild.Pool,
			Embed:      embed,
		}
		return nil
	})
	return out, err
}

func resolvePortalOptionSelection(s *discordgo.Session, db *gorm.DB, pending *PendingDraw, card *models.Card, optionIDStr string) (*PortalResolveResult, error) {
	selectedOptionID, err := strconv.Atoi(optionIDStr)
	if err != nil {
		return nil, &PortalValidationError{Message: "Invalid option ID."}
	}
	userID := pending.UserID
	guildID := pending.GuildID

	var out *PortalResolveResult
	err = db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("discord_id = ? AND guild_id = ?", userID, guildID).
			First(&user).Error; err != nil {
			return err
		}
		var guild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ?", guildID).
			First(&guild).Error; err != nil {
			return err
		}

		var res *models.CardResult
		if card.ID == cards.TheWheelOfFortuneCardID {
			if selectedOptionID == cards.WheelOptionDeflation {
				poolLoss := guild.Pool * 0.5
				guild.Pool -= poolLoss
				if guild.Pool < 0 {
					guild.Pool = 0
				}
				if err := tx.Save(&guild).Error; err != nil {
					return err
				}
				res = &models.CardResult{
					Message:   fmt.Sprintf("<@%s> chose **Deflation**! The pool lost 50%% of its total points (%.0f points).", user.DiscordID, poolLoss),
					PoolDelta: -poolLoss,
				}
			} else if selectedOptionID == cards.WheelOptionChaos {
				var allUsers []models.User
				if err := tx.Where("guild_id = ? AND deleted_at IS NULL", guildID).Find(&allUsers).Error; err != nil {
					return err
				}
				messageDetails := ""
				shown := 0
				const maxLines = 25
				for idx := range allUsers {
					pointsBefore := allUsers[idx].Points
					pointsChange := float64(rand.Intn(500) + 1)
					if rand.Intn(2) == 0 {
						pointsChange = -pointsChange
					}
					allUsers[idx].Points += pointsChange
					if allUsers[idx].Points < 0 {
						allUsers[idx].Points = 0
					}
					if err := tx.Save(&allUsers[idx]).Error; err != nil {
						return err
					}
					if allUsers[idx].DiscordID == user.DiscordID {
						user.Points = allUsers[idx].Points
					} else {
						pointsAfter := allUsers[idx].Points
						_ = historyService.RecordCardPlayHistory(tx, guildID, allUsers[idx].DiscordID, allUsers[idx].ID, cards.TheWheelOfFortuneCardID, "The Wheel of Fortune (Chaos)", user.DiscordID, pointsBefore, pointsAfter, pointsAfter-pointsBefore, nil, nil, nil)
					}
					if shown < maxLines {
						displayName := userDisplayName(tx, s, guildID, allUsers[idx])
						sign := "+"
						if pointsChange < 0 {
							sign = ""
						}
						messageDetails += fmt.Sprintf("%s: %s%.0f points\n", displayName, sign, pointsChange)
						shown++
					}
				}
				if len(allUsers) > maxLines {
					messageDetails += fmt.Sprintf("\n...and %d more.", len(allUsers)-maxLines)
				}
				res = &models.CardResult{
					Message: fmt.Sprintf("<@%s> chose **Chaos**! Every player randomly gained or lost 1-500 points:\n\n%s", user.DiscordID, messageDetails),
				}
			} else {
				return &PortalValidationError{Message: "Invalid option for The Wheel of Fortune."}
			}
		} else if card.ID == cards.GamblerCardID {
			if selectedOptionID == cards.GamblerOptionNo {
				var inventory models.UserInventory
				if err := tx.Where("user_id = ? AND guild_id = ? AND card_id = ?", user.ID, guildID, card.ID).First(&inventory).Error; err == nil {
					if err := tx.Delete(&inventory).Error; err != nil {
						return err
					}
				}
				res = &models.CardResult{
					Message: fmt.Sprintf("<@%s> chose 'No'. The card fizzles out and is not added to their inventory.", user.DiscordID),
				}
			} else if selectedOptionID == cards.GamblerOptionYes {
				res = &models.CardResult{
					Message: fmt.Sprintf("<@%s> chose 'Yes'! The Gambler has been added to their inventory. Their next bet resolution has a 50/50 chance to double their win or loss.", user.DiscordID),
				}
			} else {
				return &PortalValidationError{Message: "Invalid option for The Gambler."}
			}
		} else {
			return fmt.Errorf("card %d does not support option selection", card.ID)
		}

		embed := BuildCardResultEmbedForGuild(&guild, card, res, user, "", guild.Pool)
		attachDrawFooter(embed, card, pending)

		out = &PortalResolveResult{
			Card:        card,
			Message:     common.FormatCardCurrencyText(&guild, res.Message),
			PointsDelta: res.PointsDelta,
			PoolDelta:   res.PoolDelta,
			UserPoints:  user.Points,
			Pool:        guild.Pool,
			Embed:       embed,
		}
		return nil
	})
	return out, err
}
