package interactionService

import (
	"encoding/json"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"strconv"
	"strings"
	"sync"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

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

func loadCollegeTeamOptions() ([]extService.SportTeamOption, error) {
	teamListResp, err := common.PFWrapper("https://api.perfectfall.com/school-list")
	if err != nil {
		return nil, err
	}
	defer teamListResp.Body.Close()

	var teamList external.TeamList
	if err := json.NewDecoder(teamListResp.Body).Decode(&teamList); err != nil {
		return nil, err
	}

	out := make([]extService.SportTeamOption, 0, len(teamList))
	for _, team := range teamList {
		name := strings.TrimSpace(team.Name)
		if name == "" {
			continue
		}
		out = append(out, extService.SportTeamOption{
			ID:           name,
			Name:         name,
			ShortName:    name,
			Mascot:       strings.TrimSpace(team.Mascot),
			Conference:   strings.TrimSpace(team.Conference),
			Abbreviation: strings.TrimSpace(team.Abbreviation),
			LogoURL:      strings.TrimSpace(team.LogoURL),
			Sport:        "college",
		})
	}
	return out, nil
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
	if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
		sport = strings.ToLower(strings.TrimSpace(opts[0].StringValue()))
	}

	// If no sport option was provided, show current subscriptions + a removal dropdown (or tip to pass sport).
	if sport == "" {
		summary, subs := formatGuildSubscriptionsSummary(db, i.GuildID)
		embed := &discordgo.MessageEmbed{
			Title:       "🏟️ Server Sports Auto-Bet Subscriptions",
			Description: summary + "\nUse `/subscribe-to-team sport:<sport>` to add a team (up to 2 per team sport) or toggle UFC Main Events, or manage everything in `/config` → **Settings**.",
			Color:       0x3498db,
		}
		var components []discordgo.MessageComponent
		if len(subs) > 0 {
			minVals := 1
			removeOpts := make([]discordgo.SelectMenuOption, 0, len(subs))
			for _, sub := range subs {
				removeOpts = append(removeOpts, discordgo.SelectMenuOption{
					Label:       fmt.Sprintf("Remove: %s (%s)", sub.TeamName, strings.ToUpper(sub.Sport)),
					Value:       strconv.FormatUint(uint64(sub.ID), 10),
					Description: extService.SubscriptionSportLabel(sub.Sport),
				})
				if len(removeOpts) == 25 {
					break
				}
			}
			components = append(components, discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{
					discordgo.SelectMenu{
						MenuType:    discordgo.StringSelectMenu,
						CustomID:    "sub_remove_select",
						Placeholder: "Remove an existing subscription...",
						MinValues:   &minVals,
						MaxValues:   1,
						Options:     removeOpts,
					},
				},
			})
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds:     []*discordgo.MessageEmbed{embed},
				Components: components,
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
					Content: "🥊 **UFC Main Event** auto-betting has been **disabled** for this server.",
					Flags:   discordgo.MessageFlagsEphemeral,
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
				Content: "🥊 **UFC Main Event** auto-betting is now **enabled**! Main Event Moneyline bets will auto-post to your Betting Payout Channel before each UFC card.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	var teams []extService.SportTeamOption
	if sport == "college" {
		teams, err = loadCollegeTeamOptions()
	} else {
		teams, err = extService.GetESPNTeams(sport)
	}
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if len(teams) == 0 {
		common.SendError(s, i, fmt.Errorf("no teams available for %s", sport), db)
		return
	}

	teamMap := make(map[string]extService.SportTeamOption, len(teams))
	selectOptions := make([]discordgo.SelectMenuOption, 0, len(teams))
	for _, t := range teams {
		val := t.ID
		if val == "" {
			val = t.Name
		}
		teamMap[val] = t
		desc := strings.TrimSpace(t.Mascot)
		if desc == "" {
			desc = extService.SubscriptionSportLabel(sport)
		} else if sport == "college" {
			desc = fmt.Sprintf("%s %s", t.Name, t.Mascot)
		}
		if len(desc) > 100 {
			desc = desc[:97] + "..."
		}
		label := t.Name
		if len(label) > 100 {
			label = label[:97] + "..."
		}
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
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Select a **%s** team to subscribe to (up to %d per sport) — Page %d/%d:",
				extService.SubscriptionSportLabel(sport), models.MaxTeamSubsPerSport, currentPage+1, len(pages)),
			Flags: discordgo.MessageFlagsEphemeral,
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
		return fmt.Errorf("session expired — please run `/subscribe-to-team` again")
	}
	currentPage, _ := strconv.Atoi(parts[0])
	sessionID := parts[1]
	currentPage += delta

	sess, ok := getTeamSubSession(sessionID)
	if !ok || len(sess.Pages) == 0 {
		return fmt.Errorf("session expired — please run `/subscribe-to-team` again")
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
				Components: []discordgo.MessageComponent{},
			},
		})
	}

	summary, _ := formatGuildSubscriptionsSummary(db, i.GuildID)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("✅ Subscribed to **%s** (%s)!\n\n**Active Subscriptions:**\n%s", teamName, extService.SubscriptionSportLabel(sport), summary),
			Components: []discordgo.MessageComponent{},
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
			Components: []discordgo.MessageComponent{},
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
				"• Run `/sports-bet` to post live spreads & moneylines\n"+
				"• Run `/subscribe-to-team` (or open `/config` → **Settings**) to set up automatic team & UFC Main Event bets!",
			endsAt.Format("Jan 2, 2006"),
		),
		Color: 0x57F287,
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{},
		},
	})
}
