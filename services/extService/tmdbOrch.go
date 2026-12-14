package extService

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTMDBBaseURL   = "https://api.themoviedb.org/3"
	tmdbPosterBaseURL    = "https://image.tmdb.org/t/p/w500"
	tmdbSearchCacheTTL   = 60 * time.Second
	tmdbMaxSearchResults = 15
)

type tmdbCacheEntry struct {
	results   []MediaSearchResult
	expiresAt time.Time
}

type TMDBClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client

	cacheMu sync.RWMutex
	cache   map[string]tmdbCacheEntry
}

var (
	defaultTMDBOnce   sync.Once
	defaultTMDBClient *TMDBClient
)

func DefaultTMDBClient() *TMDBClient {
	defaultTMDBOnce.Do(func() {
		defaultTMDBClient = NewTMDBClient("", defaultTMDBBaseURL, nil)
	})
	return defaultTMDBClient
}

func NewTMDBClient(apiKey string, baseURL string, httpClient *http.Client) *TMDBClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultTMDBBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &TMDBClient{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     strings.TrimSpace(apiKey),
		HTTPClient: httpClient,
		cache:      make(map[string]tmdbCacheEntry),
	}
}

func (c *TMDBClient) SourceName() string {
	return MediaSourceTMDB
}

func (c *TMDBClient) Supports(mediaType string) bool {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case models.MediaTypeMovie, models.MediaTypeTV:
		return true
	default:
		return false
	}
}

func (c *TMDBClient) apiKey() (string, error) {
	key := strings.TrimSpace(c.APIKey)
	if key == "" {
		for _, envName := range []string{"TMDB_READ_API_KEY", "TMDB_READ_API_Key", "TMDB_API_KEY"} {
			if val := strings.TrimSpace(os.Getenv(envName)); val != "" {
				key = val
				break
			}
		}
	}
	if key == "" {
		return "", errors.New("TMDB_READ_API_KEY / TMDB_API_KEY is not set in environment variables")
	}
	return key, nil
}

func (c *TMDBClient) doGet(endpoint string, params url.Values, out interface{}) error {
	key, err := c.apiKey()
	if err != nil {
		return err
	}

	if params == nil {
		params = url.Values{}
	}

	// Support both TMDB v4 Read Access Token (JWT/Bearer) and legacy 32-char v3 API key.
	useBearer := strings.Contains(key, ".") || len(key) > 40
	if !useBearer {
		params.Set("api_key", key)
	}

	fullURL := fmt.Sprintf("%s%s", c.BaseURL, endpoint)
	if encoded := params.Encode(); encoded != "" {
		fullURL += "?" + encoded
	}

	req, err := http.NewRequest(http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if useBearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("TMDB request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("TMDB returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("failed to decode TMDB response: %w", err)
	}
	return nil
}

func normalizeAllowedTypes(allowedTypes []string) map[string]bool {
	allowed := make(map[string]bool)
	if len(allowedTypes) == 0 {
		allowed[models.MediaTypeMovie] = true
		allowed[models.MediaTypeTV] = true
		return allowed
	}
	for _, t := range allowedTypes {
		clean := strings.ToLower(strings.TrimSpace(t))
		if clean == models.MediaTypeMovie || clean == models.MediaTypeTV {
			allowed[clean] = true
		}
	}
	return allowed
}

func normalizeTMDBLanguage(language string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(language, "_", "-"))
	if trimmed == "" {
		return "en-US"
	}
	return trimmed
}

func searchCacheKey(query string, allowed map[string]bool, language string) string {
	types := make([]string, 0, len(allowed))
	for k := range allowed {
		types = append(types, k)
	}
	sort.Strings(types)
	return strings.ToLower(strings.TrimSpace(query)) + "|" + strings.Join(types, ",") + "|" + strings.ToLower(normalizeTMDBLanguage(language))
}

func (c *TMDBClient) Search(query string, allowedTypes []string) ([]MediaSearchResult, error) {
	return c.SearchWithLanguage(query, allowedTypes, "en-US")
}

