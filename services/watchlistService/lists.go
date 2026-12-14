package watchlistService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

var reNonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = reNonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "watchlist"
	}
	return s
}

func GetOrCreateDefaultServerList(db *gorm.DB, guildID string, defaultChannelID string) (*models.WatchlistList, error) {
	if strings.TrimSpace(guildID) == "" {
		return nil, errors.New("guild ID is required")
	}

	var list models.WatchlistList
	err := db.Where("guild_id = ? AND is_personal = ? AND is_default = ?", guildID, false, true).First(&list).Error
	if err == nil {
		return &list, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// If server lists already exist but none is marked default, promote the oldest one.
	err = db.Where("guild_id = ? AND is_personal = ?", guildID, false).Order("id ASC").First(&list).Error
	if err == nil {
		list.IsDefault = true
		if saveErr := db.Save(&list).Error; saveErr != nil {
			return nil, saveErr
		}
		return &list, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	list = models.WatchlistList{
		GuildID:           guildID,
		IsPersonal:        false,
		IsDefault:         true,
		Name:              "Watchlist",
		Slug:              "watchlist",
		AllowedMediaTypes: models.MediaTypeMovie + "," + models.MediaTypeTV,
		MaxItemsPerUser:   0,
		BettingEnabled:    true,
		ChannelID:         defaultChannelID,
		ScheduleType:      models.ScheduleTypeNone,
		ScheduleDay:       1,
		ScheduleHour:      12,
		ScheduleTimezone:  "America/New_York",
	}
	if err := db.Create(&list).Error; err != nil {
		return nil, err
	}
	return &list, nil
}

func GetOrCreatePersonalList(db *gorm.DB, ownerDiscordID string) (*models.WatchlistList, error) {
	if strings.TrimSpace(ownerDiscordID) == "" {
		return nil, errors.New("owner Discord ID is required")
	}

	var list models.WatchlistList
	err := db.Where("owner_discord_id = ? AND is_personal = ?", ownerDiscordID, true).First(&list).Error
	if err == nil {
		return &list, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	list = models.WatchlistList{
		GuildID:           "",
		OwnerDiscordID:    ownerDiscordID,
		IsPersonal:        true,
		IsDefault:         false,
		Name:              "Personal Watchlist",
		Slug:              PersonalListSlug,
		AllowedMediaTypes: models.MediaTypeMovie + "," + models.MediaTypeTV,
		MaxItemsPerUser:   0,
		BettingEnabled:    false,
		ScheduleType:      models.ScheduleTypeNone,
		ScheduleTimezone:  "America/New_York",
	}
	if err := db.Create(&list).Error; err != nil {
		return nil, err
	}
	return &list, nil
}

func ResolveTargetList(db *gorm.DB, guild *models.Guild, userID string, listArg string) (*models.WatchlistList, error) {
	trimmed := strings.TrimSpace(listArg)
	if strings.EqualFold(trimmed, PersonalListSlug) || strings.EqualFold(trimmed, "personal watchlist") {
		return GetOrCreatePersonalList(db, userID)
	}

	defaultChan := ""
	if guild != nil {
		defaultChan = guild.WatchlistChannelID
		if defaultChan == "" {
			defaultChan = guild.BetChannelID
		}
	}

	if trimmed == "" {
		return GetOrCreateDefaultServerList(db, guild.GuildID, defaultChan)
	}

	var list models.WatchlistList
	if id, err := strconv.ParseUint(trimmed, 10, 64); err == nil {
		if err := db.Where("id = ? AND guild_id = ? AND is_personal = ?", id, guild.GuildID, false).First(&list).Error; err == nil {
			return &list, nil
		}
	}

	slug := Slugify(trimmed)
	err := db.Where("guild_id = ? AND is_personal = ? AND (slug = ? OR LOWER(name) = LOWER(?))",
		guild.GuildID, false, slug, trimmed).First(&list).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("list `%s` not found on this server", trimmed)
		}
		return nil, err
	}
	return &list, nil
}

func NormalizeMediaTypesInput(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "all" || trimmed == "both" {
		return models.MediaTypeMovie + "," + models.MediaTypeTV, nil
	}
	parts := strings.Split(trimmed, ",")
	seen := make(map[string]bool)
	var valid []string
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		switch clean {
		case "movie", "movies":
			clean = models.MediaTypeMovie
		case "tv", "show", "shows", "series":
			clean = models.MediaTypeTV
		case "book", "books":
			clean = models.MediaTypeBook
		default:
			return "", fmt.Errorf("unsupported media type `%s` (supported: movie, tv, book)", clean)
		}
		if !seen[clean] {
			seen[clean] = true
			valid = append(valid, clean)
		}
	}
	if len(valid) == 0 {
		return "", errors.New("at least one media type is required")
	}
	return strings.Join(valid, ","), nil
}

