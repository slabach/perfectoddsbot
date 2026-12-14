package watchlistService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleComponentInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) error {
	customID := i.MessageComponentData().CustomID

	switch {
	case strings.HasPrefix(customID, "wl_addpick_"):
		return handleAddPickSelect(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_page_"):
		return handleListPagination(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_fcycle_"):
		return handleListFilterCycle(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_filter_"):
		return handleListFilterSelect(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_rm_"):
		return handleRemoveButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_watched_"):
		return handleMarkWatchedButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_promote_"):
		return handlePromoteButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_promotepick_"):
		return handlePromotePickSelect(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_poll_vote_"):
		return handlePollVoteButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_poll_close_"):
		return handlePollCloseButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_poll_select_"):
		return handlePollSelectWinnerButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_rate_btn_"):
		return handleRateButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_bet_autoresolve_"):
		return handleAutoResolveRatingBetButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_ms_done_"):
		return handleMilestoneCompleteButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_pool_pick_"):
		return handleSpinPoolPickSelect(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_pool_lock_"):
		return handleSpinPoolLockButton(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_pool_cancel_"):
		return handleSpinPoolCancelButton(s, i, db, customID)
	default:
		return nil
	}
}

func HandleModalSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) error {
	customID := i.ModalSubmitData().CustomID
	switch {
	case strings.HasPrefix(customID, "wl_rate_modal_"):
		return handleRateModalSubmit(s, i, db, customID)
	case strings.HasPrefix(customID, "wl_pool_wager_"):
		return handleSpinPoolWagerModal(s, i, db, customID)
	default:
		return nil
	}
}

func handleAddPickSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	rest := strings.TrimPrefix(customID, "wl_addpick_")
	parts := strings.SplitN(rest, "_", 2)
	if len(parts) < 1 {
		respondEphemeral(s, i, "Invalid selection payload.")
		return nil
	}
	listID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		respondEphemeral(s, i, "Invalid list ID.")
		return nil
	}
	rawTags := ""
	if len(parts) == 2 {
		rawTags = parts[1]
	}

	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return nil
	}
	ref := extService.ParseMediaRef(values[0])
	if ref.Kind != "token" {
		respondEphemeral(s, i, "Invalid media selection.")
		return nil
	}

	var list models.WatchlistList
	if err := db.First(&list, listID).Error; err != nil {
		respondEphemeral(s, i, "Target list no longer exists.")
		return nil
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	if !list.IsPersonal && !guild.WatchlistExpansion {
		respondEphemeral(s, i, "Watchlist features are currently disabled for this server.")
		return nil
	}

	userID, username := interactionUser(i)
	if list.IsPersonal && list.OwnerDiscordID != userID {
		respondEphemeral(s, i, "You cannot add to someone else's personal list.")
		return nil
	}

	region := guild.WatchlistRegion
	if region == "" {
		region = "US"
	}

	// Defer component update before TMDB call so slow lookups never expire the interaction.
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredMessageUpdate,
	})

	tmdbLang := i18n.TMDBLanguage(i18n.GuildLocale(guild))
	details, err := extService.GetMediaDetails(GetMediaProvider(), ref.MediaType, ref.ExternalID, region, tmdbLang)
	if err != nil {
		msg := fmt.Sprintf("Failed to load title details: %v", err)
		emptyComps := []discordgo.MessageComponent{}
		_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &emptyComps})
		return nil
	}

	res, err := AddItemToList(db, guild, &list, userID, username, details, rawTags)
	if err != nil {
		msg := err.Error()
		emptyComps := []discordgo.MessageComponent{}
		_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &emptyComps})
		return nil
	}

	embed := BuildItemAddedEmbed(&list, res.Item, res.ActiveUserCount, res.PointsAwarded)
	components := BuildItemActionComponents(&list, res.Item)
	if !list.IsPersonal && i.ChannelID != "" {
		if _, sendErr := s.ChannelMessageSendComplex(i.ChannelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil {
			msg := fmt.Sprintf("✅ Added **%s** to **%s**!", res.Item.Title, list.Name)
			emptyComps := []discordgo.MessageComponent{}
			_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &emptyComps})
			return nil
		}
	}
	embeds := []*discordgo.MessageEmbed{embed}
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds:     &embeds,
		Components: &components,
	})
	return nil
}

