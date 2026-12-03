package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/messageService"
	"runtime/debug"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func CheckGameStart(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckGameStart", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckGameStart: %v", r)
		}
	}()

	var betList []models.Bet
	result := db.Where("paid = 0 AND active = 1 AND (sport <> '' OR cfbd_id IS NOT NULL OR espn_id IS NOT NULL)").Find(&betList)
	if result.Error != nil {
		return result.Error
	}
	if len(betList) == 0 {
		return nil
	}

	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}
	currentTimeEST := time.Now().In(est)

	// Only poll live ESPN UFC bout states when an open UFC bet is within 6 hours of its scheduled start
	// (avoids polling every 5 minutes for days when a fight bet is opened mid-week).
	var ufcEventsByID map[string]external.ESPN_Event
	nowUTC := time.Now().UTC()
	for _, b := range betList {
		if b.EffectiveSport() == "mma" && (b.GameStartDate == nil || b.GameStartDate.Sub(nowUTC) <= 6*time.Hour) {
			if evs, ufcErr := extService.GetESPNGames("mma"); ufcErr == nil {
				ufcEventsByID = make(map[string]external.ESPN_Event, len(evs))
				for _, ev := range evs {
					ufcEventsByID[ev.ID] = ev
				}
			}
			break
		}
	}

	for _, bet := range betList {
		shouldLock := false
		if bet.GameStartDate != nil {
			t := bet.GameStartDate.In(est)
			if currentTimeEST.After(t) {
				shouldLock = true
			}
		}

		if !shouldLock && bet.EffectiveSport() == "mma" && bet.EspnID != nil && ufcEventsByID != nil {
			if ev, ok := ufcEventsByID[*bet.EspnID]; ok {
				for _, comp := range ev.Competitions {
					if bet.ExternalSubID != nil && *bet.ExternalSubID != "" && comp.ID != *bet.ExternalSubID {
						continue
					}
					st := strings.ToLower(strings.TrimSpace(comp.Status.Type.State))
					if st == "in" || st == "post" || comp.Status.Type.Completed {
						shouldLock = true
					}
					break
				}
			}
		}

		if shouldLock {
			bet.Active = false
			db.Save(&bet)
			messageService.CloseBetMessages(s, db, bet, "📢 Bet has been CLOSED (Will Auto Resolve)")
		}
	}

	return nil
}
