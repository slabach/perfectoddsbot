package watchlistService

import (
	"errors"
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"sort"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type RatingSubmissionResult struct {
	Rating        *models.WatchlistRating
	IsNew         bool
	AverageScore  float64
	RatingCount   int
	PointsAwarded float64
}

type RatedTitleStat struct {
	ItemID      uint
	Title       string
	ReleaseYear int
	AvgScore    float64
	Count       int
}

type UserRatingStat struct {
	DiscordID string
	Username  string
	AvgScore  float64
	Count     int
}

type WatchlistStats struct {
	TotalTitles      int
	WatchedTitles    int
	TotalRatings     int
	OverallAvgRating float64
	TopRatedTitles   []RatedTitleStat
	BestCurators     []UserRatingStat
	HarshestCritics  []UserRatingStat
	MostActiveRaters []UserRatingStat
}

// ParseAndValidateScore parses a user-supplied rating string on the 1.0–10.0 scale (rounded to 1 decimal).
func ParseAndValidateScore(raw string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, errors.New("please enter a numeric score between 1.0 and 10.0")
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("`%s` is not a valid number (enter a score from 1.0 to 10.0, e.g. `8.5`)", trimmed)
	}
	if v < 1.0 || v > 10.0 {
		return 0, fmt.Errorf("score must be between **1.0** and **10.0** (got `%.1f`)", v)
	}
	return math.Round(v*10) / 10, nil
}

// SubmitRating upserts a member's 1.0–10.0 rating & optional review for a server watchlist item,
// awarding fair one-time participation points only on their first rating for that item.
func SubmitRating(db *gorm.DB, guild *models.Guild, list *models.WatchlistList, item *models.WatchlistItem, userID string, username string, score float64, review string) (*RatingSubmissionResult, error) {
	if db == nil || item == nil || list == nil {
		return nil, errors.New("db, list, and item are required")
	}
	if list.IsPersonal {
		return nil, errors.New("server ratings are only available on shared server watchlists")
	}
	if score < 1.0 || score > 10.0 || math.IsNaN(score) || math.IsInf(score, 0) {
		return nil, errors.New("score must be between 1.0 and 10.0")
	}
	score = math.Round(score*10) / 10

	cleanReview := strings.TrimSpace(review)
	if len(cleanReview) > 500 {
		cleanReview = cleanReview[:500]
	}

	var rating models.WatchlistRating
	isNew := false
	err := db.Where("watchlist_item_id = ? AND user_discord_id = ?", item.ID, userID).First(&rating).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		isNew = true
		rating = models.WatchlistRating{
			WatchlistItemID: item.ID,
			GuildID:         guild.GuildID,
			UserDiscordID:   userID,
			Username:        username,
			Score:           score,
			Review:          cleanReview,
		}
		if createErr := db.Create(&rating).Error; createErr != nil {
			return nil, createErr
		}
	} else if err != nil {
		return nil, err
	} else {
		rating.Score = score
		rating.Review = cleanReview
		if username != "" {
			rating.Username = username
		}
		if saveErr := db.Save(&rating).Error; saveErr != nil {
			return nil, saveErr
		}
	}

	pointsAwarded := 0.0
	if isNew && guild != nil && guild.WatchlistRewardRate > 0 {
		var user models.User
		userRes := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
		if userRes.Error == nil {
			if userRes.RowsAffected == 1 {
				user.Points = guild.StartingPoints
			}
			if username != "" {
				user.Username = &username
			}
			user.Points += guild.WatchlistRewardRate
			if db.Save(&user).Error == nil {
				pointsAwarded = guild.WatchlistRewardRate
			}
		}
	}

	action := "rate"
	if !isNew {
		action = "update_rate"
	}
	details := fmt.Sprintf("Rated %.1f/10 on %s", score, list.Name)
	if cleanReview != "" {
		details += fmt.Sprintf(" — %s", truncate(cleanReview, 120))
	}
	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryRating, action, item.Title, details)
	if !list.IsPersonal && isNew && guild != nil {
		economyService.RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventWatchlistRated, 1)
	}

	var allRatings []models.WatchlistRating
	db.Where("watchlist_item_id = ?", item.ID).Find(&allRatings)
	sum := 0.0
	for _, r := range allRatings {
		sum += r.Score
	}
	avg := 0.0
	if len(allRatings) > 0 {
		avg = math.Round((sum/float64(len(allRatings)))*10) / 10
	}

	return &RatingSubmissionResult{
		Rating:        &rating,
		IsNew:         isNew,
		AverageScore:  avg,
		RatingCount:   len(allRatings),
		PointsAwarded: pointsAwarded,
	}, nil
}

