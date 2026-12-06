package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/messageService"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func CheckCFBLines(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckCFBLines", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckCFBLines: %v", r)
		}
	}()

	var betList []models.Bet

	result := db.Where("paid = 0 AND active = 1 AND cfbd_id IS NOT NULL AND spread IS NOT NULL").Find(&betList)
	if result.Error != nil {
		return result.Error
	}

	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}

	currentTimeEST := time.Now().In(est)
	formattedTime := currentTimeEST.Format("Mon 03:04 pm MST")

	cfbdList, err := extService.GetCFBGames()
	if err != nil {
		return err
	}

	betMap := make(map[int]external.CFBD_BettingLines)
	for _, obj := range cfbdList {
		betMap[obj.ID] = obj
	}

	for _, bet := range betList {
		betCfbdId, _ := strconv.Atoi(*bet.CfbdID)
		if obj, found := betMap[betCfbdId]; found {
			line, lineErr := common.PickLine(obj.Lines)
			if lineErr != nil {
				fmt.Println(lineErr)
				continue
			}

			// if no spread on the bet, don't update the bet because it's an ML bet
			if bet.Spread == nil {
				continue
			}

			var lineValue float64
			if line.Spread != nil {
				lineValue = *line.Spread
			} else {
				common.SendError(s, nil, err, db)
				return err
			}

			bet.Option1 = fmt.Sprintf("%s %s", obj.HomeTeam, common.FormatOdds(lineValue))
			bet.Option2 = fmt.Sprintf("%s %s", obj.AwayTeam, common.FormatOdds(lineValue*-1))
			bet.Spread = &lineValue
			db.Save(&bet)

			buttons := messageService.GetBetOnlyButtonsList(bet.Option1, bet.Option2, bet.ID)
			embed := &discordgo.MessageEmbed{
				Title:       fmt.Sprintf("📢 Bet Lines Updated %s (Will Auto Close & Resolve)", formattedTime),
				Description: bet.Description,
				Fields: []*discordgo.MessageEmbedField{
					{
						Name:  fmt.Sprintf("1️⃣ %s", bet.Option1),
						Value: fmt.Sprintf("Odds: %s", common.FormatOdds(-110)),
					},
					{
						Name:  fmt.Sprintf("2️⃣ %s", bet.Option2),
						Value: fmt.Sprintf("Odds: %s", common.FormatOdds(-110)),
					},
				},
				Color: 0x3498db,
			}

			if bet.MessageID != nil && bet.ChannelID != "" {
				_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
					ID:      *bet.MessageID,
					Channel: bet.ChannelID,
					Embeds:  &[]*discordgo.MessageEmbed{embed},
					Components: &[]discordgo.MessageComponent{
						discordgo.ActionsRow{
							Components: buttons,
						},
					},
				})
			}

			var secondaryMsgs []models.BetMessage
			secondaryResult := db.Where("active = 1 AND bet_id = ?", bet.ID).Find(&secondaryMsgs)
			if secondaryResult.Error != nil {
				return fmt.Errorf("Error finding secondary messageService: %v", secondaryResult.Error)
			}
			if len(secondaryMsgs) > 0 {
				for _, msg := range secondaryMsgs {
					if msg.MessageID == nil || msg.ChannelID == "" {
						continue
					}
					_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
						ID:      *msg.MessageID,
						Channel: msg.ChannelID,
						Embeds:  &[]*discordgo.MessageEmbed{embed},
						Components: &[]discordgo.MessageComponent{
							discordgo.ActionsRow{
								Components: buttons,
							},
						},
					})
				}
			}

			if err != nil {
				continue
			}
		}
	}

	return nil
}

func editSportsBetMessages(s *discordgo.Session, db *gorm.DB, bet models.Bet, formattedTime string) {
	if s == nil {
		return
	}
	buttons := messageService.GetBetOnlyButtonsList(bet.Option1, bet.Option2, bet.ID)
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📢 Bet Lines Updated %s (Will Auto Close & Resolve)", formattedTime),
		Description: bet.Description,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  fmt.Sprintf("1️⃣ %s", bet.Option1),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds1))),
			},
			{
				Name:  fmt.Sprintf("2️⃣ %s", bet.Option2),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds2))),
			},
		},
		Color: 0x3498db,
	}

	if bet.MessageID != nil && bet.ChannelID != "" {
		_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:      *bet.MessageID,
			Channel: bet.ChannelID,
			Embeds:  &[]*discordgo.MessageEmbed{embed},
			Components: &[]discordgo.MessageComponent{
				discordgo.ActionsRow{Components: buttons},
			},
		})
	}

	var secondaryMsgs []models.BetMessage
	if err := db.Where("active = 1 AND bet_id = ?", bet.ID).Find(&secondaryMsgs).Error; err == nil {
		for _, msg := range secondaryMsgs {
			if msg.MessageID == nil || msg.ChannelID == "" {
				continue
			}
			_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:      *msg.MessageID,
				Channel: msg.ChannelID,
				Embeds:  &[]*discordgo.MessageEmbed{embed},
				Components: &[]discordgo.MessageComponent{
					discordgo.ActionsRow{Components: buttons},
				},
			})
		}
	}
}

