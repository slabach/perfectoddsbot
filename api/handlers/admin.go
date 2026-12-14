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
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/watchlistService"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type teamOptionDTO struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ShortName    string `json:"shortName,omitempty"`
	Mascot       string `json:"mascot"`
	Conference   string `json:"conference"`
	Abbreviation string `json:"abbreviation"`
	LogoURL      string `json:"logoUrl"`
	Sport        string `json:"sport"`
}

func (h *Handler) HandleListTeams(w http.ResponseWriter, r *http.Request) {
	sport := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sport")))
	if sport == "" || sport == "cfb" || sport == "cbb" {
		sport = "college"
	}

	teams, err := extService.GetSubscriptionTeams(sport)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed to load %s team list: %v", strings.ToUpper(sport), err))
		return
	}

	out := make([]teamOptionDTO, 0, len(teams))
	for _, t := range teams {
		out = append(out, teamOptionDTO{
			ID:           t.ID,
			Name:         t.Name,
			ShortName:    t.ShortName,
			Mascot:       t.Mascot,
			Conference:   t.Conference,
			Abbreviation: t.Abbreviation,
			LogoURL:      t.LogoURL,
			Sport:        t.Sport,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"teams": out})
}

type channelDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type roleDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    int    `json:"color"`
	Position int    `json:"position"`
}

type betIntegrityAlertDTO struct {
	ID                  uint       `json:"id"`
	BetID               uint       `json:"betId"`
	BetDescription      string     `json:"betDescription"`
	WinningOption       int        `json:"winningOption"`
	WinningOptionName   string     `json:"winningOptionName"`
	CreatedByDiscordID  string     `json:"createdByDiscordId"`
	CreatedByUsername   string     `json:"createdByUsername"`
	ResolvedByDiscordID string     `json:"resolvedByDiscordId"`
	ResolvedByUsername  string     `json:"resolvedByUsername"`
	ResolverCreatedBet  bool       `json:"resolverCreatedBet"`
	Severity            string     `json:"severity"`
	StraightPayoutWon   float64    `json:"straightPayoutWon"`
	WinningParlayCount  int        `json:"winningParlayCount"`
	Source              string     `json:"source"`
	Reviewed            bool       `json:"reviewed"`
	ReviewedByDiscordID string     `json:"reviewedByDiscordId"`
	ReviewedAt          *time.Time `json:"reviewedAt"`
	CreatedAt           time.Time  `json:"createdAt"`
}

func (h *Handler) fetchGuildTextChannels(guildID string) []channelDTO {
	if h.Session == nil {
		return []channelDTO{}
	}
	channels, err := h.Session.GuildChannels(guildID)
	if err != nil {
		return []channelDTO{}
	}
	out := make([]channelDTO, 0)
	for _, ch := range channels {
		if ch.Type == discordgo.ChannelTypeGuildText || ch.Type == discordgo.ChannelTypeGuildNews {
			out = append(out, channelDTO{ID: ch.ID, Name: ch.Name})
		}
	}
	return out
}

