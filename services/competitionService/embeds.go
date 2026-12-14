package competitionService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func buildLeaderboardLinkComponents(guildID string, locale string) []discordgo.MessageComponent {
	portalURL := fmt.Sprintf("%s/?guild=%s&tab=leaderboard", common.ResolveWebPortalURL(), guildID)
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label: i18n.T(locale, "competition.embed.view_leaderboard", nil),
					Style: discordgo.LinkButton,
					URL:   portalURL,
					Emoji: &discordgo.ComponentEmoji{Name: "🏆"},
				},
			},
		},
	}
}

func formatResetSummary(guild *models.Guild, resetStart, resetEnd bool, locale string) string {
	amount := defaultStartingPoints
	if guild != nil && guild.StartingPoints > 0 {
		amount = guild.StartingPoints
	}
	amtStr := common.FormatCurrency(guild, amount)
	switch {
	case resetStart && resetEnd:
		return i18n.T(locale, "competition.embed.reset_both", map[string]any{"amount": amtStr})
	case resetStart:
		return i18n.T(locale, "competition.embed.reset_start", map[string]any{"amount": amtStr})
	case resetEnd:
		return i18n.T(locale, "competition.embed.reset_end", map[string]any{"amount": amtStr})
	default:
		return i18n.T(locale, "competition.embed.reset_none", nil)
	}
}

func formatTiebreakLabel(mode string, locale string) string {
	if models.NormalizeCompetitionTiebreakMode(mode) == models.CompetitionTiebreakBetsWon {
		return i18n.T(locale, "competition.embed.tiebreak_bets_won", nil)
	}
	return i18n.T(locale, "competition.embed.tiebreak_co_winners", nil)
}

func BuildCompetitionStartedMessage(
	guild *models.Guild,
	comp *models.PointsCompetition,
) *discordgo.MessageSend {
	locale := i18n.GuildLocale(guild)
	endUnix := comp.EndsAt.Unix()
	fields := []*discordgo.MessageEmbedField{
		{
			Name:   i18n.T(locale, "competition.embed.field_ends", nil),
			Value:  fmt.Sprintf("<t:%d:F> (<t:%d:R>)", endUnix, endUnix),
			Inline: true,
		},
		{
			Name:   i18n.T(locale, "competition.embed.field_tiebreak", nil),
			Value:  formatTiebreakLabel(comp.TiebreakMode, locale),
			Inline: true,
		},
		{
			Name:   i18n.T(locale, "competition.embed.field_resets", nil),
			Value:  formatResetSummary(guild, comp.ResetOnStart, comp.ResetOnEnd, locale),
			Inline: true,
		},
	}

	if comp.WinnerRoleID != nil && strings.TrimSpace(*comp.WinnerRoleID) != "" {
		roleMention := fmt.Sprintf("<@&%s>", strings.TrimSpace(*comp.WinnerRoleID))
		key := "competition.embed.prize_role_keep"
		if comp.RemoveRoleFromPrevWinner {
			key = "competition.embed.prize_role_replace"
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(locale, "competition.embed.field_prize_role", nil),
			Value:  i18n.T(locale, key, map[string]any{"role": roleMention}),
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(locale, "competition.embed.started_title", map[string]any{"name": comp.Name}),
		Description: i18n.T(locale, "competition.embed.started_desc", nil),
		Color:       0xff7346,
		Fields:      fields,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}

	return &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: buildLeaderboardLinkComponents(comp.GuildID, locale),
	}
}

func BuildCompetitionEndedMessage(
	guild *models.Guild,
	comp *models.PointsCompetition,
	standings []models.CompetitionStanding,
	awards []models.CompetitionAward,
	roleAssigned bool,
	roleNote string,
) *discordgo.MessageSend {
	locale := i18n.GuildLocale(guild)
	winnerIDs := comp.WinnerDiscordIDsSlice()
	scoreStr := common.FormatCurrency(guild, comp.WinnerPoints)

	var desc string
	if len(winnerIDs) == 0 {
		desc = i18n.T(locale, "competition.embed.winner_none", nil)
	} else if len(winnerIDs) == 1 {
		desc = i18n.T(locale, "competition.embed.winner_single", map[string]any{
			"winner": fmt.Sprintf("<@%s>", winnerIDs[0]),
			"points": scoreStr,
		})
	} else {
		mentions := make([]string, 0, len(winnerIDs))
		for _, id := range winnerIDs {
			mentions = append(mentions, fmt.Sprintf("<@%s>", id))
		}
		desc = i18n.T(locale, "competition.embed.winner_co", map[string]any{
			"winners": formatCappedMentions(mentions, 15),
			"points":  scoreStr,
		})
	}

	var fields []*discordgo.MessageEmbedField

	if len(standings) > 0 {
		limit := 5
		if len(standings) < limit {
			limit = len(standings)
		}
		var lines []string
		for idx := 0; idx < limit; idx++ {
			st := standings[idx]
			crown := ""
			if st.IsWinner {
				crown = " 👑"
			}
			lines = append(lines, fmt.Sprintf("**#%d** <@%s> — %s%s",
				st.Rank, st.DiscordID, common.FormatCurrency(guild, st.Points), crown))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(locale, "competition.embed.field_top_standings", nil),
			Value:  clampEmbedFieldValue(strings.Join(lines, "\n")),
			Inline: false,
		})
	}

	if len(awards) > 0 {
		var awardLines []string
		for _, a := range awards {
			who := a.WinnerName
			if strings.TrimSpace(a.WinnerDiscordID) != "" {
				who = fmt.Sprintf("<@%s>", a.WinnerDiscordID)
			}
			awardLines = append(awardLines, fmt.Sprintf("%s **%s:** %s — *%s*", a.Emoji, a.Title, who, a.Detail))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(locale, "competition.embed.field_superlatives", nil),
			Value:  clampEmbedFieldValue(strings.Join(awardLines, "\n")),
			Inline: false,
		})
	}

	if roleNote != "" {
		if roleAssigned {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   i18n.T(locale, "competition.embed.field_prize_role", nil),
				Value:  clampEmbedFieldValue(roleNote),
				Inline: false,
			})
		} else {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   i18n.T(locale, "competition.embed.role_fallback_title", nil),
				Value:  clampEmbedFieldValue(roleNote),
				Inline: false,
			})
		}
	}

	if comp.ResetOnEnd {
		resetAmt := defaultStartingPoints
		if guild != nil && guild.StartingPoints > 0 {
			resetAmt = guild.StartingPoints
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(locale, "competition.embed.field_reset_notice", nil),
			Value:  clampEmbedFieldValue(i18n.T(locale, "competition.embed.reset_end_done", map[string]any{"amount": common.FormatCurrency(guild, resetAmt)})),
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(locale, "competition.embed.ended_title", map[string]any{"name": comp.Name}),
		Description: desc,
		Color:       0x2ecc71,
		Fields:      fields,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}

	return &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: buildLeaderboardLinkComponents(comp.GuildID, locale),
	}
}

func clampEmbedFieldValue(val string) string {
	runes := []rune(val)
	if len(runes) <= 1024 {
		return val
	}
	return string(runes[:1021]) + "..."
}
