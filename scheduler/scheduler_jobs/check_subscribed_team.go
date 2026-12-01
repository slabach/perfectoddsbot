package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func matchesESPNTeam(team external.ESPN_Team, subscribed string) bool {
	want := strings.TrimSpace(subscribed)
	if want == "" {
		return false
	}
	candidates := []string{
		team.ShortDisplayName,
		team.Location,
		team.DisplayName,
		team.Name,
	}
	for _, c := range candidates {
		if strings.EqualFold(strings.TrimSpace(c), want) {
			return true
		}
	}
	return false
}

func CheckSubscribedCFBTeam(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckSubscribedCFBTeam", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckSubscribedCFBTeam: %v", r)
		}
	}()

	cfbdList, err := extService.GetCFBGames()
	if err != nil {
		common.SendError(s, nil, err, db)
		return err
	}

	var guildList []models.Guild
	result := db.Where("subscribed_team IS NOT NULL AND subscribed_team <> '' AND premium_enabled = ?", true).Find(&guildList)
	if result.Error != nil {
		return result.Error
	}

	for _, guild := range guildList {
		if guild.SubscribedTeam == nil || strings.TrimSpace(*guild.SubscribedTeam) == "" {
			continue
		}
		target := strings.TrimSpace(*guild.SubscribedTeam)
		for _, game := range cfbdList {
			if (game.HomeScore != nil && game.AwayScore != nil) || !game.StartDate.After(time.Now().UTC()) {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(game.HomeTeam), target) || strings.EqualFold(strings.TrimSpace(game.AwayTeam), target) {
				if autoErr := betService.AutoCreateCFBBet(s, db, guild.GuildID, guild.BetChannelID, strconv.Itoa(game.ID)); autoErr != nil {
					log.Printf("CheckSubscribedCFBTeam guild=%s team=%q game=%d error: %v", guild.GuildID, target, game.ID, autoErr)
					continue
				}
			}
		}
	}

	return nil
}

func CheckSubscribedCBBTeam(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckSubscribedCBBTeam", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckSubscribedCBBTeam: %v", r)
		}
	}()

	espnList, err := extService.GetCbbGames()
	if err != nil {
		return err
	}

	var guildList []models.Guild
	result := db.Where("subscribed_team IS NOT NULL AND subscribed_team <> '' AND premium_enabled = ?", true).Find(&guildList)
	if result.Error != nil {
		return result.Error
	}

	for _, guild := range guildList {
		if guild.SubscribedTeam == nil || strings.TrimSpace(*guild.SubscribedTeam) == "" {
			continue
		}
		target := strings.TrimSpace(*guild.SubscribedTeam)
		for _, game := range espnList {
			if game.Status.Type.Name == "STATUS_FINAL" || game.Status.Type.Completed || len(game.Competitions) == 0 {
				continue
			}
			for _, team := range game.Competitions[0].Competitors {
				if matchesESPNTeam(team.Team, target) {
					if autoErr := betService.AutoCreateCBBBet(s, db, guild.GuildID, guild.BetChannelID, game.ID); autoErr != nil {
						log.Printf("CheckSubscribedCBBTeam guild=%s team=%q game=%s error: %v", guild.GuildID, target, game.ID, autoErr)
					}
					break
				}
			}
		}
	}

	return nil
}
