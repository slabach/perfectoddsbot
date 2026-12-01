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

// CheckWatchlistPolls runs every minute to auto-close expired watchlist polls and announce winners.
func CheckWatchlistPolls(s *discordgo.Session, db *gorm.DB) error {
	now := time.Now().UTC()

	var expiredPolls []models.WatchlistPoll
	err := db.Preload("Options").
		Where("closed = ? AND expires_at IS NOT NULL AND expires_at <= ?", false, now).
		Find(&expiredPolls).Error
	if err != nil {
		return fmt.Errorf("error querying expired watchlist polls: %w", err)
	}

	for i := range expiredPolls {
		poll := expiredPolls[i]
		if _, closeErr := watchlistService.ClosePoll(s, db, &poll, "scheduler", "Auto-Close", true); closeErr != nil {
			log.Printf("Error auto-closing poll %d: %v", poll.ID, closeErr)
		}
	}

	return nil
}
