package models

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	MediaTypeMovie = "movie"
	MediaTypeTV    = "tv"
	MediaTypeBook  = "book"
	MediaTypeGame  = "game"

	MilestoneKindEpisode           = "episode"
	MilestoneKindReadingCheckpoint = "reading_checkpoint"

	WatchlistStatusUnwatched = "unwatched"
	WatchlistStatusWatching  = "watching"
	WatchlistStatusWatched   = "watched"

	ScheduleTypeNone    = "none"
	ScheduleTypeMonthly = "monthly"
	ScheduleTypeWeekly  = "weekly"

	ActivityCategoryWatchlist = "watchlist"
	ActivityCategoryPoll      = "poll"
	ActivityCategorySpin      = "spin"
	ActivityCategoryRating    = "rating"
	ActivityCategoryBet       = "bet"
	ActivityCategoryConsole   = "console"
	ActivityCategoryCard      = "card"
)

type WatchlistList struct {
	gorm.Model
	ID                uint       `gorm:"primaryKey"`
	GuildID           string     `gorm:"index;size:64"`
	OwnerDiscordID    string     `gorm:"index;size:64"`
	IsPersonal        bool       `gorm:"default:false;index"`
	IsDefault         bool       `gorm:"default:false"`
	Name              string     `gorm:"size:128;not null"`
	Slug              string     `gorm:"index;size:128;not null"`
	AllowedMediaTypes string     `gorm:"size:64;default:'movie,tv'"`
	MaxItemsPerUser   int        `gorm:"default:0"`
	BettingEnabled    bool       `gorm:"default:true"`
	ChannelID         string     `gorm:"size:64"`
	ScheduleType      string     `gorm:"size:16;default:'none'"`
	ScheduleDay       int        `gorm:"default:1"`
	ScheduleHour       int        `gorm:"default:12"`
	ScheduleTimezone   string     `gorm:"size:64;default:'America/New_York'"`
	AutoCreateThread   bool       `gorm:"default:false"`
	ThreadSpoiler      bool       `gorm:"default:true"`
	ThreadNameTemplate string     `gorm:"size:128;default:'{list} #{num} -- {title}'"`
	SpinCount          int        `gorm:"default:0"`
	LastSpunAt         *time.Time
	NextSpinAt         *time.Time `gorm:"index"`
	SpinRiggingEnabled bool       `gorm:"default:false"`
	WeightPerTicket    float64    `gorm:"default:1"`
	MaxWeightPerItem   float64    `gorm:"default:5"`
	MaxBoostsPerUser   int        `gorm:"default:3"`
}

func (l *WatchlistList) EffectiveWeightPerTicket() float64 {
	if l == nil || l.WeightPerTicket <= 0 {
		return 1.0
	}
	return l.WeightPerTicket
}

func (l *WatchlistList) EffectiveMaxWeightPerItem() float64 {
	if l == nil || l.MaxWeightPerItem < 1.0 {
		return 5.0
	}
	return l.MaxWeightPerItem
}

func (l *WatchlistList) EffectiveMaxBoostsPerUser() int {
	if l == nil || l.MaxBoostsPerUser <= 0 {
		return 3
	}
	return l.MaxBoostsPerUser
}

func (l *WatchlistList) normalize() {
	if l == nil {
		return
	}
	if strings.TrimSpace(l.AllowedMediaTypes) == "" {
		l.AllowedMediaTypes = MediaTypeMovie + "," + MediaTypeTV
	}
	if strings.TrimSpace(l.ScheduleType) == "" {
		l.ScheduleType = ScheduleTypeNone
	}
	if strings.TrimSpace(l.ScheduleTimezone) == "" {
		l.ScheduleTimezone = "America/New_York"
	}
	if strings.TrimSpace(l.ThreadNameTemplate) == "" {
		l.ThreadNameTemplate = "{list} #{num} -- {title}"
	}
	if l.WeightPerTicket <= 0 {
		l.WeightPerTicket = 1.0
	}
	if l.MaxWeightPerItem < 1.0 {
		l.MaxWeightPerItem = 5.0
	}
	if l.MaxBoostsPerUser <= 0 {
		l.MaxBoostsPerUser = 3
	}
}

func (l *WatchlistList) BeforeCreate(tx *gorm.DB) error {
	l.normalize()
	return nil
}

