package interactionService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const HelpCategorySelectCustomID = "help_category_select"

const helpEmbedColor = 0x3498db

type helpCategoryDef struct {
	key   string
	emoji string
}

type helpCommandDef struct {
	name      string
	descKey   string
	isAdmin   bool
	isPro     bool
}

var helpCategories = []helpCategoryDef{
	{key: "overview", emoji: "📚"},
	{key: "betting", emoji: "🎲"},
	{key: "economy", emoji: "🛒"},
	{key: "cards", emoji: "🃏"},
	{key: "watchlist", emoji: "🎬"},
	{key: "sports", emoji: "🏈"},
	{key: "setup", emoji: "⚙️"},
}

var helpCategoryCommands = map[string][]helpCommandDef{
	"betting": {
		{name: "/create-bet", descKey: "cmd.create_bet.desc"},
		{name: "/create-parlay", descKey: "cmd.create_parlay.desc"},
		{name: "/my-bets", descKey: "cmd.my_bets.desc"},
		{name: "/my-stats", descKey: "cmd.my_stats.desc"},
		{name: "/competition start | status", descKey: "cmd.competition.desc", isAdmin: true},
		{name: "/bracket", descKey: "cmd.bracket.desc"},
	},
	"economy": {
		{name: "/daily", descKey: "cmd.daily.desc"},
		{name: "/quests", descKey: "cmd.quests.desc"},
		{name: "/tip", descKey: "cmd.tip.desc"},
		{name: "/duel", descKey: "cmd.duel.desc"},
		{name: "/store", descKey: "cmd.store.desc"},
		{name: "/my-inventory", descKey: "cmd.my_inventory.desc"},
		{name: "/leaderboard", descKey: "cmd.leaderboard.desc"},
	},
	"cards": {
		{name: "/draw-card", descKey: "cmd.draw_card.desc"},
		{name: "/my-inventory", descKey: "cmd.my_inventory.desc"},
		{name: "/play-card", descKey: "cmd.play_card.desc"},
		{name: "/recap", descKey: "cmd.recap.desc"},
	},
	"watchlist": {
		{name: "/watchlist view", descKey: "cmd.watchlist_view.desc"},
		{name: "/watchlist add", descKey: "cmd.watchlist_add.desc"},
		{name: "/watchlist remove", descKey: "cmd.watchlist_remove.desc"},
		{name: "/watchlist rate", descKey: "cmd.watchlist_rate.desc"},
		{name: "/watchlist spin", descKey: "cmd.watchlist_spin.desc", isAdmin: true},
		{name: "/watchlist boost", descKey: "cmd.watchlist_boost.desc"},
		{name: "/watchlist progress", descKey: "cmd.watchlist_progress.desc"},
		{name: "/watchlist poll", descKey: "cmd.watchlist_poll.desc", isAdmin: true},
	},
	"sports": {
		{name: "/sports-bet", descKey: "cmd.sports_bet.desc", isPro: true},
		{name: "/sports-lines", descKey: "cmd.sports_lines.desc", isPro: true},
	},
	"setup": {
		{name: "/config", descKey: "cmd.config.desc"},
		{name: "/help", descKey: "cmd.help.desc"},
	},
}

func isValidHelpCategory(cat string) bool {
	if cat == "overview" {
		return true
	}
	_, ok := helpCategoryCommands[cat]
	return ok
}

// BuildHelpMessage constructs the interactive categorized /help embed and its
// SelectMenu + launch-button components for the target locale.
func BuildHelpMessage(locale string, category string, portalURL string) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	loc := i18n.NormalizeLocale(locale)
	cat := strings.TrimSpace(strings.ToLower(category))
	if !isValidHelpCategory(cat) {
		cat = "overview"
	}

	resolvedURL := strings.TrimSpace(portalURL)
	if resolvedURL == "" {
		resolvedURL = common.ResolveWebPortalURL()
	}

	var fields []*discordgo.MessageEmbedField
	if cat == "overview" {
		overviewKeys := []string{"betting", "economy", "cards", "watchlist", "sports", "setup"}
		for _, k := range overviewKeys {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   i18n.T(loc, fmt.Sprintf("help.overview.%s_title", k)),
				Value:  i18n.T(loc, fmt.Sprintf("help.overview.%s_value", k)),
				Inline: false,
			})
		}
	} else {
		adminBadge := i18n.T(loc, "help.badge_admin")
		proBadge := i18n.T(loc, "help.badge_pro")
		for _, cmd := range helpCategoryCommands[cat] {
			desc := i18n.T(loc, cmd.descKey)
			var badges []string
			if cmd.isAdmin {
				badges = append(badges, adminBadge)
			}
			if cmd.isPro {
				badges = append(badges, proBadge)
			}
			if len(badges) > 0 {
				desc += " • " + strings.Join(badges, " ")
			}
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   cmd.name,
				Value:  desc,
				Inline: false,
			})
		}
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, fmt.Sprintf("help.cat.%s.title", cat)),
		Description: i18n.T(loc, fmt.Sprintf("help.cat.%s.desc", cat)),
		Fields:      fields,
		Color:       helpEmbedColor,
		Footer: &discordgo.MessageEmbedFooter{
			Text: i18n.T(loc, "help.footer"),
		},
	}

	options := make([]discordgo.SelectMenuOption, 0, len(helpCategories))
	for _, c := range helpCategories {
		options = append(options, discordgo.SelectMenuOption{
			Label:       i18n.T(loc, fmt.Sprintf("help.cat.%s.label", c.key)),
			Value:       c.key,
			Description: i18n.T(loc, fmt.Sprintf("help.cat.%s.short", c.key)),
			Emoji:       &discordgo.ComponentEmoji{Name: c.emoji},
			Default:     c.key == cat,
		})
	}

	minValues := 1
	components := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					MenuType:    discordgo.StringSelectMenu,
					CustomID:    HelpCategorySelectCustomID,
					Placeholder: i18n.T(loc, "help.select_placeholder"),
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     options,
				},
			},
		},
	}
	components = append(components, common.PortalLaunchButtonsLocalized(
		resolvedURL,
		i18n.T(loc, "portal.launch_app"),
		i18n.T(loc, "portal.open_web"),
	)...)

	return embed, components
}

func resolveGuildForHelp(i *discordgo.InteractionCreate, db *gorm.DB) *models.Guild {
	if i == nil || db == nil || strings.TrimSpace(i.GuildID) == "" {
		return nil
	}
	var guild models.Guild
	if err := db.Where("guild_id = ?", i.GuildID).First(&guild).Error; err != nil {
		return nil
	}
	return &guild
}

// ShowHelp sends the ephemeral interactive /help menu starting at Overview.
func ShowHelp(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild := resolveGuildForHelp(i, db)
	locale := i18n.InteractionLocale(i, guild)
	embed, components := BuildHelpMessage(locale, "overview", common.ResolveWebPortalURL())

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}

// HandleHelpCategorySelect updates the interactive /help embed when a user selects a category.
func HandleHelpCategorySelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) error {
	category := "overview"
	data := i.MessageComponentData()
	if len(data.Values) > 0 && strings.TrimSpace(data.Values[0]) != "" {
		category = data.Values[0]
	}

	guild := resolveGuildForHelp(i, db)
	locale := i18n.InteractionLocale(i, guild)
	embed, components := BuildHelpMessage(locale, category, common.ResolveWebPortalURL())

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		},
	})
}
