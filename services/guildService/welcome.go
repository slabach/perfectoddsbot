package guildService

import (
	"errors"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	welcomeJoinMaxAge    = 5 * time.Minute
	welcomeEmbedColor    = 0xff7346
	welcomeRequiredPerms = int64(discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks)
)

var (
	initialReadyGuilds sync.Map // map[string]struct{}
	welcomeInFlight    sync.Map // map[string]struct{}

	channelPermChecker = defaultBotCanPostWelcome
	sendWelcomeMessage = func(s *discordgo.Session, channelID string, msg *discordgo.MessageSend) (*discordgo.Message, error) {
		if s == nil {
			return nil, errors.New("discord session is nil")
		}
		return s.ChannelMessageSendComplex(channelID, msg)
	}

	welcomeTier1Names = []string{
		"bot-commands",
		"bot-spam",
		"bots",
		"bot",
		"commands",
	}

	welcomeTier2Names = []string{
		"general",
		"chat",
		"main",
		"lobby",
		"lounge",
		"welcome",
	}

	sensitiveChannelTokens = map[string]bool{
		"rules":         true,
		"rule":          true,
		"announcement":  true,
		"announcements": true,
		"info":          true,
		"information":   true,
		"mod":           true,
		"mods":          true,
		"moderator":     true,
		"admin":         true,
		"admins":        true,
		"staff":         true,
		"log":           true,
		"logs":          true,
		"audit":         true,
		"verify":        true,
		"verification":  true,
		"readme":        true,
		"faq":           true,
		"news":          true,
		"updates":       true,
		"tickets":       true,
		"support":       true,
		"nsfw":          true,
	}
)

// RecordReadyGuilds records all guild IDs present in Discord's initial READY payload
// so subsequent startup GUILD_CREATE replays are recognized and skipped.
func RecordReadyGuilds(r *discordgo.Ready) {
	if r == nil {
		return
	}
	for _, g := range r.Guilds {
		if g != nil && strings.TrimSpace(g.ID) != "" {
			initialReadyGuilds.Store(g.ID, struct{}{})
		}
	}
}

func shouldSendWelcomeForEvent(g *discordgo.GuildCreate, now time.Time) bool {
	if g == nil || g.Guild == nil || strings.TrimSpace(g.ID) == "" {
		return false
	}
	if _, wasInReady := initialReadyGuilds.LoadAndDelete(g.ID); wasInReady {
		return false
	}
	if g.JoinedAt.IsZero() {
		return false
	}
	if now.Sub(g.JoinedAt) > welcomeJoinMaxAge {
		return false
	}
	return true
}

// BotCanPostWelcome reports whether the bot has ViewChannel, SendMessages, and EmbedLinks
// permissions in the provided guild text channel.
func BotCanPostWelcome(s *discordgo.Session, guildID string, ch *discordgo.Channel) bool {
	return channelPermChecker(s, guildID, ch)
}

func defaultBotCanPostWelcome(s *discordgo.Session, guildID string, ch *discordgo.Channel) bool {
	if s == nil || ch == nil || ch.Type != discordgo.ChannelTypeGuildText || strings.TrimSpace(ch.ID) == "" {
		return false
	}
	if s.State == nil || s.State.User == nil || strings.TrimSpace(s.State.User.ID) == "" {
		return false
	}

	botID := s.State.User.ID
	perms, err := s.State.UserChannelPermissions(botID, ch.ID)
	if errors.Is(err, discordgo.ErrStateNotFound) {
		chCopy := *ch
		if strings.TrimSpace(chCopy.GuildID) == "" {
			chCopy.GuildID = guildID
		}
		_ = s.State.ChannelAdd(&chCopy)

		if _, mErr := s.State.Member(guildID, botID); errors.Is(mErr, discordgo.ErrStateNotFound) {
			if member, gErr := s.GuildMember(guildID, botID); gErr == nil && member != nil {
				if strings.TrimSpace(member.GuildID) == "" {
					member.GuildID = guildID
				}
				_ = s.State.MemberAdd(member)
			}
		}

		perms, err = s.State.UserChannelPermissions(botID, ch.ID)
	}
	if err != nil {
		return false
	}
	return perms&welcomeRequiredPerms == welcomeRequiredPerms
}

