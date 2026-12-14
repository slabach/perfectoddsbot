package watchlistService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/i18n"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func HandleAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	data := i.ApplicationCommandData()
	if data.Name != "watchlist" || len(data.Options) == 0 {
		return
	}

	sub := data.Options[0]
	opts := sub.Options
	subName := sub.Name

	// Unwrap subcommand group (e.g., /watchlist lists config)
	if sub.Type == discordgo.ApplicationCommandOptionSubCommandGroup && len(sub.Options) > 0 {
		subName = sub.Name + "." + sub.Options[0].Name
		opts = sub.Options[0].Options
	}

	var focused *discordgo.ApplicationCommandInteractionDataOption
	optMap := make(map[string]*discordgo.ApplicationCommandInteractionDataOption, len(opts))
	for _, opt := range opts {
		optMap[opt.Name] = opt
		if opt.Focused {
			focused = opt
		}
	}
	if focused == nil {
		return
	}

	typed := strings.TrimSpace(focused.StringValue())
	userID, _ := interactionUser(i)

	var choices []*discordgo.ApplicationCommandOptionChoice
	switch focused.Name {
	case "query":
		choices = autocompleteTMDBQuery(db, i.GuildID, userID, getStringOpt(optMap, "list"), typed)
	case "list":
		includePersonal := !strings.HasPrefix(subName, "lists.") && !strings.HasPrefix(subName, "bet.") && subName != "poll" && subName != "rate" && subName != "stats" && subName != "boost"
		choices = autocompleteLists(db, i.GuildID, typed, includePersonal)
	case "item":
		ownOnly := (subName == "remove" || subName == "tag") && !common.IsAdmin(s, i)
		choices = autocompleteItems(db, i.GuildID, userID, getStringOpt(optMap, "list"), typed, ownOnly)
	case "tag":
		choices = autocompleteTags(db, i.GuildID, typed)
	}

	if choices == nil {
		choices = []*discordgo.ApplicationCommandOptionChoice{}
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{
			Choices: choices,
		},
	})
}

func autocompleteTMDBQuery(db *gorm.DB, guildID string, userID string, listArg string, typed string) []*discordgo.ApplicationCommandOptionChoice {
	if len(typed) < 2 {
		return nil
	}

	allowedTypes := []string{models.MediaTypeMovie, models.MediaTypeTV}
	tmdbLang := i18n.TMDBLanguage(models.DefaultGuildLanguage)
	var guild models.Guild
	if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err == nil {
		tmdbLang = i18n.TMDBLanguage(i18n.GuildLocale(&guild))
		if list, lErr := ResolveTargetList(db, &guild, userID, listArg); lErr == nil && list != nil {
			allowedTypes = list.AllowedTypesSlice()
		}
	}

	results, err := extService.SearchMedia(GetMediaProvider(), typed, allowedTypes, tmdbLang)
	if err != nil || len(results) == 0 {
		return nil
	}

	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(results))
	for _, r := range results {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  extService.FormatSearchChoiceName(r),
			Value: extService.FormatAutocompleteValue(r),
		})
		if len(choices) >= 15 {
			break
		}
	}
	return choices
}

func autocompleteLists(db *gorm.DB, guildID string, typed string, includePersonal bool) []*discordgo.ApplicationCommandOptionChoice {
	var lists []models.WatchlistList
	db.Where("guild_id = ? AND is_personal = ?", guildID, false).Order("is_default DESC, name ASC").Find(&lists)

	lowerTyped := strings.ToLower(typed)
	var choices []*discordgo.ApplicationCommandOptionChoice
	for _, l := range lists {
		if lowerTyped != "" && !strings.Contains(strings.ToLower(l.Name), lowerTyped) && !strings.Contains(l.Slug, lowerTyped) {
			continue
		}
		label := l.Name
		if l.IsDefault {
			label += " (default)"
		}
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  truncate(label, 100),
			Value: l.Slug,
		})
		if len(choices) >= 24 {
			break
		}
	}

	if includePersonal && (lowerTyped == "" || strings.Contains("personal watchlist", lowerTyped)) {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  "Personal Watchlist (Cross-Server)",
			Value: PersonalListSlug,
		})
	}
	return choices
}

func autocompleteItems(db *gorm.DB, guildID string, userID string, listArg string, typed string, ownOnly bool) []*discordgo.ApplicationCommandOptionChoice {
	var guild models.Guild
	guild.GuildID = guildID
	_ = db.Where("guild_id = ?", guildID).First(&guild)

	var items []models.WatchlistItem
	showListName := false

	if strings.TrimSpace(listArg) != "" {
		list, err := ResolveTargetList(db, &guild, userID, listArg)
		if err != nil || list == nil {
			return nil
		}
		q := db.Model(&models.WatchlistItem{}).Where("list_id = ?", list.ID)
		if ownOnly && !list.IsPersonal {
			q = q.Where("added_by_discord_id = ?", userID)
		}
		if typed != "" {
			q = q.Where("LOWER(title) LIKE LOWER(?)", "%"+typed+"%")
		}
		q.Order("created_at DESC").Limit(25).Find(&items)
	} else {
		// When `list` hasn't been filled in yet (common because `item` is the required first option),
		// search across all shared lists in the guild so users can pick any title directly.
		var serverLists []models.WatchlistList
		db.Where("guild_id = ? AND is_personal = ?", guildID, false).Find(&serverLists)
		if len(serverLists) == 0 {
			list, err := ResolveTargetList(db, &guild, userID, "")
			if err != nil || list == nil {
				return nil
			}
			serverLists = []models.WatchlistList{*list}
		}
		showListName = len(serverLists) > 1
		listIDs := make([]uint, 0, len(serverLists))
		for _, l := range serverLists {
			listIDs = append(listIDs, l.ID)
		}
		q := db.Model(&models.WatchlistItem{}).Preload("List").Where("list_id IN ?", listIDs)
		if ownOnly {
			q = q.Where("added_by_discord_id = ?", userID)
		}
		if typed != "" {
			q = q.Where("LOWER(title) LIKE LOWER(?)", "%"+typed+"%")
		}
		q.Order("created_at DESC").Limit(25).Find(&items)
	}

	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(items))
	for _, it := range items {
		name := it.Title
		if it.ReleaseYear > 0 {
			name = fmt.Sprintf("%s (%d)", name, it.ReleaseYear)
		}
		name = fmt.Sprintf("%s [%s]", name, it.Status)
		if showListName && it.List.Name != "" {
			name = fmt.Sprintf("%s • %s", name, it.List.Name)
		}
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  truncate(name, 100),
			Value: fmt.Sprintf("id:%d", it.ID),
		})
	}
	return choices
}

func autocompleteTags(db *gorm.DB, guildID string, typed string) []*discordgo.ApplicationCommandOptionChoice {
	var tags []models.WatchlistTag
	q := db.Where("guild_id = ?", guildID)
	if typed != "" {
		q = q.Where("LOWER(name) LIKE LOWER(?)", "%"+typed+"%")
	}
	q.Order("name ASC").Limit(25).Find(&tags)

	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(tags))
	for _, t := range tags {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  truncate(t.Name, 100),
			Value: t.Slug,
		})
	}
	return choices
}
