package scheduler_jobs

import (
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/watchlistService"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func CleanupWatchlistActivity(s *discordgo.Session, db *gorm.DB) {
	log.Println("Running cleanup watchlist activity job...")

	cutoffTime := time.Now().AddDate(0, 0, -watchlistService.ActivityRetentionDays)

	result := db.Unscoped().Where("created_at < ?", cutoffTime).Delete(&models.WatchlistActivity{})
	if result.Error != nil {
		log.Printf("Error cleaning up watchlist activity: %v", result.Error)
		return
	}

	if result.RowsAffected > 0 {
		log.Printf("Cleaned up %d old watchlist activity records.", result.RowsAffected)
	}
}
