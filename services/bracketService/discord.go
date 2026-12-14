package bracketService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func bracketModeLabel(loc, mode string) string {
	if mode == models.BracketModePlayer {
		return i18n.T(loc, "bracket.mode_player")
	}
	return i18n.T(loc, "bracket.mode_showdown")
}

func bracketStatusLabel(loc string, b models.Bracket) string {
	switch b.Status {
	case models.BracketStatusOpen:
		return i18n.T(loc, "bracket.status_open")
	case models.BracketStatusActive:
		return i18n.T(loc, "bracket.status_active", map[string]any{"round": b.CurrentRound, "total": b.TotalRounds})
	case models.BracketStatusCompleted:
		return i18n.T(loc, "bracket.status_completed")
	default:
		return i18n.T(loc, "bracket.status_cancelled")
	}
}

func bracketPortalButtons(loc, guildID string, bracketID uint) []discordgo.MessageComponent {
	portalURL := fmt.Sprintf("%s/servers/%s/brackets", common.ResolveWebPortalURL(), guildID)
	if bracketID > 0 {
		portalURL = fmt.Sprintf("%s/%d", portalURL, bracketID)
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    i18n.T(loc, "portal.launch_app"),
					Style:    discordgo.PrimaryButton,
					CustomID: common.LaunchActivityCustomID,
					Emoji:    &discordgo.ComponentEmoji{Name: "🚀"},
				},
				discordgo.Button{
					Label: i18n.T(loc, "bracket.btn_open_portal"),
					Style: discordgo.LinkButton,
					URL:   portalURL,
					Emoji: &discordgo.ComponentEmoji{Name: "🏆"},
				},
			},
		},
	}
}

func postBracketCreatedEmbed(s *discordgo.Session, guild *models.Guild, b *models.Bracket, entrantCount int) {
	if s == nil || b == nil || b.ChannelID == "" {
		return
	}
	loc := i18n.GuildLocale(guild)
	fields := []*discordgo.MessageEmbedField{
		{Name: i18n.T(loc, "bracket.field_entrants"), Value: fmt.Sprintf("**%d** (%d-bracket)", entrantCount, b.BracketSize), Inline: true},
		{Name: i18n.T(loc, "bracket.field_rounds"), Value: fmt.Sprintf("**%d**", b.TotalRounds), Inline: true},
		{Name: i18n.T(loc, "bracket.field_status"), Value: bracketStatusLabel(loc, *b), Inline: true},
	}
	if b.ChallengeEnabled {
		feeStr := "Free"
		if b.ChallengeEntryFee > 0 {
			feeStr = common.FormatCurrency(guild, b.ChallengeEntryFee)
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name: i18n.T(loc, "bracket.field_challenge"),
			Value: i18n.T(loc, "bracket.challenge_info", map[string]any{
				"prize": common.FormatCurrency(guild, b.ChallengePrize),
				"fee":   feeStr,
			}),
			Inline: false,
		})
	}
	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "bracket.embed_created_title", map[string]any{"mode": bracketModeLabel(loc, b.Mode), "title": b.Title}),
		Description: b.Description,
		Color:       0xff7346,
		Fields:      fields,
	}
	_, _ = s.ChannelMessageSendComplex(b.ChannelID, &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: bracketPortalButtons(loc, guild.GuildID, b.ID),
	})
}

