package handlers

import (
	"net/http"
	"perfectOddsBot/models"
	"time"
)

const publicStatsCacheTTL = 30 * time.Second

type publicStatsResponse struct {
	Servers     int       `json:"servers"`
	Users       int64     `json:"users"`
	LiveDiscord bool      `json:"liveDiscord"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// HandlePublicStats returns strictly aggregate live bot server and user counts
// for the public landing page. Results are cached in memory for 30s to protect
// MySQL and Discord from unauthenticated traffic bursts.
func (h *Handler) HandlePublicStats(w http.ResponseWriter, r *http.Request) {
	state := h.ensureBotAdminState()
	now := time.Now().UTC()

	state.publicStatsMu.Lock()
	if state.cachedPublicStats != nil && now.Before(state.publicStatsExpiry) {
		snapshot := *state.cachedPublicStats
		state.publicStatsMu.Unlock()
		w.Header().Set("Cache-Control", "public, max-age=15")
		writeJSON(w, http.StatusOK, snapshot)
		return
	}

	// Hold the mutex while refreshing so concurrent cache-miss requests coalesce
	// (single-flight) rather than issuing duplicate DB/Discord queries.
	defer state.publicStatsMu.Unlock()

	liveGuilds, hasLiveDiscord := h.fetchLiveBotGuilds(false)
	servers := 0
	if hasLiveDiscord {
		servers = len(liveGuilds)
	} else if h.DB != nil {
		var dbGuildCount int64
		h.DB.Model(&models.Guild{}).Count(&dbGuildCount)
		servers = int(dbGuildCount)
	}

	var uniqueUsers int64
	if h.DB != nil {
		h.DB.Model(&models.User{}).Distinct("discord_id").Count(&uniqueUsers)
	}

	snapshot := publicStatsResponse{
		Servers:     servers,
		Users:       uniqueUsers,
		LiveDiscord: hasLiveDiscord,
		UpdatedAt:   time.Now().UTC(),
	}
	state.cachedPublicStats = &snapshot
	state.publicStatsExpiry = snapshot.UpdatedAt.Add(publicStatsCacheTTL)

	w.Header().Set("Cache-Control", "public, max-age=15")
	writeJSON(w, http.StatusOK, snapshot)
}
