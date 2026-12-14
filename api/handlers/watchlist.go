package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/i18n"
	"perfectOddsBot/services/watchlistService"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func (h *Handler) HandleListGuilds(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	guilds, err := h.Auth.FetchUserMutualGuilds(sess)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if guilds == nil {
		guilds = []auth.MutualGuild{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"guilds": guilds})
}

func (h *Handler) HandleMediaSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"results": []interface{}{}})
		return
	}
	typesParam := strings.TrimSpace(r.URL.Query().Get("types"))
	allowedTypes := []string{models.MediaTypeMovie, models.MediaTypeTV}
	if strings.EqualFold(typesParam, "all") {
		allowedTypes = []string{models.MediaTypeMovie, models.MediaTypeTV, models.MediaTypeBook}
	} else if typesParam != "" {
		if norm, err := watchlistService.NormalizeMediaTypesInput(typesParam); err == nil {
			allowedTypes = strings.Split(norm, ",")
		}
	}

	langParam := strings.TrimSpace(r.URL.Query().Get("lang"))
	tmdbLang := i18n.TMDBLanguage(i18n.NormalizeLocale(langParam))
	results, err := extService.SearchMedia(watchlistService.GetMediaProvider(), query, allowedTypes, tmdbLang)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	type searchDTO struct {
		Source      string `json:"source"`
		ExternalID  string `json:"externalId"`
		MediaType   string `json:"mediaType"`
		Title       string `json:"title"`
		ReleaseYear int    `json:"releaseYear"`
		Token       string `json:"token"`
	}
	out := make([]searchDTO, 0, len(results))
	for _, res := range results {
		out = append(out, searchDTO{
			Source:      res.Source,
			ExternalID:  res.ExternalID,
			MediaType:   res.MediaType,
			Title:       res.Title,
			ReleaseYear: res.ReleaseYear,
			Token:       extService.FormatAutocompleteValue(res),
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"results": out})
}

