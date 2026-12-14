package watchlistService

import (
	"encoding/json"
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type AddItemResult struct {
	Item            *models.WatchlistItem
	ActiveUserCount int64
	PointsAwarded   float64
}

// FindDuplicateOnList checks whether a non-deleted item matching the same external ID, IMDb ID,
// or (title + media type + release year) already exists on the given list.
func FindDuplicateOnList(db *gorm.DB, listID uint, mediaType, externalSource, externalID, imdbID, title string, releaseYear int, excludeItemID uint) (*models.WatchlistItem, error) {
	base := func() *gorm.DB {
		q := db.Where("list_id = ?", listID)
		if excludeItemID > 0 {
			q = q.Where("id <> ?", excludeItemID)
		}
		return q
	}

	var dup models.WatchlistItem

	// 1. Match by external_source + external_id (+ media_type when present)
	if strings.TrimSpace(externalSource) != "" && strings.TrimSpace(externalID) != "" {
		q := base().Where("external_source = ? AND external_id = ?", strings.TrimSpace(externalSource), strings.TrimSpace(externalID))
		if strings.TrimSpace(mediaType) != "" {
			q = q.Where("media_type = ?", strings.ToLower(strings.TrimSpace(mediaType)))
		}
		err := q.First(&dup).Error
		if err == nil {
			return &dup, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	// 2. Match by IMDb ID (catches dupes across TMDB vs imported IMDb sources).
	// Note: GORM maps struct field IMDbID to column `im_db_id`.
	if cleanIMDb := strings.TrimSpace(imdbID); cleanIMDb != "" {
		err := base().Where("LOWER(im_db_id) = LOWER(?)", cleanIMDb).First(&dup).Error
		if err == nil {
			return &dup, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	// 3. Match by title + media_type (and matching year when both sides have a year, so remakes aren't falsely flagged)
	if cleanTitle := strings.TrimSpace(title); cleanTitle != "" {
		q := base().Where("LOWER(title) = LOWER(?)", cleanTitle)
		if strings.TrimSpace(mediaType) != "" {
			q = q.Where("media_type = ?", strings.ToLower(strings.TrimSpace(mediaType)))
		}
		if releaseYear > 0 {
			q = q.Where("release_year = ? OR release_year = 0", releaseYear)
		}
		err := q.First(&dup).Error
		if err == nil {
			return &dup, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	return nil, nil
}

// AddItemToList runs full validation (media type, duplicate check, per-user cap), persists the item & tags,
// logs activity, and grants fair participation points on server lists.
func AddItemToList(db *gorm.DB, guild *models.Guild, list *models.WatchlistList, userID string, username string, details *extService.MediaDetails, rawTags string) (*AddItemResult, error) {
	if details == nil {
		return nil, errors.New("media details are required")
	}
	if !list.AllowsMediaType(details.MediaType) {
		return nil, fmt.Errorf("**%s** only accepts `%s` entries (`%s` is a %s).",
			list.Name, list.AllowedMediaTypes, details.Title, extService.FormatMediaTypeLabel(details.MediaType))
	}

	// Duplicate check (active non-deleted items on this list by TMDB/external ID, IMDb ID, or title+year)
	dup, err := FindDuplicateOnList(db, list.ID, details.MediaType, details.Source, details.ExternalID, details.IMDbID, details.Title, details.ReleaseYear, 0)
	if err != nil {
		return nil, err
	}
	if dup != nil {
		return nil, fmt.Errorf("**%s** is already on **%s** (status: `%s`).", dup.Title, list.Name, dup.Status)
	}

	// Per-user active entry cap (only unwatched queued items count toward the cap!)
	var activeCount int64
	if !list.IsPersonal && list.MaxItemsPerUser > 0 {
		var userItems []models.WatchlistItem
		db.Where("list_id = ? AND added_by_discord_id = ? AND status = ?",
			list.ID, userID, models.WatchlistStatusUnwatched).Order("created_at ASC").Find(&userItems)
		activeCount = int64(len(userItems))
		if int(activeCount) >= list.MaxItemsPerUser {
			usedPass := false
			if guild != nil {
				usedPass = common.ConsumeUserStoreItem(db, guild.GuildID, userID, models.UtilityExtraNominationSlot)
			}
			if !usedPass {
				titles := make([]string, 0, len(userItems))
				for _, it := range userItems {
					titles = append(titles, fmt.Sprintf("• %s", it.Title))
				}
				return nil, fmt.Errorf("you already have **%d/%d** active picks on **%s**:\n%s\nRemove one with `/watchlist remove` or buy an **Extra Nomination Slot** in `/store`.",
					activeCount, list.MaxItemsPerUser, list.Name, strings.Join(titles, "\n"))
			}
		}
	}

	genresBytes, _ := json.Marshal(details.Genres)
	if len(genresBytes) == 0 || string(genresBytes) == "null" {
		genresBytes = []byte("[]")
	}
	providersBytes, _ := json.Marshal(details.Providers)
	if len(providersBytes) == 0 || string(providersBytes) == "null" {
		providersBytes = []byte("{}")
	}
	metadataBytes := []byte("{}")
	if len(details.Metadata) > 0 {
		if mb, mErr := json.Marshal(details.Metadata); mErr == nil {
			metadataBytes = mb
		}
	}

	now := time.Now()
	guildID := ""
	if !list.IsPersonal && guild != nil {
		guildID = guild.GuildID
	}

	item := models.WatchlistItem{
		ListID:               list.ID,
		GuildID:              guildID,
		MediaType:            details.MediaType,
		ExternalSource:       details.Source,
		ExternalID:           details.ExternalID,
		IMDbID:               details.IMDbID,
		Title:                details.Title,
		ReleaseYear:          details.ReleaseYear,
		Overview:             details.Overview,
		PosterURL:            details.PosterURL,
		TrailerURL:           details.TrailerURL,
		RuntimeMinutes:       details.RuntimeMinutes,
		ExternalRating:       details.ExternalRating,
		ExternalRatingSource: details.Source,
		GenresJSON:           string(genresBytes),
		ProvidersJSON:        string(providersBytes),
		MetadataJSON:         string(metadataBytes),
		Status:               models.WatchlistStatusUnwatched,
		AddedByDiscordID:     userID,
		AddedByUsername:      username,
		MetadataUpdatedAt:    &now,
	}

	if err := db.Create(&item).Error; err != nil {
		return nil, err
	}

	if tags := ParseTags(rawTags); len(tags) > 0 {
		tagScope := guildID
		if list.IsPersonal {
			tagScope = "personal:" + userID
		}
		_ = SetItemTags(db, tagScope, &item, tags)
	}

	// Reload tags & list for embed rendering
	db.Preload("Tags").First(&item, item.ID)

	if !list.IsPersonal && guild != nil {
		LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryWatchlist, "add", item.Title,
			fmt.Sprintf("Added %s to %s", extService.FormatMediaTypeLabel(item.MediaType), list.Name))
		economyService.RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventWatchlistAdded, 1)
	}

	pointsAwarded := AwardAddParticipationPoints(db, guild, list, userID, username, item.ExternalSource, item.ExternalID)

	return &AddItemResult{
		Item:            &item,
		ActiveUserCount: activeCount + 1,
		PointsAwarded:   pointsAwarded,
	}, nil
}

func ParseTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool)
	var out []string
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		if len(clean) > 32 {
			clean = clean[:32]
		}
		slug := Slugify(clean)
		if seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, clean)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func SetItemTags(db *gorm.DB, guildID string, item *models.WatchlistItem, tagNames []string) error {
	if item == nil {
		return errors.New("item is required")
	}
	var tags []models.WatchlistTag
	for _, name := range tagNames {
		slug := Slugify(name)
		var tag models.WatchlistTag
		err := db.Where("guild_id = ? AND slug = ?", guildID, slug).First(&tag).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			tag = models.WatchlistTag{
				GuildID: guildID,
				Name:    name,
				Slug:    slug,
			}
			if createErr := db.Create(&tag).Error; createErr != nil {
				return createErr
			}
		} else if err != nil {
			return err
		}
		tags = append(tags, tag)
	}
	return db.Model(item).Association("Tags").Replace(tags)
}

func RemoveItem(db *gorm.DB, guildID string, list *models.WatchlistList, item *models.WatchlistItem, actorID string, actorName string, isAdmin bool) error {
	if list.IsPersonal {
		if list.OwnerDiscordID != actorID {
			return errors.New("you can only remove items from your own personal list")
		}
	} else if !isAdmin && item.AddedByDiscordID != actorID {
		return errors.New("you can only remove your own picks (admins can remove any pick)")
	}

	if err := db.Delete(item).Error; err != nil {
		return err
	}

	if !list.IsPersonal && guildID != "" {
		LogActivity(db, guildID, &list.ID, actorID, actorName, models.ActivityCategoryWatchlist, "remove", item.Title,
			fmt.Sprintf("Removed from %s", list.Name))
	}
	return nil
}

func UpdateItemStatus(db *gorm.DB, guildID string, list *models.WatchlistList, item *models.WatchlistItem, newStatus string, actorID string, actorName string, isAdmin bool) error {
	if list.IsPersonal {
		if list.OwnerDiscordID != actorID {
			return errors.New("you can only update items on your own personal list")
		}
	} else if !isAdmin {
		return errors.New("only server admins can change item statuses on a server list")
	}

	clean := strings.ToLower(strings.TrimSpace(newStatus))
	switch clean {
	case models.WatchlistStatusUnwatched, models.WatchlistStatusWatching, models.WatchlistStatusWatched:
	default:
		return fmt.Errorf("invalid status `%s` (use `unwatched`, `watching`, or `watched`)", newStatus)
	}

	now := time.Now()
	item.Status = clean
	switch clean {
	case models.WatchlistStatusWatched:
		item.WatchedAt = &now
	case models.WatchlistStatusWatching:
		item.SelectedAt = &now
	case models.WatchlistStatusUnwatched:
		item.WatchedAt = nil
	}

	if err := db.Save(item).Error; err != nil {
		return err
	}

	if !list.IsPersonal && guildID != "" {
		LogActivity(db, guildID, &list.ID, actorID, actorName, models.ActivityCategoryWatchlist, "status", item.Title,
			fmt.Sprintf("Marked as %s on %s", clean, list.Name))
	}
	return nil
}

// resolveListAndItem resolves the target list and watchlist item for slash commands.
// When the user picked an item from Discord autocomplete (`id:<num>`) and left `list` blank,
// it automatically resolves to the list that owns that item (within the same guild or user's personal list).
func resolveListAndItem(db *gorm.DB, guild *models.Guild, userID string, listArg string, itemArg string) (*models.WatchlistList, *models.WatchlistItem, error) {
	trimmedItem := strings.TrimSpace(itemArg)
	if trimmedItem == "" {
		return nil, nil, errors.New("please specify an item")
	}

	// Autocomplete selection (`id:<itemID>`) with no explicit list override: resolve item + its owning list directly.
	if strings.TrimSpace(listArg) == "" && strings.HasPrefix(trimmedItem, "id:") {
		if id, err := strconv.ParseUint(strings.TrimPrefix(trimmedItem, "id:"), 10, 64); err == nil {
			var item models.WatchlistItem
			if qErr := db.Preload("Tags").Preload("List").First(&item, id).Error; qErr == nil && item.List.ID > 0 {
				if (!item.List.IsPersonal && item.GuildID == guild.GuildID) ||
					(item.List.IsPersonal && item.List.OwnerDiscordID == userID) {
					listCopy := item.List
					return &listCopy, &item, nil
				}
			}
			return nil, nil, errors.New("could not find that item on this server")
		}
	}

	list, err := ResolveTargetList(db, guild, userID, listArg)
	if err != nil {
		return nil, nil, err
	}
	item, err := lookupListItem(db, list.ID, trimmedItem)
	if err != nil {
		return nil, nil, err
	}
	return list, item, nil
}

func lookupListItem(db *gorm.DB, listID uint, itemArg string) (*models.WatchlistItem, error) {
	trimmed := strings.TrimSpace(itemArg)
	if trimmed == "" {
		return nil, errors.New("please specify an item")
	}

	var item models.WatchlistItem

	// Explicit autocomplete ID (`id:<num>`): strictly resolve by ID and NEVER fall back to title substring matching.
	if strings.HasPrefix(trimmed, "id:") {
		idStr := strings.TrimPrefix(trimmed, "id:")
		id, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid item reference `%s`", trimmed)
		}
		if err := db.Preload("Tags").Where("id = ? AND list_id = ?", id, listID).First(&item).Error; err == nil {
			return &item, nil
		}
		var other models.WatchlistItem
		if err := db.Preload("List").First(&other, id).Error; err == nil && other.List.ID > 0 {
			return nil, fmt.Errorf("**%s** is on **%s**, not the selected list — omit `list` or pick the title from that list", other.Title, other.List.Name)
		}
		return nil, errors.New("could not find that item on that list")
	}

	// Plain numeric string: try ID on this list, then exact title match (e.g. "1917", "300"),
	// and NEVER fall through to substring LIKE (which would match "49" to "Blade Runner 2049").
	if id, err := strconv.ParseUint(trimmed, 10, 64); err == nil {
		if err := db.Preload("Tags").Where("id = ? AND list_id = ?", id, listID).First(&item).Error; err == nil {
			return &item, nil
		}
		if err := db.Preload("Tags").Where("list_id = ? AND LOWER(title) = LOWER(?)", listID, trimmed).First(&item).Error; err == nil {
			return &item, nil
		}
		var other models.WatchlistItem
		if err := db.Preload("List").First(&other, id).Error; err == nil && other.List.ID > 0 {
			return nil, fmt.Errorf("**%s** is on **%s**, not the selected list — omit `list` or pick the title from that list", other.Title, other.List.Name)
		}
		return nil, fmt.Errorf("could not find `%s` on that list", trimmed)
	}

	if err := db.Preload("Tags").Where("list_id = ? AND LOWER(title) = LOWER(?)", listID, trimmed).First(&item).Error; err == nil {
		return &item, nil
	}

	if err := db.Preload("Tags").Where("list_id = ? AND LOWER(title) LIKE LOWER(?)", listID, "%"+trimmed+"%").Order("created_at DESC").First(&item).Error; err == nil {
		return &item, nil
	}

	return nil, fmt.Errorf("could not find `%s` on that list", trimmed)
}

func handleAdd(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	query := getStringOpt(m, "query")
	listArg := getStringOpt(m, "list")
	rawTags := getStringOpt(m, "tags")
	userID, username := interactionUser(i)

	loc := i18n.InteractionLocale(i, guild)
	if query == "" {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.err_query_required"))
		return
	}

	list, err := ResolveTargetList(db, guild, userID, listArg)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	region := guild.WatchlistRegion
	if region == "" {
		region = "US"
	}

	// Defer ephemerally before TMDB HTTP calls so slow lookups never hit Discord's 3-second timeout
	// and errors / multi-match pickers stay private.
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})
	editDeferredText := func(msg string) {
		_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg})
	}

	tmdbLang := i18n.TMDBLanguage(i18n.GuildLocale(guild))
	provider := GetMediaProvider()
	ref := extService.ParseMediaRef(query)

	var targetType, targetID string
	switch ref.Kind {
	case "token", "tmdb_url":
		targetType = ref.MediaType
		targetID = ref.ExternalID
	case "imdb":
		results, findErr := extService.SearchMedia(provider, ref.IMDbID, list.AllowedTypesSlice(), tmdbLang)
		if findErr != nil {
			editDeferredText(fmt.Sprintf("Failed to look up IMDb ID `%s`: %v", ref.IMDbID, findErr))
			return
		}
		if len(results) == 0 {
			editDeferredText(i18n.T(loc, "watchlist.err_imdb_not_found", map[string]any{
				"id":    ref.IMDbID,
				"list":  list.Name,
				"types": list.AllowedMediaTypes,
			}))
			return
		}
		targetType = results[0].MediaType
		targetID = results[0].ExternalID
	default:
		results, searchErr := extService.SearchMedia(provider, query, list.AllowedTypesSlice(), tmdbLang)
		if searchErr != nil {
			editDeferredText(fmt.Sprintf("Search failed: %v", searchErr))
			return
		}
		if len(results) == 0 {
			editDeferredText(i18n.T(loc, "watchlist.err_no_results", map[string]any{
				"query": query,
				"list":  list.Name,
				"types": list.AllowedMediaTypes,
			}))
			return
		}
		if len(results) == 1 {
			targetType = results[0].MediaType
			targetID = results[0].ExternalID
		} else {
			limit := len(results)
			if limit > 5 {
				limit = 5
			}
			menuOpts := make([]discordgo.SelectMenuOption, 0, limit)
			for _, r := range results[:limit] {
				desc := extService.FormatMediaTypeLabel(r.MediaType)
				if r.ReleaseYear > 0 {
					desc = fmt.Sprintf("%s • %d", desc, r.ReleaseYear)
				}
				label := truncate(r.Title, 100)
				menuOpts = append(menuOpts, discordgo.SelectMenuOption{
					Label:       label,
					Value:       extService.FormatAutocompleteValue(r),
					Description: desc,
				})
			}

			encodedTags := truncate(strings.ReplaceAll(rawTags, "|", ""), 40)
			customID := fmt.Sprintf("wl_addpick_%d_%s", list.ID, encodedTags)
			content := i18n.T(loc, "watchlist.pick_multiple", map[string]any{
				"query": query,
				"list":  list.Name,
			})
			comps := []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							CustomID:    customID,
							Placeholder: i18n.T(loc, "watchlist.pick_placeholder"),
							Options:     menuOpts,
						},
					},
				},
			}
			_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
				Content:    &content,
				Components: &comps,
			})
			return
		}
	}

	details, err := extService.GetMediaDetails(provider, targetType, targetID, region, tmdbLang)
	if err != nil {
		editDeferredText(fmt.Sprintf("Failed to load title details from TMDB: %v", err))
		return
	}

	res, err := AddItemToList(db, guild, list, userID, username, details, rawTags)
	if err != nil {
		editDeferredText(err.Error())
		return
	}

	embed := BuildItemAddedEmbed(list, res.Item, res.ActiveUserCount, res.PointsAwarded)
	components := BuildItemActionComponents(list, res.Item)
	if !list.IsPersonal && i.ChannelID != "" {
		if _, sendErr := s.ChannelMessageSendComplex(i.ChannelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil {
			editDeferredText(i18n.T(loc, "watchlist.added_confirm", map[string]any{"title": res.Item.Title, "list": list.Name}))
			return
		}
	}
	embeds := []*discordgo.MessageEmbed{embed}
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds:     &embeds,
		Components: &components,
	})
}

