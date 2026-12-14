package storeService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/watchlistService"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrStoreItemNotFound     = errors.New("store item not found or currently disabled")
	ErrStoreOutOfStock       = errors.New("this store item is out of stock")
	ErrStoreMaxPerUser       = errors.New("you have reached the purchase limit for this item")
	ErrStoreCooldownActive   = errors.New("this item is on cooldown for you")
	ErrInsufficientPoints    = errors.New("insufficient points for this purchase")
	ErrPurchaseNotPending    = errors.New("this purchase has already been fulfilled or refunded")
	ErrVoucherLimitReached   = errors.New("free servers can create up to 3 custom vouchers (upgrade to PerfectOdds Pro for unlimited)")
	ErrRoleRewardRequiresPro = errors.New("Discord role rewards require PerfectOdds Pro")
)

type PurchaseResult struct {
	Purchase     models.StorePurchase
	NewBalance   float64
	Message      string
	RoleFallback string
}

func resolveFulfillmentChannel(guild *models.Guild) string {
	if guild == nil {
		return ""
	}
	if ch := strings.TrimSpace(guild.StoreFulfillmentChannelID); ch != "" {
		return ch
	}
	return strings.TrimSpace(guild.BetChannelID)
}

// getOrCreateUtilityItem loads or seeds the GuildStoreItem row for a built-in utility inside tx.
func getOrCreateUtilityItem(tx *gorm.DB, guildID string, spec UtilitySpec) (*models.GuildStoreItem, error) {
	var row models.GuildStoreItem
	err := tx.Where("guild_id = ? AND item_type = ? AND ref_key = ? AND deleted_at IS NULL",
		guildID, models.StoreItemTypeUtility, spec.RefKey).First(&row).Error
	if err == nil {
		return &row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row = models.GuildStoreItem{
		GuildID:     guildID,
		ItemType:    models.StoreItemTypeUtility,
		RefKey:      spec.RefKey,
		Name:        spec.Name,
		Description: spec.Description,
		Emoji:       spec.Emoji,
		Price:       spec.DefaultPrice,
		Enabled:     spec.DefaultEnabled,
		SortOrder:   spec.SortOrder,
	}
	if err := tx.Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func BuyStoreItem(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	userDiscordID string,
	username string,
	itemID uint,
	utilityRefKey string,
) (*PurchaseResult, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	guildID := guild.GuildID

	var resultOut PurchaseResult
	var roleAssignNote string
	var createdPurchase models.StorePurchase
	var purchasedItem models.GuildStoreItem

	err := db.Transaction(func(tx *gorm.DB) error {
		var item models.GuildStoreItem
		if strings.TrimSpace(utilityRefKey) != "" {
			spec, ok := FindUtilitySpec(utilityRefKey)
			if !ok {
				return ErrStoreItemNotFound
			}
			uRow, uErr := getOrCreateUtilityItem(tx, guildID, spec)
			if uErr != nil {
				return uErr
			}
			item = *uRow
		} else {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND guild_id = ? AND deleted_at IS NULL", itemID, guildID).
				First(&item).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrStoreItemNotFound
				}
				return err
			}
		}

		if !item.Enabled || item.Price <= 0 {
			return ErrStoreItemNotFound
		}
		if item.ItemType == models.StoreItemTypeUtility {
			visible := true
			if item.RefKey == models.UtilityWheelBoostTicket || item.RefKey == models.UtilityExtraNominationSlot {
				modCtx := LoadUtilityModuleContext(tx, guild)
				visible = ShouldShowUtilityWithContext(guild, item.RefKey, modCtx)
			} else {
				visible = ShouldShowUtility(guild, item.RefKey)
			}
			if !visible {
				return ErrStoreItemNotFound
			}
		}
		if item.StockRemaining != nil && *item.StockRemaining <= 0 {
			return ErrStoreOutOfStock
		}

		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: userDiscordID, GuildID: guildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			user.Points = guild.StartingPoints
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, user.ID).Error; err != nil {
			return err
		}

		if item.MaxPerUser > 0 {
			var boughtCount int64
			tx.Model(&models.StorePurchase{}).
				Where("guild_id = ? AND discord_id = ? AND store_item_id = ? AND status <> ? AND deleted_at IS NULL",
					guildID, userDiscordID, item.ID, models.StorePurchaseRefunded).
				Count(&boughtCount)
			if int(boughtCount) >= item.MaxPerUser {
				return ErrStoreMaxPerUser
			}
		}

		if item.CooldownHours > 0 {
			cutoff := time.Now().UTC().Add(-time.Duration(item.CooldownHours) * time.Hour)
			var recentCount int64
			tx.Model(&models.StorePurchase{}).
				Where("guild_id = ? AND discord_id = ? AND store_item_id = ? AND status <> ? AND created_at > ? AND deleted_at IS NULL",
					guildID, userDiscordID, item.ID, models.StorePurchaseRefunded, cutoff).
				Count(&recentCount)
			if recentCount > 0 {
				return fmt.Errorf("%w (cooldown: %dh)", ErrStoreCooldownActive, item.CooldownHours)
			}
		}

		if user.Points < item.Price {
			return fmt.Errorf("%w (need %s, you have %s)",
				ErrInsufficientPoints,
				common.FormatCurrency(guild, item.Price),
				common.FormatCurrency(guild, user.Points),
			)
		}

		now := time.Now().UTC()
		userUpdates := map[string]interface{}{
			"points":         gorm.Expr("points - ?", item.Price),
			"last_active_at": &now,
		}
		if strings.TrimSpace(username) != "" {
			userUpdates["username"] = strings.TrimSpace(username)
		}

		status := models.StorePurchaseAutoFulfilled
		var expiresAt *time.Time
		switch item.ItemType {
		case models.StoreItemTypeUtility:
			switch item.RefKey {
			case models.UtilityDoubleTimeBoost:
				base := now
				if user.DoublePointsUntil != nil && user.DoublePointsUntil.After(now) {
					base = *user.DoublePointsUntil
				}
				exp := base.Add(24 * time.Hour)
				userUpdates["double_points_until"] = &exp
				expiresAt = &exp
				resultOut.Message = fmt.Sprintf("⚡ **%s** activated! You now earn **2x chat points** until <t:%d:f>.", item.Name, exp.Unix())
			case models.UtilityDrawCooldownReset:
				userUpdates["card_draw_count"] = 0
				userUpdates["first_card_draw_cycle"] = nil
				resultOut.Message = fmt.Sprintf("🔄 **%s** used! Your card draw cost cycle has been reset.", item.Name)
			default:
				if err := addUserStoreItemQty(tx, guildID, userDiscordID, item.RefKey, 1); err != nil {
					return err
				}
				prefix := ""
				if e := strings.TrimSpace(item.Emoji); e != "" {
					prefix = e + " "
				}
				resultOut.Message = fmt.Sprintf("%sPurchased **%s**! Added to your Store items.", prefix, item.Name)
			}
		case models.StoreItemTypeDiscordRole:
			if item.RoleDurationHours > 0 {
				exp := now.Add(time.Duration(item.RoleDurationHours) * time.Hour)
				expiresAt = &exp
			}
			resultOut.Message = fmt.Sprintf("🎭 Purchased role reward **%s**!", item.Name)
		case models.StoreItemTypeCustomVoucher:
			status = models.StorePurchasePending
			resultOut.Message = fmt.Sprintf("🎟️ Purchased **%s**! Posted to the server fulfillment queue for an admin to fulfill.", item.Name)
		default:
			return ErrStoreItemNotFound
		}

		if err := tx.Model(&models.User{}).Where("id = ?", user.ID).Updates(userUpdates).Error; err != nil {
			return err
		}

		if item.StockRemaining != nil {
			stockUpd := tx.Model(&models.GuildStoreItem{}).
				Where("id = ? AND stock_remaining > 0", item.ID).
				Update("stock_remaining", gorm.Expr("stock_remaining - 1"))
			if stockUpd.Error != nil {
				return stockUpd.Error
			}
			if stockUpd.RowsAffected == 0 {
				return ErrStoreOutOfStock
			}
		}

		if item.SendPointsToPool {
			if err := tx.Model(&models.Guild{}).
				Where("guild_id = ?", guildID).
				UpdateColumn("pool", gorm.Expr("pool + ?", item.Price)).Error; err != nil {
				return err
			}
		}

		purchase := models.StorePurchase{
			GuildID:          guildID,
			UserID:           user.ID,
			DiscordID:        userDiscordID,
			Username:         strings.TrimSpace(username),
			StoreItemID:      item.ID,
			RefKey:           item.RefKey,
			ItemType:         item.ItemType,
			ItemNameSnapshot: item.Name,
			PricePaid:        item.Price,
			Status:           status,
			SendPointsToPool: item.SendPointsToPool,
			RoleID:           item.RoleID,
			ExpiresAt:        expiresAt,
		}
		if err := tx.Create(&purchase).Error; err != nil {
			return err
		}

		resultOut.NewBalance = user.Points - item.Price
		createdPurchase = purchase
		purchasedItem = item
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Post-commit Discord side effects (never fail the purchase; no DMs)
	channelID := resolveFulfillmentChannel(guild)
	if purchasedItem.ItemType == models.StoreItemTypeDiscordRole && purchasedItem.RoleID != nil && *purchasedItem.RoleID != "" {
		if s != nil {
			if rErr := s.GuildMemberRoleAdd(guildID, userDiscordID, *purchasedItem.RoleID); rErr != nil {
				roleAssignNote = fmt.Sprintf("⚠️ Could not auto-assign <@&%s> to <@%s>. Ensure the bot has **Manage Roles** permission and its role sits above the reward role in **Server Settings → Roles**.",
					*purchasedItem.RoleID, userDiscordID)
				if channelID != "" {
					_, _ = s.ChannelMessageSend(channelID, roleAssignNote)
				}
			}
		}
	} else if purchasedItem.ItemType == models.StoreItemTypeCustomVoucher && s != nil && channelID != "" {
		msgPayload := buildVoucherFulfillmentMessage(guild, &createdPurchase, purchasedItem.Emoji)
		if msg, mErr := s.ChannelMessageSendComplex(channelID, msgPayload); mErr == nil && msg != nil {
			msgID := msg.ID
			createdPurchase.ChannelID = channelID
			createdPurchase.MessageID = &msgID
			_ = db.Model(&models.StorePurchase{}).Where("id = ?", createdPurchase.ID).
				Updates(map[string]interface{}{"channel_id": channelID, "message_id": msgID}).Error
		}
	}

	watchlistService.LogActivity(db, guildID, nil, userDiscordID, username,
		models.ActivityCategoryConsole, "store_purchase", purchasedItem.Name,
		fmt.Sprintf("Paid %s", common.FormatCurrency(guild, purchasedItem.Price)))

	economyService.RecordQuestEvent(db, guildID, userDiscordID, models.QuestEventStorePurchase, 1)

	resultOut.Purchase = createdPurchase
	resultOut.RoleFallback = roleAssignNote
	return &resultOut, nil
}

func addUserStoreItemQty(tx *gorm.DB, guildID, discordID, refKey string, delta int) error {
	var row models.UserStoreItem
	err := tx.Where("guild_id = ? AND user_discord_id = ? AND ref_key = ? AND deleted_at IS NULL",
		guildID, discordID, refKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = models.UserStoreItem{
			GuildID:       guildID,
			UserDiscordID: discordID,
			RefKey:        refKey,
			Quantity:      delta,
		}
		return tx.Create(&row).Error
	}
	if err != nil {
		return err
	}
	return tx.Model(&models.UserStoreItem{}).Where("id = ?", row.ID).
		Update("quantity", gorm.Expr("quantity + ?", delta)).Error
}

func FulfillPurchase(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	purchaseID uint,
	adminDiscordID string,
	adminName string,
) (*models.StorePurchase, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	now := time.Now().UTC()
	res := db.Model(&models.StorePurchase{}).
		Where("id = ? AND guild_id = ? AND status = ? AND deleted_at IS NULL",
			purchaseID, guild.GuildID, models.StorePurchasePending).
		Updates(map[string]interface{}{
			"status":                 models.StorePurchaseFulfilled,
			"fulfilled_by_discord_id": adminDiscordID,
			"fulfilled_at":           &now,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrPurchaseNotPending
	}

	var p models.StorePurchase
	if err := db.First(&p, "id = ?", purchaseID).Error; err != nil {
		return nil, err
	}
	updateVoucherDiscordMessage(s, guild, &p, adminName)
	watchlistService.LogActivity(db, guild.GuildID, nil, adminDiscordID, adminName,
		models.ActivityCategoryConsole, "fulfill_voucher", p.ItemNameSnapshot, fmt.Sprintf("For %s", p.Username))
	return &p, nil
}

func RefundPurchase(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	purchaseID uint,
	adminDiscordID string,
	adminName string,
) (*models.StorePurchase, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	now := time.Now().UTC()
	var purchase models.StorePurchase

	err := db.Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&models.StorePurchase{}).
			Where("id = ? AND guild_id = ? AND status = ? AND deleted_at IS NULL",
				purchaseID, guild.GuildID, models.StorePurchasePending).
			Updates(map[string]interface{}{
				"status":                  models.StorePurchaseRefunded,
				"fulfilled_by_discord_id": adminDiscordID,
				"fulfilled_at":            &now,
			})
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return ErrPurchaseNotPending
		}

		if err := tx.First(&purchase, "id = ?", purchaseID).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.User{}).
			Where("id = ?", purchase.UserID).
			Update("points", gorm.Expr("points + ?", purchase.PricePaid)).Error; err != nil {
			return err
		}
		if purchase.SendPointsToPool && purchase.PricePaid > 0 {
			_ = tx.Model(&models.Guild{}).
				Where("guild_id = ? AND pool >= ?", guild.GuildID, purchase.PricePaid).
				UpdateColumn("pool", gorm.Expr("pool - ?", purchase.PricePaid)).Error
		}
		if purchase.StoreItemID > 0 {
			_ = tx.Model(&models.GuildStoreItem{}).
				Where("id = ? AND stock_remaining IS NOT NULL", purchase.StoreItemID).
				Update("stock_remaining", gorm.Expr("stock_remaining + 1")).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	updateVoucherDiscordMessage(s, guild, &purchase, adminName)
	watchlistService.LogActivity(db, guild.GuildID, nil, adminDiscordID, adminName,
		models.ActivityCategoryConsole, "refund_voucher", purchase.ItemNameSnapshot,
		fmt.Sprintf("Refunded %s to %s", common.FormatCurrency(guild, purchase.PricePaid), purchase.Username))
	return &purchase, nil
}

