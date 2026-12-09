package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/watchlistService"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxImportBodyBytes         = 5 << 20 // 5 MiB
	maxImportEntries           = 2000
	maxImportDiscordMemberHits = 50
)

// SanitizeHTTPURL allows only http:// or https:// URLs with a non-empty host (blocks javascript: XSS).
func SanitizeHTTPURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return trimmed
}

var (
	reMentionDigits = regexp.MustCompile(`\d{15,22}`)
	reIMDbID        = regexp.MustCompile(`tt\d{5,12}`)
	reFourDigitYear = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)
	reFirstInt      = regexp.MustCompile(`\d+`)
)

type guildMemberDTO struct {
	DiscordID string   `json:"discordId"`
	Username  string   `json:"username"`
	Points    *float64 `json:"points,omitempty"`
}

func (h *Handler) HandleListGuildMembers(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	byID := make(map[string]string)
	pointsByID := make(map[string]float64)

	// Always include the signed-in user
	if gCtx.Session != nil && gCtx.Session.UserID != "" {
		name := strings.TrimSpace(gCtx.Session.DisplayName)
		if name == "" {
			name = strings.TrimSpace(gCtx.Session.Username)
		}
		if name != "" {
			byID[gCtx.Session.UserID] = name
		}
	}

	// Pull known members from the guild's users table
	if h.DB != nil {
		var dbUsers []models.User
		h.DB.Where("guild_id = ?", guildID).Find(&dbUsers)
		for _, u := range dbUsers {
			id := strings.TrimSpace(u.DiscordID)
			if id == "" {
				continue
			}
			pointsByID[id] = u.Points
			name := ""
			if u.Username != nil {
				name = strings.TrimSpace(*u.Username)
			}
			if name != "" {
				byID[id] = name
			} else if _, exists := byID[id]; !exists {
				byID[id] = id
			}
		}
	}

	// Best-effort live Discord member list (succeeds when Server Members Intent is enabled)
	if h.Session != nil {
		if members, err := h.Session.GuildMembers(guildID, "", 1000); err == nil {
			for _, m := range members {
				if m == nil || m.User == nil || m.User.Bot {
					continue
				}
				name := strings.TrimSpace(m.Nick)
				if name == "" {
					name = common.GetUsernameFromUser(m.User)
				}
				if name != "" {
					byID[m.User.ID] = name
				}
			}
		}
	}

	out := make([]guildMemberDTO, 0, len(byID))
	for id, name := range byID {
		dto := guildMemberDTO{
			DiscordID: id,
			Username:  name,
		}
		if pts, ok := pointsByID[id]; ok {
			p := pts
			dto.Points = &p
		}
		out = append(out, dto)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Username) < strings.ToLower(out[j].Username)
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{"members": out})
}

// ImportedWatchlistEntry is the normalized intermediate representation for external & backup imports.
type ImportedWatchlistEntry struct {
	Title           string
	MediaType       string
	ExternalSource  string
	ExternalID      string
	IMDbID          string
	ReleaseYear     int
	Overview        string
	PosterURL       string
	TrailerURL      string
	RuntimeMinutes       int
	ExternalRating       float64
	ExternalRatingSource string
	Status               string
	Genres          []string
	Tags            []string
	Providers       map[string][]string
	RequesterID     string
	RequesterHint   string
	RequestedAt     *time.Time
}

type externalBotEntry struct {
	Name          string          `json:"Name"`
	URL           string          `json:"URL"`
	Requester     string          `json:"Requester"`
	RequestTime   string          `json:"RequestTime"`
	Tags          []string        `json:"Tags"`
	PosterURL     string          `json:"PosterURL"`
	ReleaseDate   string          `json:"Release Date"`
	Runtime       string          `json:"Runtime"`
	Rating        json.RawMessage `json:"Rating"`
	RatingSource  string          `json:"Rating Source"`
	Description   string          `json:"Description"`
	Watched       json.RawMessage `json:"Watched"`
	AvailableOn   string          `json:"Available On"`
	TMDBID        json.RawMessage `json:"TMDB ID"`
	TMDBMediaType string          `json:"TMDB Media Type"`
	TrailerURL    string          `json:"Trailer URL"`
}

func ExtractDiscordID(raw string) string {
	return reMentionDigits.FindString(strings.TrimSpace(raw))
}

func ExtractIMDbID(raw string) string {
	return reIMDbID.FindString(strings.TrimSpace(raw))
}

