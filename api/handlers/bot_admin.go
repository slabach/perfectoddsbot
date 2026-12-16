package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	botGuildCacheTTL    = 60 * time.Second
	maxStoredJobs       = 10
	broadcastPaceDelay  = 200 * time.Millisecond
	defaultEmbedHex     = "#ff7346"
	defaultEmbedColor   = 0xff7346
	broadcastConfirmKey = "SEND"
)

type botLiveGuild struct {
	ID              string
	Name            string
	IconURL         string
	SystemChannelID string
	Channels        []*discordgo.Channel
}

type broadcastJobResult struct {
	GuildID       string `json:"guildId"`
	GuildName     string `json:"guildName"`
	ChannelID     string `json:"channelId"`
	ChannelName   string `json:"channelName"`
	ChannelSource string `json:"channelSource"`
	Status        string `json:"status"` // "sent" | "failed" | "skipped"
	Error         string `json:"error,omitempty"`
}

type broadcastJobSnapshot struct {
	JobID       string               `json:"jobId"`
	Status      string               `json:"status"` // "running" | "completed"
	Format      string               `json:"format"`
	Title       string               `json:"title,omitempty"`
	Total       int                  `json:"total"`
	Sent        int                  `json:"sent"`
	Failed      int                  `json:"failed"`
	Skipped     int                  `json:"skipped"`
	StartedAt   time.Time            `json:"startedAt"`
	CompletedAt *time.Time           `json:"completedAt,omitempty"`
	Results     []broadcastJobResult `json:"results"`
}

type botAdminState struct {
	guildCacheMu     sync.RWMutex
	cachedLiveGuilds []botLiveGuild
	guildCacheExpiry time.Time

	jobMu       sync.RWMutex
	activeJobID string
	jobs        map[string]*broadcastJobSnapshot
	jobOrder    []string

	contactMu       sync.Mutex
	contactHits     map[string][]time.Time
	ticketReplyMu   sync.Mutex
	ticketReplyHits map[string][]time.Time

	publicStatsMu     sync.Mutex
	cachedPublicStats *publicStatsResponse
	publicStatsExpiry time.Time
}

func newBotAdminState() *botAdminState {
	return &botAdminState{
		jobs:            make(map[string]*broadcastJobSnapshot),
		contactHits:     make(map[string][]time.Time),
		ticketReplyHits: make(map[string][]time.Time),
	}
}

func (h *Handler) ensureBotAdminState() *botAdminState {
	if h.botAdmin == nil {
		h.botAdmin = newBotAdminState()
	}
	return h.botAdmin
}

func parseAdminWindow(raw string) (string, time.Duration) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "24h":
		return "24h", 24 * time.Hour
	case "30d":
		return "30d", 30 * 24 * time.Hour
	default:
		return "7d", 7 * 24 * time.Hour
	}
}

func guildIconURL(guildID, icon string) string {
	if icon == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.discordapp.com/icons/%s/%s.png?size=128", guildID, icon)
}

func (h *Handler) fetchLiveBotGuilds(forceRefresh bool) ([]botLiveGuild, bool) {
	if h.Session == nil {
		return nil, false
	}

	// Build a snapshot of connected (non-unavailable) gateway state guilds when populated.
	stateGuildMap := make(map[string]botLiveGuild)
	var stateGuilds []botLiveGuild
	if h.Session.State != nil {
		h.Session.State.RLock()
		for _, g := range h.Session.State.Guilds {
			if g == nil || g.ID == "" || g.Unavailable {
				continue
			}
			chs := make([]*discordgo.Channel, len(g.Channels))
			copy(chs, g.Channels)
			lg := botLiveGuild{
				ID:              g.ID,
				Name:            g.Name,
				IconURL:         guildIconURL(g.ID, g.Icon),
				SystemChannelID: g.SystemChannelID,
				Channels:        chs,
			}
			stateGuilds = append(stateGuilds, lg)
			stateGuildMap[g.ID] = lg
		}
		h.Session.State.RUnlock()
	}

	// Prefer live gateway state for fast reads when not forcing a REST reconciliation.
	if !forceRefresh && len(stateGuilds) > 0 {
		return stateGuilds, true
	}

	state := h.ensureBotAdminState()
	if !forceRefresh {
		state.guildCacheMu.RLock()
		if len(state.cachedLiveGuilds) > 0 && time.Now().Before(state.guildCacheExpiry) {
			copied := make([]botLiveGuild, len(state.cachedLiveGuilds))
			copy(copied, state.cachedLiveGuilds)
			state.guildCacheMu.RUnlock()
			return copied, true
		}
		state.guildCacheMu.RUnlock()
	}

	var all []botLiveGuild
	afterID := ""
	for page := 0; page < 20; page++ {
		batch, err := h.Session.UserGuilds(200, "", afterID, false)
		if err != nil {
			// Fall back to live state guilds or stale cache if REST fails
			if len(stateGuilds) > 0 {
				return stateGuilds, true
			}
			state.guildCacheMu.RLock()
			if len(state.cachedLiveGuilds) > 0 {
				copied := make([]botLiveGuild, len(state.cachedLiveGuilds))
				copy(copied, state.cachedLiveGuilds)
				state.guildCacheMu.RUnlock()
				return copied, true
			}
			state.guildCacheMu.RUnlock()
			return nil, false
		}
		if len(batch) == 0 {
			break
		}
		for _, g := range batch {
			if g == nil || g.ID == "" {
				continue
			}
			lg := botLiveGuild{
				ID:      g.ID,
				Name:    g.Name,
				IconURL: guildIconURL(g.ID, g.Icon),
			}
			// Enrich with gateway state channels/SystemChannelID when available.
			if sg, ok := stateGuildMap[g.ID]; ok {
				lg.SystemChannelID = sg.SystemChannelID
				lg.Channels = sg.Channels
				if lg.Name == "" {
					lg.Name = sg.Name
				}
				if lg.IconURL == "" {
					lg.IconURL = sg.IconURL
				}
			}
			all = append(all, lg)
			afterID = g.ID
		}
		if len(batch) < 200 {
			break
		}
	}

	state.guildCacheMu.Lock()
	state.cachedLiveGuilds = all
	state.guildCacheExpiry = time.Now().Add(botGuildCacheTTL)
	state.guildCacheMu.Unlock()

	copied := make([]botLiveGuild, len(all))
	copy(copied, all)
	return copied, true
}

func (h *Handler) computeActiveGuildIDs(cutoff time.Time) map[string]struct{} {
	active := make(map[string]struct{})
	if h.DB == nil {
		return active
	}
	addIDs := func(ids []string) {
		for _, id := range ids {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				active[trimmed] = struct{}{}
			}
		}
	}

	var ids []string
	h.DB.Model(&models.User{}).Where("last_active_at >= ? AND guild_id <> ''", cutoff).Distinct("guild_id").Pluck("guild_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.Bet{}).Where("created_at >= ? AND guild_id <> ''", cutoff).Distinct("guild_id").Pluck("guild_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.BetEntry{}).
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Where("bet_entries.created_at >= ? AND bets.guild_id <> ''", cutoff).
		Distinct("bets.guild_id").Pluck("bets.guild_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.CardDrawHistory{}).Where("created_at >= ? AND guild_id <> ''", cutoff).Distinct("guild_id").Pluck("guild_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.CardPlayHistory{}).Where("created_at >= ? AND guild_id <> ''", cutoff).Distinct("guild_id").Pluck("guild_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.WatchlistActivity{}).Where("created_at >= ? AND guild_id <> ''", cutoff).Distinct("guild_id").Pluck("guild_id", &ids)
	addIDs(ids)

	return active
}

