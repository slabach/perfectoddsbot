package extService

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"perfectOddsBot/models"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	defaultOpenLibraryBaseURL = "https://openlibrary.org"
	defaultGoogleBooksBaseURL = "https://www.googleapis.com/books/v1"
	openLibraryCoverBaseURL   = "https://covers.openlibrary.org"
	bookSearchCacheTTL        = 60 * time.Second
	bookSearchCacheMaxEntries = 200
	bookRequestTimeout        = 8 * time.Second
)

var (
	reISBN       = regexp.MustCompile(`^[0-9]{9}[0-9Xx]$|^97[89][0-9]{10}$`)
	reBookItemID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type BookProvider struct {
	OpenLibraryBaseURL string
	GoogleBooksBaseURL string
	HTTPClient         *http.Client

	cacheMu sync.RWMutex
	cache   map[string]tmdbCacheEntry
}

var (
	defaultBookOnce     sync.Once
	defaultBookProvider *BookProvider
)

func DefaultBookProvider() *BookProvider {
	defaultBookOnce.Do(func() {
		defaultBookProvider = NewBookProvider("", "", nil)
	})
	return defaultBookProvider
}

func NewBookProvider(olBaseURL, gbBaseURL string, httpClient *http.Client) *BookProvider {
	if strings.TrimSpace(olBaseURL) == "" {
		olBaseURL = defaultOpenLibraryBaseURL
	}
	if strings.TrimSpace(gbBaseURL) == "" {
		gbBaseURL = defaultGoogleBooksBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &BookProvider{
		OpenLibraryBaseURL: strings.TrimRight(olBaseURL, "/"),
		GoogleBooksBaseURL: strings.TrimRight(gbBaseURL, "/"),
		HTTPClient:         httpClient,
		cache:              make(map[string]tmdbCacheEntry),
	}
}

func (b *BookProvider) SourceName() string {
	return MediaSourceOpenLibrary
}

func (b *BookProvider) Supports(mediaType string) bool {
	return strings.EqualFold(strings.TrimSpace(mediaType), models.MediaTypeBook)
}

func (b *BookProvider) getJSON(ctx context.Context, targetURL string, out interface{}) error {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), bookRequestTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "PerfectOddsBot/1.0 (+https://bot.perfectfall.com)")

	resp, err := b.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		return fmt.Errorf("book API %d: %s", resp.StatusCode, msg)
	}
	return json.Unmarshal(body, out)
}

type olSearchDoc struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	AuthorName       []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	CoverI           int      `json:"cover_i"`
	ISBN             []string `json:"isbn"`
	NumberOfPagesMed int      `json:"number_of_pages_median"`
	Subject          []string `json:"subject"`
	RatingsAverage   float64  `json:"ratings_average"`
}

type olSearchResponse struct {
	Docs []olSearchDoc `json:"docs"`
}

type gbVolumeInfo struct {
	Title         string   `json:"title"`
	Authors       []string `json:"authors"`
	Publisher     string   `json:"publisher"`
	PublishedDate string   `json:"publishedDate"`
	Description   string   `json:"description"`
	PageCount     int      `json:"pageCount"`
	Categories    []string `json:"categories"`
	AverageRating float64  `json:"averageRating"`
	ImageLinks    struct {
		Thumbnail      string `json:"thumbnail"`
		SmallThumbnail string `json:"smallThumbnail"`
	} `json:"imageLinks"`
	IndustryIdentifiers []struct {
		Type       string `json:"type"`
		Identifier string `json:"identifier"`
	} `json:"industryIdentifiers"`
}

type gbVolume struct {
	ID         string       `json:"id"`
	VolumeInfo gbVolumeInfo `json:"volumeInfo"`
}

type gbSearchResponse struct {
	Items []gbVolume `json:"items"`
}

func cleanISBNInput(q string) (string, bool) {
	stripped := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(q), "-", ""), " ", "")
	if reISBN.MatchString(stripped) {
		return stripped, true
	}
	return "", false
}