// ComputeWatchlistStats aggregates server/list rating leaderboards from pure item & rating slices.
func AggregateWatchlistStats(items []models.WatchlistItem, ratings []models.WatchlistRating) WatchlistStats {
	stats := WatchlistStats{
		TotalTitles:  len(items),
		TotalRatings: len(ratings),
	}

	itemByID := make(map[uint]models.WatchlistItem, len(items))
	for _, it := range items {
		itemByID[it.ID] = it
		if it.Status == models.WatchlistStatusWatched {
			stats.WatchedTitles++
		}
	}

	type acc struct {
		sum   float64
		count int
		name  string
	}
	byItem := make(map[uint]*acc)
	byRater := make(map[string]*acc)

	totalSum := 0.0
	for _, r := range ratings {
		totalSum += r.Score

		ia := byItem[r.WatchlistItemID]
		if ia == nil {
			ia = &acc{}
			byItem[r.WatchlistItemID] = ia
		}
		ia.sum += r.Score
		ia.count++

		ra := byRater[r.UserDiscordID]
		if ra == nil {
			ra = &acc{name: r.Username}
			byRater[r.UserDiscordID] = ra
		}
		if ra.name == "" && r.Username != "" {
			ra.name = r.Username
		}
		ra.sum += r.Score
		ra.count++
	}

	if len(ratings) > 0 {
		stats.OverallAvgRating = math.Round((totalSum/float64(len(ratings)))*10) / 10
	}

	// Highest rated titles
	for itemID, a := range byItem {
		it, ok := itemByID[itemID]
		if !ok || a.count == 0 {
			continue
		}
		stats.TopRatedTitles = append(stats.TopRatedTitles, RatedTitleStat{
			ItemID:      itemID,
			Title:       it.Title,
			ReleaseYear: it.ReleaseYear,
			AvgScore:    math.Round((a.sum/float64(a.count))*10) / 10,
			Count:       a.count,
		})
	}
	sort.Slice(stats.TopRatedTitles, func(i, j int) bool {
		if stats.TopRatedTitles[i].AvgScore != stats.TopRatedTitles[j].AvgScore {
			return stats.TopRatedTitles[i].AvgScore > stats.TopRatedTitles[j].AvgScore
		}
		return stats.TopRatedTitles[i].Count > stats.TopRatedTitles[j].Count
	})
	if len(stats.TopRatedTitles) > 5 {
		stats.TopRatedTitles = stats.TopRatedTitles[:5]
	}

	// Best curators (submitters ranked by average rating of their submitted titles)
	byCurator := make(map[string]*acc)
	for _, r := range ratings {
		it, ok := itemByID[r.WatchlistItemID]
		if !ok || it.AddedByDiscordID == "" {
			continue
		}
		ca := byCurator[it.AddedByDiscordID]
		if ca == nil {
			ca = &acc{name: it.AddedByUsername}
			byCurator[it.AddedByDiscordID] = ca
		}
		if ca.name == "" && it.AddedByUsername != "" {
			ca.name = it.AddedByUsername
		}
		ca.sum += r.Score
		ca.count++
	}
	for uid, a := range byCurator {
		stats.BestCurators = append(stats.BestCurators, UserRatingStat{
			DiscordID: uid,
			Username:  a.name,
			AvgScore:  math.Round((a.sum/float64(a.count))*10) / 10,
			Count:     a.count,
		})
	}
	sort.Slice(stats.BestCurators, func(i, j int) bool {
		if stats.BestCurators[i].AvgScore != stats.BestCurators[j].AvgScore {
			return stats.BestCurators[i].AvgScore > stats.BestCurators[j].AvgScore
		}
		return stats.BestCurators[i].Count > stats.BestCurators[j].Count
	})
	if len(stats.BestCurators) > 5 {
		stats.BestCurators = stats.BestCurators[:5]
	}

	// Most active raters & harshest critics
	allRaters := make([]UserRatingStat, 0, len(byRater))
	multiRaters := make([]UserRatingStat, 0, len(byRater))
	for uid, a := range byRater {
		st := UserRatingStat{
			DiscordID: uid,
			Username:  a.name,
			AvgScore:  math.Round((a.sum/float64(a.count))*10) / 10,
			Count:     a.count,
		}
		allRaters = append(allRaters, st)
		if a.count >= 2 {
			multiRaters = append(multiRaters, st)
		}
	}

	active := make([]UserRatingStat, len(allRaters))
	copy(active, allRaters)
	sort.Slice(active, func(i, j int) bool {
		if active[i].Count != active[j].Count {
			return active[i].Count > active[j].Count
		}
		return active[i].AvgScore > active[j].AvgScore
	})
	if len(active) > 5 {
		active = active[:5]
	}
	stats.MostActiveRaters = active

	critics := multiRaters
	if len(critics) == 0 {
		critics = make([]UserRatingStat, len(allRaters))
		copy(critics, allRaters)
	}
	sort.Slice(critics, func(i, j int) bool {
		if critics[i].AvgScore != critics[j].AvgScore {
			return critics[i].AvgScore < critics[j].AvgScore
		}
		return critics[i].Count > critics[j].Count
	})
	if len(critics) > 5 {
		critics = critics[:5]
	}
	stats.HarshestCritics = critics

	return stats
}

