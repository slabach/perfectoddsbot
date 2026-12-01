package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/watchlistService"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

// CheckWatchlistRatingBets runs every minute to lock wagering on Movie Rating Over/Under bets
// once their required auto-close timer expires, leaving only the admin Resolve Bet button active.
func CheckWatchlistRatingBets(s *discordgo.Session, db *gorm.DB) error {
	now := time.Now().UTC()

	var expiredBets []models.Bet
	err := db.Where(
		"paid = ? AND active = ? AND watchlist_item_id IS NOT NULL AND rating_over_under IS NOT NULL AND game_start_date IS NOT NULL AND game_start_date <= ?",
		false, true, now,
	).Find(&expiredBets).Error
	if err != nil {
		return fmt.Errorf("error querying expired watchlist rating bets: %w", err)
	}

	for i := range expiredBets {
		bet := expiredBets[i]
		if closeErr := watchlistService.CloseRatingOUBetWagering(s, db, &bet); closeErr != nil {
			log.Printf("Error auto-closing wagering on Rating O/U bet %d: %v", bet.ID, closeErr)
		}
	}

	return nil
}
