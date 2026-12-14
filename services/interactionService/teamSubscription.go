package interactionService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"strconv"
	"strings"
	"sync"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const subPickSportHintValue = "__pick_sport__"

type teamSubPickerSession struct {
	Sport string
	Pages [][]discordgo.SelectMenuOption
	Teams map[string]extService.SportTeamOption
}

var (
	teamSubSessions   = make(map[string]teamSubPickerSession)
	teamSubSessionsMu sync.RWMutex
)

func storeTeamSubSession(sessionID string, sess teamSubPickerSession) {
	teamSubSessionsMu.Lock()
	teamSubSessions[sessionID] = sess
	teamSubSessionsMu.Unlock()
}

func getTeamSubSession(sessionID string) (teamSubPickerSession, bool) {
	teamSubSessionsMu.RLock()
	defer teamSubSessionsMu.RUnlock()
	sess, ok := teamSubSessions[sessionID]
	return sess, ok
}

func deleteTeamSubSession(sessionID string) {
	teamSubSessionsMu.Lock()
	delete(teamSubSessions, sessionID)
	teamSubSessionsMu.Unlock()
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 3 {
		return string(runes[:max])
	}
	return string(runes[:max-3]) + "..."
}

func formatTeamChoiceLabel(sport string, t extService.SportTeamOption) string {
	label := strings.TrimSpace(t.Name)
	if strings.EqualFold(sport, "college") {
		if mascot := strings.TrimSpace(t.Mascot); mascot != "" {
			label += " " + mascot
		}
		if conf := strings.TrimSpace(t.Conference); conf != "" {
			label += " (" + conf + ")"
		}
	} else if abbr := strings.TrimSpace(t.Abbreviation); abbr != "" {
		label += " (" + abbr + ")"
	}
	return truncateRunes(label, 100)
}

func matchesTeamQuery(t extService.SportTeamOption, q string) bool {
	if q == "" {
		return true
	}
	fullName := strings.TrimSpace(t.Name + " " + t.Mascot)
	for _, field := range []string{t.Name, t.ShortName, t.Mascot, fullName, t.Conference, t.Abbreviation} {
		if strings.Contains(strings.ToLower(strings.TrimSpace(field)), q) {
			return true
		}
	}
	return false
}

func isTeamPrefixMatch(t extService.SportTeamOption, q string) bool {
	if q == "" {
		return true
	}
	for _, field := range []string{t.Name, t.ShortName, t.Abbreviation} {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(field)), q) {
			return true
		}
	}
	return false
}

func filterTeamAutocompleteChoices(teams []extService.SportTeamOption, sport, query string) []*discordgo.ApplicationCommandOptionChoice {
	sportNorm := strings.ToLower(strings.TrimSpace(sport))
	if sportNorm == "" {
		return []*discordgo.ApplicationCommandOptionChoice{
			{
				Name:  "Select a sport first, then search teams",
				Value: subPickSportHintValue,
			},
		}
	}
	if sportNorm == "mma" {
		return []*discordgo.ApplicationCommandOptionChoice{
			{
				Name:  "UFC Main Event (toggle)",
				Value: models.UFCModeMainEvent,
			},
		}
	}

	q := strings.ToLower(strings.TrimSpace(query))
	prefixMatches := make([]*discordgo.ApplicationCommandOptionChoice, 0, 25)
	subMatches := make([]*discordgo.ApplicationCommandOptionChoice, 0, 25)

	for _, t := range teams {
		if !matchesTeamQuery(t, q) {
			continue
		}
		val := strings.TrimSpace(t.ID)
		if val == "" {
			val = strings.TrimSpace(t.Name)
		}
		choice := &discordgo.ApplicationCommandOptionChoice{
			Name:  formatTeamChoiceLabel(sportNorm, t),
			Value: truncateRunes(val, 100),
		}
		if q != "" && isTeamPrefixMatch(t, q) {
			prefixMatches = append(prefixMatches, choice)
		} else {
			subMatches = append(subMatches, choice)
		}
		if len(prefixMatches) >= 25 {
			break
		}
	}

	choices := prefixMatches
	for _, c := range subMatches {
		if len(choices) >= 25 {
			break
		}
		choices = append(choices, c)
	}
	return choices
}

