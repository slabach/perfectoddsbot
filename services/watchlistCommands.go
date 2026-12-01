package services

import "github.com/bwmarrin/discordgo"

func floatPtr(v float64) *float64 {
	return &v
}

func buildWatchlistApplicationCommand() *discordgo.ApplicationCommand {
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

	return &discordgo.ApplicationCommand{
		Name:        "watchlist",
		Description: "Browse, add, rate, spin, and manage server watchlists",
		Options: []*discordgo.ApplicationCommandOption{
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
				Name:        "spin",
				Description: "Wheel spin to pick the next title (Admin for server lists)",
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
				Description: "📊 Start an interactive watchlist poll or quick check - ADMIN ONLY",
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
		},
	}
}