func ParseReleaseYear(raw string) int {
	match := reFourDigitYear.FindString(raw)
	if match == "" {
		return 0
	}
	yr, _ := strconv.Atoi(match)
	return yr
}

func ParseRuntimeMinutes(raw string) int {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0
	}
	if strings.Contains(s, "h") {
		var hours, mins int
		parts := strings.SplitN(s, "h", 2)
		if m := reFirstInt.FindString(parts[0]); m != "" {
			hours, _ = strconv.Atoi(m)
		}
		if len(parts) == 2 {
			if m := reFirstInt.FindString(parts[1]); m != "" {
				mins, _ = strconv.Atoi(m)
			}
		}
		return hours*60 + mins
	}
	if m := reFirstInt.FindString(s); m != "" {
		n, _ := strconv.Atoi(m)
		return n
	}
	return 0
}

func parseFlexibleFloat(raw json.RawMessage) float64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

func parseFlexibleID(raw json.RawMessage) string {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" || s == "0" {
		return ""
	}
	return s
}

func parseWatchedStatus(raw json.RawMessage) string {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(string(raw)), `"`))
	switch s {
	case "yes", "true", "1", "watched":
		return models.WatchlistStatusWatched
	case "watching", "in_progress", "now watching":
		return models.WatchlistStatusWatching
	default:
		return models.WatchlistStatusUnwatched
	}
}

func parseRequestDate(raw string) *time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	layouts := []string{
		"02 Jan 2006",
		"2 Jan 2006",
		"Jan 2, 2006",
		"2006-01-02",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return &t
		}
	}
	return nil
}

func convertExternalEntry(e externalBotEntry, memberNames map[string]string) (ImportedWatchlistEntry, bool) {
	title := strings.TrimSpace(e.Name)
	if title == "" {
		return ImportedWatchlistEntry{}, false
	}

	mediaType := strings.ToLower(strings.TrimSpace(e.TMDBMediaType))
	if mediaType == "series" || mediaType == "show" || mediaType == "tv show" {
		mediaType = models.MediaTypeTV
	}
	if mediaType != models.MediaTypeMovie && mediaType != models.MediaTypeTV {
		mediaType = models.MediaTypeMovie
		for _, tag := range e.Tags {
			lt := strings.ToLower(strings.TrimSpace(tag))
			if lt == "tv" || lt == "tv show" || lt == "series" || lt == "anime" {
				mediaType = models.MediaTypeTV
				break
			}
		}
	}

	imdbID := ExtractIMDbID(e.URL)
	tmdbID := parseFlexibleID(e.TMDBID)
	extSource := "import"
	extID := watchlistService.Slugify(title)
	if tmdbID != "" {
		extSource = "tmdb"
		extID = tmdbID
	} else if imdbID != "" {
		extSource = "imdb"
		extID = imdbID
	}

	var genres []string
	var tags []string
	seenTag := make(map[string]bool)
	for _, rawTag := range e.Tags {
		t := strings.TrimSpace(rawTag)
		if t == "" {
			continue
		}
		lt := strings.ToLower(t)
		if lt == "movie" || lt == "movies" || lt == "tv" || lt == "tv show" || lt == "series" {
			continue
		}
		if !seenTag[lt] {
			seenTag[lt] = true
			genres = append(genres, t)
			tags = append(tags, t)
		}
	}

	providers := map[string][]string{}
	if strings.TrimSpace(e.AvailableOn) != "" {
		seenProv := make(map[string]bool)
		var list []string
		for _, p := range strings.Split(e.AvailableOn, ",") {
			clean := strings.TrimSpace(p)
			if clean == "" {
				continue
			}
			key := strings.ToLower(clean)
			if !seenProv[key] {
				seenProv[key] = true
				list = append(list, clean)
			}
		}
		if len(list) > 0 {
			providers["flatrate"] = list
		}
	}

	reqID := ExtractDiscordID(e.Requester)
	reqHint := ""
	if reqID != "" && memberNames != nil {
		reqHint = strings.TrimSpace(memberNames[reqID])
	}
	if reqHint == "" && reqID == "" {
		// If Requester is a plain username instead of a mention, keep it as a hint
		plain := strings.TrimSpace(e.Requester)
		if plain != "" && !strings.HasPrefix(plain, "<@") {
			reqHint = plain
		}
	}

	ratingSrc := strings.ToLower(strings.TrimSpace(e.RatingSource))
	if ratingSrc == "" {
		if imdbID != "" && tmdbID == "" {
			ratingSrc = "imdb"
		} else {
			ratingSrc = "tmdb"
		}
	}

	return ImportedWatchlistEntry{
		Title:                title,
		MediaType:            mediaType,
		ExternalSource:       extSource,
		ExternalID:           extID,
		IMDbID:               imdbID,
		ReleaseYear:          ParseReleaseYear(e.ReleaseDate),
		Overview:             strings.TrimSpace(e.Description),
		PosterURL:            SanitizeHTTPURL(e.PosterURL),
		TrailerURL:           SanitizeHTTPURL(e.TrailerURL),
		RuntimeMinutes:       ParseRuntimeMinutes(e.Runtime),
		ExternalRating:       sanitizeImportedScore(parseFlexibleFloat(e.Rating)),
		ExternalRatingSource: ratingSrc,
		Status:               parseWatchedStatus(e.Watched),
		Genres:         genres,
		Tags:           tags,
		Providers:      providers,
		RequesterID:    reqID,
		RequesterHint:  reqHint,
		RequestedAt:    parseRequestDate(e.RequestTime),
	}, true
}

