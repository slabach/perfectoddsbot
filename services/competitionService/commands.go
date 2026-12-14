package competitionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleCompetitionCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		respondEphemeral(s, i, "Use `/competition start` or `/competition status`.")
		return
	}
	sub := data.Options[0]
	switch sub.Name {
	case "start":
		handleCompetitionStartCmd(s, i, db, sub.Options)
	case "status":
		handleCompetitionStatusCmd(s, i, db)
	default:
		respondEphemeral(s, i, "Unknown `/competition` subcommand.")
	}
}

func respondEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func editDeferredEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content: &msg,
	})
}

func actorFromInteraction(i *discordgo.InteractionCreate) (id string, name string) {
	if i != nil && i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID, common.GetUsernameFromUser(i.Member.User)
	}
	if i != nil && i.User != nil {
		return i.User.ID, common.GetUsernameFromUser(i.User)
	}
	return "", ""
}

func handleCompetitionStartCmd(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	db *gorm.DB,
	opts []*discordgo.ApplicationCommandInteractionDataOption,
) {
	guild, _ := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	locale := i18n.InteractionLocale(i, guild)
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, i18n.T(locale, "common.admin_only", nil))
		return
	}

	var endDateRaw, name, tiebreak, roleID, channelID string
	var resetOnStart, resetOnEnd bool
	tiebreak = models.CompetitionTiebreakCoWinners
	channelID = i.ChannelID

	for _, opt := range opts {
		if opt == nil {
			continue
		}
		switch opt.Name {
		case "end-date":
			endDateRaw = opt.StringValue()
		case "name":
			name = opt.StringValue()
		case "tiebreak":
			tiebreak = opt.StringValue()
		case "reset-on-start":
			resetOnStart = opt.BoolValue()
		case "reset-on-end":
			resetOnEnd = opt.BoolValue()
		case "winner-role":
			if r := opt.RoleValue(s, i.GuildID); r != nil {
				roleID = r.ID
			} else if raw, ok := opt.Value.(string); ok {
				roleID = raw
			}
		case "channel":
			if ch := opt.ChannelValue(s); ch != nil {
				channelID = ch.ID
			} else if raw, ok := opt.Value.(string); ok {
				channelID = raw
			}
		}
	}

	endsAt, err := ParseCompetitionEndDate(endDateRaw, time.Now().UTC())
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})

	actorID, actorName := actorFromInteraction(i)
	comp, openBetsCount, err := StartCompetition(s, db, StartParams{
		GuildID:                  i.GuildID,
		Name:                     name,
		ChannelID:                channelID,
		StartedByDiscordID:       actorID,
		StartedByName:            actorName,
		EndsAt:                   endsAt,
		TiebreakMode:             tiebreak,
		ResetOnStart:             resetOnStart,
		ResetOnEnd:               resetOnEnd,
		WinnerRoleID:             roleID,
		RemoveRoleFromPrevWinner: true,
	})
	if err != nil {
		if errors.Is(err, ErrActiveCompetitionExists) {
			var active models.PointsCompetition
			_ = db.Where("guild_id = ? AND status IN ?", i.GuildID, []string{models.CompetitionStatusActive, models.CompetitionStatusCompleting}).First(&active).Error
			editDeferredEphemeral(s, i, i18n.T(locale, "competition.cmd.err_active_exists", map[string]any{"name": active.Name}))
			return
		}
		editDeferredEphemeral(s, i, err.Error())
		return
	}

	confirm := fmt.Sprintf("Started **%s** ending <t:%d:F> (<t:%d:R>).", comp.Name, comp.EndsAt.Unix(), comp.EndsAt.Unix())
	if resetOnStart && openBetsCount > 0 {
		confirm += "\n" + i18n.T(locale, "competition.cmd.warn_open_bets", map[string]any{"count": openBetsCount})
	}
	editDeferredEphemeral(s, i, confirm)
}

func handleCompetitionStatusCmd(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, _ := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	locale := i18n.InteractionLocale(i, guild)
	guildLocale := i18n.GuildLocale(guild)

	var active models.PointsCompetition
	if err := db.Where("guild_id = ? AND status = ? AND is_legacy = ?",
		i.GuildID, models.CompetitionStatusActive, false).First(&active).Error; err != nil {
		respondEphemeral(s, i, i18n.T(locale, "competition.embed.status_none", nil))
		return
	}

	var topUsers []models.User
	db.Where("guild_id = ? AND deleted_at IS NULL", i.GuildID).
		Order("points DESC, id ASC").
		Limit(5).
		Find(&topUsers)

	var fields []*discordgo.MessageEmbedField
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:   i18n.T(guildLocale, "competition.embed.field_ends", nil),
		Value:  fmt.Sprintf("<t:%d:F> (<t:%d:R>)", active.EndsAt.Unix(), active.EndsAt.Unix()),
		Inline: true,
	})
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:   i18n.T(guildLocale, "competition.embed.field_tiebreak", nil),
		Value:  formatTiebreakLabel(active.TiebreakMode, guildLocale),
		Inline: true,
	})
	if active.WinnerRoleID != nil && *active.WinnerRoleID != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(guildLocale, "competition.embed.field_prize_role", nil),
			Value:  fmt.Sprintf("<@&%s>", *active.WinnerRoleID),
			Inline: true,
		})
	}

	if len(topUsers) > 0 {
		var lines []string
		for idx, u := range topUsers {
			lines = append(lines, fmt.Sprintf("**#%d** <@%s> — %s", idx+1, u.DiscordID, common.FormatCurrency(guild, u.Points)))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(guildLocale, "competition.embed.status_field_top5", nil),
			Value:  strings.Join(lines, "\n"),
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:  i18n.T(guildLocale, "competition.embed.status_title", map[string]any{"name": active.Name}),
		Color:  0xff7346,
		Fields: fields,
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: buildLeaderboardLinkComponents(i.GuildID, guildLocale),
		},
	})
}