func (h *Handler) fetchGuildRoles(guildID string) []roleDTO {
	if h.Session == nil {
		return []roleDTO{}
	}
	roles, err := h.Session.GuildRoles(guildID)
	if err != nil {
		return []roleDTO{}
	}
	out := make([]roleDTO, 0, len(roles))
	for _, role := range roles {
		// Skip @everyone (role.ID == guildID) and bot-managed integration roles
		if role.ID == guildID || role.Managed {
			continue
		}
		out = append(out, roleDTO{
			ID:       role.ID,
			Name:     role.Name,
			Color:    role.Color,
			Position: role.Position,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position > out[j].Position
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (h *Handler) resolveMemberRoles(guildID, userID string) []string {
	if h.Session == nil || guildID == "" || userID == "" {
		return nil
	}
	if h.Session.State != nil {
		if m, err := h.Session.State.Member(guildID, userID); err == nil && m != nil {
			return m.Roles
		}
	}
	if m, err := h.Session.GuildMember(guildID, userID); err == nil && m != nil {
		return m.Roles
	}
	return nil
}

func (h *Handler) loadBetIntegrityAlerts(guildID string) []betIntegrityAlertDTO {
	if h.DB == nil {
		return []betIntegrityAlertDTO{}
	}
	var openAlerts []models.BetIntegrityAlert
	h.DB.Where("guild_id = ? AND reviewed = ?", guildID, false).
		Order("created_at DESC").
		Find(&openAlerts)

	var reviewedAlerts []models.BetIntegrityAlert
	h.DB.Where("guild_id = ? AND reviewed = ?", guildID, true).
		Order("created_at DESC").
		Limit(25).
		Find(&reviewedAlerts)

	all := make([]models.BetIntegrityAlert, 0, len(openAlerts)+len(reviewedAlerts))
	all = append(all, openAlerts...)
	all = append(all, reviewedAlerts...)

	// Resolve missing creator usernames in one batch query for older rows
	missingCreatorIDs := make([]string, 0)
	seenMissing := make(map[string]bool)
	for _, a := range all {
		if a.CreatedByUsername == "" && !a.ResolverCreatedBet && a.CreatedByDiscordID != "" && !seenMissing[a.CreatedByDiscordID] {
			seenMissing[a.CreatedByDiscordID] = true
			missingCreatorIDs = append(missingCreatorIDs, a.CreatedByDiscordID)
		}
	}
	creatorNames := make(map[string]string)
	if len(missingCreatorIDs) > 0 {
		var creatorUsers []models.User
		h.DB.Where("guild_id = ? AND discord_id IN ?", guildID, missingCreatorIDs).Find(&creatorUsers)
		for _, u := range creatorUsers {
			if u.Username != nil && *u.Username != "" {
				creatorNames[u.DiscordID] = *u.Username
			}
		}
	}

	out := make([]betIntegrityAlertDTO, 0, len(all))
	for _, a := range all {
		creatorName := a.CreatedByUsername
		if creatorName == "" {
			if a.ResolverCreatedBet {
				creatorName = a.ResolvedByUsername
			} else if name, ok := creatorNames[a.CreatedByDiscordID]; ok {
				creatorName = name
			} else if a.CreatedByDiscordID != "" {
				creatorName = a.CreatedByDiscordID
			}
		}
		out = append(out, betIntegrityAlertDTO{
			ID:                  a.ID,
			BetID:               a.BetID,
			BetDescription:      a.BetDescription,
			WinningOption:       a.WinningOption,
			WinningOptionName:   a.WinningOptionName,
			CreatedByDiscordID:  a.CreatedByDiscordID,
			CreatedByUsername:   creatorName,
			ResolvedByDiscordID: a.ResolvedByDiscordID,
			ResolvedByUsername:  a.ResolvedByUsername,
			ResolverCreatedBet:  a.ResolverCreatedBet,
			Severity:            a.Severity,
			StraightPayoutWon:   a.StraightPayoutWon,
			WinningParlayCount:  a.WinningParlayCount,
			Source:              a.Source,
			Reviewed:            a.Reviewed,
			ReviewedByDiscordID: a.ReviewedByDiscordID,
			ReviewedAt:          a.ReviewedAt,
			CreatedAt:           a.CreatedAt,
		})
	}
	return out
}

type sportSubscriptionDTO struct {
	ID       uint   `json:"id"`
	Sport    string `json:"sport"`
	TeamID   string `json:"teamId"`
	TeamName string `json:"teamName"`
	LogoURL  string `json:"logoUrl"`
}

func (h *Handler) loadGuildSportSubscriptions(guildID string) []sportSubscriptionDTO {
	if h.DB == nil {
		return []sportSubscriptionDTO{}
	}
	var subs []models.GuildSportSubscription
	h.DB.Where("guild_id = ?", guildID).Order("sport ASC, id ASC").Find(&subs)
	out := make([]sportSubscriptionDTO, 0, len(subs))
	for _, s := range subs {
		out = append(out, sportSubscriptionDTO{
			ID:       s.ID,
			Sport:    s.Sport,
			TeamID:   s.TeamID,
			TeamName: s.TeamName,
			LogoURL:  s.LogoURL,
		})
	}
	return out
}

func (h *Handler) HandleGetSettings(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	g := gCtx.Guild

	shareURL := ""
	if g.WatchlistShareToken != nil && *g.WatchlistShareToken != "" {
		shareURL = auth.RequestBaseURL(r, h.BaseURL) + "/share/" + *g.WatchlistShareToken
	}

	subscribedTeam := ""
	if g.SubscribedTeam != nil {
		subscribedTeam = strings.TrimSpace(*g.SubscribedTeam)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"settings": map[string]interface{}{
			"watchlistExpansion":            g.WatchlistExpansion,
			"watchlistChannelId":            g.WatchlistChannelID,
			"watchlistClubName":             g.WatchlistClubName,
			"watchlistRegion":               g.WatchlistRegion,
			"watchlistRewardAdd":            g.WatchlistRewardAdd,
			"watchlistRewardVote":           g.WatchlistRewardVote,
			"watchlistRewardRate":           g.WatchlistRewardRate,
			"shareUrl":                      shareURL,
			"betChannelId":                  g.BetChannelID,
			"cardChannelId":                 g.CardChannelID,
			"pointsPerMessage":              g.PointsPerMessage,
			"startingPoints":                g.StartingPoints,
			"cardDrawingEnabled":            g.CardDrawingEnabled,
			"premiumEnabled":                g.HasPremiumAccess(),
			"premiumStatus":                 g.PremiumStatus(),
			"premiumTrialEndsAt":            g.PremiumTrialEndsAt,
			"premiumTrialAvailable":         g.CanStartPremiumTrial(),
			"subscribedTeam":                subscribedTeam,
			"tarotExpansion":                g.TarotExpansion,
			"collegiateExpansion":           g.CollegiateExpansion,
			"syndicateExpansion":            g.SyndicateExpansion,
			"broadcastAnnouncementsEnabled": g.BroadcastAnnouncementsEnabled,
			"customBetsMode":                g.NormalizedCustomBetsMode(),
			"customBetRoleIds":              g.CustomBetRoleIDsSlice(),
			"language":                      models.NormalizeGuildLanguage(g.Language),
			"currencyName":                  g.CurrencyName,
			"currencyEmoji":                 g.CurrencyEmoji,
			"dailyBaseReward":               g.EffectiveDailyBaseReward(),
			"storeFulfillmentChannelId":     g.StoreFulfillmentChannelID,
			"cardStorePriceMultiplier":      g.EffectiveCardStoreMultiplier(),
			"chatDropsEnabled":              g.ChatDropsEnabled,
			"chatDropChannelIds":            g.ChatDropChannelIDsSlice(),
			"chatDropMode":                  g.EffectiveChatDropMode(),
			"chatDropCooldownMinutes":       int(g.EffectiveChatDropCooldown().Minutes()),
			"chatDropMessageThreshold":      g.EffectiveChatDropThreshold(),
			"chatDropRewardMin":             func() float64 { minR, _ := g.EffectiveChatDropRewardRange(); return minR }(),
			"chatDropRewardMax":             func() float64 { _, maxR := g.EffectiveChatDropRewardRange(); return maxR }(),
			"chatDropMaxClaims":             g.EffectiveChatDropMaxClaims(),
			"weeklyQuestsEnabled":           g.WeeklyQuestsEnabled,
			"weeklyQuestRewardMultiplier":   g.EffectiveWeeklyQuestMultiplier(),
		},
		"sportSubscriptions": h.loadGuildSportSubscriptions(g.GuildID),
		"channels":           h.fetchGuildTextChannels(g.GuildID),
		"roles":              h.fetchGuildRoles(g.GuildID),
		"betIntegrityAlerts": h.loadBetIntegrityAlerts(g.GuildID),
	})
}

func (h *Handler) HandleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	g := gCtx.Guild

	var body struct {
		WatchlistExpansion            *bool     `json:"watchlistExpansion"`
		WatchlistChannelID            *string   `json:"watchlistChannelId"`
		WatchlistRegion               *string   `json:"watchlistRegion"`
		WatchlistRewardAdd            *float64  `json:"watchlistRewardAdd"`
		WatchlistRewardVote           *float64  `json:"watchlistRewardVote"`
		WatchlistRewardRate           *float64  `json:"watchlistRewardRate"`
		BetChannelID                  *string   `json:"betChannelId"`
		CardChannelID                 *string   `json:"cardChannelId"`
		PointsPerMessage              *float64  `json:"pointsPerMessage"`
		StartingPoints                *float64  `json:"startingPoints"`
		CardDrawingEnabled            *bool     `json:"cardDrawingEnabled"`
		SubscribedTeam                *string   `json:"subscribedTeam"`
		BroadcastAnnouncementsEnabled *bool     `json:"broadcastAnnouncementsEnabled"`
		CustomBetsMode                *string   `json:"customBetsMode"`
		CustomBetRoleIDs              *[]string `json:"customBetRoleIds"`
		Language                      *string   `json:"language"`
		CurrencyName                  *string   `json:"currencyName"`
		CurrencyEmoji                 *string   `json:"currencyEmoji"`
		DailyBaseReward               *float64  `json:"dailyBaseReward"`
		StoreFulfillmentChannelID     *string   `json:"storeFulfillmentChannelId"`
		CardStorePriceMultiplier      *float64  `json:"cardStorePriceMultiplier"`
		WatchlistClubName             *string   `json:"watchlistClubName"`
		ChatDropsEnabled              *bool     `json:"chatDropsEnabled"`
		ChatDropChannelIDs            *[]string `json:"chatDropChannelIds"`
		ChatDropMode                  *string   `json:"chatDropMode"`
		ChatDropCooldownMinutes       *int      `json:"chatDropCooldownMinutes"`
		ChatDropMessageThreshold      *int      `json:"chatDropMessageThreshold"`
		ChatDropRewardMin             *float64  `json:"chatDropRewardMin"`
		ChatDropRewardMax             *float64  `json:"chatDropRewardMax"`
		ChatDropMaxClaims             *int      `json:"chatDropMaxClaims"`
		WeeklyQuestsEnabled           *bool     `json:"weeklyQuestsEnabled"`
		WeeklyQuestRewardMultiplier   *float64  `json:"weeklyQuestRewardMultiplier"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if body.WatchlistExpansion != nil {
		g.WatchlistExpansion = *body.WatchlistExpansion
	}
	if body.WatchlistChannelID != nil {
		chID := strings.TrimSpace(*body.WatchlistChannelID)
		if err := h.validateGuildChannel(g.GuildID, chID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		g.WatchlistChannelID = chID
	}
	if body.WatchlistRegion != nil {
		reg := strings.ToUpper(strings.TrimSpace(*body.WatchlistRegion))
		if reg != "" {
			if len(reg) != 2 {
				writeError(w, http.StatusBadRequest, "Watchlist region must be a 2-letter country code (e.g. US, CA, GB)")
				return
			}
			g.WatchlistRegion = reg
		}
	}
	if body.WatchlistRewardAdd != nil && *body.WatchlistRewardAdd >= 0 {
		g.WatchlistRewardAdd = *body.WatchlistRewardAdd
	}
	if body.WatchlistRewardVote != nil && *body.WatchlistRewardVote >= 0 {
		g.WatchlistRewardVote = *body.WatchlistRewardVote
	}
	if body.WatchlistRewardRate != nil && *body.WatchlistRewardRate >= 0 {
		g.WatchlistRewardRate = *body.WatchlistRewardRate
	}
	if body.WatchlistClubName != nil {
		trimmed := strings.TrimSpace(*body.WatchlistClubName)
		if len([]rune(trimmed)) > 48 {
			writeError(w, http.StatusBadRequest, "watchlistClubName must be 48 characters or fewer")
			return
		}
		g.WatchlistClubName = trimmed
	}
	if body.BetChannelID != nil {
		chID := strings.TrimSpace(*body.BetChannelID)
		if err := h.validateGuildChannel(g.GuildID, chID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if g.BetChannelID != chID {
			g.CardThreadID = ""
		}
		g.BetChannelID = chID
	}
	if body.CardChannelID != nil {
		chID := strings.TrimSpace(*body.CardChannelID)
		if err := h.validateGuildChannel(g.GuildID, chID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		g.CardChannelID = chID
	}
	if body.PointsPerMessage != nil && *body.PointsPerMessage >= 0 {
		g.PointsPerMessage = *body.PointsPerMessage
	}
	if body.StartingPoints != nil && *body.StartingPoints >= 0 {
		g.StartingPoints = *body.StartingPoints
	}
	if body.CardDrawingEnabled != nil {
		g.CardDrawingEnabled = *body.CardDrawingEnabled
	}
	if body.BroadcastAnnouncementsEnabled != nil {
		g.BroadcastAnnouncementsEnabled = *body.BroadcastAnnouncementsEnabled
	}
	if body.Language != nil {
		g.Language = models.NormalizeGuildLanguage(*body.Language)
	}
	if body.CustomBetsMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*body.CustomBetsMode))
		if mode != models.CustomBetsModeAdmins && mode != models.CustomBetsModeRoles && mode != models.CustomBetsModeEveryone {
			writeError(w, http.StatusBadRequest, "customBetsMode must be 'admins', 'roles', or 'everyone'")
			return
		}
		g.CustomBetsMode = mode
	}
	if body.CustomBetRoleIDs != nil {
		if h.Session != nil && len(*body.CustomBetRoleIDs) > 0 {
			guildRoles := h.fetchGuildRoles(g.GuildID)
			validSet := make(map[string]bool, len(guildRoles))
			for _, role := range guildRoles {
				validSet[role.ID] = true
			}
			for _, rid := range *body.CustomBetRoleIDs {
				if !validSet[strings.TrimSpace(rid)] {
					writeError(w, http.StatusBadRequest, "One or more selected roles do not exist in this server")
					return
				}
			}
		}
		g.SetCustomBetRoleIDs(*body.CustomBetRoleIDs)
	}
	if body.SubscribedTeam != nil {
		trimmed := strings.TrimSpace(*body.SubscribedTeam)
		if trimmed == "" {
			g.SubscribedTeam = nil
		} else {
			if !g.HasPremiumAccess() {
				writeError(w, http.StatusForbidden, "Premium subscription is required to set a subscribed team")
				return
			}
			g.SubscribedTeam = &trimmed
		}
	}
	if body.DailyBaseReward != nil {
		if *body.DailyBaseReward < 1 || *body.DailyBaseReward > 1000000 {
			writeError(w, http.StatusBadRequest, "dailyBaseReward must be between 1 and 1,000,000")
			return
		}
		g.DailyBaseReward = *body.DailyBaseReward
	}
	if body.StoreFulfillmentChannelID != nil {
		chID := strings.TrimSpace(*body.StoreFulfillmentChannelID)
		if chID != "" {
			if err := h.validateGuildChannel(g.GuildID, chID); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		g.StoreFulfillmentChannelID = chID
	}
	if body.CardStorePriceMultiplier != nil {
		if *body.CardStorePriceMultiplier < 0.25 || *body.CardStorePriceMultiplier > 5.0 {
			writeError(w, http.StatusBadRequest, "cardStorePriceMultiplier must be between 0.25 and 5.0")
			return
		}
		g.CardStorePriceMultiplier = *body.CardStorePriceMultiplier
	}
	if body.CurrencyName != nil || body.CurrencyEmoji != nil {
		newName := g.CurrencyName
		if body.CurrencyName != nil {
			newName = strings.TrimSpace(*body.CurrencyName)
			if len([]rune(newName)) > 32 {
				writeError(w, http.StatusBadRequest, "currencyName must be 32 characters or fewer")
				return
			}
		}
		newEmoji := g.CurrencyEmoji
		if body.CurrencyEmoji != nil {
			newEmoji = strings.TrimSpace(*body.CurrencyEmoji)
			if len([]rune(newEmoji)) > 16 {
				writeError(w, http.StatusBadRequest, "currencyEmoji must be 16 characters or fewer")
				return
			}
		}
		changedCustom := newName != g.CurrencyName || newEmoji != g.CurrencyEmoji
		if changedCustom && (newName != "" || newEmoji != "") && !g.HasPremiumAccess() {
			writeError(w, http.StatusPaymentRequired, "Custom currency branding requires PerfectOdds Pro (or an active 14-day free trial)")
			return
		}
		g.CurrencyName = newName
		g.CurrencyEmoji = newEmoji
	}
	if body.ChatDropsEnabled != nil {
		g.ChatDropsEnabled = *body.ChatDropsEnabled
	}
	if body.ChatDropChannelIDs != nil {
		cleaned := make([]string, 0, len(*body.ChatDropChannelIDs))
		for _, chID := range *body.ChatDropChannelIDs {
			trimmed := strings.TrimSpace(chID)
			if trimmed == "" {
				continue
			}
			if err := h.validateGuildChannel(g.GuildID, trimmed); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			cleaned = append(cleaned, trimmed)
		}
		g.SetChatDropChannelIDs(cleaned)
	}
	if body.ChatDropMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*body.ChatDropMode))
		if mode != models.ChatDropModeQuickClaim && mode != models.ChatDropModeFlashChallenge && mode != models.ChatDropModeMixed {
			writeError(w, http.StatusBadRequest, "chatDropMode must be quick_claim, flash_challenge, or mixed")
			return
		}
		g.ChatDropMode = mode
	}
	if body.ChatDropCooldownMinutes != nil {
		if *body.ChatDropCooldownMinutes < 5 || *body.ChatDropCooldownMinutes > 1440 {
			writeError(w, http.StatusBadRequest, "chatDropCooldownMinutes must be between 5 and 1440")
			return
		}
		g.ChatDropCooldownMinutes = *body.ChatDropCooldownMinutes
	}
	if body.ChatDropMessageThreshold != nil {
		if *body.ChatDropMessageThreshold < 3 || *body.ChatDropMessageThreshold > 200 {
			writeError(w, http.StatusBadRequest, "chatDropMessageThreshold must be between 3 and 200")
			return
		}
		g.ChatDropMessageThreshold = *body.ChatDropMessageThreshold
	}
	if body.ChatDropRewardMin != nil {
		if *body.ChatDropRewardMin < 1 || *body.ChatDropRewardMin > 1000000 {
			writeError(w, http.StatusBadRequest, "chatDropRewardMin must be between 1 and 1,000,000")
			return
		}
		g.ChatDropRewardMin = math.Round(*body.ChatDropRewardMin)
	}
	if body.ChatDropRewardMax != nil {
		if *body.ChatDropRewardMax < 1 || *body.ChatDropRewardMax > 1000000 {
			writeError(w, http.StatusBadRequest, "chatDropRewardMax must be between 1 and 1,000,000")
			return
		}
		g.ChatDropRewardMax = math.Round(*body.ChatDropRewardMax)
	}
	if g.ChatDropRewardMax > 0 && g.ChatDropRewardMin > 0 && g.ChatDropRewardMax < g.ChatDropRewardMin {
		g.ChatDropRewardMax = g.ChatDropRewardMin
	}
	if body.ChatDropMaxClaims != nil {
		if *body.ChatDropMaxClaims < 1 || *body.ChatDropMaxClaims > 3 {
			writeError(w, http.StatusBadRequest, "chatDropMaxClaims must be between 1 and 3")
			return
		}
		g.ChatDropMaxClaims = *body.ChatDropMaxClaims
	}
	if body.WeeklyQuestsEnabled != nil {
		g.WeeklyQuestsEnabled = *body.WeeklyQuestsEnabled
	}
	if body.WeeklyQuestRewardMultiplier != nil {
		if *body.WeeklyQuestRewardMultiplier < 0.25 || *body.WeeklyQuestRewardMultiplier > 5.0 {
			writeError(w, http.StatusBadRequest, "weeklyQuestRewardMultiplier must be between 0.25 and 5.0")
			return
		}
		g.WeeklyQuestRewardMultiplier = *body.WeeklyQuestRewardMultiplier
	}

	if err := h.DB.Save(g).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, g.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "update_settings", g.GuildName, "Updated server settings from web console")

	h.HandleGetSettings(w, r)
}

func (h *Handler) HandleAddSportSubscription(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.HasPremiumAccess() {
		writeError(w, http.StatusForbidden, "Premium subscription (or active 14-day trial) is required to manage sports subscriptions")
		return
	}

	var body struct {
		Sport    string `json:"sport"`
		TeamID   string `json:"teamId"`
		TeamName string `json:"teamName"`
		LogoURL  string `json:"logoUrl"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	sub, err := guildService.AddGuildSportSubscription(h.DB, gCtx.Guild.GuildID, body.Sport, body.TeamID, body.TeamName, body.LogoURL)
	if err != nil {
		if errors.Is(err, guildService.ErrSubAlreadyExists) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "add_sport_subscription", sub.TeamName,
		fmt.Sprintf("Subscribed to %s (%s) auto-bets", sub.TeamName, extService.SubscriptionSportLabel(sub.Sport)))

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"subscription": sportSubscriptionDTO{
			ID:       sub.ID,
			Sport:    sub.Sport,
			TeamID:   sub.TeamID,
			TeamName: sub.TeamName,
			LogoURL:  sub.LogoURL,
		},
		"sportSubscriptions": h.loadGuildSportSubscriptions(gCtx.Guild.GuildID),
	})
}

func (h *Handler) HandleRemoveSportSubscription(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	subID, err := strconv.ParseUint(r.PathValue("subId"), 10, 64)
	if err != nil || subID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid subscription ID")
		return
	}

	if err := guildService.RemoveGuildSportSubscription(h.DB, gCtx.Guild.GuildID, uint(subID)); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Subscription not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                 true,
		"sportSubscriptions": h.loadGuildSportSubscriptions(gCtx.Guild.GuildID),
	})
}

