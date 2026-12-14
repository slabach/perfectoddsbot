package watchlistService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/extService"
	"strings"

	"github.com/bwmarrin/discordgo"
)

const (
	ColorPerfectFallOrange = 0xff7346
	ColorPerfectFallNavy   = 0x324372
	ColorPerfectFallWin    = 0x15803d
)

func formatRuntime(minutes int, mediaType string) string {
	if minutes <= 0 {
		return "N/A"
	}
	if mediaType == models.MediaTypeTV {
		return fmt.Sprintf("%dm / ep", minutes)
	}
	h := minutes / 60
	m := minutes % 60
	if h > 0 && m > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	if h > 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dm", m)
}

func formatStatusBadge(status string) string {
	switch status {
	case models.WatchlistStatusWatching:
		return "🍿 Now Watching"
	case models.WatchlistStatusWatched:
		return "✅ Watched"
	default:
		return "🎞️ Unwatched"
	}
}

func formatProvidersField(providers map[string][]string, region string) string {
	if len(providers) == 0 {
		return ""
	}
	var lines []string
	if v := providers["flatrate"]; len(v) > 0 {
		lines = append(lines, fmt.Sprintf("**Stream:** %s", strings.Join(v, ", ")))
	}
	if v := providers["free"]; len(v) > 0 {
		lines = append(lines, fmt.Sprintf("**Free:** %s", strings.Join(v, ", ")))
	}
	if v := providers["ads"]; len(v) > 0 {
		lines = append(lines, fmt.Sprintf("**With Ads:** %s", strings.Join(v, ", ")))
	}
	if v := providers["rent"]; len(v) > 0 && len(lines) < 2 {
		lines = append(lines, fmt.Sprintf("**Rent:** %s", strings.Join(v, ", ")))
	}
	if len(lines) == 0 {
		if v := providers["buy"]; len(v) > 0 {
			lines = append(lines, fmt.Sprintf("**Buy:** %s", strings.Join(v, ", ")))
		}
	}
	return strings.Join(lines, "\n")
}

func formatTagsLine(tags []models.WatchlistTag) string {
	if len(tags) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		parts = append(parts, fmt.Sprintf("`%s`", t.Name))
	}
	return strings.Join(parts, " ")
}

func truncate(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) <= maxLen {
		return trimmed
	}
	if maxLen <= 0 {
		return ""
	}
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}

func BuildItemAddedEmbed(list *models.WatchlistList, item *models.WatchlistItem, activeUserCount int64, pointsAwarded float64) *discordgo.MessageEmbed {
	title := item.Title
	if item.ReleaseYear > 0 {
		title = fmt.Sprintf("%s (%d)", item.Title, item.ReleaseYear)
	}

	fields := []*discordgo.MessageEmbedField{
		{
			Name:   "Type",
			Value:  extService.FormatMediaTypeLabel(item.MediaType),
			Inline: true,
		},
		{
			Name:   "Runtime",
			Value:  formatRuntime(item.RuntimeMinutes, item.MediaType),
			Inline: true,
		},
		{
			Name:   fmt.Sprintf("%s Rating", item.ExternalRatingLabel()),
			Value:  formatExternalRating(item.ExternalRating),
			Inline: true,
		},
	}

	if genres := item.GenresSlice(); len(genres) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Genres",
			Value:  strings.Join(genres, ", "),
			Inline: false,
		})
	}

	if prov := formatProvidersField(item.ProvidersMap(), ""); prov != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Where to Watch",
			Value:  truncate(prov, 512),
			Inline: false,
		})
	}

	if tagsStr := formatTagsLine(item.Tags); tagsStr != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Tags",
			Value:  tagsStr,
			Inline: false,
		})
	}

	var links []string
	if item.TrailerURL != "" {
		links = append(links, fmt.Sprintf("[Watch Trailer](%s)", item.TrailerURL))
	}
	if item.IMDbID != "" {
		links = append(links, fmt.Sprintf("[IMDb](https://www.imdb.com/title/%s/)", item.IMDbID))
	}
	if len(links) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Links",
			Value:  strings.Join(links, " • "),
			Inline: false,
		})
	}

	footerParts := []string{list.Name}
	if item.AddedByUsername != "" {
		footerParts = append(footerParts, fmt.Sprintf("Added by %s", item.AddedByUsername))
	}
	if !list.IsPersonal && list.MaxItemsPerUser > 0 {
		footerParts = append(footerParts, fmt.Sprintf("Slots used: %d/%d", activeUserCount, list.MaxItemsPerUser))
	}
	if pointsAwarded > 0 {
		footerParts = append(footerParts, fmt.Sprintf("+%.0f pts", pointsAwarded))
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎬 Added: %s", title),
		Description: truncate(item.Overview, 380),
		Color:       ColorPerfectFallWin,
		Fields:      fields,
		Footer: &discordgo.MessageEmbedFooter{
			Text: strings.Join(footerParts, " • "),
		},
	}
	if item.PosterURL != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: item.PosterURL}
	}
	return embed
}