// ComputeNextSpinAt calculates the next scheduled draw instant in UTC using the list's IANA timezone.
func ComputeNextSpinAt(scheduleType string, day int, hour int, tzName string, now time.Time) (*time.Time, error) {
	cleanType := strings.ToLower(strings.TrimSpace(scheduleType))
	if cleanType == "" || cleanType == models.ScheduleTypeNone {
		return nil, nil
	}
	if hour < 0 || hour > 23 {
		return nil, fmt.Errorf("schedule hour must be between 0 and 23 (got %d)", hour)
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = "America/New_York"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone `%s` (use an IANA timezone like `America/New_York` or `UTC`)", tzName)
	}

	localNow := now.In(loc)

	switch cleanType {
	case models.ScheduleTypeMonthly:
		if day < 1 || day > 28 {
			return nil, fmt.Errorf("monthly schedule day must be between 1 and 28 (got %d)", day)
		}
		candidate := time.Date(localNow.Year(), localNow.Month(), day, hour, 0, 0, 0, loc)
		if !candidate.After(localNow) {
			candidate = time.Date(localNow.Year(), localNow.Month()+1, day, hour, 0, 0, 0, loc)
		}
		utc := candidate.UTC()
		return &utc, nil

	case models.ScheduleTypeWeekly:
		if day < 0 || day > 6 {
			return nil, fmt.Errorf("weekly schedule day must be 0 (Sun) through 6 (Sat), got %d", day)
		}
		daysAhead := (day - int(localNow.Weekday()) + 7) % 7
		candidate := time.Date(localNow.Year(), localNow.Month(), localNow.Day()+daysAhead, hour, 0, 0, 0, loc)
		if !candidate.After(localNow) {
			candidate = candidate.AddDate(0, 0, 7)
		}
		utc := candidate.UTC()
		return &utc, nil

	default:
		return nil, fmt.Errorf("unsupported schedule type `%s` (use none, monthly, or weekly)", scheduleType)
	}
}

func handleListsGroup(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can manage watchlist lists.")
		return
	}
	if len(opts) == 0 {
		respondEphemeral(s, i, "Please specify a list action (`create`, `config`, `schedule`, `delete`).")
		return
	}

	action := opts[0]
	switch action.Name {
	case "create":
		handleListCreate(s, i, db, guild, action.Options)
	case "config":
		handleListConfig(s, i, db, guild, action.Options)
	case "schedule":
		handleListSchedule(s, i, db, guild, action.Options)
	case "delete":
		handleListDelete(s, i, db, guild, action.Options)
	default:
		respondEphemeral(s, i, fmt.Sprintf("Unknown list action `%s`.", action.Name))
	}
}