func handleRemove(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)
	loc := i18n.InteractionLocale(i, guild)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	if err := RemoveItem(db, guild.GuildID, list, item, userID, username, common.IsAdmin(s, i)); err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	respondEphemeral(s, i, i18n.T(loc, "watchlist.removed_confirm", map[string]any{"title": item.Title, "list": list.Name}))
}

func handleStatus(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)
	loc := i18n.InteractionLocale(i, guild)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	newStatus := getStringOpt(m, "status")
	if err := UpdateItemStatus(db, guild.GuildID, list, item, newStatus, userID, username, common.IsAdmin(s, i)); err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	respondEphemeral(s, i, i18n.T(loc, "watchlist.status_updated", map[string]any{"title": item.Title, "list": list.Name, "status": item.Status}))
}

func handleTag(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	isAdmin := common.IsAdmin(s, i)
	if list.IsPersonal {
		if list.OwnerDiscordID != userID {
			respondEphemeral(s, i, "You can only tag items on your own personal list.")
			return
		}
	} else if !isAdmin && item.AddedByDiscordID != userID {
		respondEphemeral(s, i, "You can only edit tags on your own picks (admins can tag any pick).")
		return
	}

	rawTags := getStringOpt(m, "tags")
	tags := ParseTags(rawTags)
	guildScope := guild.GuildID
	if list.IsPersonal {
		guildScope = "personal:" + userID
	}

	if err := SetItemTags(db, guildScope, item, tags); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if !list.IsPersonal {
		LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryWatchlist, "tag", item.Title,
			fmt.Sprintf("Tags set to: %s", strings.Join(tags, ", ")))
	}

	if len(tags) == 0 {
		respondEphemeral(s, i, fmt.Sprintf("Cleared tags on **%s**.", item.Title))
		return
	}
	respondEphemeral(s, i, fmt.Sprintf("Updated tags on **%s**: `%s`", item.Title, strings.Join(tags, "`, `")))
}