func (h *Handler) computeActiveUserIDs(cutoff time.Time) map[string]struct{} {
	active := make(map[string]struct{})
	if h.DB == nil {
		return active
	}
	addIDs := func(ids []string) {
		for _, id := range ids {
			trimmed := strings.TrimSpace(id)
			if trimmed != "" && trimmed != "scheduler" {
				active[trimmed] = struct{}{}
			}
		}
	}

	var ids []string
	h.DB.Model(&models.User{}).Where("last_active_at >= ? AND discord_id <> ''", cutoff).Distinct("discord_id").Pluck("discord_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.BetEntry{}).
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bet_entries.created_at >= ? AND users.discord_id <> ''", cutoff).
		Distinct("users.discord_id").Pluck("users.discord_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.CardDrawHistory{}).Where("created_at >= ? AND user_discord_id <> ''", cutoff).Distinct("user_discord_id").Pluck("user_discord_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.CardPlayHistory{}).Where("created_at >= ? AND played_by_user_id <> ''", cutoff).Distinct("played_by_user_id").Pluck("played_by_user_id", &ids)
	addIDs(ids)

	ids = nil
	h.DB.Model(&models.WatchlistActivity{}).
		Where("created_at >= ? AND actor_discord_id <> '' AND actor_discord_id <> 'scheduler'", cutoff).
		Distinct("actor_discord_id").Pluck("actor_discord_id", &ids)
	addIDs(ids)

	return active
}

type botAdminRecentBetDTO struct {
	ID          uint      `json:"id"`
	GuildID     string    `json:"guildId"`
	GuildName   string    `json:"guildName"`
	Description string    `json:"description"`
	Option1     string    `json:"option1"`
	Option2     string    `json:"option2"`
	Odds1       int       `json:"odds1"`
	Odds2       int       `json:"odds2"`
	BetsOption1 int       `json:"betsOption1"`
	BetsOption2 int       `json:"betsOption2"`
	TotalWagers int       `json:"totalWagers"`
	Active      bool      `json:"active"`
	Paid        bool      `json:"paid"`
	Status      string    `json:"status"` // "open" | "locked" | "resolved"
	BetType     string    `json:"betType"` // "cfb" | "cbb" | "rating-ou" | "custom"
	CreatedAt   time.Time `json:"createdAt"`
}

type botAdminRecentCardDrawDTO struct {
	ID            uint      `json:"id"`
	GuildID       string    `json:"guildId"`
	GuildName     string    `json:"guildName"`
	UserDiscordID string    `json:"userDiscordId"`
	Username      string    `json:"username"`
	CardID        uint      `json:"cardId"`
	CardCode      string    `json:"cardCode"`
	CardName      string    `json:"cardName"`
	Rarity        string    `json:"rarity"`
	Expansion     string    `json:"expansion"`
	Cost          float64   `json:"cost"`
	CreatedAt     time.Time `json:"createdAt"`
}

type botAdminErrorLogDTO struct {
	ID        uint      `json:"id"`
	GuildID   string    `json:"guildId"`
	GuildName string    `json:"guildName"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

func (h *Handler) resolveGuildNameMap(guildIDs []string, liveMap map[string]botLiveGuild) map[string]string {
	names := make(map[string]string, len(guildIDs))
	missing := make([]string, 0)
	seen := make(map[string]struct{}, len(guildIDs))

	for _, id := range guildIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if lg, ok := liveMap[id]; ok && strings.TrimSpace(lg.Name) != "" {
			names[id] = lg.Name
		} else {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 && h.DB != nil {
		var rows []models.Guild
		h.DB.Select("guild_id, guild_name").Where("guild_id IN ?", missing).Find(&rows)
		for _, g := range rows {
			if strings.TrimSpace(g.GuildName) != "" {
				names[g.GuildID] = g.GuildName
			}
		}
	}
	return names
}

func (h *Handler) loadRecentAdminFeeds(liveMap map[string]botLiveGuild) ([]botAdminRecentBetDTO, []botAdminRecentCardDrawDTO, []botAdminErrorLogDTO) {
	if h.DB == nil {
		return []botAdminRecentBetDTO{}, []botAdminRecentCardDrawDTO{}, []botAdminErrorLogDTO{}
	}

	var bets []models.Bet
	h.DB.Order("created_at DESC").Limit(10).Find(&bets)

	var draws []models.CardDrawHistory
	h.DB.Order("created_at DESC").Limit(10).Find(&draws)

	var errLogs []models.ErrorLog
	h.DB.Order("created_at DESC").Limit(20).Find(&errLogs)

	guildIDs := make([]string, 0, len(bets)+len(draws)+len(errLogs))
	for _, b := range bets {
		guildIDs = append(guildIDs, b.GuildID)
	}
	for _, d := range draws {
		guildIDs = append(guildIDs, d.GuildID)
	}
	for _, e := range errLogs {
		guildIDs = append(guildIDs, e.GuildID)
	}
	nameMap := h.resolveGuildNameMap(guildIDs, liveMap)
	lookupName := func(gid string) string {
		if strings.TrimSpace(gid) == "" {
			return "Global"
		}
		if name := nameMap[gid]; name != "" {
			return name
		}
		return gid
	}

	outBets := make([]botAdminRecentBetDTO, 0, len(bets))
	type betOptionCountRow struct {
		BetID  uint
		Option int
		Cnt    int
	}
	wagerOpt1 := make(map[uint]int, len(bets))
	wagerOpt2 := make(map[uint]int, len(bets))
	if len(bets) > 0 {
		betIDs := make([]uint, 0, len(bets))
		for _, b := range bets {
			betIDs = append(betIDs, b.ID)
		}
		var countRows []betOptionCountRow
		h.DB.Model(&models.BetEntry{}).
			Select("bet_id, `option`, COUNT(*) AS cnt").
			Where("bet_id IN ?", betIDs).
			Group("bet_id, `option`").
			Scan(&countRows)
		for _, cr := range countRows {
			if cr.Option == 1 {
				wagerOpt1[cr.BetID] = cr.Cnt
			} else if cr.Option == 2 {
				wagerOpt2[cr.BetID] = cr.Cnt
			}
		}
	}
	for _, b := range bets {
		betType := classifyBetType(b)
		status := "open"
		if b.Paid {
			status = "resolved"
		} else if !b.Active {
			status = "locked"
		}
		opt1Count := wagerOpt1[b.ID]
		opt2Count := wagerOpt2[b.ID]
		if opt1Count == 0 && opt2Count == 0 && (b.BetsOption1 > 0 || b.BetsOption2 > 0) {
			opt1Count = b.BetsOption1
			opt2Count = b.BetsOption2
		}
		outBets = append(outBets, botAdminRecentBetDTO{
			ID:          b.ID,
			GuildID:     b.GuildID,
			GuildName:   lookupName(b.GuildID),
			Description: b.Description,
			Option1:     b.Option1,
			Option2:     b.Option2,
			Odds1:       b.Odds1,
			Odds2:       b.Odds2,
			BetsOption1: opt1Count,
			BetsOption2: opt2Count,
			TotalWagers: opt1Count + opt2Count,
			Active:      b.Active,
			Paid:        b.Paid,
			Status:      status,
			BetType:     betType,
			CreatedAt:   b.CreatedAt,
		})
	}

	outDraws := make([]botAdminRecentCardDrawDTO, 0, len(draws))
	for _, d := range draws {
		uname := strings.TrimSpace(d.Username)
		if uname == "" {
			uname = d.UserDiscordID
		}
		outDraws = append(outDraws, botAdminRecentCardDrawDTO{
			ID:            d.ID,
			GuildID:       d.GuildID,
			GuildName:     lookupName(d.GuildID),
			UserDiscordID: d.UserDiscordID,
			Username:      uname,
			CardID:        d.CardID,
			CardCode:      d.CardCode,
			CardName:      d.CardName,
			Rarity:        d.Rarity,
			Expansion:     d.Expansion,
			Cost:          math.Round(d.Cost*10) / 10,
			CreatedAt:     d.CreatedAt,
		})
	}

	outErrors := make([]botAdminErrorLogDTO, 0, len(errLogs))
	for _, e := range errLogs {
		outErrors = append(outErrors, botAdminErrorLogDTO{
			ID:        e.ID,
			GuildID:   e.GuildID,
			GuildName: lookupName(e.GuildID),
			Message:   e.Message,
			CreatedAt: e.CreatedAt,
		})
	}

	return outBets, outDraws, outErrors
}

func (h *Handler) HandleBotAdminOverview(w http.ResponseWriter, r *http.Request) {
	windowLabel, windowDur := parseAdminWindow(r.URL.Query().Get("window"))
	forceRefresh := r.URL.Query().Get("refresh") == "1"
	now := time.Now().UTC()
	cutoff := now.Add(-windowDur)

	liveGuilds, hasLiveDiscord := h.fetchLiveBotGuilds(forceRefresh)
	liveMap := make(map[string]botLiveGuild, len(liveGuilds))
	for _, lg := range liveGuilds {
		liveMap[lg.ID] = lg
	}

	var dbGuildCount int64
	var uniqueUsersCount int64
	var totalMemberships int64
	var betsInWindow int64
	var betsOpenNow int64
	var betsAllTime int64
	var cardsDrawnInWindow int64
	var cardsDrawnAllTime int64
	var errorsInWindow int64
	var unreadContactCount int64

	if h.DB != nil {
		h.DB.Model(&models.Guild{}).Count(&dbGuildCount)
		h.DB.Model(&models.User{}).Distinct("discord_id").Count(&uniqueUsersCount)
		h.DB.Model(&models.User{}).Count(&totalMemberships)

		h.DB.Model(&models.Bet{}).Where("created_at >= ?", cutoff).Count(&betsInWindow)
		h.DB.Model(&models.Bet{}).Where("active = ? AND paid = ?", true, false).Count(&betsOpenNow)
		h.DB.Model(&models.Bet{}).Count(&betsAllTime)

		h.DB.Model(&models.CardDrawHistory{}).Where("created_at >= ?", cutoff).Count(&cardsDrawnInWindow)
		var sumRow struct {
			Total int64
		}
		h.DB.Model(&models.Guild{}).Select("COALESCE(SUM(total_card_draws), 0) AS total").Scan(&sumRow)
		cardsDrawnAllTime = sumRow.Total

		h.DB.Model(&models.ErrorLog{}).Where("created_at >= ?", cutoff).Count(&errorsInWindow)
		h.DB.Model(&models.ContactMessage{}).Where("admin_unread = ?", true).Count(&unreadContactCount)
	}

	activeGuildIDs := h.computeActiveGuildIDs(cutoff)
	activeUserIDs := h.computeActiveUserIDs(cutoff)

	totalServers := int(dbGuildCount)
	activeServers := len(activeGuildIDs)
	if hasLiveDiscord {
		totalServers = len(liveGuilds)
		activeLive := 0
		for gid := range activeGuildIDs {
			if _, ok := liveMap[gid]; ok {
				activeLive++
			}
		}
		activeServers = activeLive
	}

	serverPct := 0
	if totalServers > 0 {
		serverPct = int(math.Round(float64(activeServers) * 100 / float64(totalServers)))
	}
	activeUsers := len(activeUserIDs)
	userPct := 0
	if uniqueUsersCount > 0 {
		userPct = int(math.Round(float64(activeUsers) * 100 / float64(uniqueUsersCount)))
		if userPct > 100 {
			userPct = 100
		}
	}

	recentBets, recentDraws, recentErrors := h.loadRecentAdminFeeds(liveMap)

	portalOnlineNow := 0
	if h.Tracker != nil {
		portalOnlineNow = h.Tracker.OnlineCounts().Total
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"window": windowLabel,
		"servers": map[string]interface{}{
			"active":        activeServers,
			"total":         totalServers,
			"dbTotal":       dbGuildCount,
			"activePercent": serverPct,
		},
		"users": map[string]interface{}{
			"active":           activeUsers,
			"total":            uniqueUsersCount,
			"totalMemberships": totalMemberships,
			"activePercent":    userPct,
		},
		"bets": map[string]interface{}{
			"createdInWindow": betsInWindow,
			"openNow":         betsOpenNow,
			"totalAllTime":    betsAllTime,
		},
		"cards": map[string]interface{}{
			"drawnInWindow": cardsDrawnInWindow,
			"totalAllTime":  cardsDrawnAllTime,
		},
		"errors": map[string]interface{}{
			"inWindow": errorsInWindow,
		},
		"recentBets":         recentBets,
		"recentCardDraws":    recentDraws,
		"recentErrors":       recentErrors,
		"unreadContactCount": unreadContactCount,
		"portalOnlineNow":    portalOnlineNow,
		"generatedAt":        now,
	})
}

func (h *Handler) HandleBotAdminFeeds(w http.ResponseWriter, r *http.Request) {
	liveGuilds, _ := h.fetchLiveBotGuilds(false)
	liveMap := make(map[string]botLiveGuild, len(liveGuilds))
	for _, lg := range liveGuilds {
		liveMap[lg.ID] = lg
	}
	recentBets, recentDraws, recentErrors := h.loadRecentAdminFeeds(liveMap)

	var unreadContactCount int64
	if h.DB != nil {
		h.DB.Model(&models.ContactMessage{}).Where("admin_unread = ?", true).Count(&unreadContactCount)
	}
	portalOnlineNow := 0
	if h.Tracker != nil {
		portalOnlineNow = h.Tracker.OnlineCounts().Total
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"recentBets":         recentBets,
		"recentCardDraws":    recentDraws,
		"recentErrors":       recentErrors,
		"unreadContactCount": unreadContactCount,
		"portalOnlineNow":    portalOnlineNow,
		"fetchedAt":          time.Now().UTC(),
	})
}

type botAdminServerRowDTO struct {
	GuildID             string `json:"guildId"`
	Name                string `json:"name"`
	IconURL             string `json:"iconUrl"`
	IsLive              bool   `json:"isLive"`
	IsActive            bool   `json:"isActive"`
	OwnerInServer       bool   `json:"ownerInServer"`
	UserCount           int64  `json:"userCount"`
	TotalBets           int64  `json:"totalBets"`
	TotalCardDraws      int    `json:"totalCardDraws"`
	SubscribedTeam      string `json:"subscribedTeam"`
	PremiumEnabled      bool   `json:"premiumEnabled"`
	TarotExpansion                bool   `json:"tarotExpansion"`
	CollegiateExpansion           bool   `json:"collegiateExpansion"`
	SyndicateExpansion            bool   `json:"syndicateExpansion"`
	WatchlistExpansion            bool   `json:"watchlistExpansion"`
	BroadcastAnnouncementsEnabled bool   `json:"broadcastAnnouncementsEnabled"`
}

func (h *Handler) fetchOwnerGuildSet(r *http.Request) map[string]bool {
	ownerGuilds := make(map[string]bool)
	if h.Auth == nil {
		return ownerGuilds
	}
	sess := auth.GetSession(r)
	if sess == nil || sess.AccessToken == "" {
		return ownerGuilds
	}
	mutuals, err := h.Auth.FetchUserMutualGuilds(sess)
	if err != nil {
		return ownerGuilds
	}
	for _, mg := range mutuals {
		ownerGuilds[mg.ID] = true
	}
	return ownerGuilds
}

func (h *Handler) HandleBotAdminServers(w http.ResponseWriter, r *http.Request) {
	windowLabel, windowDur := parseAdminWindow(r.URL.Query().Get("window"))
	forceRefresh := r.URL.Query().Get("refresh") == "1"
	cutoff := time.Now().UTC().Add(-windowDur)

	liveGuilds, hasLiveDiscord := h.fetchLiveBotGuilds(forceRefresh)
	liveMap := make(map[string]botLiveGuild, len(liveGuilds))
	for _, lg := range liveGuilds {
		liveMap[lg.ID] = lg
	}

	ownerGuilds := h.fetchOwnerGuildSet(r)
	activeGuilds := h.computeActiveGuildIDs(cutoff)

	dbGuildMap := make(map[string]models.Guild)
	userCounts := make(map[string]int64)
	betCounts := make(map[string]int64)

	if h.DB != nil {
		var dbGuilds []models.Guild
		h.DB.Find(&dbGuilds)
		for _, g := range dbGuilds {
			if g.GuildID != "" {
				dbGuildMap[g.GuildID] = g
			}
		}

		type guildCountRow struct {
			GuildID string
			Cnt     int64
		}
		var uRows []guildCountRow
		h.DB.Model(&models.User{}).Select("guild_id, COUNT(*) AS cnt").Group("guild_id").Scan(&uRows)
		for _, row := range uRows {
			userCounts[row.GuildID] = row.Cnt
		}

		var bRows []guildCountRow
		h.DB.Model(&models.Bet{}).Select("guild_id, COUNT(*) AS cnt").Group("guild_id").Scan(&bRows)
		for _, row := range bRows {
			betCounts[row.GuildID] = row.Cnt
		}
	}

	seen := make(map[string]struct{})
	rows := make([]botAdminServerRowDTO, 0, len(liveGuilds)+len(dbGuildMap))
	liveCount := 0
	disconnectedCount := 0

	buildRow := func(guildID string, lg *botLiveGuild, dbg *models.Guild, isLive bool) botAdminServerRowDTO {
		name := guildID
		iconURL := ""
		if dbg != nil && strings.TrimSpace(dbg.GuildName) != "" {
			name = dbg.GuildName
		}
		if lg != nil {
			if strings.TrimSpace(lg.Name) != "" {
				name = lg.Name
			}
			iconURL = lg.IconURL
		}

		row := botAdminServerRowDTO{
			GuildID:             guildID,
			Name:                name,
			IconURL:             iconURL,
			IsLive:              isLive,
			IsActive:            false,
			OwnerInServer:       ownerGuilds[guildID],
			UserCount:           userCounts[guildID],
			TotalBets:           betCounts[guildID],
			PremiumEnabled:      false,
			TarotExpansion:                true,
			CollegiateExpansion:           true,
			SyndicateExpansion:            true,
			WatchlistExpansion:            true,
			BroadcastAnnouncementsEnabled: true,
		}
		if _, ok := activeGuilds[guildID]; ok {
			row.IsActive = true
		}
		if dbg != nil {
			row.TotalCardDraws = dbg.TotalCardDraws
			row.PremiumEnabled = dbg.HasPremiumAccess()
			row.TarotExpansion = dbg.TarotExpansion
			row.CollegiateExpansion = dbg.CollegiateExpansion
			row.SyndicateExpansion = dbg.SyndicateExpansion
			row.WatchlistExpansion = dbg.WatchlistExpansion
			row.BroadcastAnnouncementsEnabled = dbg.BroadcastAnnouncementsEnabled
			if dbg.SubscribedTeam != nil {
				row.SubscribedTeam = strings.TrimSpace(*dbg.SubscribedTeam)
			}
		}
		return row
	}

	if hasLiveDiscord {
		for idx := range liveGuilds {
			lg := liveGuilds[idx]
			seen[lg.ID] = struct{}{}
			var dbgPtr *models.Guild
			if dbg, ok := dbGuildMap[lg.ID]; ok {
				copyG := dbg
				dbgPtr = &copyG
			}
			rows = append(rows, buildRow(lg.ID, &lg, dbgPtr, true))
			liveCount++
		}
		for gid, dbg := range dbGuildMap {
			if _, already := seen[gid]; already {
				continue
			}
			copyG := dbg
			rows = append(rows, buildRow(gid, nil, &copyG, false))
			disconnectedCount++
		}
	} else {
		for gid, dbg := range dbGuildMap {
			copyG := dbg
			rows = append(rows, buildRow(gid, nil, &copyG, true))
			liveCount++
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].IsLive != rows[j].IsLive {
			return rows[i].IsLive
		}
		if rows[i].IsActive != rows[j].IsActive {
			return rows[i].IsActive
		}
		if rows[i].OwnerInServer != rows[j].OwnerInServer {
			return rows[i].OwnerInServer
		}
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"window":            windowLabel,
		"servers":           rows,
		"liveCount":         liveCount,
		"disconnectedCount": disconnectedCount,
	})
}

func (h *Handler) HandleBotAdminUpdateEntitlements(w http.ResponseWriter, r *http.Request) {
	guildID := strings.TrimSpace(r.PathValue("guildId"))
	if guildID == "" {
		writeError(w, http.StatusBadRequest, "Missing guildId")
		return
	}

	var body struct {
		PremiumEnabled      *bool `json:"premiumEnabled"`
		TarotExpansion      *bool `json:"tarotExpansion"`
		CollegiateExpansion *bool `json:"collegiateExpansion"`
		SyndicateExpansion  *bool `json:"syndicateExpansion"`
		WatchlistExpansion  *bool `json:"watchlistExpansion"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.PremiumEnabled == nil &&
		body.TarotExpansion == nil &&
		body.CollegiateExpansion == nil &&
		body.SyndicateExpansion == nil &&
		body.WatchlistExpansion == nil {
		writeError(w, http.StatusBadRequest, "At least one entitlement flag must be provided")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var guild models.Guild
	err := h.DB.Where("guild_id = ?", guildID).First(&guild).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusInternalServerError, "Failed loading server record")
			return
		}
		// Allow provisioning entitlement flags for a live server that hasn't written a DB row yet.
		liveGuilds, _ := h.fetchLiveBotGuilds(false)
		guildName := guildID
		for _, lg := range liveGuilds {
			if lg.ID == guildID && strings.TrimSpace(lg.Name) != "" {
				guildName = lg.Name
				break
			}
		}
		guild = models.Guild{
			GuildID:                 guildID,
			GuildName:               guildName,
			PointsPerMessage:        0.5,
			StartingPoints:          1000,
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
			CardDrawingEnabled:      true,
			TarotExpansion:          true,
			CollegiateExpansion:     true,
			SyndicateExpansion:      true,
			WatchlistExpansion:      true,
			WatchlistRegion:         "US",
			WatchlistRewardAdd:            5,
			WatchlistRewardVote:           2,
			WatchlistRewardRate:           10,
			BroadcastAnnouncementsEnabled: true,
			CustomBetsMode:                models.CustomBetsModeAdmins,
			CustomBetRoleIDs:              "[]",
		}
		if createErr := h.DB.Create(&guild).Error; createErr != nil {
			writeError(w, http.StatusInternalServerError, "Failed creating server record")
			return
		}
	}

	updates := make(map[string]interface{})
	if body.PremiumEnabled != nil {
		guild.PremiumEnabled = *body.PremiumEnabled
		guild.ManualPremiumOverride = *body.PremiumEnabled
		updates["premium_enabled"] = *body.PremiumEnabled
		updates["manual_premium_override"] = *body.PremiumEnabled
	}
	if body.TarotExpansion != nil {
		guild.TarotExpansion = *body.TarotExpansion
		updates["tarot_expansion"] = *body.TarotExpansion
	}
	if body.CollegiateExpansion != nil {
		guild.CollegiateExpansion = *body.CollegiateExpansion
		updates["collegiate_expansion"] = *body.CollegiateExpansion
	}
	if body.SyndicateExpansion != nil {
		guild.SyndicateExpansion = *body.SyndicateExpansion
		updates["syndicate_expansion"] = *body.SyndicateExpansion
	}
	if body.WatchlistExpansion != nil {
		guild.WatchlistExpansion = *body.WatchlistExpansion
		updates["watchlist_expansion"] = *body.WatchlistExpansion
	}

	if err := h.DB.Model(&models.Guild{}).Where("id = ?", guild.ID).Updates(updates).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed updating server entitlements")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guildId":             guild.GuildID,
		"premiumEnabled":      guild.PremiumEnabled,
		"tarotExpansion":      guild.TarotExpansion,
		"collegiateExpansion": guild.CollegiateExpansion,
		"syndicateExpansion":  guild.SyndicateExpansion,
		"watchlistExpansion":  guild.WatchlistExpansion,
	})
}