func BuildItemDetailsEmbed(list *models.WatchlistList, item *models.WatchlistItem, ratings []models.WatchlistRating) *discordgo.MessageEmbed {
	title := item.Title
	if item.ReleaseYear > 0 {
		title = fmt.Sprintf("%s (%d)", item.Title, item.ReleaseYear)
	}

	fields := []*discordgo.MessageEmbedField{
		{
			Name:   "Status",
			Value:  formatStatusBadge(item.Status),
			Inline: true,
		},
		{
			Name:   "Type & Runtime",
			Value:  fmt.Sprintf("%s • %s", extService.FormatMediaTypeLabel(item.MediaType), formatRuntime(item.RuntimeMinutes, item.MediaType)),
			Inline: true,
		},
		{
			Name:   fmt.Sprintf("%s Rating", item.ExternalRatingLabel()),
			Value:  formatExternalRating(item.ExternalRating),
			Inline: true,
		},
	}

	if !list.IsPersonal {
		serverVal := "Not rated yet"
		if len(ratings) > 0 {
			sum := 0.0
			for _, r := range ratings {
				sum += r.Score
			}
			avg := sum / float64(len(ratings))
			serverVal = fmt.Sprintf("⭐ **%.1f / 10** (%d ratings)", avg, len(ratings))
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Server Rating",
			Value:  serverVal,
			Inline: true,
		})
	}

	if genres := item.GenresSlice(); len(genres) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Genres",
			Value:  strings.Join(genres, ", "),
			Inline: false,
		})
	}

	if prov := formatProvidersField(item.ProvidersMap(), ""); prov != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Where to Watch",
			Value:  truncate(prov, 512),
			Inline: false,
		})
	}

	if tagsStr := formatTagsLine(item.Tags); tagsStr != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Tags",
			Value:  tagsStr,
			Inline: false,
		})
	}

	var links []string
	if item.TrailerURL != "" {
		links = append(links, fmt.Sprintf("[Watch Trailer](%s)", item.TrailerURL))
	}
	if item.IMDbID != "" {
		links = append(links, fmt.Sprintf("[IMDb](https://www.imdb.com/title/%s/)", item.IMDbID))
	}
	if len(links) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Links",
			Value:  strings.Join(links, " • "),
			Inline: false,
		})
	}

	if len(ratings) > 0 {
		var reviews []string
		for _, r := range ratings {
			if strings.TrimSpace(r.Review) != "" {
				name := r.Username
				if name == "" {
					name = fmt.Sprintf("<@%s>", r.UserDiscordID)
				}
				reviews = append(reviews, fmt.Sprintf("**%s** (%.1f/10): %s", name, r.Score, truncate(r.Review, 140)))
			}
			if len(reviews) >= 3 {
				break
			}
		}
		if len(reviews) > 0 {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   "Recent Reviews",
				Value:  strings.Join(reviews, "\n"),
				Inline: false,
			})
		}
	}

	footerText := list.Name
	if item.AddedByUsername != "" {
		footerText += fmt.Sprintf(" • Added by %s", item.AddedByUsername)
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: truncate(item.Overview, 600),
		Color:       ColorPerfectFallOrange,
		Fields:      fields,
		Footer: &discordgo.MessageEmbedFooter{
			Text: footerText,
		},
	}
	if item.PosterURL != "" {
		embed.Image = &discordgo.MessageEmbedImage{URL: item.PosterURL}
	}
	return embed
}

