package services

import "github.com/bwmarrin/discordgo"

func floatPtr(v float64) *float64 {
	return &v
}

func buildWatchlistApplicationCommand() *discordgo.ApplicationCommand {
	mediaTypeChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Movies & TV Shows", Value: "movie,tv"},
		{Name: "Movies Only", Value: "movie"},
		{Name: "TV Shows Only", Value: "tv"},
	}

	statusChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Unwatched (Queued)", Value: "unwatched"},
		{Name: "Now Watching", Value: "watching"},
		{Name: "Watched", Value: "watched"},
	}

	viewStatusChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Unwatched (Queued)", Value: "unwatched"},
		{Name: "Now Watching", Value: "watching"},
		{Name: "Watched", Value: "watched"},
		{Name: "All Statuses", Value: "all"},
	}

	viewTypeChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Movies", Value: "movie"},
		{Name: "TV Shows", Value: "tv"},
		{Name: "All Types", Value: "all"},
	}

	cadenceChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Manual Only (Off)", Value: "none"},
		{Name: "Monthly (Day 1–28)", Value: "monthly"},
		{Name: "Weekly (0=Sun .. 6=Sat)", Value: "weekly"},
	}

	return &discordgo.ApplicationCommand{
		Name:        "watchlist",
		Description: "Manage server and cross-server personal movie/TV watchlists",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "add",
				Description: "Add a movie or TV show by title search, IMDb link, or TMDB link",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "query",
						Description:  "Search by title or paste an IMDb/TMDB link",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "tags",
						Description: "Optional comma-separated tags (e.g., sci-fi, classic)",
						Required:    false,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "remove",
				Description: "Remove an item from a watchlist (your own picks, or any for admins)",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Title to remove",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "view",
				Description: "Browse and filter a server watchlist or your personal watchlist",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "status",
						Description: "Filter by watch status (default: unwatched)",
						Required:    false,
						Choices:     viewStatusChoices,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "type",
						Description: "Filter by media type",
						Required:    false,
						Choices:     viewTypeChoices,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "tag",
						Description:  "Filter by tag",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "details",
				Description: "Show full metadata, streaming providers, trailer, and reviews for a title",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Title to inspect",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "status",
				Description: "Update an item's status (Admin for server lists, owner for personal)",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Title to update",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "status",
						Description: "New status",
						Required:    true,
						Choices:     statusChoices,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "tag",
				Description: "Set or clear comma-separated tags on a watchlist item",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Title to tag",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "tags",
						Description: "Comma-separated tags (leave empty/spaces to clear)",
						Required:    true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "spin",
				Description: "🎡 Fair uniform wheel spin to pick the next title (Admin for server lists)",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Target server list or 'personal' (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "poll",
				Description: "📊 Start an interactive watchlist poll or single-title quick check - ADMIN ONLY",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Server list to pull options from (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Optional single title for a quick 👍/👎 interest check",
						Required:     false,
						Autocomplete: true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionInteger,
						Name:        "count",
						Description: "Number of random queued titles to include (2–10, default: 5)",
						Required:    false,
						MinValue:    floatPtr(2),
						MaxValue:    10,
					},
					{
						Type:        discordgo.ApplicationCommandOptionInteger,
						Name:        "duration-minutes",
						Description: "Optional auto-close duration in minutes (5–10080)",
						Required:    false,
						MinValue:    floatPtr(5),
						MaxValue:    10080,
					},
					{
						Type:        discordgo.ApplicationCommandOptionBoolean,
						Name:        "multi-vote",
						Description: "Allow members to vote for multiple options (default: false)",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "title",
						Description: "Optional custom poll title",
						Required:    false,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "rate",
				Description: "⭐ Rate a title (1.0–10.0) and leave an optional mini-review",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "item",
						Description:  "Title to rate",
						Required:     true,
						Autocomplete: true,
					},
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Server list (defaults to server default list)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "stats",
				Description: "🏆 View highest-rated titles, best curators, harshest critics, and top raters",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:         discordgo.ApplicationCommandOptionString,
						Name:         "list",
						Description:  "Filter stats to a specific server list (omit for whole server)",
						Required:     false,
						Autocomplete: true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommandGroup,
				Name:        "bet",
				Description: "🎰 Open fair-safe watchlist bets (Rating Over/Under or Wheel-Spin Pool) - ADMIN ONLY",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "rating-ou",
						Description: "🛡 Open a Rating Over/Under bet on a title's final server average rating",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "item",
								Description:  "Title to set an Over/Under rating line on",
								Required:     true,
								Autocomplete: true,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "line",
								Description: "Over/Under line from 1.0 to 10.0 (e.g., 7.5)",
								Required:    true,
							},
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "list",
								Description:  "Server list (defaults to server default list)",
								Required:     false,
								Autocomplete: true,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "odds-over",
								Description: "American odds for Over (default: -110)",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "odds-under",
								Description: "American odds for Under (default: -110)",
								Required:    false,
							},
						},
					},
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "spin-pool",
						Description: "🛡 Open a parimutuel Wheel-Spin Prediction Pool for a server list",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "list",
								Description:  "Server list to open a prediction pool for (defaults to server default list)",
								Required:     false,
								Autocomplete: true,
							},
						},
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommandGroup,
				Name:        "lists",
				Description: "🛡 Create, configure, schedule, or delete server watchlists - ADMIN ONLY",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "create",
						Description: "🛡 Create a new named watchlist for this server",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "name",
								Description: "List name (e.g., Movie Club)",
								Required:    true,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "types",
								Description: "Allowed media types (default: Movies & TV)",
								Required:    false,
								Choices:     mediaTypeChoices,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "max-per-user",
								Description: "Max active unwatched picks per user (0 = unlimited)",
								Required:    false,
								MinValue:    floatPtr(0),
							},
							{
								Type:        discordgo.ApplicationCommandOptionBoolean,
								Name:        "betting-enabled",
								Description: "Allow fair-safe watchlist bets on this list (default: true)",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionBoolean,
								Name:        "default",
								Description: "Set this list as the server's default list",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionChannel,
								Name:        "channel",
								Description: "Announcement channel for wheel spins & polls",
								Required:    false,
							},
						},
					},
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "config",
						Description: "🛡 Edit an existing server watchlist's settings",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "list",
								Description:  "Server list to configure",
								Required:     true,
								Autocomplete: true,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "rename",
								Description: "New name for this list",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "types",
								Description: "Allowed media types",
								Required:    false,
								Choices:     mediaTypeChoices,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "max-per-user",
								Description: "Max active unwatched picks per user (0 = unlimited)",
								Required:    false,
								MinValue:    floatPtr(0),
							},
							{
								Type:        discordgo.ApplicationCommandOptionBoolean,
								Name:        "betting-enabled",
								Description: "Allow fair-safe watchlist bets on this list",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionBoolean,
								Name:        "default",
								Description: "Promote this list to be the server's default list",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionChannel,
								Name:        "channel",
								Description: "Announcement channel for wheel spins & polls",
								Required:    false,
							},
						},
					},
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "schedule",
						Description: "🛡 Configure automated wheel-spin schedule for a server list",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "list",
								Description:  "Server list to schedule",
								Required:     true,
								Autocomplete: true,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "cadence",
								Description: "How often to spin automatically",
								Required:    true,
								Choices:     cadenceChoices,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "day",
								Description: "Day of month (1–28) for monthly, or weekday (0=Sun..6=Sat) for weekly",
								Required:    false,
								MinValue:    floatPtr(0),
								MaxValue:    28,
							},
							{
								Type:        discordgo.ApplicationCommandOptionInteger,
								Name:        "hour",
								Description: "Hour of day (0–23) in the list's timezone (default: 12)",
								Required:    false,
								MinValue:    floatPtr(0),
								MaxValue:    23,
							},
							{
								Type:        discordgo.ApplicationCommandOptionString,
								Name:        "timezone",
								Description: "IANA timezone (default: America/New_York)",
								Required:    false,
							},
							{
								Type:        discordgo.ApplicationCommandOptionChannel,
								Name:        "channel",
								Description: "Channel where automated spins will be posted",
								Required:    false,
							},
						},
					},
					{
						Type:        discordgo.ApplicationCommandOptionSubCommand,
						Name:        "delete",
						Description: "🛡 Delete a server watchlist and its items",
						Options: []*discordgo.ApplicationCommandOption{
							{
								Type:         discordgo.ApplicationCommandOptionString,
								Name:         "list",
								Description:  "Server list to delete",
								Required:     true,
								Autocomplete: true,
							},
						},
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "settings",
				Description: "🛡 View or update server-wide watchlist settings - ADMIN ONLY",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionBoolean,
						Name:        "enabled",
						Description: "Enable or disable watchlist features for this server",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "region",
						Description: "2-letter streaming provider country code (e.g., US, CA, GB)",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionChannel,
						Name:        "channel",
						Description: "Default watchlist announcement channel",
						Required:    false,
					},
				},
			},
		},
	}
}