// HandleTeamSubscribeAutocomplete serves team suggestions for `/subscribe-to-team team:...`.
func HandleTeamSubscribeAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	if data.Name != "subscribe-to-team" {
		return
	}

	var sport, typed, focusedName string
	for _, opt := range data.Options {
		switch opt.Name {
		case "sport":
			sport = strings.ToLower(strings.TrimSpace(opt.StringValue()))
		case "team":
			if opt.Focused {
				focusedName = opt.Name
				typed = strings.TrimSpace(opt.StringValue())
			}
		}
	}
	if focusedName != "team" {
		return
	}

	var teams []extService.SportTeamOption
	if sport != "" && sport != "mma" {
		var err error
		teams, err = extService.GetSubscriptionTeams(sport)
		if err != nil {
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionApplicationCommandAutocompleteResult,
				Data: &discordgo.InteractionResponseData{Choices: []*discordgo.ApplicationCommandOptionChoice{}},
			})
			return
		}
	}

	choices := filterTeamAutocompleteChoices(teams, sport, typed)
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
}

func resolveTeamOption(teams []extService.SportTeamOption, query string) (*extService.SportTeamOption, []extService.SportTeamOption) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	// 1. Exact ID match (what autocomplete submits as Value).
	for idx := range teams {
		if id := strings.TrimSpace(teams[idx].ID); id != "" && strings.EqualFold(id, q) {
			t := teams[idx]
			return &t, nil
		}
	}

	// 2. Exact match on Name, ShortName, Name+Mascot, or Abbreviation.
	for idx := range teams {
		t := teams[idx]
		fullName := strings.TrimSpace(t.Name + " " + t.Mascot)
		for _, candidate := range []string{t.Name, t.ShortName, fullName, t.Abbreviation} {
			if c := strings.TrimSpace(candidate); c != "" && strings.EqualFold(c, q) {
				matched := t
				return &matched, nil
			}
		}
	}

	// 3. Canonical college alias match (e.g. "UConn" <-> "Connecticut").
	if wantKey := extService.CanonicalCollegeTeamKey(q); wantKey != "" {
		for idx := range teams {
			t := teams[idx]
			if !strings.EqualFold(t.Sport, "college") {
				continue
			}
			if extService.CanonicalCollegeTeamKey(t.Name) == wantKey || extService.CanonicalCollegeTeamKey(t.ShortName) == wantKey {
				matched := t
				return &matched, nil
			}
		}
	}

	// 4. Substring search across all searchable fields.
	qLower := strings.ToLower(q)
	var matches []extService.SportTeamOption
	for _, t := range teams {
		if matchesTeamQuery(t, qLower) {
			matches = append(matches, t)
		}
	}
	if len(matches) == 1 {
		matched := matches[0]
		return &matched, nil
	}
	return nil, matches
}

func subscriptionSettingsPortalComponents(guildID string) []discordgo.MessageComponent {
	portalURL := fmt.Sprintf("%s/?guild=%s&tab=settings", common.ResolveWebPortalURL(), guildID)
	return common.PortalLaunchButtons(portalURL)
}

func formatGuildSubscriptionsSummary(db *gorm.DB, guildID string) (string, []models.GuildSportSubscription) {
	var subs []models.GuildSportSubscription
	db.Where("guild_id = ?", guildID).Order("sport ASC, id ASC").Find(&subs)
	if len(subs) == 0 {
		return "No active sports subscriptions yet.", subs
	}
	var b strings.Builder
	for _, sub := range subs {
		b.WriteString(fmt.Sprintf("• **%s**: %s\n", extService.SubscriptionSportLabel(sub.Sport), sub.TeamName))
	}
	return b.String(), subs
}