func BuildItemActionComponents(list *models.WatchlistList, item *models.WatchlistItem) []discordgo.MessageComponent {
	var buttons []discordgo.MessageComponent

	if item.Status != models.WatchlistStatusWatched {
		buttons = append(buttons, discordgo.Button{
			Label:    "Mark Watched",
			Style:    discordgo.SuccessButton,
			CustomID: fmt.Sprintf("wl_watched_%d", item.ID),
			Emoji:    &discordgo.ComponentEmoji{Name: "✅"},
		})
	}

	if !list.IsPersonal {
		buttons = append(buttons, discordgo.Button{
			Label:    "Rate",
			Style:    discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("wl_rate_btn_%d", item.ID),
			Emoji:    &discordgo.ComponentEmoji{Name: "⭐"},
		})
	}

	if list.IsPersonal {
		buttons = append(buttons, discordgo.Button{
			Label:    "Promote to Server List",
			Style:    discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("wl_promote_%d", item.ID),
			Emoji:    &discordgo.ComponentEmoji{Name: "📤"},
		})
	}

	buttons = append(buttons, discordgo.Button{
		Label:    "Remove",
		Style:    discordgo.DangerButton,
		CustomID: fmt.Sprintf("wl_rm_%d", item.ID),
		Emoji:    &discordgo.ComponentEmoji{Name: "🗑️"},
	})

	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: buttons},
	}
}

type ServerRatingSummary struct {
	Avg   float64
	Count int
}

func itemLinkURL(it models.WatchlistItem) string {
	if strings.TrimSpace(it.IMDbID) != "" {
		return fmt.Sprintf("https://www.imdb.com/title/%s/", strings.TrimSpace(it.IMDbID))
	}
	if strings.EqualFold(it.ExternalSource, "tmdb") && strings.TrimSpace(it.ExternalID) != "" {
		mt := "movie"
		if strings.EqualFold(it.MediaType, models.MediaTypeTV) {
			mt = "tv"
		}
		return fmt.Sprintf("https://www.themoviedb.org/%s/%s", mt, strings.TrimSpace(it.ExternalID))
	}
	return ""
}

func compactStreamSummary(providers map[string][]string) string {
	if len(providers) == 0 {
		return ""
	}
	list := providers["flatrate"]
	if len(list) == 0 {
		list = providers["free"]
	}
	if len(list) == 0 {
		return ""
	}
	if len(list) <= 2 {
		return strings.Join(list, ", ")
	}
	return fmt.Sprintf("%s, %s +%d", list[0], list[1], len(list)-2)
}

func filterCycleLabelAndNext(statusFilter string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(statusFilter)) {
	case models.WatchlistStatusUnwatched:
		return "Unwatched", models.WatchlistStatusWatching
	case models.WatchlistStatusWatching:
		return "Watching", models.WatchlistStatusWatched
	case models.WatchlistStatusWatched:
		return "Watched", "all"
	default:
		return "All", models.WatchlistStatusUnwatched
	}
}

func BuildListViewEmbeds(list *models.WatchlistList, items []models.WatchlistItem, totalCount int64, page int, totalPages int, filterDesc string, serverRatings map[uint]ServerRatingSummary) []*discordgo.MessageEmbed {
	return BuildListViewEmbedsWithOdds(list, items, totalCount, page, totalPages, filterDesc, serverRatings, nil)
}

