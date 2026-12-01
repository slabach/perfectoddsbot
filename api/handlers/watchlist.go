package handlers

import (
	"fmt"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/watchlistService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func (h *Handler) HandleListGuilds(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	guilds, err := h.Auth.FetchUserMutualGuilds(sess)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if guilds == nil {
		guilds = []auth.MutualGuild{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"guilds": guilds})
}

func (h *Handler) HandleMediaSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"results": []interface{}{}})
		return
	}
	typesParam := strings.TrimSpace(r.URL.Query().Get("types"))
	allowedTypes := []string{models.MediaTypeMovie, models.MediaTypeTV}
	if typesParam != "" {
		if norm, err := watchlistService.NormalizeMediaTypesInput(typesParam); err == nil {
			allowedTypes = strings.Split(norm, ",")
		}
	}

	results, err := watchlistService.GetMediaProvider().Search(query, allowedTypes)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	type searchDTO struct {
		Source      string `json:"source"`
		ExternalID  string `json:"externalId"`
		MediaType   string `json:"mediaType"`
		Title       string `json:"title"`
		ReleaseYear int    `json:"releaseYear"`
		Token       string `json:"token"`
	}
	out := make([]searchDTO, 0, len(results))
	for _, res := range results {
		out = append(out, searchDTO{
			Source:      res.Source,
			ExternalID:  res.ExternalID,
			MediaType:   res.MediaType,
			Title:       res.Title,
			ReleaseYear: res.ReleaseYear,
			Token:       extService.FormatAutocompleteValue(res),
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"results": out})
}

func (h *Handler) HandleGuildOverview(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var titlesCount, listsCount, pollsCount, activeBetsCount int64
	h.DB.Model(&models.WatchlistItem{}).Where("guild_id = ?", guildID).Count(&titlesCount)
	h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", guildID, false).Count(&listsCount)
	h.DB.Model(&models.WatchlistPoll{}).Where("guild_id = ?", guildID).Count(&pollsCount)
	h.DB.Model(&models.Bet{}).Where("guild_id = ? AND active = ?", guildID, true).Count(&activeBetsCount)

	shareURL := ""
	if gCtx.Guild.WatchlistShareToken != nil && *gCtx.Guild.WatchlistShareToken != "" {
		shareURL = auth.RequestBaseURL(r, h.BaseURL) + "/share/" + *gCtx.Guild.WatchlistShareToken
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guild": map[string]interface{}{
			"id":                 guildID,
			"name":               gCtx.Mutual.Name,
			"iconUrl":            gCtx.Mutual.IconURL,
			"isAdmin":            gCtx.Mutual.IsAdmin,
			"isOwner":            gCtx.Mutual.IsOwner,
			"premiumEnabled":     gCtx.Guild.PremiumEnabled,
			"watchlistExpansion": gCtx.Guild.WatchlistExpansion,
			"shareUrl":           shareURL,
		},
		"counts": map[string]int64{
			"titles":     titlesCount,
			"lists":      listsCount,
			"polls":      pollsCount,
			"activeBets": activeBetsCount,
		},
	})
}

func (h *Handler) HandleGetLists(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	defaultChan := gCtx.Guild.WatchlistChannelID
	if defaultChan == "" {
		defaultChan = gCtx.Guild.BetChannelID
	}
	_, _ = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, defaultChan)

	var lists []models.WatchlistList
	h.DB.Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).
		Order("is_default DESC, name ASC").Find(&lists)

	writeJSON(w, http.StatusOK, map[string]interface{}{"lists": lists})
}

