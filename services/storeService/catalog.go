package storeService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"strings"
	"time"

	"gorm.io/gorm"
)

const FreeCustomVoucherLimit = 3

type UtilitySpec struct {
	RefKey         string
	Name           string
	Description    string
	Emoji          string
	DefaultPrice   float64
	Consumable     bool
	DefaultEnabled bool
	SortOrder      int
}

var defaultUtilitySpecs = []UtilitySpec{
	{
		RefKey:         models.UtilityStreakFreeze,
		Name:           "Streak Freeze",
		Description:    "Automatically protects your /daily check-in streak if you miss 1 UTC day.",
		Emoji:          "",
		DefaultPrice:   75,
		Consumable:     true,
		DefaultEnabled: true,
		SortOrder:      1,
	},
	{
		RefKey:         models.UtilityDoubleTimeBoost,
		Name:           "Double-Time Boost (24h)",
		Description:    "Earn 2x chat message points across this server for the next 24 hours.",
		Emoji:          "",
		DefaultPrice:   200,
		Consumable:     false,
		DefaultEnabled: true,
		SortOrder:      2,
	},
	{
		RefKey:         models.UtilityDrawCooldownReset,
		Name:           "Draw Cooldown Reset",
		Description:    "Immediately resets your escalating /draw-card cost cycle back to base.",
		Emoji:          "",
		DefaultPrice:   125,
		Consumable:     false,
		DefaultEnabled: true,
		SortOrder:      3,
	},
	{
		RefKey:         models.UtilityExtraNominationSlot,
		Name:           "Extra Nomination Slot",
		Description:    "Allows +1 active queued Watchlist pick beyond the server per-user cap.",
		Emoji:          "",
		DefaultPrice:   100,
		Consumable:     true,
		DefaultEnabled: true,
		SortOrder:      4,
	},
	{
		RefKey:         models.UtilityCustomBetPass,
		Name:           "Custom Bet Pass",
		Description:    "Create 1 custom bet even when custom bet creation is limited to admins/roles.",
		Emoji:          "",
		DefaultPrice:   150,
		Consumable:     true,
		DefaultEnabled: false,
		SortOrder:      5,
	},
	{
		RefKey:         models.UtilityWheelBoostTicket,
		Name:           "Wheel Boost Ticket",
		Description:    "Boost a queued Watchlist title's wheel spin odds on lists with Wheel Boosts enabled.",
		Emoji:          "",
		DefaultPrice:   150,
		Consumable:     true,
		DefaultEnabled: true,
		SortOrder:      6,
	},
}

func DefaultUtilitySpecs() []UtilitySpec {
	out := make([]UtilitySpec, len(defaultUtilitySpecs))
	copy(out, defaultUtilitySpecs)
	return out
}

func FindUtilitySpec(refKey string) (UtilitySpec, bool) {
	clean := strings.TrimSpace(refKey)
	for _, spec := range defaultUtilitySpecs {
		if spec.RefKey == clean {
			return spec, true
		}
	}
	return UtilitySpec{}, false
}

type UtilityModuleContext struct {
	HasRiggedWatchlistList bool
	HasCappedWatchlistList bool
}

func LoadUtilityModuleContext(db *gorm.DB, guild *models.Guild) UtilityModuleContext {
	if db == nil || guild == nil || !guild.WatchlistExpansion {
		return UtilityModuleContext{}
	}
	var rows []struct {
		SpinRiggingEnabled bool
		MaxItemsPerUser    int
	}
	if err := db.Model(&models.WatchlistList{}).
		Select("spin_rigging_enabled, max_items_per_user").
		Where("guild_id = ? AND is_personal = ? AND deleted_at IS NULL", guild.GuildID, false).
		Find(&rows).Error; err != nil {
		return UtilityModuleContext{}
	}
	var ctx UtilityModuleContext
	for _, r := range rows {
		if r.SpinRiggingEnabled {
			ctx.HasRiggedWatchlistList = true
		}
		if r.MaxItemsPerUser > 0 {
			ctx.HasCappedWatchlistList = true
		}
	}
	return ctx
}