func (c *TMDBClient) SearchWithLanguage(query string, allowedTypes []string, language string) ([]MediaSearchResult, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return []MediaSearchResult{}, nil
	}

	allowed := normalizeAllowedTypes(allowedTypes)
	if len(allowed) == 0 {
		return []MediaSearchResult{}, nil
	}

	lang := normalizeTMDBLanguage(language)
	cacheKey := searchCacheKey(trimmed, allowed, lang)
	c.cacheMu.RLock()
	if entry, ok := c.cache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		c.cacheMu.RUnlock()
		return entry.results, nil
	}
	c.cacheMu.RUnlock()

	ref := ParseMediaRef(trimmed)
	var results []MediaSearchResult
	var err error

	switch ref.Kind {
	case "imdb":
		results, err = c.findByIMDbIDWithLanguage(ref.IMDbID, allowedTypes, lang)
	case "tmdb_url", "token":
		if ref.Source == MediaSourceTMDB && allowed[ref.MediaType] {
			details, dErr := c.GetDetailsWithLanguage(ref.MediaType, ref.ExternalID, "US", lang)
			if dErr != nil {
				return nil, dErr
			}
			results = []MediaSearchResult{details.MediaSearchResult}
		}
	default:
		params := url.Values{}
		params.Set("query", trimmed)
		params.Set("include_adult", "false")
		params.Set("language", lang)
		params.Set("page", "1")

		var resp external.TMDBSearchResponse
		if err = c.doGet("/search/multi", params, &resp); err != nil {
			return nil, err
		}

		for _, item := range resp.Results {
			if !allowed[item.MediaType] {
				continue
			}
			results = append(results, tmdbSearchItemToResult(item, item.MediaType))
			if len(results) >= tmdbMaxSearchResults {
				break
			}
		}
	}

	if err != nil {
		return nil, err
	}

	c.cacheMu.Lock()
	c.cache[cacheKey] = tmdbCacheEntry{
		results:   results,
		expiresAt: time.Now().Add(tmdbSearchCacheTTL),
	}
	c.cacheMu.Unlock()

	return results, nil
}

func (c *TMDBClient) FindByIMDbID(imdbID string, allowedTypes []string) ([]MediaSearchResult, error) {
	return c.findByIMDbIDWithLanguage(imdbID, allowedTypes, "en-US")
}

func (c *TMDBClient) findByIMDbIDWithLanguage(imdbID string, allowedTypes []string, language string) ([]MediaSearchResult, error) {
	cleanID := strings.ToLower(strings.TrimSpace(imdbID))
	if cleanID == "" {
		return nil, errors.New("empty IMDb ID")
	}

	allowed := normalizeAllowedTypes(allowedTypes)
	params := url.Values{}
	params.Set("external_source", "imdb_id")
	params.Set("language", normalizeTMDBLanguage(language))

	var resp external.TMDBFindResponse
	if err := c.doGet("/find/"+url.PathEscape(cleanID), params, &resp); err != nil {
		return nil, err
	}

	var results []MediaSearchResult
	if allowed[models.MediaTypeMovie] {
		for _, m := range resp.MovieResults {
			results = append(results, tmdbSearchItemToResult(m, models.MediaTypeMovie))
		}
	}
	if allowed[models.MediaTypeTV] {
		for _, tv := range resp.TVResults {
			results = append(results, tmdbSearchItemToResult(tv, models.MediaTypeTV))
		}
	}
	return results, nil
}

func (c *TMDBClient) GetDetails(mediaType string, externalID string, region string) (*MediaDetails, error) {
	return c.GetDetailsWithLanguage(mediaType, externalID, region, "en-US")
}