func (b *BookProvider) Search(query string, allowedTypes []string) ([]MediaSearchResult, error) {
	trimmed := strings.TrimSpace(query)
	if len(trimmed) < 2 {
		return nil, nil
	}
	if len(allowedTypes) > 0 {
		ok := false
		for _, t := range allowedTypes {
			if strings.EqualFold(strings.TrimSpace(t), models.MediaTypeBook) {
				ok = true
				break
			}
		}
		if !ok {
			return nil, nil
		}
	}

	cacheKey := strings.ToLower(trimmed)
	b.cacheMu.RLock()
	if ent, ok := b.cache[cacheKey]; ok && time.Now().Before(ent.expiresAt) {
		b.cacheMu.RUnlock()
		return ent.results, nil
	}
	b.cacheMu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), bookRequestTimeout)
	defer cancel()

	results, err := b.searchOpenLibrary(ctx, trimmed)
	if err != nil || len(results) == 0 {
		if gbRes, gbErr := b.searchGoogleBooks(ctx, trimmed); gbErr == nil && len(gbRes) > 0 {
			results = gbRes
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}

	now := time.Now()
	b.cacheMu.Lock()
	for k, v := range b.cache {
		if !now.Before(v.expiresAt) {
			delete(b.cache, k)
		}
	}
	if len(b.cache) >= bookSearchCacheMaxEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range b.cache {
			if oldestKey == "" || v.expiresAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.expiresAt
			}
		}
		if oldestKey != "" {
			delete(b.cache, oldestKey)
		}
	}
	b.cache[cacheKey] = tmdbCacheEntry{results: results, expiresAt: now.Add(bookSearchCacheTTL)}
	b.cacheMu.Unlock()
	return results, nil
}

func (b *BookProvider) searchOpenLibrary(ctx context.Context, query string) ([]MediaSearchResult, error) {
	params := url.Values{}
	if isbn, isISBN := cleanISBNInput(query); isISBN {
		params.Set("isbn", isbn)
	} else {
		params.Set("q", query)
	}
	params.Set("limit", "10")
	params.Set("fields", "key,title,author_name,first_publish_year")

	var resp olSearchResponse
	if err := b.getJSON(ctx, b.OpenLibraryBaseURL+"/search.json?"+params.Encode(), &resp); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, len(resp.Docs))
	for _, doc := range resp.Docs {
		workID := strings.TrimPrefix(strings.TrimSpace(doc.Key), "/works/")
		if workID == "" || strings.TrimSpace(doc.Title) == "" {
			continue
		}
		title := strings.TrimSpace(doc.Title)
		if len(doc.AuthorName) > 0 && strings.TrimSpace(doc.AuthorName[0]) != "" {
			title = fmt.Sprintf("%s — %s", title, strings.TrimSpace(doc.AuthorName[0]))
		}
		out = append(out, MediaSearchResult{
			Source:      MediaSourceOpenLibrary,
			ExternalID:  "ol_" + workID,
			MediaType:   models.MediaTypeBook,
			Title:       title,
			ReleaseYear: doc.FirstPublishYear,
		})
	}
	return out, nil
}

func (b *BookProvider) searchGoogleBooks(ctx context.Context, query string) ([]MediaSearchResult, error) {
	params := url.Values{}
	if isbn, isISBN := cleanISBNInput(query); isISBN {
		params.Set("q", "isbn:"+isbn)
	} else {
		params.Set("q", query)
	}
	params.Set("maxResults", "10")

	var resp gbSearchResponse
	if err := b.getJSON(ctx, b.GoogleBooksBaseURL+"/volumes?"+params.Encode(), &resp); err != nil {
		return nil, err
	}
	out := make([]MediaSearchResult, 0, len(resp.Items))
	for _, item := range resp.Items {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.VolumeInfo.Title) == "" {
			continue
		}
		title := strings.TrimSpace(item.VolumeInfo.Title)
		if len(item.VolumeInfo.Authors) > 0 && strings.TrimSpace(item.VolumeInfo.Authors[0]) != "" {
			title = fmt.Sprintf("%s — %s", title, strings.TrimSpace(item.VolumeInfo.Authors[0]))
		}
		out = append(out, MediaSearchResult{
			Source:      MediaSourceGoogleBooks,
			ExternalID:  "gb_" + item.ID,
			MediaType:   models.MediaTypeBook,
			Title:       title,
			ReleaseYear: parseYear(item.VolumeInfo.PublishedDate),
		})
	}
	return out, nil
}