func buildShowdownVoteEmbedAndComps(
	loc string,
	b *models.Bracket,
	m *models.BracketMatch,
	e1, e2 models.BracketEntrant,
	winner *models.BracketEntrant,
	closed bool,
) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	roundLbl := models.RoundLabel(m.Round, b.TotalRounds)
	total := m.Votes1 + m.Votes2
	pct1, pct2 := 0, 0
	if total > 0 {
		pct1 = (m.Votes1 * 100) / total
		pct2 = 100 - pct1
	}

	title := i18n.T(loc, "bracket.vote_title", map[string]any{"bracket": b.Title, "round": roundLbl, "match": m.MatchNumber})
	color := 0x3b82f6
	if closed {
		title = i18n.T(loc, "bracket.vote_closed_title", map[string]any{"bracket": b.Title, "round": roundLbl, "match": m.MatchNumber})
		color = 0x10b981
	}

	var descLines []string
	descLines = append(descLines, fmt.Sprintf("1️⃣ **#%d %s** — **%d** (%d%%)", e1.Seed, e1.Name, m.Votes1, pct1))
	descLines = append(descLines, fmt.Sprintf("2️⃣ **#%d %s** — **%d** (%d%%)", e2.Seed, e2.Name, m.Votes2, pct2))
	if closed && winner != nil {
		descLines = append(descLines, "", i18n.T(loc, "bracket.vote_winner_line", map[string]any{
			"winner": winner.Name,
			"votes1": m.Votes1,
			"votes2": m.Votes2,
		}))
	} else if b.CurrentRoundEndsAt != nil {
		descLines = append(descLines, "", i18n.T(loc, "bracket.vote_ends", map[string]any{"unix": b.CurrentRoundEndsAt.UTC().Unix()}))
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: strings.Join(descLines, "\n"),
		Color:       color,
	}
	if closed {
		return embed, []discordgo.MessageComponent{}
	}

	l1 := truncateStr(fmt.Sprintf("#%d %s", e1.Seed, e1.Name), 75)
	l2 := truncateStr(fmt.Sprintf("#%d %s", e2.Seed, e2.Name), 75)
	comps := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    l1,
					Style:    discordgo.PrimaryButton,
					CustomID: fmt.Sprintf("bracket_vote_%d_1", m.ID),
					Emoji:    &discordgo.ComponentEmoji{Name: "1️⃣"},
				},
				discordgo.Button{
					Label:    l2,
					Style:    discordgo.SuccessButton,
					CustomID: fmt.Sprintf("bracket_vote_%d_2", m.ID),
					Emoji:    &discordgo.ComponentEmoji{Name: "2️⃣"},
				},
			},
		},
	}
	return embed, comps
}

func postShowdownRoundVoteCards(s *discordgo.Session, db *gorm.DB, guild *models.Guild, b *models.Bracket) {
	if s == nil || db == nil || b == nil || b.ChannelID == "" {
		return
	}
	var matches []models.BracketMatch
	db.Where("bracket_id = ? AND round = ? AND status = ? AND entrant1_id IS NOT NULL AND entrant2_id IS NOT NULL",
		b.ID, b.CurrentRound, models.BracketMatchStatusOpen).Order("match_number ASC").Find(&matches)
	if len(matches) == 0 {
		return
	}

	var entrants []models.BracketEntrant
	db.Where("bracket_id = ?", b.ID).Find(&entrants)
	byID := make(map[uint]models.BracketEntrant, len(entrants))
	for _, e := range entrants {
		byID[e.ID] = e
	}

	loc := i18n.GuildLocale(guild)
	for _, m := range matches {
		e1, ok1 := byID[*m.Entrant1ID]
		e2, ok2 := byID[*m.Entrant2ID]
		if !ok1 || !ok2 {
			continue
		}
		embed, comps := buildShowdownVoteEmbedAndComps(loc, b, &m, e1, e2, nil, false)
		if msg, err := s.ChannelMessageSendComplex(b.ChannelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		}); err == nil && msg != nil {
			db.Model(&models.BracketMatch{}).Where("id = ?", m.ID).Update("discord_message_id", msg.ID)
		}
	}
}

func updateShowdownMatchDiscordCard(s *discordgo.Session, db *gorm.DB, guild *models.Guild, b *models.Bracket, m *models.BracketMatch, closed bool) {
	if s == nil || m == nil || m.DiscordMessageID == nil || *m.DiscordMessageID == "" || b.ChannelID == "" {
		return
	}
	if m.Entrant1ID == nil || m.Entrant2ID == nil {
		return
	}
	var e1, e2 models.BracketEntrant
	db.First(&e1, *m.Entrant1ID)
	db.First(&e2, *m.Entrant2ID)
	var winner *models.BracketEntrant
	if m.WinnerID != nil {
		if *m.WinnerID == e1.ID {
			winner = &e1
		} else if *m.WinnerID == e2.ID {
			winner = &e2
		}
	}
	loc := i18n.GuildLocale(guild)
	embed, comps := buildShowdownVoteEmbedAndComps(loc, b, m, e1, e2, winner, closed)
	_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:         *m.DiscordMessageID,
		Channel:    b.ChannelID,
		Embeds:     &[]*discordgo.MessageEmbed{embed},
		Components: &comps,
	})
}

