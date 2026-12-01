package handlers

import (
	"math"
	"net/http"
	"perfectOddsBot/api/analytics"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/watchlistService"
	"sort"
	"strconv"
	"strings"
	"time"
)

type InsightsCountBar struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type InsightsItemCard struct {
	ID                   uint      `json:"id"`
	Title                string    `json:"title"`
	ReleaseYear          int       `json:"releaseYear"`
	PosterURL            string    `json:"posterUrl"`
	ExternalRating       float64   `json:"externalRating"`
	ExternalRatingSource string    `json:"externalRatingSource"`
	ServerRating         float64   `json:"serverRating"`
	RatingCount          int       `json:"ratingCount"`
	AddedAt              time.Time `json:"addedAt"`
	AddedBy              string    `json:"addedBy"`
}

type GuildInsightsResponse struct {
	WatchedPercent             int                             `json:"watchedPercent"`
	TotalTitles                int                             `json:"totalTitles"`
	WatchedTitles              int                             `json:"watchedTitles"`
	MoviesCount                int                             `json:"moviesCount"`
	TVCount                    int                             `json:"tvCount"`
	ContributorsCount          int                             `json:"contributorsCount"`
	ServerAverageRating        float64                         `json:"serverAverageRating"`
	ServerRatedTitlesCount     int                             `json:"serverRatedTitlesCount"`
	ExternalAverageRating      float64                         `json:"externalAverageRating"`
	ExternalRatedTitlesCount   int                             `json:"externalRatedTitlesCount"`
	AddedThisMonth             int                             `json:"addedThisMonth"`
	HighestServerRated         []InsightsItemCard              `json:"highestServerRated"`
	HighestExternalRated       []InsightsItemCard              `json:"highestExternalRated"`
	RecentlyAdded              []InsightsItemCard              `json:"recentlyAdded"`
	WaitingLongest             []InsightsItemCard              `json:"waitingLongest"`
	TopGenres                  []InsightsCountBar              `json:"topGenres"`
	ServerRatingDistribution   []InsightsCountBar              `json:"serverRatingDistribution"`
	ExternalRatingDistribution []InsightsCountBar              `json:"externalRatingDistribution"`
	TopContributors            []InsightsCountBar              `json:"topContributors"`
	TopStreaming               []InsightsCountBar              `json:"topStreaming"`
	CommunityStats             watchlistService.WatchlistStats `json:"communityStats"`
}

func bucketRating(buckets map[string]int, score float64) {
	switch {
	case score >= 9.0:
		buckets["9–10"]++
	case score >= 8.0:
		buckets["8–9"]++
	case score >= 7.0:
		buckets["7–8"]++
	case score >= 6.0:
		buckets["6–7"]++
	default:
		buckets["under 6"]++
	}
}

func orderedRatingBars(buckets map[string]int) []InsightsCountBar {
	return []InsightsCountBar{
		{Label: "9–10", Count: buckets["9–10"]},
		{Label: "8–9", Count: buckets["8–9"]},
		{Label: "7–8", Count: buckets["7–8"]},
		{Label: "6–7", Count: buckets["6–7"]},
		{Label: "under 6", Count: buckets["under 6"]},
	}
}

