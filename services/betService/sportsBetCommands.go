package betService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type sportsPickerSession struct {
	Sport string
	Pages [][]discordgo.SelectMenuOption
}

var (
	sportsPickerSessions   = make(map[string]sportsPickerSession)
	sportsPickerSessionsMu sync.RWMutex
)

func GetSportsPickerSession(sessionID string) (string, [][]discordgo.SelectMenuOption, bool) {
	sportsPickerSessionsMu.RLock()
	defer sportsPickerSessionsMu.RUnlock()
	sess, ok := sportsPickerSessions[sessionID]
	return sess.Sport, sess.Pages, ok
}

func CleanupSportsPickerSession(sessionID string) {
	sportsPickerSessionsMu.Lock()
	defer sportsPickerSessionsMu.Unlock()
	delete(sportsPickerSessions, sessionID)
}

// CreateSportsBetSelector handles `/sports-bet sport:<choice>` by deferring and displaying
// a paginated Discord dropdown of upcoming games/fights with posted odds.
func CreateSportsBetSelector(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, sportKey string) {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		common.SendError(s, i, fmt.Errorf("unsupported sport: %s", sportKey), db)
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

	if cfg.Key == "cfb" && !extService.IsCFBInSeason(nowUTC()) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "College Football is currently in the offseason (Aug–Feb). Try NFL, NBA, MLB, NHL, EPL, CBB, or UFC!",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	games, err := ListUpcomingSportsGames(db, i.GuildID, cfg.Key, false)
	if err != nil {
		msg := fmt.Sprintf("Failed to load upcoming %s matchups: %v", cfg.DisplayName, err)
		_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg})
		return
	}

	var selectOptions []discordgo.SelectMenuOption
	for _, g := range games {
		var label string
		if cfg.IsCombat {
			prefix := ""
			if g.IsMainEvent {
				prefix = "★ Main Event: "
			}
			label = fmt.Sprintf("%s%s vs %s", prefix, g.HomeTeam, g.AwayTeam)
		} else if cfg.IsSoccer {
			label = fmt.Sprintf("%s vs %s", g.HomeTeam, g.AwayTeam)
		} else {
			label = fmt.Sprintf("%s @ %s", g.AwayTeam, g.HomeTeam)
		}
		label = truncateRunes(label, 100)

		desc := g.FormattedSpread
		if desc == "" {
			desc = "Line available"
		}
		if cfg.IsCombat && g.EventName != "" {
			desc = fmt.Sprintf("%s • %s", g.EventName, desc)
		}
		desc = truncateRunes(desc, 100)

		val := g.GameID
		if g.CompetitionID != "" {
			val = g.GameID + ":" + g.CompetitionID
		}

		selectOptions = append(selectOptions, discordgo.SelectMenuOption{
			Label:       label,
			Value:       val,
			Description: desc,
		})
	}

	if len(selectOptions) == 0 {
		msg := fmt.Sprintf("There are no upcoming %s games with posted odds right now.", cfg.DisplayName)
		_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg})
		return
	}

	sessionID := i.Interaction.ID
	var pages [][]discordgo.SelectMenuOption
	for idx := 0; idx < len(selectOptions); idx += 25 {
		end := idx + 25
		if end > len(selectOptions) {
			end = len(selectOptions)
		}
		pages = append(pages, selectOptions[idx:end])
	}

	sportsPickerSessionsMu.Lock()
	sportsPickerSessions[sessionID] = sportsPickerSession{Sport: cfg.Key, Pages: pages}
	sportsPickerSessionsMu.Unlock()

	minValues := 1
	currentPage := 0
	content := fmt.Sprintf("Select a **%s** matchup (Page %d/%d):", cfg.DisplayName, currentPage+1, len(pages))
	components := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					MenuType:    discordgo.StringSelectMenu,
					CustomID:    fmt.Sprintf("sports_bet_submit_%s_%s", cfg.Key, sessionID),
					Placeholder: fmt.Sprintf("Select a %s matchup", cfg.DisplayName),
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
					CustomID: fmt.Sprintf("sports_bet_prev_%d_%s", currentPage, sessionID),
					Style:    discordgo.PrimaryButton,
					Disabled: true,
				},
				discordgo.Button{
					Label:    "Next",
					CustomID: fmt.Sprintf("sports_bet_next_%d_%s", currentPage, sessionID),
					Style:    discordgo.PrimaryButton,
					Disabled: len(pages) <= 1,
				},
				discordgo.Button{
					Label:    "Cancel",
					CustomID: fmt.Sprintf("sports_bet_cancel_%s", sessionID),
					Style:    discordgo.DangerButton,
				},
			},
		},
	}

	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content:    &content,
		Components: &components,
	}); err != nil {
		common.SendError(s, i, err, db)
	}
}

