package watchlistService

import (
	"fmt"
	"log"
	"os"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	PersonalListSlug      = "personal"
	ActivityRetentionDays = 90
	ItemsPerPage          = 5
	DefaultWebPortalURL   = "https://bot.perfectfall.com"
)

// mediaProvider routes movies/TV to TMDB and books to Open Library + Google Books.
var mediaProvider extService.MediaProvider = extService.DefaultCompositeProvider()

func SetMediaProvider(p extService.MediaProvider) {
	if p != nil {
		mediaProvider = p
	}
}

func GetMediaProvider() extService.MediaProvider {
	if mediaProvider == nil {
		mediaProvider = extService.DefaultCompositeProvider()
	}
	return mediaProvider
}

func HandleWatchlistCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		respondEphemeral(s, i, "Please choose a `/watchlist` subcommand.")
		return
	}

	sub := data.Options[0]
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	// Config/settings and personal-list commands are always accessible even when guild watchlist is toggled off.
	if sub.Name != "config" && sub.Name != "settings" && !guild.WatchlistExpansion && !targetsPersonalList(sub) {
		respondEphemeral(s, i, "Watchlist features are currently disabled for this server. An admin can enable them in the web portal via `/config`.")
		return
	}

	switch sub.Name {
	case "add":
		handleAdd(s, i, db, guild, sub.Options)
	case "remove":
		handleRemove(s, i, db, guild, sub.Options)
	case "view":
		handleView(s, i, db, guild, sub.Options)
	case "details":
		handleDetails(s, i, db, guild, sub.Options)
	case "status":
		handleStatus(s, i, db, guild, sub.Options)
	case "tag":
		handleTag(s, i, db, guild, sub.Options)
	case "spin":
		handleSpin(s, i, db, guild, sub.Options)
	case "boost":
		handleBoost(s, i, db, guild, sub.Options)
	case "progress":
		handleReadingProgress(s, i, db, guild, sub.Options)
	case "poll":
		handlePoll(s, i, db, guild, sub.Options)
	case "rate":
		handleRate(s, i, db, guild, sub.Options)
	case "stats":
		handleStats(s, i, db, guild, sub.Options)
	case "bet":
		handleBetGroup(s, i, db, guild, sub.Options)
	case "lists":
		handleListsGroup(s, i, db, guild, sub.Options)
	case "settings":
		handleSettings(s, i, db, guild, sub.Options)
	case "config":
		HandleConfigPortalLinkWithDB(s, i, db)
	default:
		respondEphemeral(s, i, fmt.Sprintf("Unknown watchlist subcommand: `%s`.", sub.Name))
	}
}

func resolvePortalURL() string {
	raw := strings.TrimRight(strings.Trim(strings.TrimSpace(os.Getenv("WEB_BASE_URL")), `"'`), "/")
	if raw == "" {
		return DefaultWebPortalURL
	}
	return raw
}

func HandleConfigPortalLink(s *discordgo.Session, i *discordgo.InteractionCreate) {
	HandleConfigPortalLinkWithDB(s, i, nil)
}

func HandleConfigPortalLinkWithDB(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	var guildPtr *models.Guild
	if db != nil && i != nil && i.GuildID != "" {
		var g models.Guild
		if err := db.Where("guild_id = ?", i.GuildID).First(&g).Error; err == nil {
			guildPtr = &g
		}
	}
	loc := i18n.InteractionLocale(i, guildPtr)
	portalURL := resolvePortalURL()
	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "config.portal_title"),
		Description: i18n.T(loc, "config.portal_desc"),
		Color:       ColorPerfectFallOrange,
	}
	components := common.PortalLaunchButtonsLocalized(
		portalURL,
		i18n.T(loc, "portal.launch_app"),
		i18n.T(loc, "portal.open_web"),
	)
	_ = respondWithEmbed(s, i, embed, components, true)
}

func targetsPersonalList(sub *discordgo.ApplicationCommandInteractionDataOption) bool {
	if sub == nil {
		return false
	}
	for _, opt := range sub.Options {
		if opt.Name == "list" && strings.EqualFold(strings.TrimSpace(opt.StringValue()), PersonalListSlug) {
			return true
		}
	}
	return false
}

