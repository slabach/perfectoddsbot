package betService

import (
	"errors"
	"fmt"
	"strings"

	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func CreateCustomBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	options := i.ApplicationCommandData().Options
	description := options[0].StringValue()
	option1 := options[1].StringValue()
	option2 := options[2].StringValue()
	odds1 := -110
	odds2 := -110
	if len(options) > 3 {
		if options[3] != nil {
			odds1 = int(options[3].IntValue())
		}
		if len(options) > 4 && options[4] != nil {
			odds2 = int(options[4].IntValue())
		}
	}
	guildID := i.GuildID

	bet := models.Bet{
		Description:  description,
		Option1:      option1,
		Option2:      option2,
		Odds1:        odds1,
		Odds2:        odds2,
		Active:       true,
		GuildID:      guildID,
		ChannelID:    i.ChannelID,
		AdminCreated: true,
	}
	db.Create(&bet)

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprint("📢 New Bet Created"),
		Description: description,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  fmt.Sprintf("1️⃣ %s", option1),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(odds1))),
			},
			{
				Name:  fmt.Sprintf("2️⃣ %s", option2),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(odds2))),
			},
		},
		Color: 0x3498db,
	}

	buttons := messageService.GetAllButtonList(s, i, option1, option2, bet.ID)

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: buttons,
				},
			},
		},
	})

	msg, err := s.InteractionResponse(i.Interaction)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if bet.MessageID == nil {
		bet.MessageID = &msg.ID
		db.Save(&bet)
	}

	return
}

var ErrBetAlreadyResolved = errors.New("bet not found or already resolved")

type SettlementResult struct {
	Bet               models.Bet
	WinningOptionName string
	TotalPayout       float64
	WinnersList       string
	LosersList        string
}