func ExpireTimedRoles(s *discordgo.Session, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	var due []models.StorePurchase
	if err := db.Where(
		"item_type = ? AND status = ? AND role_expired = ? AND expires_at IS NOT NULL AND expires_at <= ? AND deleted_at IS NULL",
		models.StoreItemTypeDiscordRole, models.StorePurchaseAutoFulfilled, false, now,
	).Find(&due).Error; err != nil {
		return err
	}
	for _, p := range due {
		if p.RoleID != nil && *p.RoleID != "" && s != nil {
			// Do not remove role if user bought another copy whose expiry is still in the future.
			var newerCount int64
			db.Model(&models.StorePurchase{}).
				Where("guild_id = ? AND discord_id = ? AND role_id = ? AND role_expired = ? AND (expires_at IS NULL OR expires_at > ?) AND id <> ?",
					p.GuildID, p.DiscordID, *p.RoleID, false, now, p.ID).
				Count(&newerCount)
			if newerCount == 0 {
				_ = s.GuildMemberRoleRemove(p.GuildID, p.DiscordID, *p.RoleID)
			}
		}
		_ = db.Model(&models.StorePurchase{}).Where("id = ?", p.ID).Update("role_expired", true).Error
	}
	return nil
}

func buildVoucherFulfillmentMessage(guild *models.Guild, p *models.StorePurchase, emoji string) *discordgo.MessageSend {
	titlePrefix := ""
	if e := strings.TrimSpace(emoji); e != "" {
		titlePrefix = e + " "
	}
	locale := i18n.GuildLocale(guild)
	embed := &discordgo.MessageEmbed{
		Title: i18n.T(locale, "store.voucher_redeemed_title", map[string]any{
			"prefix": titlePrefix,
			"item":   p.ItemNameSnapshot,
		}),
		Description: i18n.T(locale, "store.voucher_redeemed_desc", map[string]any{
			"user":  p.DiscordID,
			"item":  p.ItemNameSnapshot,
			"price": common.FormatCurrency(guild, p.PricePaid),
		}),
		Color: 0xf39c12,
		Fields: []*discordgo.MessageEmbedField{
			{Name: i18n.T(locale, "store.voucher_status_label"), Value: i18n.T(locale, "store.voucher_pending"), Inline: true},
		},
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
		Components: []discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{
					discordgo.Button{
						Label:    i18n.T(locale, "store.voucher_btn_fulfill"),
						Style:    discordgo.SuccessButton,
						CustomID: fmt.Sprintf("store_fulfill_%d", p.ID),
						Emoji:    &discordgo.ComponentEmoji{Name: "✅"},
					},
					discordgo.Button{
						Label:    i18n.T(locale, "store.voucher_btn_refund"),
						Style:    discordgo.DangerButton,
						CustomID: fmt.Sprintf("store_refund_%d", p.ID),
						Emoji:    &discordgo.ComponentEmoji{Name: "↩️"},
					},
				},
			},
		},
	}
}

