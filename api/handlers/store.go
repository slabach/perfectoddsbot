package handlers

import (
	"errors"
	"io"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/storeService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func parseUintPath(r *http.Request, name string) (uint, bool) {
	raw := strings.TrimSpace(r.PathValue(name))
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return uint(v), true
}

func writeStoreServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storeService.ErrRoleRewardRequiresPro),
		errors.Is(err, storeService.ErrVoucherLimitReached):
		writeError(w, http.StatusPaymentRequired, err.Error())
	case errors.Is(err, storeService.ErrStoreItemNotFound),
		errors.Is(err, storeService.ErrPurchaseNotPending):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, storeService.ErrStoreOutOfStock),
		errors.Is(err, storeService.ErrStoreMaxPerUser),
		errors.Is(err, storeService.ErrStoreCooldownActive),
		errors.Is(err, storeService.ErrInsufficientPoints):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func (h *Handler) HandleGetStore(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	g := gCtx.Guild

	catalog, err := storeService.BuildStoreCatalog(h.DB, g, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var roles []roleDTO
	if gCtx.Mutual.IsAdmin {
		roles = h.fetchGuildRoles(g.GuildID)
	}

	// Include card-store status flags (Concrete Shoes / Hooch) if applicable
	concreteShoes := false
	hoochActive := false
	if catalog.CardStore != nil {
		concreteShoes = catalog.CardStore.ConcreteShoesActive
		hoochActive = catalog.CardStore.HoochActive
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"catalog":                   catalog,
		"isAdmin":                   gCtx.Mutual.IsAdmin,
		"premiumEnabled":            g.HasPremiumAccess(),
		"premiumTrialAvailable":     g.CanStartPremiumTrial(),
		"cardDrawingEnabled":        g.CardDrawingEnabled,
		"currencyName":              g.CurrencyName,
		"currencyEmoji":             g.CurrencyEmoji,
		"cardStorePriceMultiplier":  g.EffectiveCardStoreMultiplier(),
		"storeFulfillmentChannelId": g.StoreFulfillmentChannelID,
		"concreteShoesActive":       concreteShoes,
		"hoochActive":               hoochActive,
		"roles":                     roles,
	})
}

