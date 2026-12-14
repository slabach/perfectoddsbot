package watchlistService

import (
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/extService"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func QueryListPage(db *gorm.DB, listID uint, statusFilter string, mediaTypeFilter string, tagSlug string, page int) ([]models.WatchlistItem, int64, int, int, error) {
	if page < 1 {
		page = 1
	}

	q := db.Model(&models.WatchlistItem{}).Where("watchlist_items.list_id = ?", listID)

	cleanStatus := strings.ToLower(strings.TrimSpace(statusFilter))
	if cleanStatus != "" && cleanStatus != "all" {
		q = q.Where("watchlist_items.status = ?", cleanStatus)
	}

	cleanType := strings.ToLower(strings.TrimSpace(mediaTypeFilter))
	if cleanType != "" && cleanType != "all" {
		q = q.Where("watchlist_items.media_type = ?", cleanType)
	}

	cleanTag := strings.TrimSpace(tagSlug)
	if cleanTag != "" && cleanTag != "-" {
		q = q.Joins("JOIN watchlist_item_tags wit ON wit.watchlist_item_id = watchlist_items.id").
			Joins("JOIN watchlist_tags wt ON wt.id = wit.watchlist_tag_id").
			Where("wt.slug = ?", Slugify(cleanTag))
	}

	var totalCount int64
	if err := q.Count(&totalCount).Error; err != nil {
		return nil, 0, 1, 1, err
	}

	totalPages := int(math.Ceil(float64(totalCount) / float64(ItemsPerPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}

	var items []models.WatchlistItem
	offset := (page - 1) * ItemsPerPage
	err := q.Preload("Tags").
		Order("CASE watchlist_items.status WHEN 'watching' THEN 0 WHEN 'unwatched' THEN 1 ELSE 2 END, watchlist_items.created_at DESC").
		Limit(ItemsPerPage).
		Offset(offset).
		Find(&items).Error
	if err != nil {
		return nil, 0, page, totalPages, err
	}

	return items, totalCount, page, totalPages, nil
}

func fetchServerRatingSummaries(db *gorm.DB, items []models.WatchlistItem) map[uint]ServerRatingSummary {
	out := make(map[uint]ServerRatingSummary)
	if db == nil || len(items) == 0 {
		return out
	}
	ids := make([]uint, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	var ratings []models.WatchlistRating
	db.Where("watchlist_item_id IN ?", ids).Find(&ratings)

	sums := make(map[uint]float64)
	counts := make(map[uint]int)
	for _, r := range ratings {
		sums[r.WatchlistItemID] += r.Score
		counts[r.WatchlistItemID]++
	}
	for id, cnt := range counts {
		out[id] = ServerRatingSummary{
			Avg:   sums[id] / float64(cnt),
			Count: cnt,
		}
	}
	return out
}

func buildFilterDescription(statusFilter string, mediaTypeFilter string, tagSlug string) string {
	var parts []string
	switch statusFilter {
	case models.WatchlistStatusUnwatched:
		parts = append(parts, "Unwatched Queue")
	case models.WatchlistStatusWatching:
		parts = append(parts, "Now Watching")
	case models.WatchlistStatusWatched:
		parts = append(parts, "Watched")
	default:
		parts = append(parts, "All Statuses")
	}
	if mediaTypeFilter != "" && mediaTypeFilter != "all" {
		parts = append(parts, extService.FormatMediaTypeLabel(mediaTypeFilter))
	}
	if tagSlug != "" && tagSlug != "-" {
		parts = append(parts, fmt.Sprintf("Tag: #%s", tagSlug))
	}
	return strings.Join(parts, " • ")
}

func handleView(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, _ := interactionUser(i)

	list, err := ResolveTargetList(db, guild, userID, getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	statusFilter := getStringOpt(m, "status")
	if statusFilter == "" {
		statusFilter = models.WatchlistStatusUnwatched
	}
	mediaTypeFilter := getStringOpt(m, "type")
	tagFilter := getStringOpt(m, "tag")
	tagSlug := ""
	if tagFilter != "" {
		tagSlug = Slugify(tagFilter)
	}

	items, total, page, totalPages, err := QueryListPage(db, list.ID, statusFilter, mediaTypeFilter, tagSlug, 1)
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("Failed to load watchlist: %v", err))
		return
	}

	var serverRatings map[uint]ServerRatingSummary
	var spinOdds map[uint]ItemSpinOdds
	if !list.IsPersonal {
		serverRatings = fetchServerRatingSummaries(db, items)
		if list.SpinRiggingEnabled {
			var candidates []models.WatchlistItem
			db.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Find(&candidates)
			spinOdds, _, _ = ComputeListSpinOdds(db, list, candidates, "")
		}
	}

	embeds := BuildListViewEmbedsWithOdds(list, items, total, page, totalPages, buildFilterDescription(statusFilter, mediaTypeFilter, tagSlug), serverRatings, spinOdds)
	components := BuildListViewComponents(list.ID, statusFilter, mediaTypeFilter, tagSlug, page, totalPages)
	_ = respondWithEmbeds(s, i, embeds, components, list.IsPersonal)
}

func handleDetails(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, _ := interactionUser(i)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	var ratings []models.WatchlistRating
	if !list.IsPersonal {
		db.Where("watchlist_item_id = ?", item.ID).Order("updated_at DESC").Find(&ratings)
	}

	embed := BuildItemDetailsEmbed(list, item, ratings)
	components := BuildItemActionComponents(list, item)
	_ = respondWithEmbed(s, i, embed, components, list.IsPersonal)
}