func ComputeGuildInsights(items []models.WatchlistItem, ratings []models.WatchlistRating, now time.Time) GuildInsightsResponse {
	res := GuildInsightsResponse{
		TotalTitles:    len(items),
		CommunityStats: watchlistService.AggregateWatchlistStats(items, ratings),
	}

	ratingsByItem := make(map[uint][]float64)
	for _, r := range ratings {
		ratingsByItem[r.WatchlistItemID] = append(ratingsByItem[r.WatchlistItemID], r.Score)
	}

	contributors := make(map[string]int)
	genreCounts := make(map[string]int)
	providerCounts := make(map[string]int)
	serverDistBuckets := map[string]int{
		"9–10":    0,
		"8–9":     0,
		"7–8":     0,
		"6–7":     0,
		"under 6": 0,
	}
	externalDistBuckets := map[string]int{
		"9–10":    0,
		"8–9":     0,
		"7–8":     0,
		"6–7":     0,
		"under 6": 0,
	}

	serverSum := 0.0
	serverCnt := 0
	externalSum := 0.0
	externalCnt := 0
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	cards := make([]InsightsItemCard, 0, len(items))
	var serverRatedCards []InsightsItemCard
	var externalRatedCards []InsightsItemCard
	var unwatchedCards []InsightsItemCard

	for _, it := range items {
		if it.Status == models.WatchlistStatusWatched {
			res.WatchedTitles++
		}
		if it.MediaType == models.MediaTypeMovie {
			res.MoviesCount++
		} else if it.MediaType == models.MediaTypeTV {
			res.TVCount++
		}
		if !it.CreatedAt.Before(monthStart) {
			res.AddedThisMonth++
		}

		contribName := it.AddedByUsername
		if contribName == "" {
			contribName = it.AddedByDiscordID
		}
		if contribName != "" {
			contributors[contribName]++
		}

		for _, g := range it.GenresSlice() {
			genreCounts[g]++
		}

		seenProv := make(map[string]bool)
		for _, list := range it.ProvidersMap() {
			for _, p := range list {
				if !seenProv[p] {
					seenProv[p] = true
					providerCounts[p]++
				}
			}
		}

		srvAvg := 0.0
		srvCnt := len(ratingsByItem[it.ID])
		if srvCnt > 0 {
			s := 0.0
			for _, sc := range ratingsByItem[it.ID] {
				s += sc
			}
			srvAvg = math.Round((s/float64(srvCnt))*10) / 10
			serverSum += srvAvg
			serverCnt++
			bucketRating(serverDistBuckets, srvAvg)
		}

		extScore := math.Round(it.ExternalRating*10) / 10
		if extScore > 0 {
			externalSum += extScore
			externalCnt++
			bucketRating(externalDistBuckets, extScore)
		}

		card := InsightsItemCard{
			ID:                   it.ID,
			Title:                it.Title,
			ReleaseYear:          it.ReleaseYear,
			PosterURL:            it.PosterURL,
			ExternalRating:       extScore,
			ExternalRatingSource: it.ExternalRatingLabel(),
			ServerRating:         srvAvg,
			RatingCount:          srvCnt,
			AddedAt:              it.CreatedAt,
			AddedBy:              contribName,
		}
		cards = append(cards, card)
		if srvCnt > 0 {
			serverRatedCards = append(serverRatedCards, card)
		}
		if extScore > 0 {
			externalRatedCards = append(externalRatedCards, card)
		}
		if it.Status == models.WatchlistStatusUnwatched {
			unwatchedCards = append(unwatchedCards, card)
		}
	}

	if res.TotalTitles > 0 {
		res.WatchedPercent = (res.WatchedTitles * 100) / res.TotalTitles
	}
	res.ContributorsCount = len(contributors)
	res.ServerRatedTitlesCount = serverCnt
	if serverCnt > 0 {
		res.ServerAverageRating = math.Round((serverSum/float64(serverCnt))*10) / 10
	}
	res.ExternalRatedTitlesCount = externalCnt
	if externalCnt > 0 {
		res.ExternalAverageRating = math.Round((externalSum/float64(externalCnt))*10) / 10
	}

	sort.Slice(serverRatedCards, func(i, j int) bool {
		if serverRatedCards[i].ServerRating != serverRatedCards[j].ServerRating {
			return serverRatedCards[i].ServerRating > serverRatedCards[j].ServerRating
		}
		return serverRatedCards[i].RatingCount > serverRatedCards[j].RatingCount
	})
	if len(serverRatedCards) > 5 {
		serverRatedCards = serverRatedCards[:5]
	}
	res.HighestServerRated = serverRatedCards

	sort.Slice(externalRatedCards, func(i, j int) bool {
		return externalRatedCards[i].ExternalRating > externalRatedCards[j].ExternalRating
	})
	if len(externalRatedCards) > 5 {
		externalRatedCards = externalRatedCards[:5]
	}
	res.HighestExternalRated = externalRatedCards

	recent := make([]InsightsItemCard, len(cards))
	copy(recent, cards)
	sort.Slice(recent, func(i, j int) bool {
		return recent[i].AddedAt.After(recent[j].AddedAt)
	})
	if len(recent) > 5 {
		recent = recent[:5]
	}
	res.RecentlyAdded = recent

	sort.Slice(unwatchedCards, func(i, j int) bool {
		return unwatchedCards[i].AddedAt.Before(unwatchedCards[j].AddedAt)
	})
	if len(unwatchedCards) > 5 {
		unwatchedCards = unwatchedCards[:5]
	}
	res.WaitingLongest = unwatchedCards

	res.TopGenres = topCountBars(genreCounts, 6)
	res.TopContributors = topCountBars(contributors, 8)
	res.TopStreaming = topCountBars(providerCounts, 6)
	res.ServerRatingDistribution = orderedRatingBars(serverDistBuckets)
	res.ExternalRatingDistribution = orderedRatingBars(externalDistBuckets)

	return res
}

