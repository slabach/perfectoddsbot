package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

const devSeedTag = "[DEV]"

func floatPtr(v float64) *float64 { return &v }
func strPtr(s string) *string     { return &s }
func boolPtr(b bool) *bool        { return &b }
func uintPtr(u uint) *uint        { return &u }

func main() {
	guildFlag := flag.String("guild", "", "Target guild_id (defaults to first guild in local DB)")
	userFlag := flag.String("user", "", "Target user discord_id (defaults to BOT_ADMIN_DISCORD_ID or first user in guild)")
	topUpFlag := flag.Float64("top-up", 5000, "Ensure target user has at least this many points (0 to skip)")
	cleanFlag := flag.Bool("clean", false, "Remove all previously seeded [DEV] bets, entries, parlays, and integrity alerts")
	alertsOnlyFlag := flag.Bool("alerts-only", false, "Only re-seed sample [DEV] bet integrity alerts without touching existing bets")
	flag.Parse()

	_ = godotenv.Load()

	env := strings.TrimSpace(os.Getenv("ENV"))
	mysqlURL := strings.TrimSpace(os.Getenv("MYSQL_URL"))
	if !strings.EqualFold(env, "dev") {
		log.Fatalf("REFUSING TO RUN: ENV=%q (must be \"dev\")", env)
	}
	if !strings.Contains(mysqlURL, "localhost") && !strings.Contains(mysqlURL, "127.0.0.1") {
		log.Fatalf("REFUSING TO RUN: MYSQL_URL does not target localhost/127.0.0.1")
	}

	dsn := mysqlURL + "?charset=utf8mb4&collation=utf8mb4_unicode_ci&parseTime=True&loc=Local&timeout=5s"
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to local MySQL: %v", err)
	}

	var guild models.Guild
	if *guildFlag != "" {
		if err := db.Where("guild_id = ?", *guildFlag).First(&guild).Error; err != nil {
			log.Fatalf("Guild %q not found in local DB: %v", *guildFlag, err)
		}
	} else {
		if err := db.Order("id ASC").First(&guild).Error; err != nil {
			log.Fatalf("No guilds found in local DB: %v", err)
		}
	}
	fmt.Printf("Target guild: %s (%s)\n", guild.GuildName, guild.GuildID)

	if err := db.AutoMigrate(&models.BetIntegrityAlert{}); err != nil {
		log.Fatalf("Failed ensuring bet_integrity_alerts table exists: %v", err)
	}

	if *alertsOnlyFlag {
		if err := cleanSeededAlerts(db, guild.GuildID); err != nil {
			log.Fatalf("Failed cleaning previous seeded integrity alerts: %v", err)
		}
		targetDiscordID := strings.TrimSpace(*userFlag)
		if targetDiscordID == "" {
			targetDiscordID = strings.TrimSpace(os.Getenv("BOT_ADMIN_DISCORD_ID"))
		}
		count := seedSampleIntegrityAlerts(db, guild.GuildID, targetDiscordID)
		fmt.Printf("Seeded %d sample [DEV] bet integrity alerts in %s (3 open, 1 dismissed).\n", count, guild.GuildName)
		return
	}

	if err := cleanSeededData(db, guild.GuildID); err != nil {
		log.Fatalf("Failed cleaning previous seeded data: %v", err)
	}
	if *cleanFlag {
		fmt.Println("Cleaned all [DEV] seeded bets, wagers, parlays, and integrity alerts.")
		return
	}

	// Resolve target user for sample tickets
	targetDiscordID := strings.TrimSpace(*userFlag)
	if targetDiscordID == "" {
		targetDiscordID = strings.TrimSpace(os.Getenv("BOT_ADMIN_DISCORD_ID"))
	}
	var user models.User
	if targetDiscordID != "" {
		if err := db.Where("guild_id = ? AND discord_id = ?", guild.GuildID, targetDiscordID).First(&user).Error; err != nil {
			// Create local test user if missing
			user = models.User{
				DiscordID: targetDiscordID,
				GuildID:   guild.GuildID,
				Points:    *topUpFlag,
				Username:  strPtr("DevTester"),
			}
			if err := db.Create(&user).Error; err != nil {
				log.Fatalf("Failed creating local test user: %v", err)
			}
		}
	} else if err := db.Where("guild_id = ?", guild.GuildID).Order("id ASC").First(&user).Error; err != nil {
		log.Fatalf("No users found in guild %s; pass --user <discord_id>", guild.GuildID)
	}

	if *topUpFlag > 0 && user.Points < *topUpFlag {
		user.Points = *topUpFlag
		if err := db.Save(&user).Error; err != nil {
			log.Fatalf("Failed topping up user points: %v", err)
		}
		fmt.Printf("Topped up user %s to %.1f pts\n", user.DiscordID, user.Points)
	}

	now := time.Now().UTC()
	openTemplates := []models.Bet{
		// 12 CFB bets (Spreads & Moneylines)
		{Description: "Ohio State @ Michigan — Spread " + devSeedTag, Option1: "Ohio State -6.5", Option2: "Michigan +6.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-6.5), CfbdID: strPtr("dev-cfb-1"), GameStartDate: timePtr(now.Add(26 * time.Hour)), BetsOption1: 7, BetsOption2: 5},
		{Description: "Ohio State @ Michigan — Moneyline " + devSeedTag, Option1: "Ohio State ML", Option2: "Michigan ML", Odds1: -245, Odds2: 200, CfbdID: strPtr("dev-cfb-1-ml"), GameStartDate: timePtr(now.Add(26 * time.Hour)), BetsOption1: 4, BetsOption2: 6},
		{Description: "Alabama @ Georgia — Spread " + devSeedTag, Option1: "Georgia -3.5", Option2: "Alabama +3.5", Odds1: -115, Odds2: -105, Spread: floatPtr(-3.5), CfbdID: strPtr("dev-cfb-2"), GameStartDate: timePtr(now.Add(30 * time.Hour)), BetsOption1: 9, BetsOption2: 8},
		{Description: "Texas @ Oklahoma — Spread " + devSeedTag, Option1: "Texas -7.5", Option2: "Oklahoma +7.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-7.5), CfbdID: strPtr("dev-cfb-3"), GameStartDate: timePtr(now.Add(32 * time.Hour)), BetsOption1: 6, BetsOption2: 4},
		{Description: "Oregon @ Penn State — Moneyline " + devSeedTag, Option1: "Penn State ML", Option2: "Oregon ML", Odds1: -135, Odds2: 115, CfbdID: strPtr("dev-cfb-4"), GameStartDate: timePtr(now.Add(36 * time.Hour)), BetsOption1: 5, BetsOption2: 7},
		{Description: "Notre Dame @ USC — Spread " + devSeedTag, Option1: "Notre Dame -4.5", Option2: "USC +4.5", Odds1: -108, Odds2: -112, Spread: floatPtr(-4.5), CfbdID: strPtr("dev-cfb-5"), GameStartDate: timePtr(now.Add(40 * time.Hour)), BetsOption1: 3, BetsOption2: 2},
		{Description: "LSU @ Ole Miss — Spread " + devSeedTag, Option1: "Ole Miss -2.5", Option2: "LSU +2.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-2.5), CfbdID: strPtr("dev-cfb-6"), GameStartDate: timePtr(now.Add(42 * time.Hour)), BetsOption1: 4, BetsOption2: 5},
		{Description: "Clemson @ Florida State — Moneyline " + devSeedTag, Option1: "Clemson ML", Option2: "Florida State ML", Odds1: -180, Odds2: 150, CfbdID: strPtr("dev-cfb-7"), GameStartDate: timePtr(now.Add(44 * time.Hour)), BetsOption1: 6, BetsOption2: 3},
		{Description: "Tennessee @ Florida — Spread " + devSeedTag, Option1: "Tennessee -5.5", Option2: "Florida +5.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-5.5), CfbdID: strPtr("dev-cfb-8"), GameStartDate: timePtr(now.Add(46 * time.Hour)), BetsOption1: 2, BetsOption2: 4},
		{Description: "Miami @ Virginia Tech — Spread " + devSeedTag, Option1: "Miami -9.5", Option2: "Virginia Tech +9.5", Odds1: -112, Odds2: -108, Spread: floatPtr(-9.5), CfbdID: strPtr("dev-cfb-9"), GameStartDate: timePtr(now.Add(48 * time.Hour)), BetsOption1: 5, BetsOption2: 1},
		{Description: "Utah @ BYU — Moneyline " + devSeedTag, Option1: "BYU ML", Option2: "Utah ML", Odds1: 125, Odds2: -145, CfbdID: strPtr("dev-cfb-10"), GameStartDate: timePtr(now.Add(50 * time.Hour)), BetsOption1: 8, BetsOption2: 6},
		{Description: "Boise State @ UNLV — Spread " + devSeedTag, Option1: "Boise State -8.5", Option2: "UNLV +8.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-8.5), CfbdID: strPtr("dev-cfb-11"), GameStartDate: timePtr(now.Add(52 * time.Hour)), BetsOption1: 4, BetsOption2: 2},

		// 12 CBB bets (Spreads & Moneylines)
		{Description: "Duke @ North Carolina — Spread " + devSeedTag, Option1: "Duke -3.5", Option2: "North Carolina +3.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-3.5), EspnID: strPtr("dev-cbb-1"), GameStartDate: timePtr(now.Add(18 * time.Hour)), BetsOption1: 10, BetsOption2: 9},
		{Description: "Duke @ North Carolina — Moneyline " + devSeedTag, Option1: "Duke ML", Option2: "North Carolina ML", Odds1: -165, Odds2: 140, EspnID: strPtr("dev-cbb-1-ml"), GameStartDate: timePtr(now.Add(18 * time.Hour)), BetsOption1: 6, BetsOption2: 5},
		{Description: "Kansas @ Houston — Spread " + devSeedTag, Option1: "Houston -4.5", Option2: "Kansas +4.5", Odds1: -112, Odds2: -108, Spread: floatPtr(-4.5), EspnID: strPtr("dev-cbb-2"), GameStartDate: timePtr(now.Add(20 * time.Hour)), BetsOption1: 5, BetsOption2: 7},
		{Description: "UConn @ Marquette — Moneyline " + devSeedTag, Option1: "UConn ML", Option2: "Marquette ML", Odds1: -130, Odds2: 110, EspnID: strPtr("dev-cbb-3"), GameStartDate: timePtr(now.Add(22 * time.Hour)), BetsOption1: 4, BetsOption2: 3},
		{Description: "Purdue @ Michigan State — Spread " + devSeedTag, Option1: "Purdue -2.5", Option2: "Michigan State +2.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-2.5), EspnID: strPtr("dev-cbb-4"), GameStartDate: timePtr(now.Add(24 * time.Hour)), BetsOption1: 3, BetsOption2: 5},
		{Description: "Gonzaga @ Arizona — Moneyline " + devSeedTag, Option1: "Arizona ML", Option2: "Gonzaga ML", Odds1: -120, Odds2: 100, EspnID: strPtr("dev-cbb-5"), GameStartDate: timePtr(now.Add(28 * time.Hour)), BetsOption1: 4, BetsOption2: 4},
		{Description: "Kentucky @ Auburn — Spread " + devSeedTag, Option1: "Auburn -6.5", Option2: "Kentucky +6.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-6.5), EspnID: strPtr("dev-cbb-6"), GameStartDate: timePtr(now.Add(30 * time.Hour)), BetsOption1: 7, BetsOption2: 4},
		{Description: "Iowa State @ Baylor — Spread " + devSeedTag, Option1: "Iowa State -1.5", Option2: "Baylor +1.5", Odds1: -105, Odds2: -115, Spread: floatPtr(-1.5), EspnID: strPtr("dev-cbb-7"), GameStartDate: timePtr(now.Add(34 * time.Hour)), BetsOption1: 2, BetsOption2: 3},
		{Description: "Tennessee @ Alabama (CBB) — Moneyline " + devSeedTag, Option1: "Alabama ML", Option2: "Tennessee ML", Odds1: -140, Odds2: 120, EspnID: strPtr("dev-cbb-8"), GameStartDate: timePtr(now.Add(38 * time.Hour)), BetsOption1: 5, BetsOption2: 6},
		{Description: "Illinois @ Wisconsin — Spread " + devSeedTag, Option1: "Wisconsin -3.5", Option2: "Illinois +3.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-3.5), EspnID: strPtr("dev-cbb-9"), GameStartDate: timePtr(now.Add(40 * time.Hour)), BetsOption1: 3, BetsOption2: 3},
		{Description: "Creighton @ Villanova — Moneyline " + devSeedTag, Option1: "Creighton ML", Option2: "Villanova ML", Odds1: -210, Odds2: 175, EspnID: strPtr("dev-cbb-10"), GameStartDate: timePtr(now.Add(42 * time.Hour)), BetsOption1: 2, BetsOption2: 4},
		{Description: "St. John's @ Xavier — Spread " + devSeedTag, Option1: "St. John's -5.5", Option2: "Xavier +5.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-5.5), EspnID: strPtr("dev-cbb-11"), GameStartDate: timePtr(now.Add(44 * time.Hour)), BetsOption1: 4, BetsOption2: 1},

		// 4 Movie Rating O/U bets
		{Description: "Server Avg Rating for Dune: Part Two — Over or Under 8.5? " + devSeedTag, Option1: "Over 8.5", Option2: "Under 8.5", Odds1: -115, Odds2: -105, WatchlistItemID: uintPtr(999001), RatingOverUnder: floatPtr(8.5), GameStartDate: timePtr(now.Add(72 * time.Hour)), BetsOption1: 6, BetsOption2: 4},
		{Description: "Server Avg Rating for Interstellar — Over or Under 8.7? " + devSeedTag, Option1: "Over 8.7", Option2: "Under 8.7", Odds1: 105, Odds2: -125, WatchlistItemID: uintPtr(999002), RatingOverUnder: floatPtr(8.7), GameStartDate: timePtr(now.Add(72 * time.Hour)), BetsOption1: 5, BetsOption2: 3},
		{Description: "Server Avg Rating for Whiplash — Over or Under 8.4? " + devSeedTag, Option1: "Over 8.4", Option2: "Under 8.4", Odds1: -110, Odds2: -110, WatchlistItemID: uintPtr(999003), RatingOverUnder: floatPtr(8.4), GameStartDate: timePtr(now.Add(96 * time.Hour)), BetsOption1: 3, BetsOption2: 2},
		{Description: "Server Avg Rating for The Substance — Over or Under 7.4? " + devSeedTag, Option1: "Over 7.4", Option2: "Under 7.4", Odds1: 120, Odds2: -140, WatchlistItemID: uintPtr(999004), RatingOverUnder: floatPtr(7.4), GameStartDate: timePtr(now.Add(96 * time.Hour)), BetsOption1: 2, BetsOption2: 5},

		// 8 Custom server bets (including varied underdog odds + emojis)
		{Description: "Friday Night Trivia — Does Team Alpha win back-to-back? " + devSeedTag, Option1: "Yes (Repeat)", Option2: "No (The Field)", Odds1: 165, Odds2: -195, AdminCreated: true, BetsOption1: 4, BetsOption2: 8},
		{Description: "Mario Kart Grand Prix — Winner of Cup 1 " + devSeedTag, Option1: "Host Wins", Option2: "Anyone Else", Odds1: 240, Odds2: -290, AdminCreated: true, BetsOption1: 3, BetsOption2: 7},
		{Description: "Next Patch Drop — Before Friday 5PM ET? " + devSeedTag, Option1: "Before 5PM", Option2: "After 5PM", Odds1: -130, Odds2: 110, AdminCreated: true, BetsOption1: 5, BetsOption2: 4},
		{Description: "🏆 Weekend Fantasy League — Highest Single-Game Scorer Over 145.5 pts? " + devSeedTag, Option1: "Over 145.5", Option2: "Under 145.5", Odds1: -110, Odds2: -110, AdminCreated: true, BetsOption1: 3, BetsOption2: 2},
		{Description: "Discord Voice Call — Over/Under 8.5 People Peak Tonight " + devSeedTag, Option1: "Over 8.5", Option2: "Under 8.5", Odds1: 135, Odds2: -155, AdminCreated: true, BetsOption1: 2, BetsOption2: 3},
		{Description: "Rocket League Bo5 — Sweep (3-0) Either Way? " + devSeedTag, Option1: "Yes (3-0 Sweep)", Option2: "No (4+ Games)", Odds1: 190, Odds2: -230, AdminCreated: true, BetsOption1: 3, BetsOption2: 5},
		{Description: "First to Pull a Mythic Card This Week " + devSeedTag, Option1: "Before Sunday", Option2: "No Mythic Pulled", Odds1: 310, Odds2: -380, AdminCreated: true, BetsOption1: 6, BetsOption2: 2},
		{Description: "Sunday Watch Party — Exact Start Delay Over/Under 12.5 mins " + devSeedTag, Option1: "Over 12.5 mins", Option2: "Under 12.5 mins", Odds1: -145, Odds2: 125, AdminCreated: true, BetsOption1: 7, BetsOption2: 2},
	}

	createdOpen := make([]models.Bet, 0, len(openTemplates))
	for idx, tpl := range openTemplates {
		tpl.GuildID = guild.GuildID
		tpl.ChannelID = guild.BetChannelID
		tpl.Active = true
		tpl.Paid = false
		// Stagger created_at slightly so ordering is deterministic
		tpl.CreatedAt = now.Add(-time.Duration(len(openTemplates)-idx) * time.Minute)
		if err := db.Create(&tpl).Error; err != nil {
			log.Fatalf("Failed creating open seed bet %d: %v", idx+1, err)
		}
		createdOpen = append(createdOpen, tpl)
	}

	// Create 3 settled dummy bets for sample historical / partial parlays & straight bets
	settledTemplates := []models.Bet{
		{Description: "Penn State @ Wisconsin — Spread " + devSeedTag, Option1: "Penn State -6.5", Option2: "Wisconsin +6.5", Odds1: -110, Odds2: -110, Spread: floatPtr(-6.5), CfbdID: strPtr("dev-cfb-settled-1"), Active: false, Paid: true, GuildID: guild.GuildID, ChannelID: guild.BetChannelID, BetsOption1: 5, BetsOption2: 3},
		{Description: "North Carolina @ Virginia — Moneyline " + devSeedTag, Option1: "North Carolina ML", Option2: "Virginia ML", Odds1: -150, Odds2: 130, EspnID: strPtr("dev-cbb-settled-2"), Active: false, Paid: true, GuildID: guild.GuildID, ChannelID: guild.BetChannelID, BetsOption1: 4, BetsOption2: 4},
		{Description: "Last Week Trivia — Lightning Round Bonus Hit? " + devSeedTag, Option1: "Yes", Option2: "No", Odds1: 145, Odds2: -170, AdminCreated: true, Active: false, Paid: true, GuildID: guild.GuildID, ChannelID: guild.BetChannelID, BetsOption1: 3, BetsOption2: 6},
	}
	createdSettled := make([]models.Bet, 0, len(settledTemplates))
	for _, tpl := range settledTemplates {
		if err := db.Create(&tpl).Error; err != nil {
			log.Fatalf("Failed creating settled seed bet: %v", err)
		}
		createdSettled = append(createdSettled, tpl)
	}

	// Sample straight wagers (2 open, 1 settled)
	straightSamples := []models.BetEntry{
		{UserID: user.ID, BetID: createdOpen[0].ID, Option: 1, Amount: 100, Spread: createdOpen[0].Spread},
		{UserID: user.ID, BetID: createdOpen[12].ID, Option: 2, Amount: 75, Spread: createdOpen[12].Spread},
		{UserID: user.ID, BetID: createdSettled[0].ID, Option: 1, Amount: 50, Spread: createdSettled[0].Spread},
	}
	for _, entry := range straightSamples {
		if err := db.Create(&entry).Error; err != nil {
			log.Fatalf("Failed creating sample straight entry: %v", err)
		}
	}

	// Sample Parlay 1: Pending 3-leg parlay (all open)
	createSampleParlay(db, guild.GuildID, user.ID, 100, "pending", []sampleLeg{
		{bet: createdOpen[0], opt: 1},
		{bet: createdOpen[4], opt: 2},
		{bet: createdOpen[13], opt: 2},
	})

	// Sample Parlay 2: Partial (in-progress) 3-leg parlay (1 leg won, 2 pending)
	createSampleParlay(db, guild.GuildID, user.ID, 150, "partial", []sampleLeg{
		{bet: createdSettled[0], opt: 1, resolved: true, won: boolPtr(true)},
		{bet: createdOpen[2], opt: 1},
		{bet: createdOpen[15], opt: 2},
	})

	// Sample Parlay 3: Won 2-leg parlay (settled)
	createSampleParlay(db, guild.GuildID, user.ID, 80, "won", []sampleLeg{
		{bet: createdSettled[0], opt: 1, resolved: true, won: boolPtr(true)},
		{bet: createdSettled[1], opt: 2, resolved: true, won: boolPtr(true)},
	})

	// Sample Parlay 4: Lost 3-leg parlay (settled)
	createSampleParlay(db, guild.GuildID, user.ID, 60, "lost", []sampleLeg{
		{bet: createdSettled[0], opt: 1, resolved: true, won: boolPtr(true)},
		{bet: createdSettled[2], opt: 1, resolved: true, won: boolPtr(false)},
		{bet: createdOpen[6], opt: 1},
	})

	alertCount := seedSampleIntegrityAlerts(db, guild.GuildID, user.DiscordID)

	fmt.Printf("Seeded %d open bets, %d settled bets, 3 straight wagers, 4 sample parlays, and %d integrity alerts for user %s in %s.\n",
		len(createdOpen), len(createdSettled), alertCount, user.DiscordID, guild.GuildName)
	fmt.Println("Tip: run `go run ./cmd/seed-dev-bets --clean` anytime to remove all seeded [DEV] records.")
}

func seedSampleIntegrityAlerts(db *gorm.DB, guildID string, reviewerDiscordID string) int {
	now := time.Now().UTC()
	reviewedAt := now.Add(-3 * time.Hour)
	reviewerID := strings.TrimSpace(reviewerDiscordID)

	samples := []models.BetIntegrityAlert{
		{
			Model:               gorm.Model{CreatedAt: now.Add(-14 * time.Minute)},
			GuildID:             guildID,
			BetID:               901,
			BetDescription:      "Friday Night Trivia — Does Team Alpha win back-to-back? " + devSeedTag,
			CreatedByDiscordID:  "999000111222333001",
			CreatedByUsername:   "ShadyBookie42",
			ResolvedByDiscordID: "999000111222333001",
			ResolvedByUsername:  "ShadyBookie42",
			ResolverCreatedBet:  true,
			WinningOption:       1,
			WinningOptionName:   "Yes (Repeat)",
			StraightPayoutWon:   265,
			WinningParlayCount:  1,
			Severity:            models.IntegritySeverityHigh,
			Source:              "discord",
			Reviewed:            false,
		},
		{
			Model:               gorm.Model{CreatedAt: now.Add(-52 * time.Minute)},
			GuildID:             guildID,
			BetID:               902,
			BetDescription:      "Rocket League Bo5 — Sweep (3-0) Either Way? " + devSeedTag,
			CreatedByDiscordID:  "999000111222333002",
			CreatedByUsername:   "TurboTim",
			ResolvedByDiscordID: "999000111222333002",
			ResolvedByUsername:  "TurboTim",
			ResolverCreatedBet:  true,
			WinningOption:       1,
			WinningOptionName:   "Yes (3-0 Sweep)",
			StraightPayoutWon:   580,
			WinningParlayCount:  0,
			Severity:            models.IntegritySeverityHigh,
			Source:              "web",
			Reviewed:            false,
		},
		{
			Model:               gorm.Model{CreatedAt: now.Add(-2 * time.Hour)},
			GuildID:             guildID,
			BetID:               903,
			BetDescription:      "Next Patch Drop — Before Friday 5PM ET? " + devSeedTag,
			CreatedByDiscordID:  "999000111222333099",
			CreatedByUsername:   "CasualCarl",
			ResolvedByDiscordID: "999000111222333003",
			ResolvedByUsername:  "DesignatedBookieJen",
			ResolverCreatedBet:  false,
			WinningOption:       2,
			WinningOptionName:   "After 5PM",
			StraightPayoutWon:   0,
			WinningParlayCount:  2,
			Severity:            models.IntegritySeverityMedium,
			Source:              "discord",
			Reviewed:            false,
		},
		{
			Model:               gorm.Model{CreatedAt: now.Add(-5 * time.Hour)},
			GuildID:             guildID,
			BetID:               904,
			BetDescription:      "Last Week Trivia — Lightning Round Bonus Hit? " + devSeedTag,
			CreatedByDiscordID:  "999000111222333004",
			CreatedByUsername:   "AlreadyCheckedUser",
			ResolvedByDiscordID: "999000111222333004",
			ResolvedByUsername:  "AlreadyCheckedUser",
			ResolverCreatedBet:  true,
			WinningOption:       1,
			WinningOptionName:   "Yes",
			StraightPayoutWon:   145,
			WinningParlayCount:  0,
			Severity:            models.IntegritySeverityHigh,
			Source:              "web",
			Reviewed:            true,
			ReviewedByDiscordID: reviewerID,
			ReviewedAt:          &reviewedAt,
		},
	}

	for _, alert := range samples {
		if err := db.Create(&alert).Error; err != nil {
			log.Fatalf("Failed creating sample integrity alert: %v", err)
		}
	}
	return len(samples)
}

func cleanSeededAlerts(db *gorm.DB, guildID string) error {
	return db.Unscoped().
		Where("guild_id = ? AND bet_description LIKE ?", guildID, "%"+devSeedTag+"%").
		Delete(&models.BetIntegrityAlert{}).Error
}

type sampleLeg struct {
	bet      models.Bet
	opt      int
	resolved bool
	won      *bool
}

func createSampleParlay(db *gorm.DB, guildID string, userID uint, amount int, status string, legs []sampleLeg) {
	oddsList := make([]int, 0, len(legs))
	for _, l := range legs {
		oddsList = append(oddsList, common.GetOddsFromBet(l.bet, l.opt))
	}
	p := models.Parlay{
		UserID:    userID,
		GuildID:   guildID,
		Amount:    amount,
		TotalOdds: common.CalculateParlayOddsMultiplier(oddsList),
		Status:    status,
	}
	if err := db.Create(&p).Error; err != nil {
		log.Fatalf("Failed creating sample parlay (%s): %v", status, err)
	}
	for _, l := range legs {
		entry := models.ParlayEntry{
			ParlayID:       p.ID,
			BetID:          l.bet.ID,
			SelectedOption: l.opt,
			Spread:         l.bet.Spread,
			AmericanOdds:   common.GetOddsFromBet(l.bet, l.opt),
			Resolved:       l.resolved,
			Won:            l.won,
		}
		if err := db.Create(&entry).Error; err != nil {
			log.Fatalf("Failed creating sample parlay entry: %v", err)
		}
	}
}

func timePtr(t time.Time) *time.Time { return &t }

func cleanSeededData(db *gorm.DB, guildID string) error {
	if err := cleanSeededAlerts(db, guildID); err != nil {
		return err
	}

	var seededBets []models.Bet
	if err := db.Unscoped().
		Where("guild_id = ? AND description LIKE ?", guildID, "%"+devSeedTag+"%").
		Find(&seededBets).Error; err != nil {
		return err
	}
	if len(seededBets) == 0 {
		return nil
	}

	betIDs := make([]uint, 0, len(seededBets))
	for _, b := range seededBets {
		betIDs = append(betIDs, b.ID)
	}

	var parlayIDs []uint
	if err := db.Unscoped().Model(&models.ParlayEntry{}).
		Where("bet_id IN ?", betIDs).
		Distinct("parlay_id").
		Pluck("parlay_id", &parlayIDs).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if len(parlayIDs) > 0 {
			if err := tx.Unscoped().Where("parlay_id IN ?", parlayIDs).Delete(&models.ParlayEntry{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("id IN ?", parlayIDs).Delete(&models.Parlay{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Unscoped().Where("bet_id IN ?", betIDs).Delete(&models.BetEntry{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Where("id IN ?", betIDs).Delete(&models.Bet{}).Error
	})
}