func (h *Handler) HandleBuyStoreItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ItemID        uint   `json:"itemId"`
		UtilityRefKey string `json:"utilityRefKey"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.ItemID == 0 && strings.TrimSpace(body.UtilityRefKey) == "" {
		writeError(w, http.StatusBadRequest, "itemId or utilityRefKey is required")
		return
	}

	res, err := storeService.BuyStoreItem(
		h.Session,
		h.DB,
		gCtx.Guild,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		body.ItemID,
		body.UtilityRefKey,
	)
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) HandleCreateStoreItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ItemType          string  `json:"itemType"`
		Name              string  `json:"name"`
		Description       string  `json:"description"`
		Emoji             string  `json:"emoji"`
		Price             float64 `json:"price"`
		Enabled           *bool   `json:"enabled"`
		StockRemaining    *int    `json:"stockRemaining"`
		MaxPerUser        int     `json:"maxPerUser"`
		CooldownHours     int     `json:"cooldownHours"`
		RoleID            string  `json:"roleId"`
		RoleDurationHours int     `json:"roleDurationHours"`
		SendPointsToPool  bool    `json:"sendPointsToPool"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	item, err := storeService.CreateStoreItem(h.Session, h.DB, gCtx.Guild, storeService.UpsertCustomItemParams{
		GuildID:           gCtx.Guild.GuildID,
		ItemType:          body.ItemType,
		Name:              body.Name,
		Description:       body.Description,
		Emoji:             body.Emoji,
		Price:             body.Price,
		Enabled:           enabled,
		StockRemaining:    body.StockRemaining,
		MaxPerUser:        body.MaxPerUser,
		CooldownHours:     body.CooldownHours,
		RoleID:            body.RoleID,
		RoleDurationHours: body.RoleDurationHours,
		SendPointsToPool:  body.SendPointsToPool,
	})
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *Handler) HandleUpdateStoreItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid itemId")
		return
	}
	var body struct {
		Name              string  `json:"name"`
		Description       string  `json:"description"`
		Emoji             string  `json:"emoji"`
		Price             float64 `json:"price"`
		Enabled           bool    `json:"enabled"`
		StockRemaining    *int    `json:"stockRemaining"`
		MaxPerUser        int     `json:"maxPerUser"`
		CooldownHours     int     `json:"cooldownHours"`
		RoleID            string  `json:"roleId"`
		RoleDurationHours int     `json:"roleDurationHours"`
		SendPointsToPool  bool    `json:"sendPointsToPool"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	item, err := storeService.UpdateStoreItem(h.Session, h.DB, gCtx.Guild, itemID, storeService.UpsertCustomItemParams{
		GuildID:           gCtx.Guild.GuildID,
		Name:              body.Name,
		Description:       body.Description,
		Emoji:             body.Emoji,
		Price:             body.Price,
		Enabled:           body.Enabled,
		StockRemaining:    body.StockRemaining,
		MaxPerUser:        body.MaxPerUser,
		CooldownHours:     body.CooldownHours,
		RoleID:            body.RoleID,
		RoleDurationHours: body.RoleDurationHours,
		SendPointsToPool:  body.SendPointsToPool,
	})
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) HandleDeleteStoreItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid itemId")
		return
	}
	if err := storeService.DeleteStoreItem(h.DB, gCtx.Guild.GuildID, itemID); err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *Handler) HandleUpdateUtility(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	refKey := strings.TrimSpace(r.PathValue("refKey"))
	if refKey == "" {
		writeError(w, http.StatusBadRequest, "refKey is required")
		return
	}
	var body struct {
		Price            float64 `json:"price"`
		Enabled          bool    `json:"enabled"`
		SendPointsToPool bool    `json:"sendPointsToPool"`
		StockRemaining   *int    `json:"stockRemaining"`
		MaxPerUser       int     `json:"maxPerUser"`
		CooldownHours    int     `json:"cooldownHours"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	row, err := storeService.UpsertUtilityConfig(
		h.DB,
		gCtx.Guild.GuildID,
		refKey,
		body.Price,
		body.Enabled,
		body.SendPointsToPool,
		body.StockRemaining,
		body.MaxPerUser,
		body.CooldownHours,
	)
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Handler) HandleUpdateCardOverride(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	cardID, ok := parseUintPath(r, "cardId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid cardId")
		return
	}
	var body struct {
		Enabled bool    `json:"enabled"`
		Price   float64 `json:"price"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	row, err := storeService.UpsertCardOverride(h.DB, gCtx.Guild.GuildID, cardID, body.Enabled, body.Price)
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Handler) HandleListStorePurchases(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))

	q := h.DB.Where("guild_id = ? AND deleted_at IS NULL", gCtx.Guild.GuildID)
	if !gCtx.Mutual.IsAdmin || scope == "mine" {
		q = q.Where("discord_id = ?", gCtx.Session.UserID)
	}
	if statusFilter != "" {
		q = q.Where("status = ?", statusFilter)
	}

	var purchases []models.StorePurchase
	if err := q.Order("created_at DESC").Limit(100).Find(&purchases).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"purchases": purchases,
	})
}

func (h *Handler) HandleFulfillPurchase(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	purchaseID, ok := parseUintPath(r, "purchaseId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid purchaseId")
		return
	}
	p, err := storeService.FulfillPurchase(h.Session, h.DB, gCtx.Guild, purchaseID, gCtx.Session.UserID, gCtx.Session.DisplayName)
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) HandleRefundPurchase(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	purchaseID, ok := parseUintPath(r, "purchaseId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid purchaseId")
		return
	}
	p, err := storeService.RefundPurchase(h.Session, h.DB, gCtx.Guild, purchaseID, gCtx.Session.UserID, gCtx.Session.DisplayName)
	if err != nil {
		writeStoreServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) HandleGetDaily(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	status, err := economyService.GetDailyStatus(h.DB, gCtx.Guild, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) HandleClaimDaily(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	res, err := economyService.ClaimDaily(h.DB, gCtx.Guild, gCtx.Session.UserID, gCtx.Session.DisplayName)
	if err != nil {
		if errors.Is(err, economyService.ErrDailyAlreadyClaimed) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, _ := economyService.GetDailyStatus(h.DB, gCtx.Guild, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"claim":  res,
		"status": status,
	})
}

func (h *Handler) HandleTip(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ToDiscordID string  `json:"toDiscordId"`
		ToUsername  string  `json:"toUsername"`
		Amount      float64 `json:"amount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	toID := strings.TrimSpace(body.ToDiscordID)
	toName := strings.TrimSpace(body.ToUsername)
	isBot := false
	if h.Session != nil && toID != "" {
		if m, mErr := h.Session.GuildMember(gCtx.Guild.GuildID, toID); mErr == nil && m != nil && m.User != nil {
			isBot = m.User.Bot
			if toName == "" {
				toName = m.User.Username
			}
		}
	}
	res, err := economyService.TransferPoints(
		h.DB,
		gCtx.Guild,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		toID,
		toName,
		isBot,
		body.Amount,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) HandleGetWeeklyQuests(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	dto, err := economyService.GetOrCreateUserWeeklyQuests(h.DB, gCtx.Guild, gCtx.Session.UserID, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (h *Handler) HandleClaimWeeklyQuest(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	rawID := strings.TrimSpace(r.PathValue("questId"))
	if strings.EqualFold(rawID, "all") {
		dto, paid, count, err := economyService.ClaimAllWeeklyQuests(h.DB, gCtx.Guild, gCtx.Session.UserID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"quests":       dto,
			"rewardPaid":   paid,
			"claimedCount": count,
		})
		return
	}

	qid, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || qid == 0 {
		writeError(w, http.StatusBadRequest, "Invalid questId")
		return
	}
	dto, paid, err := economyService.ClaimWeeklyQuest(h.DB, gCtx.Guild, gCtx.Session.UserID, uint(qid))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"quests":       dto,
		"rewardPaid":   paid,
		"claimedCount": 1,
	})
}