func (h *Handler) HandleGuildOverview(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	g := gCtx.Guild

	var titlesCount, listsCount, pollsCount, activeBetsCount, totalBetsCount, membersCount int64
	h.DB.Model(&models.Bet{}).Where("guild_id = ? AND active = ? AND paid = ?", guildID, true, false).Count(&activeBetsCount)
	h.DB.Model(&models.Bet{}).Where("guild_id = ?", guildID).Count(&totalBetsCount)
	h.DB.Model(&models.User{}).Where("guild_id = ?", guildID).Count(&membersCount)
	if g.WatchlistExpansion {
		h.DB.Model(&models.WatchlistItem{}).Where("guild_id = ?", guildID).Count(&titlesCount)
		h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", guildID, false).Count(&listsCount)
		h.DB.Model(&models.WatchlistPoll{}).Where("guild_id = ?", guildID).Count(&pollsCount)
	}

	// Top 5 leaderboard preview
	type overviewLeaderDTO struct {
		Rank          int     `json:"rank"`
		Username      string  `json:"username"`
		Points        float64 `json:"points"`
		TotalBetsWon  int     `json:"totalBetsWon"`
		TotalBetsLost int     `json:"totalBetsLost"`
		IsCurrentUser bool    `json:"isCurrentUser"`
	}
	var topUsers []models.User
	h.DB.Where("guild_id = ?", guildID).Order("points DESC").Limit(5).Find(&topUsers)
	topLeaders := make([]overviewLeaderDTO, 0, len(topUsers))
	for idx, u := range topUsers {
		name := u.DiscordID
		if u.Username != nil && *u.Username != "" {
			name = *u.Username
		}
		topLeaders = append(topLeaders, overviewLeaderDTO{
			Rank:          idx + 1,
			Username:      name,
			Points:        math.Round(u.Points*10) / 10,
			TotalBetsWon:  u.TotalBetsWon,
			TotalBetsLost: u.TotalBetsLost,
			IsCurrentUser: u.DiscordID == gCtx.Session.UserID,
		})
	}

	// Current user's standing
	type overviewMeDTO struct {
		Rank            int     `json:"rank"`
		TotalMembers    int64   `json:"totalMembers"`
		Points          float64 `json:"points"`
		TotalBetsWon    int     `json:"totalBetsWon"`
		TotalBetsLost   int     `json:"totalBetsLost"`
		HandCount       int64   `json:"handCount"`
		OpenWagersCount int64   `json:"openWagersCount"`
	}
	var curUser models.User
	var meDTO *overviewMeDTO
	if err := h.DB.Where("guild_id = ? AND discord_id = ?", guildID, gCtx.Session.UserID).First(&curUser).Error; err == nil && curUser.ID > 0 {
		var ahead int64
		h.DB.Model(&models.User{}).Where("guild_id = ? AND points > ?", guildID, curUser.Points).Count(&ahead)
		var openWagersCount int64
		h.DB.Model(&models.BetEntry{}).
			Joins("JOIN bets ON bets.id = bet_entries.bet_id").
			Where("bet_entries.user_id = ? AND bets.guild_id = ? AND bets.paid = ?", curUser.ID, guildID, false).
			Count(&openWagersCount)
		var handCount int64
		if g.CardDrawingEnabled {
			h.DB.Model(&models.UserInventory{}).Where("user_id = ? AND guild_id = ?", curUser.ID, guildID).Count(&handCount)
		}
		meDTO = &overviewMeDTO{
			Rank:            int(ahead) + 1,
			TotalMembers:    membersCount,
			Points:          math.Round(curUser.Points*10) / 10,
			TotalBetsWon:    curUser.TotalBetsWon,
			TotalBetsLost:   curUser.TotalBetsLost,
			HandCount:       handCount,
			OpenWagersCount: openWagersCount,
		}
	}

	// Open bets preview (up to 5)
	type overviewOpenBetDTO struct {
		ID            uint           `json:"id"`
		Description   string         `json:"description"`
		Option1       string         `json:"option1"`
		Option2       string         `json:"option2"`
		Odds1         int            `json:"odds1"`
		Odds2         int            `json:"odds2"`
		Options       []betOptionDTO `json:"options,omitempty"`
		IsMultiOption bool           `json:"isMultiOption"`
		BetsOption1   int            `json:"betsOption1"`
		BetsOption2   int            `json:"betsOption2"`
		ClosesAt      *time.Time     `json:"closesAt"`
		Type          string         `json:"type"`
		MyWagerTotal  int            `json:"myWagerTotal"`
	}
	var rawOpenBets []models.Bet
	h.DB.Where("guild_id = ? AND active = ? AND paid = ?", guildID, true, false).
		Order("created_at DESC").Limit(5).Find(&rawOpenBets)
	myWagerByBet := make(map[uint]int)
	if len(rawOpenBets) > 0 && curUser.ID > 0 {
		betIDs := make([]uint, 0, len(rawOpenBets))
		for _, b := range rawOpenBets {
			betIDs = append(betIDs, b.ID)
		}
		var myEntries []models.BetEntry
		h.DB.Where("user_id = ? AND bet_id IN ?", curUser.ID, betIDs).Find(&myEntries)
		for _, e := range myEntries {
			myWagerByBet[e.BetID] += e.Amount
		}
	}
	optsByBet, countsByBetOpt := loadBetOptionsAndCounts(h.DB, rawOpenBets)
	openBets := make([]overviewOpenBetDTO, 0, len(rawOpenBets))
	for _, b := range rawOpenBets {
		betType := classifyBetType(b)
		counts := countsByBetOpt[b.ID]
		opt1Count := counts[1]
		opt2Count := counts[2]
		if opt1Count == 0 && opt2Count == 0 && (b.BetsOption1 > 0 || b.BetsOption2 > 0) {
			opt1Count = b.BetsOption1
			opt2Count = b.BetsOption2
		}
		optionDTOs, isMulti := buildBetOptionDTOs(b, optsByBet[b.ID], counts)
		openBets = append(openBets, overviewOpenBetDTO{
			ID:            b.ID,
			Description:   b.Description,
			Option1:       b.Option1,
			Option2:       b.Option2,
			Odds1:         b.Odds1,
			Odds2:         b.Odds2,
			Options:       optionDTOs,
			IsMultiOption: isMulti,
			BetsOption1:   opt1Count,
			BetsOption2:   opt2Count,
			ClosesAt:      b.GameStartDate,
			Type:          betType,
			MyWagerTotal:  myWagerByBet[b.ID],
		})
	}

	// Recent activity preview (latest 5, filtered when Movie Club is disabled)
	var recentActivity []models.WatchlistActivity
	actQ := h.DB.Where("guild_id = ?", guildID)
	if !g.WatchlistExpansion {
		actQ = actQ.Where("category IN ?", []string{models.ActivityCategoryBet, models.ActivityCategoryConsole, models.ActivityCategoryCard})
	}
	actQ.Order("created_at DESC").Limit(5).Find(&recentActivity)
	if recentActivity == nil {
		recentActivity = []models.WatchlistActivity{}
	}

	// Now Watching preview (only when Movie Club / Watchlist is enabled)
	type overviewNowWatchingDTO struct {
		ID                   uint    `json:"id"`
		Title                string  `json:"title"`
		ReleaseYear          int     `json:"releaseYear"`
		MediaType            string  `json:"mediaType"`
		PosterURL            string  `json:"posterUrl"`
		ExternalRating       float64 `json:"externalRating"`
		ExternalRatingSource string  `json:"externalRatingSource"`
		AddedByUsername      string  `json:"addedByUsername"`
	}
	nowWatching := make([]overviewNowWatchingDTO, 0)
	if g.WatchlistExpansion {
		var watchingItems []models.WatchlistItem
		h.DB.Where("guild_id = ? AND status = ?", guildID, models.WatchlistStatusWatching).
			Order("selected_at DESC, updated_at DESC").Limit(2).Find(&watchingItems)
		for _, it := range watchingItems {
			nowWatching = append(nowWatching, overviewNowWatchingDTO{
				ID:                   it.ID,
				Title:                it.Title,
				ReleaseYear:          it.ReleaseYear,
				MediaType:            it.MediaType,
				PosterURL:            it.PosterURL,
				ExternalRating:       it.ExternalRating,
				ExternalRatingSource: it.ExternalRatingSource,
				AddedByUsername:      it.AddedByUsername,
			})
		}
	}

	// Active guild-wide card effects (only when Card Drawing is enabled)
	type overviewActiveEffectDTO struct {
		Name      string    `json:"name"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	activeEffects := make([]overviewActiveEffectDTO, 0)
	if g.CardDrawingEnabled {
		now := time.Now()
		if g.EmperorActiveUntil != nil && g.EmperorActiveUntil.After(now) {
			activeEffects = append(activeEffects, overviewActiveEffectDTO{Name: "The Emperor", ExpiresAt: *g.EmperorActiveUntil})
		}
		if g.BagmanActiveUntil != nil && g.BagmanActiveUntil.After(now) {
			activeEffects = append(activeEffects, overviewActiveEffectDTO{Name: "The Bagman", ExpiresAt: *g.BagmanActiveUntil})
		}
		if g.PoolDrainUntil != nil && g.PoolDrainUntil.After(now) {
			activeEffects = append(activeEffects, overviewActiveEffectDTO{Name: "The Devil (Pool Drain)", ExpiresAt: *g.PoolDrainUntil})
		}
	}

	shareURL := ""
	if g.WatchlistShareToken != nil && *g.WatchlistShareToken != "" {
		shareURL = auth.RequestBaseURL(r, h.BaseURL) + "/share/" + *g.WatchlistShareToken
	}

	memberRoles := h.resolveMemberRoles(guildID, gCtx.Session.UserID)
	customBetPassCount := common.CountUserStoreItem(h.DB, guildID, gCtx.Session.UserID, models.UtilityCustomBetPass)
	canCreateCustomBets := g.CanCreateCustomBet(gCtx.Mutual.IsAdmin, memberRoles) || customBetPassCount > 0
	canManageAllCustomBets := g.CanManageAllCustomBets(gCtx.Mutual.IsAdmin, memberRoles)
	var unreviewedIntegrityAlerts int64
	var pendingStoreFulfillments int64
	if gCtx.Mutual.IsAdmin {
		h.DB.Model(&models.BetIntegrityAlert{}).
			Where("guild_id = ? AND reviewed = ?", guildID, false).
			Count(&unreviewedIntegrityAlerts)
		h.DB.Model(&models.StorePurchase{}).
			Where("guild_id = ? AND status = ? AND deleted_at IS NULL", guildID, models.StorePurchasePending).
			Count(&pendingStoreFulfillments)
	}

	var sportSubsCount int64
	h.DB.Model(&models.GuildSportSubscription{}).Where("guild_id = ?", guildID).Count(&sportSubsCount)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guild": map[string]interface{}{
			"id":                             guildID,
			"name":                           gCtx.Mutual.Name,
			"iconUrl":                        gCtx.Mutual.IconURL,
			"isAdmin":                        gCtx.Mutual.IsAdmin,
			"isOwner":                        gCtx.Mutual.IsOwner,
			"premiumEnabled":                 g.HasPremiumAccess(),
			"premiumStatus":                  g.PremiumStatus(),
			"premiumTrialEndsAt":             g.PremiumTrialEndsAt,
			"premiumTrialAvailable":          g.CanStartPremiumTrial(),
			"watchlistExpansion":             g.WatchlistExpansion,
			"watchlistClubName":              g.WatchlistClubName,
			"cardDrawingEnabled":             g.CardDrawingEnabled,
			"tarotExpansion":                 g.TarotExpansion,
			"collegiateExpansion":            g.CollegiateExpansion,
			"syndicateExpansion":             g.SyndicateExpansion,
			"subscribedTeam":                 g.SubscribedTeam,
			"sportSubscriptionsCount":        sportSubsCount,
			"betChannelConfigured":           strings.TrimSpace(g.BetChannelID) != "",
			"watchlistChannelConfigured":     strings.TrimSpace(g.WatchlistChannelID) != "",
			"pointsPerMessage":               g.PointsPerMessage,
			"startingPoints":                 g.StartingPoints,
			"cardDrawCost":                   g.CardDrawCost,
			"cardDrawCooldownMinutes":        g.CardDrawCooldownMinutes,
			"shareUrl":                       shareURL,
			"customBetsMode":                 g.NormalizedCustomBetsMode(),
			"canCreateCustomBets":            canCreateCustomBets,
			"hasCustomBetPass":               customBetPassCount > 0,
			"customBetPassCount":             customBetPassCount,
			"canManageAllCustomBets":         canManageAllCustomBets,
			"hasDesignatedCustomBetRole":     g.HasDesignatedCustomBetRole(memberRoles),
			"unreviewedIntegrityAlertsCount": unreviewedIntegrityAlerts,
			"pendingStoreFulfillmentsCount":  pendingStoreFulfillments,
			"language":                       i18n.GuildLocale(g),
			"currencyName":                   g.CurrencyName,
			"currencyEmoji":                  g.CurrencyEmoji,
		},
		"counts": map[string]interface{}{
			"titles":     titlesCount,
			"lists":      listsCount,
			"polls":      pollsCount,
			"activeBets": activeBetsCount,
			"totalBets":  totalBetsCount,
			"members":    membersCount,
			"pool":       math.Round(g.Pool*10) / 10,
		},
		"me":             meDTO,
		"openBets":       openBets,
		"topLeaders":     topLeaders,
		"recentActivity": recentActivity,
		"nowWatching":    nowWatching,
		"activeEffects":  activeEffects,
	})
}

func (h *Handler) HandleGetLists(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	defaultChan := gCtx.Guild.WatchlistChannelID
	if defaultChan == "" {
		defaultChan = gCtx.Guild.BetChannelID
	}
	_, _ = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, defaultChan)

	var lists []models.WatchlistList
	h.DB.Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).
		Order("is_default DESC, name ASC").Find(&lists)

	writeJSON(w, http.StatusOK, map[string]interface{}{"lists": lists})
}

func (h *Handler) HandleCreateList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		Name               string `json:"name"`
		AllowedMediaTypes  string `json:"allowedMediaTypes"`
		MaxItemsPerUser    int    `json:"maxItemsPerUser"`
		BettingEnabled     *bool  `json:"bettingEnabled"`
		IsDefault          bool   `json:"isDefault"`
		ChannelID          string `json:"channelId"`
		ScheduleType       string `json:"scheduleType"`
		ScheduleDay        int    `json:"scheduleDay"`
		ScheduleHour       int    `json:"scheduleHour"`
		ScheduleTimezone   string `json:"scheduleTimezone"`
		AutoCreateThread   *bool  `json:"autoCreateThread"`
		ThreadSpoiler      *bool    `json:"threadSpoiler"`
		ThreadNameTemplate string   `json:"threadNameTemplate"`
		SpinCount          int      `json:"spinCount"`
		SpinRiggingEnabled *bool    `json:"spinRiggingEnabled"`
		WeightPerTicket    *float64 `json:"weightPerTicket"`
		MaxWeightPerItem   *float64 `json:"maxWeightPerItem"`
		MaxBoostsPerUser   *int     `json:"maxBoostsPerUser"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "List name is required")
		return
	}
	slug := watchlistService.Slugify(body.Name)
	if slug == watchlistService.PersonalListSlug {
		writeError(w, http.StatusBadRequest, "List name 'personal' is reserved")
		return
	}

	var dup int64
	h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ? AND slug = ?", gCtx.Guild.GuildID, false, slug).Count(&dup)
	if dup > 0 {
		writeError(w, http.StatusConflict, "A list with that name already exists")
		return
	}

	typesNorm, err := watchlistService.NormalizeMediaTypesInput(body.AllowedMediaTypes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.MaxItemsPerUser < 0 {
		body.MaxItemsPerUser = 0
	}
	betting := true
	if body.BettingEnabled != nil {
		betting = *body.BettingEnabled
	}
	schedType := body.ScheduleType
	if schedType == "" {
		schedType = models.ScheduleTypeNone
	}
	tz := body.ScheduleTimezone
	if tz == "" {
		tz = "America/New_York"
	}
	nextSpin, err := watchlistService.ComputeNextSpinAt(schedType, body.ScheduleDay, body.ScheduleHour, tz, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if body.IsDefault {
		h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Update("is_default", false)
	}

	autoThread := false
	if body.AutoCreateThread != nil {
		autoThread = *body.AutoCreateThread
	}
	threadSpoiler := true
	if body.ThreadSpoiler != nil {
		threadSpoiler = *body.ThreadSpoiler
	}
	threadTemplate := strings.TrimSpace(body.ThreadNameTemplate)
	if threadTemplate == "" {
		threadTemplate = "{list} #{num} -- {title}"
	}
	if body.SpinCount < 0 {
		body.SpinCount = 0
	}
	chID := strings.TrimSpace(body.ChannelID)
	if err := h.validateGuildChannel(gCtx.Guild.GuildID, chID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	spinRigging := false
	if body.SpinRiggingEnabled != nil {
		spinRigging = *body.SpinRiggingEnabled
	}
	weightPerTicket := 1.0
	if body.WeightPerTicket != nil {
		if *body.WeightPerTicket <= 0 || *body.WeightPerTicket > 10 {
			writeError(w, http.StatusBadRequest, "weightPerTicket must be > 0 and <= 10")
			return
		}
		weightPerTicket = *body.WeightPerTicket
	}
	maxWeight := 5.0
	if body.MaxWeightPerItem != nil {
		if *body.MaxWeightPerItem < 1 || *body.MaxWeightPerItem > 50 {
			writeError(w, http.StatusBadRequest, "maxWeightPerItem must be between 1 and 50")
			return
		}
		maxWeight = *body.MaxWeightPerItem
	}
	maxBoostsUser := 3
	if body.MaxBoostsPerUser != nil {
		if *body.MaxBoostsPerUser < 1 || *body.MaxBoostsPerUser > 50 {
			writeError(w, http.StatusBadRequest, "maxBoostsPerUser must be between 1 and 50")
			return
		}
		maxBoostsUser = *body.MaxBoostsPerUser
	}

	list := models.WatchlistList{
		GuildID:            gCtx.Guild.GuildID,
		IsPersonal:         false,
		IsDefault:          body.IsDefault,
		Name:               body.Name,
		Slug:               slug,
		AllowedMediaTypes:  typesNorm,
		MaxItemsPerUser:    body.MaxItemsPerUser,
		BettingEnabled:     betting,
		ChannelID:          chID,
		ScheduleType:       schedType,
		ScheduleDay:        body.ScheduleDay,
		ScheduleHour:       body.ScheduleHour,
		ScheduleTimezone:   tz,
		AutoCreateThread:   autoThread,
		ThreadSpoiler:      threadSpoiler,
		ThreadNameTemplate: threadTemplate,
		SpinCount:          body.SpinCount,
		SpinRiggingEnabled: spinRigging,
		WeightPerTicket:    weightPerTicket,
		MaxWeightPerItem:   maxWeight,
		MaxBoostsPerUser:   maxBoostsUser,
		NextSpinAt:         nextSpin,
	}
	if err := h.DB.Create(&list).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "create_list", list.Name, "Created from web console")

	writeJSON(w, http.StatusCreated, map[string]interface{}{"list": list})
}

func (h *Handler) HandleUpdateList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}

	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	var body struct {
		Name               *string `json:"name"`
		AllowedMediaTypes  *string `json:"allowedMediaTypes"`
		MaxItemsPerUser    *int    `json:"maxItemsPerUser"`
		BettingEnabled     *bool   `json:"bettingEnabled"`
		IsDefault          *bool   `json:"isDefault"`
		ChannelID          *string `json:"channelId"`
		ScheduleType       *string `json:"scheduleType"`
		ScheduleDay        *int    `json:"scheduleDay"`
		ScheduleHour       *int    `json:"scheduleHour"`
		ScheduleTimezone   *string `json:"scheduleTimezone"`
		AutoCreateThread   *bool   `json:"autoCreateThread"`
		ThreadSpoiler      *bool    `json:"threadSpoiler"`
		ThreadNameTemplate *string  `json:"threadNameTemplate"`
		SpinCount          *int     `json:"spinCount"`
		SpinRiggingEnabled *bool    `json:"spinRiggingEnabled"`
		WeightPerTicket    *float64 `json:"weightPerTicket"`
		MaxWeightPerItem   *float64 `json:"maxWeightPerItem"`
		MaxBoostsPerUser   *int     `json:"maxBoostsPerUser"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		newSlug := watchlistService.Slugify(*body.Name)
		if newSlug == watchlistService.PersonalListSlug {
			writeError(w, http.StatusBadRequest, "Reserved list name")
			return
		}
		list.Name = strings.TrimSpace(*body.Name)
		list.Slug = newSlug
	}
	if body.AllowedMediaTypes != nil {
		norm, nErr := watchlistService.NormalizeMediaTypesInput(*body.AllowedMediaTypes)
		if nErr != nil {
			writeError(w, http.StatusBadRequest, nErr.Error())
			return
		}
		list.AllowedMediaTypes = norm
	}
	if body.MaxItemsPerUser != nil && *body.MaxItemsPerUser >= 0 {
		list.MaxItemsPerUser = *body.MaxItemsPerUser
	}
	if body.BettingEnabled != nil {
		list.BettingEnabled = *body.BettingEnabled
	}
	if body.ChannelID != nil {
		chID := strings.TrimSpace(*body.ChannelID)
		if err := h.validateGuildChannel(gCtx.Guild.GuildID, chID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		list.ChannelID = chID
	}
	if body.AutoCreateThread != nil {
		list.AutoCreateThread = *body.AutoCreateThread
	}
	if body.ThreadSpoiler != nil {
		list.ThreadSpoiler = *body.ThreadSpoiler
	}
	if body.ThreadNameTemplate != nil {
		trimmed := strings.TrimSpace(*body.ThreadNameTemplate)
		if trimmed == "" {
			trimmed = "{list} #{num} -- {title}"
		}
		list.ThreadNameTemplate = trimmed
	}
	if body.SpinCount != nil && *body.SpinCount >= 0 {
		list.SpinCount = *body.SpinCount
	}
	if body.SpinRiggingEnabled != nil {
		if *body.SpinRiggingEnabled && !list.SpinRiggingEnabled {
			var openPools int64
			h.DB.Model(&models.WatchlistSpinPool{}).
				Where("list_id = ? AND resolved = ? AND deleted_at IS NULL", list.ID, false).
				Count(&openPools)
			if openPools > 0 {
				writeError(w, http.StatusConflict, "Cannot enable Wheel Boosts while an active Spin Prediction Pool exists on this list.")
				return
			}
		}
		list.SpinRiggingEnabled = *body.SpinRiggingEnabled
	}
	if body.WeightPerTicket != nil {
		if *body.WeightPerTicket <= 0 || *body.WeightPerTicket > 10 {
			writeError(w, http.StatusBadRequest, "weightPerTicket must be > 0 and <= 10")
			return
		}
		list.WeightPerTicket = *body.WeightPerTicket
	}
	if body.MaxWeightPerItem != nil {
		if *body.MaxWeightPerItem < 1 || *body.MaxWeightPerItem > 50 {
			writeError(w, http.StatusBadRequest, "maxWeightPerItem must be between 1 and 50")
			return
		}
		list.MaxWeightPerItem = *body.MaxWeightPerItem
	}
	if body.MaxBoostsPerUser != nil {
		if *body.MaxBoostsPerUser < 1 || *body.MaxBoostsPerUser > 50 {
			writeError(w, http.StatusBadRequest, "maxBoostsPerUser must be between 1 and 50")
			return
		}
		list.MaxBoostsPerUser = *body.MaxBoostsPerUser
	}
	if body.IsDefault != nil && *body.IsDefault {
		h.DB.Model(&models.WatchlistList{}).Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Update("is_default", false)
		list.IsDefault = true
	}

	schedChanged := false
	if body.ScheduleType != nil {
		list.ScheduleType = strings.ToLower(strings.TrimSpace(*body.ScheduleType))
		schedChanged = true
	}
	if body.ScheduleDay != nil {
		list.ScheduleDay = *body.ScheduleDay
		schedChanged = true
	}
	if body.ScheduleHour != nil {
		list.ScheduleHour = *body.ScheduleHour
		schedChanged = true
	}
	if body.ScheduleTimezone != nil && strings.TrimSpace(*body.ScheduleTimezone) != "" {
		list.ScheduleTimezone = strings.TrimSpace(*body.ScheduleTimezone)
		schedChanged = true
	}
	if schedChanged {
		nextSpin, sErr := watchlistService.ComputeNextSpinAt(list.ScheduleType, list.ScheduleDay, list.ScheduleHour, list.ScheduleTimezone, time.Now())
		if sErr != nil {
			writeError(w, http.StatusBadRequest, sErr.Error())
			return
		}
		list.NextSpinAt = nextSpin
	}

	if err := h.DB.Save(&list).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "update_list", list.Name, "Updated from web console")

	writeJSON(w, http.StatusOK, map[string]interface{}{"list": list})
}

func (h *Handler) HandleDeleteList(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}
	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	h.DB.Where("list_id = ?", list.ID).Delete(&models.WatchlistItem{})
	h.DB.Delete(&list)
	if list.IsDefault {
		var next models.WatchlistList
		if err := h.DB.Where("guild_id = ? AND is_personal = ?", gCtx.Guild.GuildID, false).Order("id ASC").First(&next).Error; err == nil {
			next.IsDefault = true
			h.DB.Save(&next)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "delete_list", list.Name, "Deleted from web console")

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type itemResponseDTO struct {
	models.WatchlistItem
	Genres        []string            `json:"genres"`
	Providers     map[string][]string `json:"providers"`
	ServerRating  float64             `json:"serverRating"`
	RatingCount   int                 `json:"ratingCount"`
	UserRating    *float64            `json:"userRating,omitempty"`
	UserReview    string                 `json:"userReview,omitempty"`
	RecentReviews []reviewDTO            `json:"recentReviews"`
	Metadata      map[string]interface{} `json:"metadata,omitempty"`
	SpinWeight    float64                `json:"spinWeight,omitempty"`
	SpinOddsPct   float64             `json:"spinOddsPct,omitempty"`
	BoostCount    int                 `json:"boostCount,omitempty"`
	Boosters      []string            `json:"boosters,omitempty"`
	MyBoostCount  int                 `json:"myBoostCount,omitempty"`
}

type reviewDTO struct {
	UserDiscordID string  `json:"userDiscordId"`
	Username      string  `json:"username"`
	Score         float64 `json:"score"`
	Review        string  `json:"review"`
}

func (h *Handler) buildItemDTOs(items []models.WatchlistItem, currentUserID string) []itemResponseDTO {
	if len(items) == 0 {
		return []itemResponseDTO{}
	}
	ids := make([]uint, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	var ratings []models.WatchlistRating
	h.DB.Where("watchlist_item_id IN ?", ids).Order("updated_at DESC").Find(&ratings)

	ratingsByItem := make(map[uint][]models.WatchlistRating)
	for _, r := range ratings {
		ratingsByItem[r.WatchlistItemID] = append(ratingsByItem[r.WatchlistItemID], r)
	}

	out := make([]itemResponseDTO, 0, len(items))
	for _, it := range items {
		rs := ratingsByItem[it.ID]
		sum := 0.0
		var userScore *float64
		userRev := ""
		reviews := make([]reviewDTO, 0)
		for _, r := range rs {
			sum += r.Score
			if currentUserID != "" && r.UserDiscordID == currentUserID {
				sc := r.Score
				userScore = &sc
				userRev = r.Review
			}
			if strings.TrimSpace(r.Review) != "" && len(reviews) < 5 {
				reviews = append(reviews, reviewDTO{
					UserDiscordID: r.UserDiscordID,
					Username:      r.Username,
					Score:         r.Score,
					Review:        r.Review,
				})
			}
		}
		avg := 0.0
		if len(rs) > 0 {
			avg = float64(int((sum/float64(len(rs)))*10+0.5)) / 10
		}
		if strings.EqualFold(it.ExternalRatingLabel(), "IMDb") {
			it.ExternalRatingSource = "imdb"
		}
		out = append(out, itemResponseDTO{
			WatchlistItem: it,
			Genres:        it.GenresSlice(),
			Providers:     it.ProvidersMap(),
			ServerRating:  avg,
			RatingCount:   len(rs),
			UserRating:    userScore,
			UserReview:    userRev,
			RecentReviews: reviews,
			Metadata:      it.MetadataMap(),
		})
	}
	return out
}

func (h *Handler) HandleGetItems(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	q := h.DB.Model(&models.WatchlistItem{}).Where("guild_id = ?", gCtx.Guild.GuildID)

	if listIDStr := strings.TrimSpace(r.URL.Query().Get("listId")); listIDStr != "" && listIDStr != "all" {
		if id, err := strconv.ParseUint(listIDStr, 10, 64); err == nil {
			q = q.Where("list_id = ?", id)
		}
	}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	if mtype := strings.TrimSpace(r.URL.Query().Get("type")); mtype != "" && mtype != "all" {
		q = q.Where("media_type = ?", mtype)
	}
	if search := strings.TrimSpace(r.URL.Query().Get("q")); search != "" {
		q = q.Where("LOWER(title) LIKE LOWER(?)", "%"+search+"%")
	}

	var items []models.WatchlistItem
	q.Preload("Tags").
		Order("CASE status WHEN 'watching' THEN 0 WHEN 'unwatched' THEN 1 ELSE 2 END, created_at DESC").
		Find(&items)

	dtos := h.buildItemDTOs(items, gCtx.Session.UserID)

	// Enrich queued items on SpinRiggingEnabled lists with real live wheel odds.
	var riggedLists []models.WatchlistList
	h.DB.Where("guild_id = ? AND is_personal = ? AND spin_rigging_enabled = ?", gCtx.Guild.GuildID, false, true).Find(&riggedLists)
	if len(riggedLists) > 0 && len(dtos) > 0 {
		oddsByItem := make(map[uint]watchlistService.ItemSpinOdds)
		for idx := range riggedLists {
			l := &riggedLists[idx]
			var candidates []models.WatchlistItem
			h.DB.Where("list_id = ? AND status = ?", l.ID, models.WatchlistStatusUnwatched).Find(&candidates)
			if m, _, err := watchlistService.ComputeListSpinOdds(h.DB, l, candidates, gCtx.Session.UserID); err == nil {
				for k, v := range m {
					oddsByItem[k] = v
				}
			}
		}
		for idx := range dtos {
			if dtos[idx].Status != models.WatchlistStatusUnwatched {
				continue
			}
			if o, ok := oddsByItem[dtos[idx].ID]; ok {
				dtos[idx].SpinWeight = o.Weight
				dtos[idx].SpinOddsPct = o.OddsPct
				dtos[idx].BoostCount = o.BoostCount
				dtos[idx].Boosters = o.Boosters
				dtos[idx].MyBoostCount = o.UserBoosts
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items":                 dtos,
		"wheelBoostTicketCount": common.CountUserStoreItem(h.DB, gCtx.Guild.GuildID, gCtx.Session.UserID, models.UtilityWheelBoostTicket),
	})
}

func (h *Handler) HandleAddItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ListID     uint   `json:"listId"`
		MediaType  string `json:"mediaType"`
		ExternalID string `json:"externalId"`
		Query      string `json:"query"`
		Tags       string `json:"tags"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var list *models.WatchlistList
	if body.ListID > 0 {
		var l models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", body.ListID, gCtx.Guild.GuildID, false).First(&l).Error; err != nil {
			writeError(w, http.StatusNotFound, "Target list not found")
			return
		}
		list = &l
	} else {
		var err error
		list, err = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, gCtx.Guild.WatchlistChannelID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	tmdbLang := i18n.TMDBLanguage(i18n.GuildLocale(gCtx.Guild))
	provider := watchlistService.GetMediaProvider()
	mediaType := strings.TrimSpace(body.MediaType)
	externalID := strings.TrimSpace(body.ExternalID)
	if mediaType == "" || externalID == "" {
		ref := extService.ParseMediaRef(body.Query)
		switch ref.Kind {
		case "token", "tmdb_url":
			mediaType = ref.MediaType
			externalID = ref.ExternalID
		case "imdb":
			results, err := extService.SearchMedia(provider, ref.IMDbID, list.AllowedTypesSlice(), tmdbLang)
			if err != nil || len(results) == 0 {
				writeError(w, http.StatusBadRequest, "Could not resolve IMDb link for this list's allowed media types")
				return
			}
			mediaType = results[0].MediaType
			externalID = results[0].ExternalID
		default:
			writeError(w, http.StatusBadRequest, "Select a search result or paste a valid IMDb link")
			return
		}
	}

	region := gCtx.Guild.WatchlistRegion
	if region == "" {
		region = "US"
	}
	details, err := extService.GetMediaDetails(provider, mediaType, externalID, region, tmdbLang)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	res, err := watchlistService.AddItemToList(h.DB, gCtx.Guild, list, gCtx.Session.UserID, gCtx.Session.DisplayName, details, body.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	targetChan := list.ChannelID
	if targetChan == "" {
		targetChan = gCtx.Guild.WatchlistChannelID
	}
	if h.Session != nil && targetChan != "" {
		embed := watchlistService.BuildItemAddedEmbed(list, res.Item, res.ActiveUserCount, res.PointsAwarded)
		components := watchlistService.BuildItemActionComponents(list, res.Item)
		_, _ = h.Session.ChannelMessageSendComplex(targetChan, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		})
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{*res.Item}, gCtx.Session.UserID)
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"item":          dtos[0],
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleUpdateItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Preload("Tags").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	var body struct {
		Status           *string `json:"status"`
		Tags             *string `json:"tags"`
		ListID           *uint   `json:"listId"`
		AddedByDiscordID *string `json:"addedByDiscordId"`
		AddedByUsername  *string `json:"addedByUsername"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.Status != nil && *body.Status != item.Status {
		if err := watchlistService.UpdateItemStatus(h.DB, gCtx.Guild.GuildID, &item.List, &item, *body.Status, gCtx.Session.UserID, gCtx.Session.DisplayName, true); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	itemChanged := false
	if body.ListID != nil && *body.ListID > 0 && *body.ListID != item.ListID {
		var targetList models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", *body.ListID, gCtx.Guild.GuildID, false).First(&targetList).Error; err != nil {
			writeError(w, http.StatusNotFound, "Target list not found")
			return
		}
		dup, dupErr := watchlistService.FindDuplicateOnList(h.DB, targetList.ID, item.MediaType, item.ExternalSource, item.ExternalID, item.IMDbID, item.Title, item.ReleaseYear, item.ID)
		if dupErr != nil {
			writeError(w, http.StatusInternalServerError, dupErr.Error())
			return
		}
		if dup != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s is already on %s (status: %s).", dup.Title, targetList.Name, dup.Status))
			return
		}
		item.ListID = targetList.ID
		item.List = targetList
		itemChanged = true
	}

	if body.AddedByDiscordID != nil {
		item.AddedByDiscordID = strings.TrimSpace(*body.AddedByDiscordID)
		itemChanged = true
	}
	if body.AddedByUsername != nil {
		uname := strings.TrimSpace(*body.AddedByUsername)
		if uname == "" {
			uname = "User not found"
		}
		item.AddedByUsername = uname
		itemChanged = true
	} else if body.AddedByDiscordID != nil && item.AddedByDiscordID != "" {
		var u models.User
		if err := h.DB.Where("guild_id = ? AND discord_id = ?", gCtx.Guild.GuildID, item.AddedByDiscordID).First(&u).Error; err == nil && u.Username != nil && strings.TrimSpace(*u.Username) != "" {
			item.AddedByUsername = strings.TrimSpace(*u.Username)
		}
	}

	if itemChanged {
		if err := h.DB.Save(&item).Error; err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if body.Tags != nil {
		if err := watchlistService.SetItemTags(h.DB, gCtx.Guild.GuildID, &item, watchlistService.ParseTags(*body.Tags)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.DB.Preload("Tags").First(&item, item.ID)
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{item}, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"item": dtos[0]})
}

func (h *Handler) HandleDeleteItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	if err := watchlistService.RemoveItem(h.DB, gCtx.Guild.GuildID, &item.List, &item, gCtx.Session.UserID, gCtx.Session.DisplayName, gCtx.Mutual.IsAdmin); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) HandleRateItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	var body struct {
		Score  float64 `json:"score"`
		Review string  `json:"review"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	res, err := watchlistService.SubmitRating(h.DB, gCtx.Guild, &item.List, &item, gCtx.Session.UserID, gCtx.Session.DisplayName, body.Score, body.Review)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"rating":        res.Rating,
		"averageScore":  res.AverageScore,
		"ratingCount":   res.RatingCount,
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleTriggerSpin(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listID, err := strconv.ParseUint(r.PathValue("listId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid list ID")
		return
	}

	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", listID, gCtx.Guild.GuildID, false).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "List not found")
		return
	}

	channelID := list.ChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}
	if channelID == "" {
		channelID = gCtx.Guild.BetChannelID
	}

	spinRes, err := watchlistService.ExecuteWheelSpinDetailed(h.Session, h.DB, &list, channelID, gCtx.Session.UserID, gCtx.Session.DisplayName, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dtos := h.buildItemDTOs([]models.WatchlistItem{*spinRes.Winner}, gCtx.Session.UserID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"winner":        dtos[0],
		"list":          list,
		"threadId":      spinRes.ThreadID,
		"threadName":    spinRes.ThreadName,
		"threadWarning": spinRes.ThreadWarning,
		"winnerWeight":  spinRes.WinnerWeight,
		"winnerOddsPct": spinRes.WinnerOddsPct,
	})
}