func (l *WatchlistList) BeforeSave(tx *gorm.DB) error {
	l.normalize()
	return nil
}

func (l *WatchlistList) AllowedTypesSlice() []string {
	if l == nil || strings.TrimSpace(l.AllowedMediaTypes) == "" {
		return []string{MediaTypeMovie, MediaTypeTV}
	}
	parts := strings.Split(l.AllowedMediaTypes, ",")
	var out []string
	for _, p := range parts {
		trimmed := strings.ToLower(strings.TrimSpace(p))
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{MediaTypeMovie, MediaTypeTV}
	}
	return out
}

func (l *WatchlistList) AllowsMediaType(mediaType string) bool {
	target := strings.ToLower(strings.TrimSpace(mediaType))
	for _, allowed := range l.AllowedTypesSlice() {
		if allowed == target {
			return true
		}
	}
	return false
}

type WatchlistItem struct {
	gorm.Model
	ID                uint          `gorm:"primaryKey"`
	ListID            uint          `gorm:"index;not null"`
	List              WatchlistList `gorm:"foreignKey:ListID"`
	GuildID           string        `gorm:"index;size:64"`
	MediaType         string        `gorm:"size:16;not null"`
	ExternalSource    string        `gorm:"size:32;not null"`
	ExternalID        string        `gorm:"index;size:64;not null"`
	IMDbID            string        `gorm:"size:32"`
	Title             string        `gorm:"size:255;not null"`
	ReleaseYear       int
	Overview          string     `gorm:"type:text"`
	PosterURL         string     `gorm:"size:512"`
	TrailerURL        string     `gorm:"size:512"`
	RuntimeMinutes       int
	ExternalRating       float64
	ExternalRatingSource string     `gorm:"size:32;default:'tmdb'"`
	GenresJSON           string     `gorm:"type:json"`
	ProvidersJSON        string     `gorm:"type:json"`
	MetadataJSON         string     `gorm:"type:json"`
	Status               string     `gorm:"size:16;default:'unwatched';index"`
	AddedByDiscordID     string     `gorm:"index;size:64"`
	AddedByUsername      string     `gorm:"size:128"`
	SelectedAt           *time.Time
	WatchedAt            *time.Time
	MetadataUpdatedAt    *time.Time
	ClubScheduleType     string     `gorm:"size:16;default:'none'"`
	ClubScheduleDay      int        `gorm:"default:3"`
	ClubScheduleHour     int        `gorm:"default:19"`
	ClubScheduleTimezone string     `gorm:"size:64;default:'America/New_York'"`
	ClubItemsPerDrop     int        `gorm:"default:1"`
	ClubNextDropAt       *time.Time `gorm:"index"`
	Tags                 []WatchlistTag `gorm:"many2many:watchlist_item_tags;"`
}

func (i *WatchlistItem) normalizeJSONFields() {
	if i == nil {
		return
	}
	if strings.TrimSpace(i.GenresJSON) == "" {
		i.GenresJSON = "[]"
	}
	if strings.TrimSpace(i.ProvidersJSON) == "" {
		i.ProvidersJSON = "{}"
	}
	if strings.TrimSpace(i.MetadataJSON) == "" {
		i.MetadataJSON = "{}"
	}
	if strings.TrimSpace(i.ClubScheduleType) == "" {
		i.ClubScheduleType = ScheduleTypeNone
	}
	if strings.TrimSpace(i.ClubScheduleTimezone) == "" {
		i.ClubScheduleTimezone = "America/New_York"
	}
	if i.ClubItemsPerDrop <= 0 {
		i.ClubItemsPerDrop = 1
	}
	if strings.TrimSpace(i.Status) == "" {
		i.Status = WatchlistStatusUnwatched
	}
	if strings.TrimSpace(i.ExternalRatingSource) == "" {
		if strings.EqualFold(i.ExternalSource, "imdb") {
			i.ExternalRatingSource = "imdb"
		} else {
			i.ExternalRatingSource = "tmdb"
		}
	}
}