func topCountBars(counts map[string]int, limit int) []InsightsCountBar {
	out := make([]InsightsCountBar, 0, len(counts))
	for k, v := range counts {
		out = append(out, InsightsCountBar{Label: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (h *Handler) HandleGuildInsights(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	q := h.DB.Where("guild_id = ?", gCtx.Guild.GuildID)
	if listIDStr := strings.TrimSpace(r.URL.Query().Get("listId")); listIDStr != "" && listIDStr != "all" {
		if id, err := strconv.ParseUint(listIDStr, 10, 64); err == nil {
			q = q.Where("list_id = ?", id)
		}
	}

	var items []models.WatchlistItem
	q.Find(&items)

	var ratings []models.WatchlistRating
	if len(items) > 0 {
		ids := make([]uint, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		h.DB.Where("watchlist_item_id IN ?", ids).Find(&ratings)
	}

	writeJSON(w, http.StatusOK, ComputeGuildInsights(items, ratings, time.Now().UTC()))
}

func (h *Handler) HandlePublicShare(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		writeError(w, http.StatusNotFound, "Invalid share link")
		return
	}

	var guild models.Guild
	if err := h.DB.Where("watchlist_share_token = ?", token).First(&guild).Error; err != nil {
		writeError(w, http.StatusNotFound, "Share link not found or revoked")
		return
	}
	if !guild.WatchlistExpansion {
		writeError(w, http.StatusNotFound, "Watchlist sharing is currently disabled for this server")
		return
	}

	var lists []models.WatchlistList
	h.DB.Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Order("is_default DESC, name ASC").Find(&lists)

	type publicListDTO struct {
		ID                uint   `json:"ID"`
		IsDefault         bool   `json:"IsDefault"`
		Name              string `json:"Name"`
		Slug              string `json:"Slug"`
		AllowedMediaTypes string `json:"AllowedMediaTypes"`
	}
	publicLists := make([]publicListDTO, 0, len(lists))
	for _, l := range lists {
		publicLists = append(publicLists, publicListDTO{
			ID:                l.ID,
			IsDefault:         l.IsDefault,
			Name:              l.Name,
			Slug:              l.Slug,
			AllowedMediaTypes: l.AllowedMediaTypes,
		})
	}

	var items []models.WatchlistItem
	h.DB.Preload("Tags").Where("guild_id = ?", guild.GuildID).
		Order("CASE status WHEN 'watching' THEN 0 WHEN 'unwatched' THEN 1 ELSE 2 END, created_at DESC").Find(&items)

	var ratings []models.WatchlistRating
	if len(items) > 0 {
		ids := make([]uint, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		h.DB.Where("watchlist_item_id IN ?", ids).Find(&ratings)
	}

	// Build public-safe item DTOs: omit Discord IDs, guild IDs, and member review text.
	rawItems := h.buildItemDTOs(items, "")
	for idx := range rawItems {
		rawItems[idx].GuildID = ""
		rawItems[idx].AddedByDiscordID = ""
		rawItems[idx].RecentReviews = []reviewDTO{}
		if len(rawItems[idx].Tags) > 0 {
			cleanTags := make([]models.WatchlistTag, len(rawItems[idx].Tags))
			for ti, t := range rawItems[idx].Tags {
				t.GuildID = ""
				cleanTags[ti] = t
			}
			rawItems[idx].Tags = cleanTags
		}
	}

	insights := ComputeGuildInsights(items, ratings, time.Now().UTC())
	for idx := range insights.CommunityStats.BestCurators {
		insights.CommunityStats.BestCurators[idx].DiscordID = ""
	}
	for idx := range insights.CommunityStats.HarshestCritics {
		insights.CommunityStats.HarshestCritics[idx].DiscordID = ""
	}
	for idx := range insights.CommunityStats.MostActiveRaters {
		insights.CommunityStats.MostActiveRaters[idx].DiscordID = ""
	}

	if h.Tracker != nil {
		// Skip owner's own public share checks when signed in as bot admin
		isAdmin := false
		if h.Auth != nil {
			if cookie, cErr := r.Cookie(auth.SessionCookieName); cErr == nil && cookie.Value != "" {
				if sess, vErr := h.Auth.VerifySession(cookie.Value); vErr == nil && h.Auth.IsBotAdmin(sess.UserID) {
					isAdmin = true
				}
			}
		}
		if !isAdmin {
			vk := analytics.HashVisitor(extractClientIP(r), r.UserAgent())
			dev := analytics.DetectDevice(r.UserAgent(), "")
			h.Tracker.RecordPublicShareView(vk, guild.GuildID, guild.GuildName, dev)
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guildName": guild.GuildName,
		"lists":     publicLists,
		"items":     rawItems,
		"insights":  insights,
	})
}