func BuildListViewEmbedsWithOdds(list *models.WatchlistList, items []models.WatchlistItem, totalCount int64, page int, totalPages int, filterDesc string, serverRatings map[uint]ServerRatingSummary, spinOdds map[uint]ItemSpinOdds) []*discordgo.MessageEmbed {
	headerTitle := fmt.Sprintf("🎬 %s", list.Name)
	if list.IsDefault && !list.IsPersonal {
		headerTitle += " ★"
	}

	footerParts := []string{fmt.Sprintf("Page %d/%d • %d total", page, totalPages, totalCount)}
	if !list.IsPersonal && list.MaxItemsPerUser > 0 {
		footerParts = append(footerParts, fmt.Sprintf("Cap: %d/user", list.MaxItemsPerUser))
	}
	if !list.IsPersonal && list.NextSpinAt != nil {
		footerParts = append(footerParts, fmt.Sprintf("Next spin: %s", list.NextSpinAt.Format("Jan 2 15:04 UTC")))
	}
	footerText := strings.Join(footerParts, " • ")

	if len(items) == 0 {
		desc := "No titles found matching these filters. Add one with `/watchlist add`!"
		if filterDesc != "" {
			desc = fmt.Sprintf("*%s*\n\n%s", filterDesc, desc)
		}
		return []*discordgo.MessageEmbed{
			{
				Title:       headerTitle,
				Description: desc,
				Color:       ColorPerfectFallOrange,
				Footer:      &discordgo.MessageEmbedFooter{Text: footerText},
			},
		}
	}

	startIdx := (page - 1) * ItemsPerPage
	embeds := make([]*discordgo.MessageEmbed, 0, len(items))

	for idx, it := range items {
		statusIcon := "🎞️"
		color := ColorPerfectFallOrange
		if it.Status == models.WatchlistStatusWatching {
			statusIcon = "🍿"
		} else if it.Status == models.WatchlistStatusWatched {
			statusIcon = "✅"
			color = ColorPerfectFallWin
		}

		title := fmt.Sprintf("%s %d. %s", statusIcon, startIdx+idx+1, it.Title)
		if it.ReleaseYear > 0 {
			title += fmt.Sprintf(" (%d)", it.ReleaseYear)
		}

		var line1 []string
		if it.RuntimeMinutes > 0 {
			line1 = append(line1, fmt.Sprintf("`%s`", formatRuntime(it.RuntimeMinutes, it.MediaType)))
		}
		if it.ExternalRating > 0 {
			line1 = append(line1, fmt.Sprintf("⭐ **%.1f** *(%s)*", it.ExternalRating, it.ExternalRatingLabel()))
		}
		if srv, ok := serverRatings[it.ID]; ok && srv.Count > 0 {
			line1 = append(line1, fmt.Sprintf("🏆 Server **%.1f** (%d)", srv.Avg, srv.Count))
		}
		if o, ok := spinOdds[it.ID]; ok && list.SpinRiggingEnabled && it.Status == models.WatchlistStatusUnwatched {
			if o.BoostCount > 0 {
				line1 = append(line1, fmt.Sprintf("⚡ **%.1f%%** *(%.2fx)*", o.OddsPct, o.Weight))
			} else {
				line1 = append(line1, fmt.Sprintf("🎲 **%.1f%%**", o.OddsPct))
			}
		}
		if strings.TrimSpace(it.TrailerURL) != "" {
			line1 = append(line1, fmt.Sprintf("[▶️ Trailer](%s)", strings.TrimSpace(it.TrailerURL)))
		}

		var line2 []string
		if !list.IsPersonal {
			if strings.TrimSpace(it.AddedByDiscordID) != "" {
				line2 = append(line2, fmt.Sprintf("<@%s>", strings.TrimSpace(it.AddedByDiscordID)))
			} else if strings.TrimSpace(it.AddedByUsername) != "" {
				line2 = append(line2, it.AddedByUsername)
			}
		}
		if !it.CreatedAt.IsZero() {
			line2 = append(line2, it.CreatedAt.Format("2 Jan 2006"))
		}
		if tags := formatTagsLine(it.Tags); tags != "" {
			line2 = append(line2, tags)
		} else if genres := it.GenresSlice(); len(genres) > 0 {
			line2 = append(line2, fmt.Sprintf("`%s`", genres[0]))
		}
		if stream := compactStreamSummary(it.ProvidersMap()); stream != "" {
			line2 = append(line2, "📺 "+truncate(stream, 38))
		}

		var descLines []string
		if len(line1) > 0 {
			descLines = append(descLines, strings.Join(line1, " · "))
		}
		if len(line2) > 0 {
			descLines = append(descLines, strings.Join(line2, " · "))
		}

		e := &discordgo.MessageEmbed{
			Title:       truncate(title, 250),
			URL:         itemLinkURL(it),
			Description: strings.Join(descLines, "\n"),
			Color:       color,
		}
		if it.PosterURL != "" {
			e.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: it.PosterURL}
		}
		if idx == 0 {
			authorName := headerTitle
			if filterDesc != "" {
				authorName += " • " + filterDesc
			}
			e.Author = &discordgo.MessageEmbedAuthor{Name: authorName}
		}
		if idx == len(items)-1 {
			e.Footer = &discordgo.MessageEmbedFooter{Text: footerText}
		}
		embeds = append(embeds, e)
	}

	return embeds
}

