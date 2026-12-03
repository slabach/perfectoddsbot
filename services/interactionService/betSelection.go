package interactionService

import (
	"fmt"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleCBBGamePagination(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Type != discordgo.InteractionMessageComponent {
		return nil
	}

	var sessionID string
	var currentPage int
	var err error

	if strings.HasPrefix(customID, "create_cbb_bet_previous_page_") {
		rest := strings.TrimPrefix(customID, "create_cbb_bet_previous_page_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) == 2 {
			currentPage, err = strconv.Atoi(parts[0])
			if err != nil {
				return fmt.Errorf("invalid page number in custom ID: %w", err)
			}
			sessionID = parts[1]
			currentPage--
		} else {
			currentPage, _ = strconv.Atoi(rest)
			currentPage--
		}
	} else if strings.HasPrefix(customID, "create_cbb_bet_next_page_") {
		rest := strings.TrimPrefix(customID, "create_cbb_bet_next_page_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) == 2 {
			currentPage, err = strconv.Atoi(parts[0])
			if err != nil {
				return fmt.Errorf("invalid page number in custom ID: %w", err)
			}
			sessionID = parts[1]
			currentPage++
		} else {
			currentPage, _ = strconv.Atoi(rest)
			currentPage++
		}
	}

	if sessionID == "" {
		return fmt.Errorf("session ID not found in custom ID")
	}

	paginatedOptions, exists := betService.GetCBBPaginatedOptions(sessionID)
	if !exists {
		return fmt.Errorf("paginated options not found for session %s", sessionID)
	}

	if currentPage < 0 {
		currentPage = 0
	}
	if currentPage >= len(paginatedOptions) {
		currentPage = len(paginatedOptions) - 1
	}

	minValues := 1
	content := fmt.Sprintf("Select a game (Page %d/%d):", currentPage+1, len(paginatedOptions))
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: content,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("create_cbb_bet_submit_%s", sessionID),
							Placeholder: "Select a game",
							MinValues:   &minValues,
							MaxValues:   1,
							Options:     paginatedOptions[currentPage],
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Previous",
							CustomID: fmt.Sprintf("create_cbb_bet_previous_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == 0,
						},
						discordgo.Button{
							Label:    "Next",
							CustomID: fmt.Sprintf("create_cbb_bet_next_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == len(paginatedOptions)-1,
						},
						discordgo.Button{
							Label:    "Cancel",
							CustomID: fmt.Sprintf("create_cbb_bet_cancel_%s", sessionID),
							Style:    discordgo.DangerButton,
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

func HandleCFBGamePagination(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Type != discordgo.InteractionMessageComponent {
		return nil
	}

	var sessionID string
	var currentPage int
	var err error

	if strings.HasPrefix(customID, "create_cfb_bet_previous_page_") {
		rest := strings.TrimPrefix(customID, "create_cfb_bet_previous_page_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) == 2 {
			currentPage, err = strconv.Atoi(parts[0])
			if err != nil {
				return fmt.Errorf("invalid page number in custom ID: %w", err)
			}
			sessionID = parts[1]
			currentPage--
		} else {
			currentPage, _ = strconv.Atoi(rest)
			currentPage--
		}
	} else if strings.HasPrefix(customID, "create_cfb_bet_next_page_") {
		rest := strings.TrimPrefix(customID, "create_cfb_bet_next_page_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) == 2 {
			currentPage, err = strconv.Atoi(parts[0])
			if err != nil {
				return fmt.Errorf("invalid page number in custom ID: %w", err)
			}
			sessionID = parts[1]
			currentPage++
		} else {
			currentPage, _ = strconv.Atoi(rest)
			currentPage++
		}
	}

	if sessionID == "" {
		return fmt.Errorf("session ID not found in custom ID")
	}

	paginatedOptions, exists := betService.GetCFBPaginatedOptions(sessionID)
	if !exists {
		return fmt.Errorf("paginated options not found for session %s", sessionID)
	}

	if currentPage < 0 {
		currentPage = 0
	}
	if currentPage >= len(paginatedOptions) {
		currentPage = len(paginatedOptions) - 1
	}

	minValues := 1
	content := fmt.Sprintf("Select a game (Page %d/%d):", currentPage+1, len(paginatedOptions))
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: content,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("create_cfb_bet_submit_%s", sessionID),
							Placeholder: "Select a game",
							MinValues:   &minValues,
							MaxValues:   1,
							Options:     paginatedOptions[currentPage],
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Previous",
							CustomID: fmt.Sprintf("create_cfb_bet_previous_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == 0,
						},
						discordgo.Button{
							Label:    "Next",
							CustomID: fmt.Sprintf("create_cfb_bet_next_page_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == len(paginatedOptions)-1,
						},
						discordgo.Button{
							Label:    "Cancel",
							CustomID: fmt.Sprintf("create_cfb_bet_cancel_%s", sessionID),
							Style:    discordgo.DangerButton,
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

func HandleCBBGameSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	selectedGameID := i.MessageComponentData().Values[0]

	if strings.HasPrefix(customID, "create_cbb_bet_submit_") {
		sessionID := strings.TrimPrefix(customID, "create_cbb_bet_submit_")
		betService.CleanupCBBPaginatedOptions(sessionID)
	}

	gameIDInt, err := strconv.Atoi(selectedGameID)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	err = betService.ShowCBBBetTypeSelection(s, i, db, gameIDInt)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	return nil
}

func HandleCFBGameSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	selectedGameID := i.MessageComponentData().Values[0]

	if strings.HasPrefix(customID, "create_cfb_bet_submit_") {
		sessionID := strings.TrimPrefix(customID, "create_cfb_bet_submit_")
		betService.CleanupCFBPaginatedOptions(sessionID)
	}

	gameIDInt, err := strconv.Atoi(selectedGameID)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	err = betService.ShowCFBBetTypeSelection(s, i, db, gameIDInt)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	return nil
}

func HandleCBBGameCancel(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "create_cbb_bet_cancel_")

	betService.CleanupCBBPaginatedOptions(sessionID)

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "❌ Bet creation cancelled.",
			Components: []discordgo.MessageComponent{},
		},
	})
	if err != nil {
		return fmt.Errorf("error responding to cancel: %w", err)
	}

	return nil
}

func HandleCFBGameCancel(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "create_cfb_bet_cancel_")

	betService.CleanupCFBPaginatedOptions(sessionID)

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "❌ Bet creation cancelled.",
			Components: []discordgo.MessageComponent{},
		},
	})
	if err != nil {
		return fmt.Errorf("error responding to cancel: %w", err)
	}

	return nil
}

