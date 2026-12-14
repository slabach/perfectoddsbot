package cardService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/historyService"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrCardDrawingDisabled  = errors.New("card drawing is currently disabled for this server")
	ErrNoCardsAvailable     = errors.New("no cards available")
	ErrConcreteShoesBlocked = errors.New("Concrete Shoes keep you out of the store.")
	ErrStoreCardUnavailable = errors.New("this card is not available for purchase or no longer exists")
)

type DrawTimedOutError struct {
	Until     time.Time
	Remaining time.Duration
}

func (e *DrawTimedOutError) Error() string {
	minutes := int(e.Remaining.Minutes())
	seconds := int(e.Remaining.Seconds()) % 60
	return fmt.Sprintf("You are timed out from drawing cards. Time remaining: %d minutes and %d seconds.", minutes, seconds)
}

type InsufficientPointsError struct {
	Required float64
	Current  float64
	Action   string
	Guild    *models.Guild
}

func (e *InsufficientPointsError) Error() string {
	action := e.Action
	if action == "" {
		action = "draw a card"
	}
	return fmt.Sprintf("You need at least %s to %s. You have %s.", common.FormatCurrency(e.Guild, e.Required), action, common.FormatCurrency(e.Guild, e.Current))
}

type SpyKidsPityInfo struct {
	EpicDrawsRemaining   int    `json:"epicDrawsRemaining"`
	MythicDrawsRemaining int    `json:"mythicDrawsRemaining"`
	EpicText             string `json:"epicText"`
	MythicText           string `json:"mythicText"`
}

type DrawPreview struct {
	UserPoints          float64    `json:"userPoints"`
	BaseCost            float64    `json:"baseCost"`
	NextCost            float64    `json:"nextCost"`
	DrawCountInCycle    int        `json:"drawCountInCycle"`
	CooldownMinutes     int        `json:"cooldownMinutes"`
	CycleResetsAt       *time.Time `json:"cycleResetsAt,omitempty"`
	TimeoutUntil        *time.Time `json:"timeoutUntil,omitempty"`
	CostModifiers       []string   `json:"costModifiers"`
	CanDraw             bool       `json:"canDraw"`
	DisabledReason      string     `json:"disabledReason,omitempty"`
	ConcreteShoesActive bool       `json:"concreteShoesActive"`
	HoochActive         bool       `json:"hoochActive"`
}