func BuildListViewComponents(listID uint, statusFilter string, mediaTypeFilter string, tagSlug string, page int, totalPages int) []discordgo.MessageComponent {
	sVal := statusFilter
	if sVal == "" {
		sVal = "all"
	}
	tVal := mediaTypeFilter
	if tVal == "" {
		tVal = "all"
	}
	tagVal := tagSlug
	if tagVal == "" {
		tagVal = "-"
	}

	prevPage := page - 1
	if prevPage < 1 {
		prevPage = 1
	}
	nextPage := page + 1
	if nextPage > totalPages {
		nextPage = totalPages
	}

	filterLabel, nextStatus := filterCycleLabelAndNext(sVal)

	safeTagVal := tagVal
	if len(safeTagVal) > 40 {
		safeTagVal = safeTagVal[:40]
	}

	// Single compact row: pagination + inline status filter toggle
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    "◀ Prev",
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("wl_page_prev_%d_%s_%s_%s_%d", listID, sVal, tVal, safeTagVal, prevPage),
					Disabled: page <= 1,
				},
				discordgo.Button{
					Label:    fmt.Sprintf("Page %d / %d", page, totalPages),
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("wl_page_ind_%d_%d", listID, page),
					Disabled: true,
				},
				discordgo.Button{
					Label:    "Next ▶",
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("wl_page_next_%d_%s_%s_%s_%d", listID, sVal, tVal, safeTagVal, nextPage),
					Disabled: page >= totalPages,
				},
				discordgo.Button{
					Label:    fmt.Sprintf("Filter: %s", filterLabel),
					Style:    discordgo.PrimaryButton,
					CustomID: fmt.Sprintf("wl_fcycle_%d_%s_%s_%s", listID, nextStatus, tVal, safeTagVal),
					Emoji:    &discordgo.ComponentEmoji{Name: "🔀"},
				},
			},
		},
	}
}

