package handlers

import (
	"encoding/json"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/watchlistService"
	"strings"
)

func (h *Handler) HandleGetItemClub(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}

	// Lazy-cache Season 1 episodes on first open for TMDB TV shows
	if item.MediaType == models.MediaTypeTV && strings.EqualFold(item.ExternalSource, "tmdb") {
		var msCount int64
		h.DB.Model(&models.WatchlistMilestone{}).Where("watchlist_item_id = ?", item.ID).Count(&msCount)
		if msCount == 0 {
			tmdbLang := i18n.TMDBLanguage(i18n.GuildLocale(gCtx.Guild))
			_, _ = watchlistService.SyncTVSeasonMilestones(h.DB, &item, 1, tmdbLang)
		}
	}

	state, err := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) HandleSyncTVSeason(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}

	var body struct {
		SeasonNumber int `json:"seasonNumber"`
	}
	_ = decodeJSON(r, &body)
	if body.SeasonNumber <= 0 {
		body.SeasonNumber = 1
	}

	tmdbLang := i18n.TMDBLanguage(i18n.GuildLocale(gCtx.Guild))
	if _, err := watchlistService.SyncTVSeasonMilestones(h.DB, &item, body.SeasonNumber, tmdbLang); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	state, err := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) HandleCreateBookCheckpoints(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}

	var body struct {
		NumParts     int      `json:"numParts"`
		Unit         string   `json:"unit"`
		TotalCount   int      `json:"totalCount"`
		CustomLabels []string `json:"customLabels"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if _, err := watchlistService.AutoSplitBookCheckpoints(h.DB, &item, body.NumParts, body.Unit, body.TotalCount, body.CustomLabels); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	state, err := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) HandleAdvanceClubMilestone(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}
	var list models.WatchlistList
	_ = h.DB.First(&list, item.ListID).Error

	var body struct {
		Count int `json:"count"`
	}
	_ = decodeJSON(r, &body)

	dropped, err := watchlistService.AdvanceClubMilestone(
		h.Session, h.DB, gCtx.Guild, &list, &item, body.Count, gCtx.Session.UserID, gCtx.Session.DisplayName, false,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	state, sErr := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	if sErr != nil {
		writeError(w, http.StatusInternalServerError, sErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"dropped": dropped,
		"state":   state,
	})
}

func (h *Handler) HandleUpdateClubSchedule(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}

	var body struct {
		ScheduleType     string `json:"scheduleType"`
		ScheduleDay      int    `json:"scheduleDay"`
		ScheduleHour     int    `json:"scheduleHour"`
		ScheduleTimezone string `json:"scheduleTimezone"`
		ItemsPerDrop     int    `json:"itemsPerDrop"`
		PageCount        *int   `json:"pageCount"`
		ChapterCount     *int   `json:"chapterCount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.PageCount != nil || body.ChapterCount != nil {
		meta := item.MetadataMap()
		if body.PageCount != nil && *body.PageCount >= 0 {
			meta["pageCount"] = *body.PageCount
		}
		if body.ChapterCount != nil && *body.ChapterCount >= 0 {
			meta["chapterCount"] = *body.ChapterCount
		}
		if raw, mErr := json.Marshal(meta); mErr == nil {
			item.MetadataJSON = string(raw)
			_ = h.DB.Model(&models.WatchlistItem{}).Where("id = ?", item.ID).Update("metadata_json", item.MetadataJSON).Error
		}
	}

	if err := watchlistService.UpdateClubSchedule(
		h.DB, &item, body.ScheduleType, body.ScheduleDay, body.ScheduleHour, body.ScheduleTimezone, body.ItemsPerDrop,
	); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	state, err := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) HandleMilestoneProgress(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	msID, ok := parseUintPath(r, "milestoneId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid milestone ID")
		return
	}

	var ms models.WatchlistMilestone
	if err := h.DB.Where("id = ? AND guild_id = ?", msID, gCtx.Guild.GuildID).First(&ms).Error; err != nil {
		writeError(w, http.StatusNotFound, "Episode or checkpoint not found")
		return
	}

	var body struct {
		Completed *bool    `json:"completed"`
		Rating    *float64 `json:"rating"`
		Review    string   `json:"review"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	completed := true
	if body.Completed != nil {
		completed = *body.Completed
	}

	prog, pts, err := watchlistService.ToggleMilestoneProgress(
		h.DB, gCtx.Guild, ms.ID, gCtx.Session.UserID, gCtx.Session.DisplayName, completed, body.Rating, body.Review,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var item models.WatchlistItem
	_ = h.DB.First(&item, ms.WatchlistItemID).Error
	state, _ := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"progress":      prog,
		"pointsAwarded": pts,
		"state":         state,
	})
}

func (h *Handler) HandleUpdateReadingProgress(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}

	var body struct {
		Unit           string  `json:"unit"`
		CurrentPage    int     `json:"currentPage"`
		CurrentChapter int     `json:"currentChapter"`
		ProgressPct    float64 `json:"progressPct"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	prog, err := watchlistService.UpdateReadingProgress(
		h.DB, gCtx.Guild, &item, gCtx.Session.UserID, gCtx.Session.DisplayName,
		body.Unit, body.CurrentPage, body.CurrentChapter, body.ProgressPct,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	state, _ := watchlistService.GetItemClubState(h.DB, &item, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"readingProgress": prog,
		"state":           state,
	})
}