func ComputeWatchlistStats(db *gorm.DB, guildID string, listID *uint) WatchlistStats {
	var items []models.WatchlistItem
	itemQ := db.Where("guild_id = ?", guildID)
	if listID != nil {
		itemQ = itemQ.Where("list_id = ?", *listID)
	}
	itemQ.Find(&items)

	if len(items) == 0 {
		return WatchlistStats{}
	}

	itemIDs := make([]uint, 0, len(items))
	for _, it := range items {
		itemIDs = append(itemIDs, it.ID)
	}

	var ratings []models.WatchlistRating
	db.Where("watchlist_item_id IN ?", itemIDs).Find(&ratings)

	return AggregateWatchlistStats(items, ratings)
}

func openRatingModal(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, item *models.WatchlistItem) error {
	userID, _ := interactionUser(i)

	existingScore := ""
	existingReview := ""
	var prev models.WatchlistRating
	if err := db.Where("watchlist_item_id = ? AND user_discord_id = ?", item.ID, userID).First(&prev).Error; err == nil {
		existingScore = fmt.Sprintf("%.1f", prev.Score)
		existingReview = prev.Review
	}

	modalTitle := truncate(fmt.Sprintf("Rate: %s", item.Title), 45)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID: fmt.Sprintf("wl_rate_modal_%d", item.ID),
			Title:    modalTitle,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "score",
							Label:       "Score (1.0 – 10.0, decimals allowed)",
							Style:       discordgo.TextInputShort,
							Placeholder: "e.g. 8.5",
							Value:       existingScore,
							Required:    true,
							MinLength:   1,
							MaxLength:   4,
						},
					},
				},
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "review",
							Label:       "Mini-Review (optional)",
							Style:       discordgo.TextInputParagraph,
							Placeholder: "Share your quick thoughts (no major spoilers or use ||spoiler tags||)...",
							Value:       existingReview,
							Required:    false,
							MaxLength:   500,
						},
					},
				},
			},
		},
	})
}

func handleRate(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, _ := interactionUser(i)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Ratings are only available for shared server watchlists.")
		return
	}

	if err := openRatingModal(s, i, db, item); err != nil {
		respondEphemeral(s, i, fmt.Sprintf("Failed opening rating modal: %v", err))
	}
}

func handleRateButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_rate_btn_"), 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Title not found.")
		return nil
	}
	if item.List.IsPersonal {
		respondEphemeral(s, i, "Ratings are only available for shared server watchlists.")
		return nil
	}
	return openRatingModal(s, i, db, &item)
}

func handleRateModalSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_rate_modal_"), 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Title not found.")
		return nil
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	data := i.ModalSubmitData()
	rawScore := ""
	rawReview := ""
	for _, comp := range data.Components {
		row, ok := comp.(*discordgo.ActionsRow)
		if !ok {
			continue
		}
		for _, inner := range row.Components {
			ti, ok := inner.(*discordgo.TextInput)
			if !ok {
				continue
			}
			switch ti.CustomID {
			case "score":
				rawScore = ti.Value
			case "review":
				rawReview = ti.Value
			}
		}
	}

	score, err := ParseAndValidateScore(rawScore)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	userID, username := interactionUser(i)
	res, err := SubmitRating(db, guild, &item.List, &item, userID, username, score, rawReview)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	guildLoc := i18n.GuildLocale(guild)
	actionLabel := i18n.T(guildLoc, "watchlist.rate_action_new")
	if !res.IsNew {
		actionLabel = i18n.T(guildLoc, "watchlist.rate_action_update")
	}

	desc := i18n.T(guildLoc, "watchlist.rate_desc", map[string]any{
		"user":  username,
		"title": item.Title,
		"score": fmt.Sprintf("%.1f", res.Rating.Score),
	})
	if res.Rating.Review != "" {
		desc += fmt.Sprintf("\n> \"%s\"", res.Rating.Review)
	}

	footerParts := []string{
		item.List.Name,
		i18n.T(guildLoc, "watchlist.rate_server_avg", map[string]any{
			"avg":   fmt.Sprintf("%.1f", res.AverageScore),
			"count": res.RatingCount,
		}),
	}
	if res.PointsAwarded > 0 {
		footerParts = append(footerParts, "+"+common.FormatCurrency(guild, res.PointsAwarded))
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("⭐ %s: %s", actionLabel, item.Title),
		Description: desc,
		Color:       ColorPerfectFallOrange,
		Footer: &discordgo.MessageEmbedFooter{
			Text: strings.Join(footerParts, " • "),
		},
	}
	if item.PosterURL != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: item.PosterURL}
	}
	return respondWithEmbed(s, i, embed, nil, false)
}