func (b *BookProvider) GetDetails(mediaType string, externalID string, _ string) (*MediaDetails, error) {
	cleanID := strings.TrimSpace(externalID)
	if cleanID == "" {
		return nil, fmt.Errorf("book externalID is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), bookRequestTimeout)
	defer cancel()
	if strings.HasPrefix(cleanID, "gb_") {
		return b.getGoogleBookDetails(ctx, strings.TrimPrefix(cleanID, "gb_"))
	}
	workID := strings.TrimPrefix(cleanID, "ol_")
	return b.getOpenLibraryDetails(ctx, workID)
}

func (b *BookProvider) getOpenLibraryDetails(ctx context.Context, workID string) (*MediaDetails, error) {
	if !reBookItemID.MatchString(workID) {
		return nil, fmt.Errorf("invalid Open Library work ID %q", workID)
	}
	type olWorkResp struct {
		Key         string          `json:"key"`
		Title       string          `json:"title"`
		Description json.RawMessage `json:"description"`
		Covers      []int           `json:"covers"`
		Subjects    []string        `json:"subjects"`
	}

	var work olWorkResp
	if err := b.getJSON(ctx, b.OpenLibraryBaseURL+"/works/"+url.PathEscape(workID)+".json", &work); err != nil {
		return nil, err
	}
	if strings.TrimSpace(work.Title) == "" {
		return nil, fmt.Errorf("open library work %q missing title", workID)
	}

	overview := parseOLDescription(work.Description)
	posterURL := ""
	for _, cID := range work.Covers {
		if cID > 0 {
			posterURL = fmt.Sprintf("%s/b/id/%d-L.jpg", openLibraryCoverBaseURL, cID)
			break
		}
	}

	// Enrich with Search endpoint metadata (author, median page count, first publish year, isbn, cover fallback)
	var author string
	var isbn string
	var pageCount int
	var year int
	var rating float64
	searchParams := url.Values{}
	searchParams.Set("q", "key:/works/"+workID)
	searchParams.Set("limit", "1")
	searchParams.Set("fields", "title,author_name,first_publish_year,cover_i,isbn,number_of_pages_median,ratings_average")
	var sr olSearchResponse
	if err := b.getJSON(ctx, b.OpenLibraryBaseURL+"/search.json?"+searchParams.Encode(), &sr); err == nil && len(sr.Docs) > 0 {
		doc := sr.Docs[0]
		if len(doc.AuthorName) > 0 {
			author = strings.TrimSpace(doc.AuthorName[0])
		}
		if len(doc.ISBN) > 0 {
			isbn = strings.TrimSpace(doc.ISBN[0])
		}
		pageCount = doc.NumberOfPagesMed
		year = doc.FirstPublishYear
		rating = doc.RatingsAverage
		if posterURL == "" && doc.CoverI > 0 {
			posterURL = fmt.Sprintf("%s/b/id/%d-L.jpg", openLibraryCoverBaseURL, doc.CoverI)
		} else if posterURL == "" && isbn != "" {
			posterURL = fmt.Sprintf("%s/b/isbn/%s-L.jpg", openLibraryCoverBaseURL, isbn)
		}
	}

	// Optional Google Books enrichment when overview or pageCount is missing
	if overview == "" || pageCount == 0 {
		q := work.Title
		if isbn != "" {
			q = "isbn:" + isbn
		} else if author != "" {
			q = work.Title + " " + author
		}
		if q != "" {
			params := url.Values{}
			params.Set("q", q)
			params.Set("maxResults", "1")
			var gb gbSearchResponse
			if err := b.getJSON(ctx, b.GoogleBooksBaseURL+"/volumes?"+params.Encode(), &gb); err == nil && len(gb.Items) > 0 {
				vi := gb.Items[0].VolumeInfo
				if overview == "" {
					overview = strings.TrimSpace(vi.Description)
				}
				if pageCount == 0 && vi.PageCount > 0 {
					pageCount = vi.PageCount
				}
				if posterURL == "" {
					posterURL = normalizeGoogleBooksCover(vi.ImageLinks.Thumbnail, vi.ImageLinks.SmallThumbnail)
				}
			}
		}
	}

	var genres []string
	for _, s := range work.Subjects {
		clean := strings.TrimSpace(s)
		if clean != "" {
			genres = append(genres, clean)
		}
		if len(genres) >= 4 {
			break
		}
	}

	return &MediaDetails{
		MediaSearchResult: MediaSearchResult{
			Source:      MediaSourceOpenLibrary,
			ExternalID:  "ol_" + workID,
			MediaType:   models.MediaTypeBook,
			Title:       strings.TrimSpace(work.Title),
			ReleaseYear: year,
		},
		Overview:       overview,
		PosterURL:      posterURL,
		ExternalRating: mathRound1(rating * 2), // Open Library uses 1-5 stars; scale to /10 consistency
		Genres:         genres,
		Providers:      map[string][]string{},
		Metadata: map[string]interface{}{
			"author":    author,
			"pageCount": pageCount,
			"isbn":      isbn,
		},
	}, nil
}

func (b *BookProvider) getGoogleBookDetails(ctx context.Context, volumeID string) (*MediaDetails, error) {
	if !reBookItemID.MatchString(volumeID) {
		return nil, fmt.Errorf("invalid Google Books volume ID %q", volumeID)
	}
	var vol gbVolume
	if err := b.getJSON(ctx, b.GoogleBooksBaseURL+"/volumes/"+url.PathEscape(volumeID), &vol); err != nil {
		return nil, err
	}
	vi := vol.VolumeInfo
	if strings.TrimSpace(vi.Title) == "" {
		return nil, fmt.Errorf("google books volume %q missing title", volumeID)
	}
	author := ""
	if len(vi.Authors) > 0 {
		author = strings.TrimSpace(vi.Authors[0])
	}
	isbn := ""
	for _, id := range vi.IndustryIdentifiers {
		if id.Type == "ISBN_13" || (id.Type == "ISBN_10" && isbn == "") {
			isbn = strings.TrimSpace(id.Identifier)
		}
	}
	var genres []string
	for _, c := range vi.Categories {
		if clean := strings.TrimSpace(c); clean != "" {
			genres = append(genres, clean)
		}
		if len(genres) >= 4 {
			break
		}
	}

	return &MediaDetails{
		MediaSearchResult: MediaSearchResult{
			Source:      MediaSourceGoogleBooks,
			ExternalID:  "gb_" + vol.ID,
			MediaType:   models.MediaTypeBook,
			Title:       strings.TrimSpace(vi.Title),
			ReleaseYear: parseYear(vi.PublishedDate),
		},
		Overview:       strings.TrimSpace(vi.Description),
		PosterURL:      normalizeGoogleBooksCover(vi.ImageLinks.Thumbnail, vi.ImageLinks.SmallThumbnail),
		ExternalRating: mathRound1(vi.AverageRating * 2),
		Genres:         genres,
		Providers:      map[string][]string{},
		Metadata: map[string]interface{}{
			"author":    author,
			"pageCount": vi.PageCount,
			"isbn":      isbn,
			"publisher": strings.TrimSpace(vi.Publisher),
		},
	}, nil
}

func parseOLDescription(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.Value)
	}
	return ""
}

func normalizeGoogleBooksCover(thumb, small string) string {
	u := strings.TrimSpace(thumb)
	if u == "" {
		u = strings.TrimSpace(small)
	}
	if strings.HasPrefix(u, "http://") {
		u = "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func mathRound1(v float64) float64 {
	if v <= 0 {
		return 0
	}
	return float64(int(v*10+0.5)) / 10
}
