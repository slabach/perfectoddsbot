package services

import (
	"fmt"
	"perfectOddsBot/services/betService"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/interactionService"
	"perfectOddsBot/services/watchlistService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type commandInfo struct {
	name        string
	description string
	isAdmin     bool
	isPremium   bool
}

func HandleSlashCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	switch i.ApplicationCommandData().Name {
	case "help":
		ShowHelp(s, i, db)
	case "my-points":
		ShowPoints(s, i, db)
	case "my-stats":
		ShowStats(s, i, db)
	case "leaderboard":
		ShowLeaderboard(s, i, db)
	case "create-bet":
		betService.CreateCustomBet(s, i, db)
	case "give-points":
		GivePoints(s, i, db)
	case "reset-points":
		ResetPoints(s, i, db)
	case "my-bets":
		betService.MyOpenBets(s, i, db)
	case "list-cfb-games":
		extService.ListCFBGames(s, i, db)
	case "create-cfb-bet":
		betService.CreateCFBBetSelector(s, i, db)
	case "list-cbb-games":
		extService.ListCBBGames(s, i, db)
	case "create-cbb-bet":
		betService.CreateCBBBetSelector(s, i, db)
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
	case "set-betting-channel":
		guildService.SetBettingChannel(s, i, db)
	case "set-points-per-message":
		guildService.SetPointsPerMessage(s, i, db)
	case "set-starting-points":
		guildService.SetStartingPoints(s, i, db)
	case "subscribe-to-team":
		interactionService.TeamSubscriptionMessage(s, i, db)
	case "create-parlay":
		betService.CreateParlaySelector(s, i, db)
	case "my-parlays":
		betService.MyParlays(s, i, db)
	case "draw-card":
		cardService.DrawCard(s, i, db)
	case "my-inventory":
		cardService.MyInventory(s, i, db)
	case "play-card":
		cardService.PlayCard(s, i, db)
	case "store":
		cardService.ShowStore(s, i, db)
	case "recap":
		cardService.ShowRecap(s, i, db)
	case "toggle-card-drawing":
		guildService.ToggleCardDrawing(s, i, db)
	case "watchlist":
		watchlistService.HandleWatchlistCommand(s, i, db)
	case "config":
		watchlistService.HandleConfigPortalLink(s, i)
	}
}

