package scheduler_jobs

import (
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/betService"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func isESPNPostponedOrCancelled(statusName string) bool {
	u := strings.ToUpper(strings.TrimSpace(statusName))
	return u == "STATUS_POSTPONED" || u == "STATUS_CANCELED" || u == "STATUS_CANCELLED" || u == "STATUS_FORFEIT"
}

func isESPNCompleted(statusName string, completed bool) bool {
	if completed {
		return true
	}
	u := strings.ToUpper(strings.TrimSpace(statusName))
	return u == "STATUS_FINAL" || u == "STATUS_FINAL_OT" || u == "STATUS_FINAL_SO" || u == "STATUS_FULL_TIME"
}

// PushAndRefundSportsBet refunds all straight wagers, returns held Syndicate attachments,
// voids/recalculates parlay legs, and posts a clean push/refund embed when a game is
// postponed, cancelled, tied on ML, or a UFC Draw/NC.
func PushAndRefundSportsBet(s *discordgo.Session, db *gorm.DB, bet models.Bet, reason string) error {
	var refundedEntries []models.BetEntry
	claimed := false
	err := db.Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&models.Bet{}).
			Where("id = ? AND paid = ?", bet.ID, false).
			Updates(map[string]interface{}{
				"paid":        true,
				"active":      false,
				"resolved_at": time.Now().UTC(),
			})
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return nil
		}
		claimed = true

		if err := tx.Where("bet_id = ?", bet.ID).Find(&refundedEntries).Error; err != nil {
			return err
		}
		for _, entry := range refundedEntries {
			if err := tx.Model(&models.User{}).
				Where("id = ?", entry.UserID).
				UpdateColumn("points", gorm.Expr("points + ?", float64(entry.Amount))).Error; err != nil {
				return err
			}
			_ = tx.Model(&models.BetEntry{}).Where("id = ?", entry.ID).Update("final_payout", float64(entry.Amount)).Error
		}
		return nil
	})
	if err != nil || !claimed {
		return err
	}

	returnedCards, retErr := cardService.ReturnBetAttachmentsOnPush(db, bet.ID)
	if retErr != nil {
		log.Printf("Error returning card attachments for pushed bet %d: %v", bet.ID, retErr)
	}
	if parlayErr := betService.VoidParlayLegsOnBetPush(s, db, bet.ID, reason); parlayErr != nil {
		log.Printf("Error voiding parlay legs for pushed bet %d: %v", bet.ID, parlayErr)
	}

	if s != nil {
		messageService.CloseBetMessages(s, db, bet, fmt.Sprintf("🤝 Bet Pushed / Voided (%s) — Wagers Refunded", reason))
		guild, gErr := guildService.GetGuildInfo(s, db, bet.GuildID, bet.ChannelID)
		if gErr == nil && strings.TrimSpace(guild.BetChannelID) != "" && (len(refundedEntries) > 0 || len(returnedCards) > 0) {
			desc := fmt.Sprintf("**%s**\n\n**Reason:** %s\nAll %d straight wager(s) have been refunded in full, and affected parlay legs were voided.", bet.Description, reason, len(refundedEntries))
			if len(returnedCards) > 0 {
				nameSeen := make(map[string]bool, len(returnedCards))
				names := make([]string, 0, len(returnedCards))
				for _, rc := range returnedCards {
					if !nameSeen[rc.CardName] {
						nameSeen[rc.CardName] = true
						names = append(names, rc.CardName)
					}
				}
				desc += fmt.Sprintf("\nReturned %d attached card(s) to player inventories (%s).", len(returnedCards), strings.Join(names, ", "))
			}
			embed := &discordgo.MessageEmbed{
				Title:       "🤝 Bet Pushed / Refunded",
				Description: desc,
				Color:       0x95a5a6,
			}
			_, _ = s.ChannelMessageSendComplex(guild.BetChannelID, &discordgo.MessageSend{
				Embeds: []*discordgo.MessageEmbed{embed},
			})
		}
	}
	return nil
}