func HandleCBBBetTypeSelection(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	parts := strings.Split(customID, "_")
	if len(parts) < 5 {
		return fmt.Errorf("invalid bet type selection custom ID format: %s", customID)
	}

	betTypeStr := parts[3]
	betIDStr := parts[4]

	if betTypeStr == "cancel" {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    "❌ Bet creation cancelled.",
				Components: []discordgo.MessageComponent{},
			},
		})
		return err
	}

	betID, err := strconv.Atoi(betIDStr)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	betType := "ats"
	if betTypeStr == "ml" {
		betType = "moneyline"
	}

	err = betService.CreateCBBBetFromGameID(s, i, db, betID, betType)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	return nil
}

func HandleCFBBetTypeSelection(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	parts := strings.Split(customID, "_")
	if len(parts) < 5 {
		return fmt.Errorf("invalid bet type selection custom ID format: %s", customID)
	}

	betTypeStr := parts[3]
	betIDStr := parts[4]

	if betTypeStr == "cancel" {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    "❌ Bet creation cancelled.",
				Components: []discordgo.MessageComponent{},
			},
		})
		return err
	}

	betID, err := strconv.Atoi(betIDStr)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	betType := "ats"
	if betTypeStr == "ml" {
		betType = "moneyline"
	}

	err = betService.CreateCFBBetFromGameID(s, i, db, betID, betType)
	if err != nil {
		common.SendError(s, i, err, db)
		return err
	}

	return nil
}