type StoreCardItem struct {
	CardID         uint    `json:"cardId"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Rarity         string  `json:"rarity"`
	RarityColor    string  `json:"rarityColor"`
	RarityIcon     string  `json:"rarityIcon"`
	Expansion      string  `json:"expansion"`
	FlavorText     string  `json:"flavorText"`
	BaseCost       float64 `json:"baseCost"`
	EffectiveCost  float64 `json:"effectiveCost"`
	UserPlayable   bool    `json:"userPlayable"`
	AddToInventory bool    `json:"addToInventory"`
}

type StoreCatalog struct {
	Items               []StoreCardItem `json:"items"`
	ConcreteShoesActive bool            `json:"concreteShoesActive"`
	HoochActive         bool            `json:"hoochActive"`
	UserPoints          float64         `json:"userPoints"`
}

type DrawOutcome struct {
	Card            *models.Card
	Result          *models.CardResult
	User            models.User
	Guild           models.Guild
	Username        string
	TargetUsername  string
	DrawCost        float64
	PoolShare       float64
	BagmanCut       float64
	DonorName       string
	PendingKind     string
	SpyKidsInfo     *SpyKidsPityInfo
	RickRollURL     string
	Embed           *discordgo.MessageEmbed
	IsStorePurchase bool
}

func RarityColorHex(colorStr string) string {
	c := strings.TrimSpace(colorStr)
	if c == "" {
		return "#95A5A6"
	}
	if strings.HasPrefix(strings.ToLower(c), "0x") {
		return "#" + strings.ToUpper(c[2:])
	}
	if !strings.HasPrefix(c, "#") {
		return "#" + strings.ToUpper(c)
	}
	return strings.ToUpper(c)
}

func DefaultRarityMeta(rarity string) (colorHex, icon string) {
	switch strings.ToLower(strings.TrimSpace(rarity)) {
	case "uncommon":
		return "#2ECC71", "💚"
	case "rare":
		return "#3498DB", "💙"
	case "epic":
		return "#9B59B6", "💜"
	case "mythic":
		return "#F1C40F", "✨"
	default:
		return "#95A5A6", "🤍"
	}
}

func ComputeSpyKidsInfo(guild *models.Guild) *SpyKidsPityInfo {
	if guild == nil {
		return nil
	}
	epicDrawsRemaining := 0
	if guild.LastEpicDrawAt == 0 {
		if guild.TotalCardDraws < 100 {
			epicDrawsRemaining = 100 - guild.TotalCardDraws
		}
	} else {
		drawsSinceLastEpic := guild.TotalCardDraws - guild.LastEpicDrawAt
		if drawsSinceLastEpic < 100 {
			epicDrawsRemaining = 100 - drawsSinceLastEpic
		}
	}

	mythicDrawsRemaining := 0
	if guild.LastMythicDrawAt == 0 {
		if guild.TotalCardDraws < 1000 {
			mythicDrawsRemaining = 1000 - guild.TotalCardDraws
		}
	} else {
		drawsSinceLastMythic := guild.TotalCardDraws - guild.LastMythicDrawAt
		if drawsSinceLastMythic < 1000 {
			mythicDrawsRemaining = 1000 - drawsSinceLastMythic
		}
	}

	epicText := fmt.Sprintf("%d cards", epicDrawsRemaining)
	if epicDrawsRemaining == 0 {
		epicText = "Next draw!"
	}
	mythicText := fmt.Sprintf("%d cards", mythicDrawsRemaining)
	if mythicDrawsRemaining == 0 {
		mythicText = "Next draw!"
	}

	return &SpyKidsPityInfo{
		EpicDrawsRemaining:   epicDrawsRemaining,
		MythicDrawsRemaining: mythicDrawsRemaining,
		EpicText:             epicText,
		MythicText:           mythicText,
	}
}

func BuildCardDrawEmbed(
	card *models.Card,
	result *models.CardResult,
	user models.User,
	username string,
	targetUsername string,
	poolBalance float64,
	cost float64,
	poolShare float64,
	holderCut float64,
	donorName string,
	isStorePurchase bool,
) *discordgo.MessageEmbed {
	return BuildCardDrawEmbedForGuild(nil, card, result, user, username, targetUsername, poolBalance, cost, poolShare, holderCut, donorName, isStorePurchase)
}

func BuildCardDrawEmbedForGuild(
	guild *models.Guild,
	card *models.Card,
	result *models.CardResult,
	user models.User,
	username string,
	targetUsername string,
	poolBalance float64,
	cost float64,
	poolShare float64,
	holderCut float64,
	donorName string,
	isStorePurchase bool,
) *discordgo.MessageEmbed {
	if result == nil {
		result = &models.CardResult{}
	}
	embed := buildCardEmbedForGuild(guild, card, result, user, username, targetUsername, poolBalance, cost)
	if isStorePurchase {
		embed.Title = strings.Replace(embed.Title, " Drew: ", " Purchased: ", 1)
		if embed.Footer != nil {
			embed.Footer.Text = fmt.Sprintf("Store Purchase: -%s | Added %s to pool%s", common.FormatCurrency(guild, cost), common.FormatCurrency(guild, poolShare), BagmanNoteForGuild(guild, holderCut))
			if card.FlavorText != "" {
				embed.Footer.Text = card.FlavorText + " · " + embed.Footer.Text
			}
		}
	} else if embed.Footer != nil {
		embed.Footer.Text = fmt.Sprintf("Cost: -%s | Added %s to pool%s", common.FormatCurrency(guild, cost), common.FormatCurrency(guild, poolShare), BagmanNoteForGuild(guild, holderCut))
		if card.FlavorText != "" {
			embed.Footer.Text = card.FlavorText + " · " + embed.Footer.Text
		}
	}

	if donorName != "" {
		if embed.Footer == nil {
			embed.Footer = &discordgo.MessageEmbedFooter{}
		}
		embed.Footer.Text = fmt.Sprintf("%s | Paid for by generous donation from %s!", embed.Footer.Text, donorName)
	}
	return embed
}

func GetDrawCostPreview(db *gorm.DB, s *discordgo.Session, guild *models.Guild, userID string) (*DrawPreview, error) {
	if guild == nil {
		return nil, fmt.Errorf("guild is required")
	}
	now := time.Now()
	preview := &DrawPreview{
		BaseCost:        guild.CardDrawCost,
		CooldownMinutes: guild.CardDrawCooldownMinutes,
		CostModifiers:   []string{},
		CanDraw:         true,
	}

	var user models.User
	err := db.Where("discord_id = ? AND guild_id = ?", userID, guild.GuildID).First(&user).Error
	if err == gorm.ErrRecordNotFound {
		user.Points = guild.StartingPoints
	} else if err != nil {
		return nil, err
	}
	preview.UserPoints = user.Points

	resetPeriod := time.Duration(guild.CardDrawCooldownMinutes) * time.Minute
	drawCountInCycle := 0
	if user.FirstCardDrawCycle != nil && now.Sub(*user.FirstCardDrawCycle) < resetPeriod {
		drawCountInCycle = user.CardDrawCount
		resetsAt := user.FirstCardDrawCycle.Add(resetPeriod)
		preview.CycleResetsAt = &resetsAt
	}
	preview.DrawCountInCycle = drawCountInCycle

	var cost float64
	switch drawCountInCycle {
	case 0:
		cost = guild.CardDrawCost
	case 1:
		cost = guild.CardDrawCost * 10
		preview.CostModifiers = append(preview.CostModifiers, "2nd draw this cycle (10x)")
	default:
		cost = guild.CardDrawCost * 50
		preview.CostModifiers = append(preview.CostModifiers, "3rd+ draw this cycle (50x)")
	}

	if user.ID > 0 {
		if cost == guild.CardDrawCost {
			donorID, donorErr := hasGenerousDonationInInventory(db, guild.GuildID)
			if donorErr == nil && donorID != 0 && donorID != user.ID {
				var donor models.User
				donorLabel := "another player"
				if err := db.First(&donor, donorID).Error; err == nil {
					if name := common.GetUsernameWithDB(db, s, guild.GuildID, donor.DiscordID); name != "" {
						donorLabel = name
					}
				}
				preview.CostModifiers = append(preview.CostModifiers, fmt.Sprintf("Generous Donation from %s (Free)", donorLabel))
				cost = 0
			}
		}

		var chariotInventory models.UserInventory
		if err := db.Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL",
			user.ID, guild.GuildID, cards.TheChariotCardID).First(&chariotInventory).Error; err == nil {
			if chariotInventory.TimesApplied < 3 {
				cost = 0
				remaining := 3 - chariotInventory.TimesApplied
				preview.CostModifiers = append(preview.CostModifiers, fmt.Sprintf("The Chariot (%d free left)", remaining))
			}
		}

		var inventoryItems []models.UserInventory
		if err := db.Where("user_id = ? AND guild_id = ? AND card_id IN (?, ?, ?, ?, ?, ?)",
			user.ID, guild.GuildID,
			cards.LuckyHorseshoeCardID, cards.UnluckyCatCardID, cards.CouponCardID,
			cards.ExcessiveCelebrationCardID, cards.FullCourtPressCardID, cards.FullRideCardID).
			Find(&inventoryItems).Error; err == nil {
			invMap := make(map[uint]bool, len(inventoryItems))
			for _, item := range inventoryItems {
				invMap[item.CardID] = true
			}

			var shoppingSpreeCount int64
			expirationTime := now.Add(-12 * time.Hour)
			if err := db.Model(&models.UserInventory{}).
				Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL AND created_at >= ?",
					user.ID, guild.GuildID, cards.ShoppingSpreeCardID, expirationTime).
				Count(&shoppingSpreeCount).Error; err == nil && shoppingSpreeCount > 0 {
				cost *= 0.5
				preview.CostModifiers = append(preview.CostModifiers, "Shopping Spree (50% off)")
			}

			if invMap[cards.LuckyHorseshoeCardID] {
				cost *= 0.5
				preview.CostModifiers = append(preview.CostModifiers, "Lucky Horseshoe (50% off)")
			}
			if invMap[cards.UnluckyCatCardID] {
				cost *= 2.0
				preview.CostModifiers = append(preview.CostModifiers, "Unlucky Cat (2x)")
			}
			if invMap[cards.CouponCardID] {
				cost *= 0.75
				preview.CostModifiers = append(preview.CostModifiers, "Coupon (25% off)")
			}
			if invMap[cards.ExcessiveCelebrationCardID] {
				cost *= 2.0
				preview.CostModifiers = append(preview.CostModifiers, "Excessive Celebration (2x)")
			}
			if invMap[cards.FullCourtPressCardID] {
				cost *= 2.0
				preview.CostModifiers = append(preview.CostModifiers, "Full Court Press (2x)")
			}
			if invMap[cards.FullRideCardID] {
				cost = 0
				preview.CostModifiers = append(preview.CostModifiers, "Full Ride (Free)")
			}
		}

		if cursed, curseErr := cards.HasHoochCurse(db, user.ID, guild.GuildID); curseErr == nil && cursed {
			cost = cards.HoochCost(cost)
			preview.HoochActive = true
			preview.CostModifiers = append(preview.CostModifiers, "Watered-Down Hooch (+25%)")
		}
		if shoed, shoesErr := cards.ConcreteShoesActive(db, user.ID, guild.GuildID); shoesErr == nil && shoed {
			preview.ConcreteShoesActive = true
		}
	}

	preview.NextCost = cost

	if !guild.CardDrawingEnabled {
		preview.CanDraw = false
		preview.DisabledReason = ErrCardDrawingDisabled.Error()
		return preview, nil
	}

	if user.CardDrawTimeoutUntil != nil && now.Before(*user.CardDrawTimeoutUntil) {
		until := *user.CardDrawTimeoutUntil
		preview.TimeoutUntil = &until
		rem := until.Sub(now)
		preview.CanDraw = false
		preview.DisabledReason = (&DrawTimedOutError{Until: until, Remaining: rem}).Error()
		return preview, nil
	}

	if preview.UserPoints < preview.NextCost {
		preview.CanDraw = false
		preview.DisabledReason = (&InsufficientPointsError{
			Required: preview.NextCost,
			Current:  preview.UserPoints,
			Action:   "draw a card",
		}).Error()
	}

	return preview, nil
}

func isCardAllowedForGuild(card models.Card, guild *models.Guild) bool {
	if guild == nil {
		return true
	}
	if !guild.SyndicateExpansion && card.Expansion == cards.ExpansionSyndicate {
		return false
	}
	if !guild.TarotExpansion && card.Expansion == "Tarot" {
		return false
	}
	if !guild.CollegiateExpansion && card.Expansion == "Collegiate" {
		return false
	}
	return true
}

func ListStoreCards(db *gorm.DB, guild *models.Guild, userID string) (*StoreCatalog, error) {
	if guild == nil {
		return nil, fmt.Errorf("guild is required")
	}
	catalog := &StoreCatalog{
		Items: []StoreCardItem{},
	}

	var user models.User
	err := db.Where("discord_id = ? AND guild_id = ?", userID, guild.GuildID).First(&user).Error
	if err == gorm.ErrRecordNotFound {
		user.Points = guild.StartingPoints
	} else if err != nil {
		return nil, err
	}
	catalog.UserPoints = user.Points

	if user.ID > 0 {
		if shoed, sErr := cards.ConcreteShoesActive(db, user.ID, guild.GuildID); sErr == nil {
			catalog.ConcreteShoesActive = shoed
		}
		if hooch, hErr := cards.HasHoochCurse(db, user.ID, guild.GuildID); hErr == nil {
			catalog.HoochActive = hooch
		}
	}

	var purchasableCards []models.Card
	if err := db.Where("store_cost IS NOT NULL AND active = ?", true).
		Preload("CardRarity").
		Order("rarity_id, name").
		Find(&purchasableCards).Error; err != nil {
		return nil, err
	}

	overrides := loadCardStoreOverrides(db, guild.GuildID)
	multiplier := guild.EffectiveCardStoreMultiplier()

	for _, c := range purchasableCards {
		if !isCardAllowedForGuild(c, guild) {
			continue
		}
		ov, hasOv := lookupCardStoreOverride(overrides, c)
		if hasOv && !ov.Enabled {
			continue
		}
		baseCost := 0.0
		if hasOv && ov.Price > 0 {
			baseCost = ov.Price
		} else if c.StoreCost != nil {
			baseCost = math.Round(*c.StoreCost*multiplier*10) / 10
		}
		if baseCost <= 0 {
			continue
		}
		effCost := baseCost
		if catalog.HoochActive {
			effCost = cards.HoochCost(baseCost)
		}

		rarityName := c.Rarity
		if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
			rarityName = c.CardRarity.Name
		}
		if rarityName == "" {
			rarityName = "Common"
		}
		colorHex, icon := DefaultRarityMeta(rarityName)
		if c.CardRarity.ID != 0 {
			if c.CardRarity.Color != "" {
				colorHex = RarityColorHex(c.CardRarity.Color)
			}
			if c.CardRarity.Icon != "" {
				icon = c.CardRarity.Icon
			}
		}

		catalog.Items = append(catalog.Items, StoreCardItem{
			CardID:         c.ID,
			Code:           c.Code,
			Name:           c.Name,
			Description:    c.Description,
			Rarity:         rarityName,
			RarityColor:    colorHex,
			RarityIcon:     icon,
			Expansion:      c.Expansion,
			FlavorText:     c.FlavorText,
			BaseCost:       baseCost,
			EffectiveCost:  effCost,
			UserPlayable:   c.UserPlayable,
			AddToInventory: c.AddToInventory,
		})
	}

	return catalog, nil
}

func loadCardStoreOverrides(db *gorm.DB, guildID string) map[string]models.GuildStoreItem {
	out := make(map[string]models.GuildStoreItem)
	if db == nil || strings.TrimSpace(guildID) == "" {
		return out
	}
	var rows []models.GuildStoreItem
	if err := db.Where("guild_id = ? AND item_type = ? AND deleted_at IS NULL",
		guildID, models.StoreItemTypeCardOverride).Find(&rows).Error; err == nil {
		for _, r := range rows {
			if r.RefKey != "" {
				out[strings.ToLower(strings.TrimSpace(r.RefKey))] = r
			}
		}
	}
	return out
}

func lookupCardStoreOverride(overrides map[string]models.GuildStoreItem, c models.Card) (models.GuildStoreItem, bool) {
	if len(overrides) == 0 {
		return models.GuildStoreItem{}, false
	}
	if ov, ok := overrides[strings.ToLower(strings.TrimSpace(c.Code))]; ok {
		return ov, true
	}
	if ov, ok := overrides[fmt.Sprintf("%d", c.ID)]; ok {
		return ov, true
	}
	return models.GuildStoreItem{}, false
}

func ExecuteCardDraw(s *discordgo.Session, db *gorm.DB, guild *models.Guild, userID string, username string) (*DrawOutcome, error) {
	if guild == nil {
		return nil, fmt.Errorf("guild is required")
	}
	if !guild.CardDrawingEnabled {
		return nil, ErrCardDrawingDisabled
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
	if result.Error != nil {
		return nil, fmt.Errorf("error fetching user: %v", result.Error)
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
		db.Save(&user)
	}

	if strings.TrimSpace(username) != "" {
		common.UpdateUserUsername(db, &user, username)
	}

	now := time.Now()
	tx := db.Begin()
	if tx.Error != nil {
		return nil, fmt.Errorf("error beginning transaction: %v", tx.Error)
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	var lockedUser models.User
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedUser, user.ID).Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error locking user: %v", err)
	}

	resetPeriod := time.Duration(guild.CardDrawCooldownMinutes) * time.Minute
	if lockedUser.FirstCardDrawCycle != nil {
		timeSinceFirstDraw := now.Sub(*lockedUser.FirstCardDrawCycle)
		if timeSinceFirstDraw >= resetPeriod {
			lockedUser.FirstCardDrawCycle = &now
			lockedUser.CardDrawCount = 0
		}
	} else {
		lockedUser.FirstCardDrawCycle = &now
		lockedUser.CardDrawCount = 0
	}

	var drawCardCost float64
	switch lockedUser.CardDrawCount {
	case 0:
		drawCardCost = guild.CardDrawCost
	case 1:
		drawCardCost = guild.CardDrawCost * 10
	default:
		drawCardCost = guild.CardDrawCost * 50
	}

	var donorUserID uint
	var donorName string
	if drawCardCost == guild.CardDrawCost {
		donorID, err := hasGenerousDonationInInventory(tx, guild.GuildID)
		if err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("error checking donation inventory: %v", err)
		}

		if donorID != 0 && donorID != lockedUser.ID {
			donorUserID = donorID
			var donor models.User
			if err := tx.First(&donor, donorID).Error; err == nil {
				donorName = common.GetUsernameWithDB(tx, s, guild.GuildID, donor.DiscordID)
			}
			drawCardCost = 0
		}
	}

	// Check inventory items that modify draw cost
	var chariotInventory models.UserInventory
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL",
			lockedUser.ID, guild.GuildID, cards.TheChariotCardID).
		First(&chariotInventory).Error
	if err == nil {
		if chariotInventory.TimesApplied < 3 {
			drawCardCost = 0
			chariotInventory.TimesApplied++
			if chariotInventory.TimesApplied == 3 {
				if err := tx.Delete(&chariotInventory).Error; err != nil {
					tx.Rollback()
					return nil, fmt.Errorf("error deleting The Chariot after 3 uses: %v", err)
				}
			} else {
				if err := tx.Save(&chariotInventory).Error; err != nil {
					tx.Rollback()
					return nil, fmt.Errorf("error updating The Chariot: %v", err)
				}
			}
		}
	} else if err != gorm.ErrRecordNotFound {
		tx.Rollback()
		return nil, fmt.Errorf("error checking The Chariot inventory: %v", err)
	}

	var inventoryItems []models.UserInventory
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND guild_id = ? AND card_id IN (?, ?, ?, ?, ?, ?)",
			lockedUser.ID, guild.GuildID,
			cards.LuckyHorseshoeCardID, cards.UnluckyCatCardID, cards.CouponCardID, cards.ExcessiveCelebrationCardID, cards.FullCourtPressCardID, cards.FullRideCardID).
		Find(&inventoryItems).Error
	if err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error checking inventory: %v", err)
	}

	var shoppingSpreeItems []models.UserInventory
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND guild_id = ? AND card_id = ? AND deleted_at IS NULL",
			lockedUser.ID, guild.GuildID, cards.ShoppingSpreeCardID).
		Order("created_at DESC").
		Find(&shoppingSpreeItems).Error
	if err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error checking Shopping Spree inventory: %v", err)
	}

	inventoryMap := make(map[uint]*models.UserInventory)
	for idx := range inventoryItems {
		inventoryMap[inventoryItems[idx].CardID] = &inventoryItems[idx]
	}

	var horseshoeInventory *models.UserInventory
	var shoppingSpreeInventory *models.UserInventory
	var unluckyCatInventory *models.UserInventory
	var couponInventory *models.UserInventory
	var excessiveCelebrationInventory *models.UserInventory
	var fullCourtPressInventory *models.UserInventory
	var fullRideInventory *models.UserInventory

	expirationTime := now.Add(-12 * time.Hour)
	var expiredShoppingSpreeItems []*models.UserInventory
	for idx := range shoppingSpreeItems {
		item := &shoppingSpreeItems[idx]
		if item.CreatedAt.Before(expirationTime) {
			expiredShoppingSpreeItems = append(expiredShoppingSpreeItems, item)
		} else {
			if shoppingSpreeInventory == nil {
				shoppingSpreeInventory = item
				inventoryMap[cards.ShoppingSpreeCardID] = item
				drawCardCost = drawCardCost * 0.5
			}
		}
	}

	for _, expiredItem := range expiredShoppingSpreeItems {
		if err := tx.Delete(expiredItem).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("error deleting expired Shopping Spree: %v", err)
		}
	}

	if inv, ok := inventoryMap[cards.LuckyHorseshoeCardID]; ok {
		horseshoeInventory = inv
		drawCardCost = drawCardCost * 0.5
	}
	if inv, ok := inventoryMap[cards.UnluckyCatCardID]; ok {
		unluckyCatInventory = inv
		drawCardCost = drawCardCost * 2.0
	}
	if inv, ok := inventoryMap[cards.CouponCardID]; ok {
		couponInventory = inv
		drawCardCost = drawCardCost * 0.75
	}
	if inv, ok := inventoryMap[cards.ExcessiveCelebrationCardID]; ok {
		excessiveCelebrationInventory = inv
		drawCardCost = drawCardCost * 2.0
	}
	if inv, ok := inventoryMap[cards.FullCourtPressCardID]; ok {
		fullCourtPressInventory = inv
		drawCardCost = drawCardCost * 2.0
	}
	if inv, ok := inventoryMap[cards.FullRideCardID]; ok {
		fullRideInventory = inv
		drawCardCost = 0
	}
	if cursed, curseErr := cards.HasHoochCurse(tx, lockedUser.ID, guild.GuildID); curseErr != nil {
		tx.Rollback()
		return nil, curseErr
	} else if cursed {
		drawCardCost = cards.HoochCost(drawCardCost)
		if err := cards.ConsumeHoochCurse(tx, lockedUser.ID, guild.GuildID); err != nil {
			tx.Rollback()
			return nil, err
		}
	}

	if lockedUser.CardDrawTimeoutUntil != nil && now.Before(*lockedUser.CardDrawTimeoutUntil) {
		tx.Rollback()
		return nil, &DrawTimedOutError{
			Until:     *lockedUser.CardDrawTimeoutUntil,
			Remaining: lockedUser.CardDrawTimeoutUntil.Sub(now),
		}
	}
	if lockedUser.CardDrawTimeoutUntil != nil && now.After(*lockedUser.CardDrawTimeoutUntil) {
		lockedUser.CardDrawTimeoutUntil = nil
	}

	if lockedUser.Points < drawCardCost {
		tx.Rollback()
		return nil, &InsufficientPointsError{
			Required: drawCardCost,
			Current:  lockedUser.Points,
			Action:   "draw a card",
			Guild:    guild,
		}
	}

	for _, toDelete := range []*models.UserInventory{
		horseshoeInventory, unluckyCatInventory, couponInventory,
		excessiveCelebrationInventory, fullCourtPressInventory, fullRideInventory,
	} {
		if toDelete != nil {
			if err := tx.Delete(toDelete).Error; err != nil {
				tx.Rollback()
				return nil, fmt.Errorf("error consuming draw modifier card: %v", err)
			}
		}
	}

	user = lockedUser

	if donorUserID != 0 {
		var donorUser models.User
		if err := tx.First(&donorUser, donorUserID).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("error fetching donor user: %v", err)
		}

		if err := PlayCardFromInventory(s, tx, donorUser, cards.GenerousDonationCardID); err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("error consuming Generous Donation: %v", err)
		}
	}

	var lockedGuild models.Guild
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedGuild, guild.ID).Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error locking guild: %v", err)
	}

	*guild = lockedGuild

	user.Points -= drawCardCost
	poolShare, holderCut, bagErr := DivertBagman(tx, guild, drawCardCost)
	if bagErr != nil {
		tx.Rollback()
		return nil, bagErr
	}
	guild.Pool += poolShare

	if guild.PoolDrainUntil != nil {
		if now.After(*guild.PoolDrainUntil) {
			guild.PoolDrainUntil = nil
		} else {
			poolDrainAmount := 100.0
			if guild.Pool >= poolDrainAmount {
				guild.Pool -= poolDrainAmount
			} else {
				guild.Pool = 0
			}
		}
	}

	user.CardDrawCount++
	user.TotalCardsDrawn++
	user.LastActiveAt = &now

	if err := tx.Save(&user).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	guild.TotalCardDraws++
	if err := tx.Save(&guild).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	_, distanceFromTop5, err := GetUserRankFromTop5(tx, user.ID, guild.GuildID)
	if err != nil {
		distanceFromTop5 = 0
	}
	rarityMultiplier := calculateRarityMultiplier(distanceFromTop5)

	hasSubscription := guild.SubscribedTeam != nil && *guild.SubscribedTeam != ""
	if !hasSubscription {
		var subCount int64
		if subErr := tx.Model(&models.GuildSportSubscription{}).Where("guild_id = ?", guild.GuildID).Count(&subCount).Error; subErr == nil && subCount > 0 {
			hasSubscription = true
		}
	}
	var allowedCardIDs []uint
	if guild.RestrictedDrawEnabled {
		restrictedUserIDs, restrictedUserIDsErr := guild.RestrictedDrawUserIDsSlice()
		if restrictedUserIDsErr != nil {
			log.Printf("Restricted draw users JSON invalid for guild %s: %v", guild.GuildID, restrictedUserIDsErr)
		} else {
			isRestrictedUser := false
			for _, restrictedUserID := range restrictedUserIDs {
				if restrictedUserID == userID {
					isRestrictedUser = true
					break
				}
			}

			if isRestrictedUser {
				restrictedCardIDs, restrictedCardIDsErr := guild.RestrictedDrawCardIDsSlice()
				if restrictedCardIDsErr != nil {
					log.Printf("Restricted draw cards JSON invalid for guild %s: %v", guild.GuildID, restrictedCardIDsErr)
				} else if len(restrictedCardIDs) > 0 {
					allowedCardIDs = restrictedCardIDs
				}
			}
		}
	}

	var extraCustomCards []*models.Card
	if len(allowedCardIDs) == 0 && guild.HasPremiumAccess() {
		extraCustomCards = customCardsAsDeckModels(tx, guild)
	}

	var card *models.Card
	needsMythic := guild.TotalCardDraws >= 1000 && (guild.LastMythicDrawAt == 0 || (guild.TotalCardDraws-guild.LastMythicDrawAt) >= 1000)
	needsEpic := guild.TotalCardDraws >= 100 && (guild.LastEpicDrawAt == 0 || (guild.TotalCardDraws-guild.LastEpicDrawAt) >= 100)

	if needsMythic {
		card = PickCardByRarityWithExtras(hasSubscription, "Mythic", allowedCardIDs, guild, extraCustomCards)
		if card == nil {
			card = PickRandomCardWithExtras(hasSubscription, rarityMultiplier, guild, allowedCardIDs, extraCustomCards)
		}
	} else if needsEpic {
		card = PickCardByRarityWithExtras(hasSubscription, "Epic", allowedCardIDs, guild, extraCustomCards)
		if card == nil {
			card = PickRandomCardWithExtras(hasSubscription, rarityMultiplier, guild, allowedCardIDs, extraCustomCards)
		}
	} else {
		card = PickRandomCardWithExtras(hasSubscription, rarityMultiplier, guild, allowedCardIDs, extraCustomCards)
	}

	if card == nil {
		tx.Rollback()
		return nil, ErrNoCardsAvailable
	}

	if card.CardRarity.Name == "Mythic" {
		guild.LastMythicDrawAt = guild.TotalCardDraws
	} else if card.CardRarity.Name == "Epic" {
		guild.LastEpicDrawAt = guild.TotalCardDraws
	}
	if err := tx.Save(&guild).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	drawRarity := card.CardRarity.Name
	if drawRarity == "" {
		drawRarity = card.Rarity
	}
	resolvedUsername := username
	if strings.TrimSpace(resolvedUsername) == "" {
		resolvedUsername = common.GetUsernameWithDB(tx, s, guild.GuildID, userID)
	}
	drawRecord := models.CardDrawHistory{
		GuildID:       guild.GuildID,
		UserDiscordID: userID,
		Username:      resolvedUsername,
		CardID:        card.ID,
		CardCode:      card.Code,
		CardName:      card.Name,
		Rarity:        drawRarity,
		Expansion:     card.Expansion,
		Cost:          drawCardCost,
	}
	if err := tx.Create(&drawRecord).Error; err != nil {
		log.Printf("Error recording card draw history: %v", err)
	}

	if err := processRoyaltyPayment(tx, card, cards.RoyaltyGuildID); err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error processing royalty payment: %v", err)
	}

	cardResult, targetUsername, pendingKind, err := finalizeCardEffectInTx(s, tx, &user, guild, card, userID, guild.GuildID)
	if err != nil {
		tx.Rollback()
		return nil, err
	}

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error committing transaction: %v", err)
	}

	economyService.RecordQuestEvent(db, guild.GuildID, user.DiscordID, models.QuestEventCardDrawn, 1)
	rarityKey := strings.ToLower(strings.TrimSpace(card.Rarity))
	if card.CardRarity.ID != 0 && card.CardRarity.Name != "" {
		rarityKey = strings.ToLower(strings.TrimSpace(card.CardRarity.Name))
	}
	if rarityKey == "rare" || rarityKey == "epic" || rarityKey == "mythic" {
		economyService.RecordQuestEvent(db, guild.GuildID, user.DiscordID, models.QuestEventCardRarePulled, 1)
	}

	finalUsername := common.GetUsernameWithDB(db, s, guild.GuildID, user.DiscordID)
	embed := BuildCardDrawEmbedForGuild(guild, card, cardResult, user, finalUsername, targetUsername, guild.Pool, drawCardCost, poolShare, holderCut, donorName, false)

	var spyKidsInfo *SpyKidsPityInfo
	if card.ID == cards.SpyKids3DCardID && pendingKind == "" {
		var currentGuild models.Guild
		if err := db.Where("guild_id = ?", guild.GuildID).First(&currentGuild).Error; err == nil {
			spyKidsInfo = ComputeSpyKidsInfo(&currentGuild)
		} else {
			spyKidsInfo = ComputeSpyKidsInfo(guild)
		}
	}

	var rickRollURL string
	if card.ID == cards.RickRollCardID {
		rickRollURL = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	}

	return &DrawOutcome{
		Card:            card,
		Result:          cardResult,
		User:            user,
		Guild:           *guild,
		Username:        finalUsername,
		TargetUsername:  targetUsername,
		DrawCost:        drawCardCost,
		PoolShare:       poolShare,
		BagmanCut:       holderCut,
		DonorName:       donorName,
		PendingKind:     pendingKind,
		SpyKidsInfo:     spyKidsInfo,
		RickRollURL:     rickRollURL,
		Embed:           embed,
		IsStorePurchase: false,
	}, nil
}

func ExecuteStorePurchase(s *discordgo.Session, db *gorm.DB, guild *models.Guild, userID string, username string, cardID uint) (*DrawOutcome, error) {
	if guild == nil {
		return nil, fmt.Errorf("guild is required")
	}
	if !guild.CardDrawingEnabled {
		return nil, ErrCardDrawingDisabled
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
	if result.Error != nil {
		return nil, fmt.Errorf("error fetching user: %v", result.Error)
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
		db.Save(&user)
	}

	if strings.TrimSpace(username) != "" {
		common.UpdateUserUsername(db, &user, username)
	}

	now := time.Now()
	tx := db.Begin()
	if tx.Error != nil {
		return nil, fmt.Errorf("error beginning transaction: %v", tx.Error)
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	var dbCard models.Card
	err := tx.Where("id = ? AND store_cost IS NOT NULL AND active = ?", cardID, true).
		Preload("CardRarity").
		Preload("Options").
		First(&dbCard).Error
	if err != nil {
		tx.Rollback()
		return nil, ErrStoreCardUnavailable
	}
	if !isCardAllowedForGuild(dbCard, guild) {
		tx.Rollback()
		return nil, ErrStoreCardUnavailable
	}

	card := GetCardByID(cardID)
	if card == nil {
		tx.Rollback()
		return nil, fmt.Errorf("card not found in registry")
	}

	overrides := loadCardStoreOverrides(tx, guild.GuildID)
	ov, hasOv := lookupCardStoreOverride(overrides, dbCard)
	if hasOv && !ov.Enabled {
		tx.Rollback()
		return nil, ErrStoreCardUnavailable
	}

	storeCost := 0.0
	if hasOv && ov.Price > 0 {
		storeCost = ov.Price
	} else if dbCard.StoreCost != nil {
		storeCost = math.Round(*dbCard.StoreCost*guild.EffectiveCardStoreMultiplier()*10) / 10
	}
	if storeCost <= 0 {
		tx.Rollback()
		return nil, ErrStoreCardUnavailable
	}

	var lockedUser models.User
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedUser, user.ID).Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error locking user: %v", err)
	}

	shoed, shoesErr := cards.ConcreteShoesActive(tx, lockedUser.ID, guild.GuildID)
	if shoesErr != nil {
		tx.Rollback()
		return nil, shoesErr
	}
	if shoed {
		tx.Rollback()
		return nil, ErrConcreteShoesBlocked
	}

	if cursed, curseErr := cards.HasHoochCurse(tx, lockedUser.ID, guild.GuildID); curseErr != nil {
		tx.Rollback()
		return nil, curseErr
	} else if cursed {
		storeCost = cards.HoochCost(storeCost)
		if err := cards.ConsumeHoochCurse(tx, lockedUser.ID, guild.GuildID); err != nil {
			tx.Rollback()
			return nil, err
		}
	}

	if lockedUser.CardDrawTimeoutUntil != nil && now.Before(*lockedUser.CardDrawTimeoutUntil) {
		tx.Rollback()
		return nil, &DrawTimedOutError{
			Until:     *lockedUser.CardDrawTimeoutUntil,
			Remaining: lockedUser.CardDrawTimeoutUntil.Sub(now),
		}
	}
	if lockedUser.CardDrawTimeoutUntil != nil && now.After(*lockedUser.CardDrawTimeoutUntil) {
		lockedUser.CardDrawTimeoutUntil = nil
	}

	if lockedUser.Points < storeCost {
		tx.Rollback()
		return nil, &InsufficientPointsError{
			Required: storeCost,
			Current:  lockedUser.Points,
			Action:   "purchase this card",
			Guild:    guild,
		}
	}

	user = lockedUser

	var lockedGuild models.Guild
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedGuild, guild.ID).Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error locking guild: %v", err)
	}
	*guild = lockedGuild

	user.Points -= storeCost
	poolShare, holderCut, bagErr := DivertBagman(tx, guild, storeCost)
	if bagErr != nil {
		tx.Rollback()
		return nil, bagErr
	}
	guild.Pool += poolShare

	if guild.PoolDrainUntil != nil {
		if now.After(*guild.PoolDrainUntil) {
			guild.PoolDrainUntil = nil
		} else {
			poolDrainAmount := 100.0
			if guild.Pool >= poolDrainAmount {
				guild.Pool -= poolDrainAmount
			} else {
				guild.Pool = 0
			}
		}
	}

	if err := tx.Save(&user).Error; err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Save(&guild).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	if err := processRoyaltyPayment(tx, card, cards.RoyaltyGuildID); err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error processing royalty payment: %v", err)
	}

	cardResult, targetUsername, pendingKind, err := finalizeCardEffectInTx(s, tx, &user, guild, card, userID, guild.GuildID)
	if err != nil {
		tx.Rollback()
		return nil, err
	}

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("error committing transaction: %v", err)
	}

	finalUsername := common.GetUsernameWithDB(db, s, guild.GuildID, user.DiscordID)
	embed := BuildCardDrawEmbedForGuild(guild, card, cardResult, user, finalUsername, targetUsername, guild.Pool, storeCost, poolShare, holderCut, "", true)

	var spyKidsInfo *SpyKidsPityInfo
	if card.ID == cards.SpyKids3DCardID && pendingKind == "" {
		var currentGuild models.Guild
		if err := db.Where("guild_id = ?", guild.GuildID).First(&currentGuild).Error; err == nil {
			spyKidsInfo = ComputeSpyKidsInfo(&currentGuild)
		} else {
			spyKidsInfo = ComputeSpyKidsInfo(guild)
		}
	}

	var rickRollURL string
	if card.ID == cards.RickRollCardID {
		rickRollURL = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	}

	return &DrawOutcome{
		Card:            card,
		Result:          cardResult,
		User:            user,
		Guild:           *guild,
		Username:        finalUsername,
		TargetUsername:  targetUsername,
		DrawCost:        storeCost,
		PoolShare:       poolShare,
		BagmanCut:       holderCut,
		PendingKind:     pendingKind,
		SpyKidsInfo:     spyKidsInfo,
		RickRollURL:     rickRollURL,
		Embed:           embed,
		IsStorePurchase: true,
	}, nil
}

func finalizeCardEffectInTx(
	s *discordgo.Session,
	tx *gorm.DB,
	user *models.User,
	guild *models.Guild,
	card *models.Card,
	userID string,
	guildID string,
) (*models.CardResult, string, string, error) {
	if card.AddToInventory || card.UserPlayable {
		if err := addCardToInventory(tx, user.ID, guildID, card.ID, card.Code, GetExpiresAtForNewCard(card.ID)); err != nil {
			return nil, "", "", fmt.Errorf("error adding card to inventory: %v", err)
		}
	}

	cardResult, err := card.Handler(s, tx, userID, guildID)
	if err != nil {
		return nil, "", "", fmt.Errorf("error executing card effect: %v", err)
	}
	if cardResult == nil {
		cardResult = &models.CardResult{}
	}

	if err := tx.Where("discord_id = ? AND guild_id = ?", userID, guildID).First(user).Error; err != nil {
		return nil, "", "", fmt.Errorf("error reloading user after card effect: %v", err)
	}
	if err := tx.First(guild, guild.ID).Error; err != nil {
		return nil, "", "", fmt.Errorf("error reloading guild after card effect: %v", err)
	}

	if err := processTagCards(tx, guildID); err != nil {
		return nil, "", "", fmt.Errorf("error processing tag cards: %v", err)
	}

	if cardResult.RequiresSelection {
		pendingKind := ""
		if cardResult.SelectionType == "user" {
			switch card.ID {
			case cards.TransferPortalCardID:
				pendingKind = "user_transfer_portal"
			case cards.HostileTakeoverCardID, cards.JusticeCardID:
				pendingKind = "user_range"
			default:
				pendingKind = "user"
			}
		} else if cardResult.SelectionType == "bet" {
			pendingKind = "bet"
		}

		if pendingKind != "" {
			user.Points += cardResult.PointsDelta
			if user.Points < 0 {
				user.Points = 0
			}
			guild.Pool += cardResult.PoolDelta
			if guild.Pool < 0 {
				guild.Pool = 0
			}
			if err := tx.Save(user).Error; err != nil {
				return nil, "", "", err
			}
			if err := tx.Save(guild).Error; err != nil {
				return nil, "", "", err
			}
			return cardResult, "", pendingKind, nil
		}
	}

	if !card.UserPlayable && len(card.Options) > 0 {
		user.Points += cardResult.PointsDelta
		if user.Points < 0 {
			user.Points = 0
		}
		guild.Pool += cardResult.PoolDelta
		if guild.Pool < 0 {
			guild.Pool = 0
		}
		if err := tx.Save(user).Error; err != nil {
			return nil, "", "", err
		}
		if err := tx.Save(guild).Error; err != nil {
			return nil, "", "", err
		}
		return cardResult, "", "option", nil
	}

	if cardResult.PointsDelta < 0 {
		hasMoon, err := hasMoonInInventory(tx, user.ID, guildID)
		if err != nil {
			return nil, "", "", err
		}
		if hasMoon {
			if err := PlayCardFromInventory(s, tx, *user, cards.TheMoonCardID); err != nil {
				return nil, "", "", err
			}
			randomUserID, err := getRandomUserForMoonFromCards(tx, guildID, []uint{user.ID})
			if err != nil {
				_ = cards.BurnExpiredRedshirts(tx, user.ID, guildID)
				hasActiveRedshirt, err := cards.HasActiveRedshirt(tx, user.ID, guildID)
				if err != nil {
					return nil, "", "", err
				}
				if hasActiveRedshirt {
					cardResult.PointsDelta = 0
					appendResultNote(cardResult, "Your Moon illusion tried to redirect, but no eligible users found. Your Redshirt blocked the hit!")
				} else {
					hasShield, err := hasShieldInInventory(tx, user.ID, guildID)
					if err != nil {
						return nil, "", "", err
					}
					if hasShield {
						if err := PlayCardFromInventory(s, tx, *user, cards.ShieldCardID); err != nil {
							return nil, "", "", err
						}
						cardResult.PointsDelta = 0
						appendResultNote(cardResult, "Your Moon illusion tried to redirect, but no eligible users found. Shield blocked the hit!")
					} else {
						appendResultNote(cardResult, "Your Moon illusion tried to redirect, but no eligible users found.")
					}
				}
			} else {
				var randomUser models.User
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("discord_id = ? AND guild_id = ?", randomUserID, guildID).
					First(&randomUser).Error; err != nil {
					return nil, "", "", err
				}

				redirectedLoss := -cardResult.PointsDelta
				if randomUser.Points < redirectedLoss {
					redirectedLoss = randomUser.Points
				}

				randomMention := "<@" + randomUserID + ">"
				cardResult.PointsDelta = 0
				cardResult.TargetUserID = &randomUserID
				cardResult.TargetPointsDelta = -redirectedLoss
				appendResultNote(cardResult, fmt.Sprintf("Your Moon illusion redirected the hit! %s lost %s instead!", randomMention, common.FormatCurrency(guild, redirectedLoss)))
			}
		} else {
			_ = cards.BurnExpiredRedshirts(tx, user.ID, guildID)
			hasActiveRedshirt, err := cards.HasActiveRedshirt(tx, user.ID, guildID)
			if err != nil {
				return nil, "", "", err
			}
			if hasActiveRedshirt {
				cardResult.PointsDelta = 0
				appendResultNote(cardResult, "Your Redshirt blocked the hit!")
			} else {
				hasShield, err := hasShieldInInventory(tx, user.ID, guildID)
				if err != nil {
					return nil, "", "", err
				}
				if hasShield {
					if err := PlayCardFromInventory(s, tx, *user, cards.ShieldCardID); err != nil {
						return nil, "", "", err
					}
					cardResult.PointsDelta = 0
					appendResultNote(cardResult, "Your Shield blocked the hit!")
				}
			}
		}
	}

	user.Points += cardResult.PointsDelta
	if user.Points < 0 {
		user.Points = 0
	}
	guild.Pool += cardResult.PoolDelta
	if guild.Pool < 0 {
		guild.Pool = 0
	}

	var targetUsername string
	if cardResult.TargetUserID != nil {
		var targetUser models.User
		if err := tx.Where("discord_id = ? AND guild_id = ?", *cardResult.TargetUserID, guildID).First(&targetUser).Error; err == nil {
			if cardResult.TargetPointsDelta < 0 {
				targetMention := "<@" + *cardResult.TargetUserID + ">"
				hasMoon, err := hasMoonInInventory(tx, targetUser.ID, guildID)
				if err != nil {
					return nil, "", "", err
				}
				if hasMoon {
					if err := PlayCardFromInventory(s, tx, targetUser, cards.TheMoonCardID); err != nil {
						return nil, "", "", err
					}
					randomUserID, err := getRandomUserForMoonFromCards(tx, guildID, []uint{targetUser.ID, user.ID})
					if err != nil {
						_ = cards.BurnExpiredRedshirts(tx, targetUser.ID, guildID)
						hasActiveRedshirt, err := cards.HasActiveRedshirt(tx, targetUser.ID, guildID)
						if err != nil {
							return nil, "", "", err
						}
						if hasActiveRedshirt {
							cardResult.TargetPointsDelta = 0
							appendResultNote(cardResult, fmt.Sprintf("%s's Moon illusion tried to redirect, but no eligible users found. Their Redshirt blocked the hit!", targetMention))
						} else {
							hasShield, err := hasShieldInInventory(tx, targetUser.ID, guildID)
							if err != nil {
								return nil, "", "", err
							}
							if hasShield {
								if err := PlayCardFromInventory(s, tx, targetUser, cards.ShieldCardID); err != nil {
									return nil, "", "", err
								}
								cardResult.TargetPointsDelta = 0
								appendResultNote(cardResult, fmt.Sprintf("%s's Moon illusion tried to redirect, but no eligible users found. Shield blocked the hit!", targetMention))
							} else {
								appendResultNote(cardResult, fmt.Sprintf("%s's Moon illusion tried to redirect, but no eligible users found.", targetMention))
							}
						}
					} else {
						var randomUser models.User
						if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
							Where("discord_id = ? AND guild_id = ?", randomUserID, guildID).
							First(&randomUser).Error; err != nil {
							return nil, "", "", err
						}

						redirectedLoss := -cardResult.TargetPointsDelta
						if randomUser.Points < redirectedLoss {
							redirectedLoss = randomUser.Points
						}

						randomMention := "<@" + randomUserID + ">"
						cardResult.TargetUserID = &randomUserID
						cardResult.TargetPointsDelta = -redirectedLoss
						appendResultNote(cardResult, fmt.Sprintf("%s's Moon illusion redirected the hit! %s lost %s instead!", targetMention, randomMention, common.FormatCurrency(guild, redirectedLoss)))
					}
				} else {
					_ = cards.BurnExpiredRedshirts(tx, targetUser.ID, guildID)
					hasActiveRedshirt, err := cards.HasActiveRedshirt(tx, targetUser.ID, guildID)
					if err != nil {
						return nil, "", "", err
					}
					if hasActiveRedshirt {
						cardResult.TargetPointsDelta = 0
						appendResultNote(cardResult, fmt.Sprintf("%s's Redshirt blocked the hit!", targetMention))
					} else {
						hasShield, err := hasShieldInInventory(tx, targetUser.ID, guildID)
						if err != nil {
							return nil, "", "", err
						}
						if hasShield {
							if err := PlayCardFromInventory(s, tx, targetUser, cards.ShieldCardID); err != nil {
								return nil, "", "", err
							}
							cardResult.TargetPointsDelta = 0
							appendResultNote(cardResult, fmt.Sprintf("%s's Shield blocked the hit!", targetMention))
						}
					}
				}
			}

			var userToUpdate models.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("discord_id = ? AND guild_id = ?", *cardResult.TargetUserID, guildID).
				First(&userToUpdate).Error; err == nil {

				targetPointsBefore := userToUpdate.Points
				userToUpdate.Points += cardResult.TargetPointsDelta
				if userToUpdate.Points < 0 {
					userToUpdate.Points = 0
				}
				if err := tx.Save(&userToUpdate).Error; err != nil {
					return nil, "", "", err
				}

				targetPointsAfter := userToUpdate.Points
				targetPointsDelta := targetPointsAfter - targetPointsBefore
				if *cardResult.TargetUserID != userID {
					if err := historyService.RecordCardPlayHistory(tx, guildID, *cardResult.TargetUserID, userToUpdate.ID, card.ID, card.Name, userID, targetPointsBefore, targetPointsAfter, targetPointsDelta, nil, nil, nil); err != nil {
						log.Printf("Error recording card play history for target: %v", err)
					}
				}
			}
			targetUsername = common.GetUsernameWithDB(tx, s, guildID, *cardResult.TargetUserID)
		}
	}

	if err := tx.Save(user).Error; err != nil {
		return nil, "", "", err
	}
	if err := tx.Save(guild).Error; err != nil {
		return nil, "", "", err
	}

	if cardResult != nil && cardResult.Message != "" {
		cardResult.Message = common.FormatCardCurrencyText(guild, cardResult.Message)
	}

	return cardResult, targetUsername, "", nil
}

func appendResultNote(res *models.CardResult, note string) {
	if res == nil || note == "" {
		return
	}
	if res.Message == "" {
		res.Message = note
	} else {
		res.Message += " (" + note + ")"
	}
}
