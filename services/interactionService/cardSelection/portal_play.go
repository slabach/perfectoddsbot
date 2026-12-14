package cardSelection

import (
	"fmt"
	"perfectOddsBot/models"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PortalPlayOptions struct {
	CardID          uint           `json:"cardId"`
	CardName        string         `json:"cardName"`
	CardDescription string         `json:"cardDescription"`
	StepKind        string         `json:"stepKind"` // "immediate", "user", "bet", "entry", "parlay", "wiretap_mode", "knuckles_opponent"
	Prompt          string         `json:"prompt"`
	Choices         []PortalChoice `json:"choices"`
	EmptyMessage    string         `json:"emptyMessage,omitempty"`
}

type PortalPlayRequest struct {
	CardID       uint   `json:"cardId"`
	TargetUserID string `json:"targetUserId,omitempty"`
	BetID        uint   `json:"betId,omitempty"`
	EntryID      uint   `json:"entryId,omitempty"`
	ParlayID     uint   `json:"parlayId,omitempty"`
	Mode         string `json:"mode,omitempty"`
}

type PortalPlayResult struct {
	Message       string                  `json:"message"`
	Fizzled       bool                    `json:"fizzled"`
	PrivateReveal *PrivateInventoryReveal `json:"privateReveal,omitempty"`
	PointsDelta   float64                 `json:"pointsDelta"`
	UserPoints    float64                 `json:"userPoints"`
	Pool          float64                 `json:"pool"`
}

func userHoldsPlayableCopy(db *gorm.DB, userID uint, guildID string, cardID uint) (bool, error) {
	var rows []models.UserInventory
	if err := db.Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL", userID, guildID, cardID).
		Find(&rows).Error; err != nil {
		return false, err
	}
	now := time.Now()
	for _, item := range rows {
		if item.ExpiresAt != nil && item.ExpiresAt.Before(now) {
			continue
		}
		if cards.IsHeldCopy(item) {
			return true, nil
		}
	}
	return false, nil
}

func GetPortalPlayOptions(db *gorm.DB, s *discordgo.Session, guildID, userID string, cardID uint, mode string, entryID uint) (*PortalPlayOptions, error) {
	card := cardService.GetCardByID(cardID)
	if card == nil || !card.UserPlayable {
		return nil, &PortalValidationError{Message: "This card cannot be played manually."}
	}

	user, err := loadPlayer(db, userID, guildID)
	if err != nil {
		return nil, &PortalValidationError{Message: "Player record not found."}
	}

	held, err := userHoldsPlayableCopy(db, user.ID, guildID, cardID)
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, &PortalValidationError{Message: "You do not hold a playable copy of this card."}
	}

	opts := &PortalPlayOptions{
		CardID:          card.ID,
		CardName:        card.Name,
		CardDescription: card.Description,
		Choices:         []PortalChoice{},
	}

	var guild models.Guild
	var guildPtr *models.Guild
	if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err == nil {
		guildPtr = &guild
	}

	switch cardID {
	case cards.PoolBoyCardID:
		var guild models.Guild
		if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err != nil {
			return nil, err
		}
		if guild.PoolDrainUntil == nil || time.Now().After(*guild.PoolDrainUntil) {
			opts.StepKind = "immediate"
			opts.EmptyMessage = "There is no active pool drain to clean. Pool Boy can only be played when a pool drain is active."
			return opts, nil
		}
		opts.StepKind = "immediate"
		opts.Prompt = "Clean the algae from the pool and stop the active pool drain?"
		return opts, nil

	case cards.TheEmperorCardID:
		opts.StepKind = "immediate"
		opts.Prompt = "Claim Authority for 1 hour (10% of other players' winnings divert to the pool)?"
		return opts, nil

	case cards.CookedBooksCardID:
		opts.StepKind = "immediate"
		opts.Prompt = "Open Cooked Books for 24 hours to shield your points from steals?"
		return opts, nil

	case cards.BagmansCutCardID:
		opts.StepKind = "immediate"
		opts.Prompt = "Claim Bagman's Cut for 12 hours (receive 15% of every card draw and store purchase)?"
		return opts, nil

	case cards.StopTheStealCardID:
		var results []struct {
			BetID       uint
			Description string
			TotalAmount int
		}
		err := db.Table("bet_entries").
			Select("bets.id as bet_id, bets.description, SUM(bet_entries.amount) as total_amount").
			Joins("JOIN bets ON bets.id = bet_entries.bet_id").
			Where("bet_entries.user_id = ? AND bets.paid = 0 AND bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL", user.ID, guildID).
			Group("bets.id, bets.description").
			Limit(25).
			Scan(&results).Error
		if err != nil {
			return nil, err
		}
		opts.StepKind = "bet"
		if len(results) == 0 {
			opts.EmptyMessage = "You don't have any active bets to cancel."
			return opts, nil
		}
		for _, res := range results {
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    fmt.Sprintf("%d", res.BetID),
				Label:    res.Description,
				Sublabel: fmt.Sprintf("Refund: %d pts", res.TotalAmount),
			})
		}
		opts.Prompt = "Select an active bet to cancel and refund:"
		return opts, nil

	case cards.WateredDownHoochCardID, cards.ConcreteShoesCardID, cards.ProtectionRacketCardID,
		cards.TheDonsFavorCardID, cards.LookoutBoyCardID, cards.LeveragedBuyoutCardID:
		var users []models.User
		if err := db.Where("guild_id = ? AND discord_id != ? AND deleted_at IS NULL", guildID, userID).
			Order("points DESC").Find(&users).Error; err != nil {
			return nil, err
		}
		opts.StepKind = "user"
		if len(users) == 0 {
			opts.EmptyMessage = "No other players found in this server."
			return opts, nil
		}
		for _, u := range users {
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    u.DiscordID,
				Label:    userDisplayName(db, s, guildID, u),
				Sublabel: fmt.Sprintf("%.1f points", u.Points),
			})
		}
		opts.Prompt = "Select a player to target:"
		return opts, nil

	case cards.BackroomWiretapCardID:
		mode = strings.TrimSpace(mode)
		if mode == "" {
			opts.StepKind = "wiretap_mode"
			opts.Prompt = "Choose a Backroom Wiretap move:"
			opts.Choices = []PortalChoice{
				{Value: "open", Label: "Opening line", Sublabel: "Rewrite one open spread entry to the opening number"},
				{Value: "refund", Label: "Refund", Sublabel: "Refund one locked entry that has not kicked off"},
			}
			return opts, nil
		}
		var where string
		var args []interface{}
		prompt := "Select an open spread entry:"
		if mode == "refund" {
			where = "bets.active = ? AND bets.game_start_date IS NOT NULL AND bets.game_start_date > ?"
			args = []interface{}{false, time.Now()}
			prompt = "Select a locked entry that has not kicked off:"
		} else {
			where = "bets.active = ? AND bets.spread IS NOT NULL"
			args = []interface{}{true}
		}
		rows, err := loadEntries(db, user.ID, guildID, where, args...)
		if err != nil {
			return nil, err
		}
		opts.StepKind = "entry"
		if len(rows) == 0 {
			opts.EmptyMessage = "No eligible entries for that move. The card stays in your hand."
			return opts, nil
		}
		for _, r := range rows {
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    fmt.Sprintf("%d", r.EntryID),
				Label:    r.Description,
				Sublabel: entrySublabel(db, guildPtr, r),
			})
		}
		opts.Prompt = prompt
		return opts, nil

	case cards.BrassKnucklesCardID:
		if entryID > 0 {
			row, err := loadEntryChoice(db, entryID, user.ID, guildID)
			if err != nil || !row.Active {
				opts.StepKind = "knuckles_opponent"
				opts.EmptyMessage = "That entry is no longer open. The card stays in your hand."
				return opts, nil
			}
			type opp struct {
				DiscordID string
				Username  *string
			}
			var opps []opp
			err = db.Table("bet_entries").
				Select("DISTINCT users.discord_id, users.username").
				Joins("JOIN users ON users.id = bet_entries.user_id").
				Where("bet_entries.bet_id = ? AND bet_entries.option <> ? AND bet_entries.deleted_at IS NULL AND bet_entries.user_id <> ?",
					row.BetID, row.Option, user.ID).
				Limit(25).Scan(&opps).Error
			if err != nil {
				return nil, err
			}
			opts.StepKind = "knuckles_opponent"
			if len(opps) == 0 {
				opts.EmptyMessage = "Nobody is on the other side of that entry. The card stays in your hand."
				return opts, nil
			}
			for _, o := range opps {
				label := o.DiscordID
				if o.Username != nil && *o.Username != "" {
					label = *o.Username
				} else if name := commonNameFallback(db, s, guildID, o.DiscordID); name != "" {
					label = name
				}
				opts.Choices = append(opts.Choices, PortalChoice{
					Value: o.DiscordID,
					Label: label,
				})
			}
			opts.Prompt = fmt.Sprintf("Select the opposing bettor on \"%s\":", row.Description)
			return opts, nil
		}
		where, args := activeEntryWhere()
		rows, err := loadEntries(db, user.ID, guildID, where, args...)
		if err != nil {
			return nil, err
		}
		opts.StepKind = "entry"
		if len(rows) == 0 {
			opts.EmptyMessage = "No open bet entries found. The card stays in your hand."
			return opts, nil
		}
		for _, r := range rows {
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    fmt.Sprintf("%d", r.EntryID),
				Label:    r.Description,
				Sublabel: entrySublabel(db, guildPtr, r),
			})
		}
		opts.Prompt = "Select one of your open bet entries:"
		return opts, nil

	case cards.LoadedDiceCardID, cards.PointShaverCardID, cards.TheFixIsInCardID:
		var where string
		var args []interface{}
		prompt := "Select one of your open bet entries:"
		switch cardID {
		case cards.PointShaverCardID:
			where = "bets.active = ? AND " + spreadSportsWhere()
			args = []interface{}{true}
			prompt = "Select an open sports spread entry to shave:"
		case cards.TheFixIsInCardID:
			where = spreadSportsWhere()
			prompt = "Select an unpaid sports spread entry (locked games included):"
		default:
			where, args = activeEntryWhere()
		}
		rows, err := loadEntries(db, user.ID, guildID, where, args...)
		if err != nil {
			return nil, err
		}
		opts.StepKind = "entry"
		if len(rows) == 0 {
			opts.EmptyMessage = "No eligible bet entries found. The card stays in your hand."
			return opts, nil
		}
		for _, r := range rows {
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    fmt.Sprintf("%d", r.EntryID),
				Label:    r.Description,
				Sublabel: entrySublabel(db, guildPtr, r),
			})
		}
		opts.Prompt = prompt
		return opts, nil

	case cards.SpeakeasyParlayCardID:
		var parlays []models.Parlay
		if err := db.Preload("ParlayEntries").
			Where("user_id = ? AND guild_id = ? AND status IN ? AND deleted_at IS NULL", user.ID, guildID, []string{"pending", "partial"}).
			Find(&parlays).Error; err != nil {
			return nil, err
		}
		opts.StepKind = "parlay"
		for _, p := range parlays {
			if len(p.ParlayEntries) < 4 {
				continue
			}
			lost := false
			for _, leg := range p.ParlayEntries {
				if leg.Won != nil && !*leg.Won {
					lost = true
				}
			}
			if lost {
				continue
			}
			opts.Choices = append(opts.Choices, PortalChoice{
				Value:    fmt.Sprintf("%d", p.ID),
				Label:    fmt.Sprintf("%d-leg parlay", len(p.ParlayEntries)),
				Sublabel: fmt.Sprintf("Wager: %s", common.FormatCurrency(guildPtr, float64(p.Amount))),
			})
		}
		if len(opts.Choices) == 0 {
			opts.EmptyMessage = "You have no open 4-leg parlays to insure. The card stays in your hand."
			return opts, nil
		}
		opts.Prompt = "Select a 4+ leg parlay to insure:"
		return opts, nil

	default:
		return nil, &PortalValidationError{Message: "This card type is not yet supported for manual play."}
	}
}