func (i *WatchlistItem) ExternalRatingLabel() string {
	if i == nil {
		return "TMDB"
	}
	src := strings.ToLower(strings.TrimSpace(i.ExternalRatingSource))
	if src == "imdb" || strings.Contains(strings.ToLower(i.PosterURL), "media-amazon.com") {
		return "IMDb"
	}
	if src == "" {
		src = strings.ToLower(strings.TrimSpace(i.ExternalSource))
	}
	switch src {
	case "imdb":
		return "IMDb"
	case "openlibrary":
		return "Open Library"
	case "googlebooks":
		return "Google Books"
	case "tmdb", "":
		return "TMDB"
	default:
		return strings.ToUpper(src)
	}
}

func (i *WatchlistItem) BeforeCreate(tx *gorm.DB) error {
	i.normalizeJSONFields()
	return nil
}

func (i *WatchlistItem) BeforeSave(tx *gorm.DB) error {
	i.normalizeJSONFields()
	return nil
}

func (i *WatchlistItem) GenresSlice() []string {
	if i == nil || strings.TrimSpace(i.GenresJSON) == "" {
		return []string{}
	}
	var genres []string
	if err := json.Unmarshal([]byte(i.GenresJSON), &genres); err != nil {
		return []string{}
	}
	return genres
}

func (i *WatchlistItem) MetadataMap() map[string]interface{} {
	if i == nil || strings.TrimSpace(i.MetadataJSON) == "" {
		return map[string]interface{}{}
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(i.MetadataJSON), &m); err != nil || m == nil {
		return map[string]interface{}{}
	}
	return m
}

func (i *WatchlistItem) ProvidersMap() map[string][]string {
	if i == nil || strings.TrimSpace(i.ProvidersJSON) == "" {
		return map[string][]string{}
	}
	var providers map[string][]string
	if err := json.Unmarshal([]byte(i.ProvidersJSON), &providers); err != nil {
		return map[string][]string{}
	}
	return providers
}

type WatchlistTag struct {
	gorm.Model
	ID      uint   `gorm:"primaryKey"`
	GuildID string `gorm:"uniqueIndex:idx_tag_guild_slug;size:64"`
	Name    string `gorm:"size:64;not null"`
	Slug    string `gorm:"uniqueIndex:idx_tag_guild_slug;size:64;not null"`
}

type WatchlistItemTag struct {
	WatchlistItemID uint `gorm:"primaryKey"`
	WatchlistTagID  uint `gorm:"primaryKey"`
}

type WatchlistRating struct {
	gorm.Model
	ID              uint    `gorm:"primaryKey"`
	WatchlistItemID uint    `gorm:"uniqueIndex:idx_rating_item_user;not null"`
	GuildID         string  `gorm:"index;size:64"`
	UserDiscordID   string  `gorm:"uniqueIndex:idx_rating_item_user;size:64;not null"`
	Username        string  `gorm:"size:128"`
	Score           float64 `gorm:"not null"`
	Review          string  `gorm:"type:text"`
}

type WatchlistPoll struct {
	gorm.Model
	ID               uint       `gorm:"primaryKey"`
	ListID           uint       `gorm:"index;not null"`
	GuildID          string     `gorm:"index;size:64;not null"`
	ChannelID        string     `gorm:"size:64"`
	MessageID        string     `gorm:"size:64"`
	Title            string     `gorm:"size:255;not null"`
	CreatedByDiscord string     `gorm:"size:64"`
	IsQuickCheck     bool       `gorm:"default:false"`
	MultiVote        bool       `gorm:"default:false"`
	ExpiresAt        *time.Time `gorm:"index"`
	Closed           bool       `gorm:"default:false;index"`
	WinnerItemID     *uint
	Options          []WatchlistPollOption `gorm:"foreignKey:PollID"`
}

type WatchlistPollOption struct {
	gorm.Model
	ID              uint   `gorm:"primaryKey"`
	PollID          uint   `gorm:"index;not null"`
	WatchlistItemID *uint  `gorm:"index"`
	Label           string `gorm:"size:255;not null"`
}

type WatchlistPollVote struct {
	gorm.Model
	ID            uint   `gorm:"primaryKey"`
	PollID        uint   `gorm:"index;not null"`
	OptionID      uint   `gorm:"index;not null"`
	UserDiscordID string `gorm:"index;size:64;not null"`
}