type broadcastTargetDTO struct {
	GuildID       string `json:"guildId"`
	GuildName     string `json:"guildName"`
	IconURL       string `json:"iconUrl"`
	OwnerInServer bool   `json:"ownerInServer"`
	Status        string `json:"status"` // "ready" | "skipped"
	ChannelID     string `json:"channelId"`
	ChannelName   string `json:"channelName"`
	ChannelSource string `json:"channelSource"` // "bet" | "watchlist" | "system" | "none"
	SkipReason    string `json:"skipReason,omitempty"`
}

func (h *Handler) checkBroadcastChannel(guildID, channelID string, cachedChannels []*discordgo.Channel) (string, bool) {
	chID := strings.TrimSpace(channelID)
	if chID == "" || h.Session == nil {
		return "", false
	}

	var ch *discordgo.Channel
	for _, candidate := range cachedChannels {
		if candidate != nil && candidate.ID == chID {
			ch = candidate
			break
		}
	}
	if ch == nil {
		fetched, err := h.Session.Channel(chID)
		if err != nil || fetched == nil {
			return "", false
		}
		ch = fetched
	}

	if ch.GuildID != guildID {
		return "", false
	}
	if ch.Type != discordgo.ChannelTypeGuildText && ch.Type != discordgo.ChannelTypeGuildNews {
		return "", false
	}

	// Verify bot send permissions when state cache has our bot user + roles.
	if h.Session.State != nil && h.Session.State.User != nil {
		if perms, err := h.Session.State.UserChannelPermissions(h.Session.State.User.ID, ch.ID); err == nil {
			const needed = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages
			if perms&needed != needed {
				return "", false
			}
		}
	}

	return ch.Name, true
}