// UtilityVisibility returns whether a utility is relevant for the guild and a short reason when hidden.
func UtilityVisibility(guild *models.Guild, refKey string, ctx UtilityModuleContext) (bool, string) {
	if guild == nil {
		return true, ""
	}
	switch refKey {
	case models.UtilityDrawCooldownReset:
		if !guild.CardDrawingEnabled {
			return false, "Hidden (Cards Disabled)"
		}
		return true, ""
	case models.UtilityExtraNominationSlot:
		if !guild.WatchlistExpansion {
			return false, "Hidden (Watchlist Disabled)"
		}
		if !ctx.HasCappedWatchlistList {
			return false, "Hidden (No List Per-User Cap)"
		}
		return true, ""
	case models.UtilityCustomBetPass:
		if guild.NormalizedCustomBetsMode() == models.CustomBetsModeEveryone {
			return false, "Hidden (Everyone Can Bet)"
		}
		return true, ""
	case models.UtilityWheelBoostTicket:
		if !guild.WatchlistExpansion {
			return false, "Hidden (Watchlist Disabled)"
		}
		if !ctx.HasRiggedWatchlistList {
			return false, "Hidden (No List Uses Wheel Boosts)"
		}
		return true, ""
	default:
		return true, ""
	}
}

func ShouldShowUtilityWithContext(guild *models.Guild, refKey string, ctx UtilityModuleContext) bool {
	visible, _ := UtilityVisibility(guild, refKey, ctx)
	return visible
}

// ShouldShowUtility applies smart per-server module visibility rules when list context is unavailable.
func ShouldShowUtility(guild *models.Guild, refKey string) bool {
	return ShouldShowUtilityWithContext(guild, refKey, UtilityModuleContext{
		HasRiggedWatchlistList: true,
		HasCappedWatchlistList: true,
	})
}

type StoreItemView struct {
	ID                uint    `json:"id"`
	ItemType          string  `json:"itemType"`
	RefKey            string  `json:"refKey,omitempty"`
	Name              string  `json:"name"`
	Description       string  `json:"description"`
	Emoji             string  `json:"emoji"`
	Price             float64 `json:"price"`
	Enabled           bool    `json:"enabled"`
	StockRemaining    *int    `json:"stockRemaining"`
	MaxPerUser        int     `json:"maxPerUser"`
	CooldownHours     int     `json:"cooldownHours"`
	RoleID            *string `json:"roleId,omitempty"`
	RoleName          string  `json:"roleName,omitempty"`
	RoleDurationHours int     `json:"roleDurationHours"`
	SendPointsToPool  bool    `json:"sendPointsToPool"`
	Consumable         bool    `json:"consumable"`
	OwnedQuantity      int     `json:"ownedQuantity,omitempty"`
	ModuleHidden       bool    `json:"moduleHidden,omitempty"`
	ModuleHiddenReason string  `json:"moduleHiddenReason,omitempty"`
}

type MyStoreItemView struct {
	Key         string     `json:"key"`
	Kind        string     `json:"kind"` // "consumable" | "active_boost" | "timed_role"
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Emoji       string     `json:"emoji"`
	Quantity    int        `json:"quantity,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	RoleID      *string    `json:"roleId,omitempty"`
}

type CardOverrideDTO struct {
	CardID   uint    `json:"cardId"`
	CardCode string  `json:"cardCode"`
	Enabled  bool    `json:"enabled"`
	Price    float64 `json:"price"`
}

type GuildStoreCatalog struct {
	Utilities        []StoreItemView            `json:"utilities"`
	Roles            []StoreItemView            `json:"roles"`
	Vouchers         []StoreItemView            `json:"vouchers"`
	AdminItems       []StoreItemView            `json:"adminItems"`
	CardStore        *cardService.StoreCatalog  `json:"cardStore"`
	CardOverrides    map[string]CardOverrideDTO `json:"cardOverrides"`
	AllCards         []AdminCardCatalogEntry    `json:"allCards"`
	MyItems          []MyStoreItemView          `json:"myItems"`
	UserPoints       float64                    `json:"userPoints"`
	FreeVoucherCount int                        `json:"freeVoucherCount"`
	FreeVoucherLimit int                        `json:"freeVoucherLimit"`
}

type AdminCardCatalogEntry struct {
	CardID       uint    `json:"cardId"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	Rarity       string  `json:"rarity"`
	Expansion    string  `json:"expansion"`
	DefaultCost  float64 `json:"defaultCost"`
	Enabled      bool    `json:"enabled"`
	OverrideCost float64 `json:"overrideCost"`
}