func TeamSubscriptionMessage(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command (Admin only).",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if !guild.HasPremiumAccess() {
		common.SendPremiumRequired(s, i, db, guild)
		return
	}

	sport := ""
	teamQuery := ""
	for _, opt := range i.ApplicationCommandData().Options {
		switch opt.Name {
		case "sport":
			sport = strings.ToLower(strings.TrimSpace(opt.StringValue()))
		case "team":
			teamQuery = strings.TrimSpace(opt.StringValue())
		}
	}

	if sport == "" {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content:    "Please select a sport and team to subscribe to. Manage or remove existing subscriptions in the Discord App or web portal:",
				Components: subscriptionSettingsPortalComponents(i.GuildID),
				Flags:      discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	// UFC / MMA is a single Main Event Only toggle.
	if sport == "mma" {
		var existing models.GuildSportSubscription
		err := db.Where("guild_id = ? AND sport = 'mma'", i.GuildID).First(&existing).Error
		if err == nil && existing.ID > 0 {
			_ = guildService.RemoveGuildSportSubscription(db, i.GuildID, existing.ID)
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content:    "🥊 **UFC Main Event** auto-betting has been **disabled** for this server.",
					Components: subscriptionSettingsPortalComponents(i.GuildID),
					Flags:      discordgo.MessageFlagsEphemeral,
				},
			})
			return
		}
		if _, addErr := guildService.AddGuildSportSubscription(db, i.GuildID, "mma", models.UFCModeMainEvent, models.UFCMainEventLabel, ""); addErr != nil {
			common.SendError(s, i, addErr, db)
			return
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content:    "🥊 **UFC Main Event** auto-betting is now **enabled**! Main Event Moneyline bets will auto-post to your Betting Payout Channel before each UFC card.",
				Components: subscriptionSettingsPortalComponents(i.GuildID),
				Flags:      discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	teams, err := extService.GetSubscriptionTeams(sport)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if len(teams) == 0 {
		common.SendError(s, i, fmt.Errorf("no teams available for %s", sport), db)
		return
	}

	if teamQuery != "" {
		exact, matches := resolveTeamOption(teams, teamQuery)
		if exact != nil {
			teamID := strings.TrimSpace(exact.ID)
			if teamID == "" {
				teamID = exact.Name
			}
			if _, addErr := guildService.AddGuildSportSubscription(db, i.GuildID, sport, teamID, exact.Name, exact.LogoURL); addErr != nil {
				_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{
						Content:    fmt.Sprintf("⚠️ %v", addErr),
						Components: subscriptionSettingsPortalComponents(i.GuildID),
						Flags:      discordgo.MessageFlagsEphemeral,
					},
				})
				return
			}
			summary, _ := formatGuildSubscriptionsSummary(db, i.GuildID)
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: fmt.Sprintf("✅ Subscribed to **%s** (%s)!\n\n**Active Subscriptions:**\n%s",
						exact.Name, extService.SubscriptionSportLabel(sport), summary),
					Components: subscriptionSettingsPortalComponents(i.GuildID),
					Flags:      discordgo.MessageFlagsEphemeral,
				},
			})
			return
		}
		if len(matches) == 0 {
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: fmt.Sprintf("No **%s** team found matching %q. Please select a team from the autocomplete suggestions.",
						extService.SubscriptionSportLabel(sport), teamQuery),
					Flags: discordgo.MessageFlagsEphemeral,
				},
			})
			return
		}
		teams = matches
	}

	teamMap := make(map[string]extService.SportTeamOption, len(teams))
	selectOptions := make([]discordgo.SelectMenuOption, 0, len(teams))
	for _, t := range teams {
		val := strings.TrimSpace(t.ID)
		if val == "" {
			val = strings.TrimSpace(t.Name)
		}
		val = truncateRunes(val, 100)
		teamMap[val] = t
		desc := strings.TrimSpace(t.Mascot)
		if sport == "college" {
			conf := strings.TrimSpace(t.Conference)
			switch {
			case desc != "" && conf != "":
				desc = fmt.Sprintf("%s %s • %s", t.Name, desc, conf)
			case desc != "":
				desc = fmt.Sprintf("%s %s", t.Name, desc)
			case conf != "":
				desc = conf
			default:
				desc = extService.SubscriptionSportLabel(sport)
			}
		} else if desc == "" {
			desc = extService.SubscriptionSportLabel(sport)
		}
		desc = truncateRunes(desc, 100)
		label := truncateRunes(t.Name, 100)
		selectOptions = append(selectOptions, discordgo.SelectMenuOption{
			Label:       label,
			Value:       val,
			Description: desc,
		})
	}

	var pages [][]discordgo.SelectMenuOption
	for idx := 0; idx < len(selectOptions); idx += 25 {
		end := idx + 25
		if end > len(selectOptions) {
			end = len(selectOptions)
		}
		pages = append(pages, selectOptions[idx:end])
	}

	sessionID := i.Interaction.ID
	storeTeamSubSession(sessionID, teamSubPickerSession{
		Sport: sport,
		Pages: pages,
		Teams: teamMap,
	})

	minValues := 1
	currentPage := 0
	promptText := fmt.Sprintf("Select a **%s** team to subscribe to (up to %d per sport) — Page %d/%d *(tip: use the `team` option to search)*:",
		extService.SubscriptionSportLabel(sport), models.MaxTeamSubsPerSport, currentPage+1, len(pages))
	if teamQuery != "" {
		promptText = fmt.Sprintf("Multiple **%s** teams matched %q — pick one below (Page %d/%d):",
			extService.SubscriptionSportLabel(sport), teamQuery, currentPage+1, len(pages))
	}
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: promptText,
			Flags:   discordgo.MessageFlagsEphemeral,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("subscribe_to_team_submit_%s", sessionID),
							Placeholder: "Select a team",
							MinValues:   &minValues,
							MaxValues:   1,
							Options:     pages[currentPage],
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Previous",
							CustomID: fmt.Sprintf("subscribe_to_team_previous_page_0_%s", sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: true,
						},
						discordgo.Button{
							Label:    "Next",
							CustomID: fmt.Sprintf("subscribe_to_team_next_page_0_%s", sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: len(pages) <= 1,
						},
					},
				},
			},
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
	}
}