type WatchlistSpinPool struct {
	gorm.Model
	ID           uint    `gorm:"primaryKey"`
	ListID       uint    `gorm:"index;not null"`
	GuildID      string  `gorm:"index;size:64;not null"`
	ChannelID    string  `gorm:"size:64"`
	MessageID    string  `gorm:"size:64"`
	Locked       bool    `gorm:"default:false"`
	Resolved     bool    `gorm:"default:false;index"`
	WinnerItemID *uint
	TotalPool    float64 `gorm:"default:0"`
	Wagers       []WatchlistSpinWager `gorm:"foreignKey:PoolID"`
}

type WatchlistSpinWager struct {
	gorm.Model
	ID              uint    `gorm:"primaryKey"`
	PoolID          uint    `gorm:"index;not null"`
	UserID          uint    `gorm:"index;not null"`
	DiscordID       string  `gorm:"index;size:64;not null"`
	WatchlistItemID uint    `gorm:"index;not null"`
	Amount          float64 `gorm:"not null"`
	Paid            bool    `gorm:"default:false"`
}

type WatchlistActivity struct {
	gorm.Model
	ID             uint   `gorm:"primaryKey"`
	GuildID        string `gorm:"index;size:64;not null"`
	ListID         *uint  `gorm:"index"`
	ActorDiscordID string `gorm:"index;size:64"`
	ActorName      string `gorm:"size:128"`
	Category       string `gorm:"index;size:32;not null"`
	Action         string `gorm:"size:64;not null"`
	TargetTitle    string `gorm:"size:255"`
	Details        string `gorm:"type:text"`
}

type WatchlistSpinBoost struct {
	gorm.Model
	ID            uint       `gorm:"primaryKey"`
	ListID        uint       `gorm:"index;not null"`
	ItemID        uint       `gorm:"index;not null"`
	GuildID       string     `gorm:"size:64;index;not null"`
	UserDiscordID string     `gorm:"size:64;index;not null"`
	Username      string     `gorm:"size:128"`
	WeightDelta   float64    `gorm:"not null"`
	SpinCycleNum  int        `gorm:"default:0"`
	ConsumedAt    *time.Time `gorm:"index"`
}

type WatchlistMilestone struct {
	gorm.Model
	ID              uint       `gorm:"primaryKey"`
	WatchlistItemID uint       `gorm:"index;not null"`
	GuildID         string     `gorm:"size:64;index;not null"`
	Kind            string     `gorm:"size:24;index;not null"`
	SortOrder       int        `gorm:"index;not null"`
	SeasonNumber    int
	EpisodeNumber   int
	Title           string     `gorm:"size:255;not null"`
	Overview        string     `gorm:"type:text"`
	StillURL        string     `gorm:"size:512"`
	AirDate         string     `gorm:"size:32"`
	RuntimeMinutes  int
	ExternalRating  float64
	PageStart       int
	PageEnd         int
	ChapterRange    string     `gorm:"size:64"`
	DroppedAt       *time.Time `gorm:"index"`
	ThreadID        string     `gorm:"size:64"`
	MessageID       string     `gorm:"size:64"`
}

type WatchlistMilestoneProgress struct {
	gorm.Model
	ID              uint       `gorm:"primaryKey"`
	MilestoneID     uint       `gorm:"uniqueIndex:idx_milestone_user;not null"`
	WatchlistItemID uint       `gorm:"index;not null"`
	GuildID         string     `gorm:"size:64;index;not null"`
	UserDiscordID   string     `gorm:"uniqueIndex:idx_milestone_user;size:64;not null"`
	Username        string     `gorm:"size:128"`
	Completed       bool       `gorm:"default:false"`
	CompletedAt     *time.Time
	Rating          *float64
	Review          string     `gorm:"type:text"`
}

type WatchlistReadingProgress struct {
	gorm.Model
	ID              uint    `gorm:"primaryKey"`
	WatchlistItemID uint    `gorm:"uniqueIndex:idx_reading_item_user;not null"`
	GuildID         string  `gorm:"size:64;index;not null"`
	UserDiscordID   string  `gorm:"uniqueIndex:idx_reading_item_user;size:64;not null"`
	Username        string  `gorm:"size:128"`
	Unit            string  `gorm:"size:16;default:'percent'"`
	CurrentPage     int
	CurrentChapter  int
	ProgressPct     float64
}
