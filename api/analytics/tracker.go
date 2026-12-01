package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"perfectOddsBot/models"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	OnlineWindow        = 5 * time.Minute
	OnlineWindowMinutes = 5
	DefaultFlushEvery   = 10 * time.Second
)

var easternLoc = loadEasternLocation()

func loadEasternLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil || loc == nil {
		return time.UTC
	}
	return loc
}

// Location returns the canonical Eastern Time location used for portal rollups.
func Location() *time.Location {
	return easternLoc
}

func DayKey(t time.Time) string {
	return t.In(easternLoc).Format("2006-01-02")
}

func HourKey(t time.Time) string {
	return t.In(easternLoc).Format("2006-01-02T15")
}

// HashVisitor creates an anonymous, non-reversible visitor token (never stores raw IPs).
func HashVisitor(ip, userAgent string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(ip) + "|" + strings.TrimSpace(userAgent)))
	return hex.EncodeToString(sum[:8])
}

// DetectDevice returns "mobile" or "desktop" based on explicit viewport hint or User-Agent.
func DetectDevice(userAgent, hint string) string {
	h := strings.ToLower(strings.TrimSpace(hint))
	if h == "mobile" || h == "desktop" {
		return h
	}
	ua := strings.ToLower(userAgent)
	for _, token := range []string{"iphone", "ipad", "ipod", "android", "mobile", "webos", "blackberry", "iemobile", "opera mini"} {
		if strings.Contains(ua, token) {
			return "mobile"
		}
	}
	return "desktop"
}

type OnlineSummary struct {
	Total         int `json:"total"`
	SignedIn      int `json:"signedIn"`
	PublicVisitor int `json:"publicVisitors"`
	WindowMinutes int `json:"windowMinutes"`
}

type onlineUserEntry struct {
	LastSeen time.Time
	Username string
	GuildID  string
}

type userDayKey struct {
	Day    string
	UserID string
}

type userDayDelta struct {
	Username      string
	LastGuildID   string
	LastGuildName string
	PageViews     int
	ActionsCount  int
	LoginCount    int
	FirstSeenAt   time.Time
	LastSeenAt    time.Time
}

type hourlyDelta struct {
	NewActiveUsers   int
	PageViews        int
	ActionsCount     int
	Logins           int
	PublicShareViews int
}

type featureDayKey struct {
	Day        string
	MetricType string
	MetricKey  string
}

type featureDayDelta struct {
	Label string
	Views int
}

// Tracker aggregates web portal presence and usage metrics in memory and flushes batches to MySQL.
type Tracker struct {
	db      *gorm.DB
	nowFunc func() time.Time

	onlineMu       sync.RWMutex
	onlineUsers    map[string]onlineUserEntry
	onlineVisitors map[string]time.Time

	bufMu         sync.Mutex
	userDeltas    map[userDayKey]*userDayDelta
	hourlyDeltas  map[string]*hourlyDelta
	featureDeltas map[featureDayKey]*featureDayDelta
	hourSeenUsers map[string]map[string]struct{}

	startOnce sync.Once
	stopCh    chan struct{}
}

func NewTracker(db *gorm.DB) *Tracker {
	return &Tracker{
		db:             db,
		nowFunc:        time.Now,
		onlineUsers:    make(map[string]onlineUserEntry),
		onlineVisitors: make(map[string]time.Time),
		userDeltas:     make(map[userDayKey]*userDayDelta),
		hourlyDeltas:   make(map[string]*hourlyDelta),
		featureDeltas:  make(map[featureDayKey]*featureDayDelta),
		hourSeenUsers:  make(map[string]map[string]struct{}),
		stopCh:         make(chan struct{}),
	}
}

func (t *Tracker) StartBackgroundFlush(interval time.Duration) {
	if t == nil || t.db == nil {
		return
	}
	if interval <= 0 {
		interval = DefaultFlushEvery
	}
	t.startOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					t.Flush()
				case <-t.stopCh:
					t.Flush()
					return
				}
			}
		}()
	})
}

func (t *Tracker) now() time.Time {
	if t.nowFunc != nil {
		return t.nowFunc()
	}
	return time.Now()
}

func (t *Tracker) touchOnline(now time.Time, userID, username, visitorKey, guildID string) {
	t.onlineMu.Lock()
	defer t.onlineMu.Unlock()
	if userID != "" {
		entry := t.onlineUsers[userID]
		entry.LastSeen = now
		if username != "" {
			entry.Username = username
		}
		if guildID != "" {
			entry.GuildID = guildID
		}
		t.onlineUsers[userID] = entry
		if visitorKey != "" {
			delete(t.onlineVisitors, visitorKey)
		}
	} else if visitorKey != "" {
		t.onlineVisitors[visitorKey] = now
	}
}