func BuildListConfigEmbed(list *models.WatchlistList, heading string) *discordgo.MessageEmbed {
	capText := "Unlimited"
	if list.MaxItemsPerUser > 0 {
		capText = fmt.Sprintf("%d active picks / user", list.MaxItemsPerUser)
	}

	schedText := "Manual only"
	if list.ScheduleType != "" && list.ScheduleType != models.ScheduleTypeNone {
		if list.ScheduleType == models.ScheduleTypeMonthly {
			schedText = fmt.Sprintf("Monthly (Day %d @ %02d:00 %s)", list.ScheduleDay, list.ScheduleHour, list.ScheduleTimezone)
		} else if list.ScheduleType == models.ScheduleTypeWeekly {
			weekdays := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
			dayName := "Sun"
			if list.ScheduleDay >= 0 && list.ScheduleDay < len(weekdays) {
				dayName = weekdays[list.ScheduleDay]
			}
			schedText = fmt.Sprintf("Weekly (%s @ %02d:00 %s)", dayName, list.ScheduleHour, list.ScheduleTimezone)
		}
		if list.NextSpinAt != nil {
			schedText += fmt.Sprintf("\nNext spin: <t:%d:F>", list.NextSpinAt.Unix())
		}
	}

	chanText := "Not set"
	if list.ChannelID != "" {
		chanText = fmt.Sprintf("<#%s>", list.ChannelID)
	}

	bettingText := "Enabled (fair-safe bets only)"
	if !list.BettingEnabled {
		bettingText = "Disabled"
	}

	defaultBadge := "No"
	if list.IsDefault {
		defaultBadge = "Yes ★"
	}

	return &discordgo.MessageEmbed{
		Title: heading,
		Color: ColorPerfectFallNavy,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Name", Value: fmt.Sprintf("**%s** (`%s`)", list.Name, list.Slug), Inline: true},
			{Name: "Default List", Value: defaultBadge, Inline: true},
			{Name: "Allowed Types", Value: list.AllowedMediaTypes, Inline: true},
			{Name: "Per-User Cap", Value: capText, Inline: true},
			{Name: "Betting", Value: bettingText, Inline: true},
			{Name: "Announcement Channel", Value: chanText, Inline: true},
			{Name: "Wheel Spin Schedule", Value: schedText, Inline: false},
		},
	}
}

func BuildGuildSettingsEmbed(guild *models.Guild, lists []models.WatchlistList) *discordgo.MessageEmbed {
	status := "✅ Enabled"
	if !guild.WatchlistExpansion {
		status = "⛔ Disabled"
	}
	chanText := "Not set (uses command channel)"
	if guild.WatchlistChannelID != "" {
		chanText = fmt.Sprintf("<#%s>", guild.WatchlistChannelID)
	}
	region := guild.WatchlistRegion
	if region == "" {
		region = "US"
	}

	listSummary := "*No lists yet — a default `Watchlist` will be created automatically on first add.*"
	if len(lists) > 0 {
		var lines []string
		for _, l := range lists {
			star := ""
			if l.IsDefault {
				star = " ★"
			}
			capStr := "unlimited"
			if l.MaxItemsPerUser > 0 {
				capStr = fmt.Sprintf("cap %d", l.MaxItemsPerUser)
			}
			lines = append(lines, fmt.Sprintf("• **%s**%s — `%s` (%s, spin: `%s`)", l.Name, star, l.AllowedMediaTypes, capStr, l.ScheduleType))
		}
		listSummary = strings.Join(lines, "\n")
	}

	return &discordgo.MessageEmbed{
		Title: "⚙️ Watchlist Server Settings",
		Color: ColorPerfectFallNavy,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Watchlist Module", Value: status, Inline: true},
			{Name: "Streaming Region", Value: region, Inline: true},
			{Name: "Default Channel", Value: chanText, Inline: true},
			{Name: "Fair Participation Rewards", Value: fmt.Sprintf("Add: `+%.0f` • Vote: `+%.0f` • Rate: `+%.0f` pts", guild.WatchlistRewardAdd, guild.WatchlistRewardVote, guild.WatchlistRewardRate), Inline: false},
			{Name: "Server Lists", Value: listSummary, Inline: false},
		},
	}
}

func formatExternalRating(score float64) string {
	if score <= 0 {
		return "N/A"
	}
	return fmt.Sprintf("★ %.1f / 10", score)
}
