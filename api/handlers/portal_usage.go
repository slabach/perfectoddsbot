package handlers

import (
	"math"
	"net/http"
	"perfectOddsBot/api/analytics"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"sort"
	"strings"
	"time"
)

var allowedPortalTabs = map[string]string{
	"landing":      "Landing Page",
	"servers":      "Server Picker",
	"overview":     "Overview",
	"activity":     "Activity",
	"betting":      "Betting",
	"leaderboard":  "Leaderboards",
	"cards":        "Cards",
	"watchlist":    "Watchlist",
	"insights":     "Insights",
	"polls":        "Polls & Spins",
	"settings":     "Server Settings",
	"bot-info":     "Bot Info",
	"public-share": "Public Shares",
}

func (h *Handler) HandlePortalTrack(w http.ResponseWriter, r *http.Request) {
	if h.Tracker == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	var body struct {
		Kind      string `json:"kind"`      // "view" | "heartbeat"
		Tab       string `json:"tab"`       // allowedPortalTabs key
		GuildID   string `json:"guildId"`   // optional
		GuildName string `json:"guildName"` // optional
		Device    string `json:"device"`    // optional "mobile" | "desktop"
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	if kind == "" {
		kind = "view"
	}
	if kind != "view" && kind != "heartbeat" {
		writeError(w, http.StatusBadRequest, "Invalid kind")
		return
	}

	tab := strings.ToLower(strings.TrimSpace(body.Tab))
	if kind == "view" {
		if _, ok := allowedPortalTabs[tab]; !ok {
			writeError(w, http.StatusBadRequest, "Unknown portal tab")
			return
		}
	}

	// Verify session if present; completely ignore the bot owner so admin/testing never pollutes metrics.
	var userID, username string
	if h.Auth != nil {
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			if sess, vErr := h.Auth.VerifySession(cookie.Value); vErr == nil {
				if h.Auth.IsBotAdmin(sess.UserID) {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				userID = sess.UserID
				username = strings.TrimSpace(sess.DisplayName)
				if username == "" {
					username = strings.TrimSpace(sess.Username)
				}
			}
		}
	}

	visitorKey := analytics.HashVisitor(extractClientIP(r), r.UserAgent())
	guildID := strings.TrimSpace(body.GuildID)
	if len([]rune(guildID)) > 64 {
		guildID = string([]rune(guildID)[:64])
	}
	guildName := strings.TrimSpace(body.GuildName)
	if len([]rune(guildName)) > 128 {
		guildName = string([]rune(guildName)[:128])
	}
	device := analytics.DetectDevice(r.UserAgent(), body.Device)

	if kind == "heartbeat" {
		h.Tracker.RecordHeartbeat(userID, username, visitorKey, guildID)
	} else {
		h.Tracker.RecordPageView(userID, username, visitorKey, tab, guildID, guildName, device)
	}

	w.WriteHeader(http.StatusNoContent)
}

type portalSeriesPointDTO struct {
	Bucket           string `json:"bucket"`
	Label            string `json:"label"`
	ActiveUsers      int    `json:"activeUsers"`
	PageViews        int    `json:"pageViews"`
	Actions          int    `json:"actions"`
	Logins           int    `json:"logins"`
	PublicShareViews int    `json:"publicShareViews"`
}

type portalTabStatDTO struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Views   int    `json:"views"`
	Percent int    `json:"percent"`
}

type portalServerStatDTO struct {
	GuildID   string `json:"guildId"`
	GuildName string `json:"guildName"`
	Views     int    `json:"views"`
}

type portalRecentUserDTO struct {
	UserDiscordID  string    `json:"userDiscordId"`
	Username       string    `json:"username"`
	LastGuildID    string    `json:"lastGuildId"`
	LastGuildName  string    `json:"lastGuildName"`
	PageViewsToday int       `json:"pageViewsToday"`
	ActionsToday   int       `json:"actionsToday"`
	LastSeenAt     time.Time `json:"lastSeenAt"`
	IsOnline       bool      `json:"isOnline"`
}