func CheckGameEnd(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckGameEnd", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckGameEnd: %v", r)
		}
	}()

	var dbBetList []models.Bet

	result := db.Where("paid = 0 AND active = 0 AND (sport <> '' OR cfbd_id IS NOT NULL OR espn_id IS NOT NULL) AND deleted_at IS NULL").Find(&dbBetList)
	if result.Error != nil {
		return result.Error
	}
	if len(dbBetList) == 0 {
		return nil
	}

	cfbCount := 0
	type espnFetchKey struct {
		sport string
		date  string // "" for current scoreboard, or "YYYYMMDD"
	}
	espnNeeded := make(map[espnFetchKey]bool)
	est, _ := time.LoadLocation("America/New_York")

	for _, cBet := range dbBetList {
		effSport := cBet.EffectiveSport()
		if effSport == "cfb" || cBet.CfbdID != nil {
			cfbCount++
			continue
		}
		if cBet.EspnID != nil && effSport != "" {
			espnNeeded[espnFetchKey{sport: effSport, date: ""}] = true
			if cBet.GameStartDate != nil {
				t := *cBet.GameStartDate
				if est != nil {
					t = t.In(est)
				}
				espnNeeded[espnFetchKey{sport: effSport, date: t.Format("20060102")}] = true
			}
		}
	}

	var cfbdList []external.CFBD_BettingLines
	if cfbCount > 0 {
		cfbGameList, err := extService.GetCFBGames()
		if err != nil {
			common.SendError(s, nil, err, db)
		}
		cfbdList = cfbGameList
	}

	// Build per-sport event map from current + date-specific ESPN scoreboards.
	espnEventsBySport := make(map[string]map[string]external.ESPN_Event)
	for key := range espnNeeded {
		var evs []external.ESPN_Event
		var fetchErr error
		if key.date == "" {
			evs, fetchErr = extService.GetESPNGames(key.sport)
		} else {
			evs, fetchErr = extService.GetESPNGamesByDate(key.sport, key.date)
		}
		if fetchErr != nil {
			log.Printf("CheckGameEnd ESPN fetch sport=%s date=%q error: %v", key.sport, key.date, fetchErr)
			continue
		}
		if espnEventsBySport[key.sport] == nil {
			espnEventsBySport[key.sport] = make(map[string]external.ESPN_Event, len(evs))
		}
		for _, ev := range evs {
			espnEventsBySport[key.sport][ev.ID] = ev
		}
	}

	cfbBetMap := make(map[int]external.CFBD_BettingLines)
	for _, obj := range cfbdList {
		cfbBetMap[obj.ID] = obj
	}

	for _, bet := range dbBetList {
		effSport := bet.EffectiveSport()
		if bet.CfbdID != nil {
			betCfbdId, _ := strconv.Atoi(*bet.CfbdID)
			if obj, found := cfbBetMap[betCfbdId]; found {
				if obj.HomeScore != nil && obj.AwayScore != nil {
					scoreDiff := *obj.HomeScore - *obj.AwayScore

					if bet.Spread == nil && scoreDiff == 0 {
						if pushErr := PushAndRefundSportsBet(s, db, bet, "Game ended in a tie"); pushErr != nil {
							log.Printf("Error pushing tied CFB bet %d: %v", bet.ID, pushErr)
						}
						continue
					}

					var betEntries []models.BetEntry
					entriesResult := db.Where("bet_id = ?", bet.ID).Find(&betEntries)

					winningOption := 0
					if bet.Spread == nil {
						if scoreDiff > 0 {
							winningOption = 1
						} else if scoreDiff < 0 {
							winningOption = 2
						}
					} else {
						if common.CalculateBetEntryWin(1, scoreDiff, *bet.Spread) {
							winningOption = 1
						} else {
							winningOption = 2
						}
					}

					if entriesResult.RowsAffected == 0 {
						if winningOption > 0 {
							updateErr := betService.UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, scoreDiff)
							if updateErr != nil {
								log.Printf("Error updating parlays for bet %d: %v\n", bet.ID, updateErr)
							}
						}
						bet.Paid = true
						bet.Active = false
						db.Save(&bet)
					} else {
						for _, entry := range betEntries {
							var won bool
							if bet.Spread == nil {
								if entry.Option == 1 {
									won = scoreDiff > 0
								} else {
									won = scoreDiff < 0
								}
							} else {
								var spread float64
								if entry.Spread != nil {
									spread = *entry.Spread
								} else if bet.Spread != nil {
									spread = *bet.Spread
								} else {
									spread = 0.0
								}
								won = common.CalculateBetEntryWin(entry.Option, scoreDiff, spread)
							}

							if won {
								entry.AutoCloseWin = true
								db.Save(&entry)
							}
						}

						resolveErr := ResolveCFBBBet(s, bet, db, winningOption, scoreDiff)
						if resolveErr != nil {
							return resolveErr
						}
					}
				}
			}
			continue
		}

		if bet.EspnID != nil && effSport != "" {
			betEspnId := *bet.EspnID
			obj, found := espnEventsBySport[effSport][betEspnId]
			if !found {
				// Fallback to single-event summary endpoint when a game has rolled off the scoreboard.
				if summaryEv, sErr := extService.GetESPNEventSummary(effSport, betEspnId); sErr == nil {
					obj = summaryEv
					found = true
					if espnEventsBySport[effSport] == nil {
						espnEventsBySport[effSport] = make(map[string]external.ESPN_Event)
					}
					espnEventsBySport[effSport][betEspnId] = obj
				}
			}
			if !found || len(obj.Competitions) == 0 {
				continue
			}

			// UFC / MMA bout resolution (uses ExternalSubID + competitor.Winner).
			if effSport == "mma" {
				var comp *external.ESPN_Comp
				for idx := range obj.Competitions {
					if bet.ExternalSubID != nil && *bet.ExternalSubID != "" && obj.Competitions[idx].ID != *bet.ExternalSubID {
						continue
					}
					comp = &obj.Competitions[idx]
					break
				}
				if comp == nil {
					continue
				}
				if isESPNPostponedOrCancelled(comp.Status.Type.Name) {
					if pushErr := PushAndRefundSportsBet(s, db, bet, "Fight cancelled or postponed"); pushErr != nil {
						log.Printf("Error pushing cancelled UFC bet %d: %v", bet.ID, pushErr)
					}
					continue
				}
				if !isESPNCompleted(comp.Status.Type.Name, comp.Status.Type.Completed) {
					continue
				}

				winningOption := 0
				for _, competitor := range comp.Competitors {
					if !competitor.Winner {
						continue
					}
					wName := extService.CompetitorDisplayName(competitor)
					if strings.EqualFold(strings.TrimSpace(wName), strings.TrimSpace(bet.Option1)) {
						winningOption = 1
						break
					}
					if strings.EqualFold(strings.TrimSpace(wName), strings.TrimSpace(bet.Option2)) {
						winningOption = 2
						break
					}
				}

				if winningOption == 0 {
					// Draw or No Contest -> Push & refund!
					if pushErr := PushAndRefundSportsBet(s, db, bet, "Fight ended in a Draw / No Contest"); pushErr != nil {
						log.Printf("Error pushing drawn UFC bet %d: %v", bet.ID, pushErr)
					}
					continue
				}

				scoreDiff := 1
				if winningOption == 2 {
					scoreDiff = -1
				}

				var betEntries []models.BetEntry
				entriesResult := db.Where("bet_id = ?", bet.ID).Find(&betEntries)
				if entriesResult.RowsAffected == 0 {
					if updateErr := betService.UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, scoreDiff); updateErr != nil {
						log.Printf("Error updating parlays for UFC bet %d: %v", bet.ID, updateErr)
					}
					bet.Paid = true
					bet.Active = false
					db.Save(&bet)
					continue
				}

				for _, entry := range betEntries {
					if entry.Option == winningOption {
						entry.AutoCloseWin = true
						db.Save(&entry)
					}
				}
				if resolveErr := ResolveCFBBBet(s, bet, db, winningOption, scoreDiff); resolveErr != nil {
					return resolveErr
				}
				continue
			}

			// ESPN Team Sport resolution (CBB, NFL, NBA, MLB, NHL, EPL).
			comp := obj.Competitions[0]
			statusName := comp.Status.Type.Name
			if statusName == "" {
				statusName = obj.Status.Type.Name
			}
			completed := comp.Status.Type.Completed || obj.Status.Type.Completed

			if isESPNPostponedOrCancelled(statusName) {
				if pushErr := PushAndRefundSportsBet(s, db, bet, "Game postponed or cancelled"); pushErr != nil {
					log.Printf("Error pushing postponed bet %d: %v", bet.ID, pushErr)
				}
				continue
			}

			if isESPNCompleted(statusName, completed) {
				var betEntries []models.BetEntry
				entriesResult := db.Where("bet_id = ?", bet.ID).Find(&betEntries)

				op1Name := strings.TrimSpace(common.GetSchoolName(bet.Option1))
				var score1, score2 int
				var matched bool

				for _, competitor := range comp.Competitors {
					sportName := strings.TrimSpace(extService.CompetitorNameForSport(effSport, competitor))
					dispName := strings.TrimSpace(extService.CompetitorDisplayName(competitor))
					if strings.EqualFold(sportName, op1Name) || strings.EqualFold(dispName, op1Name) {
						score1, _ = strconv.Atoi(competitor.Score)
						matched = true
					} else {
						score2, _ = strconv.Atoi(competitor.Score)
					}
				}

				if !matched {
					homeTeam := external.ESPN_Competitor{}
					awayTeam := external.ESPN_Competitor{}

					for _, competitor := range comp.Competitors {
						if competitor.HomeAway == "home" {
							homeTeam = competitor
						}
						if competitor.HomeAway == "away" {
							awayTeam = competitor
						}
					}
					score1, _ = strconv.Atoi(homeTeam.Score)
					score2, _ = strconv.Atoi(awayTeam.Score)
				}

				scoreDiff := score1 - score2

				// Moneyline tie / draw (e.g., EPL draw or NFL tie) -> Push & refund!
				if bet.Spread == nil && scoreDiff == 0 {
					pushReason := "Game ended in a tie"
					if effSport == "epl" {
						pushReason = "Match ended in a draw (Moneyline refunded)"
					}
					if pushErr := PushAndRefundSportsBet(s, db, bet, pushReason); pushErr != nil {
						log.Printf("Error pushing tied bet %d: %v", bet.ID, pushErr)
					}
					continue
				}

				winningOption := 0
				if bet.Spread == nil {
					if scoreDiff > 0 {
						winningOption = 1
					} else if scoreDiff < 0 {
						winningOption = 2
					}
				} else {
					if common.CalculateBetEntryWin(1, scoreDiff, *bet.Spread) {
						winningOption = 1
					} else {
						winningOption = 2
					}
				}

				if entriesResult.RowsAffected == 0 {
					if winningOption > 0 {
						updateErr := betService.UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, scoreDiff)
						if updateErr != nil {
							log.Printf("Error updating parlays for bet %d: %v\n", bet.ID, updateErr)
						}
					}
					now := time.Now().UTC()
					bet.Paid = true
					bet.Active = false
					bet.ResolvedAt = &now
					if winningOption > 0 {
						wo := winningOption
						bet.WinningOption = &wo
					}
					db.Save(&bet)
					continue
				}

				for _, entry := range betEntries {
					var won bool
					if bet.Spread == nil {
						if entry.Option == 1 {
							won = scoreDiff > 0
						} else {
							won = scoreDiff < 0
						}
					} else {
						var spread float64
						if entry.Spread != nil {
							spread = *entry.Spread
						} else if bet.Spread != nil {
							spread = *bet.Spread
						} else {
							spread = 0.0
						}
						won = common.CalculateBetEntryWin(entry.Option, scoreDiff, spread)
					}

					if won {
						entry.AutoCloseWin = true
						db.Save(&entry)
					}
				}

				resolveErr := ResolveCFBBBet(s, bet, db, winningOption, scoreDiff)
				if resolveErr != nil {
					return resolveErr
				}
			}
		}
	}

	return nil
}