func handleListPagination(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	// Format: wl_page_<prev|next>_<listID>_<status>_<mediaType>_<tagSlug>_<page>
	// (Also supports legacy 5-part format without direction prefix.)
	parts := strings.Split(strings.TrimPrefix(customID, "wl_page_"), "_")
	if len(parts) == 6 && (parts[0] == "prev" || parts[0] == "next") {
		parts = parts[1:]
	}
	if len(parts) != 5 {
		return nil
	}
	listID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	statusFilter := parts[1]
	mediaTypeFilter := parts[2]
	tagSlug := parts[3]
	page, err := strconv.Atoi(parts[4])
	if err != nil {
		page = 1
	}

	var list models.WatchlistList
	if err := db.First(&list, listID).Error; err != nil {
		respondEphemeral(s, i, "Watchlist not found.")
		return nil
	}

	items, total, resolvedPage, totalPages, err := QueryListPage(db, list.ID, statusFilter, mediaTypeFilter, tagSlug, page)
	if err != nil {
		return err
	}

	var serverRatings map[uint]ServerRatingSummary
	if !list.IsPersonal {
		serverRatings = fetchServerRatingSummaries(db, items)
	}

	embeds := BuildListViewEmbeds(&list, items, total, resolvedPage, totalPages, buildFilterDescription(statusFilter, mediaTypeFilter, tagSlug), serverRatings)
	components := BuildListViewComponents(list.ID, statusFilter, mediaTypeFilter, tagSlug, resolvedPage, totalPages)
	return updateComponentWithEmbeds(s, i, embeds, components, "")
}

func handleListFilterCycle(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	// Format: wl_fcycle_<listID>_<nextStatus>_<mediaType>_<tagSlug>
	parts := strings.Split(strings.TrimPrefix(customID, "wl_fcycle_"), "_")
	if len(parts) != 4 {
		return nil
	}
	listID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	statusFilter := parts[1]
	mediaTypeFilter := parts[2]
	tagSlug := parts[3]

	var list models.WatchlistList
	if err := db.First(&list, listID).Error; err != nil {
		respondEphemeral(s, i, "Watchlist not found.")
		return nil
	}

	items, total, page, totalPages, err := QueryListPage(db, list.ID, statusFilter, mediaTypeFilter, tagSlug, 1)
	if err != nil {
		return err
	}

	var serverRatings map[uint]ServerRatingSummary
	if !list.IsPersonal {
		serverRatings = fetchServerRatingSummaries(db, items)
	}

	embeds := BuildListViewEmbeds(&list, items, total, page, totalPages, buildFilterDescription(statusFilter, mediaTypeFilter, tagSlug), serverRatings)
	components := BuildListViewComponents(list.ID, statusFilter, mediaTypeFilter, tagSlug, page, totalPages)
	return updateComponentWithEmbeds(s, i, embeds, components, "")
}

func handleListFilterSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	// Format: wl_filter_<listID>_<mediaType>_<tagSlug>
	parts := strings.Split(strings.TrimPrefix(customID, "wl_filter_"), "_")
	if len(parts) != 3 {
		return nil
	}
	listID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	mediaTypeFilter := parts[1]
	tagSlug := parts[2]

	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return nil
	}
	statusFilter := values[0]

	var list models.WatchlistList
	if err := db.First(&list, listID).Error; err != nil {
		respondEphemeral(s, i, "Watchlist not found.")
		return nil
	}

	items, total, page, totalPages, err := QueryListPage(db, list.ID, statusFilter, mediaTypeFilter, tagSlug, 1)
	if err != nil {
		return err
	}

	var serverRatings map[uint]ServerRatingSummary
	if !list.IsPersonal {
		serverRatings = fetchServerRatingSummaries(db, items)
	}

	embeds := BuildListViewEmbeds(&list, items, total, page, totalPages, buildFilterDescription(statusFilter, mediaTypeFilter, tagSlug), serverRatings)
	components := BuildListViewComponents(list.ID, statusFilter, mediaTypeFilter, tagSlug, page, totalPages)
	return updateComponentWithEmbeds(s, i, embeds, components, "")
}

func handleRemoveButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_rm_"), 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "This item has already been removed.")
		return nil
	}

	userID, username := interactionUser(i)
	if err := RemoveItem(db, i.GuildID, &item.List, &item, userID, username, common.IsAdmin(s, i)); err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("🗑️ Removed **%s** from **%s**.", item.Title, item.List.Name),
			Embeds:     []*discordgo.MessageEmbed{},
			Components: []discordgo.MessageComponent{},
		},
	})
}

func handleMarkWatchedButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_watched_"), 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").Preload("Tags").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Item not found.")
		return nil
	}

	userID, username := interactionUser(i)
	if err := UpdateItemStatus(db, i.GuildID, &item.List, &item, models.WatchlistStatusWatched, userID, username, common.IsAdmin(s, i)); err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	var ratings []models.WatchlistRating
	if !item.List.IsPersonal {
		db.Where("watchlist_item_id = ?", item.ID).Order("updated_at DESC").Find(&ratings)
	}
	embed := BuildItemDetailsEmbed(&item.List, &item, ratings)
	components := BuildItemActionComponents(&item.List, &item)
	return updateComponentWithEmbed(s, i, embed, components, fmt.Sprintf("✅ Marked **%s** as watched.", item.Title))
}

func handlePromoteButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_promote_"), 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Personal list item not found.")
		return nil
	}

	userID, username := interactionUser(i)
	if !item.List.IsPersonal || item.List.OwnerDiscordID != userID {
		respondEphemeral(s, i, "You can only promote items from your own personal list.")
		return nil
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}
	if !guild.WatchlistExpansion {
		respondEphemeral(s, i, "Watchlist features are disabled on this server.")
		return nil
	}

	var serverLists []models.WatchlistList
	db.Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Order("is_default DESC, name ASC").Find(&serverLists)
	if len(serverLists) == 0 {
		defList, err := GetOrCreateDefaultServerList(db, guild.GuildID, guild.WatchlistChannelID)
		if err != nil {
			return err
		}
		serverLists = []models.WatchlistList{*defList}
	}

	if len(serverLists) == 1 {
		return promoteItemToList(s, i, db, guild, &serverLists[0], &item, userID, username)
	}

	opts := make([]discordgo.SelectMenuOption, 0, len(serverLists))
	for _, l := range serverLists {
		desc := fmt.Sprintf("Allows: %s", l.AllowedMediaTypes)
		if l.MaxItemsPerUser > 0 {
			desc += fmt.Sprintf(" • Cap: %d/user", l.MaxItemsPerUser)
		}
		opts = append(opts, discordgo.SelectMenuOption{
			Label:       truncate(l.Name, 100),
			Value:       strconv.FormatUint(uint64(l.ID), 10),
			Description: truncate(desc, 100),
		})
		if len(opts) >= 25 {
			break
		}
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Choose which server list to promote **%s** into:", item.Title),
			Flags:   discordgo.MessageFlagsEphemeral,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.SelectMenu{
							CustomID:    fmt.Sprintf("wl_promotepick_%d", item.ID),
							Placeholder: "Select a server list...",
							Options:     opts,
						},
					},
				},
			},
		},
	})
}

func handlePromotePickSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	itemID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_promotepick_"), 10, 64)
	if err != nil {
		return nil
	}
	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return nil
	}
	targetListID, err := strconv.ParseUint(values[0], 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Personal list item not found.")
		return nil
	}

	var targetList models.WatchlistList
	if err := db.Where("id = ? AND guild_id = ? AND is_personal = ?", targetListID, i.GuildID, false).First(&targetList).Error; err != nil {
		respondEphemeral(s, i, "Target server list not found.")
		return nil
	}

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	userID, username := interactionUser(i)
	if !item.List.IsPersonal || item.List.OwnerDiscordID != userID {
		respondEphemeral(s, i, "You can only promote items from your own personal list.")
		return nil
	}

	return promoteItemToList(s, i, db, guild, &targetList, &item, userID, username)
}

func promoteItemToList(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, targetList *models.WatchlistList, personalItem *models.WatchlistItem, userID string, username string) error {
	details := &extService.MediaDetails{
		MediaSearchResult: extService.MediaSearchResult{
			Source:      personalItem.ExternalSource,
			ExternalID:  personalItem.ExternalID,
			MediaType:   personalItem.MediaType,
			Title:       personalItem.Title,
			ReleaseYear: personalItem.ReleaseYear,
		},
		IMDbID:         personalItem.IMDbID,
		Overview:       personalItem.Overview,
		PosterURL:      personalItem.PosterURL,
		TrailerURL:     personalItem.TrailerURL,
		RuntimeMinutes: personalItem.RuntimeMinutes,
		ExternalRating: personalItem.ExternalRating,
		Genres:         personalItem.GenresSlice(),
		Providers:      personalItem.ProvidersMap(),
	}

	res, err := AddItemToList(db, guild, targetList, userID, username, details, "")
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	embed := BuildItemAddedEmbed(targetList, res.Item, res.ActiveUserCount, res.PointsAwarded)
	components := BuildItemActionComponents(targetList, res.Item)
	return respondWithEmbed(s, i, embed, components, false)
}