func (h *Handler) HandleBotAdminPortalUsage(w http.ResponseWriter, r *http.Request) {
	windowLabel, _ := parseAdminWindow(r.URL.Query().Get("window"))

	// Flush pending in-memory deltas so the dashboard shows up-to-the-second numbers.
	if h.Tracker != nil {
		h.Tracker.Flush()
	}

	online := analytics.OnlineSummary{WindowMinutes: analytics.OnlineWindowMinutes}
	if h.Tracker != nil {
		online = h.Tracker.OnlineCounts()
	}

	loc := analytics.Location()
	nowET := time.Now().In(loc)
	todayKey := nowET.Format("2006-01-02")
	wauStart := nowET.AddDate(0, 0, -6).Format("2006-01-02")
	mauStart := nowET.AddDate(0, 0, -29).Format("2006-01-02")

	windowDays := 7
	if windowLabel == "24h" {
		windowDays = 1
	} else if windowLabel == "30d" {
		windowDays = 30
	}
	windowStartDay := nowET.AddDate(0, 0, -(windowDays - 1)).Format("2006-01-02")
	windowStartHour := nowET.Add(-23 * time.Hour).Format("2006-01-02T15")

	var dau, wau, mau, allTimeUsers int64
	var newUsersInWindow, returningUsersInWindow int64
	var loginsInWindow, pageViewsInWindow, actionsInWindow, publicShareViewsInWindow int64

	series := make([]portalSeriesPointDTO, 0)
	topTabs := make([]portalTabStatDTO, 0)
	topServers := make([]portalServerStatDTO, 0)
	recentUsers := make([]portalRecentUserDTO, 0)
	mobileViews := 0
	desktopViews := 0

	if h.DB != nil {
		h.DB.Model(&models.PortalUserDaily{}).Where("day = ?", todayKey).Distinct("user_discord_id").Count(&dau)
		h.DB.Model(&models.PortalUserDaily{}).Where("day >= ?", wauStart).Distinct("user_discord_id").Count(&wau)
		h.DB.Model(&models.PortalUserDaily{}).Where("day >= ?", mauStart).Distinct("user_discord_id").Count(&mau)
		h.DB.Model(&models.PortalUserDaily{}).Distinct("user_discord_id").Count(&allTimeUsers)

		// New vs Returning users in selected window (by earliest recorded portal day per user)
		type firstDayRow struct {
			UserDiscordID string
			FirstDay      string
		}
		var windowUsers []string
		h.DB.Model(&models.PortalUserDaily{}).
			Where("day >= ?", windowStartDay).
			Distinct("user_discord_id").
			Pluck("user_discord_id", &windowUsers)
		if len(windowUsers) > 0 {
			var firstDays []firstDayRow
			h.DB.Model(&models.PortalUserDaily{}).
				Select("user_discord_id, MIN(day) AS first_day").
				Where("user_discord_id IN ?", windowUsers).
				Group("user_discord_id").
				Scan(&firstDays)
			for _, row := range firstDays {
				if row.FirstDay >= windowStartDay {
					newUsersInWindow++
				} else {
					returningUsersInWindow++
				}
			}
		}

		// Time-series + aggregate activity totals
		if windowLabel == "24h" {
			var hourRows []models.PortalHourlyStat
			h.DB.Where("hour_bucket >= ?", windowStartHour).Order("hour_bucket ASC").Find(&hourRows)
			byHour := make(map[string]models.PortalHourlyStat, len(hourRows))
			for _, hr := range hourRows {
				byHour[hr.HourBucket] = hr
				pageViewsInWindow += int64(hr.PageViews)
				actionsInWindow += int64(hr.ActionsCount)
				loginsInWindow += int64(hr.Logins)
				publicShareViewsInWindow += int64(hr.PublicShareViews)
			}
			for i := 23; i >= 0; i-- {
				slot := nowET.Add(-time.Duration(i) * time.Hour)
				hk := slot.Format("2006-01-02T15")
				hr := byHour[hk]
				series = append(series, portalSeriesPointDTO{
					Bucket:           hk,
					Label:            slot.Format("3 PM"),
					ActiveUsers:      hr.ActiveUsers,
					PageViews:        hr.PageViews,
					Actions:          hr.ActionsCount,
					Logins:           hr.Logins,
					PublicShareViews: hr.PublicShareViews,
				})
			}
		} else {
			type dayUsersRow struct {
				Day   string
				Users int
			}
			var duRows []dayUsersRow
			h.DB.Model(&models.PortalUserDaily{}).
				Select("day, COUNT(DISTINCT user_discord_id) AS users").
				Where("day >= ?", windowStartDay).
				Group("day").
				Scan(&duRows)
			usersByDay := make(map[string]int, len(duRows))
			for _, r := range duRows {
				usersByDay[r.Day] = r.Users
			}

			var hourRows []models.PortalHourlyStat
			h.DB.Where("hour_bucket >= ?", windowStartDay+"T00").Find(&hourRows)
			type daySum struct {
				views, actions, logins, shares int
			}
			sumsByDay := make(map[string]daySum)
			for _, hr := range hourRows {
				if len(hr.HourBucket) < 10 {
					continue
				}
				dk := hr.HourBucket[:10]
				cur := sumsByDay[dk]
				cur.views += hr.PageViews
				cur.actions += hr.ActionsCount
				cur.logins += hr.Logins
				cur.shares += hr.PublicShareViews
				sumsByDay[dk] = cur
				pageViewsInWindow += int64(hr.PageViews)
				actionsInWindow += int64(hr.ActionsCount)
				loginsInWindow += int64(hr.Logins)
				publicShareViewsInWindow += int64(hr.PublicShareViews)
			}

			for i := windowDays - 1; i >= 0; i-- {
				slot := nowET.AddDate(0, 0, -i)
				dk := slot.Format("2006-01-02")
				sm := sumsByDay[dk]
				series = append(series, portalSeriesPointDTO{
					Bucket:           dk,
					Label:            slot.Format("Jan 2"),
					ActiveUsers:      usersByDay[dk],
					PageViews:        sm.views,
					Actions:          sm.actions,
					Logins:           sm.logins,
					PublicShareViews: sm.shares,
				})
			}
		}

		// Feature breakdowns (tabs, guilds, devices)
		type featAggRow struct {
			MetricType string
			MetricKey  string
			Label      string
			TotalViews int
		}
		var featRows []featAggRow
		h.DB.Model(&models.PortalFeatureDaily{}).
			Select("metric_type, metric_key, MAX(label) AS label, SUM(views) AS total_views").
			Where("day >= ?", windowStartDay).
			Group("metric_type, metric_key").
			Scan(&featRows)

		totalTabViews := 0
		var rawTabs []featAggRow
		var rawServers []featAggRow
		for _, fr := range featRows {
			switch fr.MetricType {
			case "tab":
				rawTabs = append(rawTabs, fr)
				totalTabViews += fr.TotalViews
			case "guild":
				rawServers = append(rawServers, fr)
			case "device":
				if fr.MetricKey == "mobile" {
					mobileViews += fr.TotalViews
				} else if fr.MetricKey == "desktop" {
					desktopViews += fr.TotalViews
				}
			}
		}

		sort.Slice(rawTabs, func(i, j int) bool {
			if rawTabs[i].TotalViews != rawTabs[j].TotalViews {
				return rawTabs[i].TotalViews > rawTabs[j].TotalViews
			}
			return rawTabs[i].MetricKey < rawTabs[j].MetricKey
		})
		for _, rt := range rawTabs {
			lbl := allowedPortalTabs[rt.MetricKey]
			if lbl == "" {
				lbl = rt.Label
			}
			if lbl == "" {
				lbl = rt.MetricKey
			}
			pct := 0
			if totalTabViews > 0 {
				pct = int(math.Round(float64(rt.TotalViews) * 100 / float64(totalTabViews)))
			}
			topTabs = append(topTabs, portalTabStatDTO{
				Key:     rt.MetricKey,
				Label:   lbl,
				Views:   rt.TotalViews,
				Percent: pct,
			})
		}

		sort.Slice(rawServers, func(i, j int) bool {
			if rawServers[i].TotalViews != rawServers[j].TotalViews {
				return rawServers[i].TotalViews > rawServers[j].TotalViews
			}
			return rawServers[i].MetricKey < rawServers[j].MetricKey
		})
		if len(rawServers) > 10 {
			rawServers = rawServers[:10]
		}
		guildIDs := make([]string, 0, len(rawServers))
		for _, rs := range rawServers {
			guildIDs = append(guildIDs, rs.MetricKey)
		}

		// Recent signed-in portal users (latest 10 unique users)
		var recentDailyRows []models.PortalUserDaily
		h.DB.Order("last_seen_at DESC").Limit(40).Find(&recentDailyRows)
		seenUser := make(map[string]struct{})
		for _, u := range recentDailyRows {
			if _, ok := seenUser[u.UserDiscordID]; ok {
				continue
			}
			seenUser[u.UserDiscordID] = struct{}{}
			if u.LastGuildID != "" {
				guildIDs = append(guildIDs, u.LastGuildID)
			}
			if len(seenUser) >= 10 {
				break
			}
		}

		liveGuilds, _ := h.fetchLiveBotGuilds(false)
		liveMap := make(map[string]botLiveGuild, len(liveGuilds))
		for _, lg := range liveGuilds {
			liveMap[lg.ID] = lg
		}
		nameMap := h.resolveGuildNameMap(guildIDs, liveMap)

		for _, rs := range rawServers {
			name := nameMap[rs.MetricKey]
			if name == "" {
				name = rs.Label
			}
			if name == "" {
				name = rs.MetricKey
			}
			topServers = append(topServers, portalServerStatDTO{
				GuildID:   rs.MetricKey,
				GuildName: name,
				Views:     rs.TotalViews,
			})
		}

		seenUser = make(map[string]struct{})
		for _, u := range recentDailyRows {
			if _, ok := seenUser[u.UserDiscordID]; ok {
				continue
			}
			seenUser[u.UserDiscordID] = struct{}{}
			gName := u.LastGuildName
			if u.LastGuildID != "" {
				if resolved := nameMap[u.LastGuildID]; resolved != "" {
					gName = resolved
				}
			}
			uname := strings.TrimSpace(u.Username)
			if uname == "" {
				uname = u.UserDiscordID
			}
			viewsToday := 0
			actionsToday := 0
			if u.Day == todayKey {
				viewsToday = u.PageViews
				actionsToday = u.ActionsCount
			}
			isOnline := false
			if h.Tracker != nil {
				isOnline = h.Tracker.IsUserOnline(u.UserDiscordID)
			}
			recentUsers = append(recentUsers, portalRecentUserDTO{
				UserDiscordID:  u.UserDiscordID,
				Username:       uname,
				LastGuildID:    u.LastGuildID,
				LastGuildName:  gName,
				PageViewsToday: viewsToday,
				ActionsToday:   actionsToday,
				LastSeenAt:     u.LastSeenAt,
				IsOnline:       isOnline,
			})
			if len(recentUsers) >= 10 {
				break
			}
		}
	}

	stickinessPct := 0
	if mau > 0 {
		stickinessPct = int(math.Round(float64(dau) * 100 / float64(mau)))
		if stickinessPct > 100 {
			stickinessPct = 100
		}
	}

	totalDevices := mobileViews + desktopViews
	mobilePct := 0
	desktopPct := 0
	if totalDevices > 0 {
		mobilePct = int(math.Round(float64(mobileViews) * 100 / float64(totalDevices)))
		desktopPct = 100 - mobilePct
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"window":    windowLabel,
		"timezone":  "America/New_York",
		"onlineNow": online,
		"summary": map[string]interface{}{
			"dau":                      dau,
			"wau":                      wau,
			"mau":                      mau,
			"stickinessPercent":        stickinessPct,
			"allTimeUsers":             allTimeUsers,
			"newUsersInWindow":         newUsersInWindow,
			"returningUsersInWindow":   returningUsersInWindow,
			"loginsInWindow":           loginsInWindow,
			"pageViewsInWindow":        pageViewsInWindow,
			"actionsInWindow":          actionsInWindow,
			"publicShareViewsInWindow": publicShareViewsInWindow,
		},
		"series":            series,
		"topTabs":           topTabs,
		"topServers":        topServers,
		"devices": map[string]interface{}{
			"mobile":         mobileViews,
			"desktop":        desktopViews,
			"mobilePercent":  mobilePct,
			"desktopPercent": desktopPct,
		},
		"recentPortalUsers": recentUsers,
		"generatedAt":       time.Now().UTC(),
	})
}