func (h *Handler) resolveBroadcastTarget(lg botLiveGuild, dbg *models.Guild, ownerInServer bool) broadcastTargetDTO {
	name := lg.Name
	if strings.TrimSpace(name) == "" && dbg != nil && strings.TrimSpace(dbg.GuildName) != "" {
		name = dbg.GuildName
	}
	if strings.TrimSpace(name) == "" {
		name = lg.ID
	}

	dto := broadcastTargetDTO{
		GuildID:       lg.ID,
		GuildName:     name,
		IconURL:       lg.IconURL,
		OwnerInServer: ownerInServer,
		Status:        "skipped",
		ChannelSource: "none",
	}

	if dbg != nil && !dbg.BroadcastAnnouncementsEnabled {
		dto.SkipReason = "Server opted out of bot announcements"
		return dto
	}

	if h.Session == nil {
		dto.SkipReason = "Discord session unavailable"
		return dto
	}

	// 1. BetChannelID
	if dbg != nil && strings.TrimSpace(dbg.BetChannelID) != "" {
		if chName, ok := h.checkBroadcastChannel(lg.ID, dbg.BetChannelID, lg.Channels); ok {
			dto.Status = "ready"
			dto.ChannelID = strings.TrimSpace(dbg.BetChannelID)
			dto.ChannelName = chName
			dto.ChannelSource = "bet"
			return dto
		}
	}

	// 2. WatchlistChannelID
	if dbg != nil && strings.TrimSpace(dbg.WatchlistChannelID) != "" {
		if chName, ok := h.checkBroadcastChannel(lg.ID, dbg.WatchlistChannelID, lg.Channels); ok {
			dto.Status = "ready"
			dto.ChannelID = strings.TrimSpace(dbg.WatchlistChannelID)
			dto.ChannelName = chName
			dto.ChannelSource = "watchlist"
			return dto
		}
	}

	// 3. Discord SystemChannelID
	sysChanID := strings.TrimSpace(lg.SystemChannelID)
	if sysChanID == "" {
		if fullGuild, err := h.Session.Guild(lg.ID); err == nil && fullGuild != nil {
			sysChanID = strings.TrimSpace(fullGuild.SystemChannelID)
		}
	}
	if sysChanID != "" {
		if chName, ok := h.checkBroadcastChannel(lg.ID, sysChanID, lg.Channels); ok {
			dto.Status = "ready"
			dto.ChannelID = sysChanID
			dto.ChannelName = chName
			dto.ChannelSource = "system"
			return dto
		}
	}

	dto.SkipReason = "No accessible betting, watchlist, or system channel"
	return dto
}