func handleListCreate(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	name := getStringOpt(m, "name")
	if name == "" {
		respondEphemeral(s, i, "A list name is required.")
		return
	}
	slug := Slugify(name)
	if slug == PersonalListSlug {
		respondEphemeral(s, i, "The name `personal` is reserved for members' cross-server personal lists.")
		return
	}

	var existing int64
	db.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ? AND slug = ?", guild.GuildID, false, slug).Count(&existing)
	if existing > 0 {
		respondEphemeral(s, i, fmt.Sprintf("A list named **%s** already exists on this server.", name))
		return
	}

	allowedTypes, err := NormalizeMediaTypesInput(getStringOpt(m, "types"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	maxPerUser := 0
	if v, ok := getIntOpt(m, "max-per-user"); ok && v >= 0 {
		maxPerUser = v
	}

	bettingEnabled := true
	if v, ok := getBoolOpt(m, "betting-enabled"); ok {
		bettingEnabled = v
	}

	makeDefault := false
	if v, ok := getBoolOpt(m, "default"); ok {
		makeDefault = v
	}
	// If this is the server's first list, make it the default automatically.
	var totalServerLists int64
	db.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Count(&totalServerLists)
	if totalServerLists == 0 {
		makeDefault = true
	}

	channelID := i.ChannelID
	if opt, ok := m["channel"]; ok && opt != nil {
		if ch := opt.ChannelValue(s); ch != nil {
			channelID = ch.ID
		}
	} else if guild.WatchlistChannelID != "" {
		channelID = guild.WatchlistChannelID
	}

	if makeDefault {
		db.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Update("is_default", false)
	}

	list := models.WatchlistList{
		GuildID:           guild.GuildID,
		IsPersonal:        false,
		IsDefault:         makeDefault,
		Name:              name,
		Slug:              slug,
		AllowedMediaTypes: allowedTypes,
		MaxItemsPerUser:   maxPerUser,
		BettingEnabled:    bettingEnabled,
		ChannelID:         channelID,
		ScheduleType:      models.ScheduleTypeNone,
		ScheduleDay:       1,
		ScheduleHour:      12,
		ScheduleTimezone:  "America/New_York",
	}
	if err := db.Create(&list).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	userID, username := interactionUser(i)
	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryWatchlist, "create_list", list.Name,
		fmt.Sprintf("types=%s max_per_user=%d default=%v", allowedTypes, maxPerUser, makeDefault))

	embed := BuildListConfigEmbed(&list, "📋 Watchlist Created")
	_ = respondWithEmbed(s, i, embed, nil, false)
}

func handleListConfig(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	list, err := ResolveTargetList(db, guild, "", getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Personal lists cannot be configured with server list admin commands.")
		return
	}

	if newName := getStringOpt(m, "rename"); newName != "" {
		newSlug := Slugify(newName)
		if newSlug == PersonalListSlug {
			respondEphemeral(s, i, "The name `personal` is reserved.")
			return
		}
		var conflict int64
		db.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ? AND slug = ? AND id <> ?",
			guild.GuildID, false, newSlug, list.ID).Count(&conflict)
		if conflict > 0 {
			respondEphemeral(s, i, fmt.Sprintf("Another list named **%s** already exists.", newName))
			return
		}
		list.Name = newName
		list.Slug = newSlug
	}

	if rawTypes := getStringOpt(m, "types"); rawTypes != "" {
		allowedTypes, err := NormalizeMediaTypesInput(rawTypes)
		if err != nil {
			respondEphemeral(s, i, err.Error())
			return
		}
		list.AllowedMediaTypes = allowedTypes
	}

	if capVal, ok := getIntOpt(m, "max-per-user"); ok {
		if capVal < 0 {
			respondEphemeral(s, i, "`max-per-user` cannot be negative (use `0` for unlimited).")
			return
		}
		list.MaxItemsPerUser = capVal
	}

	if betting, ok := getBoolOpt(m, "betting-enabled"); ok {
		list.BettingEnabled = betting
	}

	if opt, ok := m["channel"]; ok && opt != nil {
		if ch := opt.ChannelValue(s); ch != nil {
			list.ChannelID = ch.ID
		}
	}

	if setDef, ok := getBoolOpt(m, "default"); ok && setDef {
		db.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Update("is_default", false)
		list.IsDefault = true
	}

	if err := db.Save(list).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	userID, username := interactionUser(i)
	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryWatchlist, "update_list", list.Name,
		fmt.Sprintf("types=%s max_per_user=%d betting=%v default=%v", list.AllowedMediaTypes, list.MaxItemsPerUser, list.BettingEnabled, list.IsDefault))

	embed := BuildListConfigEmbed(list, "⚙️ Watchlist Updated")
	_ = respondWithEmbed(s, i, embed, nil, true)
}

