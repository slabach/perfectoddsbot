package interactionService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func ResolveBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	betID, err := strconv.Atoi(strings.TrimPrefix(customID, "resolve_bet_"))
	if err != nil {
		return err
	}

	guild := resolveGuildForHelp(i, db)
	loc := i18n.InteractionLocale(i, guild)

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, i.GuildID).Error; err != nil || bet.ID == 0 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.err_not_found"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	allowed, permErr := canManageBetInteraction(s, i, db, bet)
	if permErr != nil {
		return permErr
	}
	if !allowed {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.resolve_not_authorized"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			return errors.New(fmt.Sprintf("Error sending unauthorized message: %v", err))
		}
		return nil
	}

	betService.LoadBetOptions(db, &bet)
	if bet.IsMultiOption() {
		normOpts := bet.NormalizedOptions()
		menuOpts := make([]discordgo.SelectMenuOption, 0, len(normOpts))
		for _, opt := range normOpts {
			label := strings.TrimSpace(opt.Label)
			if len([]rune(label)) > 100 {
				label = string([]rune(label)[:97]) + "..."
			}
			var optEmoji *discordgo.ComponentEmoji
			if opt.OptionNumber >= 1 && opt.OptionNumber <= 10 {
				optEmoji = &discordgo.ComponentEmoji{Name: common.OptionNumberEmoji(opt.OptionNumber)}
			}
			menuOpts = append(menuOpts, discordgo.SelectMenuOption{
				Label:       label,
				Value:       strconv.Itoa(opt.OptionNumber),
				Description: i18n.T(loc, "bet.odds_label", map[string]any{"odds": common.FormatOdds(float64(opt.Odds))}),
				Emoji:       optEmoji,
			})
		}
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "bet.resolve_select_prompt", map[string]any{"desc": bet.Description}),
				Flags:   discordgo.MessageFlagsEphemeral,
				Components: []discordgo.MessageComponent{
					discordgo.ActionsRow{
						Components: []discordgo.MessageComponent{
							discordgo.SelectMenu{
								MenuType:    discordgo.StringSelectMenu,
								CustomID:    fmt.Sprintf("resolve_bet_select_%d", betID),
								Placeholder: i18n.T(loc, "bet.resolve_select_placeholder"),
								Options:     menuOpts,
							},
						},
					},
				},
			},
		})
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			Title:    i18n.T(loc, "bet.resolve_modal_title"),
			CustomID: fmt.Sprintf("resolve_bet_confirm_%d", betID),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "winning_option",
							Label:       i18n.T(loc, "bet.resolve_modal_label"),
							Style:       discordgo.TextInputShort,
							Placeholder: "1 or 2",
							Required:    true,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return err
	}
	return nil
}