func (h *Handler) HandleCreateList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		Name               string `json:"name"`
		AllowedMediaTypes  string `json:"allowedMediaTypes"`
		MaxItemsPerUser    int    `json:"maxItemsPerUser"`
		BettingEnabled     *bool  `json:"bettingEnabled"`
		IsDefault          bool   `json:"isDefault"`
		ChannelID          string `json:"channelId"`
		ScheduleType       string `json:"scheduleType"`
		ScheduleDay        int    `json:"scheduleDay"`
		ScheduleHour       int    `json:"scheduleHour"`
		ScheduleTimezone   string `json:"scheduleTimezone"`
		AutoCreateThread   *bool  `json:"autoCreateThread"`
		ThreadSpoiler      *bool  `json:"threadSpoiler"`
		ThreadNameTemplate string `json:"threadNameTemplate"`
		SpinCount          int    `json:"spinCount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "List name is required")
		return
	}
	slug := watchlistService.Slugify(body.Name)
	if slug == watchlistService.PersonalListSlug {
		writeError(w, http.StatusBadRequest, "List name 'personal' is reserved")
		return
	}

	var dup int64
	h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ? AND slug = ?", gCtx.Guild.GuildID, false, slug).Count(&dup)
	if dup > 0 {
		writeError(w, http.StatusConflict, "A list with that name already exists")
		return
	}

	typesNorm, err := watchlistService.NormalizeMediaTypesInput(body.AllowedMediaTypes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.MaxItemsPerUser < 0 {
		body.MaxItemsPerUser = 0
	}
	betting := true
	if body.BettingEnabled != nil {
		betting = *body.BettingEnabled
	}
	schedType := body.ScheduleType
	if schedType == "" {
		schedType = models.ScheduleTypeNone
	}
	tz := body.ScheduleTimezone
	if tz == "" {
		tz = "America/New_York"
	}
	nextSpin, err := watchlistService.ComputeNextSpinAt(schedType, body.ScheduleDay, body.ScheduleHour, tz, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if body.IsDefault {
		h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Update("is_default", false)
	}

	autoThread := false
	if body.AutoCreateThread != nil {
		autoThread = *body.AutoCreateThread
	}
	threadSpoiler := true
	if body.ThreadSpoiler != nil {
		threadSpoiler = *body.ThreadSpoiler
	}
	threadTemplate := strings.TrimSpace(body.ThreadNameTemplate)
	if threadTemplate == "" {
		threadTemplate = "{list} #{num} -- {title}"
	}
	if body.SpinCount < 0 {
		body.SpinCount = 0
	}
	chID := strings.TrimSpace(body.ChannelID)
	if err := h.validateGuildChannel(gCtx.Guild.GuildID, chID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	list := models.WatchlistList{
		GuildID:            gCtx.Guild.GuildID,
		IsPersonal:         false,
		IsDefault:          body.IsDefault,
		Name:               body.Name,
		Slug:               slug,
		AllowedMediaTypes:  typesNorm,
		MaxItemsPerUser:    body.MaxItemsPerUser,
		BettingEnabled:     betting,
		ChannelID:          chID,
		ScheduleType:       schedType,
		ScheduleDay:        body.ScheduleDay,
		ScheduleHour:       body.ScheduleHour,
		ScheduleTimezone:   tz,
		AutoCreateThread:   autoThread,
		ThreadSpoiler:      threadSpoiler,
		ThreadNameTemplate: threadTemplate,
		SpinCount:          body.SpinCount,
		NextSpinAt:         nextSpin,
	}
	if err := h.DB.Create(&list).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "create_list", list.Name, "Created from web console")

	writeJSON(w, http.StatusCreated, map[string]interface{}{"list": list})
}

func (h *Handler) HandleUpdateList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}

	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	var body struct {
		Name               *string `json:"name"`
		AllowedMediaTypes  *string `json:"allowedMediaTypes"`
		MaxItemsPerUser    *int    `json:"maxItemsPerUser"`
		BettingEnabled     *bool   `json:"bettingEnabled"`
		IsDefault          *bool   `json:"isDefault"`
		ChannelID          *string `json:"channelId"`
		ScheduleType       *string `json:"scheduleType"`
		ScheduleDay        *int    `json:"scheduleDay"`
		ScheduleHour       *int    `json:"scheduleHour"`
		ScheduleTimezone   *string `json:"scheduleTimezone"`
		AutoCreateThread   *bool   `json:"autoCreateThread"`
		ThreadSpoiler      *bool   `json:"threadSpoiler"`
		ThreadNameTemplate *string `json:"threadNameTemplate"`
		SpinCount          *int    `json:"spinCount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		newSlug := watchlistService.Slugify(*body.Name)
		if newSlug == watchlistService.PersonalListSlug {
			writeError(w, http.StatusBadRequest, "Reserved list name")
			return
		}
		list.Name = strings.TrimSpace(*body.Name)
		list.Slug = newSlug
	}
	if body.AllowedMediaTypes != nil {
		norm, nErr := watchlistService.NormalizeMediaTypesInput(*body.AllowedMediaTypes)
		if nErr != nil {
			writeError(w, http.StatusBadRequest, nErr.Error())
			return
		}
		list.AllowedMediaTypes = norm
	}
	if body.MaxItemsPerUser != nil && *body.MaxItemsPerUser >= 0 {
		list.MaxItemsPerUser = *body.MaxItemsPerUser
	}
	if body.BettingEnabled != nil {
		list.BettingEnabled = *body.BettingEnabled
	}
	if body.ChannelID != nil {
		chID := strings.TrimSpace(*body.ChannelID)
		if err := h.validateGuildChannel(gCtx.Guild.GuildID, chID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		list.ChannelID = chID
	}
	if body.AutoCreateThread != nil {
		list.AutoCreateThread = *body.AutoCreateThread
	}
	if body.ThreadSpoiler != nil {
		list.ThreadSpoiler = *body.ThreadSpoiler
	}
	if body.ThreadNameTemplate != nil {
		trimmed := strings.TrimSpace(*body.ThreadNameTemplate)
		if trimmed == "" {
			trimmed = "{list} #{num} -- {title}"
		}
		list.ThreadNameTemplate = trimmed
	}
	if body.SpinCount != nil && *body.SpinCount >= 0 {
		list.SpinCount = *body.SpinCount
	}
	if body.IsDefault != nil && *body.IsDefault {
		h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Update("is_default", false)
		list.IsDefault = true
	}

	schedChanged := false
	if body.ScheduleType != nil {
		list.ScheduleType = strings.ToLower(strings.TrimSpace(*body.ScheduleType))
		schedChanged = true
	}
	if body.ScheduleDay != nil {
		list.ScheduleDay = *body.ScheduleDay
		schedChanged = true
	}
	if body.ScheduleHour != nil {
		list.ScheduleHour = *body.ScheduleHour
		schedChanged = true
	}
	if body.ScheduleTimezone != nil && strings.TrimSpace(*body.ScheduleTimezone) != "" {
		list.ScheduleTimezone = strings.TrimSpace(*body.ScheduleTimezone)
		schedChanged = true
	}
	if schedChanged {
		nextSpin, sErr := watchlistService.ComputeNextSpinAt(list.ScheduleType, list.ScheduleDay, list.ScheduleHour, list.ScheduleTimezone, time.Now())
		if sErr != nil {
			writeError(w, http.StatusBadRequest, sErr.Error())
			return
		}
		list.NextSpinAt = nextSpin
	}

	if err := h.DB.Save(&list).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "update_list", list.Name, "Updated from web console")

	writeJSON(w, http.StatusOK, map[string]interface{}{"list": list})
}

