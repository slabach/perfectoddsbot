package interactionService

import (
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/bracketService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	cardSelection "perfectOddsBot/services/interactionService/cardSelection"
	"perfectOddsBot/services/storeService"
	"perfectOddsBot/services/watchlistService"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleComponentInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	customID := i.MessageComponentData().CustomID

	if customID == common.LaunchActivityCustomID {
		err := HandleLaunchActivityButton(s, i)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if customID == HelpCategorySelectCustomID {
		if err := HandleHelpCategorySelect(s, i, db); err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "bracket_vote_") {
		if err := bracketService.HandleBracketInteraction(s, i, db, customID); err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "chatdrop_") {
		if err := economyService.HandleChatDropInteraction(s, i, db, customID); err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "quest_claim_") {
		if err := economyService.HandleQuestClaimInteraction(s, i, db, customID); err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "quest_reroll_") {
		if err := economyService.HandleQuestRerollInteraction(s, i, db, customID); err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "bet_select_") {
		err := PlaceBetSelect(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "bet_") {
		err := PlaceBet(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "resolve_bet_select_") {
		err := ResolveBetSelect(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "resolve_bet_") {
		err := ResolveBet(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "lock_bet_") {
		err := LockBet(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "subscribe_to_team_next_") || strings.HasPrefix(customID, "subscribe_to_team_previous_") {
		err := HandlePagination(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "subscribe_to_team_submit") {
		err := HandleTeamSubscribeSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if customID == "sub_remove_select" {
		err := HandleTeamSubscribeRemove(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if customID == "premium_start_trial" {
		err := HandleStartPremiumTrialButton(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "sports_bet_prev_") || strings.HasPrefix(customID, "sports_bet_next_") {
		err := HandleSportsGamePagination(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "sports_bet_submit_") {
		err := HandleSportsGameSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "sports_bet_cancel_") {
		err := HandleSportsGameCancel(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "sports_bet_type_") {
		err := HandleSportsBetTypeSelection(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cbb_bet_next_") || strings.HasPrefix(customID, "create_cbb_bet_previous_") {
		err := HandleCBBGamePagination(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cfb_bet_next_") || strings.HasPrefix(customID, "create_cfb_bet_previous_") {
		err := HandleCFBGamePagination(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cbb_bet_submit") {
		err := HandleCBBGameSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cfb_bet_submit") {
		err := HandleCFBGameSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cbb_bet_cancel_") {
		err := HandleCBBGameCancel(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "create_cfb_bet_cancel_") {
		err := HandleCFBGameCancel(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "cbb_bet_type_") {
		err := HandleCBBBetTypeSelection(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "cfb_bet_type_") {
		err := HandleCFBBetTypeSelection(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_board_pick_") {
		err := betService.HandleParlayBoardPick(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_board_prev_") || strings.HasPrefix(customID, "parlay_board_next_") {
		err := betService.HandleParlayBoardNav(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_board_review_") {
		err := betService.HandleParlayBoardReview(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_review_flip_") {
		err := betService.HandleParlayReviewFlip(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_review_back_") {
		err := betService.HandleParlayReviewBack(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_slip_search_") {
		err := betService.HandleParlaySlipSearchOpen(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_slip_clearfilter_") {
		err := betService.HandleParlaySlipClearFilter(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_slip_submit_") {
		err := betService.HandleParlaySlipSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_cancel_") {
		err := betService.HandleParlayCancel(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "card_") && strings.Contains(customID, "_selectbet_") {
		err := HandleCardBetSelection(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "card_") && strings.Contains(customID, "_select_") {
		err := HandleCardUserSelection(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "card_") && strings.Contains(customID, "_option_") {
		err := HandleCardOptionSelection(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "playcard_select_") {
		err := HandlePlayCardSelection(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "synentry_") {
		err := cardSelection.HandleSynEntry(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
	if strings.HasPrefix(customID, "synwire_") {
		err := cardSelection.HandleSynWire(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
	if strings.HasPrefix(customID, "synopp_") {
		err := cardSelection.HandleSynOpp(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
	if strings.HasPrefix(customID, "synparlay_") {
		err := cardSelection.HandleSynParlay(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "playcard_bet_") {
		err := HandlePlayCardBetSelection(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "magician_card_select_") {
		err := cardSelection.HandleMagicianCardSelection(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "magician_card_prev_") || strings.HasPrefix(customID, "magician_card_next_") {
		err := cardSelection.HandleMagicianCardPagination(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "magician_card_cancel_") {
		err := cardSelection.HandleMagicianCardCancel(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "store2_") || strings.HasPrefix(customID, "store_fulfill_") || strings.HasPrefix(customID, "store_refund_") {
		err := storeService.HandleStoreInteraction(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "duel_") {
		err := economyService.HandleDuelInteraction(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "store_select_") {
		err := HandleStoreSelection(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "store_purchase_") {
		err := HandleStorePurchase(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "wl_") {
		err := watchlistService.HandleComponentInteraction(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
}

func HandleLaunchActivityButton(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: common.InteractionResponseLaunchActivity,
	})
}

func HandleModalSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	customID := i.ModalSubmitData().CustomID

	if strings.HasPrefix(customID, "resolve_bet_confirm_") {
		err := ResolveBetConfirm(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "submit_bet_") {
		err := SubmitBet(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_slip_search_modal_") {
		err := betService.HandleParlaySlipSearchSubmit(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "parlay_amount_") {
		err := betService.HandleParlayAmount(s, i, db, customID)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	if strings.HasPrefix(customID, "wl_") {
		err := watchlistService.HandleModalSubmit(s, i, db)
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}
}