func formatPortalActor(adminID, adminName string) string {
	if id := strings.TrimSpace(adminID); id != "" {
		return fmt.Sprintf("<@%s>", id)
	}
	if name := strings.TrimSpace(adminName); name != "" {
		return name
	}
	return "An admin"
}

func buildGivePointsEmbed(adminID, adminName, targetDiscordID string, amount, newPoints float64) *discordgo.MessageEmbed {
	actor := formatPortalActor(adminID, adminName)
	target := fmt.Sprintf("<@%s>", strings.TrimSpace(targetDiscordID))

	title := "💰 Points Awarded"
	color := watchlistService.ColorPerfectFallWin
	desc := fmt.Sprintf("%s gave **+%.1f pts** to %s.", actor, amount, target)
	if amount < 0 {
		title = "⚖️ Points Adjusted"
		color = watchlistService.ColorPerfectFallOrange
		desc = fmt.Sprintf("%s deducted **%.1f pts** from %s.", actor, math.Abs(amount), target)
	}

	return &discordgo.MessageEmbed{
		Title:       title,
		Description: desc,
		Color:       color,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "New Balance",
				Value:  fmt.Sprintf("%.1f pts", newPoints),
				Inline: true,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Updated via PerfectOddsBot Portal",
		},
	}
}

func buildResetPointsEmbed(adminID, adminName string, resetAmount float64, usersUpdated int64) *discordgo.MessageEmbed {
	actor := formatPortalActor(adminID, adminName)
	return &discordgo.MessageEmbed{
		Title:       "🔄 Server Points Reset",
		Description: fmt.Sprintf("%s reset all members' points to **%.1f pts** (%d member(s) updated).", actor, resetAmount, usersUpdated),
		Color:       watchlistService.ColorPerfectFallOrange,
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Updated via PerfectOddsBot Portal",
		},
	}
}