func (h *Handler) HandleBotAdminBroadcastTargets(w http.ResponseWriter, r *http.Request) {
	forceRefresh := r.URL.Query().Get("refresh") == "1"
	liveGuilds, hasLiveDiscord := h.fetchLiveBotGuilds(forceRefresh)
	if !hasLiveDiscord {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"targets": []broadcastTargetDTO{},
			"summary": map[string]interface{}{
				"total":    0,
				"ready":    0,
				"skipped":  0,
				"bySource": map[string]int{"bet": 0, "watchlist": 0, "system": 0},
			},
		})
		return
	}
	ownerGuilds := h.fetchOwnerGuildSet(r)

	dbGuildMap := make(map[string]models.Guild)
	if h.DB != nil && len(liveGuilds) > 0 {
		ids := make([]string, 0, len(liveGuilds))
		for _, lg := range liveGuilds {
			ids = append(ids, lg.ID)
		}
		var dbGuilds []models.Guild
		h.DB.Where("guild_id IN ?", ids).Find(&dbGuilds)
		for _, g := range dbGuilds {
			dbGuildMap[g.GuildID] = g
		}
	}

	targets := make([]broadcastTargetDTO, len(liveGuilds))
	if len(liveGuilds) > 0 {
		workers := 5
		if len(liveGuilds) < workers {
			workers = len(liveGuilds)
		}
		jobsCh := make(chan int, len(liveGuilds))
		var wg sync.WaitGroup
		for wi := 0; wi < workers; wi++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobsCh {
					lg := liveGuilds[idx]
					var dbgPtr *models.Guild
					if dbg, ok := dbGuildMap[lg.ID]; ok {
						c := dbg
						dbgPtr = &c
					}
					targets[idx] = h.resolveBroadcastTarget(lg, dbgPtr, ownerGuilds[lg.ID])
				}
			}()
		}
		for idx := range liveGuilds {
			jobsCh <- idx
		}
		close(jobsCh)
		wg.Wait()
	}

	sort.Slice(targets, func(i, j int) bool {
		if (targets[i].Status == "ready") != (targets[j].Status == "ready") {
			return targets[i].Status == "ready"
		}
		if targets[i].OwnerInServer != targets[j].OwnerInServer {
			return targets[i].OwnerInServer
		}
		return strings.ToLower(targets[i].GuildName) < strings.ToLower(targets[j].GuildName)
	})

	readyCount := 0
	skippedCount := 0
	bySource := map[string]int{"bet": 0, "watchlist": 0, "system": 0}
	for _, t := range targets {
		if t.Status == "ready" {
			readyCount++
			bySource[t.ChannelSource]++
		} else {
			skippedCount++
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"targets": targets,
		"summary": map[string]interface{}{
			"total":    len(targets),
			"ready":    readyCount,
			"skipped":  skippedCount,
			"bySource": bySource,
		},
	})
}