func BuildStoreCatalog(db *gorm.DB, guild *models.Guild, userDiscordID string) (*GuildStoreCatalog, error) {
	if db == nil || guild == nil {
		return nil, fmt.Errorf("db and guild are required")
	}
	guildID := guild.GuildID

	var user models.User
	err := db.Where("discord_id = ? AND guild_id = ? AND deleted_at IS NULL", userDiscordID, guildID).First(&user).Error
	if err == gorm.ErrRecordNotFound {
		user.Points = guild.StartingPoints
	} else if err != nil {
		return nil, err
	}

	var dbItems []models.GuildStoreItem
	if err := db.Where("guild_id = ? AND deleted_at IS NULL", guildID).
		Order("sort_order ASC, id ASC").Find(&dbItems).Error; err != nil {
		return nil, err
	}

	utilityOverrides := make(map[string]models.GuildStoreItem)
	cardOverrides := make(map[string]CardOverrideDTO)
	var roleItems, voucherItems []models.GuildStoreItem
	for _, it := range dbItems {
		switch it.ItemType {
		case models.StoreItemTypeUtility:
			utilityOverrides[it.RefKey] = it
		case models.StoreItemTypeCardOverride:
			cardOverrides[strings.ToLower(strings.TrimSpace(it.RefKey))] = CardOverrideDTO{
				CardCode: it.RefKey,
				Enabled:  it.Enabled,
				Price:    it.Price,
			}
		case models.StoreItemTypeDiscordRole:
			roleItems = append(roleItems, it)
		case models.StoreItemTypeCustomVoucher:
			voucherItems = append(voucherItems, it)
		}
	}

	var ownedRows []models.UserStoreItem
	db.Where("guild_id = ? AND user_discord_id = ? AND quantity > 0 AND deleted_at IS NULL",
		guildID, userDiscordID).Find(&ownedRows)
	ownedQty := make(map[string]int, len(ownedRows))
	for _, r := range ownedRows {
		ownedQty[r.RefKey] = r.Quantity
	}

	utilities := make([]StoreItemView, 0, len(defaultUtilitySpecs))
	adminItems := make([]StoreItemView, 0, len(defaultUtilitySpecs)+len(roleItems)+len(voucherItems))
	modCtx := LoadUtilityModuleContext(db, guild)

	for _, spec := range defaultUtilitySpecs {
		enabled := spec.DefaultEnabled
		price := spec.DefaultPrice
		name := spec.Name
		desc := spec.Description
		emoji := spec.Emoji
		sendPool := false
		maxPerUser := 0
		cooldownHours := 0
		var stock *int
		var rowID uint

		if ov, ok := utilityOverrides[spec.RefKey]; ok {
			rowID = ov.ID
			enabled = ov.Enabled
			if ov.Price > 0 {
				price = ov.Price
			}
			if strings.TrimSpace(ov.Name) != "" {
				name = ov.Name
			}
			if strings.TrimSpace(ov.Description) != "" {
				desc = ov.Description
			}
			sendPool = ov.SendPointsToPool
			maxPerUser = ov.MaxPerUser
			cooldownHours = ov.CooldownHours
			stock = ov.StockRemaining
		}

		moduleVisible, hiddenReason := UtilityVisibility(guild, spec.RefKey, modCtx)
		view := StoreItemView{
			ID:                 rowID,
			ItemType:           models.StoreItemTypeUtility,
			RefKey:             spec.RefKey,
			Name:               name,
			Description:        desc,
			Emoji:              emoji,
			Price:              price,
			Enabled:            enabled,
			StockRemaining:     stock,
			MaxPerUser:         maxPerUser,
			CooldownHours:      cooldownHours,
			SendPointsToPool:   sendPool,
			Consumable:         spec.Consumable,
			OwnedQuantity:      ownedQty[spec.RefKey],
			ModuleHidden:       !moduleVisible,
			ModuleHiddenReason: hiddenReason,
		}
		adminItems = append(adminItems, view)
		if enabled && moduleVisible {
			utilities = append(utilities, view)
		}
	}

	roles := make([]StoreItemView, 0, len(roleItems))
	for _, it := range roleItems {
		v := modelToStoreItemView(it)
		adminItems = append(adminItems, v)
		if it.Enabled {
			roles = append(roles, v)
		}
	}

	vouchers := make([]StoreItemView, 0, len(voucherItems))
	for _, it := range voucherItems {
		v := modelToStoreItemView(it)
		adminItems = append(adminItems, v)
		if it.Enabled {
			vouchers = append(vouchers, v)
		}
	}

	var cardStore *cardService.StoreCatalog
	if guild.CardDrawingEnabled {
		if cs, cErr := cardService.ListStoreCards(db, guild, userDiscordID); cErr == nil {
			cardStore = cs
		}
	}
	if cardStore == nil {
		cardStore = &cardService.StoreCatalog{Items: []cardService.StoreCardItem{}, UserPoints: user.Points}
	}

	// Build full purchasable cards list for Manage Store (including disabled overrides)
	var dbCards []models.Card
	db.Where("store_cost IS NOT NULL AND active = ?", true).Preload("CardRarity").Order("rarity_id, name").Find(&dbCards)
	allCards := make([]AdminCardCatalogEntry, 0, len(dbCards))
	for _, c := range dbCards {
		defCost := 0.0
		if c.StoreCost != nil {
			defCost = *c.StoreCost
		}
		if defCost <= 0 {
			continue
		}
		enabled := true
		ovCost := 0.0
		if ov, ok := cardOverrides[strings.ToLower(strings.TrimSpace(c.Code))]; ok {
			enabled = ov.Enabled
			ovCost = ov.Price
		}
		rarity := c.Rarity
		if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
			rarity = c.CardRarity.Name
		}
		allCards = append(allCards, AdminCardCatalogEntry{
			CardID:       c.ID,
			Code:         c.Code,
			Name:         c.Name,
			Rarity:       rarity,
			Expansion:    c.Expansion,
			DefaultCost:  defCost,
			Enabled:      enabled,
			OverrideCost: ovCost,
		})
	}

	myItems := make([]MyStoreItemView, 0)
	now := time.Now().UTC()
	if user.DoublePointsUntil != nil && user.DoublePointsUntil.After(now) {
		exp := *user.DoublePointsUntil
		dblEmoji := ""
		if spec, ok := FindUtilitySpec(models.UtilityDoubleTimeBoost); ok {
			dblEmoji = spec.Emoji
		}
		myItems = append(myItems, MyStoreItemView{
			Key:         models.UtilityDoubleTimeBoost,
			Kind:        "active_boost",
			Name:        "Double-Time Boost (2x Chat Points)",
			Description: "Active 2x chat point earnings across this server.",
			Emoji:       dblEmoji,
			ExpiresAt:   &exp,
		})
	}
	for _, spec := range defaultUtilitySpecs {
		if q := ownedQty[spec.RefKey]; q > 0 {
			myItems = append(myItems, MyStoreItemView{
				Key:         spec.RefKey,
				Kind:        "consumable",
				Name:        spec.Name,
				Description: spec.Description,
				Emoji:       spec.Emoji,
				Quantity:    q,
			})
		}
	}
	var activeRoles []models.StorePurchase
	db.Where("guild_id = ? AND discord_id = ? AND item_type = ? AND status = ? AND role_expired = ? AND expires_at IS NOT NULL AND expires_at > ?",
		guildID, userDiscordID, models.StoreItemTypeDiscordRole, models.StorePurchaseAutoFulfilled, false, now).
		Find(&activeRoles)
	for _, rp := range activeRoles {
		myItems = append(myItems, MyStoreItemView{
			Key:         fmt.Sprintf("role_%d", rp.ID),
			Kind:        "timed_role",
			Name:        rp.ItemNameSnapshot,
			Description: "Timed Discord role reward currently active.",
			Emoji:       "🎭",
			ExpiresAt:   rp.ExpiresAt,
			RoleID:      rp.RoleID,
		})
	}

	return &GuildStoreCatalog{
		Utilities:        utilities,
		Roles:            roles,
		Vouchers:         vouchers,
		AdminItems:       adminItems,
		CardStore:        cardStore,
		CardOverrides:    cardOverrides,
		AllCards:         allCards,
		MyItems:          myItems,
		UserPoints:       user.Points,
		FreeVoucherCount: len(voucherItems),
		FreeVoucherLimit: FreeCustomVoucherLimit,
	}, nil
}

func modelToStoreItemView(it models.GuildStoreItem) StoreItemView {
	return StoreItemView{
		ID:                it.ID,
		ItemType:          it.ItemType,
		RefKey:            it.RefKey,
		Name:              it.Name,
		Description:       it.Description,
		Emoji:             it.Emoji,
		Price:             it.Price,
		Enabled:           it.Enabled,
		StockRemaining:    it.StockRemaining,
		MaxPerUser:        it.MaxPerUser,
		CooldownHours:     it.CooldownHours,
		RoleID:            it.RoleID,
		RoleName:          it.RoleName,
		RoleDurationHours: it.RoleDurationHours,
		SendPointsToPool:  it.SendPointsToPool,
	}
}