func (h *Handler) HandleGivePoints(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var body struct {
		DiscordID string  `json:"discordId"`
		Amount    float64 `json:"amount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	discordID := strings.TrimSpace(body.DiscordID)
	if discordID == "" {
		writeError(w, http.StatusBadRequest, "Member discordId is required")
		return
	}
	if math.IsNaN(body.Amount) || math.IsInf(body.Amount, 0) || body.Amount == 0 || math.Abs(body.Amount) > 1_000_000_000 {
		writeError(w, http.StatusBadRequest, "Amount must be a non-zero number up to 1,000,000,000")
		return
	}

	var user models.User
	res := h.DB.FirstOrCreate(&user, models.User{DiscordID: discordID, GuildID: guildID})
	if res.Error != nil {
		writeError(w, http.StatusInternalServerError, res.Error.Error())
		return
	}
	if res.RowsAffected == 1 {
		user.Points = gCtx.Guild.StartingPoints
	}

	displayName := ""
	if user.Username != nil {
		displayName = strings.TrimSpace(*user.Username)
	}
	if h.Session != nil && displayName == "" {
		if m, err := h.Session.GuildMember(guildID, discordID); err == nil && m != nil && m.User != nil {
			if nick := strings.TrimSpace(m.Nick); nick != "" {
				displayName = nick
			} else {
				displayName = strings.TrimSpace(common.GetUsernameFromUser(m.User))
			}
		}
	}
	if displayName != "" {
		common.UpdateUserUsername(h.DB, &user, displayName)
	} else {
		displayName = discordID
	}

	user.Points += body.Amount
	if user.Points < 0 {
		user.Points = 0
	}
	if err := h.DB.Save(&user).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil {
		if chID := strings.TrimSpace(gCtx.Guild.BetChannelID); chID != "" {
			embed := buildGivePointsEmbed(gCtx.Session.UserID, gCtx.Session.DisplayName, user.DiscordID, body.Amount, user.Points)
			_, _ = h.Session.ChannelMessageSendEmbed(chID, embed)
		}
	}

	watchlistService.LogActivity(h.DB, guildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "give_points", displayName,
		fmt.Sprintf("Adjusted %s's points by %+.1f (new balance: %.1f)", displayName, body.Amount, user.Points))

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":        true,
		"discordId": user.DiscordID,
		"username":  displayName,
		"amount":    body.Amount,
		"newPoints": user.Points,
	})
}

func (h *Handler) HandleResetPoints(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var body struct {
		Amount *float64 `json:"amount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	resetAmount := gCtx.Guild.StartingPoints
	if body.Amount != nil {
		resetAmount = *body.Amount
	} else if resetAmount <= 0 {
		resetAmount = 1000
	}
	if math.IsNaN(resetAmount) || math.IsInf(resetAmount, 0) || resetAmount < 0 || resetAmount > 1_000_000_000 {
		writeError(w, http.StatusBadRequest, "Reset amount must be between 0 and 1,000,000,000")
		return
	}

	res := h.DB.Model(&models.User{}).Where("guild_id = ?", guildID).Update("points", resetAmount)
	if res.Error != nil {
		writeError(w, http.StatusInternalServerError, res.Error.Error())
		return
	}

	if h.Session != nil {
		if chID := strings.TrimSpace(gCtx.Guild.BetChannelID); chID != "" {
			embed := buildResetPointsEmbed(gCtx.Session.UserID, gCtx.Session.DisplayName, resetAmount, res.RowsAffected)
			_, _ = h.Session.ChannelMessageSendEmbed(chID, embed)
		}
	}

	watchlistService.LogActivity(h.DB, guildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "reset_points", gCtx.Guild.GuildName,
		fmt.Sprintf("Reset all members' points to %.1f (%d updated)", resetAmount, res.RowsAffected))

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":           true,
		"amount":       resetAmount,
		"usersUpdated": res.RowsAffected,
	})
}