func (h *Handler) HandleBoostWatchlistItem(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, ok := parseUintPath(r, "itemId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist item not found")
		return
	}
	var list models.WatchlistList
	if err := h.DB.Where("id = ? AND guild_id = ?", item.ListID, gCtx.Guild.GuildID).First(&list).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist not found")
		return
	}

	odds, remaining, err := watchlistService.ApplyWheelBoostTicket(
		h.DB, gCtx.Guild, &list, &item, gCtx.Session.UserID, gCtx.Session.DisplayName,
	)
	if err != nil {
		switch {
		case errors.Is(err, watchlistService.ErrNoBoostTickets),
			errors.Is(err, watchlistService.ErrBoostMaxPerUser),
			errors.Is(err, watchlistService.ErrBoostItemMaxWeight),
			errors.Is(err, watchlistService.ErrBoostSpinPoolActive):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"odds":                  odds,
		"wheelBoostTicketCount": remaining,
	})
}

func (h *Handler) HandleGetPolls(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var polls []models.WatchlistPoll
	h.DB.Preload("Options").Where("guild_id = ?", gCtx.Guild.GuildID).Order("closed ASC, created_at DESC").Limit(30).Find(&polls)

	type pollOptDTO struct {
		ID              uint   `json:"id"`
		WatchlistItemID *uint  `json:"watchlistItemId"`
		Label           string `json:"label"`
		Votes           int    `json:"votes"`
		UserVoted       bool   `json:"userVoted"`
	}
	type pollDTO struct {
		ID           uint         `json:"id"`
		ListID       uint         `json:"listId"`
		Title        string       `json:"title"`
		IsQuickCheck bool         `json:"isQuickCheck"`
		MultiVote    bool         `json:"multiVote"`
		Closed       bool         `json:"closed"`
		ExpiresAt    *time.Time   `json:"expiresAt"`
		WinnerItemID *uint        `json:"winnerItemId"`
		CreatedAt    time.Time    `json:"createdAt"`
		TotalVotes   int          `json:"totalVotes"`
		Options      []pollOptDTO `json:"options"`
	}

	out := make([]pollDTO, 0, len(polls))
	for _, p := range polls {
		var votes []models.WatchlistPollVote
		h.DB.Where("poll_id = ?", p.ID).Find(&votes)
		counts := make(map[uint]int)
		userVoted := make(map[uint]bool)
		for _, v := range votes {
			counts[v.OptionID]++
			if v.UserDiscordID == gCtx.Session.UserID {
				userVoted[v.OptionID] = true
			}
		}
		opts := make([]pollOptDTO, 0, len(p.Options))
		for _, o := range p.Options {
			opts = append(opts, pollOptDTO{
				ID:              o.ID,
				WatchlistItemID: o.WatchlistItemID,
				Label:           o.Label,
				Votes:           counts[o.ID],
				UserVoted:       userVoted[o.ID],
			})
		}
		out = append(out, pollDTO{
			ID:           p.ID,
			ListID:       p.ListID,
			Title:        p.Title,
			IsQuickCheck: p.IsQuickCheck,
			MultiVote:    p.MultiVote,
			Closed:       p.Closed,
			ExpiresAt:    p.ExpiresAt,
			WinnerItemID: p.WinnerItemID,
			CreatedAt:    p.CreatedAt,
			TotalVotes:   len(votes),
			Options:      opts,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"polls": out})
}

func (h *Handler) HandleCreatePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ListID          uint   `json:"listId"`
		Title           string `json:"title"`
		Count           int    `json:"count"`
		MultiVote       bool   `json:"multiVote"`
		DurationMinutes int    `json:"durationMinutes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var list *models.WatchlistList
	if body.ListID > 0 {
		var l models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", body.ListID, gCtx.Guild.GuildID, false).First(&l).Error; err != nil {
			writeError(w, http.StatusNotFound, "List not found")
			return
		}
		list = &l
	} else {
		var err error
		list, err = watchlistService.GetOrCreateDefaultServerList(h.DB, gCtx.Guild.GuildID, gCtx.Guild.WatchlistChannelID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if body.Count < 2 {
		body.Count = 5
	}
	if body.Count > 10 {
		body.Count = 10
	}

	var candidates []models.WatchlistItem
	h.DB.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
	if len(candidates) < 2 {
		writeError(w, http.StatusBadRequest, "List needs at least 2 unwatched titles to start a poll")
		return
	}

	picked := watchlistService.SampleUniformWithoutReplacement(candidates, body.Count)
	opts := make([]models.WatchlistPollOption, 0, len(picked))
	for idx := range picked {
		it := picked[idx]
		idCopy := it.ID
		label := it.Title
		if it.ReleaseYear > 0 {
			label = fmt.Sprintf("%s (%d)", it.Title, it.ReleaseYear)
		}
		opts = append(opts, models.WatchlistPollOption{WatchlistItemID: &idCopy, Label: label})
	}

	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = fmt.Sprintf("What should we watch from %s?", list.Name)
	}
	var expiresAt *time.Time
	if body.DurationMinutes > 0 {
		t := time.Now().UTC().Add(time.Duration(body.DurationMinutes) * time.Minute)
		expiresAt = &t
	}

	channelID := list.ChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}

	poll := models.WatchlistPoll{
		ListID:           list.ID,
		GuildID:          gCtx.Guild.GuildID,
		ChannelID:        channelID,
		Title:            title,
		CreatedByDiscord: gCtx.Session.UserID,
		MultiVote:        body.MultiVote,
		ExpiresAt:        expiresAt,
		Options:          opts,
	}
	if err := h.DB.Create(&poll).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil && channelID != "" {
		embed := watchlistService.BuildPollEmbed(&poll, list.Name, map[uint]int{}, 0, nil)
		components := watchlistService.BuildPollComponents(&poll, nil)
		if msg, sendErr := h.Session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil && msg != nil {
			poll.MessageID = msg.ID
			h.DB.Model(&poll).Update("message_id", msg.ID)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryPoll, "create_poll", poll.Title, "Created from web console")

	writeJSON(w, http.StatusCreated, map[string]interface{}{"poll": poll})
}

func (h *Handler) HandleVotePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	pollID, err := strconv.ParseUint(r.PathValue("pollId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid poll ID")
		return
	}
	var body struct {
		OptionID uint `json:"optionId"`
	}
	if err := decodeJSON(r, &body); err != nil || body.OptionID == 0 {
		writeError(w, http.StatusBadRequest, "optionId is required")
		return
	}

	var poll models.WatchlistPoll
	if err := h.DB.Preload("Options").Where("id = ? AND guild_id = ?", pollID, gCtx.Guild.GuildID).First(&poll).Error; err != nil {
		writeError(w, http.StatusNotFound, "Poll not found")
		return
	}

	res, err := watchlistService.TogglePollVote(h.DB, gCtx.Guild, &poll, body.OptionID, gCtx.Session.UserID, gCtx.Session.DisplayName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.Session != nil && poll.ChannelID != "" && poll.MessageID != "" {
		var votes []models.WatchlistPollVote
		h.DB.Where("poll_id = ?", poll.ID).Find(&votes)
		counts := make(map[uint]int)
		voters := make(map[string]bool)
		for _, v := range votes {
			counts[v.OptionID]++
			voters[v.UserDiscordID] = true
		}
		listName := "Watchlist"
		var l models.WatchlistList
		if h.DB.First(&l, poll.ListID).Error == nil {
			listName = l.Name
		}
		embed := watchlistService.BuildPollEmbed(&poll, listName, counts, len(voters), nil)
		components := watchlistService.BuildPollComponents(&poll, nil)
		_, _ = h.Session.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         poll.MessageID,
			Channel:    poll.ChannelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &components,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"added":         res.Added,
		"switched":      res.Switched,
		"pointsAwarded": res.PointsAwarded,
	})
}

func (h *Handler) HandleClosePoll(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	pollID, err := strconv.ParseUint(r.PathValue("pollId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid poll ID")
		return
	}

	var poll models.WatchlistPoll
	if err := h.DB.Preload("Options").Where("id = ? AND guild_id = ?", pollID, gCtx.Guild.GuildID).First(&poll).Error; err != nil {
		writeError(w, http.StatusNotFound, "Poll not found")
		return
	}

	res, err := watchlistService.ClosePoll(h.Session, h.DB, &poll, gCtx.Session.UserID, gCtx.Session.DisplayName, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"resolution": res})
}

func (h *Handler) HandleGuildActivity(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	q := h.DB.Where("guild_id = ?", gCtx.Guild.GuildID)
	if cat := strings.TrimSpace(r.URL.Query().Get("category")); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	var entries []models.WatchlistActivity
	q.Order("created_at DESC").Limit(150).Find(&entries)
	writeJSON(w, http.StatusOK, map[string]interface{}{"events": entries})
}

type communityReviewDTO struct {
	Score      float64 `json:"score"`
	Review     string  `json:"review"`
	RatedMonth string  `json:"ratedMonth"`
}

func (h *Handler) HandleGetCommunityReviews(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	itemID, err := strconv.ParseUint(r.PathValue("itemId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Where("id = ? AND guild_id = ?", itemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Item not found")
		return
	}

	var clauses []string
	var args []interface{}

	if imdbID := strings.TrimSpace(item.IMDbID); imdbID != "" {
		clauses = append(clauses, "(watchlist_items.im_db_id <> '' AND LOWER(watchlist_items.im_db_id) = LOWER(?))")
		args = append(args, imdbID)
	}
	if extSrc, extID := strings.TrimSpace(item.ExternalSource), strings.TrimSpace(item.ExternalID); extSrc != "" && extID != "" {
		clauses = append(clauses, "(LOWER(watchlist_items.external_source) = LOWER(?) AND watchlist_items.external_id = ? AND LOWER(watchlist_items.media_type) = LOWER(?))")
		args = append(args, extSrc, extID, strings.TrimSpace(item.MediaType))
	}
	if len(clauses) == 0 {
		if title := strings.TrimSpace(item.Title); title != "" && item.ReleaseYear > 0 {
			clauses = append(clauses, "(LOWER(watchlist_items.title) = LOWER(?) AND watchlist_items.release_year = ? AND LOWER(watchlist_items.media_type) = LOWER(?))")
			args = append(args, title, item.ReleaseYear, strings.TrimSpace(item.MediaType))
		} else {
			clauses = append(clauses, "watchlist_items.id = ?")
			args = append(args, item.ID)
		}
	}

	type communityRow struct {
		UserDiscordID string
		GuildID       string
		Score         float64
		Review        string
		CreatedAt     time.Time
	}

	var rows []communityRow
	if err := h.DB.Table("watchlist_ratings").
		Select("watchlist_ratings.user_discord_id, watchlist_ratings.guild_id, watchlist_ratings.score, watchlist_ratings.review, watchlist_ratings.created_at").
		Joins("JOIN watchlist_items ON watchlist_items.id = watchlist_ratings.watchlist_item_id").
		Where("watchlist_ratings.deleted_at IS NULL AND watchlist_items.deleted_at IS NULL").
		Where("("+strings.Join(clauses, " OR ")+")", args...).
		Order("watchlist_ratings.created_at DESC").
		Scan(&rows).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load community reviews")
		return
	}

	// Deduplicate by user across servers, preferring the newest entry with a written review.
	byUser := make(map[string]communityRow, len(rows))
	for _, row := range rows {
		row.Review = strings.TrimSpace(row.Review)
		key := strings.TrimSpace(row.UserDiscordID)
		if key == "" {
			key = fmt.Sprintf("anon-%s-%d", row.GuildID, row.CreatedAt.UnixNano())
		}
		existing, ok := byUser[key]
		if !ok {
			byUser[key] = row
			continue
		}
		if existing.Review == "" && row.Review != "" {
			byUser[key] = row
		}
	}

	deduped := make([]communityRow, 0, len(byUser))
	serverSet := make(map[string]struct{})
	var scoreSum float64
	for _, row := range byUser {
		deduped = append(deduped, row)
		scoreSum += row.Score
		if gID := strings.TrimSpace(row.GuildID); gID != "" {
			serverSet[gID] = struct{}{}
		}
	}

	sort.Slice(deduped, func(i, j int) bool {
		iHasRev := deduped[i].Review != ""
		jHasRev := deduped[j].Review != ""
		if iHasRev != jHasRev {
			return iHasRev
		}
		return deduped[i].CreatedAt.After(deduped[j].CreatedAt)
	})

	totalRatings := len(deduped)
	avgScore := 0.0
	if totalRatings > 0 {
		avgScore = math.Round((scoreSum/float64(totalRatings))*10) / 10
	}

	const maxCards = 20
	limit := totalRatings
	if limit > maxCards {
		limit = maxCards
	}
	cards := make([]communityReviewDTO, 0, limit)
	for i := 0; i < limit; i++ {
		month := ""
		if !deduped[i].CreatedAt.IsZero() {
			month = deduped[i].CreatedAt.Format("Jan 2006")
		}
		cards = append(cards, communityReviewDTO{
			Score:      deduped[i].Score,
			Review:     deduped[i].Review,
			RatedMonth: month,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"averageScore": avgScore,
		"totalRatings": totalRatings,
		"serverCount":  len(serverSet),
		"reviews":      cards,
	})
}