// ParseWatchlistImportJSON parses either the external watchlist bot's export format
// ("watchlist_full_export") or PerfectOddsBot's native export backup format.
func ParseWatchlistImportJSON(raw []byte) ([]ImportedWatchlistEntry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("empty JSON payload")
	}

	// Case 1: Bare JSON array of external entries
	if strings.HasPrefix(trimmed, "[") {
		var arr []externalBotEntry
		if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
			return nil, fmt.Errorf("invalid JSON array: %w", err)
		}
		out := make([]ImportedWatchlistEntry, 0, len(arr))
		for _, e := range arr {
			if conv, ok := convertExternalEntry(e, nil); ok {
				out = append(out, conv)
			}
		}
		return out, nil
	}

	// Case 2: Object export (external bot or PerfectOddsBot backup)
	var envelope struct {
		Watchlist   []externalBotEntry     `json:"watchlist"`
		MemberNames map[string]string      `json:"member_names"`
		Items       []models.WatchlistItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		return nil, fmt.Errorf("invalid JSON object: %w", err)
	}

	if len(envelope.Watchlist) > 0 {
		out := make([]ImportedWatchlistEntry, 0, len(envelope.Watchlist))
		for _, e := range envelope.Watchlist {
			if conv, ok := convertExternalEntry(e, envelope.MemberNames); ok {
				out = append(out, conv)
			}
		}
		return out, nil
	}

	if len(envelope.Items) > 0 {
		out := make([]ImportedWatchlistEntry, 0, len(envelope.Items))
		for _, it := range envelope.Items {
			title := strings.TrimSpace(it.Title)
			if title == "" {
				continue
			}
			var tagNames []string
			for _, t := range it.Tags {
				if strings.TrimSpace(t.Name) != "" {
					tagNames = append(tagNames, strings.TrimSpace(t.Name))
				}
			}
			created := it.CreatedAt
			var createdPtr *time.Time
			if !created.IsZero() {
				createdPtr = &created
			}
			out = append(out, ImportedWatchlistEntry{
				Title:          title,
				MediaType:      it.MediaType,
				ExternalSource: it.ExternalSource,
				ExternalID:     it.ExternalID,
				IMDbID:         it.IMDbID,
				ReleaseYear:    it.ReleaseYear,
				Overview:             it.Overview,
				PosterURL:            SanitizeHTTPURL(it.PosterURL),
				TrailerURL:           SanitizeHTTPURL(it.TrailerURL),
				RuntimeMinutes:       it.RuntimeMinutes,
				ExternalRating:       sanitizeImportedScore(it.ExternalRating),
				ExternalRatingSource: it.ExternalRatingSource,
				Status:               it.Status,
				Genres:         it.GenresSlice(),
				Tags:           tagNames,
				Providers:      it.ProvidersMap(),
				RequesterID:    strings.TrimSpace(it.AddedByDiscordID),
				RequesterHint:  strings.TrimSpace(it.AddedByUsername),
				RequestedAt:    createdPtr,
			})
		}
		return out, nil
	}

	return nil, fmt.Errorf("no watchlist entries found in JSON (expected a 'watchlist' or 'items' array)")
}

func sanitizeImportedScore(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 10 {
		return 0
	}
	return v
}