// SettleBetByID atomically claims an unpaid bet, runs all active PerfectOddsBot card effects,
// updates user balances & guild pool, clears bet card attachments, and updates parlays.
// Shared across Discord resolution, web portal resolution, and wheel-spin auto-resolve.
func SettleBetByID(s *discordgo.Session, db *gorm.DB, guildID string, betID uint, winningOption int) (*SettlementResult, error) {
	claim := db.Model(&models.Bet{}).
		Where("id = ? AND guild_id = ? AND paid = ?", betID, guildID, false).
		Updates(map[string]interface{}{
			"paid":   true,
			"active": false,
		})
	if claim.Error != nil {
		return nil, claim.Error
	}
	if claim.RowsAffected == 0 {
		return nil, ErrBetAlreadyResolved
	}

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, guildID).Error; err != nil {
		return nil, err
	}

	var guild *models.Guild
	if s != nil {
		var err error
		guild, err = guildService.GetGuildInfo(s, db, bet.GuildID, bet.ChannelID)
		if err != nil {
			return nil, err
		}
	} else {
		var g models.Guild
		if err := db.Where("guild_id = ?", bet.GuildID).First(&g).Error; err != nil {
			return nil, err
		}
		guild = &g
	}

	winnersList := ""
	loserList := ""

	var entries []models.BetEntry
	db.Where("bet_id = ? AND deleted_at IS NULL", bet.ID).Find(&entries)
	_ = cardService.ConsumeFixForBet(db, bet.ID)

	totalPayout := 0.0
	totalWinningPayouts := 0.0
	lostPoolAmount := 0.0
	winnerDiscordIDs := make(map[string]float64)

	consumer := func(db *gorm.DB, user models.User, cardID uint) error {
		return cardService.PlayCardFromInventory(s, db, user, cardID)
	}

	for _, entry := range entries {
		var user models.User
		db.First(&user, "id = ?", entry.UserID)
		if user.ID == 0 {
			continue
		}

		if entry.Option == winningOption {
			payout := common.CalculatePayout(entry.Amount, winningOption, bet)
			if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
				payout = diced
			}

			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Uno Reverse: %w", err)
			}

			if unoApplied && !isWinAfterUno {
				db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
					"total_bets_lost":   gorm.Expr("total_bets_lost + 1"),
					"total_points_lost": gorm.Expr("total_points_lost + ?", float64(entry.Amount)),
				})
				lostPoolAmount += float64(entry.Amount)
				cardService.FinishSyndicateLoss(db, user, entry, float64(entry.Amount))
				continue
			}

			_, _, antiAntiBetLosers, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Anti-Anti-Bet: %w", err)
			}
			if antiAntiBetApplied {
				for _, loser := range antiAntiBetLosers {
					cardHolderUsername := common.GetUsernameWithDB(db, s, user.GuildID, loser.DiscordID)
					loserList += fmt.Sprintf("%s - **Lost $%.1f** (Anti-Anti-Bet!)\n", cardHolderUsername, loser.Payout)
				}
			}

			modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
			if err != nil {
				return nil, fmt.Errorf("error checking Double Down: %w", err)
			}

			payoutAfterDoubleDown := modifiedPayout

			modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Gambler: %w", err)
			}

			modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Home Field Advantage: %w", err)
			}

			modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Roughing the Kicker: %w", err)
			}

			modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Heisman Campaign: %w", err)
			}

			_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
			}

			modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
			db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
				"points":           gorm.Expr("points + ?", modifiedPayout+knuckleSteal),
				"total_bets_won":   gorm.Expr("total_bets_won + 1"),
				"total_points_won": gorm.Expr("total_points_won + ?", modifiedPayout),
			})
			totalPayout += modifiedPayout
			totalWinningPayouts += modifiedPayout
			winnerDiscordIDs[user.DiscordID] += modifiedPayout

			if modifiedPayout > 0 {
				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
				doubleDownMsg := ""
				if hasDoubleDown {
					doubleDownMsg = " (Double Down: 2x payout!)"
				}
				gamblerMsg := ""
				if hasGambler {
					if modifiedPayout > payoutAfterDoubleDown {
						gamblerMsg = " (The Gambler: 2x payout!)"
					} else {
						gamblerMsg = " (The Gambler: consumed, no double)"
					}
				}
				hfaMsg := ""
				if hasHomeFieldAdvantage {
					hfaMsg = " (Home Field Advantage: +15!)"
				}
				rtkMsg := ""
				if hasRoughingTheKicker {
					rtkMsg = " (Roughing the Kicker: -15% payout)"
				}
				heismanMsg := ""
				if hasHeismanCampaign {
					heismanMsg = " (Heisman Campaign: -15% payout)"
				}
				insuranceMsg := ""
				if insuranceApplied {
					insuranceMsg = " (Bet Insurance: consumed)"
				}
				winnersList += fmt.Sprintf("%s - Won $%.1f%s%s%s%s%s%s\n", username, modifiedPayout, doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, insuranceMsg)
			}
		} else {
			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Uno Reverse: %w", err)
			}

			if unoApplied && isWinAfterUno {
				payout := common.CalculatePayout(entry.Amount, entry.Option, bet)
				if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
					payout = diced
				}

				modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
				if err != nil {
					return nil, fmt.Errorf("error checking Double Down: %w", err)
				}

				payoutAfterDoubleDown := modifiedPayout

				modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
				if err != nil {
					return nil, fmt.Errorf("error checking Gambler: %w", err)
				}

				modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Home Field Advantage: %w", err)
				}

				modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Roughing the Kicker: %w", err)
				}

				modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Heisman Campaign: %w", err)
				}

				hedgeRefund, hedgeApplied, err := cardService.ApplyEmotionalHedgeIfApplicable(db, consumer, user, bet, entry.Option, float64(entry.Amount), 0)
				if err != nil {
					return nil, fmt.Errorf("error checking Emotional Hedge: %w", err)
				}

				_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
				if err != nil {
					return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
				}

				modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
				pointsCredit := modifiedPayout + knuckleSteal
				if hedgeApplied && hedgeRefund > 0 {
					pointsCredit += hedgeRefund
				}
				db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
					"points":           gorm.Expr("points + ?", pointsCredit),
					"total_bets_won":   gorm.Expr("total_bets_won + 1"),
					"total_points_won": gorm.Expr("total_points_won + ?", modifiedPayout),
				})
				totalPayout += modifiedPayout + hedgeRefund
				totalWinningPayouts += modifiedPayout + hedgeRefund
				winnerDiscordIDs[user.DiscordID] += modifiedPayout + hedgeRefund

				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)

				doubleDownMsg := ""
				if hasDoubleDown {
					doubleDownMsg = " (Double Down: 2x payout!)"
				}
				gamblerMsg := ""
				if hasGambler {
					if modifiedPayout > payoutAfterDoubleDown {
						gamblerMsg = " (The Gambler: 2x payout!)"
					} else {
						gamblerMsg = " (The Gambler: consumed, no double)"
					}
				}
				hfaMsg := ""
				if hasHomeFieldAdvantage {
					hfaMsg = " (Home Field Advantage: +15!)"
				}
				rtkMsg := ""
				if hasRoughingTheKicker {
					rtkMsg = " (Roughing the Kicker: -15% payout)"
				}
				heismanMsg := ""
				if hasHeismanCampaign {
					heismanMsg = " (Heisman Campaign: -15% payout)"
				}
				hedgeMsg := ""
				if hedgeApplied && hedgeRefund > 0 {
					hedgeMsg = fmt.Sprintf(" (Emotional Hedge: Refunding $%.1f)", hedgeRefund)
				} else if hedgeApplied {
					hedgeMsg = " (Emotional Hedge: consumed)"
				}
				insuranceMsg := ""
				if insuranceApplied {
					insuranceMsg = " (Bet Insurance: consumed)"
				}

				winnersList += fmt.Sprintf("%s - Won $%.1f (Uno Reverse!)%s%s%s%s%s%s%s\n", username, modifiedPayout, doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
				continue
			}

			antiAntiBetPayout, antiAntiBetWinners, _, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Anti-Anti-Bet: %w", err)
			}
			if antiAntiBetApplied && antiAntiBetPayout > 0 {
				totalPayout += antiAntiBetPayout
				for _, winner := range antiAntiBetWinners {
					username := common.GetUsernameWithDB(db, s, user.GuildID, winner.DiscordID)
					winnersList += fmt.Sprintf("%s - Won $%.1f (Anti-Anti-Bet!)\n", username, winner.Payout)
				}
			}

			jailRefund, jailApplied, err := cardService.ApplyGetOutOfJailIfApplicable(db, consumer, user, float64(entry.Amount))
			if err != nil {
				return nil, fmt.Errorf("error checking Get Out of Jail Free: %w", err)
			}

			if jailApplied && jailRefund > 0 {
				db.Model(&models.User{}).Where("id = ?", user.ID).UpdateColumn("points", gorm.Expr("points + ?", jailRefund))
				cardService.FinishSyndicateLoss(db, user, entry, 0)
				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
				loserList += fmt.Sprintf("%s - **Lost $%.1f** (Get Out of Jail Free: Full refund!)\n", username, float64(entry.Amount))
				continue
			}

			insuranceRefund, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, float64(entry.Amount), false)
			if err != nil {
				return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
			}

			lossAmount := float64(entry.Amount)
			modifiedLoss, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, -lossAmount, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Gambler: %w", err)
			}

			actualLoss := lossAmount
			if hasGambler && modifiedLoss < -lossAmount {
				actualLoss = -modifiedLoss
			}

			userUpdates := map[string]interface{}{
				"total_bets_lost":   gorm.Expr("total_bets_lost + 1"),
				"total_points_lost": gorm.Expr("total_points_lost + ?", actualLoss),
			}
			if insuranceApplied && insuranceRefund > 0 {
				userUpdates["points"] = gorm.Expr("points + ?", insuranceRefund)
				lostPoolAmount -= insuranceRefund
			}
			db.Model(&models.User{}).Where("id = ?", user.ID).Updates(userUpdates)
			lostPoolAmount += actualLoss

			username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
			lossNote := ""
			if insuranceApplied && insuranceRefund > 0 {
				lossNote = fmt.Sprintf(" (Bet Insurance: refunded $%.1f)", insuranceRefund)
			}
			loserList += fmt.Sprintf("%s - **Lost $%.1f**%s\n", username, actualLoss, lossNote)

			unreimbursed := lossAmount
			if insuranceApplied && insuranceRefund > 0 {
				unreimbursed -= insuranceRefund
			}
			if unreimbursed < 0 {
				unreimbursed = 0
			}
			cardService.FinishSyndicateLoss(db, user, entry, unreimbursed)
		}
	}

	if totalWinningPayouts > 0 {
		vampirePayout, vampireWinners, vampireApplied, err := cardService.ApplyVampireIfApplicable(db, bet.GuildID, totalWinningPayouts, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking Vampire: %w", err)
		}
		if vampireApplied && vampirePayout > 0 {
			totalPayout += vampirePayout
			for _, winner := range vampireWinners {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
				winnersList += fmt.Sprintf("%s - Won $%.1f (Vampire)\n", username, winner.Payout)
			}
		}

		loversPayout, loversWinners, loversApplied, err := cardService.ApplyTheLoversIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Lovers: %w", err)
		}
		if loversApplied && loversPayout > 0 {
			totalPayout += loversPayout
			for _, winner := range loversWinners {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
				winnersList += fmt.Sprintf("%s - Won $%.1f (The Lovers)\n", username, winner.Payout)
			}
		}

		devilDiverted, devilDivertedList, devilApplied, err := cardService.ApplyTheDevilIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Devil: %w", err)
		}
		if devilApplied && devilDiverted > 0 {
			totalPayout -= devilDiverted
			for _, diverted := range devilDivertedList {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
				netAmount := winnerDiscordIDs[diverted.DiscordID]
				grossAmount := netAmount + diverted.Diverted
				oldStr := fmt.Sprintf("%s - Won $%.1f", username, grossAmount)
				newStr := fmt.Sprintf("%s - Won $%.1f ($%.1f diverted to pool via The Devil)", username, netAmount, diverted.Diverted)
				winnersList = strings.Replace(winnersList, oldStr, newStr, 1)
			}
		}

		emperorDiverted, emperorDivertedList, emperorApplied, err := cardService.ApplyTheEmperorIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Emperor: %w", err)
		}
		if emperorApplied && emperorDiverted > 0 {
			totalPayout -= emperorDiverted
			for _, diverted := range emperorDivertedList {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
				netAmount := winnerDiscordIDs[diverted.DiscordID]
				grossAmount := netAmount + diverted.Diverted
				oldStr := fmt.Sprintf("%s - Won $%.1f", username, grossAmount)
				newStr := fmt.Sprintf("%s - Won $%.1f ($%.1f diverted to pool via The Emperor)", username, netAmount, diverted.Diverted)
				winnersList = strings.Replace(winnersList, oldStr, newStr, 1)
			}
		}
	}

	if lostPoolAmount > 0 && guild != nil {
		db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", lostPoolAmount))
	}

	bet.Active = false
	bet.Paid = true
	_ = cardService.ClearBetAttachments(db, bet.ID)

	if err := UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, 0); err != nil {
		fmt.Printf("Error updating parlays for bet %d: %v\n", bet.ID, err)
	}

	winningOptionName := bet.Option1
	if winningOption == 2 {
		winningOptionName = bet.Option2
	}

	return &SettlementResult{
		Bet:               bet,
		WinningOptionName: winningOptionName,
		TotalPayout:       totalPayout,
		WinnersList:       strings.TrimSpace(winnersList),
		LosersList:        strings.TrimSpace(loserList),
	}, nil
}

