package services

import (
	"perfectOddsBot/services/i18n"

	"github.com/bwmarrin/discordgo"
)

func buildBracketApplicationCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:                     "bracket",
		Description:              "View server tournaments, Showdowns, and vote in active brackets",
		DescriptionLocalizations: i18n.CommandDescriptionLocalizations("cmd.bracket.desc"),
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:                     discordgo.ApplicationCommandOptionString,
				Name:                     "bracket",
				Description:              "Bracket to view (defaults to the active bracket)",
				DescriptionLocalizations: i18n.OptionDescriptionLocalizations("cmd.bracket_view.desc"),
				Required:                 false,
				Autocomplete:             true,
			},
		},
	}
}
