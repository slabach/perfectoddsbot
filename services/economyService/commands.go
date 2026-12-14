package economyService

import (
	"errors"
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

func HandleDailyCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	loc := i18n.InteractionLocale(i, guild)
	if i.Member == nil || i.Member.User == nil {
		respondEphemeral(s, i, "❌ Could not identify Discord user.")
		return
	}
	userID := i.Member.User.ID
	username := common.GetUsernameFromUser(i.Member.User)

	res, err := ClaimDaily(db, guild, userID, username)
	if err != nil {
		status, _ := GetDailyStatus(db, guild, userID)
		if err == ErrDailyAlreadyClaimed && status != nil {
			msg := i18n.T(loc, "economy.daily_already", map[string]any{
				"streak": status.CurrentStreak,
				"next":   common.FormatCurrency(guild, status.NextReward),
			})
			respondEphemeral(s, i, msg)
			return
		}
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", err))
		return
	}

	desc := i18n.T(loc, "economy.daily_received", map[string]any{"amount": common.FormatCurrency(guild, res.Reward)})
	if res.MilestoneBonus > 0 {
		desc += "\n" + i18n.T(loc, "economy.daily_milestone", map[string]any{"amount": common.FormatCurrency(guild, res.MilestoneBonus)})
	}
	if res.FreezeConsumed {
		desc += "\n" + i18n.T(loc, "economy.daily_freeze")
	} else if res.StreakReset {
		desc += "\n" + i18n.T(loc, "economy.daily_reset")
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "economy.daily_title", map[string]any{"day": res.NewStreak}),
		Description: desc,
		Color:       0x10b981,
		Fields: []*discordgo.MessageEmbedField{
			{Name: i18n.T(loc, "economy.daily_field_streak"), Value: i18n.T(loc, "economy.daily_streak_val", map[string]any{"days": res.NewStreak}), Inline: true},
			{Name: i18n.T(loc, "economy.daily_field_balance"), Value: common.FormatCurrency(guild, res.NewBalance), Inline: true},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: i18n.T(loc, "economy.daily_footer"),
		},
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
}

func HandleTipCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	userLoc := i18n.InteractionLocale(i, guild)
	guildLoc := i18n.GuildLocale(guild)
	if i.Member == nil || i.Member.User == nil {
		return
	}
	fromUser := i.Member.User
	fromName := common.GetUsernameFromUser(fromUser)

	var targetUser *discordgo.User
	var amount int64
	for _, opt := range i.ApplicationCommandData().Options {
		switch opt.Name {
		case "user":
			targetUser = opt.UserValue(s)
		case "amount":
			amount = opt.IntValue()
		}
	}
	if targetUser == nil {
		respondEphemeral(s, i, i18n.T(userLoc, "economy.tip_select_user"))
		return
	}
	toName := common.GetUsernameFromUser(targetUser)

	res, err := TransferPoints(db, guild, fromUser.ID, fromName, targetUser.ID, toName, targetUser.Bot, float64(amount))
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", err))
		return
	}

	embed := &discordgo.MessageEmbed{
		Title: i18n.T(guildLoc, "economy.tip_title"),
		Description: i18n.T(guildLoc, "economy.tip_desc", map[string]any{
			"from":   fromUser.ID,
			"to":     targetUser.ID,
			"amount": common.FormatCurrency(guild, res.Amount),
		}),
		Color: 0x3b82f6,
		Fields: []*discordgo.MessageEmbedField{
			{Name: i18n.T(guildLoc, "economy.tip_sender_bal"), Value: common.FormatCurrency(guild, res.FromBalance), Inline: true},
			{Name: i18n.T(guildLoc, "economy.tip_recipient_bal"), Value: common.FormatCurrency(guild, res.ToBalance), Inline: true},
		},
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
}

func HandleDuelCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	userLoc := i18n.InteractionLocale(i, guild)
	guildLoc := i18n.GuildLocale(guild)
	if i.Member == nil || i.Member.User == nil {
		return
	}
	challenger := i.Member.User
	challengerName := common.GetUsernameFromUser(challenger)

	var opponent *discordgo.User
	var wager int64
	gameType := models.DuelGameCoinFlip
	for _, opt := range i.ApplicationCommandData().Options {
		switch opt.Name {
		case "user":
			opponent = opt.UserValue(s)
		case "amount":
			wager = opt.IntValue()
		case "game":
			gameType = opt.StringValue()
		}
	}
	if opponent == nil {
		respondEphemeral(s, i, i18n.T(userLoc, "economy.duel_select_user"))
		return
	}
	opponentName := common.GetUsernameFromUser(opponent)

	challenge, err := CreateDuelChallenge(
		db, guild, i.ChannelID,
		challenger.ID, challengerName,
		opponent.ID, opponentName, opponent.Bot,
		gameType, float64(wager),
	)
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", err))
		return
	}

	embed := &discordgo.MessageEmbed{
		Title: i18n.T(guildLoc, "economy.duel_title"),
		Description: i18n.T(guildLoc, "economy.duel_desc", map[string]any{
			"challenger": challenger.ID,
			"opponent":   opponent.ID,
			"game":       DuelGameLabel(challenge.GameType),
			"wager":      common.FormatCurrency(guild, challenge.Wager),
		}),
		Color: 0xf59e0b,
		Footer: &discordgo.MessageEmbedFooter{
			Text: i18n.T(guildLoc, "economy.duel_footer"),
		},
	}
	comps := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    i18n.T(guildLoc, "economy.duel_accept"),
					Style:    discordgo.SuccessButton,
					CustomID: fmt.Sprintf("duel_accept_%d", challenge.ID),
				},
				discordgo.Button{
					Label:    i18n.T(guildLoc, "economy.duel_decline"),
					Style:    discordgo.DangerButton,
					CustomID: fmt.Sprintf("duel_decline_%d", challenge.ID),
				},
			},
		},
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("<@%s>", opponent.ID),
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		},
	})
}

func HandleDuelInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	userLoc := i18n.InteractionLocale(i, guild)
	guildLoc := i18n.GuildLocale(guild)
	if i.Member == nil || i.Member.User == nil {
		respondEphemeral(s, i, "❌ Could not identify Discord user.")
		return nil
	}
	actorID := i.Member.User.ID
	actorName := common.GetUsernameFromUser(i.Member.User)

	if strings.HasPrefix(customID, "duel_accept_") || strings.HasPrefix(customID, "duel_decline_") {
		accept := strings.HasPrefix(customID, "duel_accept_")
		idStr := strings.TrimPrefix(customID, "duel_accept_")
		if !accept {
			idStr = strings.TrimPrefix(customID, "duel_decline_")
		}
		challengeID, pErr := strconv.ParseUint(idStr, 10, 64)
		if pErr != nil {
			return nil
		}

		res, aErr := AcceptOrDeclineDuel(db, guild, uint(challengeID), actorID, actorName, accept)
		if aErr != nil {
			if errors.Is(aErr, ErrDuelExpired) {
				return respondDuelExpiredUpdate(s, i, aErr)
			}
			respondEphemeral(s, i, fmt.Sprintf("❌ %v", aErr))
			return nil
		}

		d := res.Challenge
		switch res.Outcome {
		case "declined":
			embed := &discordgo.MessageEmbed{
				Title: i18n.T(guildLoc, "economy.duel_declined_title"),
				Description: i18n.T(guildLoc, "economy.duel_declined_desc", map[string]any{
					"actor":      actorID,
					"game":       DuelGameLabel(d.GameType),
					"challenger": d.ChallengerDiscordID,
				}),
				Color: 0x6b7280,
			}
			return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseUpdateMessage,
				Data: &discordgo.InteractionResponseData{
					Content:    "",
					Embeds:     []*discordgo.MessageEmbed{embed},
					Components: []discordgo.MessageComponent{},
				},
			})

		case "picking":
			embed := &discordgo.MessageEmbed{
				Title: i18n.T(guildLoc, "economy.duel_rps_title"),
				Description: i18n.T(guildLoc, "economy.duel_rps_desc", map[string]any{
					"c":     d.ChallengerDiscordID,
					"o":     *d.OpponentDiscordID,
					"wager": common.FormatCurrency(guild, d.Wager),
				}),
				Color: 0x8b5cf6,
			}
			comps := []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{Label: i18n.T(guildLoc, "economy.duel_rps_rock"), Style: discordgo.PrimaryButton, CustomID: fmt.Sprintf("duel_rps_%d_rock", d.ID)},
						discordgo.Button{Label: i18n.T(guildLoc, "economy.duel_rps_paper"), Style: discordgo.PrimaryButton, CustomID: fmt.Sprintf("duel_rps_%d_paper", d.ID)},
						discordgo.Button{Label: i18n.T(guildLoc, "economy.duel_rps_scissors"), Style: discordgo.PrimaryButton, CustomID: fmt.Sprintf("duel_rps_%d_scissors", d.ID)},
					},
				},
			}
			return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseUpdateMessage,
				Data: &discordgo.InteractionResponseData{
					Content:    "",
					Embeds:     []*discordgo.MessageEmbed{embed},
					Components: comps,
				},
			})

		default:
			embed := buildCompletedDuelEmbed(guild, d, res.Outcome, res.Summary)
			return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseUpdateMessage,
				Data: &discordgo.InteractionResponseData{
					Content:    "",
					Embeds:     []*discordgo.MessageEmbed{embed},
					Components: []discordgo.MessageComponent{},
				},
			})
		}
	}

	if strings.HasPrefix(customID, "duel_rps_") {
		rest := strings.TrimPrefix(customID, "duel_rps_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) != 2 {
			return nil
		}
		challengeID, pErr := strconv.ParseUint(parts[0], 10, 64)
		if pErr != nil {
			return nil
		}
		move := parts[1]

		res, rErr := SubmitRPSMove(db, guild, uint(challengeID), actorID, move)
		if rErr != nil {
			if errors.Is(rErr, ErrDuelExpired) || errors.Is(rErr, ErrDuelChallengerFunds) || errors.Is(rErr, ErrDuelOpponentFunds) {
				return respondDuelExpiredUpdate(s, i, rErr)
			}
			respondEphemeral(s, i, fmt.Sprintf("❌ %v", rErr))
			return nil
		}
		if res.AlreadyMoved {
			respondEphemeral(s, i, i18n.T(userLoc, "economy.duel_already_moved"))
			return nil
		}
		if !res.ReadyToResolve {
			respondEphemeral(s, i, i18n.T(userLoc, "economy.duel_locked", map[string]any{"move": rpsEmoji(move)}))
			return nil
		}

		embed := buildCompletedDuelEmbed(guild, res.Challenge, res.Outcome, res.Summary)
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    "",
				Embeds:     []*discordgo.MessageEmbed{embed},
				Components: []discordgo.MessageComponent{},
			},
		})
	}

	return nil
}

func buildCompletedDuelEmbed(guild *models.Guild, d *models.DuelChallenge, outcome, summary string) *discordgo.MessageEmbed {
	loc := i18n.GuildLocale(guild)
	color := 0x10b981
	resultLine := ""
	switch outcome {
	case "tie":
		color = 0x6b7280
		resultLine = i18n.T(loc, "economy.duel_tie", map[string]any{"wager": common.FormatCurrency(guild, d.Wager)})
	case "challenger":
		resultLine = i18n.T(loc, "economy.duel_winner", map[string]any{"winner": d.ChallengerDiscordID, "wager": common.FormatCurrency(guild, d.Wager)})
	case "opponent":
		oppID := ""
		if d.OpponentDiscordID != nil {
			oppID = *d.OpponentDiscordID
		}
		resultLine = i18n.T(loc, "economy.duel_winner", map[string]any{"winner": oppID, "wager": common.FormatCurrency(guild, d.Wager)})
	}
	return &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "economy.duel_complete_title", map[string]any{"game": DuelGameLabel(d.GameType)}),
		Description: fmt.Sprintf("%s\n\n%s", summary, resultLine),
		Color:       color,
	}
}

func respondDuelExpiredUpdate(s *discordgo.Session, i *discordgo.InteractionCreate, err error) error {
	title := "❌ Duel Cancelled"
	if errors.Is(err, ErrDuelExpired) {
		title = "⏱️ Duel Expired"
	}
	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: fmt.Sprintf("❌ %v", err),
		Color:       0x6b7280,
	}
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "",
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{},
		},
	})
}

func respondEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	if s == nil || i == nil {
		return
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}