func (h *Handler) HandleDeleteList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}
	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	h.DB.Where("list_id = ?", list.ID).Delete(&models.WatchlistItem{})
	h.DB.Delete(&list)
	if list.IsDefault {
		var next models.WatchlistList
		if err := h.DB.Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Order("id ASC").First(&next).Error; err == nil {
			next.IsDefault = true
			h.DB.Save(&next)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "delete_list", list.Name, "Deleted from web console")

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type itemResponseDTO struct {
	models.WatchlistItem
	Genres        []string            `json:"genres"`
	Providers     map[string][]string `json:"providers"`
	ServerRating  float64             `json:"serverRating"`
	RatingCount   int                 `json:"ratingCount"`
	UserRating    *float64            `json:"userRating,omitempty"`
	UserReview    string              `json:"userReview,omitempty"`
	RecentReviews []reviewDTO         `json:"recentReviews"`
}

type reviewDTO struct {
	UserDiscordID string  `json:"userDiscordId"`
	Username      string  `json:"username"`
	Score         float64 `json:"score"`
	Review        string  `json:"review"`
}

func (h *Handler) buildItemDTOs(items []models.WatchlistItem, currentUserID string) []itemResponseDTO {
	if len(items) == 0 {
		return []itemResponseDTO{}
	}
	ids := make([]uint, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	var ratings []models.WatchlistRating
	h.DB.Where("watchlist_item_id IN ?", ids).Order("updated_at DESC").Find(&ratings)

	ratingsByItem := make(map[uint][]models.WatchlistRating)
	for _, r := range ratings {
		ratingsByItem[r.WatchlistItemID] = append(ratingsByItem[r.WatchlistItemID], r)
	}

	out := make([]itemResponseDTO, 0, len(items))
	for _, it := range items {
		rs := ratingsByItem[it.ID]
		sum := 0.0
		var userScore *float64
		userRev := ""
		reviews := make([]reviewDTO, 0)
		for _, r := range rs {
			sum += r.Score
			if currentUserID != "" && r.UserDiscordID == currentUserID {
				sc := r.Score
				userScore = &sc
				userRev = r.Review
			}
			if strings.TrimSpace(r.Review) != "" && len(reviews) < 5 {
				reviews = append(reviews, reviewDTO{
					UserDiscordID: r.UserDiscordID,
					Username:      r.Username,
					Score:         r.Score,
					Review:        r.Review,
				})
			}
		}
		avg := 0.0
		if len(rs) > 0 {
			avg = float64(int((sum/float64(len(rs)))*10+0.5)) / 10
		}
		if strings.EqualFold(it.ExternalRatingLabel(), "IMDb") {
			it.ExternalRatingSource = "imdb"
		}
		out = append(out, itemResponseDTO{
			WatchlistItem: it,
			Genres:        it.GenresSlice(),
			Providers:     it.ProvidersMap(),
			ServerRating:  avg,
			RatingCount:   len(rs),
			UserRating:    userScore,
			UserReview:    userRev,
			RecentReviews: reviews,
		})
	}
	return out
}

func (h *Handler) HandleGetItems(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	q := h.DB.Model(&models.WatchlistItem{}).Where("guild_id = ?", gCtx.Guild.GuildID)

	if listIDStr := strings.TrimSpace(r.URL.Query().Get("listId")); listIDStr != "" && listIDStr != "all" {
		if id, err := strconv.ParseUint(listIDStr, 10, 64); err == nil {
			q = q.Where("list_id = ?", id)
		}
	}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	if mtype := strings.TrimSpace(r.URL.Query().Get("type")); mtype != "" && mtype != "all" {
		q = q.Where("media_type = ?", mtype)
	}
	if search := strings.TrimSpace(r.URL.Query().Get("q")); search != "" {
		q = q.Where("LOWER(title) LIKE LOWER(?)", "%"+search+"%")
	}

	var items []models.WatchlistItem
	q.Preload("Tags").
		Order("CASE status WHEN 'watching' THEN 0 WHEN 'unwatched' THEN 1 ELSE 2 END, created_at DESC").
		Find(&items)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items": h.buildItemDTOs(items, gCtx.Session.UserID),
	})
}

