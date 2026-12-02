package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/watchlistService"
	"runtime/debug"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

// CheckCustomBetAutoLocks runs every minute to lock wagering on custom bets whose optional
// auto-lock timer (GameStartDate) has expired, silently editing the Discord bet card to keep
// only the Resolve Bet button active.
func CheckCustomBetAutoLocks(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckCustomBetAutoLocks", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckCustomBetAutoLocks: %v", r)
		}
	}()

	now := time.Now().UTC()
	var expiredBets []models.Bet
	if err := db.Where(
		"paid = ? AND active = ? AND cfbd_id IS NULL AND espn_id IS NULL AND (watchlist_item_id IS NULL OR rating_over_under IS NULL) AND game_start_date IS NOT NULL AND game_start_date <= ?",
		false, true, now,
	).Find(&expiredBets).Error; err != nil {
		return fmt.Errorf("error querying expired custom bets: %w", err)
	}

	for i := range expiredBets {
		bet := expiredBets[i]
		locked, lockErr := betService.LockCustomBet(s, db, &bet, "")
		if lockErr != nil {
			log.Printf("Error auto-locking custom bet %d: %v", bet.ID, lockErr)
			continue
		}
		if locked {
			watchlistService.LogActivity(
				db,
				bet.GuildID,
				nil,
				"scheduler",
				"Auto-Lock",
				models.ActivityCategoryBet,
				"auto_lock_bet",
				bet.Description,
				"Automatically locked on schedule",
			)
		}
	}

	return nil
}
