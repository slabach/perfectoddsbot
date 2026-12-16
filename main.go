package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"perfectOddsBot/api"
	"perfectOddsBot/models"
	"perfectOddsBot/scheduler"
	"perfectOddsBot/services"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/bracketService"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/interactionService"
	"perfectOddsBot/services/messageService"
	"perfectOddsBot/services/watchlistService"
	"runtime/debug"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/joho/godotenv"
	_ "github.com/microsoft/go-mssqldb"
	"github.com/xo/dburl"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

var db *gorm.DB
var err error
var discordToken string

func init() {
	if err := godotenv.Load(); err != nil {
		log.Print("No .env file found")
	}
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered from panic:", r)
			debug.PrintStack()
		}
	}()

	for {
		runApp()
		log.Println("Restarting application after a crash...")
		time.Sleep(60 * time.Second) // Wait for a bit before restarting
	}
}

func runApp() {
	getEnv, ok := os.LookupEnv("ENV")
	if !ok {
		fmt.Println("ENV not found")
		return
	}

	if getEnv == "production" {
		mysqlURL, ok := os.LookupEnv("MYSQL_URL")
		if !ok {
			fmt.Println("MYSQL_URL not found")
			return
		}

		u, err := dburl.Parse(mysqlURL + "?charset=utf8mb4&collation=utf8mb4_0900_ai_ci&parseTime=True&loc=Local&timeout=5s&readTimeout=15s&writeTimeout=15s")
		if err != nil {
			fmt.Println(err)
			return
		}

		db, err = gorm.Open(mysql.Open(u.DSN), &gorm.Config{TranslateError: true})
		if err != nil {
			fmt.Println(err)
			return
		}
	} else {
		connString := os.Getenv("MYSQL_URL")

		db, err = gorm.Open(mysql.Open(connString+"?charset=utf8mb4&collation=utf8mb4_unicode_ci&parseTime=True&loc=Local&timeout=5s&readTimeout=15s&writeTimeout=15s"), &gorm.Config{TranslateError: true})
		if err != nil {
			log.Fatalln(err)
			return
		}
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalln(err)
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetConnMaxLifetime(3 * time.Minute)
	sqlDB.SetConnMaxIdleTime(1 * time.Minute)

	// Close the database connection when the main function finishes
	defer func(sqlDB *sql.DB) {
		if err := sqlDB.Close(); err != nil {
			log.Fatalln(err)
		}
	}(sqlDB)

	if err = db.AutoMigrate(&models.Migration{}); err != nil {
		log.Fatalf("Error migrating migrations table: %v", err)
	}

	if err = services.RunDuplicateGuildCleanupMigration(db); err != nil {
		log.Fatalf("Error running duplicate guild cleanup migration: %v", err)
	}

	err = db.AutoMigrate(
		&models.Migration{}, &models.Guild{}, &models.GuildSportSubscription{}, &models.User{},
		&models.CardRarity{}, &models.Card{}, &models.CardOption{},
		&models.Bet{}, &models.BetOption{}, &models.BetEntry{}, &models.BetMessage{}, &models.BetIntegrityAlert{},
		&models.Parlay{}, &models.ParlayEntry{}, &models.UserInventory{},
		&models.ErrorLog{}, &models.CardPlayHistory{}, &models.CardDrawHistory{}, &models.BroadcastLog{}, &models.ContactMessage{}, &models.ContactReply{}, &models.ContactAttachment{},
		&models.PortalUserDaily{}, &models.PortalHourlyStat{}, &models.PortalFeatureDaily{},
		&models.WatchlistList{}, &models.WatchlistItem{},
		&models.WatchlistTag{}, &models.WatchlistItemTag{},
		&models.WatchlistRating{},
		&models.WatchlistPoll{}, &models.WatchlistPollOption{}, &models.WatchlistPollVote{},
		&models.WatchlistSpinPool{}, &models.WatchlistSpinWager{},
		&models.WatchlistSpinBoost{},
		&models.WatchlistMilestone{}, &models.WatchlistMilestoneProgress{}, &models.WatchlistReadingProgress{},
		&models.WatchlistActivity{},
		&models.PointsCompetition{},
		&models.GuildStoreItem{}, &models.StorePurchase{}, &models.UserStoreItem{},
		&models.DuelChallenge{},
		&models.Bracket{}, &models.BracketEntrant{}, &models.BracketMatch{}, &models.BracketVote{}, &models.BracketChallengeEntry{},
		&models.SportsBracketTemplate{},
		&models.UserWeeklyQuest{},
		&models.CardMarketListing{}, &models.GuildCustomCard{},
	)
	if err != nil {
		log.Fatalf("Error migrating database: %v", err)
	}

	err = services.RunUserInventoryTimesAppliedBackfill(db)
	if err != nil {
		log.Fatalf("Error running user inventory times_applied backfill: %v", err)
	}

	err = services.RunVampireDevilExpiresAtBackfill(db)
	if err != nil {
		log.Fatalf("Error running Vampire/Devil expires_at backfill: %v", err)
	}

	err = services.RunHomeFieldAdvantageExpiresAtBackfill(db)
	if err != nil {
		log.Fatalf("Error running Home Field Advantage expires_at backfill: %v", err)
	}

	err = services.RunUserInventoryCardCodeBackfill(db)
	if err != nil {
		log.Fatalf("Error running user inventory card code backfill: %v", err)
	}

	err = services.RunBetSportBackfill(db)
	if err != nil {
		log.Fatalf("Error running bet sport backfill: %v", err)
	}

	err = services.RunSportSubscriptionsBackfill(db)
	if err != nil {
		log.Fatalf("Error running sport subscriptions backfill: %v", err)
	}

	err = services.RunManualPremiumOverrideBackfill(db)
	if err != nil {
		log.Fatalf("Error running manual premium override backfill: %v", err)
	}

	err = services.RunWelcomeSentAtBackfill(db)
	if err != nil {
		log.Fatalf("Error running welcome_sent_at backfill: %v", err)
	}

	err = services.RunWatchlistMovieOnlyDefaultBackfill(db)
	if err != nil {
		log.Fatalf("Error running watchlist movie-only default backfill: %v", err)
	}

	err = services.RunContactTicketBackfill(db)
	if err != nil {
		log.Fatalf("Error running contact ticket backfill: %v", err)
	}

	token := os.Getenv("DISCORD_BOT_TOKEN")
	if token == "" {
		log.Fatalf("DISCORD_BOT_TOKEN not set in environment variables")
	}

	dg, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatalf("Error creating Discord session: %v", err)
	}

	dg.AddHandler(interactionCreate)
	dg.AddHandler(messageCreate)
	dg.AddHandler(messageReactionAdd)
	dg.AddHandler(func(s *discordgo.Session, e *discordgo.EntitlementCreate) {
		guildService.HandleEntitlementCreate(s, db, e)
	})
	dg.AddHandler(func(s *discordgo.Session, e *discordgo.EntitlementUpdate) {
		guildService.HandleEntitlementUpdate(s, db, e)
	})
	dg.AddHandler(func(s *discordgo.Session, e *discordgo.EntitlementDelete) {
		guildService.HandleEntitlementDelete(s, db, e)
	})
	dg.AddHandler(func(s *discordgo.Session, g *discordgo.GuildCreate) {
		go guildService.HandleGuildCreate(s, db, g)
	})
	dg.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		guildService.RecordReadyGuilds(r)
		err := s.UpdateGameStatus(0, "bot.perfectfall.com")
		if err != nil {
			return
		}
		go func() {
			if syncErr := guildService.SyncDiscordEntitlements(s, db); syncErr != nil {
				log.Printf("Startup entitlement sync error: %v", syncErr)
			}
		}()
	})

	dg.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMessages | discordgo.IntentsGuildMessageReactions

	err = dg.Open()
	if err != nil {
		log.Fatalf("Error opening Discord session: %v", err)
	}

	err = services.RunCardMigration(db)
	if err != nil {
		log.Printf("Error running card migration: %v", err)
	}

	err = services.SyncCards(db)
	if err != nil {
		log.Printf("Error syncing cards from code: %v", err)
	}

	err = cardService.LoadDeckFromDB(db)
	if err != nil {
		log.Printf("Error loading deck from database: %v", err)
	}
	defer func(dg *discordgo.Session) {
		err := dg.Close()
		if err != nil {

		}
	}(dg)

	// Start the HTTP API & web console before registering slash commands so local dev and OAuth aren't blocked by Discord command rate limits.
	api.StartServer(dg, db)

	err = services.RegisterCommands(dg)
	if err != nil {
		log.Fatalf("Error registering commands: %v", err)
	}

	scheduler.SetupCron(dg, db)

	log.Println("Bot is running. Press CTRL+C to exit.")
	select {}
}

func messageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered in messageCreate: %v", r)
		}
	}()

	if m == nil || m.Author == nil {
		return
	}

	if m.Author.Bot {
		messageService.HandleActivityLaunchCleanup(s, m.Message)
		return
	}
	if m.GuildID == "" {
		return
	}

	guildID := m.GuildID
	userID := m.Author.ID

	guild, err := guildService.GetGuildInfo(s, db, guildID, m.ChannelID)
	if err != nil {
		msg := fmt.Errorf("error getting guild info: %v", err)
		common.SendError(s, nil, msg, db)
		return
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guildID})
	if result.Error != nil {
		msg := fmt.Errorf("error fetching or creating user: %v", result.Error)
		common.SendError(s, nil, msg, db)
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
	}
	now := time.Now()
	user.LastActiveAt = &now

	username := common.GetUsernameFromUser(m.Author)
	common.UpdateUserUsername(db, &user, username)

	msgReward := guild.PointsPerMessage
	if user.DoublePointsUntil != nil && user.DoublePointsUntil.After(now) {
		msgReward *= 2
	}
	user.Points += msgReward
	db.Save(&user)

	go economyService.ObserveChatMessage(s, db, guild, m.ChannelID, userID)
	go economyService.RecordQuestEvent(db, guildID, userID, models.QuestEventChatMessage, 1)
}