func ResolveBetByID(s *discordgo.Session, i *discordgo.InteractionCreate, betID int, winningOption int, db *gorm.DB) {
	res, err := SettleBetByID(s, db, i.GuildID, uint(betID), winningOption)
	if err != nil {
		if errors.Is(err, ErrBetAlreadyResolved) {
			if respErr := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: "Bet not found or already resolved.",
					Flags:   discordgo.MessageFlagsEphemeral,
				},
			}); respErr != nil {
				common.SendError(s, i, respErr, db)
			}
			return
		}
		common.SendError(s, i, err, db)
		return
	}

	embed := messageService.BuildBetResolutionEmbed(
		res.Bet.Description,
		fmt.Sprintf("Winning option: **%s**", res.WinningOptionName),
		res.TotalPayout,
		res.WinnersList,
		res.LosersList,
	)
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	}); err != nil {
		common.SendError(s, i, err, db)
		return
	}
}

func MyOpenBets(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	var bets []models.BetEntry
	userID := i.Member.User.ID

	result := db.
		Preload("Bet").
		Joins("JOIN bets ON bet_entries.bet_id = bets.id").
		Joins("JOIN users ON bet_entries.user_id = users.id").
		Where("users.discord_id = ? AND bets.paid = 0 AND bets.guild_id = ? and bet_entries.deleted_at is null", userID, i.GuildID).
		Find(&bets)
	if result.Error != nil {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Error finding active bets.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	if len(bets) == 0 {
		embed := &discordgo.MessageEmbed{
			Title:       "📊 Your Active Bets",
			Description: "You have no active bets.",
			Color:       0x5865F2,
		}
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{embed},
				Flags:  discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	var fields []*discordgo.MessageEmbedField
	for idx, bet := range bets {
		var fieldValue string
		var optionName string

		if bet.Spread != nil {
			if bet.Option == 1 {
				optionName = fmt.Sprintf("Home %s", common.FormatOdds(*bet.Spread))
			} else {
				spreadVal := *bet.Spread * -1
				optionName = fmt.Sprintf("Away %s", common.FormatOdds(spreadVal))
			}
		} else {
			if bet.Option == 1 {
				optionName = bet.Bet.Option1
			} else {
				optionName = bet.Bet.Option2
			}
		}

		fieldValue = fmt.Sprintf("**%s**\n💰 Amount: %d points", optionName, bet.Amount)

		fieldName := fmt.Sprintf("%d. %s", idx+1, bet.Bet.Description)

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fieldName,
			Value:  fieldValue,
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📊 Your Active Bets (%d)", len(bets)),
		Description: "Here are your currently active bets:",
		Fields:      fields,
		Color:       0x5865F2,
	}

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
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
