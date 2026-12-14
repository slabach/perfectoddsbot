package extService

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseMediaRef(t *testing.T) {
	tests := []struct {
		input      string
		wantKind   string
		wantSource string
		wantType   string
		wantID     string
		wantIMDb   string
	}{
		{
			input:      "tmdb:movie:27205",
			wantKind:   "token",
			wantSource: "tmdb",
			wantType:   "movie",
			wantID:     "27205",
		},
		{
			input:      "https://www.themoviedb.org/tv/1396-breaking-bad",
			wantKind:   "tmdb_url",
			wantSource: "tmdb",
			wantType:   "tv",
			wantID:     "1396",
		},
		{
			input:      "https://www.imdb.com/title/tt1375666/",
			wantKind:   "imdb",
			wantSource: "tmdb",
			wantIMDb:   "tt1375666",
		},
		{
			input:      "https://m.imdb.com/title/tt0133093/?ref_=nv_sr_srsg_0",
			wantKind:   "imdb",
			wantSource: "tmdb",
			wantIMDb:   "tt0133093",
		},
		{
			input:      "tt0137523",
			wantKind:   "imdb",
			wantSource: "tmdb",
			wantIMDb:   "tt0137523",
		},
		{
			input:    "Inception",
			wantKind: "query",
		},
	}

	for _, tc := range tests {
		got := ParseMediaRef(tc.input)
		if got.Kind != tc.wantKind {
			t.Errorf("ParseMediaRef(%q).Kind = %q, want %q", tc.input, got.Kind, tc.wantKind)
		}
		if got.Source != tc.wantSource {
			t.Errorf("ParseMediaRef(%q).Source = %q, want %q", tc.input, got.Source, tc.wantSource)
		}
		if got.MediaType != tc.wantType {
			t.Errorf("ParseMediaRef(%q).MediaType = %q, want %q", tc.input, got.MediaType, tc.wantType)
		}
		if got.ExternalID != tc.wantID {
			t.Errorf("ParseMediaRef(%q).ExternalID = %q, want %q", tc.input, got.ExternalID, tc.wantID)
		}
		if got.IMDbID != tc.wantIMDb {
			t.Errorf("ParseMediaRef(%q).IMDbID = %q, want %q", tc.input, got.IMDbID, tc.wantIMDb)
		}
	}
}

