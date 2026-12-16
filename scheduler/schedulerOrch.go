package scheduler

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/scheduler/scheduler_jobs"
	scheduled_cards "perfectOddsBot/scheduler/scheduler_jobs/scheduled_cards"
	"perfectOddsBot/services/bracketService"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/competitionService"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/storeService"
	"perfectOddsBot/services/watchlistService"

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

	// Year-round auto-lock for all sports & active playoff bracket ESPN sync (every 5 minutes).
	addJob("0 */5 * * * *", func() {
		if err := scheduler_jobs.CheckGameStart(s, db); err != nil {
			fmt.Println(err)
		}
		bracketService.SyncActiveSportsBrackets(s, db)
	})

	// Year-round auto-resolution for all sports (every 30 minutes; only queries providers for sports with locked unpaid bets).
	addJob("0 */30 * * * *", func() {
		if err := scheduler_jobs.CheckGameEnd(s, db); err != nil {
			fmt.Println(err)
		}
	})

	// STRICTLY TIME-GATED PAID CFBD SCHEDULE: 9:00 AM daily, August through February ONLY.
	addJob("0 0 9 * 8-12 *", func() {
		if err := scheduler_jobs.CheckCFBLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedCFBTeam(s, db); err != nil {
			fmt.Println(err)
		}
		// NFL (ESPN free) shares the Aug-Feb daily 9 AM window.
		if err := scheduler_jobs.CheckNFLLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nfl"); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 9 * 1-2 *", func() {
		if err := scheduler_jobs.CheckCFBLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedCFBTeam(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckNFLLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nfl"); err != nil {
			fmt.Println(err)
		}
	})

	// CBB subscribed teams (ESPN free): hourly, October through May.
	addJob("0 0 */1 * 10-12 *", func() {
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "cbb"); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 */1 * 1-5 *", func() {
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "cbb"); err != nil {
			fmt.Println(err)
		}
	})

	// NBA & NHL subscribed teams (ESPN free): hourly, October through June.
	addJob("0 0 */1 * 10-12 *", func() {
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nba"); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nhl"); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 */1 * 1-6 *", func() {
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nba"); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "nhl"); err != nil {
			fmt.Println(err)
		}
	})

	// MLB subscribed teams (ESPN free): hourly, March through November.
	addJob("0 0 */1 * 3-11 *", func() {
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "mlb"); err != nil {
			fmt.Println(err)
		}
	})

	// EPL (ESPN free, August through May): daily 9 AM line/odds refresh (spread + moneyline) + 7-day subscription auto-post.
	addJob("0 0 9 * 8-12 *", func() {
		if err := scheduler_jobs.CheckEPLLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "epl"); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 9 * 1-5 *", func() {
		if err := scheduler_jobs.CheckEPLLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedESPNTeamSport(s, db, "epl"); err != nil {
			fmt.Println(err)
		}
	})

	// UFC / MMA (ESPN free, year-round): 9 AM line refresh + Main Event auto-post, and 6 PM Main Event check.
	addJob("0 0 9 * * *", func() {
		if err := scheduler_jobs.CheckUFCLines(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckSubscribedUFC(s, db); err != nil {
			fmt.Println(err)
		}
	})
	addJob("0 0 18 * * *", func() {
		if err := scheduler_jobs.CheckSubscribedUFC(s, db); err != nil {
			fmt.Println(err)
		}
	})

	// Card expiration, entitlement reconciliation, trial expiry notifications & history cleanup (every hour).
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
		if err := guildService.SyncDiscordEntitlements(s, db); err != nil {
			fmt.Println(err)
		}
		if err := scheduler_jobs.CheckExpiredTrials(s, db); err != nil {
			fmt.Println(err)
		}
		if err := storeService.ExpireTimedRoles(s, db); err != nil {
			fmt.Println(err)
		}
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
		if compErr := competitionService.CheckExpiredCompetitions(s, db); compErr != nil {
			fmt.Println(compErr)
		}
		if clubErr := watchlistService.CheckWatchlistMilestones(s, db); clubErr != nil {
			fmt.Println(clubErr)
		}
		if bracketErr := bracketService.CheckExpiredShowdownRounds(s, db); bracketErr != nil {
			fmt.Println(bracketErr)
		}
		bracketService.CheckAutoLockSportsBrackets(s, db)
		economyService.ExpireStaleChatDrops(s)
		if mktErr := cardService.ExpireStaleMarketListings(db); mktErr != nil {
			fmt.Println(mktErr)
		}
	})

	// Discover upcoming official sports postseason brackets (every 6 hours + once on startup)
	addJob("0 0 */6 * * *", func() {
		bracketService.DiscoverUpcomingSportsBrackets(s, db, true)
	})
	go bracketService.DiscoverUpcomingSportsBrackets(s, db, false)

	// Hard-delete attachment blobs on resolved support tickets older than 90 days (daily at 4:00 AM).
	addJob("0 0 4 * * *", func() {
		if err := scheduler_jobs.CleanupResolvedTicketAttachments(db); err != nil {
			fmt.Println(err)
		}
	})

	cronService.Start()
}