type broadcastMessageInput struct {
	Format  string `json:"format"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Color   string `json:"color"`
	Footer  string `json:"footer"`
}

func parseHexColor(raw string) (int, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultEmbedColor, defaultEmbedHex, nil
	}
	hexStr := strings.TrimPrefix(trimmed, "#")
	if len(hexStr) != 6 {
		return 0, "", errors.New("color must be a 6-digit hex code like #ff7346")
	}
	val, err := strconv.ParseInt(hexStr, 16, 32)
	if err != nil || val < 0 || val > 0xffffff {
		return 0, "", errors.New("color must be a valid hex code like #ff7346")
	}
	return int(val), "#" + strings.ToLower(hexStr), nil
}

func buildBroadcastMessage(in broadcastMessageInput) (*discordgo.MessageSend, string, string, error) {
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "embed"
	}
	if format != "embed" && format != "text" {
		return nil, "", "", errors.New("format must be 'embed' or 'text'")
	}

	message := strings.TrimSpace(in.Message)
	title := strings.TrimSpace(in.Title)
	footer := strings.TrimSpace(in.Footer)

	if message == "" {
		return nil, "", "", errors.New("message body is required")
	}

	if format == "text" {
		if len([]rune(message)) > 2000 {
			return nil, "", "", errors.New("plain text message cannot exceed 2000 characters")
		}
		return &discordgo.MessageSend{Content: message}, format, "", nil
	}

	if title == "" {
		return nil, "", "", errors.New("embed title is required")
	}
	if len([]rune(title)) > 256 {
		return nil, "", "", errors.New("embed title cannot exceed 256 characters")
	}
	if len([]rune(message)) > 4000 {
		return nil, "", "", errors.New("embed message cannot exceed 4000 characters")
	}
	if len([]rune(footer)) > 2048 {
		return nil, "", "", errors.New("embed footer cannot exceed 2048 characters")
	}
	colorInt, normHex, err := parseHexColor(in.Color)
	if err != nil {
		return nil, "", "", err
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: message,
		Color:       colorInt,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}
	if footer != "" {
		embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}
	}
	return &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{embed}}, format, normHex, nil
}

func (h *Handler) HandleBotAdminBroadcastTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		broadcastMessageInput
		GuildID string `json:"guildId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	guildID := strings.TrimSpace(body.GuildID)
	if guildID == "" {
		writeError(w, http.StatusBadRequest, "Select a server to send the test message to")
		return
	}

	msgSend, _, _, err := buildBroadcastMessage(body.broadcastMessageInput)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session is not connected")
		return
	}

	liveGuilds, _ := h.fetchLiveBotGuilds(false)
	var matched *botLiveGuild
	for idx := range liveGuilds {
		if liveGuilds[idx].ID == guildID {
			copyG := liveGuilds[idx]
			matched = &copyG
			break
		}
	}
	if matched == nil {
		writeError(w, http.StatusNotFound, "Bot is not currently connected to that server")
		return
	}

	var dbgPtr *models.Guild
	if h.DB != nil {
		var dbg models.Guild
		if err := h.DB.Where("guild_id = ?", guildID).First(&dbg).Error; err == nil {
			dbgPtr = &dbg
		}
	}

	target := h.resolveBroadcastTarget(*matched, dbgPtr, true)
	if target.Status != "ready" || target.ChannelID == "" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Cannot send test to %s: %s", target.GuildName, target.SkipReason))
		return
	}

	if _, sendErr := h.Session.ChannelMessageSendComplex(target.ChannelID, msgSend); sendErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Discord rejected message in #%s: %v", target.ChannelName, sendErr))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":            true,
		"guildId":       target.GuildID,
		"guildName":     target.GuildName,
		"channelId":     target.ChannelID,
		"channelName":   target.ChannelName,
		"channelSource": target.ChannelSource,
	})
}

