package extService

import (
	"fmt"
	"perfectOddsBot/models"
	"regexp"
	"strings"
	"sync"
)

const (
	MediaSourceTMDB        = "tmdb"
	MediaSourceOpenLibrary = "openlibrary"
	MediaSourceGoogleBooks = "googlebooks"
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
	Metadata       map[string]interface{}
}

// MediaProvider abstracts external media databases (TMDB today, IGDB/RAWG for Video Games later).
type MediaProvider interface {
	SourceName() string
	Supports(mediaType string) bool
	Search(query string, allowedTypes []string) ([]MediaSearchResult, error)
	GetDetails(mediaType string, externalID string, region string) (*MediaDetails, error)
}

// LocalizedMediaProvider is optionally implemented by providers that support localized
// search and detail lookups (e.g. TMDB language=ja-JP).
type LocalizedMediaProvider interface {
	MediaProvider
	SearchWithLanguage(query string, allowedTypes []string, language string) ([]MediaSearchResult, error)
	GetDetailsWithLanguage(mediaType string, externalID string, region string, language string) (*MediaDetails, error)
}

// SearchMedia searches p with language when supported, falling back to p.Search.
func SearchMedia(p MediaProvider, query string, allowedTypes []string, language string) ([]MediaSearchResult, error) {
	if p == nil {
		return nil, fmt.Errorf("media provider is nil")
	}
	if lp, ok := p.(LocalizedMediaProvider); ok && strings.TrimSpace(language) != "" {
		return lp.SearchWithLanguage(query, allowedTypes, language)
	}
	return p.Search(query, allowedTypes)
}

// GetMediaDetails fetches media details with language when supported, falling back to p.GetDetails.
func GetMediaDetails(p MediaProvider, mediaType string, externalID string, region string, language string) (*MediaDetails, error) {
	if p == nil {
		return nil, fmt.Errorf("media provider is nil")
	}
	if lp, ok := p.(LocalizedMediaProvider); ok && strings.TrimSpace(language) != "" {
		return lp.GetDetailsWithLanguage(mediaType, externalID, region, language)
	}
	return p.GetDetails(mediaType, externalID, region)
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
	reMediaToken = regexp.MustCompile(`^(tmdb|openlibrary|googlebooks|igdb|rawg):(movie|tv|book|game):([A-Za-z0-9_.-]+)$`)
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
	case models.MediaTypeBook:
		return "Book"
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

// CompositeMediaProvider routes movie/tv queries to TMDB and book queries to BookProvider.
type CompositeMediaProvider struct {
	TMDB  *TMDBClient
	Books *BookProvider
}

var (
	defaultCompositeOnce     sync.Once
	defaultCompositeProvider *CompositeMediaProvider
)

func DefaultCompositeProvider() *CompositeMediaProvider {
	defaultCompositeOnce.Do(func() {
		defaultCompositeProvider = &CompositeMediaProvider{
			TMDB:  DefaultTMDBClient(),
			Books: DefaultBookProvider(),
		}
	})
	return defaultCompositeProvider
}

func (c *CompositeMediaProvider) SourceName() string {
	return "composite"
}

func (c *CompositeMediaProvider) Supports(mediaType string) bool {
	return (c.TMDB != nil && c.TMDB.Supports(mediaType)) || (c.Books != nil && c.Books.Supports(mediaType))
}

func (c *CompositeMediaProvider) Search(query string, allowedTypes []string) ([]MediaSearchResult, error) {
	return c.SearchWithLanguage(query, allowedTypes, "")
}

func (c *CompositeMediaProvider) SearchWithLanguage(query string, allowedTypes []string, language string) ([]MediaSearchResult, error) {
	wantTMDB := false
	wantBooks := false
	var tmdbTypes []string
	for _, t := range allowedTypes {
		clean := strings.ToLower(strings.TrimSpace(t))
		switch clean {
		case models.MediaTypeMovie, models.MediaTypeTV:
			wantTMDB = true
			tmdbTypes = append(tmdbTypes, clean)
		case models.MediaTypeBook:
			wantBooks = true
		}
	}
	if len(allowedTypes) == 0 {
		wantTMDB = true
		tmdbTypes = []string{models.MediaTypeMovie, models.MediaTypeTV}
	}

	var combined []MediaSearchResult
	var firstErr error
	if wantTMDB && c.TMDB != nil {
		res, err := c.TMDB.SearchWithLanguage(query, tmdbTypes, language)
		if err != nil {
			firstErr = err
		} else {
			combined = append(combined, res...)
		}
	}
	if wantBooks && c.Books != nil {
		res, err := c.Books.Search(query, []string{models.MediaTypeBook})
		if err != nil && firstErr == nil {
			firstErr = err
		} else if err == nil {
			combined = append(combined, res...)
		}
	}
	if len(combined) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return combined, nil
}

func (c *CompositeMediaProvider) GetDetails(mediaType string, externalID string, region string) (*MediaDetails, error) {
	return c.GetDetailsWithLanguage(mediaType, externalID, region, "")
}

func (c *CompositeMediaProvider) GetDetailsWithLanguage(mediaType string, externalID string, region string, language string) (*MediaDetails, error) {
	clean := strings.ToLower(strings.TrimSpace(mediaType))
	if clean == models.MediaTypeBook && c.Books != nil {
		return c.Books.GetDetails(clean, externalID, region)
	}
	if c.TMDB != nil && c.TMDB.Supports(clean) {
		return c.TMDB.GetDetailsWithLanguage(clean, externalID, region, language)
	}
	return nil, fmt.Errorf("unsupported media type: %s", mediaType)
}