func (h *Handler) HandleAddItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ListID     uint   `json:"listId"`
		MediaType  string `json:"mediaType"`
		ExternalID string `json:"externalId"`
		Query      string `json:"query"`
		Tags       string `json:"tags"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var list *models.WatchlistList
	if body.ListID > 0 {
		var l models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", body.ListID, gCtx.Guild.GuildID, false).First(&l).Error; err != nil {
			writeError(w, http.StatusNotFound, "Target list not found")
			return
		}
		list = &l
	} else {
		var err error
		list, err = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, gCtx.Guild.WatchlistChannelID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	provider := watchlistService.GetMediaProvider()
	mediaType := strings.TrimSpace(body.MediaType)
	externalID := strings.TrimSpace(body.ExternalID)
	if mediaType == "" || externalID == "" {
		ref := extService.ParseMediaRef(body.Query)
		switch ref.Kind {
		case "token", "tmdb_url":
			mediaType = ref.MediaType
			externalID = ref.ExternalID
		case "imdb":
			results, err := provider.Search(ref.IMDbID, list.AllowedTypesSlice())
			if err != nil || len(results) == 0 {
				writeError(w, http.StatusBadRequest, "Could not resolve IMDb link for this list's allowed media types")
				return
			}
			mediaType = results[0].MediaType
			externalID = results[0].ExternalID
		default:
			writeError(w, http.StatusBadRequest, "Select a search result or paste a valid IMDb/TMDB link")
			return
		}
	}

	region := gCtx.Guild.WatchlistRegion
	if region == "" {
		region = "US"
	}
	details, err := provider.GetDetails(mediaType, externalID, region)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	res, err := watchlistService.AddItemToList(h.DB, gCtx.Guild, list, gCtx.Session.UserID, gCtx.Session.DisplayName, details, body.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	targetChan := list.ChannelID
	if targetChan == "" {
		targetChan = gCtx.Guild.WatchlistChannelID
	}
	if h.Session != nil && targetChan != "" {
		embed := watchlistService.BuildItemAddedEmbed(list, res.Item, res.ActiveUserCount, res.PointsAwarded)
		components := watchlistService.BuildItemActionComponents(list, res.Item)
		_, _ = h.Session.ChannelMessageSendComplex(targetChan, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		})
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{*res.Item}, gCtx.Session.UserID)
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"item":          dtos[0],
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleUpdateItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Preload("Tags").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	var body struct {
		Status           *string `json:"status"`
		Tags             *string `json:"tags"`
		ListID           *uint   `json:"listId"`
		AddedByDiscordID *string `json:"addedByDiscordId"`
		AddedByUsername  *string `json:"addedByUsername"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.Status != nil && *body.Status != item.Status {
		if err := watchlistService.UpdateItemStatus(h.DB, gCtx.Guild.GuildID, &item.List, &item, *body.Status, gCtx.Session.UserID, gCtx.Session.DisplayName, true); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	itemChanged := false
	if body.ListID != nil && *body.ListID > 0 && *body.ListID != item.ListID {
		var targetList models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", *body.ListID, gCtx.Guild.GuildID, false).First(&targetList).Error; err != nil {
			writeError(w, http.StatusNotFound, "Target list not found")
			return
		}
		dup, dupErr := watchlistService.FindDuplicateOnList(h.DB, targetList.ID, item.MediaType, item.ExternalSource, item.ExternalID, item.IMDbID, item.Title, item.ReleaseYear, item.ID)
		if dupErr != nil {
			writeError(w, http.StatusInternalServerError, dupErr.Error())
			return
		}
		if dup != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s is already on %s (status: %s).", dup.Title, targetList.Name, dup.Status))
			return
		}
		item.ListID = targetList.ID
		item.List = targetList
		itemChanged = true
	}

	if body.AddedByDiscordID != nil {
		item.AddedByDiscordID = strings.TrimSpace(*body.AddedByDiscordID)
		itemChanged = true
	}
	if body.AddedByUsername != nil {
		uname := strings.TrimSpace(*body.AddedByUsername)
		if uname == "" {
			uname = "User not found"
		}
		item.AddedByUsername = uname
		itemChanged = true
	} else if body.AddedByDiscordID != nil && item.AddedByDiscordID != "" {
		var u models.User
		if err := h.DB.Where("guild_id = ? AND discord_id = ?", gCtx.Guild.GuildID, item.AddedByDiscordID).First(&u).Error; err == nil && u.Username != nil && strings.TrimSpace(*u.Username) != "" {
			item.AddedByUsername = strings.TrimSpace(*u.Username)
		}
	}

	if itemChanged {
		if err := h.DB.Save(&item).Error; err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if body.Tags != nil {
		if err := watchlistService.SetItemTags(h.DB, gCtx.Guild.GuildID, &item, watchlistService.ParseTags(*body.Tags)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.DB.Preload("Tags").First(&item, item.ID)
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{item}, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"item": dtos[0]})
}

