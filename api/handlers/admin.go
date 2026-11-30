package handlers

import (
	"fmt"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/watchlistService"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

type channelDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *Handler) fetchGuildTextChannels(guildID string) []channelDTO {
	if h.Session == nil {
		return []channelDTO{}
	}
	channels, err := h.Session.GuildChannels(guildID)
	if err != nil {
		return []channelDTO{}
	}
	out := make([]channelDTO, 0)
	for _, ch := range channels {
		if ch.Type == discordgo.ChannelTypeGuildText || ch.Type == discordgo.ChannelTypeGuildNews {
			out = append(out, channelDTO{ID: ch.ID, Name: ch.Name})
		}
	}
	return out
}

func (h *Handler) HandleGetSettings(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	g := gCtx.Guild

	shareURL := ""
	if g.WatchlistShareToken != nil && *g.WatchlistShareToken != "" {
		shareURL = auth.RequestBaseURL(r, h.BaseURL) + "/share/" + *g.WatchlistShareToken
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"settings": map[string]interface{}{
			"watchlistExpansion":  g.WatchlistExpansion,
			"watchlistChannelId":  g.WatchlistChannelID,
			"watchlistRegion":     g.WatchlistRegion,
			"watchlistRewardAdd":  g.WatchlistRewardAdd,
			"watchlistRewardVote": g.WatchlistRewardVote,
			"watchlistRewardRate": g.WatchlistRewardRate,
			"shareUrl":            shareURL,
			"betChannelId":        g.BetChannelID,
			"pointsPerMessage":    g.PointsPerMessage,
			"startingPoints":      g.StartingPoints,
			"cardDrawingEnabled":  g.CardDrawingEnabled,
			"tarotExpansion":      g.TarotExpansion,
			"collegiateExpansion": g.CollegiateExpansion,
			"syndicateExpansion":  g.SyndicateExpansion,
		},
		"channels": h.fetchGuildTextChannels(g.GuildID),
	})
}

