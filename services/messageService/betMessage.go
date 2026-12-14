package messageService

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func CloseBetMessages(s *discordgo.Session, db *gorm.DB, bet models.Bet, title string) {
	loc := models.DefaultGuildLanguage
	if db != nil && bet.GuildID != "" {
		var g models.Guild
		if err := db.Select("language").Where("guild_id = ?", bet.GuildID).First(&g).Error; err == nil {
			loc = i18n.GuildLocale(&g)
		}
	}
	normOpts := bet.NormalizedOptions()
	fields := make([]*discordgo.MessageEmbedField, 0, len(normOpts))
	for _, opt := range normOpts {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:  fmt.Sprintf("%s %s", common.OptionNumberEmoji(opt.OptionNumber), opt.Label),
			Value: i18n.T(loc, "bet.odds_label", map[string]any{"odds": common.FormatOdds(float64(opt.Odds))}),
		})
	}
	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: bet.Description,
		Fields:      fields,
		Color:       0x3498db,
	}

	if bet.MessageID != nil {
		_, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         *bet.MessageID,
			Channel:    bet.ChannelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &[]discordgo.MessageComponent{},
		})
		if err != nil {
			log.Printf("Error closing Discord message for bet %d: %v", bet.ID, err)
		}
	}

	var secondaryMsgs []models.BetMessage
	if err := db.Where("active = 1 AND bet_id = ?", bet.ID).Find(&secondaryMsgs).Error; err != nil {
		log.Printf("Error finding secondary messages for bet %d: %v", bet.ID, err)
		return
	}

	for _, msg := range secondaryMsgs {
		msg.Active = false
		if err := db.Save(&msg).Error; err != nil {
			log.Printf("Error deactivating secondary message %d for bet %d: %v", msg.ID, bet.ID, err)
			continue
		}
		if msg.MessageID == nil {
			continue
		}
		_, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         *msg.MessageID,
			Channel:    msg.ChannelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &[]discordgo.MessageComponent{},
		})
		if err != nil {
			log.Printf("Error closing secondary Discord message for bet %d: %v", bet.ID, err)
		}
	}
}

func GetAllButtonList(s *discordgo.Session, i *discordgo.InteractionCreate, opt1 string, opt2 string, betId uint) []discordgo.MessageComponent {
	var buttons []discordgo.MessageComponent

	betButtons := GetBetButtons(opt1, opt2, betId)

	for _, betButton := range betButtons {
		buttons = append(buttons, betButton)
	}

	if common.IsAdmin(s, i) {
		resolveBtn := GetResolveButton(betId)
		lockBtn := GetLockButton(betId)
		buttons = append(buttons, lockBtn)
		buttons = append(buttons, resolveBtn)
	}

	return buttons
}

func GetBetOnlyButtonsList(opt1 string, opt2 string, betId uint) []discordgo.MessageComponent {
	var buttons []discordgo.MessageComponent

	betButtons := GetBetButtons(opt1, opt2, betId)

	for _, betButton := range betButtons {
		buttons = append(buttons, betButton)
	}

	return buttons
}

func GetBetButtons(opt1 string, opt2 string, betId uint) []discordgo.Button {
	return []discordgo.Button{
		{
			Label:    opt1,
			Style:    discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("bet_%d_option1", betId),
			Emoji: &discordgo.ComponentEmoji{
				Name: "🟡",
			},
		},
		{
			Label:    opt2,
			Style:    discordgo.SuccessButton,
			CustomID: fmt.Sprintf("bet_%d_option2", betId),
			Emoji: &discordgo.ComponentEmoji{
				Name: "🟡",
			},
		},
	}
}

func GetLockButton(betId uint) discordgo.Button {
	return GetLockButtonForLocale(betId, models.DefaultGuildLanguage)
}

func GetLockButtonForLocale(betId uint, locale string) discordgo.Button {
	return discordgo.Button{
		Label:    i18n.T(locale, "bet.btn_close"),
		Style:    discordgo.DangerButton,
		CustomID: fmt.Sprintf("lock_bet_%d", betId),
		Emoji: &discordgo.ComponentEmoji{
			Name: "🔒",
		},
	}
}

func GetResolveButton(betId uint) discordgo.Button {
	return GetResolveButtonForLocale(betId, models.DefaultGuildLanguage)
}

func GetResolveButtonForLocale(betId uint, locale string) discordgo.Button {
	return discordgo.Button{
		Label:    i18n.T(locale, "bet.btn_resolve"),
		Style:    discordgo.SecondaryButton,
		CustomID: fmt.Sprintf("resolve_bet_%d", betId),
		Emoji: &discordgo.ComponentEmoji{
			Name: "✅",
		},
	}
}

func clampRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}

func BuildBetResolutionEmbed(betDescription string, subtitle string, totalPayout float64, winners string, losers string) *discordgo.MessageEmbed {
	return BuildBetResolutionEmbedForLocale(betDescription, subtitle, totalPayout, winners, losers, models.DefaultGuildLanguage)
}

func BuildBetResolutionEmbedForLocale(betDescription string, subtitle string, totalPayout float64, winners string, losers string, locale string) *discordgo.MessageEmbed {
	loc := i18n.NormalizeLocale(locale)
	if winners == "" {
		winners = i18n.T(loc, "bet.resolved_no_winners")
	}
	if losers == "" {
		losers = i18n.T(loc, "bet.resolved_no_losers")
	}

	return &discordgo.MessageEmbed{
		Title:       clampRunes(i18n.T(loc, "bet.resolved_title", map[string]any{"desc": betDescription}), 256),
		Description: clampRunes(subtitle, 4096),
		Color:       0x57F287,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   i18n.T(loc, "bet.resolved_total_payout"),
				Value:  fmt.Sprintf("**%.1f** %s", totalPayout, i18n.T(loc, "common.pts")),
				Inline: true,
			},
			{
				Name:  i18n.T(loc, "bet.resolved_winners"),
				Value: clampRunes(winners, 1024),
			},
			{
				Name:  i18n.T(loc, "bet.resolved_losers"),
				Value: clampRunes(losers, 1024),
			},
		},
	}
}