func TestTMDBClient_SearchFiltersAndCaches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("expected Bearer token header, got %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path != "/search/multi" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		resp := external.TMDBSearchResponse{
			Results: []external.TMDBSearchResult{
				{ID: 1, MediaType: "person", Name: "Christopher Nolan"},
				{ID: 27205, MediaType: "movie", Title: "Inception", ReleaseDate: "2010-07-16"},
				{ID: 1396, MediaType: "tv", Name: "Breaking Bad", FirstAirDate: "2008-01-20"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	// JWT-style Read Access Token (>40 chars with dot)
	client := NewTMDBClient("eyJhbGciOiJIUzI1NiJ9.test.token.value.1234567890", srv.URL, srv.Client())

	moviesOnly, err := client.Search("inception", []string{models.MediaTypeMovie})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if len(moviesOnly) != 1 || moviesOnly[0].Title != "Inception" || moviesOnly[0].ReleaseYear != 2010 {
		t.Fatalf("unexpected filtered results: %+v", moviesOnly)
	}

	// Second call with same normalized query/types should hit TTL cache
	moviesCached, err := client.Search("  INCEPTION ", []string{models.MediaTypeMovie})
	if err != nil {
		t.Fatalf("cached Search returned error: %v", err)
	}
	if len(moviesCached) != 1 {
		t.Fatalf("expected 1 cached result, got %d", len(moviesCached))
	}
	if hits.Load() != 1 {
		t.Errorf("expected 1 HTTP hit due to cache, got %d", hits.Load())
	}
}

func TestTMDBClient_FindByIMDbID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/find/tt1375666" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("external_source") != "imdb_id" {
			t.Errorf("missing external_source=imdb_id")
		}
		if r.URL.Query().Get("api_key") != "shortv3key123456" {
			t.Errorf("expected v3 api_key query param, got %q", r.URL.Query().Get("api_key"))
		}
		resp := external.TMDBFindResponse{
			MovieResults: []external.TMDBSearchResult{
				{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-16"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewTMDBClient("shortv3key123456", srv.URL, srv.Client())
	results, err := client.Search("https://www.imdb.com/title/tt1375666/", []string{models.MediaTypeMovie})
	if err != nil {
		t.Fatalf("Search(imdb) returned error: %v", err)
	}
	if len(results) != 1 || results[0].ExternalID != "27205" || results[0].MediaType != models.MediaTypeMovie {
		t.Fatalf("unexpected IMDb results: %+v", results)
	}
}

func TestTMDBClient_GetDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/27205" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		resp := external.TMDBMovieDetails{
			ID:          27205,
			IMDbID:      "tt1375666",
			Title:       "Inception",
			Overview:    "Dreams within dreams.",
			PosterPath:  "/poster.jpg",
			ReleaseDate: "2010-07-16",
			Runtime:     148,
			VoteAverage: 8.4,
			Genres:      []external.TMDBGenre{{ID: 28, Name: "Action"}, {ID: 878, Name: "Science Fiction"}},
			Videos: external.TMDBVideosResponse{
				Results: []external.TMDBVideo{
					{Key: "unofficialKey", Site: "YouTube", Type: "Trailer", Official: false},
					{Key: "officialKey", Site: "YouTube", Type: "Trailer", Official: true},
				},
			},
			WatchProviders: external.TMDBWatchProvidersResponse{
				Results: map[string]external.TMDBRegionProviders{
					"US": {
						Flatrate: []external.TMDBProvider{{ProviderName: "Max"}, {ProviderName: "Max"}},
						Rent:     []external.TMDBProvider{{ProviderName: "Apple TV"}},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewTMDBClient("shortv3key123456", srv.URL, srv.Client())
	details, err := client.GetDetails(models.MediaTypeMovie, "27205", "us")
	if err != nil {
		t.Fatalf("GetDetails error: %v", err)
	}
	if details.Title != "Inception" || details.ReleaseYear != 2010 || details.RuntimeMinutes != 148 {
		t.Errorf("unexpected core fields: %+v", details)
	}
	if details.TrailerURL != "https://www.youtube.com/watch?v=officialKey" {
		t.Errorf("expected official trailer URL, got %q", details.TrailerURL)
	}
	if details.PosterURL != "https://image.tmdb.org/t/p/w500/poster.jpg" {
		t.Errorf("unexpected poster URL: %q", details.PosterURL)
	}
	if len(details.Providers["flatrate"]) != 1 || details.Providers["flatrate"][0] != "Max" {
		t.Errorf("expected deduplicated US flatrate provider Max, got %+v", details.Providers)
	}
}

func TestTMDBClient_LocalizedSearchAndDetails(t *testing.T) {
	var seenLangs []string
	var seenVideoLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("language")
		seenLangs = append(seenLangs, lang)
		if r.URL.Path == "/search/multi" {
			title := "Mobile Suit Gundam"
			if lang == "ja-JP" {
				title = "機動戦士ガンダム"
			}
			_ = json.NewEncoder(w).Encode(external.TMDBSearchResponse{
				Results: []external.TMDBSearchResult{
					{ID: 21731, MediaType: "tv", Name: title, FirstAirDate: "1979-04-07"},
				},
			})
			return
		}
		if r.URL.Path == "/tv/21731" {
			seenVideoLang = r.URL.Query().Get("include_video_language")
			_ = json.NewEncoder(w).Encode(external.TMDBTVDetails{
				ID:           21731,
				Name:         "機動戦士ガンダム",
				FirstAirDate: "1979-04-07",
				Overview:     "宇宙世紀0079",
			})
			return
		}
		t.Fatalf("unexpected path: %s", r.URL.Path)
	}))
	defer srv.Close()

	client := NewTMDBClient("shortv3key123456", srv.URL, srv.Client())

	enRes, err := SearchMedia(client, "gundam", []string{models.MediaTypeTV}, "en-US")
	if err != nil || len(enRes) != 1 || enRes[0].Title != "Mobile Suit Gundam" {
		t.Fatalf("en-US SearchMedia failed: %+v err=%v", enRes, err)
	}
	jaRes, err := SearchMedia(client, "gundam", []string{models.MediaTypeTV}, "ja-JP")
	if err != nil || len(jaRes) != 1 || jaRes[0].Title != "機動戦士ガンダム" {
		t.Fatalf("ja-JP SearchMedia failed (cache key collision?): %+v err=%v", jaRes, err)
	}
	if len(seenLangs) != 2 || seenLangs[0] != "en-US" || seenLangs[1] != "ja-JP" {
		t.Fatalf("expected separate HTTP calls per language, got %v", seenLangs)
	}

	details, err := GetMediaDetails(client, models.MediaTypeTV, "21731", "JP", "ja-JP")
	if err != nil {
		t.Fatalf("GetMediaDetails failed: %v", err)
	}
	if details.Title != "機動戦士ガンダム" {
		t.Errorf("expected Japanese title, got %q", details.Title)
	}
	if seenVideoLang != "ja,en,null" {
		t.Errorf("expected include_video_language=ja,en,null, got %q", seenVideoLang)
	}
}
