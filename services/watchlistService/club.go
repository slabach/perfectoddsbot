package watchlistService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MilestoneReviewDTO struct {
	UserDiscordID string  `json:"userDiscordId"`
	Username      string  `json:"username"`
	Rating        float64 `json:"rating"`
	Review        string  `json:"review"`
}

type MilestoneDTO struct {
	models.WatchlistMilestone
	CompletionCount int                  `json:"completionCount"`
	CompletedByMe   bool                 `json:"completedByMe"`
	MyRating        *float64             `json:"myRating,omitempty"`
	MyReview        string               `json:"myReview,omitempty"`
	ServerRating    float64              `json:"serverRating"`
	RatingCount     int                  `json:"ratingCount"`
	RecentReviews   []MilestoneReviewDTO `json:"recentReviews"`
}

type EpisodeArcPoint struct {
	Label          string   `json:"label"`
	SeasonNumber   int      `json:"seasonNumber"`
	EpisodeNumber  int      `json:"episodeNumber"`
	ServerAvg      *float64 `json:"serverAvg,omitempty"`
	ExternalRating *float64 `json:"externalRating,omitempty"`
}

type ItemClubState struct {
	Item          *models.WatchlistItem            `json:"item"`
	Milestones    []MilestoneDTO                   `json:"milestones"`
	EpisodeArc    []EpisodeArcPoint                `json:"episodeArc"`
	ReadingRace   []models.WatchlistReadingProgress `json:"readingRace"`
	MyReading     *models.WatchlistReadingProgress `json:"myReading,omitempty"`
	Metadata      map[string]interface{}           `json:"metadata"`
	DroppedCount  int                              `json:"droppedCount"`
	UpcomingCount int                              `json:"upcomingCount"`
}