// ShowSportsBetTypeSelection displays the Spread vs Moneyline picker (or posts UFC ML directly).
func ShowSportsBetTypeSelection(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, sportKey, rawSelection string) error {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		return fmt.Errorf("unsupported sport: %s", sportKey)
	}

	gameID := rawSelection
	compID := ""
	if parts := strings.SplitN(rawSelection, ":", 2); len(parts) == 2 {
		gameID = parts[0]
		compID = parts[1]
	}

	// UFC is Moneyline-only: create & post immediately.
	if cfg.IsCombat {
		return CreateSportsBetFromInteraction(s, i, db, cfg.Key, gameID, compID, "moneyline")
	}

	games, err := ListUpcomingSportsGames(db, i.GuildID, cfg.Key, false)
	if err != nil {
		return err
	}
	var chosen *SportsGameOption
	for idx := range games {
		if games[idx].GameID == gameID {
			chosen = &games[idx]
			break
		}
	}
	if chosen == nil {
		return errors.New("that matchup is no longer available")
	}

	fields := make([]*discordgo.MessageEmbedField, 0, 2)
	buttons := make([]discordgo.MessageComponent, 0, 3)

	if chosen.Spread != nil {
		atsField := fmt.Sprintf("**Spread (ATS)**\n1️⃣ %s (Odds: %s)\n2️⃣ %s (Odds: %s)",
			chosen.HomeSpreadOption, common.FormatOdds(float64(chosen.HomeSpreadOdds)),
			chosen.AwaySpreadOption, common.FormatOdds(float64(chosen.AwaySpreadOdds)))
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:  "📊 Spread Bet",
			Value: atsField,
		})
		buttons = append(buttons, discordgo.Button{
			Label:    "Create Spread Bet",
			CustomID: fmt.Sprintf("sports_bet_type_%s_ats_%s", cfg.Key, gameID),
			Style:    discordgo.PrimaryButton,
		})
	}

	if chosen.HomeMoneyline != nil && chosen.AwayMoneyline != nil {
		mlField := fmt.Sprintf("**Moneyline**\n1️⃣ %s (Odds: %s)\n2️⃣ %s (Odds: %s)",
			chosen.HomeTeam, common.FormatOdds(float64(*chosen.HomeMoneyline)),
			chosen.AwayTeam, common.FormatOdds(float64(*chosen.AwayMoneyline)))
		if cfg.IsSoccer {
			mlField += "\n*Draw = Refund*"
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:  "💰 Moneyline Bet",
			Value: mlField,
		})
		buttons = append(buttons, discordgo.Button{
			Label:    "Create Moneyline Bet",
			CustomID: fmt.Sprintf("sports_bet_type_%s_ml_%s", cfg.Key, gameID),
			Style:    discordgo.SuccessButton,
		})
	}

	buttons = append(buttons, discordgo.Button{
		Label:    "Cancel",
		CustomID: fmt.Sprintf("sports_bet_type_%s_cancel_%s", cfg.Key, gameID),
		Style:    discordgo.DangerButton,
	})

	matchupText := fmt.Sprintf("**%s @ %s**", chosen.AwayTeam, chosen.HomeTeam)
	if cfg.IsSoccer {
		matchupText = fmt.Sprintf("**%s vs %s**", chosen.HomeTeam, chosen.AwayTeam)
	}
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("Select %s Bet Type", cfg.DisplayName),
		Description: fmt.Sprintf("%s\n\nChoose the type of bet you want to post:", matchupText),
		Fields:      fields,
		Color:       0x3498db,
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: "",
			Embeds:  []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: buttons},
			},
		},
	})
}

// CreateSportsBetFromInteraction creates the sports bet and updates the Discord interaction
// into the live betting card (matching the exact UX of CFB/CBB bet creation).
func CreateSportsBetFromInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, sportKey, gameID, compID, betType string) error {
	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok {
		return fmt.Errorf("unsupported sport: %s", sportKey)
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	if !guild.HasPremiumAccess() {
		common.SendPremiumRequired(s, i, db, guild)
		return nil
	}

	// Pass nil session so CreateSportsBetForGuild doesn't double-post; we render directly into this interaction message!
	bet, err := CreateSportsBetForGuild(nil, db, guild, cfg.Key, gameID, compID, betType, common.IsAdmin(s, i))
	if err != nil && !errors.Is(err, ErrSportsBetAlreadyExists) {
		return err
	}
	if bet == nil {
		return errors.New("failed to create bet")
	}

	betTypeLabel := "ATS"
	if bet.Spread == nil {
		betTypeLabel = "Moneyline"
	}

	buttons := messageService.GetBetOnlyButtonsList(bet.Option1, bet.Option2, bet.ID)
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📢 New %s %s Bet Created (Will Auto Close & Resolve)", cfg.DisplayName, betTypeLabel),
		Description: bet.Description,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  fmt.Sprintf("1️⃣ %s", bet.Option1),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds1))),
			},
			{
				Name:  fmt.Sprintf("2️⃣ %s", bet.Option2),
				Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds2))),
			},
		},
		Color: 0x3498db,
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: "",
			Embeds:  []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: buttons},
			},
		},
	}); err != nil {
		return err
	}

	msg, err := s.InteractionResponse(i.Interaction)
	if err != nil {
		return err
	}

	if bet.MessageID != nil {
		db.Create(&models.BetMessage{
			Active:    true,
			BetID:     bet.ID,
			MessageID: &msg.ID,
			ChannelID: msg.ChannelID,
		})
	} else {
		bet.MessageID = &msg.ID
		bet.ChannelID = msg.ChannelID
	}
	if common.IsAdmin(s, i) {
		bet.AdminCreated = true
	}
	db.Save(bet)
	return nil
}

func nowUTC() time.Time {
	return time.Now().UTC()
}