func (h *Handler) HandleDeleteItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	if err := watchlistService.RemoveItem(h.DB, gCtx.Guild.GuildID, &item.List, &item, gCtx.Session.UserID, gCtx.Session.DisplayName, gCtx.Mutual.IsAdmin); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) HandleRateItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	var body struct {
		Score  float64 `json:"score"`
		Review string  `json:"review"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	res, err := watchlistService.SubmitRating(h.DB, gCtx.Guild, &item.List, &item, gCtx.Session.UserID, gCtx.Session.DisplayName, body.Score, body.Review)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"rating":        res.Rating,
		"averageScore":  res.AverageScore,
		"ratingCount":   res.RatingCount,
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleTriggerSpin(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}

	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	channelID := list.ChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}
	if channelID == "" {
		channelID = gCtx.Guild.BetChannelID
	}

	spinRes, err := watchlistService.ExecuteWheelSpinDetailed(h.Session, h.DB, &list, channelID, gCtx.Session.UserID, gCtx.Session.DisplayName, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{*spinRes.Winner}, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"winner":        dtos[0],
		"list":          list,
		"threadId":      spinRes.ThreadID,
		"threadName":    spinRes.ThreadName,
		"threadWarning": spinRes.ThreadWarning,
	})
}

func (h *Handler) HandleGetPolls(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var polls []models.WatchlistPoll
	h.DB.Preload("Options").Where("guild_id = ?", gCtx.Guild.GuildID).Order("closed ASC, created_at DESC").Limit(30).Find(&polls)

	type pollOptDTO struct {
		ID              uint   `json:"id"`
		WatchlistItemID *uint  `json:"watchlistItemId"`
		Label           string `json:"label"`
		Votes           int    `json:"votes"`
		UserVoted       bool   `json:"userVoted"`
	}
	type pollDTO struct {
		ID           uint         `json:"id"`
		ListID       uint         `json:"listId"`
		Title        string       `json:"title"`
		IsQuickCheck bool         `json:"isQuickCheck"`
		MultiVote    bool         `json:"multiVote"`
		Closed       bool         `json:"closed"`
		ExpiresAt    *time.Time   `json:"expiresAt"`
		WinnerItemID *uint        `json:"winnerItemId"`
		CreatedAt    time.Time    `json:"createdAt"`
		TotalVotes   int          `json:"totalVotes"`
		Options      []pollOptDTO `json:"options"`
	}

	out := make([]pollDTO, 0, len(polls))
	for _, p := range polls {
		var votes []models.WatchlistPollVote
		h.DB.Where("poll_id = ?", p.ID).Find(&votes)
		counts := make(map[uint]int)
		userVoted := make(map[uint]bool)
		for _, v := range votes {
			counts[v.OptionID]++
			if v.UserDiscordID == gCtx.Session.UserID {
				userVoted[v.OptionID] = true
			}
		}
		opts := make([]pollOptDTO, 0, len(p.Options))
		for _, o := range p.Options {
			opts = append(opts, pollOptDTO{
				ID:              o.ID,
				WatchlistItemID: o.WatchlistItemID,
				Label:           o.Label,
				Votes:           counts[o.ID],
				UserVoted:       userVoted[o.ID],
			})
		}
		out = append(out, pollDTO{
			ID:           p.ID,
			ListID:       p.ListID,
			Title:        p.Title,
			IsQuickCheck: p.IsQuickCheck,
			MultiVote:    p.MultiVote,
			Closed:       p.Closed,
			ExpiresAt:    p.ExpiresAt,
			WinnerItemID: p.WinnerItemID,
			CreatedAt:    p.CreatedAt,
			TotalVotes:   len(votes),
			Options:      opts,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"polls": out})
}

func (h *Handler) HandleCreatePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ListID          uint   `json:"listId"`
		Title           string `json:"title"`
		Count           int    `json:"count"`
		MultiVote       bool   `json:"multiVote"`
		DurationMinutes int    `json:"durationMinutes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var list *models.WatchlistList
	if body.ListID > 0 {
		var l models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", body.ListID, gCtx.Guild.GuildID, false).First(&l).Error; err != nil {
			writeError(w, http.StatusNotFound, "List not found")
			return
		}
		list = &l
	} else {
		var err error
		list, err = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, gCtx.Guild.WatchlistChannelID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if body.Count < 2 {
		body.Count = 5
	}
	if body.Count > 10 {
		body.Count = 10
	}

	var candidates []models.WatchlistItem
	h.DB.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
	if len(candidates) < 2 {
		writeError(w, http.StatusBadRequest, "List needs at least 2 unwatched titles to start a poll")
		return
	}

	picked := watchlistService.SampleUniformWithoutReplacement(candidates, body.Count)
	opts := make([]models.WatchlistPollOption, 0, len(picked))
	for idx := range picked {
		it := picked[idx]
		idCopy := it.ID
		label := it.Title
		if it.ReleaseYear > 0 {
			label = fmt.Sprintf("%s (%d)", it.Title, it.ReleaseYear)
		}
		opts = append(opts, models.WatchlistPollOption{WatchlistItemID: &idCopy, Label: label})
	}

	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = fmt.Sprintf("What should we watch from %s?", list.Name)
	}
	var expiresAt *time.Time
	if body.DurationMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(body.DurationMinutes) * time.Minute)
		expiresAt = &t
	}

	channelID := list.ChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}

	poll := models.WatchlistPoll{
		ListID:           list.ID,
		GuildID:          gCtx.Guild.GuildID,
		ChannelID:        channelID,
		Title:            title,
		CreatedByDiscord: gCtx.Session.UserID,
		MultiVote:        body.MultiVote,
		ExpiresAt:        expiresAt,
		Options:          opts,
	}
	if err := h.DB.Create(&poll).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil && channelID != "" {
		embed := watchlistService.BuildPollEmbed(&poll, list.Name, map[uint]int{}, 0, nil)
		components := watchlistService.BuildPollComponents(&poll, nil)
		if msg, sendErr := h.Session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil && msg != nil {
			poll.MessageID = msg.ID
			h.DB.Model(&poll).Update("message_id", msg.ID)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryPoll, "create_poll", poll.Title, "Created from web console")

	writeJSON(w, http.StatusCreated, map[string]interface{}{"poll": poll})
}