func (h *Handler) HandleRerollWeeklyQuest(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	rawID := strings.TrimSpace(r.PathValue("questId"))
	qid, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || qid == 0 {
		writeError(w, http.StatusBadRequest, "Invalid questId")
		return
	}
	dto, err := economyService.RerollWeeklyQuest(h.DB, gCtx.Guild, gCtx.Session.UserID, uint(qid))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"quests": dto,
	})
}

func (h *Handler) HandleTestChatDrop(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ChannelID string `json:"channelId"`
		Mode      string `json:"mode"`
	}
	if r.Body != nil {
		if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
	}

	chID := strings.TrimSpace(body.ChannelID)
	if chID == "" {
		if chans := gCtx.Guild.ChatDropChannelIDsSlice(); len(chans) > 0 {
			chID = chans[0]
		} else {
			chID = strings.TrimSpace(gCtx.Guild.BetChannelID)
		}
	}
	if chID == "" {
		writeError(w, http.StatusBadRequest, "Select a channel for the test chat drop")
		return
	}
	if err := h.validateGuildChannel(gCtx.Guild.GuildID, chID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session unavailable")
		return
	}
	guildCopy := *gCtx.Guild
	if m := strings.TrimSpace(body.Mode); m != "" {
		guildCopy.ChatDropMode = models.NormalizeChatDropMode(m)
	}
	if err := economyService.SpawnTestChatDrop(h.Session, &guildCopy, chID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"channelId": chID,
	})
}

var _ = (*discordgo.Session)(nil)
