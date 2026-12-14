package extService

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/models"
	"testing"
)

func TestBookProvider_OpenLibraryPrimaryAndGoogleFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ol/search.json":
			q := r.URL.Query().Get("q")
			if q == "fallbackonly" {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"docs": []interface{}{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"docs": []map[string]interface{}{
					{
						"key":                     "/works/OL45804W",
						"title":                   "The Hobbit",
						"author_name":             []string{"J.R.R. Tolkien"},
						"first_publish_year":      1937,
						"cover_i":                 12345,
						"isbn":                    []string{"9780547928227"},
						"number_of_pages_median":  310,
						"ratings_average":         4.4,
					},
				},
			})
		case "/ol/works/OL45804W.json":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"key":         "/works/OL45804W",
				"title":       "The Hobbit",
				"description": map[string]string{"value": "There and back again."},
				"covers":      []int{12345},
				"subjects":    []string{"Fantasy", "Adventure"},
			})
		case "/gb/volumes":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"items": []map[string]interface{}{
					{
						"id": "gb123",
						"volumeInfo": map[string]interface{}{
							"title":         "Fallback Book",
							"authors":       []string{"Jane Author"},
							"publishedDate": "2020-05-01",
							"pageCount":     250,
							"imageLinks":    map[string]string{"thumbnail": "http://books.googleusercontent.com/cover.jpg"},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	bp := NewBookProvider(srv.URL+"/ol", srv.URL+"/gb", srv.Client())

	// Primary Open Library search
	res, err := bp.Search("The Hobbit", []string{models.MediaTypeBook})
	if err != nil {
		t.Fatalf("Search(hobbit): %v", err)
	}
	if len(res) != 1 || res[0].ExternalID != "ol_OL45804W" {
		t.Fatalf("unexpected Open Library search result: %+v", res)
	}

	// Open Library details
	det, err := bp.GetDetails(models.MediaTypeBook, "ol_OL45804W", "US")
	if err != nil {
		t.Fatalf("GetDetails(hobbit): %v", err)
	}
	if det.Title != "The Hobbit" || det.Overview != "There and back again." {
		t.Errorf("unexpected details: %+v", det)
	}
	if det.Metadata["pageCount"] != 310 || det.Metadata["author"] != "J.R.R. Tolkien" {
		t.Errorf("unexpected book metadata: %+v", det.Metadata)
	}

	// Google Books fallback when Open Library returns empty
	fb, err := bp.Search("fallbackonly", []string{models.MediaTypeBook})
	if err != nil {
		t.Fatalf("Search(fallbackonly): %v", err)
	}
	if len(fb) != 1 || fb[0].Source != MediaSourceGoogleBooks || fb[0].ExternalID != "gb_gb123" {
		t.Fatalf("expected Google Books fallback, got: %+v", fb)
	}
}
