package handlers

import (
	"math"
	"net/http"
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
	ID             uint      `json:"id"`
	Title          string    `json:"title"`
	ReleaseYear    int       `json:"releaseYear"`
	PosterURL      string    `json:"posterUrl"`
	ExternalRating float64   `json:"externalRating"`
	ServerRating   float64   `json:"serverRating"`
	RatingCount    int       `json:"ratingCount"`
	AddedAt        time.Time `json:"addedAt"`
	AddedBy        string    `json:"addedBy"`
}

type GuildInsightsResponse struct {
	WatchedPercent     int                             `json:"watchedPercent"`
	TotalTitles        int                             `json:"totalTitles"`
	WatchedTitles      int                             `json:"watchedTitles"`
	MoviesCount        int                             `json:"moviesCount"`
	TVCount            int                             `json:"tvCount"`
	ContributorsCount  int                             `json:"contributorsCount"`
	AverageRating      float64                         `json:"averageRating"`
	RatedTitlesCount   int                             `json:"ratedTitlesCount"`
	AddedThisMonth     int                             `json:"addedThisMonth"`
	HighestRated       []InsightsItemCard              `json:"highestRated"`
	RecentlyAdded      []InsightsItemCard              `json:"recentlyAdded"`
	WaitingLongest     []InsightsItemCard              `json:"waitingLongest"`
	TopGenres          []InsightsCountBar              `json:"topGenres"`
	RatingDistribution []InsightsCountBar              `json:"ratingDistribution"`
	TopContributors    []InsightsCountBar              `json:"topContributors"`
	TopStreaming       []InsightsCountBar              `json:"topStreaming"`
	CommunityStats     watchlistService.WatchlistStats `json:"communityStats"`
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
	distBuckets := map[string]int{
		"9–10":    0,
		"8–9":     0,
		"7–8":     0,
		"6–7":     0,
		"under 6": 0,
	}

	ratingSum := 0.0
	ratingCnt := 0
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	cards := make([]InsightsItemCard, 0, len(items))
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
		}

		effectiveScore := it.ExternalRating
		if srvAvg > 0 {
			effectiveScore = srvAvg
		}
		if effectiveScore > 0 {
			ratingSum += effectiveScore
			ratingCnt++
			switch {
			case effectiveScore >= 9.0:
				distBuckets["9–10"]++
			case effectiveScore >= 8.0:
				distBuckets["8–9"]++
			case effectiveScore >= 7.0:
				distBuckets["7–8"]++
			case effectiveScore >= 6.0:
				distBuckets["6–7"]++
			default:
				distBuckets["under 6"]++
			}
		}

		card := InsightsItemCard{
			ID:             it.ID,
			Title:          it.Title,
			ReleaseYear:    it.ReleaseYear,
			PosterURL:      it.PosterURL,
			ExternalRating: math.Round(it.ExternalRating*10) / 10,
			ServerRating:   srvAvg,
			RatingCount:    srvCnt,
			AddedAt:        it.CreatedAt,
			AddedBy:        contribName,
		}
		cards = append(cards, card)
		if it.Status == models.WatchlistStatusUnwatched {
			unwatchedCards = append(unwatchedCards, card)
		}
	}

	if res.TotalTitles > 0 {
		res.WatchedPercent = (res.WatchedTitles * 100) / res.TotalTitles
	}
	res.ContributorsCount = len(contributors)
	res.RatedTitlesCount = ratingCnt
	if ratingCnt > 0 {
		res.AverageRating = math.Round((ratingSum/float64(ratingCnt))*10) / 10
	}

	highest := make([]InsightsItemCard, len(cards))
	copy(highest, cards)
	sort.Slice(highest, func(i, j int) bool {
		si := highest[i].ExternalRating
		if highest[i].ServerRating > 0 {
			si = highest[i].ServerRating
		}
		sj := highest[j].ExternalRating
		if highest[j].ServerRating > 0 {
			sj = highest[j].ServerRating
		}
		return si > sj
	})
	if len(highest) > 5 {
		highest = highest[:5]
	}
	res.HighestRated = highest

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
	res.RatingDistribution = []InsightsCountBar{
		{Label: "9–10", Count: distBuckets["9–10"]},
		{Label: "8–9", Count: distBuckets["8–9"]},
		{Label: "7–8", Count: distBuckets["7–8"]},
		{Label: "6–7", Count: distBuckets["6–7"]},
		{Label: "under 6", Count: distBuckets["under 6"]},
	}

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

	var lists []models.WatchlistList
	h.DB.Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Order("is_default DESC, name ASC").Find(&lists)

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

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guildName": guild.GuildName,
		"lists":     lists,
		"items":     h.buildItemDTOs(items, ""),
		"insights":  ComputeGuildInsights(items, ratings, time.Now().UTC()),
	})
}