func (h *Handler) HandleVotePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	pollID, err := strconv.ParseUint(r.PathValue("pollId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid poll ID")
		return
	}
	var body struct {
		OptionID uint `json:"optionId"`
	}
	if err := decodeJSON(r, &body); err != nil || body.OptionID == 0 {
		writeError(w, http.StatusBadRequest, "optionId is required")
		return
	}

	var poll models.WatchlistPoll
	if err := h.DB.Preload("Options").Where("id = ? AND guild_id = ?", pollID, gCtx.Guild.GuildID).First(&poll).Error; err != nil {
		writeError(w, http.StatusNotFound, "Poll not found")
		return
	}

	res, err := watchlistService.TogglePollVote(h.DB, gCtx.Guild, &poll, body.OptionID, gCtx.Session.UserID, gCtx.Session.DisplayName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.Session != nil && poll.ChannelID != "" && poll.MessageID != "" {
		var votes []models.WatchlistPollVote
		h.DB.Where("poll_id = ?", poll.ID).Find(&votes)
		counts := make(map[uint]int)
		voters := make(map[string]bool)
		for _, v := range votes {
			counts[v.OptionID]++
			voters[v.UserDiscordID] = true
		}
		listName := "Watchlist"
		var l models.WatchlistList
		if h.DB.First(&l, poll.ListID).Error == nil {
			listName = l.Name
		}
		embed := watchlistService.BuildPollEmbed(&poll, listName, counts, len(voters), nil)
		components := watchlistService.BuildPollComponents(&poll, nil)
		_, _ = h.Session.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         poll.MessageID,
			Channel:    poll.ChannelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &components,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"added":         res.Added,
		"switched":      res.Switched,
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleClosePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	pollID, err := strconv.ParseUint(r.PathValue("pollId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid poll ID")
		return
	}

	var poll models.WatchlistPoll
	if err := h.DB.Preload("Options").Where("id = ? AND guild_id = ?", pollID, gCtx.Guild.GuildID).First(&poll).Error; err != nil {
		writeError(w, http.StatusNotFound, "Poll not found")
		return
	}

	res, err := watchlistService.ClosePoll(h.Session, h.DB, &poll, gCtx.Session.UserID, gCtx.Session.DisplayName, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"resolution": res})
}

func (h *Handler) HandleGuildActivity(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	q := h.DB.Where("guild_id = ?", gCtx.Guild.GuildID)
	if cat := strings.TrimSpace(r.URL.Query().Get("category")); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	var entries []models.WatchlistActivity
	q.Order("created_at DESC").Limit(150).Find(&entries)
	writeJSON(w, http.StatusOK, map[string]interface{}{"events": entries})
}
