package storeService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/competitionService"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type UpsertCustomItemParams struct {
	GuildID           string
	ItemType          string // "custom_voucher" | "discord_role"
	Name              string
	Description       string
	Emoji             string
	Price             float64
	Enabled           bool
	StockRemaining    *int
	MaxPerUser        int
	CooldownHours     int
	RoleID            string
	RoleDurationHours int
	SendPointsToPool  bool
}

func UpsertUtilityConfig(
	db *gorm.DB,
	guildID string,
	refKey string,
	price float64,
	enabled bool,
	sendToPool bool,
	stockRemaining *int,
	maxPerUser int,
	cooldownHours int,
) (*models.GuildStoreItem, error) {
	spec, ok := FindUtilitySpec(refKey)
	if !ok {
		return nil, ErrStoreItemNotFound
	}
	if price <= 0 {
		return nil, errors.New("price must be greater than 0")
	}
	row, err := getOrCreateUtilityItem(db, guildID, spec)
	if err != nil {
		return nil, err
	}
	row.Price = price
	row.Enabled = enabled
	row.SendPointsToPool = sendToPool
	row.StockRemaining = stockRemaining
	if maxPerUser >= 0 {
		row.MaxPerUser = maxPerUser
	}
	if cooldownHours >= 0 {
		row.CooldownHours = cooldownHours
	}
	if err := db.Save(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func CreateStoreItem(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	params UpsertCustomItemParams,
) (*models.GuildStoreItem, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return nil, errors.New("item name is required")
	}
	if params.Price <= 0 {
		return nil, errors.New("price must be greater than 0")
	}

	itemType := strings.TrimSpace(params.ItemType)
	var roleIDPtr *string
	var roleName string

	switch itemType {
	case models.StoreItemTypeDiscordRole:
		if !guild.HasPremiumAccess() {
			return nil, ErrRoleRewardRequiresPro
		}
		rid := strings.TrimSpace(params.RoleID)
		if rid == "" {
			return nil, errors.New("roleId is required for Discord role rewards")
		}
		rName, rErr := competitionService.ValidateWinnerRole(s, guild.GuildID, rid)
		if rErr != nil {
			return nil, rErr
		}
		roleIDPtr = &rid
		roleName = rName
	case models.StoreItemTypeCustomVoucher:
		if !guild.HasPremiumAccess() {
			var existingCount int64
			db.Model(&models.GuildStoreItem{}).
				Where("guild_id = ? AND item_type = ? AND deleted_at IS NULL", guild.GuildID, models.StoreItemTypeCustomVoucher).
				Count(&existingCount)
			if int(existingCount) >= FreeCustomVoucherLimit {
				return nil, ErrVoucherLimitReached
			}
		}
	default:
		return nil, fmt.Errorf("unsupported store item type %q", itemType)
	}

	emoji := strings.TrimSpace(params.Emoji)

	item := models.GuildStoreItem{
		GuildID:           guild.GuildID,
		ItemType:          itemType,
		Name:              truncateStr(name, 100),
		Description:       truncateStr(strings.TrimSpace(params.Description), 300),
		Emoji:             truncateStr(emoji, 32),
		Price:             params.Price,
		Enabled:           params.Enabled,
		StockRemaining:    params.StockRemaining,
		MaxPerUser:        maxInt(0, params.MaxPerUser),
		CooldownHours:     maxInt(0, params.CooldownHours),
		RoleID:            roleIDPtr,
		RoleName:          roleName,
		RoleDurationHours: maxInt(0, params.RoleDurationHours),
		SendPointsToPool:  params.SendPointsToPool,
	}
	if err := db.Create(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func UpdateStoreItem(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	itemID uint,
	params UpsertCustomItemParams,
) (*models.GuildStoreItem, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	var item models.GuildStoreItem
	if err := db.Where("id = ? AND guild_id = ? AND deleted_at IS NULL", itemID, guild.GuildID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrStoreItemNotFound
		}
		return nil, err
	}
	if item.ItemType != models.StoreItemTypeCustomVoucher && item.ItemType != models.StoreItemTypeDiscordRole {
		return nil, errors.New("use utility or card override endpoints for built-in items")
	}
	if name := strings.TrimSpace(params.Name); name != "" {
		item.Name = truncateStr(name, 100)
	}
	if params.Price <= 0 {
		return nil, errors.New("price must be greater than 0")
	}
	item.Price = params.Price
	item.Description = truncateStr(strings.TrimSpace(params.Description), 300)
	item.Emoji = truncateStr(strings.TrimSpace(params.Emoji), 32)
	item.Enabled = params.Enabled
	item.StockRemaining = params.StockRemaining
	item.MaxPerUser = maxInt(0, params.MaxPerUser)
	item.CooldownHours = maxInt(0, params.CooldownHours)
	item.SendPointsToPool = params.SendPointsToPool

	if item.ItemType == models.StoreItemTypeDiscordRole {
		item.RoleDurationHours = maxInt(0, params.RoleDurationHours)
		if rid := strings.TrimSpace(params.RoleID); rid != "" && (item.RoleID == nil || *item.RoleID != rid) {
			rName, rErr := competitionService.ValidateWinnerRole(s, guild.GuildID, rid)
			if rErr != nil {
				return nil, rErr
			}
			item.RoleID = &rid
			item.RoleName = rName
		}
	}

	if err := db.Save(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func DeleteStoreItem(db *gorm.DB, guildID string, itemID uint) error {
	var item models.GuildStoreItem
	if err := db.Where("id = ? AND guild_id = ? AND deleted_at IS NULL", itemID, guildID).First(&item).Error; err != nil {
		return ErrStoreItemNotFound
	}
	if item.ItemType != models.StoreItemTypeCustomVoucher && item.ItemType != models.StoreItemTypeDiscordRole {
		return errors.New("built-in utilities cannot be deleted; disable them instead")
	}
	return db.Delete(&item).Error
}

func UpsertCardOverride(db *gorm.DB, guildID string, cardID uint, enabled bool, price float64) (*models.GuildStoreItem, error) {
	var card models.Card
	if err := db.First(&card, "id = ?", cardID).Error; err != nil {
		return nil, errors.New("card not found")
	}
	if price < 0 {
		return nil, errors.New("price cannot be negative")
	}
	refKey := strings.TrimSpace(card.Code)
	if refKey == "" {
		refKey = fmt.Sprintf("%d", card.ID)
	}
	var row models.GuildStoreItem
	err := db.Where("guild_id = ? AND item_type = ? AND ref_key = ? AND deleted_at IS NULL",
		guildID, models.StoreItemTypeCardOverride, refKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = models.GuildStoreItem{
			GuildID:          guildID,
			ItemType:         models.StoreItemTypeCardOverride,
			RefKey:           refKey,
			Name:             card.Name,
			Price:            price,
			Enabled:          enabled,
			SendPointsToPool: true,
		}
		if err := db.Create(&row).Error; err != nil {
			return nil, err
		}
		return &row, nil
	}
	if err != nil {
		return nil, err
	}
	row.Enabled = enabled
	row.Price = price
	if err := db.Save(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func truncateStr(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