func tokenizeChannelName(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func normalizedChannelKey(name string) string {
	return strings.Join(tokenizeChannelName(name), "-")
}

func isSensitiveWelcomeChannelName(name string) bool {
	for _, tok := range tokenizeChannelName(name) {
		if sensitiveChannelTokens[tok] {
			return true
		}
	}
	return false
}

// SelectWelcomeChannel picks the safest writable text channel for a server welcome message:
//  1. SystemChannelID (if writable text channel)
//  2. Preferred safe text channels (Tier 1: bot-commands/bots/commands; Tier 2: general/chat/lobby/welcome)
//  3. Lowest-position non-sensitive writable text channel
//
// Returns "" if no suitable channel is found.
func SelectWelcomeChannel(s *discordgo.Session, g *discordgo.Guild) string {
	if g == nil || strings.TrimSpace(g.ID) == "" {
		return ""
	}

	textChannels := make([]*discordgo.Channel, 0, len(g.Channels))
	for _, ch := range g.Channels {
		if ch != nil && ch.Type == discordgo.ChannelTypeGuildText && strings.TrimSpace(ch.ID) != "" {
			textChannels = append(textChannels, ch)
		}
	}
	if len(textChannels) == 0 {
		return ""
	}

	sort.Slice(textChannels, func(i, j int) bool {
		if textChannels[i].Position != textChannels[j].Position {
			return textChannels[i].Position < textChannels[j].Position
		}
		return textChannels[i].ID < textChannels[j].ID
	})

	// 1. Server's configured system welcome channel
	if sysID := strings.TrimSpace(g.SystemChannelID); sysID != "" {
		for _, ch := range textChannels {
			if ch.ID == sysID && BotCanPostWelcome(s, g.ID, ch) {
				return ch.ID
			}
		}
	}

	// 2a. Tier 1 preferred bot/commands channels
	for _, preferred := range welcomeTier1Names {
		for _, ch := range textChannels {
			if normalizedChannelKey(ch.Name) == preferred && BotCanPostWelcome(s, g.ID, ch) {
				return ch.ID
			}
		}
	}

	// 2b. Tier 2 preferred general/chat channels
	for _, preferred := range welcomeTier2Names {
		for _, ch := range textChannels {
			if normalizedChannelKey(ch.Name) == preferred && BotCanPostWelcome(s, g.ID, ch) {
				return ch.ID
			}
		}
	}

	// 3. Lowest-position non-sensitive writable text channel
	for _, ch := range textChannels {
		if !isSensitiveWelcomeChannelName(ch.Name) && BotCanPostWelcome(s, g.ID, ch) {
			return ch.ID
		}
	}

	return ""
}

// BuildWelcomeMessage builds the getting-started embed with Launch Discord App
// and Open Web Portal buttons and empty AllowedMentions so nobody is pinged.
func BuildWelcomeMessage(portalURL string) *discordgo.MessageSend {
	return BuildWelcomeMessageForLocale(portalURL, models.DefaultGuildLanguage)
}

// BuildWelcomeMessageForLocale builds the localized getting-started embed
// keeping strictly the Launch Discord App and Open Web Portal buttons.
func BuildWelcomeMessageForLocale(portalURL string, locale string) *discordgo.MessageSend {
	resolvedURL := strings.TrimSpace(portalURL)
	if resolvedURL == "" {
		resolvedURL = common.ResolveWebPortalURL()
	}
	loc := i18n.NormalizeLocale(locale)

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "welcome.title"),
		Description: i18n.T(loc, "welcome.desc"),
		Color:       welcomeEmbedColor,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  i18n.T(loc, "welcome.field_betting_title"),
				Value: i18n.T(loc, "welcome.field_betting_value"),
			},
			{
				Name:  i18n.T(loc, "welcome.field_economy_title"),
				Value: i18n.T(loc, "welcome.field_economy_value"),
			},
			{
				Name:  i18n.T(loc, "welcome.field_cards_title"),
				Value: i18n.T(loc, "welcome.field_cards_value"),
			},
			{
				Name:  i18n.T(loc, "welcome.field_clubs_title"),
				Value: i18n.T(loc, "welcome.field_clubs_value"),
			},
			{
				Name:  i18n.T(loc, "welcome.field_setup_title"),
				Value: i18n.T(loc, "welcome.field_setup_value"),
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: i18n.T(loc, "welcome.footer"),
		},
	}

	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
		Components: common.PortalLaunchButtonsLocalized(
			resolvedURL,
			i18n.T(loc, "portal.launch_app"),
			i18n.T(loc, "portal.open_web"),
		),
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
}

// HandleGuildCreate posts a one-time getting-started embed when the bot is freshly added
// to a server, leaving BetChannelID empty until an admin configures one in /config.
func HandleGuildCreate(s *discordgo.Session, db *gorm.DB, g *discordgo.GuildCreate) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered in HandleGuildCreate: %v", r)
		}
	}()

	if s == nil || db == nil || !shouldSendWelcomeForEvent(g, nowFunc()) {
		return
	}

	if _, loaded := welcomeInFlight.LoadOrStore(g.ID, struct{}{}); loaded {
		return
	}
	defer welcomeInFlight.Delete(g.ID)

	channelID := SelectWelcomeChannel(s, g.Guild)
	if channelID == "" {
		log.Printf("welcome: no safe writable text channel for guild %s (%s); skipping", g.ID, g.Name)
		return
	}

	// Pass empty BetChannelID so bets and card threads wait until an admin configures /config.
	guild, err := GetGuildInfoWithPreferredLocale(s, db, g.ID, "", g.Guild.PreferredLocale)
	if err != nil {
		log.Printf("welcome: failed loading guild %s (%s): %v", g.ID, g.Name, err)
		return
	}
	if guild.WelcomeSentAt != nil {
		return
	}

	sentAt := nowFunc().UTC()
	res := db.Model(&models.Guild{}).
		Where("id = ? AND welcome_sent_at IS NULL", guild.ID).
		Update("welcome_sent_at", sentAt)
	if res.Error != nil {
		log.Printf("welcome: failed claiming welcome_sent_at for guild %s: %v", g.ID, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}

	msg := BuildWelcomeMessageForLocale(common.ResolveWebPortalURL(), i18n.GuildLocale(guild))
	if _, sendErr := sendWelcomeMessage(s, channelID, msg); sendErr != nil {
		log.Printf("welcome: failed sending intro message to guild %s channel %s: %v", g.ID, channelID, sendErr)
		if resetErr := db.Model(&models.Guild{}).Where("id = ?", guild.ID).Update("welcome_sent_at", nil).Error; resetErr != nil {
			log.Printf("welcome: failed resetting welcome_sent_at for guild %s: %v", g.ID, resetErr)
		}
		return
	}

	log.Printf("welcome: posted intro message to guild %s (%s) in channel %s", g.ID, g.Name, channelID)
}