func postBracketChampionEmbed(
	s *discordgo.Session,
	guild *models.Guild,
	b *models.Bracket,
	winner *models.BracketEntrant,
	challengeWinners []string,
	challengeScore int,
	challengeEachPrize float64,
) {
	if s == nil || b == nil || b.ChannelID == "" || winner == nil {
		return
	}
	loc := i18n.GuildLocale(guild)
	var fields []*discordgo.MessageEmbedField
	if len(challengeWinners) > 0 {
		shown := challengeWinners
		suffix := ""
		if len(shown) > 15 {
			suffix = fmt.Sprintf(" (+%d more)", len(shown)-15)
			shown = shown[:15]
		}
		val := i18n.T(loc, "bracket.champ_challenge_val", map[string]any{
			"winners": strings.Join(shown, ", ") + suffix,
			"score":   challengeScore,
			"prize":   common.FormatCurrency(guild, challengeEachPrize),
		})
		if len([]rune(val)) > 1024 {
			val = string([]rune(val)[:1021]) + "..."
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(loc, "bracket.champ_challenge_winners"),
			Value:  val,
			Inline: false,
		})
	}
	embed := &discordgo.MessageEmbed{
		Title: i18n.T(loc, "bracket.champ_title", map[string]any{"title": b.Title}),
		Description: i18n.T(loc, "bracket.champ_desc", map[string]any{
			"winner": winner.Name,
			"seed":   winner.Seed,
			"title":  b.Title,
		}),
		Color:  0xf59e0b,
		Fields: fields,
	}
	if strings.HasPrefix(winner.ImageURL, "https://") || strings.HasPrefix(winner.ImageURL, "http://") {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: winner.ImageURL}
	}
	_, _ = s.ChannelMessageSendComplex(b.ChannelID, &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: bracketPortalButtons(loc, guild.GuildID, b.ID),
	})
}

func HandleBracketInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	rest := strings.TrimPrefix(customID, "bracket_vote_")
	parts := strings.Split(rest, "_")
	if len(parts) != 2 {
		return nil
	}
	matchID, err1 := strconv.ParseUint(parts[0], 10, 64)
	choice, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return nil
	}

	guild, gErr := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if gErr != nil {
		return gErr
	}
	loc := i18n.InteractionLocale(i, guild)

	var match models.BracketMatch
	if err := db.First(&match, uint(matchID)).Error; err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bracket.err_vote_closed"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	userID := ""
	if i.Member != nil && i.Member.User != nil {
		userID = i.Member.User.ID
	}

	updated, vErr := CastMatchVote(s, db, guild, match.BracketID, match.ID, userID, choice)
	if vErr != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "❌ " + vErr.Error(),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	pickedName := ""
	if choice == 1 && updated.Entrant1ID != nil {
		var e models.BracketEntrant
		db.First(&e, *updated.Entrant1ID)
		pickedName = e.Name
	} else if choice == 2 && updated.Entrant2ID != nil {
		var e models.BracketEntrant
		db.First(&e, *updated.Entrant2ID)
		pickedName = e.Name
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: i18n.T(loc, "bracket.vote_recorded", map[string]any{"name": pickedName}),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func HandleBracketAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if s == nil || i == nil || db == nil {
		return
	}
	var typed string
	data := i.ApplicationCommandData()
	for _, opt := range data.Options {
		if opt.Focused {
			typed = strings.ToLower(strings.TrimSpace(opt.StringValue()))
			break
		}
	}

	var brackets []models.Bracket
	db.Where("guild_id = ?", i.GuildID).Order("created_at DESC").Limit(25).Find(&brackets)

	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(brackets))
	for _, b := range brackets {
		if typed != "" && !strings.Contains(strings.ToLower(b.Title), typed) {
			continue
		}
		lbl := truncateStr(fmt.Sprintf("%s (%s)", b.Title, b.Status), 100)
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  lbl,
			Value: strconv.FormatUint(uint64(b.ID), 10),
		})
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
}

func HandleBracketCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	loc := i18n.InteractionLocale(i, guild)
	data := i.ApplicationCommandData()
	var idArg string
	for _, opt := range data.Options {
		if opt.Name == "bracket" {
			idArg = strings.TrimSpace(opt.StringValue())
			break
		}
	}
	handleBracketViewCommand(s, i, db, guild, loc, idArg)
}

func handleBracketViewCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, loc, idArg string) {
	var targetID uint
	if idArg != "" {
		if parsed, err := strconv.ParseUint(idArg, 10, 64); err == nil {
			targetID = uint(parsed)
		}
	}
	if targetID == 0 {
		var latest models.Bracket
		if err := db.Where("guild_id = ? AND status IN ?", guild.GuildID, []string{models.BracketStatusActive, models.BracketStatusOpen}).
			Order("created_at DESC").First(&latest).Error; err == nil {
			targetID = latest.ID
		} else {
			_ = db.Where("guild_id = ?", guild.GuildID).Order("created_at DESC").First(&latest).Error
			targetID = latest.ID
		}
	}
	if targetID == 0 {
		embed := &discordgo.MessageEmbed{
			Title:       i18n.T(loc, "bracket.list_title"),
			Description: i18n.T(loc, "bracket.list_empty"),
			Color:       0xff7346,
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds:     []*discordgo.MessageEmbed{embed},
				Components: bracketPortalButtons(loc, guild.GuildID, 0),
				Flags:      discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	userID := ""
	if i.Member != nil && i.Member.User != nil {
		userID = i.Member.User.ID
	}
	detail, err := GetBracketDetail(db, guild.GuildID, targetID, userID)
	if err != nil {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bracket.view_not_found"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	entrantMap := make(map[uint]BracketEntrantDTO, len(detail.Entrants))
	for _, e := range detail.Entrants {
		entrantMap[e.ID] = e
	}

	truncName := func(s string, max int) string {
		r := []rune(s)
		if len(r) <= max {
			return s
		}
		return string(r[:max-1]) + "…"
	}
	var activeLines []string
	for _, m := range detail.Matches {
		if m.Status == models.BracketMatchStatusOpen && m.Entrant1ID != nil && m.Entrant2ID != nil {
			e1 := entrantMap[*m.Entrant1ID]
			e2 := entrantMap[*m.Entrant2ID]
			line := fmt.Sprintf("• **%s #%d:** #%d %s vs #%d %s",
				m.RoundLabel, m.MatchNumber, e1.Seed, truncName(e1.Name, 32), e2.Seed, truncName(e2.Name, 32))
			if detail.Bracket.Mode == models.BracketModeShowdown {
				line += fmt.Sprintf(" (%d–%d)", m.Votes1, m.Votes2)
			}
			activeLines = append(activeLines, line)
		}
	}

	b := detail.Bracket
	var fields []*discordgo.MessageEmbedField
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:  i18n.T(loc, "bracket.field_status"),
		Value: fmt.Sprintf("%s • %s", bracketModeLabel(loc, b.Mode), b.Status),
		Inline: true,
	})
	if b.WinnerName != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(loc, "bracket.view_champion"),
			Value:  fmt.Sprintf("👑 **%s**", b.WinnerName),
			Inline: true,
		})
	}
	if len(activeLines) > 0 {
		var shown []string
		curLen := 0
		for _, line := range activeLines {
			if len(shown) >= 10 || curLen+len([]rune(line))+1 > 940 {
				break
			}
			shown = append(shown, line)
			curLen += len([]rune(line)) + 1
		}
		if len(shown) < len(activeLines) {
			shown = append(shown, fmt.Sprintf("… and %d more", len(activeLines)-len(shown)))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   i18n.T(loc, "bracket.view_matchups"),
			Value:  strings.Join(shown, "\n"),
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🏆 %s", b.Title),
		Description: b.Description,
		Fields:      fields,
		Color:       0xff7346,
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: bracketPortalButtons(loc, guild.GuildID, b.ID),
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}