func ResolveCFBBBet(s *discordgo.Session, bet models.Bet, db *gorm.DB, winningOption int, scoreDiff int) error {
	winnersList := ""
	loserList := ""
	guild, err := guildService.GetGuildInfo(s, db, bet.GuildID, bet.ChannelID)
	if err != nil {
		return err
	}

	var entries []models.BetEntry
	db.Where("bet_id = ?", bet.ID).Find(&entries)

	totalPayout := 0.0
	totalWinningPayouts := 0.0
	lostPoolAmount := 0.0
	winnerDiscordIDs := make(map[string]float64)
	type sportsWinnerEntryTrack struct {
		entryID uint
		payout  float64
	}
	winnerEntriesByUser := make(map[string][]sportsWinnerEntryTrack)
	recordSportsEntry := func(entryID uint, won *bool, finalPayout float64) {
		if entryID == 0 {
			return
		}
		updates := map[string]interface{}{
			"final_payout": finalPayout,
		}
		if won != nil {
			updates["won"] = *won
		}
		_ = db.Model(&models.BetEntry{}).Where("id = ?", entryID).Updates(updates).Error
	}
	boolPtr := func(b bool) *bool { return &b }
	for _, entry := range entries {
		var user models.User
		db.First(&user, "id = ?", entry.UserID)
		if user.ID == 0 {
			continue
		}
		username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)

		betOption := common.GetSchoolName(bet.Option1)
		var spreadDisplay string
		if bet.Spread == nil {
			spreadDisplay = ""
		} else {
			var spread float64
			if entry.Spread != nil {
				spread = *entry.Spread
			} else {
				spread = *bet.Spread
			}
			if entry.Option == 2 {
				spread = spread * -1
			}
			spreadDisplay = common.FormatOdds(spread)
		}
		if entry.Option == 2 {
			betOption = common.GetSchoolName(bet.Option2)
		}

		if entry.AutoCloseWin {
			payout := common.CalculateEntryPayout(entry, bet)
			if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
				payout = diced
			}

			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, true)
			if err != nil {
				log.Printf("Error checking Uno Reverse: %v", err)
			}

			if unoApplied && !isWinAfterUno {
				user.TotalBetsLost++
				user.TotalPointsLost += float64(entry.Amount)
				db.Save(&user)
				lostPoolAmount += float64(entry.Amount)
				recordSportsEntry(entry.ID, boolPtr(false), 0)
				cardService.FinishSyndicateLoss(db, user, entry, float64(entry.Amount))

				if spreadDisplay != "" {
					loserList += fmt.Sprintf("%s - Bet: %s %s - **Lost %s** (Uno Reverse!)\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, float64(entry.Amount)))
				} else {
					loserList += fmt.Sprintf("%s - Bet: %s - **Lost %s** (Uno Reverse!)\n", username, betOption, common.FormatCurrency(guild, float64(entry.Amount)))
				}
				continue
			}

			_, _, antiAntiBetLosers, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, true)
			if err != nil {
				log.Printf("Error checking Anti-Anti-Bet (Win): %v", err)
			}
			if antiAntiBetApplied {
				if len(antiAntiBetLosers) > 0 {
					for _, loser := range antiAntiBetLosers {
						cardHolderUsername := common.GetUsernameWithDB(db, s, user.GuildID, loser.DiscordID)
						loserList += fmt.Sprintf("%s - **Lost %s** (Anti-Anti-Bet!)\n", cardHolderUsername, common.FormatCurrency(guild, loser.Payout))
					}
				}
			}

			consumer := func(db *gorm.DB, user models.User, cardID uint) error {
				return cardService.PlayCardFromInventory(s, db, user, cardID)
			}

			modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
			if err != nil {
				log.Printf("Error checking Double Down for auto-resolved bet: %v", err)
				modifiedPayout = payout
				hasDoubleDown = false
			}

			payoutAfterDoubleDown := modifiedPayout

			modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
			if err != nil {
				log.Printf("Error checking Gambler for auto-resolved bet: %v", err)
				hasGambler = false
			}

			modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
			if err != nil {
				log.Printf("Error checking Home Field Advantage for auto-resolved bet: %v", err)
			}

			modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
			if err != nil {
				log.Printf("Error checking Roughing the Kicker for auto-resolved bet: %v", err)
			}

			modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
			if err != nil {
				log.Printf("Error checking Heisman Campaign for auto-resolved bet: %v", err)
			}

			hedgeRefund, hedgeApplied, err := cardService.ApplyEmotionalHedgeIfApplicable(db, consumer, user, bet, entry.Option, float64(entry.Amount), scoreDiff)
			if err != nil {
				log.Printf("Error checking Emotional Hedge: %v", err)
			}

			_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
			if err != nil {
				log.Printf("Error checking Bet Insurance (Win): %v", err)
			}

			modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
			user.Points += modifiedPayout + knuckleSteal
			user.TotalBetsWon++
			user.TotalPointsWon += modifiedPayout

			if hedgeApplied && hedgeRefund > 0 {
				user.Points += hedgeRefund
			}

			db.Save(&user)
			entryWonAmt := modifiedPayout + hedgeRefund
			recordSportsEntry(entry.ID, boolPtr(true), entryWonAmt)
			totalPayout += entryWonAmt
			totalWinningPayouts += entryWonAmt
			winnerDiscordIDs[user.DiscordID] += entryWonAmt
			winnerEntriesByUser[user.DiscordID] = append(winnerEntriesByUser[user.DiscordID], sportsWinnerEntryTrack{entryID: entry.ID, payout: entryWonAmt})

			if modifiedPayout > 0 {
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
					hedgeMsg = fmt.Sprintf(" (Emotional Hedge: Refunding %s)", common.FormatCurrency(guild, hedgeRefund))
				} else if hedgeApplied {
					hedgeMsg = " (Emotional Hedge: consumed)"
				}
				insuranceMsg := ""
				if insuranceApplied {
					insuranceMsg = " (Bet Insurance: consumed)"
				}

				if spreadDisplay != "" {
					winnersList += fmt.Sprintf("%s - Bet: %s %s - **Won %s**%s%s%s%s%s%s%s\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, modifiedPayout), doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
				} else {
					winnersList += fmt.Sprintf("%s - Bet: %s - **Won %s**%s%s%s%s%s%s%s\n", username, betOption, common.FormatCurrency(guild, modifiedPayout), doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
				}
			}
		} else {
			if bet.Spread != nil {
				push, fixErr := cardService.ApplyFixIsIn(db, user, entry, bet, scoreDiff)
				if fixErr == nil && push {
					user.Points += float64(entry.Amount)
					db.Save(&user)
					recordSportsEntry(entry.ID, nil, float64(entry.Amount))
					_, _ = cardService.ApplyBrassKnuckles(db, user, entry, false)
					if spreadDisplay != "" {
						loserList += fmt.Sprintf("%s - Bet: %s %s - **Push** (The Fix Is In refunded %s)\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, float64(entry.Amount)))
					} else {
						loserList += fmt.Sprintf("%s - Bet: %s - **Push** (The Fix Is In refunded %s)\n", username, betOption, common.FormatCurrency(guild, float64(entry.Amount)))
					}
					continue
				}
			}
			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, false)
			if err != nil {
				log.Printf("Error checking Uno Reverse: %v", err)
			}

			if unoApplied && isWinAfterUno {
				payout := common.CalculateEntryPayout(entry, bet)
				if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
					payout = diced
				}

				consumer := func(db *gorm.DB, user models.User, cardID uint) error {
					return cardService.PlayCardFromInventory(s, db, user, cardID)
				}

				modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
				if err != nil {
					log.Printf("Error checking Double Down for auto-resolved bet (Uno Reverse): %v", err)
					modifiedPayout = payout
					hasDoubleDown = false
				}

				payoutAfterDoubleDown := modifiedPayout

				modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
				if err != nil {
					log.Printf("Error checking Gambler for auto-resolved bet (Uno Reverse): %v", err)
					hasGambler = false
				}

				modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
				if err != nil {
					log.Printf("Error checking Home Field Advantage (Uno Reverse): %v", err)
				}

				modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
				if err != nil {
					log.Printf("Error checking Roughing the Kicker (Uno Reverse): %v", err)
				}

				modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
				if err != nil {
					log.Printf("Error checking Heisman Campaign (Uno Reverse): %v", err)
				}

				hedgeRefund, hedgeApplied, err := cardService.ApplyEmotionalHedgeIfApplicable(db, consumer, user, bet, entry.Option, float64(entry.Amount), scoreDiff)
				if err != nil {
					log.Printf("Error checking Emotional Hedge (Uno Reverse): %v", err)
				}

				_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
				if err != nil {
					log.Printf("Error checking Bet Insurance (Win/Uno Reverse): %v", err)
				}

				modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
				user.Points += modifiedPayout + knuckleSteal
				user.TotalBetsWon++
				user.TotalPointsWon += modifiedPayout

				if hedgeApplied && hedgeRefund > 0 {
					user.Points += hedgeRefund
				}

				db.Save(&user)
				entryWonAmt := modifiedPayout + hedgeRefund
				recordSportsEntry(entry.ID, boolPtr(true), entryWonAmt)
				totalPayout += entryWonAmt
				totalWinningPayouts += entryWonAmt
				winnerDiscordIDs[user.DiscordID] += entryWonAmt
				winnerEntriesByUser[user.DiscordID] = append(winnerEntriesByUser[user.DiscordID], sportsWinnerEntryTrack{entryID: entry.ID, payout: entryWonAmt})

				if modifiedPayout > 0 {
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
						hedgeMsg = fmt.Sprintf(" (Emotional Hedge: Refunding %s)", common.FormatCurrency(guild, hedgeRefund))
					} else if hedgeApplied {
						hedgeMsg = " (Emotional Hedge: consumed)"
					}
					insuranceMsg := ""
					if insuranceApplied {
						insuranceMsg = " (Bet Insurance: consumed)"
					}

					if spreadDisplay != "" {
						winnersList += fmt.Sprintf("%s - Bet: %s %s - **Won %s** (Uno Reverse!)%s%s%s%s%s%s%s\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, modifiedPayout), doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
					} else {
						winnersList += fmt.Sprintf("%s - Bet: %s - **Won %s** (Uno Reverse!)%s%s%s%s%s%s%s\n", username, betOption, common.FormatCurrency(guild, modifiedPayout), doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
					}
				}
				continue
			}

			antiAntiBetPayout, antiAntiBetWinners, _, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, false)
			if err != nil {
				log.Printf("Error checking Anti-Anti-Bet (Loss): %v", err)
			}
			if antiAntiBetApplied && antiAntiBetPayout > 0 {
				totalPayout += antiAntiBetPayout
				for _, winner := range antiAntiBetWinners {
					cardHolderUsername := common.GetUsernameWithDB(db, s, user.GuildID, winner.DiscordID)
					winnersList += fmt.Sprintf("%s - **Won %s** (Anti-Anti-Bet!)\n", cardHolderUsername, common.FormatCurrency(guild, winner.Payout))
				}
			}

			consumer := func(db *gorm.DB, user models.User, cardID uint) error {
				return cardService.PlayCardFromInventory(s, db, user, cardID)
			}

			jailRefund, jailApplied, err := cardService.ApplyGetOutOfJailIfApplicable(db, consumer, user, float64(entry.Amount))
			if err != nil {
				log.Printf("Error checking Get Out of Jail Free: %v", err)
			}

			if jailApplied && jailRefund > 0 {
				user.Points += jailRefund
				db.Save(&user)
				recordSportsEntry(entry.ID, boolPtr(false), jailRefund)
				cardService.FinishSyndicateLoss(db, user, entry, 0)
				if spreadDisplay != "" {
					loserList += fmt.Sprintf("%s - Bet: %s %s - **Lost %s** (Get Out of Jail Free: Full refund!)\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, float64(entry.Amount)))
				} else {
					loserList += fmt.Sprintf("%s - Bet: %s - **Lost %s** (Get Out of Jail Free: Full refund!)\n", username, betOption, common.FormatCurrency(guild, float64(entry.Amount)))
				}
				continue
			}

			hedgeRefund, hedgeApplied, err := cardService.ApplyEmotionalHedgeIfApplicable(db, consumer, user, bet, entry.Option, float64(entry.Amount), scoreDiff)
			if err != nil {
				log.Printf("Error checking Emotional Hedge: %v", err)
			}

			insuranceRefund, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, float64(entry.Amount), false)
			if err != nil {
				log.Printf("Error checking Bet Insurance (Loss): %v", err)
			}

			lossAmount := float64(entry.Amount)
			modifiedLoss, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, -lossAmount, false)
			if err != nil {
				log.Printf("Error checking Gambler (Loss): %v", err)
				hasGambler = false
			}

			actualLoss := lossAmount
			if hasGambler && modifiedLoss < -lossAmount {
				actualLoss = -modifiedLoss
			}

			user.TotalBetsLost++
			user.TotalPointsLost += actualLoss

			if hedgeApplied && hedgeRefund > 0 {
				user.Points += hedgeRefund
			}

			if insuranceApplied && insuranceRefund > 0 {
				user.Points += insuranceRefund
				lostPoolAmount -= insuranceRefund
			}

			db.Save(&user)
			lostPoolAmount += actualLoss
			refunded := 0.0
			if hedgeApplied && hedgeRefund > 0 {
				refunded += hedgeRefund
			}
			if insuranceApplied && insuranceRefund > 0 {
				refunded += insuranceRefund
			}
			recordSportsEntry(entry.ID, boolPtr(false), refunded)
			unreimbursed := lossAmount - refunded
			if unreimbursed < 0 {
				unreimbursed = 0
			}
			cardService.FinishSyndicateLoss(db, user, entry, unreimbursed)

			hedgeMsg := ""
			if hedgeApplied && hedgeRefund > 0 {
				hedgeMsg = fmt.Sprintf(" (Emotional Hedge: Refunding %s)", common.FormatCurrency(guild, hedgeRefund))
			} else if hedgeApplied {
				hedgeMsg = " (Emotional Hedge: consumed)"
			}

			insuranceMsg := ""
			if insuranceApplied && insuranceRefund > 0 {
				insuranceMsg = fmt.Sprintf(" (Bet Insurance: Refunding %s)", common.FormatCurrency(guild, insuranceRefund))
			} else if insuranceApplied {
				insuranceMsg = " (Bet Insurance: consumed)"
			}

			gamblerMsg := ""
			if hasGambler {
				if actualLoss > lossAmount {
					gamblerMsg = " (The Gambler: 2x loss!)"
				} else {
					gamblerMsg = " (The Gambler: consumed, no double)"
				}
			}

			if spreadDisplay != "" {
				loserList += fmt.Sprintf("%s - Bet: %s %s - **Lost %s**%s%s%s\n", username, betOption, spreadDisplay, common.FormatCurrency(guild, actualLoss), hedgeMsg, insuranceMsg, gamblerMsg)
			} else {
				loserList += fmt.Sprintf("%s - Bet: %s - **Lost %s**%s%s%s\n", username, betOption, common.FormatCurrency(guild, actualLoss), hedgeMsg, insuranceMsg, gamblerMsg)
			}
		}
	}

	if totalWinningPayouts > 0 {
		vampirePayout, vampireWinners, vampireApplied, err := cardService.ApplyVampireIfApplicable(db, bet.GuildID, totalWinningPayouts, winnerDiscordIDs)
		if err != nil {
			log.Printf("Error checking Vampire: %v", err)
		} else if vampireApplied && vampirePayout > 0 {
			totalPayout += vampirePayout
			if len(vampireWinners) > 0 {
				for _, winner := range vampireWinners {
					cardHolderUsername := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
					winnersList += fmt.Sprintf("%s - **Won %s** (Vampire)\n", cardHolderUsername, common.FormatCurrency(guild, winner.Payout))
				}
			}
		}

		loversPayout, loversWinners, loversApplied, err := cardService.ApplyTheLoversIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			log.Printf("Error checking The Lovers: %v", err)
		} else if loversApplied && loversPayout > 0 {
			totalPayout += loversPayout
			if len(loversWinners) > 0 {
				for _, winner := range loversWinners {
					cardHolderUsername := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
					winnersList += fmt.Sprintf("%s - **Won %s** (The Lovers)\n", cardHolderUsername, common.FormatCurrency(guild, winner.Payout))
				}
			}
		}

		applySportsDiversionToEntries := func(discordID string, divertedAmt float64) {
			tracks := winnerEntriesByUser[discordID]
			if len(tracks) == 0 || divertedAmt <= 0 {
				return
			}
			rem := divertedAmt
			for idx := range tracks {
				if rem <= 0 {
					break
				}
				sub := rem
				if sub > tracks[idx].payout {
					sub = tracks[idx].payout
				}
				tracks[idx].payout = math.Round((tracks[idx].payout-sub)*100) / 100
				rem = math.Round((rem-sub)*100) / 100
				recordSportsEntry(tracks[idx].entryID, boolPtr(true), tracks[idx].payout)
			}
			winnerEntriesByUser[discordID] = tracks
		}

		devilDiverted, devilDivertedList, devilApplied, err := cardService.ApplyTheDevilIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			log.Printf("Error checking The Devil: %v", err)
		} else if devilApplied && devilDiverted > 0 {
			totalPayout -= devilDiverted
			if len(devilDivertedList) > 0 {
				for _, diverted := range devilDivertedList {
					applySportsDiversionToEntries(diverted.DiscordID, diverted.Diverted)
					cardHolderUsername := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
					netAmount := winnerDiscordIDs[diverted.DiscordID]
					grossAmount := netAmount + diverted.Diverted
					oldStr := fmt.Sprintf("**Won %s**", common.FormatCurrency(guild, grossAmount))
					newStr := fmt.Sprintf("**Won %s** (%s diverted to pool via The Devil)", common.FormatCurrency(guild, netAmount), common.FormatCurrency(guild, diverted.Diverted))
					winnersList = replaceWonAmountInUserLine(winnersList, cardHolderUsername, oldStr, newStr)
				}
			}
		}

		emperorDiverted, emperorDivertedList, emperorApplied, err := cardService.ApplyTheEmperorIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			log.Printf("Error checking The Emperor: %v", err)
		} else if emperorApplied && emperorDiverted > 0 {
			totalPayout -= emperorDiverted
			if len(emperorDivertedList) > 0 {
				for _, diverted := range emperorDivertedList {
					applySportsDiversionToEntries(diverted.DiscordID, diverted.Diverted)
					cardHolderUsername := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
					netAmount := winnerDiscordIDs[diverted.DiscordID]
					grossAmount := netAmount + diverted.Diverted
					oldStr := fmt.Sprintf("**Won %s**", common.FormatCurrency(guild, grossAmount))
					newStr := fmt.Sprintf("**Won %s** (%s diverted to pool via The Emperor)", common.FormatCurrency(guild, netAmount), common.FormatCurrency(guild, diverted.Diverted))
					winnersList = replaceWonAmountInUserLine(winnersList, cardHolderUsername, oldStr, newStr)
				}
			}
		}
	}

	if lostPoolAmount > 0 {
		db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", lostPoolAmount))
	}

	resolvedAt := time.Now().UTC()
	bet.Active = false
	bet.Paid = true
	bet.ResolvedAt = &resolvedAt
	if winningOption > 0 {
		wo := winningOption
		bet.WinningOption = &wo
	}
	db.Save(&bet)
	_ = cardService.ClearBetAttachments(db, bet.ID)
	betUpdates := map[string]interface{}{
		"paid":        true,
		"active":      false,
		"resolved_at": resolvedAt,
	}
	if winningOption > 0 {
		betUpdates["winning_option"] = winningOption
	}
	db.Model(&bet).Updates(betUpdates)

	if winningOption > 0 {
		updateErr := betService.UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, scoreDiff)
		if updateErr != nil {
			log.Printf("Error updating parlays for bet %d: %v\n", bet.ID, updateErr)
		}
	}

	winningOdds := bet.OptionOdds(winningOption)
	for winnerDiscordID, wonPayout := range winnerDiscordIDs {
		economyService.RecordQuestEvent(db, bet.GuildID, winnerDiscordID, models.QuestEventBetWon, 1)
		if pts := int(math.Round(wonPayout)); pts >= 1 {
			economyService.RecordQuestEvent(db, bet.GuildID, winnerDiscordID, models.QuestEventBetWonPoints, pts)
		}
		if winningOdds >= 150 {
			economyService.RecordQuestEvent(db, bet.GuildID, winnerDiscordID, models.QuestEventUnderdogBetWon, 1)
		}
	}

	embed := messageService.BuildBetResolutionEmbed(
		bet.Description,
		"",
		totalPayout,
		strings.TrimSpace(winnersList),
		strings.TrimSpace(loserList),
	)
	_, err = s.ChannelMessageSendComplex(guild.BetChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
	})
	if err != nil {
		return err
	}

	return nil
}

// replaceWonAmountInUserLine finds the line for the given username that contains oldStr and replaces oldStr with newStr.
// Winner lines may be bet-based (e.g. "username - Bet: ... - **Won $X**") or card-based (e.g. "username - **Won $X** (Vampire)").
func replaceWonAmountInUserLine(winnersList, username, oldStr, newStr string) string {
	prefix := username + " - "
	lines := strings.Split(winnersList, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) && strings.Contains(line, oldStr) {
			lines[i] = strings.Replace(line, oldStr, newStr, 1)
			break
		}
	}
	return strings.Join(lines, "\n")
}