func (c *TMDBClient) GetDetailsWithLanguage(mediaType string, externalID string, region string, language string) (*MediaDetails, error) {
	cleanType := strings.ToLower(strings.TrimSpace(mediaType))
	cleanID := strings.TrimSpace(externalID)
	if cleanID == "" {
		return nil, errors.New("missing external ID")
	}
	region = strings.ToUpper(strings.TrimSpace(region))
	if region == "" {
		region = "US"
	}

	lang := normalizeTMDBLanguage(language)
	shortLang := strings.ToLower(strings.SplitN(lang, "-", 2)[0])
	if shortLang == "" {
		shortLang = "en"
	}
	videoLangs := shortLang + ",en,null"
	if shortLang == "en" {
		videoLangs = "en,null"
	}

	params := url.Values{}
	params.Set("append_to_response", "videos,external_ids,watch/providers")
	params.Set("language", lang)
	params.Set("include_video_language", videoLangs)

	switch cleanType {
	case models.MediaTypeMovie:
		var m external.TMDBMovieDetails
		if err := c.doGet("/movie/"+url.PathEscape(cleanID), params, &m); err != nil {
			return nil, err
		}
		imdbID := m.IMDbID
		if imdbID == "" {
			imdbID = m.ExternalIDs.IMDbID
		}
		return &MediaDetails{
			MediaSearchResult: MediaSearchResult{
				Source:      MediaSourceTMDB,
				ExternalID:  strconv.Itoa(m.ID),
				MediaType:   models.MediaTypeMovie,
				Title:       m.Title,
				ReleaseYear: parseYear(m.ReleaseDate),
			},
			IMDbID:         imdbID,
			Overview:       strings.TrimSpace(m.Overview),
			PosterURL:      buildPosterURL(m.PosterPath),
			TrailerURL:     pickTrailerURL(m.Videos.Results),
			RuntimeMinutes: m.Runtime,
			ExternalRating: m.VoteAverage,
			Genres:         extractGenres(m.Genres),
			Providers:      extractRegionProviders(m.WatchProviders, region),
		}, nil

	case models.MediaTypeTV:
		var tv external.TMDBTVDetails
		if err := c.doGet("/tv/"+url.PathEscape(cleanID), params, &tv); err != nil {
			return nil, err
		}
		runtime := 0
		if len(tv.EpisodeRunTime) > 0 {
			runtime = tv.EpisodeRunTime[0]
		}
		return &MediaDetails{
			MediaSearchResult: MediaSearchResult{
				Source:      MediaSourceTMDB,
				ExternalID:  strconv.Itoa(tv.ID),
				MediaType:   models.MediaTypeTV,
				Title:       tv.Name,
				ReleaseYear: parseYear(tv.FirstAirDate),
			},
			IMDbID:         tv.ExternalIDs.IMDbID,
			Overview:       strings.TrimSpace(tv.Overview),
			PosterURL:      buildPosterURL(tv.PosterPath),
			TrailerURL:     pickTrailerURL(tv.Videos.Results),
			RuntimeMinutes: runtime,
			ExternalRating: tv.VoteAverage,
			Genres:         extractGenres(tv.Genres),
			Providers:      extractRegionProviders(tv.WatchProviders, region),
			Metadata: map[string]interface{}{
				"numberOfSeasons":  tv.NumberOfSeasons,
				"numberOfEpisodes": tv.NumberOfEpisodes,
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported TMDB media type: %s", mediaType)
	}
}

type TMDBEpisodeDTO struct {
	SeasonNumber   int     `json:"seasonNumber"`
	EpisodeNumber  int     `json:"episodeNumber"`
	Title          string  `json:"title"`
	Overview       string  `json:"overview"`
	StillURL       string  `json:"stillUrl"`
	AirDate        string  `json:"airDate"`
	RuntimeMinutes int     `json:"runtimeMinutes"`
	ExternalRating float64 `json:"externalRating"`
}

type TMDBSeasonDetails struct {
	SeasonNumber int              `json:"seasonNumber"`
	Name         string           `json:"name"`
	Episodes     []TMDBEpisodeDTO `json:"episodes"`
}

func (c *TMDBClient) GetTVSeasonDetails(tmdbID string, seasonNumber int, language string) (*TMDBSeasonDetails, error) {
	cleanID := strings.TrimSpace(tmdbID)
	if cleanID == "" {
		return nil, errors.New("tmdb tv id is required")
	}
	if seasonNumber < 0 {
		seasonNumber = 1
	}
	lang := normalizeTMDBLanguage(language)
	params := url.Values{}
	params.Set("language", lang)

	var resp external.TMDBSeasonResponse
	endpoint := fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(cleanID), seasonNumber)
	if err := c.doGet(endpoint, params, &resp); err != nil {
		return nil, err
	}

	eps := make([]TMDBEpisodeDTO, 0, len(resp.Episodes))
	for _, ep := range resp.Episodes {
		eps = append(eps, TMDBEpisodeDTO{
			SeasonNumber:   ep.SeasonNumber,
			EpisodeNumber:  ep.EpisodeNumber,
			Title:          strings.TrimSpace(ep.Name),
			Overview:       strings.TrimSpace(ep.Overview),
			StillURL:       buildPosterURL(ep.StillPath),
			AirDate:        strings.TrimSpace(ep.AirDate),
			RuntimeMinutes: ep.Runtime,
			ExternalRating: ep.VoteAverage,
		})
	}
	return &TMDBSeasonDetails{
		SeasonNumber: resp.SeasonNumber,
		Name:         resp.Name,
		Episodes:     eps,
	}, nil
}

func tmdbSearchItemToResult(item external.TMDBSearchResult, mediaType string) MediaSearchResult {
	title := item.Title
	dateStr := item.ReleaseDate
	if mediaType == models.MediaTypeTV {
		if item.Name != "" {
			title = item.Name
		}
		if item.FirstAirDate != "" {
			dateStr = item.FirstAirDate
		}
	}
	return MediaSearchResult{
		Source:      MediaSourceTMDB,
		ExternalID:  strconv.Itoa(item.ID),
		MediaType:   mediaType,
		Title:       title,
		ReleaseYear: parseYear(dateStr),
	}
}

func parseYear(dateStr string) int {
	trimmed := strings.TrimSpace(dateStr)
	if len(trimmed) < 4 {
		return 0
	}
	y, err := strconv.Atoi(trimmed[:4])
	if err != nil {
		return 0
	}
	return y
}

func buildPosterURL(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	return tmdbPosterBaseURL + trimmed
}

func pickTrailerURL(videos []external.TMDBVideo) string {
	var fallbackKey string
	for _, v := range videos {
		if !strings.EqualFold(v.Site, "YouTube") || strings.TrimSpace(v.Key) == "" {
			continue
		}
		if strings.EqualFold(v.Type, "Trailer") && v.Official {
			return "https://www.youtube.com/watch?v=" + v.Key
		}
		if strings.EqualFold(v.Type, "Trailer") && fallbackKey == "" {
			fallbackKey = v.Key
		}
	}
	if fallbackKey != "" {
		return "https://www.youtube.com/watch?v=" + fallbackKey
	}
	for _, v := range videos {
		if strings.EqualFold(v.Site, "YouTube") && strings.EqualFold(v.Type, "Teaser") && strings.TrimSpace(v.Key) != "" {
			return "https://www.youtube.com/watch?v=" + v.Key
		}
	}
	return ""
}

func extractGenres(genres []external.TMDBGenre) []string {
	out := make([]string, 0, len(genres))
	for _, g := range genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func extractRegionProviders(resp external.TMDBWatchProvidersResponse, region string) map[string][]string {
	out := make(map[string][]string)
	if resp.Results == nil {
		return out
	}
	reg, ok := resp.Results[region]
	if !ok {
		return out
	}
	if names := extractProviderNames(reg.Flatrate); len(names) > 0 {
		out["flatrate"] = names
	}
	if names := extractProviderNames(reg.Free); len(names) > 0 {
		out["free"] = names
	}
	if names := extractProviderNames(reg.Ads); len(names) > 0 {
		out["ads"] = names
	}
	if names := extractProviderNames(reg.Rent); len(names) > 0 {
		out["rent"] = names
	}
	if names := extractProviderNames(reg.Buy); len(names) > 0 {
		out["buy"] = names
	}
	return out
}

func extractProviderNames(list []external.TMDBProvider) []string {
	seen := make(map[string]bool)
	var out []string
	for _, p := range list {
		name := strings.TrimSpace(p.ProviderName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