func (h *Handler) HandleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	g := gCtx.Guild

	var body struct {
		WatchlistExpansion  *bool    `json:"watchlistExpansion"`
		WatchlistChannelID  *string  `json:"watchlistChannelId"`
		WatchlistRegion     *string  `json:"watchlistRegion"`
		WatchlistRewardAdd  *float64 `json:"watchlistRewardAdd"`
		WatchlistRewardVote *float64 `json:"watchlistRewardVote"`
		WatchlistRewardRate *float64 `json:"watchlistRewardRate"`
		BetChannelID        *string  `json:"betChannelId"`
		PointsPerMessage    *float64 `json:"pointsPerMessage"`
		StartingPoints      *float64 `json:"startingPoints"`
		CardDrawingEnabled  *bool    `json:"cardDrawingEnabled"`
		TarotExpansion      *bool    `json:"tarotExpansion"`
		CollegiateExpansion *bool    `json:"collegiateExpansion"`
		SyndicateExpansion  *bool    `json:"syndicateExpansion"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.WatchlistExpansion != nil {
		g.WatchlistExpansion = *body.WatchlistExpansion
	}
	if body.WatchlistChannelID != nil {
		g.WatchlistChannelID = strings.TrimSpace(*body.WatchlistChannelID)
	}
	if body.WatchlistRegion != nil {
		reg := strings.ToUpper(strings.TrimSpace(*body.WatchlistRegion))
		if len(reg) == 2 {
			g.WatchlistRegion = reg
		}
	}
	if body.WatchlistRewardAdd != nil && *body.WatchlistRewardAdd >= 0 {
		g.WatchlistRewardAdd = *body.WatchlistRewardAdd
	}
	if body.WatchlistRewardVote != nil && *body.WatchlistRewardVote >= 0 {
		g.WatchlistRewardVote = *body.WatchlistRewardVote
	}
	if body.WatchlistRewardRate != nil && *body.WatchlistRewardRate >= 0 {
		g.WatchlistRewardRate = *body.WatchlistRewardRate
	}
	if body.BetChannelID != nil {
		g.BetChannelID = strings.TrimSpace(*body.BetChannelID)
	}
	if body.PointsPerMessage != nil && *body.PointsPerMessage >= 0 {
		g.PointsPerMessage = *body.PointsPerMessage
	}
	if body.StartingPoints != nil && *body.StartingPoints >= 0 {
		g.StartingPoints = *body.StartingPoints
	}
	if body.CardDrawingEnabled != nil {
		g.CardDrawingEnabled = *body.CardDrawingEnabled
	}
	if body.TarotExpansion != nil {
		g.TarotExpansion = *body.TarotExpansion
	}
	if body.CollegiateExpansion != nil {
		g.CollegiateExpansion = *body.CollegiateExpansion
	}
	if body.SyndicateExpansion != nil {
		g.SyndicateExpansion = *body.SyndicateExpansion
	}

	if err := h.DB.Save(g).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, g.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "update_settings", g.GuildName, "Updated server settings from web console")

	h.HandleGetSettings(w, r)
}

func (h *Handler) HandleExportWatchlist(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var lists []models.WatchlistList
	var items []models.WatchlistItem
	var tags []models.WatchlistTag
	var ratings []models.WatchlistRating
	var polls []models.WatchlistPoll

	h.DB.Where("guild_id = ? AND is_personal = ?", guildID, false).Find(&lists)
	h.DB.Preload("Tags").Where("guild_id = ?", guildID).Find(&items)
	h.DB.Where("guild_id = ?", guildID).Find(&tags)
	h.DB.Where("guild_id = ?", guildID).Find(&ratings)
	h.DB.Preload("Options").Where("guild_id = ?", guildID).Find(&polls)

	filename := fmt.Sprintf("watchlist-backup-%s-%s.json", watchlistService.Slugify(gCtx.Mutual.Name), time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"exportedAt": time.Now().UTC(),
		"guildId":    guildID,
		"guildName":  gCtx.Mutual.Name,
		"lists":      lists,
		"items":      items,
		"tags":       tags,
		"ratings":    ratings,
		"polls":      polls,
	})
}

func (h *Handler) HandleGenerateShareLink(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	token := auth.RandomHex(18)
	gCtx.Guild.WatchlistShareToken = &token
	if err := h.DB.Save(gCtx.Guild).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "enable_share_link", gCtx.Guild.GuildName, "Generated public read-only share link")

	writeJSON(w, http.StatusOK, map[string]string{
		"token":    token,
		"shareUrl": auth.RequestBaseURL(r, h.BaseURL) + "/share/" + token,
	})
}

func (h *Handler) HandleRevokeShareLink(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	gCtx.Guild.WatchlistShareToken = nil
	if err := h.DB.Model(gCtx.Guild).Update("watchlist_share_token", nil).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "revoke_share_link", gCtx.Guild.GuildName, "Revoked public share link")

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) HandleDangerWipeWatchlist(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ConfirmName string `json:"confirmName"`
		ListID      *uint  `json:"listId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if !strings.EqualFold(strings.TrimSpace(body.ConfirmName), strings.TrimSpace(gCtx.Mutual.Name)) {
		writeError(w, http.StatusBadRequest, "Confirmation server name does not match")
		return
	}

	guildID := gCtx.Guild.GuildID
	if body.ListID != nil && *body.ListID > 0 {
		h.DB.Where("list_id = ? AND guild_id = ?", *body.ListID, guildID).Delete(&models.WatchlistItem{})
		watchlistService.LogActivity(h.DB, guildID, body.ListID, gCtx.Session.UserID, gCtx.Session.DisplayName,
			models.ActivityCategoryConsole, "clear_list", fmt.Sprintf("List #%d", *body.ListID), "Cleared all entries from list")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistRating{})
	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistPoll{})
	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistSpinPool{})
	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistItem{})
	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistTag{})
	h.DB.Where("guild_id = ? AND is_personal = ?", guildID, false).Delete(&models.WatchlistList{})
	h.DB.Where("guild_id = ?", guildID).Delete(&models.WatchlistActivity{})

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
