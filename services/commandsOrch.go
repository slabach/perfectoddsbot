package services

import (
	"fmt"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/bracketService"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/competitionService"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/interactionService"
	"perfectOddsBot/services/storeService"
	"perfectOddsBot/services/watchlistService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleSlashCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	switch i.ApplicationCommandData().Name {
	case "help":
		ShowHelp(s, i, db)
	case "my-stats":
		ShowStats(s, i, db)
	case "leaderboard":
		ShowLeaderboard(s, i, db)
	case "create-bet":
		betService.CreateCustomBet(s, i, db)
	case "my-bets":
		betService.MyOpenBets(s, i, db)
	case "sports-lines":
		sport := ""
		if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
			sport = opts[0].StringValue()
		}
		extService.ListSportsGames(s, i, db, sport)
	case "sports-bet":
		sport := ""
		if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
			sport = opts[0].StringValue()
		}
		betService.CreateSportsBetSelector(s, i, db, sport)
	case "create-parlay":
		betService.CreateParlaySelector(s, i, db)
	case "draw-card":
		cardService.DrawCard(s, i, db)
	case "my-inventory":
		cardService.MyInventory(s, i, db)
	case "play-card":
		cardService.PlayCard(s, i, db)
	case "store":
		storeService.ShowStore2(s, i, db)
	case "daily":
		economyService.HandleDailyCommand(s, i, db)
	case "tip":
		economyService.HandleTipCommand(s, i, db)
	case "duel":
		economyService.HandleDuelCommand(s, i, db)
	case "quests":
		economyService.HandleQuestsCommand(s, i, db)
	case "recap":
		cardService.ShowRecap(s, i, db)
	case "watchlist":
		watchlistService.HandleWatchlistCommand(s, i, db)
	case "competition":
		competitionService.HandleCompetitionCommand(s, i, db)
	case "bracket":
		bracketService.HandleBracketCommand(s, i, db)
	case "config":
		watchlistService.HandleConfigPortalLinkWithDB(s, i, db)
	}
}

func ShowHelp(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	interactionService.ShowHelp(s, i, db)
}