func handleListSchedule(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	list, err := ResolveTargetList(db, guild, "", getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Personal lists do not support automated server wheel spins.")
		return
	}

	schedType := strings.ToLower(getStringOpt(m, "cadence"))
	if schedType == "" {
		schedType = models.ScheduleTypeNone
	}

	day := list.ScheduleDay
	if v, ok := getIntOpt(m, "day"); ok {
		day = v
	}
	hour := list.ScheduleHour
	if v, ok := getIntOpt(m, "hour"); ok {
		hour = v
	}
	tz := list.ScheduleTimezone
	if v := getStringOpt(m, "timezone"); v != "" {
		tz = v
	}

	nextSpin, err := ComputeNextSpinAt(schedType, day, hour, tz, time.Now())
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	if opt, ok := m["channel"]; ok && opt != nil {
		if ch := opt.ChannelValue(s); ch != nil {
			list.ChannelID = ch.ID
		}
	} else if list.ChannelID == "" {
		list.ChannelID = i.ChannelID
	}

	list.ScheduleType = schedType
	list.ScheduleDay = day
	list.ScheduleHour = hour
	list.ScheduleTimezone = tz
	list.NextSpinAt = nextSpin

	if err := db.Save(list).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	userID, username := interactionUser(i)
	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategorySpin, "update_schedule", list.Name,
		fmt.Sprintf("cadence=%s day=%d hour=%d tz=%s", schedType, day, hour, tz))

	embed := BuildListConfigEmbed(list, "🗓️ Wheel Spin Schedule Updated")
	_ = respondWithEmbed(s, i, embed, nil, false)
}

func handleListDelete(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	listArg := getStringOpt(m, "list")
	if listArg == "" {
		respondEphemeral(s, i, "Please specify the list to delete.")
		return
	}

	list, err := ResolveTargetList(db, guild, "", listArg)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Your personal list cannot be deleted.")
		return
	}

	wasDefault := list.IsDefault
	listName := list.Name
	listID := list.ID

	if err := db.Where("list_id = ?", list.ID).Delete(&models.WatchlistItem{}).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}
	if err := db.Delete(list).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if wasDefault {
		var next models.WatchlistList
		if err := db.Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Order("id ASC").First(&next).Error; err == nil {
			next.IsDefault = true
			db.Save(&next)
		}
	}

	userID, username := interactionUser(i)
	LogActivity(db, guild.GuildID, &listID, userID, username, models.ActivityCategoryWatchlist, "delete_list", listName, "")

	respondEphemeral(s, i, fmt.Sprintf("Deleted list **%s** and its entries.", listName))
}

func handleSettings(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can view or update watchlist settings.")
		return
	}

	m := optionMap(opts)
	changed := false

	if enabled, ok := getBoolOpt(m, "enabled"); ok {
		guild.WatchlistExpansion = enabled
		changed = true
	}
	if region := strings.ToUpper(getStringOpt(m, "region")); region != "" {
		if len(region) != 2 {
			respondEphemeral(s, i, "Region must be a 2-letter ISO country code (e.g., `US`, `CA`, `GB`, `AU`).")
			return
		}
		guild.WatchlistRegion = region
		changed = true
	}
	if opt, ok := m["channel"]; ok && opt != nil {
		if ch := opt.ChannelValue(s); ch != nil {
			guild.WatchlistChannelID = ch.ID
			changed = true
		}
	}

	if changed {
		if err := db.Save(guild).Error; err != nil {
			common.SendError(s, i, err, db)
			return
		}
		userID, username := interactionUser(i)
		LogActivity(db, guild.GuildID, nil, userID, username, models.ActivityCategoryWatchlist, "update_settings", guild.GuildName,
			fmt.Sprintf("enabled=%v region=%s channel=%s", guild.WatchlistExpansion, guild.WatchlistRegion, guild.WatchlistChannelID))
	}

	var lists []models.WatchlistList
	db.Where("guild_id = ? AND is_personal = ?", guild.GuildID, false).Order("is_default DESC, name ASC").Find(&lists)

	embed := BuildGuildSettingsEmbed(guild, lists)
	_ = respondWithEmbed(s, i, embed, nil, true)
}