func HandlePagination(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Type != discordgo.InteractionMessageComponent {
		return nil
	}

	var rest string
	delta := 0
	if strings.HasPrefix(customID, "subscribe_to_team_previous_page_") {
		rest = strings.TrimPrefix(customID, "subscribe_to_team_previous_page_")
		delta = -1
	} else if strings.HasPrefix(customID, "subscribe_to_team_next_page_") {
		rest = strings.TrimPrefix(customID, "subscribe_to_team_next_page_")
		delta = 1
	} else {
		return fmt.Errorf("invalid subscription pagination ID")
	}

	parts := strings.SplitN(rest, "_", 2)
	if len(parts) != 2 {
		return fmt.Errorf("session expired — manage team subscriptions from the web dashboard Settings tab")
	}
	currentPage, _ := strconv.Atoi(parts[0])
	sessionID := parts[1]
	currentPage += delta

	sess, ok := getTeamSubSession(sessionID)
	if !ok || len(sess.Pages) == 0 {
		return fmt.Errorf("session expired — manage team subscriptions from the web dashboard Settings tab")
	}

	if currentPage < 0 {
		currentPage = 0
	}
	if currentPage >= len(sess.Pages) {
		currentPage = len(sess.Pages) - 1
	}

	minValues := 1
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Select a **%s** team to subscribe to (up to %d per sport) — Page %d/%d:",
				extService.SubscriptionSportLabel(sess.Sport), models.MaxTeamSubsPerSport, currentPage+1, len(sess.Pages)),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("subscribe_to_team_submit_%s", sessionID),
							Placeholder: "Select a team",
							MinValues:   &minValues,
							MaxValues:   1,
							Options:     sess.Pages[currentPage],
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Previous",
							CustomID: fmt.Sprintf("subscribe_to_team_previous_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == 0,
						},
						discordgo.Button{
							Label:    "Next",
							CustomID: fmt.Sprintf("subscribe_to_team_next_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == len(sess.Pages)-1,
						},
					},
				},
			},
		},
	})
}

func HandleTeamSubscribeSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		return fmt.Errorf("admin permission required")
	}
	if len(i.MessageComponentData().Values) == 0 {
		return fmt.Errorf("no team selected")
	}
	selectedVal := i.MessageComponentData().Values[0]

	sessionID := strings.TrimPrefix(customID, "subscribe_to_team_submit_")
	sess, ok := getTeamSubSession(sessionID)
	deleteTeamSubSession(sessionID)

	sport := "college"
	teamID := selectedVal
	teamName := selectedVal
	logoURL := ""
	if ok {
		sport = sess.Sport
		if team, found := sess.Teams[selectedVal]; found {
			teamID = team.ID
			teamName = team.Name
			logoURL = team.LogoURL
		}
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	if !guild.HasPremiumAccess() {
		common.SendPremiumRequired(s, i, db, guild)
		return nil
	}

	if _, err := guildService.AddGuildSportSubscription(db, i.GuildID, sport, teamID, teamName, logoURL); err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    fmt.Sprintf("⚠️ %v", err),
				Components: subscriptionSettingsPortalComponents(i.GuildID),
			},
		})
	}

	summary, _ := formatGuildSubscriptionsSummary(db, i.GuildID)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("✅ Subscribed to **%s** (%s)!\n\n**Active Subscriptions:**\n%s", teamName, extService.SubscriptionSportLabel(sport), summary),
			Components: subscriptionSettingsPortalComponents(i.GuildID),
		},
	})
}

func HandleTeamSubscribeRemove(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) error {
	if !common.IsAdmin(s, i) {
		return fmt.Errorf("admin permission required")
	}
	if len(i.MessageComponentData().Values) == 0 {
		return fmt.Errorf("no subscription selected")
	}
	subID, err := strconv.ParseUint(i.MessageComponentData().Values[0], 10, 64)
	if err != nil {
		return fmt.Errorf("invalid subscription ID")
	}
	if err := guildService.RemoveGuildSportSubscription(db, i.GuildID, uint(subID)); err != nil {
		return err
	}

	summary, _ := formatGuildSubscriptionsSummary(db, i.GuildID)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("🗑️ Subscription removed.\n\n**Active Subscriptions:**\n%s", summary),
			Embeds:     []*discordgo.MessageEmbed{},
			Components: subscriptionSettingsPortalComponents(i.GuildID),
		},
	})
}

func HandleStartPremiumTrialButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) error {
	if !common.IsAdmin(s, i) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Only a server administrator can activate the 14-day Premium trial.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	endsAt, err := guildService.StartPremiumTrial(db, guild)
	if err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    fmt.Sprintf("⚠️ %v", err),
				Embeds:     []*discordgo.MessageEmbed{},
				Components: []discordgo.MessageComponent{},
			},
		})
	}

	embed := &discordgo.MessageEmbed{
		Title: "🎉 14-Day All-Sports Premium Trial Activated!",
		Description: fmt.Sprintf(
			"Your server now has full access to automated **NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB** betting until **%s**.\n\n"+
				"• Run `/sports-bet` to post live spreads & moneylines\n" +
				"• Open `/config` → **Settings → Betting** to set up automatic team & UFC Main Event bets!",
			endsAt.Format("Jan 2, 2006"),
		),
		Color: 0x57F287,
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: subscriptionSettingsPortalComponents(i.GuildID),
		},
	})
}