func (h *Handler) resolveImportedUser(guildID string, discordID string, hint string, dbUsers map[string]string, discordLookupCache map[string]string, liveLookups *int) (string, string, bool) {
	id := strings.TrimSpace(discordID)
	if id != "" {
		// 1. Check guild users table
		if name, ok := dbUsers[id]; ok {
			if name == "" && hint != "" {
				name = hint
			}
			if name != "" {
				return id, name, true
			}
			return id, id, true
		}

		// 2. Check live Discord membership in this guild (capped to avoid REST rate-limit exhaustion)
		if cached, checked := discordLookupCache[id]; checked {
			if cached != "" {
				return id, cached, true
			}
		} else if h.Session != nil && (liveLookups == nil || *liveLookups < maxImportDiscordMemberHits) {
			if liveLookups != nil {
				*liveLookups++
			}
			member, err := h.Session.GuildMember(guildID, id)
			if err == nil && member != nil && member.User != nil {
				name := strings.TrimSpace(member.Nick)
				if name == "" {
					name = common.GetUsernameFromUser(member.User)
				}
				discordLookupCache[id] = name
				if name != "" {
					return id, name, true
				}
			} else {
				discordLookupCache[id] = ""
			}
		}
	}

	// Not found in this server — mark clearly so admin can edit & assign manually
	if strings.TrimSpace(hint) != "" {
		return "", fmt.Sprintf("User not found (%s)", strings.TrimSpace(hint)), false
	}
	return "", "User not found", false
}