func interactionCreate(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
		switch i.ApplicationCommandData().Name {
		case "create-bet":
			betService.HandleCreateBetAutocomplete(s, i)
		case "bracket":
			bracketService.HandleBracketAutocomplete(s, i, db)
		default:
			watchlistService.HandleAutocomplete(s, i, db)
		}
		return
	}

	_, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
	}

	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		services.HandleSlashCommand(s, i, db)
	case discordgo.InteractionMessageComponent:
		interactionService.HandleComponentInteraction(s, i, db)
	case discordgo.InteractionModalSubmit:
		interactionService.HandleModalSubmit(s, i, db)
	}
}

func messageReactionAdd(s *discordgo.Session, r *discordgo.MessageReactionAdd) {
	if r == nil || r.GuildID == "" {
		return
	}

	m, err := s.ChannelMessage(r.ChannelID, r.MessageID)
	if err != nil {
		errStr := err.Error()
		if strings.Contains(errStr, "invalid character") {
			log.Printf("Error fetching message for reaction (API error): %v", err)
		} else {
			log.Printf("Error fetching message for reaction: %v", err)
		}
		return
	}

	if m.Author.Bot || m.Author.ID == r.UserID {
		return
	}

	guild, err := guildService.GetGuildInfo(s, db, r.GuildID, r.ChannelID)
	if err != nil {
		log.Printf("Error getting guild info: %v", err)
		return
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: m.Author.ID, GuildID: r.GuildID})
	if result.Error != nil {
		log.Printf("Error fetching user: %v", result.Error)
		return
	}

	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
	}

	user.Points += guild.PointsPerMessage * 2

	if user.Username == nil || *user.Username != m.Author.Username {
		username := common.GetUsernameFromUser(m.Author)
		user.Username = &username
	}

	db.Save(&user)
}