func ShowHelp(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	commands := []commandInfo{
		{"help", "Show this help message with all available commands", false, false},
		{"my-points", "Show your current points", false, false},
		{"my-stats", "Show your betting statistics", false, false},
		{"leaderboard", "Show the top users by points", false, false},
		{"my-bets", "Show your current open, active bets", false, false},
		{"my-parlays", "Show your active parlays", false, false},
		{"create-parlay", "Create a parlay by combining multiple open bets", false, false},
		{"draw-card", "Draw a random card from the deck (Costs X points, adds to pool)", false, false},
		{"store", "Purchase specific cards directly from the store", false, false},
		{"my-inventory", "View the cards currently in your hand", false, false},
		{"play-card", "Play a card from your inventory", false, false},
		{"recap", "View your card play history (last X days)", false, false},
		{"create-bet", "Create a custom bet (admin-only by default; configurable in web portal)", false, false},
		{"give-points", "Give points to a user", true, false},
		{"reset-points", "Reset all users' points to a default value", true, false},
		{"set-betting-channel", "Set the current channel as the main channel for payouts", true, false},
		{"set-points-per-message", "Set the amount of points users get per message", true, false},
		{"set-starting-points", "Set the amount of points new users start with", true, false},
		{"sports-bet", "Create an automated bet for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB", false, true},
		{"sports-lines", "List upcoming games & live lines for NFL, NBA, MLB, NHL, EPL, UFC, CFB, or CBB", false, true},
		{"list-cfb-games", "List this week's CFB games and their current lines", false, true},
		{"list-cbb-games", "List the currently open CBB games", false, true},
		{"create-cfb-bet", "Create a new College Football bet", false, true},
		{"create-cbb-bet", "Create a new College Basketball bet", false, true},
		{"subscribe-to-team", "Manage auto-bet team & UFC Main Event subscriptions (up to 2 teams/sport)", true, true},
		{"toggle-card-drawing", "Toggle card drawing on/off for this server", true, false},
		{"watchlist", "Manage server and cross-server personal movie/TV watchlists", false, false},
	}

	var fields []*discordgo.MessageEmbedField
	for _, cmd := range commands {
		description := cmd.description
		badges := ""
		if cmd.isAdmin {
			badges += "🛡 Admin "
		}
		if cmd.isPremium {
			badges += "★ Premium"
		}
		if badges != "" {
			description += " | " + badges
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("/%s", cmd.name),
			Value:  description,
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       "📚 Available Commands",
		Description: "Use `/config` to open the web portal, or launch **PerfectOddsBot** directly inside Discord from the **Activities (App Launcher)** button to view bets, watchlists, leaderboards, and cards. You can also browse slash commands below:",
		Fields:      fields,
		Color:       0x3498db,
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Support: admin@perfectfall.com • https://bot.perfectfall.com",
		},
	}

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		return
	}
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

	subSportChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "NFL", Value: "nfl"},
		{Name: "NBA", Value: "nba"},
		{Name: "MLB", Value: "mlb"},
		{Name: "NHL", Value: "nhl"},
		{Name: "Premier League (EPL)", Value: "epl"},
		{Name: "College (CFB & CBB)", Value: "college"},
		{Name: "UFC (Main Event Only)", Value: "mma"},
	}

	commands := []*discordgo.ApplicationCommand{
		{
			Name:        "help",
			Description: "Show all available commands and their descriptions",
		},
		{
			Name:        "sports-bet",
			Description: "★ Create an automated sports bet (NFL, NBA, MLB, NHL, EPL, UFC, CFB, CBB) (PREMIUM)",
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
			Name:        "sports-lines",
			Description: "★ List upcoming games & live lines for any supported sport (PREMIUM)",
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
			Name:        "list-cfb-games",
			Description: "★ List this weeks CFB games and their current lines (PREMIUM)",
		},
		{
			Name:        "list-cbb-games",
			Description: "★ List the currently open CBB games (PREMIUM)",
		},
		{
			Name:        "create-cfb-bet",
			Description: "★ Create a new College Football bet (PREMIUM)",
		},
		{
			Name:        "create-cbb-bet",
			Description: "★ Create a new College Basketball bet (PREMIUM)",
		},
		{
			Name:        "leaderboard",
			Description: "Show the top users by points",
		},
		{
			Name:        "create-bet",
			Description: "Create a custom bet (admin-only by default; configurable in web portal)",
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
			Name:        "give-points",
			Description: "🛡 Give points to a user - ADMIN ONLY",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "user",
					Description: "User to give points to",
					Type:        discordgo.ApplicationCommandOptionUser,
					Required:    true,
				},
				{
					Name:        "amount",
					Description: "Amount of points to give",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    true,
				},
			},
		},
		{
			Name:        "reset-points",
			Description: "🛡 Reset all users' points to a default value - ADMIN ONLY",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "amount",
					Description: "Amount to reset points to (default 1000)",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Required:    false,
				},
			},
		},
		{
			Name:        "set-betting-channel",
			Description: "🛡 Sets the current channel to the main channel for payouts to be sent to - ADMIN ONLY",
		},
		{
			Name:        "set-points-per-message",
			Description: "🛡 Sets the amount of points a user gets for each message they send in the server - ADMIN ONLY",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "points",
					Description: "Amount to reset points to (default 0.5)",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
				},
			},
		},
		{
			Name:        "my-points",
			Description: "Show your current points",
		},
		{
			Name:        "my-stats",
			Description: "Show your betting statistics",
		},
		{
			Name:        "my-bets",
			Description: "Show your current open, active bets",
		},
		{
			Name:        "subscribe-to-team",
			Description: "★ Manage auto-bet team & UFC Main Event subscriptions (max 2 teams/sport) (PREMIUM)",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "sport",
					Description: "Sport to subscribe to (omit to manage current subscriptions)",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    false,
					Choices:     subSportChoices,
				},
			},
		},
		{
			Name:        "create-parlay",
			Description: "Create a parlay by combining multiple open bets",
		},
		{
			Name:        "my-parlays",
			Description: "Show your active parlays",
		},
		{
			Name:        "draw-card",
			Description: "Draw a random card from the deck (cost increases per draw, adds to pool)",
		},
		{
			Name:        "my-inventory",
			Description: "View the cards currently in your hand",
		},
		{
			Name:        "play-card",
			Description: "Play a card from your inventory",
		},
		{
			Name:        "store",
			Description: "Purchase specific cards directly from the store",
		},
		{
			Name:        "recap",
			Description: "View your card play history",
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
			Name:        "toggle-card-drawing",
			Description: "🛡 Toggle card drawing on/off for this server - ADMIN ONLY",
		},
		{
			Name:        "config",
			Description: "⚙️ Open the PerfectOddsBot web portal to manage server settings, watchlists, and bets",
		},
		buildWatchlistApplicationCommand(),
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