func RegisterCommands(s *discordgo.Session) error {
	sportChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "NFL", Value: "nfl"},
		{Name: "NBA", Value: "nba"},
		{Name: "MLB", Value: "mlb"},
		{Name: "NHL", Value: "nhl"},
		{Name: "Premier League (EPL)", Value: "epl"},
		{Name: "UFC / MMA", Value: "mma"},
		{Name: "College Football (CFB)", Value: "cfb"},
		{Name: "College Basketball (CBB)", Value: "cbb"},
	}

	commands := []*discordgo.ApplicationCommand{
		{
			Name:                     "help",
			Description:              "Browse PerfectOddsBot commands by category",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.help.desc"),
		},
		{
			Name:                     "sports-bet",
			Description:              "★ Create an automated sports bet (NFL, NBA, MLB, NHL, EPL, UFC, CFB, CBB) (PREMIUM)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.sports_bet.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "sport",
					Description: "Sport to browse matchups for",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
					Choices:     sportChoices,
				},
			},
		},
		{
			Name:                     "sports-lines",
			Description:              "★ List upcoming games & live lines for any supported sport (PREMIUM)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.sports_lines.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "sport",
					Description: "Sport to list lines for",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
					Choices:     sportChoices,
				},
			},
		},
		{
			Name:                     "leaderboard",
			Description:              "Show the top users by points",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.leaderboard.desc"),
		},
		{
			Name:                     "create-bet",
			Description:              "Create a custom bet (admin-only by default; configurable in web portal)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.create_bet.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "description",
					Description: "Description of the bet",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
				},
				{
					Name:        "option1",
					Description: "First betting option",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
				},
				{
					Name:        "option2",
					Description: "Second betting option",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
				},
				{
					Name:        "odds1",
					Description: "Odds for option 1 (e.g., +150 or -200) // *Optional: Default -110",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    false,
				},
				{
					Name:        "odds2",
					Description: "Odds for option 2 (e.g., +150 or -200) // *Optional: Default -110",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    false,
				},
				{
					Name:         "auto-lock",
					Description:  "Optional auto-lock timer (e.g. 30m, 2h, 2d, 1w, up to 90d) — blank for manual",
					Type:         discordgo.ApplicationCommandOptionString,
					Required:     false,
					Autocomplete: true,
				},
			},
		},
		{
			Name:                     "my-stats",
			Description:              "Show your betting statistics",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.my_stats.desc"),
		},
		{
			Name:                     "my-bets",
			Description:              "Show your active open bets and parlays",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.my_bets.desc"),
		},
		{
			Name:                     "create-parlay",
			Description:              "Create a parlay by combining multiple open bets",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.create_parlay.desc"),
		},
		{
			Name:                     "draw-card",
			Description:              "Draw a random card from the deck (cost increases per draw, adds to pool)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.draw_card.desc"),
		},
		{
			Name:                     "my-inventory",
			Description:              "View your points balance, store items, and cards",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.my_inventory.desc"),
		},
		{
			Name:                     "play-card",
			Description:              "Play a card from your inventory",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.play_card.desc"),
		},
		{
			Name:                     "store",
			Description:              "Browse the Server Store (utilities, roles, vouchers & cards)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.store.desc"),
		},
		{
			Name:                     "daily",
			Description:              "Claim your daily check-in reward and build your streak",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.daily.desc"),
		},
		{
			Name:                     "tip",
			Description:              "Send points to another server member (0% tax)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.tip.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "user",
					Description: "Member to tip",
					Type:        discordgo.ApplicationCommandOptionUser,
					Required:    true,
				},
				{
					Name:        "amount",
					Description: "Amount of points to send (min 1)",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    true,
					MinValue:    float64Ptr(1),
				},
			},
		},
		{
			Name:                     "duel",
			Description:              "Challenge another member to a head-to-head wager duel (0% house rake)",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.duel.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "user",
					Description: "Member to challenge",
					Type:        discordgo.ApplicationCommandOptionUser,
					Required:    true,
				},
				{
					Name:        "amount",
					Description: "Points wagered by each player (min 10)",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    true,
					MinValue:    float64Ptr(10),
				},
				{
					Name:        "game",
					Description: "Game to play",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
					Choices: []*discordgo.ApplicationCommandOptionChoice{
						{Name: "🪙 Coin Flip", Value: "coin_flip"},
						{Name: "🎲 Dice High Roll (1–100)", Value: "dice_roll"},
						{Name: "✊✋✌️ Rock-Paper-Scissors", Value: "rps"},
					},
				},
			},
		},
		{
			Name:                     "quests",
			Description:              "View your weekly quests and claim completed rewards",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.quests.desc"),
		},
		{
			Name:                     "recap",
			Description:              "View your card play history",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.recap.desc"),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "days",
					Description: "Number of days to look back (default 1; max 3)",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    false,
				},
			},
		},
		{
			Name:                     "config",
			Description:              "⚙️ Launch the Discord App or Web Portal for server settings, points, team subscriptions & watchlists",
			DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.config.desc"),
		},
		buildWatchlistApplicationCommand(),
		buildCompetitionApplicationCommand(),
		buildBracketApplicationCommand(),
	}

	// map of commands to keep
	regCommands := make(map[string]bool)
	for _, cmd := range commands {
		regCommands[cmd.Name] = true
	}

	// Fetch all existing commands
	appID := s.State.User.ID
	existingCommands, err := s.ApplicationCommands(appID, "")
	if err != nil {
		return fmt.Errorf("cannot fetch existing commands: %v", err)
	}

	// Delete any commands that aren't in our keep list (preserve Discord's Primary Entry Point command Type == 4 for Activities).
	const primaryEntryPointCommandType = discordgo.ApplicationCommandType(4)
	for _, existingCmd := range existingCommands {
		if existingCmd.Type == primaryEntryPointCommandType {
			continue
		}
		if !regCommands[existingCmd.Name] {
			err := s.ApplicationCommandDelete(appID, "", existingCmd.ID)
			if err != nil {
				return fmt.Errorf("cannot delete '%v' command: %v", existingCmd.Name, err)
			}
		}
	}

	registeredCommands := make([]*discordgo.ApplicationCommand, len(commands))

	for i, cmd := range commands {
		rcmd, err := s.ApplicationCommandCreate(appID, "", cmd)
		if err != nil {
			return fmt.Errorf("cannot create '%v' command: %v", cmd.Name, err)
		}
		registeredCommands[i] = rcmd
	}

	return nil
}

func float64Ptr(v float64) *float64 {
	return &v
}