func LogActivity(db *gorm.DB, guildID string, listID *uint, actorID string, actorName string, category string, action string, targetTitle string, details string) {
	if db == nil || strings.TrimSpace(guildID) == "" {
		return
	}
	entry := models.WatchlistActivity{
		GuildID:        guildID,
		ListID:         listID,
		ActorDiscordID: actorID,
		ActorName:      actorName,
		Category:       category,
		Action:         action,
		TargetTitle:    targetTitle,
		Details:        details,
	}
	db.Create(&entry)
}

// AwardAddParticipationPoints grants fair participation points for adding a title to a server list,
// preventing point farming by verifying the user hasn't previously added the same title to this list.
func AwardAddParticipationPoints(db *gorm.DB, guild *models.Guild, list *models.WatchlistList, userID string, username string, externalSource string, externalID string) float64 {
	if db == nil || guild == nil || list == nil || list.IsPersonal || guild.WatchlistRewardAdd <= 0 {
		return 0
	}

	var priorCount int64
	db.Unscoped().Model(&models.WatchlistItem{}).
		Where("list_id = ? AND added_by_discord_id = ? AND external_source = ? AND external_id = ?",
			list.ID, userID, externalSource, externalID).
		Count(&priorCount)
	// Caller creates the item first, so count > 1 means this user already added (and deleted) it before.
	if priorCount > 1 {
		return 0
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
	if result.Error != nil {
		return 0
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
	}
	if username != "" {
		user.Username = &username
	}
	user.Points += guild.WatchlistRewardAdd
	if err := db.Save(&user).Error; err != nil {
		return 0
	}
	return guild.WatchlistRewardAdd
}

func interactionUser(i *discordgo.InteractionCreate) (string, string) {
	if i == nil {
		return "", "Unknown User"
	}
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID, common.GetUsernameFromUser(i.Member.User)
	}
	if i.User != nil {
		return i.User.ID, common.GetUsernameFromUser(i.User)
	}
	return "", "Unknown User"
}

func optionMap(opts []*discordgo.ApplicationCommandInteractionDataOption) map[string]*discordgo.ApplicationCommandInteractionDataOption {
	m := make(map[string]*discordgo.ApplicationCommandInteractionDataOption, len(opts))
	for _, opt := range opts {
		m[opt.Name] = opt
	}
	return m
}

func getStringOpt(m map[string]*discordgo.ApplicationCommandInteractionDataOption, name string) string {
	if opt, ok := m[name]; ok && opt != nil {
		return strings.TrimSpace(opt.StringValue())
	}
	return ""
}

func getIntOpt(m map[string]*discordgo.ApplicationCommandInteractionDataOption, name string) (int, bool) {
	if opt, ok := m[name]; ok && opt != nil {
		return int(opt.IntValue()), true
	}
	return 0, false
}

func getBoolOpt(m map[string]*discordgo.ApplicationCommandInteractionDataOption, name string) (bool, bool) {
	if opt, ok := m[name]; ok && opt != nil {
		return opt.BoolValue(), true
	}
	return false, false
}

func respondEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Printf("watchlist respondEphemeral error: %v", err)
	}
}

func respondWithEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, embed *discordgo.MessageEmbed, components []discordgo.MessageComponent, ephemeral bool) error {
	return respondWithEmbeds(s, i, []*discordgo.MessageEmbed{embed}, components, ephemeral)
}

func respondWithEmbeds(s *discordgo.Session, i *discordgo.InteractionCreate, embeds []*discordgo.MessageEmbed, components []discordgo.MessageComponent, ephemeral bool) error {
	var flags discordgo.MessageFlags
	if ephemeral {
		flags = discordgo.MessageFlagsEphemeral
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     embeds,
			Components: components,
			Flags:      flags,
		},
	})
	if err != nil {
		log.Printf("watchlist respondWithEmbeds error: %v", err)
	}
	return err
}

func updateComponentWithEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, embed *discordgo.MessageEmbed, components []discordgo.MessageComponent, content string) error {
	return updateComponentWithEmbeds(s, i, []*discordgo.MessageEmbed{embed}, components, content)
}

func updateComponentWithEmbeds(s *discordgo.Session, i *discordgo.InteractionCreate, embeds []*discordgo.MessageEmbed, components []discordgo.MessageComponent, content string) error {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    content,
			Embeds:     embeds,
			Components: components,
		},
	})
	if err != nil {
		log.Printf("watchlist updateComponentWithEmbeds error: %v", err)
	}
	return err
}