func (h *Handler) HandleImportWatchlist(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "Import file is too large (max 5 MB) or unreadable")
		return
	}

	trimmedBody := bytes.TrimSpace(rawBody)
	var reqWrapper struct {
		ListID  uint            `json:"listId"`
		Payload json.RawMessage `json:"payload"`
	}
	importRaw := trimmedBody
	if len(trimmedBody) > 0 && trimmedBody[0] == '{' {
		if err := json.Unmarshal(trimmedBody, &reqWrapper); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
		if len(reqWrapper.Payload) > 0 && string(reqWrapper.Payload) != "null" {
			importRaw = reqWrapper.Payload
		}
	}

	entries, err := ParseWatchlistImportJSON(importRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(entries) > maxImportEntries {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Import contains %d entries (maximum %d per import)", len(entries), maxImportEntries))
		return
	}

	var list *models.WatchlistList
	if reqWrapper.ListID > 0 {
		var l models.WatchlistList
		if err := h.DB.Where("id = ? AND guild_id = ? AND is_personal = ?", reqWrapper.ListID, guildID, false).First(&l).Error; err != nil {
			writeError(w, http.StatusNotFound, "Target watchlist not found")
			return
		}
		list = &l
	} else {
		list, err = watchlistService.GetOrCreateDefaultServerList(h.DB, guildID, gCtx.Guild.WatchlistChannelID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	// Preload guild users for fast lookup
	dbUsers := make(map[string]string)
	var users []models.User
	h.DB.Where("guild_id = ?", guildID).Find(&users)
	for _, u := range users {
		name := ""
		if u.Username != nil {
			name = strings.TrimSpace(*u.Username)
		}
		dbUsers[u.DiscordID] = name
	}
	if gCtx.Session != nil && gCtx.Session.UserID != "" {
		if _, exists := dbUsers[gCtx.Session.UserID]; !exists {
			dbUsers[gCtx.Session.UserID] = gCtx.Session.DisplayName
		}
	}

	// Preload existing items in target list to avoid duplicates (scoped by mediaType & releaseYear)
	var existing []models.WatchlistItem
	h.DB.Where("list_id = ?", list.ID).Find(&existing)
	existingByExt := make(map[string]*models.WatchlistItem)
	existingByIMDb := make(map[string]*models.WatchlistItem)
	existingByTitle := make(map[string]*models.WatchlistItem)
	for idx := range existing {
		ex := &existing[idx]
		if ex.ExternalSource != "" && ex.ExternalID != "" {
			existingByExt[strings.ToLower(fmt.Sprintf("%s:%s:%s", ex.MediaType, ex.ExternalSource, ex.ExternalID))] = ex
		}
		if ex.IMDbID != "" {
			existingByIMDb[strings.ToLower(ex.IMDbID)] = ex
		}
		existingByTitle[strings.ToLower(fmt.Sprintf("%s:%d:%s", ex.MediaType, ex.ReleaseYear, strings.TrimSpace(ex.Title)))] = ex
	}

	discordLookupCache := make(map[string]string)
	liveLookups := 0
	importedCount := 0
	skippedCount := 0
	unresolvedUsers := 0

	for _, entry := range entries {
		extKey := strings.ToLower(fmt.Sprintf("%s:%s:%s", entry.MediaType, entry.ExternalSource, entry.ExternalID))
		imdbKey := strings.ToLower(entry.IMDbID)
		titleKey := strings.ToLower(fmt.Sprintf("%s:%d:%s", entry.MediaType, entry.ReleaseYear, strings.TrimSpace(entry.Title)))

		var matched *models.WatchlistItem
		if entry.ExternalSource != "" && entry.ExternalID != "" {
			matched = existingByExt[extKey]
		}
		if matched == nil && imdbKey != "" {
			matched = existingByIMDb[imdbKey]
		}
		if matched == nil {
			matched = existingByTitle[titleKey]
		}
		if matched != nil {
			if entry.ExternalRatingSource != "" && !strings.EqualFold(matched.ExternalRatingSource, entry.ExternalRatingSource) {
				matched.ExternalRatingSource = entry.ExternalRatingSource
				if entry.ExternalRating > 0 {
					matched.ExternalRating = entry.ExternalRating
				}
				_ = h.DB.Model(matched).Updates(map[string]interface{}{
					"external_rating_source": matched.ExternalRatingSource,
					"external_rating":        matched.ExternalRating,
				}).Error
			}
			skippedCount++
			continue
		}

		addedByID, addedByName, found := h.resolveImportedUser(guildID, entry.RequesterID, entry.RequesterHint, dbUsers, discordLookupCache, &liveLookups)
		if !found {
			unresolvedUsers++
		}

		genresJSON := "[]"
		if len(entry.Genres) > 0 {
			if b, jErr := json.Marshal(entry.Genres); jErr == nil {
				genresJSON = string(b)
			}
		}
		providersJSON := "{}"
		if len(entry.Providers) > 0 {
			if b, jErr := json.Marshal(entry.Providers); jErr == nil {
				providersJSON = string(b)
			}
		}

		mediaType := entry.MediaType
		if mediaType == "" {
			mediaType = models.MediaTypeMovie
		}
		status := entry.Status
		if status == "" {
			status = models.WatchlistStatusUnwatched
		}

		now := time.Now()
		item := models.WatchlistItem{
			ListID:            list.ID,
			GuildID:           guildID,
			MediaType:         mediaType,
			ExternalSource:    entry.ExternalSource,
			ExternalID:        entry.ExternalID,
			IMDbID:            entry.IMDbID,
			Title:             entry.Title,
			ReleaseYear:       entry.ReleaseYear,
			Overview:          entry.Overview,
			PosterURL:         entry.PosterURL,
			TrailerURL:        entry.TrailerURL,
			RuntimeMinutes:       entry.RuntimeMinutes,
			ExternalRating:       entry.ExternalRating,
			ExternalRatingSource: entry.ExternalRatingSource,
			GenresJSON:           genresJSON,
			ProvidersJSON:     providersJSON,
			Status:            status,
			AddedByDiscordID:  addedByID,
			AddedByUsername:   addedByName,
			MetadataUpdatedAt: &now,
		}
		if entry.RequestedAt != nil {
			item.CreatedAt = *entry.RequestedAt
		}
		if status == models.WatchlistStatusWatched {
			watchedAt := now
			item.WatchedAt = &watchedAt
		}

		if err := h.DB.Create(&item).Error; err != nil {
			skippedCount++
			continue
		}
		if len(entry.Tags) > 0 {
			_ = watchlistService.SetItemTags(h.DB, guildID, &item, entry.Tags)
		}

		savedCopy := item
		existingByExt[extKey] = &savedCopy
		if imdbKey != "" {
			existingByIMDb[imdbKey] = &savedCopy
		}
		existingByTitle[titleKey] = &savedCopy
		importedCount++
	}

	watchlistService.LogActivity(h.DB, guildID, &list.ID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryConsole, "import_watchlist", list.Name,
		fmt.Sprintf("Imported %d title(s) (%d skipped, %d unresolved users)", importedCount, skippedCount, unresolvedUsers))

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"listId":          list.ID,
		"listName":        list.Name,
		"imported":        importedCount,
		"skipped":         skippedCount,
		"unresolvedUsers": unresolvedUsers,
	})
}
