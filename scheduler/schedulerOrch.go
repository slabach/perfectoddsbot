package scheduler

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/scheduler/scheduler_jobs"
	scheduled_cards "perfectOddsBot/scheduler/scheduler_jobs/scheduled_cards"

	"github.com/bwmarrin/discordgo"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

func SetupCron(s *discordgo.Session, db *gorm.DB) {
	cronService := cron.New(
		cron.WithSeconds(),
		cron.WithChain(cron.Recover(cron.DefaultLogger)),
	)

	addJob := func(spec string, fn func()) {
		if _, err := cronService.AddFunc(spec, fn); err != nil {
			fmt.Printf("Error registering cron job %q: %v\n", spec, err)
			db.Create(&models.ErrorLog{
				GuildID: "CRON ERR",
				Message: fmt.Sprintf("cron %q: %v", spec, err),
			})
		}
	}

	addJob("0 0 */1 * 8-12 *", func() {
		// Every hour, August through December
		if err := scheduler_jobs.CheckGameEnd(s, db); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 */1 * 1-5 *", func() {
		// Every hour, January through May
		if err := scheduler_jobs.CheckGameEnd(s, db); err != nil {
			fmt.Println(err)
		}
	})

	addJob("0 0 9 * 8-12 *", func() {
		// At 9am every day, August through December
		if err := scheduler_jobs.CheckCFBLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedCFBTeam(s, db); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 9 * 1-2 *", func() {
		// At 9am every day, January through February
		if err := scheduler_jobs.CheckCFBLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedCFBTeam(s, db); err != nil {
			fmt.Println(err)
		}
	})

	addJob("0 */5 * * 8-12 *", func() {
		// Every 5 minutes, August through December
		if err := scheduler_jobs.CheckGameStart(s, db); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 */5 * * 1-5 *", func() {
		// Every 5 minutes, January through May
		if err := scheduler_jobs.CheckGameStart(s, db); err != nil {
			fmt.Println(err)
		}
	})

	addJob("0 0 */1 * 10-12 *", func() {
		// Every hour, October through December
		if err := scheduler_jobs.CheckSubscribedCBBTeam(s, db); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 */1 * 1-5 *", func() {
		// Every hour, January through May
		if err := scheduler_jobs.CheckSubscribedCBBTeam(s, db); err != nil {
			fmt.Println(err)
		}
	})

	// Card expiration jobs. All card checks should be run every hour.
	addJob("0 0 */1 * * *", func() {
		if err := scheduled_cards.CheckExpiredInventory(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduled_cards.CheckLoanShark(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduled_cards.CheckLeech(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduled_cards.CheckHangedMan(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduled_cards.RefreshDeck(s, db); err != nil {
			fmt.Println(err)
		}
		scheduler_jobs.CleanupPlayHistory(s, db)
		scheduler_jobs.CleanupWatchlistActivity(s, db)
	})

	// Watchlist scheduled wheel spins, poll expirations, Rating O/U auto-close, and custom bet auto-locks (every minute)
	addJob("0 * * * * *", func() {
		if spinErr := scheduler_jobs.CheckWatchlistSpins(s, db); spinErr != nil {
			fmt.Println(spinErr)
		}
		if pollErr := scheduler_jobs.CheckWatchlistPolls(s, db); pollErr != nil {
			fmt.Println(pollErr)
		}
		if betErr := scheduler_jobs.CheckWatchlistRatingBets(s, db); betErr != nil {
			fmt.Println(betErr)
		}
		if customErr := scheduler_jobs.CheckCustomBetAutoLocks(s, db); customErr != nil {
			fmt.Println(customErr)
		}
	})

	cronService.Start()
}