// CheckESPNSpreadLines refreshes open spread bets for an ESPN-backed sport daily at 9 AM ET
// (earlier wagers keep their snapshotted spread and odds).
func CheckESPNSpreadLines(s *discordgo.Session, db *gorm.DB, sportKey string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered in CheckESPNSpreadLines(%s): %v", sportKey, r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckESPNSpreadLines(%s): %v", sportKey, r)
		}
	}()

	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" || cfg.IsCombat {
		return nil
	}

	var betList []models.Bet
	if err := db.Where("paid = 0 AND active = 1 AND sport = ? AND espn_id IS NOT NULL AND spread IS NOT NULL", cfg.Key).Find(&betList).Error; err != nil {
		return err
	}
	if len(betList) == 0 {
		return nil
	}

	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}
	formattedTime := time.Now().In(est).Format("Mon 03:04 pm MST")

	events, err := extService.GetESPNGames(cfg.Key)
	if err != nil {
		return err
	}
	eventMap := make(map[string]external.ESPN_Event, len(events))
	for _, ev := range events {
		eventMap[ev.ID] = ev
	}

	for _, bet := range betList {
		if bet.EspnID == nil {
			continue
		}
		ev, ok := eventMap[*bet.EspnID]
		if !ok || len(ev.Competitions) == 0 {
			continue
		}
		lines := extService.ESPNLinesFromScoreboardOdds(ev.Competitions[0].Odds)
		line, lineErr := common.PickESPNLine(lines)
		if lineErr != nil || line == nil {
			if fetched, fErr := extService.GetESPNLines(cfg.Key, ev.ID, ev.Competitions[0].ID); fErr == nil {
				line, lineErr = common.PickESPNLine(fetched)
			}
		}
		if lineErr != nil || line == nil || (line.Spread == 0 && !strings.EqualFold(strings.TrimSpace(line.Details), "EVEN") && line.HomeTeamOdds.SpreadOdds == 0 && line.AwayTeamOdds.SpreadOdds == 0) {
			continue
		}

		lineValue := line.Spread
		if lineValue == float64(int(lineValue)) {
			lineValue += 0.5
		}
		homeName := common.GetSchoolName(bet.Option1)
		awayName := common.GetSchoolName(bet.Option2)

		odds1 := bet.Odds1
		odds2 := bet.Odds2
		if line.HomeTeamOdds.SpreadOdds != 0 {
			odds1 = int(line.HomeTeamOdds.SpreadOdds)
		}
		if line.AwayTeamOdds.SpreadOdds != 0 {
			odds2 = int(line.AwayTeamOdds.SpreadOdds)
		}

		if bet.Spread != nil && *bet.Spread == lineValue && bet.Odds1 == odds1 && bet.Odds2 == odds2 {
			continue
		}

		bet.Option1 = fmt.Sprintf("%s %s", homeName, common.FormatOdds(lineValue))
		bet.Option2 = fmt.Sprintf("%s %s", awayName, common.FormatOdds(lineValue*-1))
		bet.Odds1 = odds1
		bet.Odds2 = odds2
		bet.Spread = &lineValue
		db.Save(&bet)

		editSportsBetMessages(s, db, bet, formattedTime)
	}
	return nil
}

// CheckNFLLines refreshes open NFL spread bets daily at 9 AM ET (earlier wagers keep their snapshotted spread).
func CheckNFLLines(s *discordgo.Session, db *gorm.DB) error {
	return CheckESPNSpreadLines(s, db, "nfl")
}