func formatUserStatName(u UserRatingStat) string {
	if u.Username != "" {
		return u.Username
	}
	return fmt.Sprintf("<@%s>", u.DiscordID)
}

func BuildWatchlistStatsEmbed(scopeTitle string, stats WatchlistStats) *discordgo.MessageEmbed {
	watchedPct := 0
	if stats.TotalTitles > 0 {
		watchedPct = (stats.WatchedTitles * 100) / stats.TotalTitles
	}

	avgStr := "N/A"
	if stats.TotalRatings > 0 {
		avgStr = fmt.Sprintf("⭐ %.1f / 10", stats.OverallAvgRating)
	}

	fields := []*discordgo.MessageEmbedField{
		{Name: "Titles", Value: fmt.Sprintf("**%d** (%d watched • %d%%)", stats.TotalTitles, stats.WatchedTitles, watchedPct), Inline: true},
		{Name: "Ratings Submitted", Value: fmt.Sprintf("**%d**", stats.TotalRatings), Inline: true},
		{Name: "Average Score", Value: avgStr, Inline: true},
	}

	if len(stats.TopRatedTitles) > 0 {
		var lines []string
		for idx, t := range stats.TopRatedTitles {
			year := ""
			if t.ReleaseYear > 0 {
				year = fmt.Sprintf(" (%d)", t.ReleaseYear)
			}
			lines = append(lines, fmt.Sprintf("**%d.** %s%s — ⭐ **%.1f** (%d)", idx+1, t.Title, year, t.AvgScore, t.Count))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "🏆 Highest Rated Titles",
			Value:  strings.Join(lines, "\n"),
			Inline: false,
		})
	}

	if len(stats.BestCurators) > 0 {
		var lines []string
		for idx, c := range stats.BestCurators {
			lines = append(lines, fmt.Sprintf("**%d.** %s — ⭐ **%.1f** avg (%d ratings)", idx+1, formatUserStatName(c), c.AvgScore, c.Count))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "🎬 Best Curators (Pick Avg)",
			Value:  strings.Join(lines, "\n"),
			Inline: true,
		})
	}

	if len(stats.HarshestCritics) > 0 {
		var lines []string
		for idx, c := range stats.HarshestCritics {
			lines = append(lines, fmt.Sprintf("**%d.** %s — **%.1f** avg (%d rated)", idx+1, formatUserStatName(c), c.AvgScore, c.Count))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "🧐 Harshest Critics",
			Value:  strings.Join(lines, "\n"),
			Inline: true,
		})
	}

	if len(stats.MostActiveRaters) > 0 {
		var lines []string
		for idx, c := range stats.MostActiveRaters {
			lines = append(lines, fmt.Sprintf("**%d.** %s — **%d** ratings (avg %.1f)", idx+1, formatUserStatName(c), c.Count, c.AvgScore))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "📝 Most Active Raters",
			Value:  strings.Join(lines, "\n"),
			Inline: false,
		})
	}

	desc := ""
	if stats.TotalRatings == 0 {
		desc = "No ratings submitted yet! Use `/watchlist rate` or click **⭐ Rate** on any title to start building your leaderboard."
	}

	return &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📊 Watchlist Stats — %s", scopeTitle),
		Description: desc,
		Color:       ColorPerfectFallNavy,
		Fields:      fields,
	}
}

func handleStats(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	listArg := getStringOpt(m, "list")

	var listID *uint
	scopeTitle := guild.GuildName
	if listArg != "" {
		userID, _ := interactionUser(i)
		list, err := ResolveTargetList(db, guild, userID, listArg)
		if err != nil {
			respondEphemeral(s, i, err.Error())
			return
		}
		if list.IsPersonal {
			respondEphemeral(s, i, "Stats leaderboards are only available for shared server watchlists.")
			return
		}
		idCopy := list.ID
		listID = &idCopy
		scopeTitle = list.Name
	}

	stats := ComputeWatchlistStats(db, guild.GuildID, listID)
	embed := BuildWatchlistStatsEmbed(scopeTitle, stats)
	_ = respondWithEmbed(s, i, embed, nil, false)
}