func (h *Handler) HandleStartPremiumTrial(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	endsAt, err := guildService.StartPremiumTrial(h.DB, gCtx.Guild)
	if err != nil {
		if errors.Is(err, guildService.ErrTrialNotEligible) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "start_premium_trial", gCtx.Guild.GuildName,
		fmt.Sprintf("Activated 14-day All-Sports Premium trial (ends %s)", endsAt.Format("Jan 2, 2006")))

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                    true,
		"premiumEnabled":        true,
		"premiumStatus":         models.PremiumStatusTrial,
		"premiumTrialEndsAt":    endsAt,
		"premiumTrialAvailable": false,
	})
}

func (h *Handler) HandleDismissIntegrityAlert(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	alertID, err := strconv.ParseUint(r.PathValue("alertId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid alert ID")
		return
	}

	now := time.Now().UTC()
	res := h.DB.Model(&models.BetIntegrityAlert{}).
		Where("id = ? AND guild_id = ?", alertID, gCtx.Guild.GuildID).
		Updates(map[string]interface{}{
			"reviewed":               true,
			"reviewed_by_discord_id": gCtx.Session.UserID,
			"reviewed_at":            &now,
		})
	if res.Error != nil {
		writeError(w, http.StatusInternalServerError, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		writeError(w, http.StatusNotFound, "Alert not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (h *Handler) HandleDismissAllIntegrityAlerts(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	now := time.Now().UTC()
	res := h.DB.Model(&models.BetIntegrityAlert{}).
		Where("guild_id = ? AND reviewed = ?", gCtx.Guild.GuildID, false).
		Updates(map[string]interface{}{
			"reviewed":               true,
			"reviewed_by_discord_id": gCtx.Session.UserID,
			"reviewed_at":            &now,
		})
	if res.Error != nil {
		writeError(w, http.StatusInternalServerError, res.Error.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "dismissed": res.RowsAffected})
}

func (h *Handler) HandleExportWatchlist(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var lists []models.WatchlistList
	var items []models.WatchlistItem
	var tags []models.WatchlistTag
	var ratings []models.WatchlistRating
	var polls []models.WatchlistPoll

	h.DB.Where("guild_id = ? AND is_personal = ?", guildID, false).Find(&lists)
	h.DB.Preload("Tags").Where("guild_id = ?", guildID).Find(&items)
	h.DB.Where("guild_id = ?", guildID).Find(&tags)
	h.DB.Where("guild_id = ?", guildID).Find(&ratings)
	h.DB.Preload("Options").Where("guild_id = ?", guildID).Find(&polls)

	filename := fmt.Sprintf("watchlist-backup-%s-%s.json", watchlistService.Slugify(gCtx.Mutual.Name), time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"exportedAt": time.Now().UTC(),
		"guildId":    guildID,
		"guildName":  gCtx.Mutual.Name,
		"lists":      lists,
		"items":      items,
		"tags":       tags,
		"ratings":    ratings,
		"polls":      polls,
	})
}

func (h *Handler) HandleGenerateShareLink(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	token := auth.RandomHex(18)
	gCtx.Guild.WatchlistShareToken = &token
	if err := h.DB.Save(gCtx.Guild).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "enable_share_link", gCtx.Guild.GuildName, "Generated public read-only share link")

	writeJSON(w, http.StatusOK, map[string]string{
		"token":    token,
		"shareUrl": auth.RequestBaseURL(r, h.BaseURL) + "/share/" + token,
	})
}

func (h *Handler) HandleRevokeShareLink(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	gCtx.Guild.WatchlistShareToken = nil
	if err := h.DB.Model(gCtx.Guild).Update("watchlist_share_token", nil).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "revoke_share_link", gCtx.Guild.GuildName, "Revoked public share link")

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) HandleDangerWipeWatchlist(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ConfirmName string `json:"confirmName"`
		ListID      *uint  `json:"listId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if !strings.EqualFold(strings.TrimSpace(body.ConfirmName), strings.TrimSpace(gCtx.Mutual.Name)) {
		writeError(w, http.StatusBadRequest, "Confirmation server name does not match")
		return
	}

	guildID := gCtx.Guild.GuildID
	if body.ListID != nil && *body.ListID > 0 {
		if err := h.DB.Transaction(func(tx *gorm.DB) error {
			itemIDsSub := tx.Model(&models.WatchlistItem{}).Select("id").
				Where("list_id = ? AND guild_id = ?", *body.ListID, guildID)
			if err := tx.Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistItemTag{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("item_id IN (?)", itemIDsSub).Delete(&models.WatchlistSpinBoost{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistMilestoneProgress{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistMilestone{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistReadingProgress{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistRating{}).Error; err != nil {
				return err
			}
			return tx.Where("list_id = ? AND guild_id = ?", *body.ListID, guildID).Delete(&models.WatchlistItem{}).Error
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to clear watchlist")
			return
		}
		watchlistService.LogActivity(h.DB, guildID, body.ListID, gCtx.Session.UserID, gCtx.Session.DisplayName,
			models.ActivityCategoryConsole, "clear_list", fmt.Sprintf("List #%d", *body.ListID), "Cleared all entries from list")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		pollIDsSub := tx.Model(&models.WatchlistPoll{}).Select("id").Where("guild_id = ?", guildID)
		poolIDsSub := tx.Model(&models.WatchlistSpinPool{}).Select("id").Where("guild_id = ?", guildID)
		itemIDsSub := tx.Model(&models.WatchlistItem{}).Select("id").Where("guild_id = ?", guildID)

		if err := tx.Where("poll_id IN (?)", pollIDsSub).Delete(&models.WatchlistPollVote{}).Error; err != nil {
			return err
		}
		if err := tx.Where("poll_id IN (?)", pollIDsSub).Delete(&models.WatchlistPollOption{}).Error; err != nil {
			return err
		}
		if err := tx.Where("pool_id IN (?)", poolIDsSub).Delete(&models.WatchlistSpinWager{}).Error; err != nil {
			return err
		}
		if err := tx.Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistItemTag{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistSpinBoost{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistMilestoneProgress{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistMilestone{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistReadingProgress{}).Error; err != nil {
			return err
		}
		// Hard-delete ratings & tags so unique indexes (idx_tag_guild_slug, idx_rating_item_user)
		// never collide with soft-deleted rows when re-adding tags/ratings later.
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistRating{}).Error; err != nil {
			return err
		}
		if err := tx.Where("guild_id = ?", guildID).Delete(&models.WatchlistPoll{}).Error; err != nil {
			return err
		}
		if err := tx.Where("guild_id = ?", guildID).Delete(&models.WatchlistSpinPool{}).Error; err != nil {
			return err
		}
		if err := tx.Where("guild_id = ?", guildID).Delete(&models.WatchlistItem{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistTag{}).Error; err != nil {
			return err
		}
		if err := tx.Where("guild_id = ? AND is_personal = ?", guildID, false).Delete(&models.WatchlistList{}).Error; err != nil {
			return err
		}
		return tx.Where("guild_id = ?", guildID).Delete(&models.WatchlistActivity{}).Error
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to wipe watchlist data")
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// HandleDangerWipeServer permanently deletes all guild-scoped server data across Watchlist,
// Betting/Parlays, Cards, Users, and Logs, and resets guild runtime state/channels while
// preserving paid entitlement flags (premium_enabled & card expansion entitlements) and
// users' cross-server personal watchlists.
func (h *Handler) HandleDangerWipeServer(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ConfirmName string `json:"confirmName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(body.ConfirmName), strings.TrimSpace(gCtx.Mutual.Name)) {
		writeError(w, http.StatusBadRequest, "Confirmation server name does not match")
		return
	}

	guildID := gCtx.Guild.GuildID
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		// 1. Watchlist / Movie Club child tables -> parents (personal lists preserved)
		pollIDsSub := tx.Unscoped().Model(&models.WatchlistPoll{}).Select("id").Where("guild_id = ?", guildID)
		poolIDsSub := tx.Unscoped().Model(&models.WatchlistSpinPool{}).Select("id").Where("guild_id = ?", guildID)
		itemIDsSub := tx.Unscoped().Model(&models.WatchlistItem{}).Select("id").Where("guild_id = ?", guildID)

		if err := tx.Unscoped().Where("poll_id IN (?)", pollIDsSub).Delete(&models.WatchlistPollVote{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("poll_id IN (?)", pollIDsSub).Delete(&models.WatchlistPollOption{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("pool_id IN (?)", poolIDsSub).Delete(&models.WatchlistSpinWager{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("watchlist_item_id IN (?)", itemIDsSub).Delete(&models.WatchlistItemTag{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistSpinBoost{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistMilestoneProgress{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistMilestone{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistReadingProgress{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistRating{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistPoll{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistSpinPool{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistItem{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistTag{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ? AND is_personal = ?", guildID, false).Delete(&models.WatchlistList{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.WatchlistActivity{}).Error; err != nil {
			return err
		}

		// 2. Betting & Parlay child tables -> parents
		parlayIDsSub := tx.Unscoped().Model(&models.Parlay{}).Select("id").Where("guild_id = ?", guildID)
		betIDsSub := tx.Unscoped().Model(&models.Bet{}).Select("id").Where("guild_id = ?", guildID)
		userIDsSub := tx.Unscoped().Model(&models.User{}).Select("id").Where("guild_id = ?", guildID)

		if err := tx.Unscoped().Where("parlay_id IN (?) OR bet_id IN (?)", parlayIDsSub, betIDsSub).Delete(&models.ParlayEntry{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.Parlay{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("bet_id IN (?) OR user_id IN (?)", betIDsSub, userIDsSub).Delete(&models.BetEntry{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("bet_id IN (?)", betIDsSub).Delete(&models.BetOption{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("bet_id IN (?)", betIDsSub).Delete(&models.BetMessage{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.BetIntegrityAlert{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.Bet{}).Error; err != nil {
			return err
		}

		// 3. Brackets, Competitions, Store, Economy, Cards, Users & Error Logs
		bracketIDsSub := tx.Unscoped().Model(&models.Bracket{}).Select("id").Where("guild_id = ?", guildID)
		if err := tx.Unscoped().Where("bracket_id IN (?)", bracketIDsSub).Delete(&models.BracketVote{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.BracketChallengeEntry{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("bracket_id IN (?)", bracketIDsSub).Delete(&models.BracketMatch{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("bracket_id IN (?)", bracketIDsSub).Delete(&models.BracketEntrant{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.Bracket{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.PointsCompetition{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.StorePurchase{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.UserStoreItem{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.GuildStoreItem{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.DuelChallenge{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.UserWeeklyQuest{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.CardMarketListing{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.GuildCustomCard{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.UserInventory{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.CardPlayHistory{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.CardDrawHistory{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.User{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.ErrorLog{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("guild_id = ?", guildID).Delete(&models.GuildSportSubscription{}).Error; err != nil {
			return err
		}

		// 4. Reset guild runtime state, pool, channels, and share token while preserving paid entitlements
		return tx.Model(&models.Guild{}).Where("guild_id = ?", guildID).Updates(map[string]interface{}{
			"bet_channel_id":                 "",
			"card_channel_id":                "",
			"card_thread_id":                 "",
			"watchlist_channel_id":           "",
			"store_fulfillment_channel_id":   "",
			"watchlist_club_name":            "",
			"custom_bets_mode":               models.CustomBetsModeAdmins,
			"custom_bet_role_ids":            "[]",
			"language":                       models.DefaultGuildLanguage,
			"currency_name":                  "",
			"currency_emoji":                 "",
			"daily_base_reward":              25,
			"card_store_price_multiplier":    1,
			"chat_drops_enabled":             false,
			"chat_drop_channel_ids":          "[]",
			"chat_drop_mode":                 models.ChatDropModeQuickClaim,
			"chat_drop_cooldown_minutes":     60,
			"chat_drop_message_threshold":    15,
			"chat_drop_reward_min":           15,
			"chat_drop_reward_max":           50,
			"chat_drop_max_claims":           1,
			"weekly_quests_enabled":          true,
			"weekly_quest_reward_multiplier": 1,
			"subscribed_team":                nil,
			"pool":                           0,
			"total_card_draws":               0,
			"last_epic_draw_at":              0,
			"last_mythic_draw_at":            0,
			"pool_drain_until":               nil,
			"emperor_active_until":           nil,
			"emperor_holder_discord_id":      nil,
			"bagman_active_until":            nil,
			"bagman_holder_discord_id":       nil,
			"restricted_draw_enabled":        false,
			"restricted_draw_user_ids":       "[]",
			"restricted_draw_card_ids":       "[]",
			"watchlist_share_token":          nil,
		}).Error
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete server data")
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