func (t *Tracker) OnlineCounts() OnlineSummary {
	if t == nil {
		return OnlineSummary{WindowMinutes: OnlineWindowMinutes}
	}
	cutoff := t.now().Add(-OnlineWindow)
	t.onlineMu.Lock()
	defer t.onlineMu.Unlock()

	for uid, entry := range t.onlineUsers {
		if entry.LastSeen.Before(cutoff) {
			delete(t.onlineUsers, uid)
		}
	}
	for vk, ts := range t.onlineVisitors {
		if ts.Before(cutoff) {
			delete(t.onlineVisitors, vk)
		}
	}
	signedIn := len(t.onlineUsers)
	visitors := len(t.onlineVisitors)
	return OnlineSummary{
		Total:         signedIn + visitors,
		SignedIn:      signedIn,
		PublicVisitor: visitors,
		WindowMinutes: OnlineWindowMinutes,
	}
}

func (t *Tracker) IsUserOnline(userID string) bool {
	if t == nil || userID == "" {
		return false
	}
	cutoff := t.now().Add(-OnlineWindow)
	t.onlineMu.RLock()
	defer t.onlineMu.RUnlock()
	entry, ok := t.onlineUsers[userID]
	return ok && !entry.LastSeen.Before(cutoff)
}

func (t *Tracker) markHourActorLocked(hourKey, actorID string) bool {
	if actorID == "" {
		return false
	}
	seen, ok := t.hourSeenUsers[hourKey]
	if !ok {
		// Prune stale hour keys (> 36h ago) when rolling into a new hour
		if len(t.hourSeenUsers) > 48 {
			cutoffKey := HourKey(t.now().Add(-36 * time.Hour))
			for hk := range t.hourSeenUsers {
				if hk < cutoffKey {
					delete(t.hourSeenUsers, hk)
				}
			}
		}
		seen = make(map[string]struct{})
		t.hourSeenUsers[hourKey] = seen
	}
	if _, already := seen[actorID]; already {
		return false
	}
	seen[actorID] = struct{}{}
	return true
}

func (t *Tracker) getOrCreateUserDeltaLocked(day, userID, username, guildID, guildName string, now time.Time) *userDayDelta {
	k := userDayKey{Day: day, UserID: userID}
	d, ok := t.userDeltas[k]
	if !ok {
		d = &userDayDelta{FirstSeenAt: now, LastSeenAt: now}
		t.userDeltas[k] = d
	}
	if username != "" {
		d.Username = username
	}
	if guildID != "" {
		d.LastGuildID = guildID
	}
	if guildName != "" {
		d.LastGuildName = guildName
	}
	if now.After(d.LastSeenAt) {
		d.LastSeenAt = now
	}
	return d
}

func (t *Tracker) getOrCreateHourlyDeltaLocked(hourKey string) *hourlyDelta {
	d, ok := t.hourlyDeltas[hourKey]
	if !ok {
		d = &hourlyDelta{}
		t.hourlyDeltas[hourKey] = d
	}
	return d
}

func (t *Tracker) incFeatureLocked(day, metricType, metricKey, label string) {
	if metricKey == "" {
		return
	}
	k := featureDayKey{Day: day, MetricType: metricType, MetricKey: metricKey}
	d, ok := t.featureDeltas[k]
	if !ok {
		d = &featureDayDelta{Label: label}
		t.featureDeltas[k] = d
	}
	if label != "" {
		d.Label = label
	}
	d.Views++
}

func (t *Tracker) RecordHeartbeat(userID, username, visitorKey, guildID string) {
	if t == nil {
		return
	}
	t.touchOnline(t.now(), userID, username, visitorKey, guildID)
}

func (t *Tracker) RecordLogin(userID, username string) {
	if t == nil || userID == "" {
		return
	}
	now := t.now()
	day := DayKey(now)
	hour := HourKey(now)

	t.touchOnline(now, userID, username, "", "")

	t.bufMu.Lock()
	defer t.bufMu.Unlock()

	ud := t.getOrCreateUserDeltaLocked(day, userID, username, "", "", now)
	ud.LoginCount++

	hd := t.getOrCreateHourlyDeltaLocked(hour)
	hd.Logins++
	if t.markHourActorLocked(hour, "u:"+userID) {
		hd.NewActiveUsers++
	}
}

func (t *Tracker) RecordPageView(userID, username, visitorKey, tab, guildID, guildName, device string) {
	if t == nil {
		return
	}
	now := t.now()
	day := DayKey(now)
	hour := HourKey(now)

	t.touchOnline(now, userID, username, visitorKey, guildID)

	t.bufMu.Lock()
	defer t.bufMu.Unlock()

	actorKey := ""
	if userID != "" {
		actorKey = "u:" + userID
		ud := t.getOrCreateUserDeltaLocked(day, userID, username, guildID, guildName, now)
		ud.PageViews++
	} else if visitorKey != "" {
		actorKey = "v:" + visitorKey
	}

	hd := t.getOrCreateHourlyDeltaLocked(hour)
	hd.PageViews++
	if t.markHourActorLocked(hour, actorKey) {
		hd.NewActiveUsers++
	}

	if tab != "" {
		t.incFeatureLocked(day, "tab", tab, tab)
	}
	if guildID != "" {
		lbl := guildName
		if lbl == "" {
			lbl = guildID
		}
		t.incFeatureLocked(day, "guild", guildID, lbl)
	}
	if device == "mobile" || device == "desktop" {
		t.incFeatureLocked(day, "device", device, device)
	}
}