// Unified multi-sport (/sports-bet) Discord interaction handlers.

func HandleSportsGamePagination(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Type != discordgo.InteractionMessageComponent {
		return nil
	}

	var rest string
	delta := 0
	if strings.HasPrefix(customID, "sports_bet_prev_") {
		rest = strings.TrimPrefix(customID, "sports_bet_prev_")
		delta = -1
	} else if strings.HasPrefix(customID, "sports_bet_next_") {
		rest = strings.TrimPrefix(customID, "sports_bet_next_")
		delta = 1
	} else {
		return fmt.Errorf("invalid sports pagination custom ID: %s", customID)
	}

	parts := strings.SplitN(rest, "_", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid sports pagination custom ID: %s", customID)
	}
	currentPage, err := strconv.Atoi(parts[0])
	if err != nil {
		return err
	}
	sessionID := parts[1]
	currentPage += delta

	sportKey, pages, ok := betService.GetSportsPickerSession(sessionID)
	if !ok || len(pages) == 0 {
		return fmt.Errorf("session expired — please run `/sports-bet` again")
	}
	if currentPage < 0 {
		currentPage = 0
	}
	if currentPage >= len(pages) {
		currentPage = len(pages) - 1
	}

	minValues := 1
	label := strings.ToUpper(sportKey)
	if sportKey == "mma" {
		label = "UFC"
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Select a **%s** matchup (Page %d/%d):", label, currentPage+1, len(pages)),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							MenuType:    discordgo.StringSelectMenu,
							CustomID:    fmt.Sprintf("sports_bet_submit_%s_%s", sportKey, sessionID),
							Placeholder: fmt.Sprintf("Select a %s matchup", label),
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
							Disabled: currentPage == 0,
						},
						discordgo.Button{
							Label:    "Next",
							CustomID: fmt.Sprintf("sports_bet_next_%d_%s", currentPage, sessionID),
							Style:    discordgo.PrimaryButton,
							Disabled: currentPage == len(pages)-1,
						},
						discordgo.Button{
							Label:    "Cancel",
							CustomID: fmt.Sprintf("sports_bet_cancel_%s", sessionID),
							Style:    discordgo.DangerButton,
						},
					},
				},
			},
		},
	})
}

func HandleSportsGameSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	rest := strings.TrimPrefix(customID, "sports_bet_submit_")
	parts := strings.SplitN(rest, "_", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid sports bet submit custom ID: %s", customID)
	}
	sportKey := parts[0]
	sessionID := parts[1]
	betService.CleanupSportsPickerSession(sessionID)

	if len(i.MessageComponentData().Values) == 0 {
		return fmt.Errorf("no game selected")
	}
	return betService.ShowSportsBetTypeSelection(s, i, db, sportKey, i.MessageComponentData().Values[0])
}

func HandleSportsGameCancel(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "sports_bet_cancel_")
	betService.CleanupSportsPickerSession(sessionID)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "❌ Bet creation cancelled.",
			Components: []discordgo.MessageComponent{},
		},
	})
}

func HandleSportsBetTypeSelection(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	// Format: sports_bet_type_<sport>_<ats|ml|cancel>_<gameId>
	rest := strings.TrimPrefix(customID, "sports_bet_type_")
	parts := strings.SplitN(rest, "_", 3)
	if len(parts) != 3 {
		return fmt.Errorf("invalid sports bet type custom ID: %s", customID)
	}
	sportKey, betTypeStr, gameID := parts[0], parts[1], parts[2]
	if betTypeStr == "cancel" {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content:    "❌ Bet creation cancelled.",
				Embeds:     []*discordgo.MessageEmbed{},
				Components: []discordgo.MessageComponent{},
			},
		})
	}
	betType := "ats"
	if betTypeStr == "ml" {
		betType = "moneyline"
	}
	return betService.CreateSportsBetFromInteraction(s, i, db, sportKey, gameID, "", betType)
}
