package services

import (
	"perfectOddsBot/models"
	"perfectOddsBot/services/i18n"

	"github.com/bwmarrin/discordgo"
)

func buildCompetitionApplicationCommand() *discordgo.ApplicationCommand {
	tiebreakChoices := []*discordgo.ApplicationCommandOptionChoice{
		{Name: "Co-Winners (all tied #1 win)", Value: models.CompetitionTiebreakCoWinners},
		{Name: "Tiebreak by Bets Won", Value: models.CompetitionTiebreakBetsWon},
	}

	return &discordgo.ApplicationCommand{
		Name:                     "competition",
		Description:              "Start a timed points competition or view current competition standings",
		DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.competition.desc"),
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:                     discordgo.ApplicationCommandOptionSubCommand,
				Name:                     "start",
				Description:              "Start a timed points competition - ADMIN ONLY",
				DescriptionLocalizations: i18n.OptionDescriptionLocalizations("cmd.competition_start.desc"),
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "end-date",
						Description: "Duration (7d, 2w, 48h) or date (YYYY-MM-DD UTC or YYYY-MM-DD HH:MM ET)",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "name",
						Description: "Optional competition name (defaults to Points Competition #N)",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "tiebreak",
						Description: "How #1 point ties are broken (default: Co-Winners)",
						Required:    false,
						Choices:     tiebreakChoices,
					},
					{
						Type:        discordgo.ApplicationCommandOptionBoolean,
						Name:        "reset-on-start",
						Description: "Reset everyone's points to server starting points now (default: false)",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionBoolean,
						Name:        "reset-on-end",
						Description: "Reset everyone's points after crowning the winner (default: false)",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionRole,
						Name:        "winner-role",
						Description: "Optional Discord role to award the winner",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionChannel,
						Name:        "channel",
						Description: "Channel for start/end announcements (defaults to current channel)",
						Required:    false,
						ChannelTypes: []discordgo.ChannelType{
							discordgo.ChannelTypeGuildText,
							discordgo.ChannelTypeGuildNews,
						},
					},
				},
			},
			{
				Type:                     discordgo.ApplicationCommandOptionSubCommand,
				Name:                     "status",
				Description:              "View the active competition, time remaining, and top 5 standings",
				DescriptionLocalizations: i18n.OptionDescriptionLocalizations("cmd.competition_status.desc"),
			},
		},
	}
}
