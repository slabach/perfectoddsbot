package cardService

import (
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"strings"

	"gorm.io/gorm"
)

// ClearActiveCardEffectsOnSeasonReset clears active card debts, timed/applied curses,
// bet lockouts, and server-wide card timers when a Points Competition resets balances.
// Unplayed held cards in user hands, open Card Marketplace listings, and the guild pool are preserved.
func ClearActiveCardEffectsOnSeasonReset(tx *gorm.DB, guildID string) error {
	if tx == nil || strings.TrimSpace(guildID) == "" {
		return nil
	}

	// 1. Soft-delete all timed inventory effects (Leech, Vampire, The Devil, Redshirt,
	// Home Field Advantage, Cooked Books, Concrete Shoes, The Don's Favor, Shopping Spree timers, etc.).
	if err := tx.Where("guild_id = ? AND expires_at IS NOT NULL AND deleted_at IS NULL", guildID).
		Delete(&models.UserInventory{}).Error; err != nil {
		return err
	}

	// 2. Soft-delete non-held draw/active debuff & timed-effect cards that may have nil expires_at
	// (e.g. Loan Shark 72h debt, The Hanged Man 24h wait, Tag 12h tracker, Anti-Anti-Bet target watch).
	activeEffectCardIDs := []uint{
		cards.LoanSharkCardID,
		cards.LeechCardID,
		cards.VampireCardID,
		cards.TheDevilCardID,
		cards.TheLoversCardID,
		cards.AntiAntiBetCardID,
		cards.TheHangedManCardID,
		cards.TagCardID,
		cards.RoughingTheKickerCardID,
		cards.HeismanCampaignCardID,
		cards.ShoppingSpreeCardID,
	}
	if err := tx.Where("guild_id = ? AND card_id IN ? AND deleted_at IS NULL", guildID, activeEffectCardIDs).
		Delete(&models.UserInventory{}).Error; err != nil {
		return err
	}

	// 3. Soft-delete ONLY active/applied Syndicate curses & contracts (where target_user_id or expires_at
	// is set), leaving unplayed held copies in players' hands untouched.
	syndicateCurseCardIDs := []uint{
		cards.ConcreteShoesCardID,
		cards.WateredDownHoochCardID,
		cards.ProtectionRacketCardID,
		cards.TheDonsFavorCardID,
		cards.CookedBooksCardID,
	}
	if err := tx.Where("guild_id = ? AND card_id IN ? AND (target_user_id IS NOT NULL OR expires_at IS NOT NULL) AND deleted_at IS NULL",
		guildID, syndicateCurseCardIDs).
		Delete(&models.UserInventory{}).Error; err != nil {
		return err
	}

	// 4. Clear active user bet/duel lockouts.
	if err := tx.Model(&models.User{}).
		Where("guild_id = ? AND bet_lockout_until IS NOT NULL", guildID).
		Update("bet_lockout_until", nil).Error; err != nil {
		return err
	}

	// 5. Clear server-wide active card timers (Emperor, Bagman's Cut, Algae Pool Drain).
	if err := tx.Model(&models.Guild{}).
		Where("guild_id = ?", guildID).
		Updates(map[string]interface{}{
			"emperor_active_until":      nil,
			"emperor_holder_discord_id": nil,
			"bagman_active_until":       nil,
			"bagman_holder_discord_id":  nil,
			"pool_drain_until":          nil,
		}).Error; err != nil {
		return err
	}

	return nil
}