// CheckEPLLines refreshes both open EPL Goal Spread bets and open EPL 2-way Moneyline bets daily at 9 AM ET
// (earlier wagers keep their snapshotted spread and odds).
func CheckEPLLines(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckEPLLines", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckEPLLines: %v", r)
		}
	}()

	var betList []models.Bet
	if err := db.Where("paid = 0 AND active = 1 AND sport = 'epl' AND espn_id IS NOT NULL").Find(&betList).Error; err != nil {
		return err
	}
	if len(betList) == 0 {
		return nil
	}

	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}
	formattedTime := time.Now().In(est).Format("Mon 03:04 pm MST")

	events, err := extService.GetESPNGames("epl")
	if err != nil {
		return err
	}
	eventMap := make(map[string]external.ESPN_Event, len(events))
	for _, ev := range events {
		eventMap[ev.ID] = ev
	}

	for _, bet := range betList {
		if bet.EspnID == nil {
			continue
		}
		ev, ok := eventMap[*bet.EspnID]
		if !ok || len(ev.Competitions) == 0 {
			continue
		}
		lines := extService.ESPNLinesFromScoreboardOdds(ev.Competitions[0].Odds)
		line, lineErr := common.PickESPNLine(lines)
		if lineErr != nil || line == nil {
			if fetched, fErr := extService.GetESPNLines("epl", ev.ID, ev.Competitions[0].ID); fErr == nil {
				line, lineErr = common.PickESPNLine(fetched)
			}
		}
		if lineErr != nil || line == nil {
			continue
		}

		if bet.Spread != nil {
			if line.Spread == 0 && !strings.EqualFold(strings.TrimSpace(line.Details), "EVEN") && line.HomeTeamOdds.SpreadOdds == 0 && line.AwayTeamOdds.SpreadOdds == 0 {
				continue
			}
			lineValue := line.Spread
			if lineValue == float64(int(lineValue)) {
				lineValue += 0.5
			}
			homeName := common.GetSchoolName(bet.Option1)
			awayName := common.GetSchoolName(bet.Option2)

			odds1 := bet.Odds1
			odds2 := bet.Odds2
			if line.HomeTeamOdds.SpreadOdds != 0 {
				odds1 = int(line.HomeTeamOdds.SpreadOdds)
			}
			if line.AwayTeamOdds.SpreadOdds != 0 {
				odds2 = int(line.AwayTeamOdds.SpreadOdds)
			}

			if *bet.Spread == lineValue && bet.Odds1 == odds1 && bet.Odds2 == odds2 {
				continue
			}

			bet.Option1 = fmt.Sprintf("%s %s", homeName, common.FormatOdds(lineValue))
			bet.Option2 = fmt.Sprintf("%s %s", awayName, common.FormatOdds(lineValue*-1))
			bet.Odds1 = odds1
			bet.Odds2 = odds2
			bet.Spread = &lineValue
			db.Save(&bet)

			editSportsBetMessages(s, db, bet, formattedTime)
			continue
		}

		odds1, odds2, dnbOK := betService.DeriveTwoWayMoneylineOdds(line.HomeTeamOdds.MoneyLine, line.AwayTeamOdds.MoneyLine)
		if !dnbOK || (bet.Odds1 == odds1 && bet.Odds2 == odds2) {
			continue
		}
		bet.Odds1 = odds1
		bet.Odds2 = odds2
		db.Save(&bet)

		editSportsBetMessages(s, db, bet, formattedTime)
	}
	return nil
}

// CheckUFCLines refreshes open UFC moneyline bets daily at 9 AM ET (earlier wagers keep their snapshotted odds).
func CheckUFCLines(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckUFCLines", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckUFCLines: %v", r)
		}
	}()

	var betList []models.Bet
	if err := db.Where("paid = 0 AND active = 1 AND sport = 'mma' AND espn_id IS NOT NULL").Find(&betList).Error; err != nil {
		return err
	}
	if len(betList) == 0 {
		return nil
	}

	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}
	formattedTime := time.Now().In(est).Format("Mon 03:04 pm MST")

	events, err := extService.GetESPNGames("mma")
	if err != nil {
		return err
	}
	eventMap := make(map[string]external.ESPN_Event, len(events))
	for _, ev := range events {
		eventMap[ev.ID] = ev
	}

	for _, bet := range betList {
		if bet.EspnID == nil {
			continue
		}
		ev, ok := eventMap[*bet.EspnID]
		if !ok {
			continue
		}
		var targetComp *external.ESPN_Comp
		for idx := range ev.Competitions {
			if bet.ExternalSubID != nil && *bet.ExternalSubID != "" && ev.Competitions[idx].ID != *bet.ExternalSubID {
				continue
			}
			targetComp = &ev.Competitions[idx]
			break
		}
		if targetComp == nil || len(targetComp.Competitors) < 2 {
			continue
		}

		lines := extService.ESPNLinesFromScoreboardOdds(targetComp.Odds)
		line, lineErr := common.PickESPNLine(lines)
		if lineErr != nil || line == nil {
			if fetched, fErr := extService.GetESPNLines("mma", ev.ID, targetComp.ID); fErr == nil {
				line, lineErr = common.PickESPNLine(fetched)
			}
		}
		if lineErr != nil || line == nil || line.HomeTeamOdds.MoneyLine == 0 || line.AwayTeamOdds.MoneyLine == 0 {
			continue
		}

		// Match competitor 0 / 1 odds to Option1 / Option2 by name.
		c0Name := extService.CompetitorDisplayName(targetComp.Competitors[0])
		c1Name := extService.CompetitorDisplayName(targetComp.Competitors[1])
		ml0 := line.HomeTeamOdds.MoneyLine
		ml1 := line.AwayTeamOdds.MoneyLine
		if targetComp.Competitors[1].HomeAway == "home" && targetComp.Competitors[0].HomeAway != "home" {
			ml0, ml1 = ml1, ml0
		}

		odds1, odds2 := ml0, ml1
		if bet.Option1 == c1Name && bet.Option2 == c0Name {
			odds1, odds2 = ml1, ml0
		}
		if odds1 == 0 || odds2 == 0 || (bet.Odds1 == odds1 && bet.Odds2 == odds2) {
			continue
		}

		bet.Odds1 = odds1
		bet.Odds2 = odds2
		db.Save(&bet)

		editSportsBetMessages(s, db, bet, formattedTime)
	}
	return nil
}
