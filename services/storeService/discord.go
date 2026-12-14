package storeService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const discordSelectMax = 25

func ShowStore2(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	userID := ""
	if i.Member != nil && i.Member.User != nil {
		userID = i.Member.User.ID
	}
	catalog, err := BuildStoreCatalog(db, guild, userID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	embed, comps := buildStoreCategoryPayload(guild, catalog, "utilities", 0, i18n.InteractionLocale(i, guild))
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}

func HandleStoreInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if strings.HasPrefix(customID, "store_fulfill_") || strings.HasPrefix(customID, "store_refund_") {
		return handleVoucherFulfillmentButton(s, i, db, customID)
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	userID := ""
	username := ""
	if i.Member != nil && i.Member.User != nil {
		userID = i.Member.User.ID
		username = common.GetUsernameFromUser(i.Member.User)
	}

	if strings.HasPrefix(customID, "store2_cat_") {
		rest := strings.TrimPrefix(customID, "store2_cat_")
		if rest == "cards" {
			cardService.ShowStore(s, i, db)
			return nil
		}
		parts := strings.Split(rest, "_")
		cat := parts[0]
		page := 0
		if len(parts) > 1 {
			if p, pErr := strconv.Atoi(parts[1]); pErr == nil && p >= 0 {
				page = p
			}
		}
		catalog, cErr := BuildStoreCatalog(db, guild, userID)
		if cErr != nil {
			return cErr
		}
		embed, comps := buildStoreCategoryPayload(guild, catalog, cat, page, i18n.InteractionLocale(i, guild))
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Embeds:     []*discordgo.MessageEmbed{embed},
				Components: comps,
			},
		})
	}

	if strings.HasPrefix(customID, "store2_buy_") {
		vals := i.MessageComponentData().Values
		if len(vals) == 0 {
			return nil
		}
		sel := vals[0]
		var res *PurchaseResult
		if strings.HasPrefix(sel, "util:") {
			refKey := strings.TrimPrefix(sel, "util:")
			res, err = BuyStoreItem(s, db, guild, userID, username, 0, refKey)
		} else if strings.HasPrefix(sel, "item:") {
			idStr := strings.TrimPrefix(sel, "item:")
			idVal, pErr := strconv.ParseUint(idStr, 10, 64)
			if pErr != nil {
				return pErr
			}
			res, err = BuyStoreItem(s, db, guild, userID, username, uint(idVal), "")
		} else {
			return fmt.Errorf("unknown store item selection")
		}
		if err != nil {
			return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: "❌ " + err.Error(),
					Flags:   discordgo.MessageFlagsEphemeral,
				},
			})
		}

		loc := i18n.InteractionLocale(i, guild)
		msg := res.Message + "\n" + i18n.T(loc, "store.remaining_balance", map[string]any{"balance": common.FormatCurrency(guild, res.NewBalance)})
		if res.RoleFallback != "" {
			msg += "\n" + res.RoleFallback
		}
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: msg,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	return nil
}

func handleVoucherFulfillmentButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	loc := i18n.InteractionLocale(i, guild)
	if !common.IsAdmin(s, i) {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "store.voucher_admin_only"),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	adminID := ""
	adminName := "Admin"
	if i.Member != nil && i.Member.User != nil {
		adminID = i.Member.User.ID
		adminName = common.GetUsernameFromUser(i.Member.User)
	}

	isFulfill := strings.HasPrefix(customID, "store_fulfill_")
	idStr := strings.TrimPrefix(strings.TrimPrefix(customID, "store_fulfill_"), "store_refund_")
	purchaseID, pErr := strconv.ParseUint(idStr, 10, 64)
	if pErr != nil || purchaseID == 0 {
		return fmt.Errorf("invalid purchase id")
	}

	var actionErr error
	if isFulfill {
		_, actionErr = FulfillPurchase(s, db, guild, uint(purchaseID), adminID, adminName)
	} else {
		_, actionErr = RefundPurchase(s, db, guild, uint(purchaseID), adminID, adminName)
	}
	if actionErr != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: actionErr.Error(),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	label := i18n.T(loc, "store.voucher_marked_fulfilled")
	if !isFulfill {
		label = i18n.T(loc, "store.voucher_marked_refunded")
	}
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: label,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func buildStoreCategoryPayload(
	guild *models.Guild,
	catalog *GuildStoreCatalog,
	category string,
	page int,
	locale string,
) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	loc := i18n.NormalizeLocale(locale)
	var items []StoreItemView
	var catTitle string
	switch category {
	case "roles":
		items = catalog.Roles
		catTitle = i18n.T(loc, "store.cat_roles")
	case "vouchers":
		items = catalog.Vouchers
		catTitle = i18n.T(loc, "store.cat_vouchers")
	default:
		category = "utilities"
		items = catalog.Utilities
		catTitle = i18n.T(loc, "store.cat_utilities")
	}

	totalPages := 1
	if len(items) > discordSelectMax {
		totalPages = (len(items) + discordSelectMax - 1) / discordSelectMax
	}
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}

	start := page * discordSelectMax
	end := start + discordSelectMax
	if end > len(items) {
		end = len(items)
	}
	var pageItems []StoreItemView
	if start < len(items) {
		pageItems = items[start:end]
	}

	var descLines []string
	for _, it := range pageItems {
		owned := ""
		if it.OwnedQuantity > 0 {
			owned = " • *" + i18n.T(loc, "store.owned", map[string]any{"count": it.OwnedQuantity}) + "*"
		}
		stock := ""
		if it.StockRemaining != nil {
			stock = " • *" + i18n.T(loc, "store.stock", map[string]any{"count": *it.StockRemaining}) + "*"
		}
		prefix := ""
		if e := strings.TrimSpace(it.Emoji); e != "" {
			prefix = e + " "
		}
		descLines = append(descLines, fmt.Sprintf("%s**%s** — **%s**%s%s\n> %s",
			prefix, it.Name, common.FormatCurrency(guild, it.Price), owned, stock, it.Description))
	}
	desc := strings.Join(descLines, "\n\n")
	if len(pageItems) == 0 {
		desc = i18n.T(loc, "store.empty_category")
	}

	embed := &discordgo.MessageEmbed{
		Title:       i18n.T(loc, "store.title", map[string]any{"category": catTitle}),
		Description: desc,
		Color:       0xff7346,
		Footer: &discordgo.MessageEmbedFooter{
			Text: i18n.T(loc, "store.footer", map[string]any{"balance": common.FormatCurrency(guild, catalog.UserPoints)}),
		},
	}

	catBtn := func(key, label, emoji string, disabled bool) discordgo.Button {
		style := discordgo.SecondaryButton
		if key == category {
			style = discordgo.PrimaryButton
		}
		return discordgo.Button{
			Label:    label,
			Style:    style,
			CustomID: "store2_cat_" + key,
			Emoji:    &discordgo.ComponentEmoji{Name: emoji},
			Disabled: disabled,
		}
	}

	rows := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				catBtn("utilities", i18n.T(loc, "store.btn_utilities", map[string]any{"count": len(catalog.Utilities)}), "⚡", false),
				catBtn("roles", i18n.T(loc, "store.btn_roles", map[string]any{"count": len(catalog.Roles)}), "🎭", false),
				catBtn("vouchers", i18n.T(loc, "store.btn_vouchers", map[string]any{"count": len(catalog.Vouchers)}), "🎟️", false),
				catBtn("cards", i18n.T(loc, "store.btn_cards", map[string]any{"count": len(catalog.CardStore.Items)}), "🎴", !guild.CardDrawingEnabled),
			},
		},
	}

	if len(pageItems) > 0 {
		menuOpts := make([]discordgo.SelectMenuOption, 0, len(pageItems))
		for _, it := range pageItems {
			val := fmt.Sprintf("item:%d", it.ID)
			if it.ItemType == models.StoreItemTypeUtility {
				val = "util:" + it.RefKey
			}
			lbl := it.Name
			if len([]rune(lbl)) > 100 {
				lbl = string([]rune(lbl)[:97]) + "..."
			}
			d := fmt.Sprintf("%s — %s", common.FormatCurrency(guild, it.Price), it.Description)
			if len([]rune(d)) > 100 {
				d = string([]rune(d)[:97]) + "..."
			}
			menuOpts = append(menuOpts, discordgo.SelectMenuOption{
				Label:       lbl,
				Value:       val,
				Description: d,
			})
		}
		rows = append(rows, discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					MenuType:    discordgo.StringSelectMenu,
					CustomID:    "store2_buy_" + category,
					Placeholder: i18n.T(loc, "store.select_placeholder"),
					Options:     menuOpts,
				},
			},
		})
	}

	if totalPages > 1 {
		rows = append(rows, discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    i18n.T(loc, "store.prev"),
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("store2_cat_%s_%d", category, page-1),
					Disabled: page == 0,
				},
				discordgo.Button{
					Label:    i18n.T(loc, "store.page", map[string]any{"page": page + 1, "total": totalPages}),
					Style:    discordgo.SecondaryButton,
					CustomID: "store2_noop",
					Disabled: true,
				},
				discordgo.Button{
					Label:    i18n.T(loc, "store.next"),
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("store2_cat_%s_%d", category, page+1),
					Disabled: page >= totalPages-1,
				},
			},
		})
	}

	return embed, rows
}