func entrySublabel(db *gorm.DB, guild *models.Guild, r entryChoice) string {
	pick := common.ResolveBetOptionLabel(db, r.BetID, r.Option, r.Option1, r.Option2)
	amt := common.FormatCurrency(guild, float64(r.Amount))
	if r.Spread != nil {
		return fmt.Sprintf("Pick: %s (%+.1f) · %s", pick, *r.Spread, amt)
	}
	return fmt.Sprintf("Pick: %s · %s", pick, amt)
}

func commonNameFallback(db *gorm.DB, s *discordgo.Session, guildID, discordID string) string {
	var u models.User
	if err := db.Where("discord_id = ? AND guild_id = ?", discordID, guildID).First(&u).Error; err == nil {
		return userDisplayName(db, s, guildID, u)
	}
	return ""
}

func ExecutePortalCardPlay(s *discordgo.Session, db *gorm.DB, guildID, userID string, req PortalPlayRequest) (*PortalPlayResult, error) {
	card := cardService.GetCardByID(req.CardID)
	if card == nil || !card.UserPlayable {
		return nil, &PortalValidationError{Message: "This card cannot be played manually."}
	}

	user, err := loadPlayer(db, userID, guildID)
	if err != nil {
		return nil, &PortalValidationError{Message: "Player record not found."}
	}

	held, err := userHoldsPlayableCopy(db, user.ID, guildID, req.CardID)
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, &PortalValidationError{Message: "You do not hold a playable copy of this card."}
	}

	switch req.CardID {
	case cards.PoolBoyCardID:
		var fizzled bool
		err := db.Transaction(func(tx *gorm.DB) error {
			var txUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&txUser, user.ID).Error; err != nil {
				return err
			}
			var txGuild models.Guild
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("guild_id = ?", guildID).First(&txGuild).Error; err != nil {
				return err
			}
			if txGuild.PoolDrainUntil == nil || time.Now().After(*txGuild.PoolDrainUntil) {
				fizzled = true
				return nil
			}
			txGuild.PoolDrainUntil = nil
			if err := tx.Save(&txGuild).Error; err != nil {
				return err
			}
			return cardService.PlayCardFromInventoryInTransaction(tx, txUser, req.CardID)
		})
		if err != nil {
			return nil, err
		}
		if fizzled {
			return currentPlayResult(db, guildID, userID, "There is no active pool drain to clean. Your card stays in your hand.", true, 0, nil), nil
		}
		note := fmt.Sprintf("<@%s> played **%s** and cleaned the algae from the pool! The pool drain effect has been stopped.", userID, card.Name)
		_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, note)
		return currentPlayResult(db, guildID, userID, "You cleaned the algae from the pool! The algae bloom effect has been stopped.", false, 0, nil), nil

	case cards.TheEmperorCardID:
		err := db.Transaction(func(tx *gorm.DB) error {
			var txUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&txUser, user.ID).Error; err != nil {
				return err
			}
			var txGuild models.Guild
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("guild_id = ?", guildID).First(&txGuild).Error; err != nil {
				return err
			}
			oneHourLater := time.Now().Add(1 * time.Hour)
			txGuild.EmperorActiveUntil = &oneHourLater
			txGuild.EmperorHolderDiscordID = &userID
			if err := tx.Save(&txGuild).Error; err != nil {
				return err
			}
			return cardService.PlayCardFromInventoryInTransaction(tx, txUser, req.CardID)
		})
		if err != nil {
			return nil, err
		}
		note := fmt.Sprintf("<@%s> played **%s** and gained Authority! For the next hour, 10%% of all points won by other players will be diverted to the pool.", userID, card.Name)
		_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, note)
		return currentPlayResult(db, guildID, userID, "You gained Authority for 1 hour! 10% of all points won by other players will be diverted to the pool.", false, 0, nil), nil

	case cards.CookedBooksCardID:
		if err := db.Transaction(func(tx *gorm.DB) error { return cards.StartCookedBooks(tx, user) }); err != nil {
			return nil, err
		}
		return currentPlayResult(db, guildID, userID, "Cooked Books are open for 24 hours. Point thieves cannot find the real ledger.", false, 0, nil), nil

	case cards.BagmansCutCardID:
		if err := db.Transaction(func(tx *gorm.DB) error { return cards.StartBagman(tx, user) }); err != nil {
			return nil, err
		}
		return currentPlayResult(db, guildID, userID, "Bagman's Cut is open for 12 hours. Fifteen percent of every draw and purchase comes to you.", false, 0, nil), nil

	case cards.StopTheStealCardID:
		if req.BetID == 0 {
			return nil, &PortalValidationError{Message: "Please select an active bet."}
		}
		var refundAmount int
		var betDesc string
		err := db.Transaction(func(tx *gorm.DB) error {
			var txUser models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&txUser, user.ID).Error; err != nil {
				return err
			}
			var bet models.Bet
			if err := tx.First(&bet, "id = ? AND guild_id = ? AND paid = 0 AND deleted_at IS NULL", req.BetID, guildID).Error; err != nil {
				return &PortalValidationError{Message: "This bet is no longer available for cancellation."}
			}
			betDesc = bet.Description
			var entries []models.BetEntry
			if err := tx.Where("bet_id = ? AND user_id = ? AND deleted_at IS NULL", req.BetID, txUser.ID).Find(&entries).Error; err != nil {
				return err
			}
			if len(entries) == 0 {
				return &PortalValidationError{Message: "No bet entries found to cancel."}
			}
			ids := make([]uint, 0, len(entries))
			for _, e := range entries {
				refundAmount += e.Amount
				ids = append(ids, e.ID)
			}
			txUser.Points += float64(refundAmount)
			if err := tx.Save(&txUser).Error; err != nil {
				return err
			}
			if err := tx.Where("bet_id = ? AND user_id = ? AND deleted_at IS NULL", req.BetID, txUser.ID).Delete(&models.BetEntry{}).Error; err != nil {
				return err
			}
			if err := cardService.ClearEntryAttachments(tx, ids); err != nil {
				return err
			}
			return cardService.PlayCardFromInventoryInTransaction(tx, txUser, req.CardID)
		})
		if err != nil {
			return nil, err
		}
		note := fmt.Sprintf("<@%s> played **%s** and cancelled bet: **%s**", userID, card.Name, betDesc)
		_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, note)
		msg := fmt.Sprintf("You cancelled your bet on \"%s\" and received a refund of %d points.", betDesc, refundAmount)
		return currentPlayResult(db, guildID, userID, msg, false, float64(refundAmount), nil), nil

	case cards.WateredDownHoochCardID, cards.ConcreteShoesCardID, cards.ProtectionRacketCardID,
		cards.TheDonsFavorCardID, cards.LookoutBoyCardID, cards.LeveragedBuyoutCardID:
		targetID := strings.TrimSpace(req.TargetUserID)
		if targetID == "" {
			return nil, &PortalValidationError{Message: "Please select a player."}
		}
		if targetID == userID {
			return nil, &PortalValidationError{Message: "You cannot target yourself. The card stays in your hand."}
		}
		target, err := loadPlayer(db, targetID, guildID)
		if err != nil {
			return nil, &PortalValidationError{Message: "That user is not in this server. The card stays in your hand."}
		}
		targetName := userDisplayName(db, s, guildID, target)

		switch req.CardID {
		case cards.WateredDownHoochCardID:
			if err := db.Transaction(func(tx *gorm.DB) error {
				return cards.PlaceCurseOnTarget(tx, user, target, cards.WateredDownHoochCardID, "HCH", nil)
			}); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> slipped Watered-Down Hooch to <@%s>. Their next draw or purchase costs 25%% more.", user.DiscordID, target.DiscordID))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Slipped Watered-Down Hooch to %s. Their next draw or purchase costs 25%% more.", targetName), false, 0, nil), nil

		case cards.ConcreteShoesCardID:
			until := time.Now().Add(12 * time.Hour)
			if err := db.Transaction(func(tx *gorm.DB) error {
				return cards.PlaceCurseOnTarget(tx, user, target, cards.ConcreteShoesCardID, "CSH", &until)
			}); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> put <@%s> in Concrete Shoes for 12 hours. No store, no transfer portal.", user.DiscordID, target.DiscordID))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Put %s in Concrete Shoes for 12 hours (no Store, no Transfer Portal).", targetName), false, 0, nil), nil

		case cards.ProtectionRacketCardID:
			if err := db.Transaction(func(tx *gorm.DB) error { return cards.PlaceRacket(tx, user, target) }); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> put a Protection Racket on <@%s>.", user.DiscordID, target.DiscordID))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Put a Protection Racket on %s.", targetName), false, 0, nil), nil

		case cards.TheDonsFavorCardID:
			if err := db.Transaction(func(tx *gorm.DB) error { return cards.PlaceDon(tx, user, target) }); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> made <@%s> a silent partner for 24 hours.", user.DiscordID, target.DiscordID))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Made %s a silent partner for 24 hours.", targetName), false, 0, nil), nil

		case cards.LookoutBoyCardID:
			summary, err := InventorySummary(db, target.ID, guildID)
			if err != nil {
				return nil, err
			}
			if err := db.Transaction(func(tx *gorm.DB) error {
				return cards.ConsumeHeldCopy(tx, user.ID, guildID, cards.LookoutBoyCardID)
			}); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> sent a Lookout Boy after <@%s>.", user.DiscordID, target.DiscordID))
			reveal := &PrivateInventoryReveal{
				Title:          "🥃 Lookout Boy",
				TargetUsername: targetName,
				Summary:        summary,
			}
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Sent a Lookout Boy after %s.", targetName), false, 0, reveal), nil

		case cards.LeveragedBuyoutCardID:
			var given, taken string
			var ok bool
			if err := db.Transaction(func(tx *gorm.DB) error {
				var swapErr error
				given, taken, ok, swapErr = cards.LeveragedBuyoutSwap(tx, user, target)
				return swapErr
			}); err != nil {
				return nil, err
			}
			if !ok {
				return currentPlayResult(db, guildID, userID, "The buyout fizzles. You need an unattached Common, and they need an unattached Rare or Epic. The card stays in your hand.", true, 0, nil), nil
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> swapped **%s** for <@%s>'s **%s**.", user.DiscordID, given, target.DiscordID, taken))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Swapped your %s for %s's %s!", given, targetName, taken), false, 0, nil), nil
		}

	case cards.LoadedDiceCardID, cards.PointShaverCardID, cards.TheFixIsInCardID, cards.BackroomWiretapCardID, cards.BrassKnucklesCardID:
		if req.EntryID == 0 {
			return nil, &PortalValidationError{Message: "Please select a bet entry."}
		}
		row, err := loadEntryChoice(db, req.EntryID, user.ID, guildID)
		if err != nil {
			return currentPlayResult(db, guildID, userID, "That entry is no longer available. The card stays in your hand.", true, 0, nil), nil
		}
		entry := toBetEntry(row)

		switch req.CardID {
		case cards.LoadedDiceCardID:
			if !row.Active || row.Paid {
				return currentPlayResult(db, guildID, userID, "That bet is no longer open. The card stays in your hand.", true, 0, nil), nil
			}
			roll := cards.RollLoadedDice()
			var placed bool
			if err := db.Transaction(func(tx *gorm.DB) error {
				var pErr error
				placed, pErr = cards.PlaceDice(tx, user, entry, roll)
				return pErr
			}); err != nil {
				return nil, err
			}
			if !placed {
				return currentPlayResult(db, guildID, userID, "That entry already has Loaded Dice. The card stays in your hand.", true, 0, nil), nil
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> rolled Loaded Dice on **%s**: **%.2fx**.", userID, row.Description, roll))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Rolled Loaded Dice on \"%s\": %.2fx payout multiplier!", row.Description, roll), false, 0, nil), nil

		case cards.PointShaverCardID:
			if !row.Active || !sportsSpread(row) || row.Spread == nil {
				return currentPlayResult(db, guildID, userID, "That entry cannot be shaved. The card stays in your hand.", true, 0, nil), nil
			}
			if err := db.Transaction(func(tx *gorm.DB) error { return cards.ShaveEntry(tx, user, entry) }); err != nil {
				return nil, err
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> shaved 1.5 points off **%s**.", userID, row.Description))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Shaved 1.5 points off \"%s\"!", row.Description), false, 0, nil), nil

		case cards.TheFixIsInCardID:
			if row.Paid || !sportsSpread(row) {
				return currentPlayResult(db, guildID, userID, "The Fix only attaches to an unpaid sports spread entry. The card stays in your hand.", true, 0, nil), nil
			}
			var placed bool
			if err := db.Transaction(func(tx *gorm.DB) error {
				var pErr error
				placed, pErr = cards.PlaceFix(tx, user, entry)
				return pErr
			}); err != nil {
				return nil, err
			}
			if !placed {
				return currentPlayResult(db, guildID, userID, "You already have The Fix Is In on that bet. The card stays in your hand.", true, 0, nil), nil
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> bought The Fix on **%s**.", userID, row.Description))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Attached The Fix Is In to \"%s\"!", row.Description), false, 0, nil), nil

		case cards.BackroomWiretapCardID:
			mode := strings.TrimSpace(req.Mode)
			if mode == "refund" {
				if row.Active || row.GameStart == nil || !time.Now().Before(*row.GameStart) {
					return currentPlayResult(db, guildID, userID, "That entry cannot be refunded. The card stays in your hand.", true, 0, nil), nil
				}
				if err := db.Transaction(func(tx *gorm.DB) error {
					locked := user
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, user.ID).Error; err != nil {
						return err
					}
					return cards.RefundEntry(tx, locked, entry)
				}); err != nil {
					return nil, err
				}
				_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> refunded %d points on **%s** before kickoff.", userID, entry.Amount, row.Description))
				return currentPlayResult(db, guildID, userID, fmt.Sprintf("Refunded %d points on \"%s\" before kickoff!", entry.Amount, row.Description), false, float64(entry.Amount), nil), nil
			}
			if !row.Active || row.BetSpread == nil {
				return currentPlayResult(db, guildID, userID, "That entry is not an open spread. The card stays in your hand.", true, 0, nil), nil
			}
			var placed bool
			if err := db.Transaction(func(tx *gorm.DB) error {
				var pErr error
				placed, pErr = cards.OpenLineEntry(tx, user, entry, row.OpeningSpread)
				return pErr
			}); err != nil {
				return nil, err
			}
			if !placed {
				return currentPlayResult(db, guildID, userID, "That bet has no opening line on file. The card stays in your hand.", true, 0, nil), nil
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> locked **%s** to the opening line.", userID, row.Description))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Locked \"%s\" to the opening line!", row.Description), false, 0, nil), nil

		case cards.BrassKnucklesCardID:
			if !row.Active {
				return currentPlayResult(db, guildID, userID, "That entry is no longer open. The card stays in your hand.", true, 0, nil), nil
			}
			targetID := strings.TrimSpace(req.TargetUserID)
			if targetID == "" {
				return nil, &PortalValidationError{Message: "Please select an opposing bettor."}
			}
			var placed bool
			if err := db.Transaction(func(tx *gorm.DB) error {
				var pErr error
				placed, pErr = cards.PlaceKnuckles(tx, user, entry, targetID)
				return pErr
			}); err != nil {
				return nil, err
			}
			if !placed {
				return currentPlayResult(db, guildID, userID, "Brass Knuckles cannot attach there. The card stays in your hand.", true, 0, nil), nil
			}
			targetName := commonNameFallback(db, s, guildID, targetID)
			if targetName == "" {
				targetName = targetID
			}
			_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> put Brass Knuckles on <@%s> for **%s**.", userID, targetID, row.Description))
			return currentPlayResult(db, guildID, userID, fmt.Sprintf("Put Brass Knuckles on %s for \"%s\"!", targetName, row.Description), false, 0, nil), nil
		}

	case cards.SpeakeasyParlayCardID:
		if req.ParlayID == 0 {
			return nil, &PortalValidationError{Message: "Please select a parlay."}
		}
		var parlay models.Parlay
		if err := db.Where("id = ? AND user_id = ? AND guild_id = ?", req.ParlayID, user.ID, guildID).First(&parlay).Error; err != nil {
			return currentPlayResult(db, guildID, userID, "That parlay is gone. The card stays in your hand.", true, 0, nil), nil
		}
		var placed bool
		if err := db.Transaction(func(tx *gorm.DB) error {
			var pErr error
			placed, pErr = cards.PlaceSpeakeasy(tx, user, parlay)
			return pErr
		}); err != nil {
			return nil, err
		}
		if !placed {
			return currentPlayResult(db, guildID, userID, "That parlay cannot be insured. The card stays in your hand.", true, 0, nil), nil
		}
		_ = cardService.NotifyCardPlayedWithMessage(s, db, user, card, fmt.Sprintf("<@%s> insured a parlay with Speakeasy.", userID))
		return currentPlayResult(db, guildID, userID, "Insured your parlay with Speakeasy Parlay!", false, 0, nil), nil
	}

	return nil, &PortalValidationError{Message: "This card type is not yet supported for manual play."}
}

func currentPlayResult(db *gorm.DB, guildID, userID, msg string, fizzled bool, pointsDelta float64, reveal *PrivateInventoryReveal) *PortalPlayResult {
	var user models.User
	_ = db.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(&user).Error
	var guild models.Guild
	var guildPtr *models.Guild
	if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err == nil {
		guildPtr = &guild
	}
	return &PortalPlayResult{
		Message:       common.FormatCardCurrencyText(guildPtr, msg),
		Fizzled:       fizzled,
		PrivateReveal: reveal,
		PointsDelta:   pointsDelta,
		UserPoints:    user.Points,
		Pool:          guild.Pool,
	}
}
