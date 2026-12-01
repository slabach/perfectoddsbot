package extService

import (
	"fmt"
	"perfectOddsBot/models"
	"regexp"
	"strings"
)

const (
	MediaSourceTMDB = "tmdb"
)

type MediaSearchResult struct {
	Source      string
	ExternalID  string
	MediaType   string
	Title       string
	ReleaseYear int
}

type MediaDetails struct {
	MediaSearchResult
	IMDbID         string
	Overview       string
	PosterURL      string
	TrailerURL     string
	RuntimeMinutes int
	ExternalRating float64
	Genres         []string
	Providers      map[string][]string
}

// MediaProvider abstracts external media databases (TMDB today, IGDB/RAWG for Video Games later).
type MediaProvider interface {
	SourceName() string
	Supports(mediaType string) bool
	Search(query string, allowedTypes []string) ([]MediaSearchResult, error)
	GetDetails(mediaType string, externalID string, region string) (*MediaDetails, error)
}

type ParsedMediaRef struct {
	Kind       string // "token", "tmdb_url", "imdb", "query"
	Source     string
	MediaType  string
	ExternalID string
	IMDbID     string
	RawQuery   string
}

var (
	reMediaToken = regexp.MustCompile(`^(tmdb|igdb|rawg):(movie|tv|game):([A-Za-z0-9_-]+)$`)
	reTMDBURL    = regexp.MustCompile(`(?i)themoviedb\.org/(movie|tv)/(\d+)`)
	reIMDbURL    = regexp.MustCompile(`(?i)imdb\.com/title/(tt\d{5,12})`)
	reIMDbID     = regexp.MustCompile(`(?i)^(tt\d{5,12})$`)
)

// ParseMediaRef inspects user input for an autocomplete token, TMDB URL, IMDb URL/ID, or plain text query.
func ParseMediaRef(input string) ParsedMediaRef {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ParsedMediaRef{Kind: "query", RawQuery: ""}
	}

	if m := reMediaToken.FindStringSubmatch(trimmed); len(m) == 4 {
		return ParsedMediaRef{
			Kind:       "token",
			Source:     strings.ToLower(m[1]),
			MediaType:  strings.ToLower(m[2]),
			ExternalID: m[3],
			RawQuery:   trimmed,
		}
	}

	if m := reTMDBURL.FindStringSubmatch(trimmed); len(m) == 3 {
		return ParsedMediaRef{
			Kind:       "tmdb_url",
			Source:     MediaSourceTMDB,
			MediaType:  strings.ToLower(m[1]),
			ExternalID: m[2],
			RawQuery:   trimmed,
		}
	}

	if m := reIMDbURL.FindStringSubmatch(trimmed); len(m) == 2 {
		return ParsedMediaRef{
			Kind:     "imdb",
			Source:   MediaSourceTMDB,
			IMDbID:   strings.ToLower(m[1]),
			RawQuery: trimmed,
		}
	}

	if m := reIMDbID.FindStringSubmatch(trimmed); len(m) == 2 {
		return ParsedMediaRef{
			Kind:     "imdb",
			Source:   MediaSourceTMDB,
			IMDbID:   strings.ToLower(m[1]),
			RawQuery: trimmed,
		}
	}

	return ParsedMediaRef{
		Kind:     "query",
		RawQuery: trimmed,
	}
}

func FormatAutocompleteValue(r MediaSearchResult) string {
	return fmt.Sprintf("%s:%s:%s", r.Source, r.MediaType, r.ExternalID)
}

func FormatMediaTypeLabel(mediaType string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case models.MediaTypeMovie:
		return "Movie"
	case models.MediaTypeTV:
		return "TV Show"
	case models.MediaTypeGame:
		return "Game"
	default:
		if mediaType == "" {
			return "Title"
		}
		return strings.ToUpper(mediaType[:1]) + mediaType[1:]
	}
}

func FormatSearchChoiceName(r MediaSearchResult) string {
	label := FormatMediaTypeLabel(r.MediaType)
	var name string
	if r.ReleaseYear > 0 {
		name = fmt.Sprintf("%s (%d) [%s]", r.Title, r.ReleaseYear, label)
	} else {
		name = fmt.Sprintf("%s [%s]", r.Title, label)
	}
	// Discord autocomplete choice names are limited to 100 characters.
	if len(name) > 100 {
		return name[:97] + "..."
	}
	return name
}