func (h *Handler) HandleBotAdminBroadcastSend(w http.ResponseWriter, r *http.Request) {
	var body struct {
		broadcastMessageInput
		GuildIDs    []string `json:"guildIds"`
		ConfirmText string   `json:"confirmText"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(body.ConfirmText) != broadcastConfirmKey {
		writeError(w, http.StatusBadRequest, "Confirmation text must be exactly 'SEND'")
		return
	}

	msgSend, format, normHex, err := buildBroadcastMessage(body.broadcastMessageInput)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dedupIDs := make([]string, 0, len(body.GuildIDs))
	seen := make(map[string]struct{}, len(body.GuildIDs))
	for _, rawID := range body.GuildIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		dedupIDs = append(dedupIDs, id)
	}
	if len(dedupIDs) == 0 {
		writeError(w, http.StatusBadRequest, "Select at least one target server before sending")
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session is not connected")
		return
	}

	state := h.ensureBotAdminState()
	state.jobMu.Lock()
	if state.activeJobID != "" {
		state.jobMu.Unlock()
		writeError(w, http.StatusConflict, "Another broadcast is currently in progress. Please wait for it to finish.")
		return
	}

	jobID := auth.RandomHex(12)
	startedAt := time.Now().UTC()
	job := &broadcastJobSnapshot{
		JobID:     jobID,
		Status:    "running",
		Format:    format,
		Title:     strings.TrimSpace(body.Title),
		Total:     len(dedupIDs),
		StartedAt: startedAt,
		Results:   make([]broadcastJobResult, 0, len(dedupIDs)),
	}
	state.activeJobID = jobID
	state.jobs[jobID] = job
	state.jobOrder = append(state.jobOrder, jobID)
	for len(state.jobOrder) > maxStoredJobs {
		oldest := state.jobOrder[0]
		state.jobOrder = state.jobOrder[1:]
		if oldest != state.activeJobID {
			delete(state.jobs, oldest)
		}
	}
	state.jobMu.Unlock()

	sess := auth.GetSession(r)
	senderID := ""
	senderName := "Bot Admin"
	if sess != nil {
		senderID = sess.UserID
		if strings.TrimSpace(sess.DisplayName) != "" {
			senderName = sess.DisplayName
		} else if strings.TrimSpace(sess.Username) != "" {
			senderName = sess.Username
		}
	}

	titleSnapshot := strings.TrimSpace(body.Title)
	messageSnapshot := strings.TrimSpace(body.Message)
	footerSnapshot := strings.TrimSpace(body.Footer)

	go func() {
		defer func() {
			state.jobMu.Lock()
			completedAt := time.Now().UTC()
			job.Status = "completed"
			job.CompletedAt = &completedAt
			if state.activeJobID == jobID {
				state.activeJobID = ""
			}
			sentCount := job.Sent
			failedCount := job.Failed
			skippedCount := job.Skipped
			totalCount := job.Total
			state.jobMu.Unlock()

			if h.DB != nil {
				logEntry := models.BroadcastLog{
					SenderID:     senderID,
					SenderName:   senderName,
					Format:       format,
					Title:        titleSnapshot,
					Message:      messageSnapshot,
					Color:        normHex,
					Footer:       footerSnapshot,
					TotalTargets: totalCount,
					SentCount:    sentCount,
					FailedCount:  failedCount,
					SkippedCount: skippedCount,
				}
				_ = h.DB.Create(&logEntry).Error
			}
		}()

		liveGuilds, _ := h.fetchLiveBotGuilds(false)
		liveMap := make(map[string]botLiveGuild, len(liveGuilds))
		for _, lg := range liveGuilds {
			liveMap[lg.ID] = lg
		}

		dbGuildMap := make(map[string]models.Guild)
		if h.DB != nil {
			var dbGuilds []models.Guild
			h.DB.Where("guild_id IN ?", dedupIDs).Find(&dbGuilds)
			for _, g := range dbGuilds {
				dbGuildMap[g.GuildID] = g
			}
		}

		for idx, gid := range dedupIDs {
			lg, isLive := liveMap[gid]
			var res broadcastJobResult
			if !isLive {
				res = broadcastJobResult{
					GuildID:       gid,
					GuildName:     gid,
					ChannelSource: "none",
					Status:        "skipped",
					Error:         "Bot is no longer connected to this server",
				}
				state.jobMu.Lock()
				job.Skipped++
				job.Results = append(job.Results, res)
				state.jobMu.Unlock()
				continue
			}

			var dbgPtr *models.Guild
			if dbg, ok := dbGuildMap[gid]; ok {
				c := dbg
				dbgPtr = &c
			}
			target := h.resolveBroadcastTarget(lg, dbgPtr, false)
			if target.Status != "ready" || target.ChannelID == "" {
				res = broadcastJobResult{
					GuildID:       target.GuildID,
					GuildName:     target.GuildName,
					ChannelSource: "none",
					Status:        "skipped",
					Error:         target.SkipReason,
				}
				state.jobMu.Lock()
				job.Skipped++
				job.Results = append(job.Results, res)
				state.jobMu.Unlock()
				continue
			}

			if _, sendErr := h.Session.ChannelMessageSendComplex(target.ChannelID, msgSend); sendErr != nil {
				res = broadcastJobResult{
					GuildID:       target.GuildID,
					GuildName:     target.GuildName,
					ChannelID:     target.ChannelID,
					ChannelName:   target.ChannelName,
					ChannelSource: target.ChannelSource,
					Status:        "failed",
					Error:         sendErr.Error(),
				}
				state.jobMu.Lock()
				job.Failed++
				job.Results = append(job.Results, res)
				state.jobMu.Unlock()
			} else {
				res = broadcastJobResult{
					GuildID:       target.GuildID,
					GuildName:     target.GuildName,
					ChannelID:     target.ChannelID,
					ChannelName:   target.ChannelName,
					ChannelSource: target.ChannelSource,
					Status:        "sent",
				}
				state.jobMu.Lock()
				job.Sent++
				job.Results = append(job.Results, res)
				state.jobMu.Unlock()
			}

			if idx < len(dedupIDs)-1 {
				time.Sleep(broadcastPaceDelay)
			}
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"jobId": jobID,
		"total": len(dedupIDs),
	})
}

func (h *Handler) HandleBotAdminBroadcastJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" {
		writeError(w, http.StatusBadRequest, "Missing jobId")
		return
	}

	state := h.ensureBotAdminState()
	state.jobMu.RLock()
	job, ok := state.jobs[jobID]
	if !ok {
		state.jobMu.RUnlock()
		writeError(w, http.StatusNotFound, "Broadcast job not found")
		return
	}
	snapshot := *job
	snapshot.Results = make([]broadcastJobResult, len(job.Results))
	copy(snapshot.Results, job.Results)
	state.jobMu.RUnlock()

	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) HandleBotAdminBroadcastHistory(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"history": []interface{}{}})
		return
	}

	var logs []models.BroadcastLog
	h.DB.Order("created_at DESC").Limit(25).Find(&logs)

	type historyRow struct {
		ID           uint      `json:"id"`
		SenderName   string    `json:"senderName"`
		Format       string    `json:"format"`
		Title        string    `json:"title"`
		Message      string    `json:"message"`
		Color        string    `json:"color"`
		Footer       string    `json:"footer"`
		TotalTargets int       `json:"totalTargets"`
		SentCount    int       `json:"sentCount"`
		FailedCount  int       `json:"failedCount"`
		SkippedCount int       `json:"skippedCount"`
		CreatedAt    time.Time `json:"createdAt"`
	}
	out := make([]historyRow, 0, len(logs))
	for _, l := range logs {
		out = append(out, historyRow{
			ID:           l.ID,
			SenderName:   l.SenderName,
			Format:       l.Format,
			Title:        l.Title,
			Message:      l.Message,
			Color:        l.Color,
			Footer:       l.Footer,
			TotalTargets: l.TotalTargets,
			SentCount:    l.SentCount,
			FailedCount:  l.FailedCount,
			SkippedCount: l.SkippedCount,
			CreatedAt:    l.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"history": out})
}

type botAdminChannelDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	Writable bool   `json:"writable"`
}

func (h *Handler) resolveLiveGuildForAdmin(guildID string) (*botLiveGuild, []*discordgo.Channel, error) {
	liveGuilds, _ := h.fetchLiveBotGuilds(false)
	var matched *botLiveGuild
	for idx := range liveGuilds {
		if liveGuilds[idx].ID == guildID {
			copyG := liveGuilds[idx]
			matched = &copyG
			break
		}
	}
	if matched == nil {
		return nil, nil, nil
	}

	channels := matched.Channels
	if len(channels) == 0 && h.Session != nil {
		fetched, err := h.Session.GuildChannels(guildID)
		if err != nil {
			return matched, nil, err
		}
		channels = fetched
	}
	return matched, channels, nil
}

func (h *Handler) HandleBotAdminServerChannels(w http.ResponseWriter, r *http.Request) {
	guildID := strings.TrimSpace(r.PathValue("guildId"))
	if guildID == "" {
		writeError(w, http.StatusBadRequest, "Missing guildId")
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session is not connected")
		return
	}

	matched, channels, fetchErr := h.resolveLiveGuildForAdmin(guildID)
	if matched == nil {
		writeError(w, http.StatusNotFound, "Bot is not currently connected to that server")
		return
	}
	if fetchErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed fetching channels for server: %v", fetchErr))
		return
	}

	textChannels := make([]*discordgo.Channel, 0, len(channels))
	for _, ch := range channels {
		if ch != nil && ch.Type == discordgo.ChannelTypeGuildText && strings.TrimSpace(ch.ID) != "" {
			textChannels = append(textChannels, ch)
		}
	}
	sort.Slice(textChannels, func(i, j int) bool {
		if textChannels[i].Position != textChannels[j].Position {
			return textChannels[i].Position < textChannels[j].Position
		}
		return textChannels[i].ID < textChannels[j].ID
	})

	dgGuild := &discordgo.Guild{
		ID:              matched.ID,
		Name:            matched.Name,
		SystemChannelID: matched.SystemChannelID,
		Channels:        channels,
	}
	autoSelectedID := guildService.SelectWelcomeChannel(h.Session, dgGuild)

	out := make([]botAdminChannelDTO, 0, len(textChannels))
	for _, ch := range textChannels {
		out = append(out, botAdminChannelDTO{
			ID:       ch.ID,
			Name:     ch.Name,
			Position: ch.Position,
			Writable: guildService.BotCanPostWelcome(h.Session, matched.ID, ch),
		})
	}

	guildName := matched.Name
	if strings.TrimSpace(guildName) == "" {
		guildName = matched.ID
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"guildId":               matched.ID,
		"guildName":             guildName,
		"autoSelectedChannelId": autoSelectedID,
		"channels":              out,
	})
}

func (h *Handler) HandleBotAdminWelcomeTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GuildID   string `json:"guildId"`
		ChannelID string `json:"channelId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	guildID := strings.TrimSpace(body.GuildID)
	if guildID == "" {
		writeError(w, http.StatusBadRequest, "Select a server to send the welcome test to")
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session is not connected")
		return
	}

	matched, channels, fetchErr := h.resolveLiveGuildForAdmin(guildID)
	if matched == nil {
		writeError(w, http.StatusNotFound, "Bot is not currently connected to that server")
		return
	}
	if fetchErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed fetching channels for server: %v", fetchErr))
		return
	}

	guildName := matched.Name
	if strings.TrimSpace(guildName) == "" {
		guildName = matched.ID
	}

	requestedChannelID := strings.TrimSpace(body.ChannelID)
	targetChannelID := requestedChannelID
	targetChannelName := ""
	mode := "manual"

	if targetChannelID == "" {
		mode = "auto"
		dgGuild := &discordgo.Guild{
			ID:              matched.ID,
			Name:            matched.Name,
			SystemChannelID: matched.SystemChannelID,
			Channels:        channels,
		}
		targetChannelID = guildService.SelectWelcomeChannel(h.Session, dgGuild)
		if targetChannelID == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("No safe writable text channel found for %s", guildName))
			return
		}
	}

	var matchedCh *discordgo.Channel
	for _, ch := range channels {
		if ch != nil && ch.ID == targetChannelID {
			matchedCh = ch
			break
		}
	}
	if matchedCh == nil {
		fetchedCh, chErr := h.Session.Channel(targetChannelID)
		if chErr != nil || fetchedCh == nil {
			writeError(w, http.StatusBadRequest, "Selected channel was not found")
			return
		}
		matchedCh = fetchedCh
	}
	if matchedCh.GuildID != matched.ID {
		writeError(w, http.StatusBadRequest, "Selected channel does not belong to that server")
		return
	}
	if matchedCh.Type != discordgo.ChannelTypeGuildText {
		writeError(w, http.StatusBadRequest, "Selected channel must be a standard text channel")
		return
	}
	targetChannelName = matchedCh.Name
	if strings.TrimSpace(targetChannelName) == "" {
		targetChannelName = targetChannelID
	}

	msg := guildService.BuildWelcomeMessage(common.ResolveWebPortalURL())
	if _, sendErr := h.Session.ChannelMessageSendComplex(targetChannelID, msg); sendErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Discord rejected welcome test in #%s: %v", targetChannelName, sendErr))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":          true,
		"guildId":     matched.ID,
		"guildName":   guildName,
		"channelId":   targetChannelID,
		"channelName": targetChannelName,
		"mode":        mode,
	})
}