func (t *Tracker) RecordAction(userID, username, guildID string) {
	if t == nil || userID == "" {
		return
	}
	now := t.now()
	day := DayKey(now)
	hour := HourKey(now)

	t.touchOnline(now, userID, username, "", guildID)

	t.bufMu.Lock()
	defer t.bufMu.Unlock()

	ud := t.getOrCreateUserDeltaLocked(day, userID, username, guildID, "", now)
	ud.ActionsCount++

	hd := t.getOrCreateHourlyDeltaLocked(hour)
	hd.ActionsCount++
	if t.markHourActorLocked(hour, "u:"+userID) {
		hd.NewActiveUsers++
	}
}

func (t *Tracker) RecordPublicShareView(visitorKey, guildID, guildName, device string) {
	if t == nil {
		return
	}
	now := t.now()
	day := DayKey(now)
	hour := HourKey(now)

	t.touchOnline(now, "", "", visitorKey, guildID)

	t.bufMu.Lock()
	defer t.bufMu.Unlock()

	hd := t.getOrCreateHourlyDeltaLocked(hour)
	hd.PublicShareViews++
	hd.PageViews++
	if visitorKey != "" && t.markHourActorLocked(hour, "v:"+visitorKey) {
		hd.NewActiveUsers++
	}

	t.incFeatureLocked(day, "tab", "public-share", "public-share")
	if guildID != "" {
		lbl := guildName
		if lbl == "" {
			lbl = guildID
		}
		t.incFeatureLocked(day, "guild", guildID, lbl)
	}
	if device == "mobile" || device == "desktop" {
		t.incFeatureLocked(day, "device", device, device)
	}
}

// Flush writes all accumulated in-memory deltas into MySQL using atomic upserts.
func (t *Tracker) Flush() {
	if t == nil || t.db == nil {
		return
	}

	t.bufMu.Lock()
	if len(t.userDeltas) == 0 && len(t.hourlyDeltas) == 0 && len(t.featureDeltas) == 0 {
		t.bufMu.Unlock()
		return
	}
	userBatch := t.userDeltas
	hourlyBatch := t.hourlyDeltas
	featureBatch := t.featureDeltas
	t.userDeltas = make(map[userDayKey]*userDayDelta)
	t.hourlyDeltas = make(map[string]*hourlyDelta)
	t.featureDeltas = make(map[featureDayKey]*featureDayDelta)
	t.bufMu.Unlock()

	for k, d := range userBatch {
		row := models.PortalUserDaily{
			Day:           k.Day,
			UserDiscordID: k.UserID,
			Username:      d.Username,
			LastGuildID:   d.LastGuildID,
			LastGuildName: d.LastGuildName,
			PageViews:     d.PageViews,
			ActionsCount:  d.ActionsCount,
			LoginCount:    d.LoginCount,
			FirstSeenAt:   d.FirstSeenAt,
			LastSeenAt:    d.LastSeenAt,
		}
		updates := map[string]interface{}{
			"page_views":    gorm.Expr("page_views + ?", d.PageViews),
			"actions_count": gorm.Expr("actions_count + ?", d.ActionsCount),
			"login_count":   gorm.Expr("login_count + ?", d.LoginCount),
			"last_seen_at":  d.LastSeenAt,
		}
		if d.Username != "" {
			updates["username"] = d.Username
		}
		if d.LastGuildID != "" {
			updates["last_guild_id"] = d.LastGuildID
		}
		if d.LastGuildName != "" {
			updates["last_guild_name"] = d.LastGuildName
		}
		_ = t.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "day"}, {Name: "user_discord_id"}},
			DoUpdates: clause.Assignments(updates),
		}).Create(&row).Error
	}

	for hk, d := range hourlyBatch {
		row := models.PortalHourlyStat{
			HourBucket:       hk,
			ActiveUsers:      d.NewActiveUsers,
			PageViews:        d.PageViews,
			ActionsCount:     d.ActionsCount,
			Logins:           d.Logins,
			PublicShareViews: d.PublicShareViews,
		}
		_ = t.db.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "hour_bucket"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"active_users":       gorm.Expr("active_users + ?", d.NewActiveUsers),
				"page_views":         gorm.Expr("page_views + ?", d.PageViews),
				"actions_count":      gorm.Expr("actions_count + ?", d.ActionsCount),
				"logins":             gorm.Expr("logins + ?", d.Logins),
				"public_share_views": gorm.Expr("public_share_views + ?", d.PublicShareViews),
			}),
		}).Create(&row).Error
	}

	for k, d := range featureBatch {
		row := models.PortalFeatureDaily{
			Day:        k.Day,
			MetricType: k.MetricType,
			MetricKey:  k.MetricKey,
			Label:      d.Label,
			Views:      d.Views,
		}
		updates := map[string]interface{}{
			"views": gorm.Expr("views + ?", d.Views),
		}
		if d.Label != "" {
			updates["label"] = d.Label
		}
		_ = t.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "day"}, {Name: "metric_type"}, {Name: "metric_key"}},
			DoUpdates: clause.Assignments(updates),
		}).Create(&row).Error
	}
}