func updateVoucherDiscordMessage(s *discordgo.Session, guild *models.Guild, p *models.StorePurchase, adminName string) {
	if s == nil || p == nil || p.MessageID == nil || *p.MessageID == "" || p.ChannelID == "" {
		return
	}
	locale := i18n.GuildLocale(guild)
	color := 0x2ecc71
	statusLine := i18n.T(locale, "store.voucher_fulfilled_by", map[string]any{"admin": adminName})
	if p.Status == models.StorePurchaseRefunded {
		color = 0x95a5a6
		statusLine = i18n.T(locale, "store.voucher_refunded_by", map[string]any{
			"price": common.FormatCurrency(guild, p.PricePaid),
			"admin": adminName,
		})
	}
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎟️ %s", p.ItemNameSnapshot),
		Description: fmt.Sprintf("<@%s> • %s", p.DiscordID, common.FormatCurrency(guild, p.PricePaid)),
		Color:       color,
		Fields: []*discordgo.MessageEmbedField{
			{Name: i18n.T(locale, "store.voucher_status_label"), Value: statusLine, Inline: false},
		},
	}
	_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:         *p.MessageID,
		Channel:    p.ChannelID,
		Embeds:     &[]*discordgo.MessageEmbed{embed},
		Components: &[]discordgo.MessageComponent{},
	})
}