func formatEpisodeCode(season, episode int) string {
	if season <= 0 && episode <= 0 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

func formatBatchThreadTitle(item *models.WatchlistItem, dropped []models.WatchlistMilestone) string {
	title := "Watchlist Discussion"
	if item != nil && strings.TrimSpace(item.Title) != "" {
		title = strings.TrimSpace(item.Title)
	}
	if len(dropped) == 0 {
		return truncate(title, 100)
	}
	first := dropped[0]
	if first.Kind == models.MilestoneKindEpisode {
		if len(dropped) == 1 {
			return truncate(fmt.Sprintf("%s %s -- %s", title, formatEpisodeCode(first.SeasonNumber, first.EpisodeNumber), first.Title), 100)
		}
		last := dropped[len(dropped)-1]
		if first.SeasonNumber == last.SeasonNumber {
			return truncate(fmt.Sprintf("%s S%02dE%02d-E%02d", title, first.SeasonNumber, first.EpisodeNumber, last.EpisodeNumber), 100)
		}
		return truncate(fmt.Sprintf("%s %s-%s", title, formatEpisodeCode(first.SeasonNumber, first.EpisodeNumber), formatEpisodeCode(last.SeasonNumber, last.EpisodeNumber)), 100)
	}
	if len(dropped) == 1 {
		return truncate(fmt.Sprintf("%s -- %s", title, first.Title), 100)
	}
	last := dropped[len(dropped)-1]
	return truncate(fmt.Sprintf("%s -- %s to %s", title, first.Title, last.Title), 100)
}

// SyncTVSeasonMilestones lazy-loads TMDB episodes for a TV season and upserts WatchlistMilestone rows.
func SyncTVSeasonMilestones(db *gorm.DB, item *models.WatchlistItem, seasonNumber int, language string) ([]models.WatchlistMilestone, error) {
	if db == nil || item == nil {
		return nil, errors.New("db and item are required")
	}
	if item.MediaType != models.MediaTypeTV {
		return nil, errors.New("season episode sync is only available for TV shows")
	}
	if !strings.EqualFold(item.ExternalSource, extService.MediaSourceTMDB) || strings.TrimSpace(item.ExternalID) == "" {
		return nil, errors.New("this TV show does not have a TMDB ID")
	}
	if seasonNumber < 0 {
		seasonNumber = 1
	}

	season, err := extService.DefaultTMDBClient().GetTVSeasonDetails(item.ExternalID, seasonNumber, language)
	if err != nil {
		return nil, err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		for _, ep := range season.Episodes {
			var existing models.WatchlistMilestone
			qErr := tx.Where(
				"watchlist_item_id = ? AND kind = ? AND season_number = ? AND episode_number = ?",
				item.ID, models.MilestoneKindEpisode, ep.SeasonNumber, ep.EpisodeNumber,
			).First(&existing).Error
			sortOrder := ep.SeasonNumber*1000 + ep.EpisodeNumber
			title := strings.TrimSpace(ep.Title)
			if title == "" {
				title = fmt.Sprintf("Episode %d", ep.EpisodeNumber)
			}
			if errors.Is(qErr, gorm.ErrRecordNotFound) {
				row := models.WatchlistMilestone{
					WatchlistItemID: item.ID,
					GuildID:         item.GuildID,
					Kind:            models.MilestoneKindEpisode,
					SortOrder:       sortOrder,
					SeasonNumber:    ep.SeasonNumber,
					EpisodeNumber:   ep.EpisodeNumber,
					Title:           truncate(title, 255),
					Overview:        ep.Overview,
					StillURL:        ep.StillURL,
					AirDate:         ep.AirDate,
					RuntimeMinutes:  ep.RuntimeMinutes,
					ExternalRating:  ep.ExternalRating,
				}
				if cErr := tx.Create(&row).Error; cErr != nil {
					return cErr
				}
			} else if qErr == nil {
				updates := map[string]interface{}{
					"sort_order":      sortOrder,
					"title":           truncate(title, 255),
					"overview":        ep.Overview,
					"still_url":       ep.StillURL,
					"air_date":        ep.AirDate,
					"runtime_minutes": ep.RuntimeMinutes,
					"external_rating": ep.ExternalRating,
				}
				if uErr := tx.Model(&existing).Updates(updates).Error; uErr != nil {
					return uErr
				}
			} else {
				return qErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var all []models.WatchlistMilestone
	db.Where("watchlist_item_id = ?", item.ID).Order("sort_order ASC, id ASC").Find(&all)
	return all, nil
}

// AutoSplitBookCheckpoints generates or replaces un-dropped reading checkpoints for a Book Club pick.
func AutoSplitBookCheckpoints(
	db *gorm.DB,
	item *models.WatchlistItem,
	numParts int,
	unit string,
	totalOverride int,
	customLabels []string,
) ([]models.WatchlistMilestone, error) {
	if db == nil || item == nil {
		return nil, errors.New("db and item are required")
	}
	if item.MediaType != models.MediaTypeBook {
		return nil, errors.New("reading checkpoints are only available for books")
	}

	meta := item.MetadataMap()
	totalCount := totalOverride
	if totalCount <= 0 {
		if strings.EqualFold(unit, "chapter") {
			totalCount = metadataInt(meta["chapterCount"])
		} else {
			totalCount = metadataInt(meta["pageCount"])
		}
	}

	var rows []models.WatchlistMilestone
	if len(customLabels) > 0 {
		for idx, raw := range customLabels {
			lbl := strings.TrimSpace(raw)
			if lbl == "" {
				continue
			}
			rows = append(rows, models.WatchlistMilestone{
				WatchlistItemID: item.ID,
				GuildID:         item.GuildID,
				Kind:            models.MilestoneKindReadingCheckpoint,
				Title:           truncate(lbl, 255),
				ChapterRange:    truncate(lbl, 64),
				SortOrder:       idx + 1,
			})
		}
	} else {
		if numParts < 1 {
			numParts = 4
		}
		if numParts > 52 {
			numParts = 52
		}
		if totalCount > 0 && numParts > totalCount {
			numParts = totalCount
		}
		for i := 0; i < numParts; i++ {
			ms := models.WatchlistMilestone{
				WatchlistItemID: item.ID,
				GuildID:         item.GuildID,
				Kind:            models.MilestoneKindReadingCheckpoint,
				SortOrder:       i + 1,
			}
			if totalCount > 0 {
				start := (i * totalCount / numParts) + 1
				if start > totalCount {
					start = totalCount
				}
				end := ((i + 1) * totalCount) / numParts
				if end < start {
					end = start
				}
				if strings.EqualFold(unit, "chapter") {
					ms.Title = fmt.Sprintf("Week %d: Ch. %d–%d", i+1, start, end)
					ms.ChapterRange = fmt.Sprintf("Ch. %d–%d", start, end)
				} else {
					ms.PageStart = start
					ms.PageEnd = end
					ms.Title = fmt.Sprintf("Week %d: p. %d–%d", i+1, start, end)
					ms.ChapterRange = fmt.Sprintf("p. %d–%d", start, end)
				}
			} else {
				pctStart := (i * 100) / numParts
				pctEnd := ((i + 1) * 100) / numParts
				ms.Title = fmt.Sprintf("Part %d (%d%%–%d%%)", i+1, pctStart, pctEnd)
				ms.ChapterRange = fmt.Sprintf("%d%%–%d%%", pctStart, pctEnd)
			}
			rows = append(rows, ms)
		}
	}

	if len(rows) == 0 {
		return nil, errors.New("at least one checkpoint is required")
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedItem models.WatchlistItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", item.ID).First(&lockedItem).Error; err != nil {
			return err
		}
		var maxSort int
		var existingDropped []models.WatchlistMilestone
		tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("watchlist_item_id = ? AND dropped_at IS NOT NULL", item.ID).
			Order("sort_order ASC").Find(&existingDropped)
		for _, d := range existingDropped {
			if d.SortOrder > maxSort {
				maxSort = d.SortOrder
			}
		}
		if delErr := tx.Where("watchlist_item_id = ? AND dropped_at IS NULL", item.ID).
			Delete(&models.WatchlistMilestone{}).Error; delErr != nil {
			return delErr
		}
		for idx := range rows {
			rows[idx].SortOrder = maxSort + idx + 1
			if cErr := tx.Create(&rows[idx]).Error; cErr != nil {
				return cErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var all []models.WatchlistMilestone
	db.Where("watchlist_item_id = ?", item.ID).Order("sort_order ASC, id ASC").Find(&all)
	return all, nil
}

// AdvanceClubMilestone drops the next batch (count or ClubItemsPerDrop) of episodes or reading checkpoints.
func AdvanceClubMilestone(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	list *models.WatchlistList,
	item *models.WatchlistItem,
	count int,
	actorID string,
	actorName string,
	isScheduled bool,
) ([]models.WatchlistMilestone, error) {
	if db == nil || item == nil {
		return nil, errors.New("db and item are required")
	}
	batch := count
	if batch <= 0 {
		batch = item.ClubItemsPerDrop
	}
	if batch <= 0 {
		batch = 1
	}
	if batch > 10 {
		batch = 10
	}

	now := time.Now().UTC()
	var dropped []models.WatchlistMilestone
	var nextDropAt *time.Time

	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedItem models.WatchlistItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", item.ID).First(&lockedItem).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("watchlist_item_id = ? AND dropped_at IS NULL", item.ID).
			Order("sort_order ASC, id ASC").
			Limit(batch).
			Find(&dropped).Error; err != nil {
			return err
		}
		if len(dropped) == 0 {
			return errors.New("no remaining upcoming episodes or checkpoints to drop")
		}
		ids := make([]uint, 0, len(dropped))
		for idx := range dropped {
			ids = append(ids, dropped[idx].ID)
			dropped[idx].DroppedAt = &now
		}
		if err := tx.Model(&models.WatchlistMilestone{}).
			Where("id IN ?", ids).
			Update("dropped_at", &now).Error; err != nil {
			return err
		}

		if item.ClubScheduleType == models.ScheduleTypeWeekly {
			computed, cErr := ComputeNextSpinAt(models.ScheduleTypeWeekly, item.ClubScheduleDay, item.ClubScheduleHour, item.ClubScheduleTimezone, now)
			if cErr == nil {
				nextDropAt = computed
				item.ClubNextDropAt = nextDropAt
				_ = tx.Model(&models.WatchlistItem{}).
					Where("id = ?", item.ID).
					Update("club_next_drop_at", nextDropAt).Error
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if item.GuildID != "" {
		action := "club_drop"
		if isScheduled {
			action = "scheduled_club_drop"
		}
		summary := dropped[0].Title
		if len(dropped) > 1 {
			summary = fmt.Sprintf("%s (+%d more)", dropped[0].Title, len(dropped)-1)
		}
		LogActivity(db, item.GuildID, &item.ListID, actorID, actorName, models.ActivityCategoryWatchlist, action, item.Title, summary)
	}

	// Post combined Discord embed + optional grouped spoiler thread
	if s != nil && list != nil && !list.IsPersonal {
		channelID := list.ChannelID
		if channelID == "" && guild != nil {
			channelID = guild.WatchlistChannelID
			if channelID == "" {
				channelID = guild.BetChannelID
			}
		}
		if channelID != "" {
			guildLoc := i18n.GuildLocale(guild)
			embed := buildClubBatchEmbedForLocale(item, dropped, isScheduled, guildLoc)
			components := buildClubBatchComponentsForLocale(dropped, guildLoc)
			msg, sendErr := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
				Embeds:     []*discordgo.MessageEmbed{embed},
				Components: components,
			})
			if sendErr == nil && msg != nil {
				var threadID string
				if list.AutoCreateThread {
					threadName := formatBatchThreadTitle(item, dropped)
					starter := []string{fmt.Sprintf("💬 **Discussion: %s**", threadName)}
					if list.ThreadSpoiler {
						starter = []string{fmt.Sprintf("🤫 **Spoiler Discussion: %s** — spoilers welcome for this week's drop!", threadName)}
					}
					threadID, _, _ = createDiscussionThreadWithSpoiler(s, channelID, msg.ID, threadName, list.ThreadSpoiler, starter)
				}
				ids := make([]uint, 0, len(dropped))
				for idx := range dropped {
					ids = append(ids, dropped[idx].ID)
					dropped[idx].MessageID = msg.ID
					dropped[idx].ThreadID = threadID
				}
				_ = db.Model(&models.WatchlistMilestone{}).
					Where("id IN ?", ids).
					Updates(map[string]interface{}{
						"message_id": msg.ID,
						"thread_id":  threadID,
					}).Error
			}
		}
	}

	return dropped, nil
}

func buildClubBatchEmbed(item *models.WatchlistItem, dropped []models.WatchlistMilestone, isScheduled bool) *discordgo.MessageEmbed {
	return buildClubBatchEmbedForLocale(item, dropped, isScheduled, models.DefaultGuildLanguage)
}

func buildClubBatchEmbedForLocale(item *models.WatchlistItem, dropped []models.WatchlistMilestone, isScheduled bool, locale string) *discordgo.MessageEmbed {
	first := dropped[0]
	isBook := item.MediaType == models.MediaTypeBook
	prefix := "📺"
	if isBook {
		prefix = "📖"
	}

	title := ""
	if len(dropped) == 1 {
		if first.Kind == models.MilestoneKindEpisode {
			title = fmt.Sprintf("%s %s — %s: %s", prefix, item.Title, formatEpisodeCode(first.SeasonNumber, first.EpisodeNumber), first.Title)
		} else {
			title = fmt.Sprintf("%s %s — %s", prefix, item.Title, first.Title)
		}
	} else {
		if first.Kind == models.MilestoneKindEpisode {
			last := dropped[len(dropped)-1]
			codeRange := fmt.Sprintf("%s–%s", formatEpisodeCode(first.SeasonNumber, first.EpisodeNumber), formatEpisodeCode(last.SeasonNumber, last.EpisodeNumber))
			if first.SeasonNumber == last.SeasonNumber {
				codeRange = fmt.Sprintf("S%02dE%02d–E%02d", first.SeasonNumber, first.EpisodeNumber, last.EpisodeNumber)
			}
			title = fmt.Sprintf("%s %s — %s (%d Episodes)", prefix, item.Title, codeRange, len(dropped))
		} else {
			title = fmt.Sprintf("%s %s — %d Checkpoints Dropped", prefix, item.Title, len(dropped))
		}
	}

	var descLines []string
	if len(dropped) == 1 {
		if strings.TrimSpace(first.Overview) != "" {
			descLines = append(descLines, truncate(first.Overview, 500))
		}
		var metaParts []string
		if first.RuntimeMinutes > 0 {
			metaParts = append(metaParts, fmt.Sprintf("%d min", first.RuntimeMinutes))
		}
		if first.AirDate != "" {
			metaParts = append(metaParts, "Aired "+first.AirDate)
		}
		if first.ChapterRange != "" {
			metaParts = append(metaParts, first.ChapterRange)
		}
		if len(metaParts) > 0 {
			descLines = append(descLines, strings.Join(metaParts, " • "))
		}
	} else {
		for _, m := range dropped {
			label := m.Title
			if m.Kind == models.MilestoneKindEpisode {
				label = fmt.Sprintf("**%s** %s", formatEpisodeCode(m.SeasonNumber, m.EpisodeNumber), m.Title)
			}
			var extra string
			if m.RuntimeMinutes > 0 {
				extra = fmt.Sprintf(" *(%dm)*", m.RuntimeMinutes)
			} else if m.ChapterRange != "" {
				extra = fmt.Sprintf(" *(%s)*", m.ChapterRange)
			}
			descLines = append(descLines, "• "+label+extra)
		}
	}

	footerText := i18n.T(locale, "watchlist.club_footer")
	if isScheduled {
		footerText = i18n.T(locale, "watchlist.club_footer_scheduled")
	}

	embed := &discordgo.MessageEmbed{
		Title:       truncate(title, 250),
		Description: strings.Join(descLines, "\n"),
		Color:       ColorPerfectFallOrange,
		Footer:      &discordgo.MessageEmbedFooter{Text: footerText},
	}
	if first.StillURL != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: first.StillURL}
	} else if item.PosterURL != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: item.PosterURL}
	}
	return embed
}

func buildClubBatchComponents(dropped []models.WatchlistMilestone) []discordgo.MessageComponent {
	return buildClubBatchComponentsForLocale(dropped, models.DefaultGuildLanguage)
}

func buildClubBatchComponentsForLocale(dropped []models.WatchlistMilestone, locale string) []discordgo.MessageComponent {
	var rows []discordgo.MessageComponent
	var current []discordgo.MessageComponent
	for idx, m := range dropped {
		if idx >= 10 {
			break // Discord max 5 rows; reserve clean 2 rows max for batch buttons
		}
		label := i18n.T(locale, "watchlist.club_btn_complete")
		if len(dropped) > 1 {
			if m.Kind == models.MilestoneKindEpisode {
				label = formatEpisodeCode(m.SeasonNumber, m.EpisodeNumber)
			} else {
				label = truncate(m.Title, 32)
			}
		} else if m.Kind == models.MilestoneKindEpisode {
			label = i18n.T(locale, "watchlist.club_btn_watched")
		} else {
			label = i18n.T(locale, "watchlist.club_btn_read")
		}
		current = append(current, discordgo.Button{
			Label:    label,
			Style:    discordgo.SuccessButton,
			CustomID: fmt.Sprintf("wl_ms_done_%d", m.ID),
			Emoji:    &discordgo.ComponentEmoji{Name: "✅"},
		})
		if len(current) == 5 {
			rows = append(rows, discordgo.ActionsRow{Components: current})
			current = nil
		}
	}
	if len(current) > 0 {
		rows = append(rows, discordgo.ActionsRow{Components: current})
	}
	return rows
}

func ToggleMilestoneProgress(
	db *gorm.DB,
	guild *models.Guild,
	milestoneID uint,
	userID string,
	username string,
	completed bool,
	rating *float64,
	review string,
) (*models.WatchlistMilestoneProgress, float64, error) {
	if db == nil || milestoneID == 0 || strings.TrimSpace(userID) == "" {
		return nil, 0, errors.New("milestone, db, and user are required")
	}

	var ms models.WatchlistMilestone
	if err := db.First(&ms, milestoneID).Error; err != nil {
		return nil, 0, errors.New("episode or checkpoint not found")
	}
	if guild != nil && ms.GuildID != "" && ms.GuildID != guild.GuildID {
		return nil, 0, errors.New("episode or checkpoint not found")
	}

	if rating != nil {
		clamped := math.Round(*rating*10) / 10
		if clamped < 1 || clamped > 10 {
			return nil, 0, errors.New("rating must be between 1.0 and 10.0")
		}
		rating = &clamped
	}

	var prog models.WatchlistMilestoneProgress
	var pointsAwarded float64
	var firstCompletion bool
	now := time.Now().UTC()

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ms, milestoneID).Error; err != nil {
			return err
		}
		qErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("milestone_id = ? AND user_discord_id = ?", ms.ID, userID).
			First(&prog).Error
		firstCompletion = false
		if errors.Is(qErr, gorm.ErrRecordNotFound) {
			prog = models.WatchlistMilestoneProgress{
				MilestoneID:     ms.ID,
				WatchlistItemID: ms.WatchlistItemID,
				GuildID:         ms.GuildID,
				UserDiscordID:   userID,
				Username:        username,
				Completed:       completed,
				Rating:          rating,
				Review:          strings.TrimSpace(review),
			}
			if completed {
				prog.CompletedAt = &now
				firstCompletion = true
			}
			if cErr := tx.Create(&prog).Error; cErr != nil {
				return cErr
			}
		} else if qErr != nil {
			return qErr
		} else {
			if username != "" {
				prog.Username = username
			}
			if completed && prog.CompletedAt == nil {
				prog.CompletedAt = &now
				firstCompletion = true
			}
			prog.Completed = completed
			if rating != nil {
				prog.Rating = rating
			}
			if strings.TrimSpace(review) != "" || rating != nil {
				prog.Review = strings.TrimSpace(review)
			}
			if sErr := tx.Save(&prog).Error; sErr != nil {
				return sErr
			}
		}

		if firstCompletion && ms.DroppedAt != nil && guild != nil && guild.WatchlistRewardEpisode > 0 {
			var u models.User
			res := tx.Where(models.User{DiscordID: userID, GuildID: guild.GuildID}).
				Attrs(models.User{Points: guild.StartingPoints}).
				FirstOrCreate(&u)
			if res.Error == nil {
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err == nil {
					if username != "" {
						u.Username = &username
					}
					u.Points += guild.WatchlistRewardEpisode
					if sErr := tx.Save(&u).Error; sErr == nil {
						pointsAwarded = guild.WatchlistRewardEpisode
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	if firstCompletion && ms.DroppedAt != nil && guild != nil {
		economyService.RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventWatchlistMilestone, 1)
	}
	return &prog, pointsAwarded, nil
}

func NormalizeReadingProgress(unit string, currentPage, currentChapter int, pct float64, totalPages, totalChapters int) (string, int, int, float64) {
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		pct = 0
	}
	u := strings.ToLower(strings.TrimSpace(unit))
	switch u {
	case "page", "pages":
		u = "page"
		if currentPage < 0 {
			currentPage = 0
		}
		if totalPages > 0 {
			if currentPage > totalPages {
				currentPage = totalPages
			}
			pct = math.Round((float64(currentPage)/float64(totalPages)*100)*10) / 10
		}
	case "chapter", "chapters":
		u = "chapter"
		if currentChapter < 0 {
			currentChapter = 0
		}
		if totalChapters > 0 {
			if currentChapter > totalChapters {
				currentChapter = totalChapters
			}
			pct = math.Round((float64(currentChapter)/float64(totalChapters)*100)*10) / 10
		}
	default:
		u = "percent"
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		pct = math.Round(pct*10) / 10
		if totalPages > 0 {
			currentPage = int(math.Round((pct / 100.0) * float64(totalPages)))
		}
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return u, currentPage, currentChapter, pct
}

func UpdateReadingProgress(
	db *gorm.DB,
	guild *models.Guild,
	item *models.WatchlistItem,
	userID string,
	username string,
	unit string,
	currentPage int,
	currentChapter int,
	pct float64,
) (*models.WatchlistReadingProgress, error) {
	if db == nil || item == nil || strings.TrimSpace(userID) == "" {
		return nil, errors.New("item, db, and user are required")
	}
	meta := item.MetadataMap()
	totalPages := metadataInt(meta["pageCount"])
	totalChapters := metadataInt(meta["chapterCount"])
	normUnit, normPage, normChapter, normPct := NormalizeReadingProgress(unit, currentPage, currentChapter, pct, totalPages, totalChapters)

	var prog models.WatchlistReadingProgress
	err := db.Where("watchlist_item_id = ? AND user_discord_id = ?", item.ID, userID).First(&prog).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		prog = models.WatchlistReadingProgress{
			WatchlistItemID: item.ID,
			GuildID:         item.GuildID,
			UserDiscordID:   userID,
			Username:        username,
			Unit:            normUnit,
			CurrentPage:     normPage,
			CurrentChapter:  normChapter,
			ProgressPct:     normPct,
		}
		if cErr := db.Create(&prog).Error; cErr != nil {
			return nil, cErr
		}
	} else if err != nil {
		return nil, err
	} else {
		if username != "" {
			prog.Username = username
		}
		prog.Unit = normUnit
		prog.CurrentPage = normPage
		prog.CurrentChapter = normChapter
		prog.ProgressPct = normPct
		if sErr := db.Save(&prog).Error; sErr != nil {
			return nil, sErr
		}
	}

	// Auto-check off dropped page checkpoints covered by currentPage
	if normPage > 0 {
		var cps []models.WatchlistMilestone
		db.Where("watchlist_item_id = ? AND kind = ? AND dropped_at IS NOT NULL AND page_end > 0 AND page_end <= ?",
			item.ID, models.MilestoneKindReadingCheckpoint, normPage).Find(&cps)
		for _, cp := range cps {
			_, _, _ = ToggleMilestoneProgress(db, guild, cp.ID, userID, username, true, nil, "")
		}
	}
	return &prog, nil
}

func UpdateClubSchedule(
	db *gorm.DB,
	item *models.WatchlistItem,
	scheduleType string,
	day int,
	hour int,
	tz string,
	itemsPerDrop int,
) error {
	if db == nil || item == nil {
		return errors.New("db and item are required")
	}
	cleanType := strings.ToLower(strings.TrimSpace(scheduleType))
	if cleanType != models.ScheduleTypeWeekly {
		cleanType = models.ScheduleTypeNone
	}
	if strings.TrimSpace(tz) == "" {
		tz = "America/New_York"
	}
	if itemsPerDrop < 1 {
		itemsPerDrop = 1
	}
	if itemsPerDrop > 10 {
		itemsPerDrop = 10
	}
	nextAt, err := ComputeNextSpinAt(cleanType, day, hour, tz, time.Now().UTC())
	if err != nil {
		return err
	}

	item.ClubScheduleType = cleanType
	item.ClubScheduleDay = day
	item.ClubScheduleHour = hour
	item.ClubScheduleTimezone = tz
	item.ClubItemsPerDrop = itemsPerDrop
	item.ClubNextDropAt = nextAt

	return db.Model(&models.WatchlistItem{}).Where("id = ?", item.ID).Updates(map[string]interface{}{
		"club_schedule_type":     cleanType,
		"club_schedule_day":      day,
		"club_schedule_hour":     hour,
		"club_schedule_timezone": tz,
		"club_items_per_drop":    itemsPerDrop,
		"club_next_drop_at":      nextAt,
	}).Error
}

func GetItemClubState(db *gorm.DB, item *models.WatchlistItem, currentUserID string) (*ItemClubState, error) {
	if db == nil || item == nil {
		return nil, errors.New("db and item are required")
	}
	var milestones []models.WatchlistMilestone
	if err := db.Where("watchlist_item_id = ?", item.ID).Order("sort_order ASC, id ASC").Find(&milestones).Error; err != nil {
		return nil, err
	}

	var progresses []models.WatchlistMilestoneProgress
	if len(milestones) > 0 {
		db.Where("watchlist_item_id = ?", item.ID).Order("updated_at DESC").Find(&progresses)
	}
	byMilestone := make(map[uint][]models.WatchlistMilestoneProgress)
	for _, p := range progresses {
		byMilestone[p.MilestoneID] = append(byMilestone[p.MilestoneID], p)
	}

	msDTOs := make([]MilestoneDTO, 0, len(milestones))
	arc := make([]EpisodeArcPoint, 0)
	droppedCount := 0
	upcomingCount := 0

	for _, m := range milestones {
		if m.DroppedAt != nil {
			droppedCount++
		} else {
			upcomingCount++
		}
		plist := byMilestone[m.ID]
		completedCnt := 0
		completedByMe := false
		var myRating *float64
		myReview := ""
		ratingSum := 0.0
		ratingCnt := 0
		var reviews []MilestoneReviewDTO

		for _, p := range plist {
			if p.Completed {
				completedCnt++
			}
			if currentUserID != "" && p.UserDiscordID == currentUserID {
				completedByMe = p.Completed
				myRating = p.Rating
				myReview = p.Review
			}
			if p.Rating != nil && *p.Rating > 0 {
				ratingSum += *p.Rating
				ratingCnt++
				if len(reviews) < 5 {
					reviews = append(reviews, MilestoneReviewDTO{
						UserDiscordID: p.UserDiscordID,
						Username:      p.Username,
						Rating:        *p.Rating,
						Review:        p.Review,
					})
				}
			}
		}

		srvAvg := 0.0
		if ratingCnt > 0 {
			srvAvg = math.Round((ratingSum/float64(ratingCnt))*10) / 10
		}

		msDTOs = append(msDTOs, MilestoneDTO{
			WatchlistMilestone: m,
			CompletionCount:    completedCnt,
			CompletedByMe:      completedByMe,
			MyRating:           myRating,
			MyReview:           myReview,
			ServerRating:       srvAvg,
			RatingCount:        ratingCnt,
			RecentReviews:      reviews,
		})

		if m.Kind == models.MilestoneKindEpisode && (ratingCnt > 0 || m.ExternalRating > 0) {
			pt := EpisodeArcPoint{
				Label:         formatEpisodeCode(m.SeasonNumber, m.EpisodeNumber),
				SeasonNumber:  m.SeasonNumber,
				EpisodeNumber: m.EpisodeNumber,
			}
			if ratingCnt > 0 {
				v := srvAvg
				pt.ServerAvg = &v
			}
			if m.ExternalRating > 0 {
				extV := math.Round(m.ExternalRating*10) / 10
				pt.ExternalRating = &extV
			}
			arc = append(arc, pt)
		}
	}

	var readingRace []models.WatchlistReadingProgress
	var myReading *models.WatchlistReadingProgress
	if item.MediaType == models.MediaTypeBook {
		db.Where("watchlist_item_id = ?", item.ID).Order("progress_pct DESC, updated_at DESC").Find(&readingRace)
		for idx := range readingRace {
			if currentUserID != "" && readingRace[idx].UserDiscordID == currentUserID {
				r := readingRace[idx]
				myReading = &r
				break
			}
		}
	}

	return &ItemClubState{
		Item:          item,
		Milestones:    msDTOs,
		EpisodeArc:    arc,
		ReadingRace:   readingRace,
		MyReading:     myReading,
		Metadata:      item.MetadataMap(),
		DroppedCount:  droppedCount,
		UpcomingCount: upcomingCount,
	}, nil
}

// CheckWatchlistMilestones runs every minute to execute due weekly episode / checkpoint drops.
func CheckWatchlistMilestones(s *discordgo.Session, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	var dueItems []models.WatchlistItem
	if err := db.Where(
		"status = ? AND club_schedule_type = ? AND club_next_drop_at IS NOT NULL AND club_next_drop_at <= ?",
		models.WatchlistStatusWatching, models.ScheduleTypeWeekly, now,
	).Find(&dueItems).Error; err != nil {
		return err
	}

	for idx := range dueItems {
		it := &dueItems[idx]
		var list models.WatchlistList
		if err := db.First(&list, it.ListID).Error; err != nil {
			continue
		}
		var guild models.Guild
		if it.GuildID != "" {
			_ = db.Where("guild_id = ?", it.GuildID).First(&guild).Error
		}
		if _, err := AdvanceClubMilestone(s, db, &guild, &list, it, it.ClubItemsPerDrop, "scheduler", "Weekly Schedule", true); err != nil {
			log.Printf("Scheduled club drop failed for item %d (%q): %v", it.ID, it.Title, err)
			// Clear schedule if no milestones left so we don't log every minute forever
			if strings.Contains(err.Error(), "no remaining") {
				_ = db.Model(&models.WatchlistItem{}).Where("id = ?", it.ID).Update("club_next_drop_at", nil).Error
			}
		}
	}
	return nil
}

func handleMilestoneCompleteButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	idStr := strings.TrimPrefix(customID, "wl_ms_done_")
	msID, err := strconv.ParseUint(idStr, 10, 64)
	guild, gErr := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if gErr != nil {
		return gErr
	}
	loc := i18n.InteractionLocale(i, guild)
	if err != nil || msID == 0 {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.ms_invalid_id"))
		return nil
	}
	userID, username := interactionUser(i)

	var ms models.WatchlistMilestone
	if err := db.Where("id = ? AND guild_id = ?", msID, guild.GuildID).First(&ms).Error; err != nil {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.ms_not_found"))
		return nil
	}
	_, pts, err := ToggleMilestoneProgress(db, guild, uint(msID), userID, username, true, nil, "")
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", err))
		return nil
	}
	msg := i18n.T(loc, "watchlist.ms_completed", map[string]any{"title": ms.Title})
	if pts > 0 {
		msg += " (+" + common.FormatCurrency(guild, pts) + ")"
	}
	respondEphemeral(s, i, msg)
	return nil
}

func handleReadingProgress(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)
	loc := i18n.InteractionLocale(i, guild)

	_, item, err := resolveListAndItem(db, guild, userID, "", getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if item.MediaType != models.MediaTypeBook {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.progress_not_book", map[string]any{"title": item.Title}))
		return
	}

	pageVal, hasPage := getIntOpt(m, "page")
	chapVal, hasChap := getIntOpt(m, "chapter")
	pctVal, hasPct := getIntOpt(m, "percent")

	unit := "percent"
	var p, ch int
	var pct float64
	if hasPage {
		unit = "page"
		p = pageVal
	} else if hasChap {
		unit = "chapter"
		ch = chapVal
	} else if hasPct {
		unit = "percent"
		pct = float64(pctVal)
	} else {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.progress_need_arg"))
		return
	}

	prog, uErr := UpdateReadingProgress(db, guild, item, userID, username, unit, p, ch, pct)
	if uErr != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", uErr))
		return
	}
	respondEphemeral(s, i, i18n.T(loc, "watchlist.progress_saved", map[string]any{
		"title":   item.Title,
		"pct":     fmt.Sprintf("%.1f", prog.ProgressPct),
		"page":    prog.CurrentPage,
		"chapter": prog.CurrentChapter,
	}))
}

func metadataInt(v interface{}) int {
	switch val := v.(type) {
	case int:
		return val
	case int64:
		return int(val)
	case float64:
		return int(val)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(val))
		return n
	}
	return 0
}
