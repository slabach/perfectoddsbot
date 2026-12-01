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

// CheckWatchlistSpins runs every minute to execute due scheduled server wheel spins.
func CheckWatchlistSpins(s *discordgo.Session, db *gorm.DB) error {
	now := time.Now().UTC()

	var dueLists []models.WatchlistList
	err := db.Where("is_personal = ? AND schedule_type <> ? AND next_spin_at IS NOT NULL AND next_spin_at <= ?",
		false, models.ScheduleTypeNone, now).Find(&dueLists).Error
	if err != nil {
		return fmt.Errorf("error querying due watchlist spins: %w", err)
	}

	for i := range dueLists {
		list := dueLists[i]

		var guild models.Guild
		if gErr := db.Where("guild_id = ?", list.GuildID).First(&guild).Error; gErr != nil {
			log.Printf("Skipping scheduled spin for list %d (guild %s not found): %v", list.ID, list.GuildID, gErr)
			advanceListNextSpin(db, &list, now)
			continue
		}
		if !guild.WatchlistExpansion {
			advanceListNextSpin(db, &list, now)
			continue
		}

		channelID := list.ChannelID
		if channelID == "" {
			channelID = guild.WatchlistChannelID
		}
		if channelID == "" {
			channelID = guild.BetChannelID
		}

		var unwatchedCount int64
		db.Model(&models.WatchlistItem{}).
			Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).
			Count(&unwatchedCount)

		if unwatchedCount == 0 {
			advanceListNextSpin(db, &list, now)
			if s != nil && channelID != "" {
				nextInfo := ""
				if list.NextSpinAt != nil {
					nextInfo = fmt.Sprintf(" Next spin is scheduled for <t:%d:F>.", list.NextSpinAt.Unix())
				}
				_, _ = s.ChannelMessageSend(channelID,
					fmt.Sprintf("🎡 Scheduled wheel spin for **%s** skipped — there are no unwatched entries queued! Add picks with `/watchlist add`.%s", list.Name, nextInfo))
			}
			continue
		}

		// Advance next_spin_at immediately before spinning asynchronously to prevent double-firing on the next minute tick.
		advanceListNextSpin(db, &list, now)

		go func(l models.WatchlistList, ch string) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("Recovered panic in scheduled spin for list %d: %v", l.ID, r)
				}
			}()
			if _, spinErr := watchlistService.ExecuteWheelSpin(s, db, &l, ch, "scheduler", "Scheduled Spin", true); spinErr != nil {
				log.Printf("Error executing scheduled spin for list %d: %v", l.ID, spinErr)
			}
		}(list, channelID)
	}

	return nil
}

func advanceListNextSpin(db *gorm.DB, list *models.WatchlistList, now time.Time) {
	next, err := watchlistService.ComputeNextSpinAt(list.ScheduleType, list.ScheduleDay, list.ScheduleHour, list.ScheduleTimezone, now)
	if err != nil {
		log.Printf("Error computing next spin for list %d (clearing next_spin_at to avoid retry loop): %v", list.ID, err)
		list.NextSpinAt = nil
		db.Model(&models.WatchlistList{}).Where("id = ?", list.ID).Update("next_spin_at", nil)
		return
	}
	list.NextSpinAt = next
	db.Model(&models.WatchlistList{}).Where("id = ?", list.ID).Update("next_spin_at", next)
}
