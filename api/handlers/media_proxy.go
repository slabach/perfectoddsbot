package handlers

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxMediaProxyBytes     = 5 << 20 // 5 MiB
	maxMediaProxyRedirects = 3
)

var allowedMediaProxyHosts = map[string]bool{
	"cdn.discordapp.com":             true,
	"media.discordapp.net":           true,
	"image.tmdb.org":                 true,
	"media.themoviedb.org":           true,
	"covers.openlibrary.org":         true,
	"books.google.com":               true,
	"books.googleusercontent.com":    true,
	"m.media-amazon.com":             true,
	"ia.media-imdb.com":              true,
	"images-na.ssl-images-amazon.com": true,
	"a.espncdn.com":                  true,
	"a1.espncdn.com":                 true,
}

var allowedMediaProxyTypes = map[string]string{
	"image/png":  "image/png",
	"image/jpeg": "image/jpeg",
	"image/jpg":  "image/jpeg",
	"image/webp": "image/webp",
	"image/gif":  "image/gif",
	"image/avif": "image/avif",
}

func validateMediaProxyURL(u *url.URL) error {
	if u == nil {
		return errors.New("missing URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("only HTTPS image URLs are allowed")
	}
	if u.User != nil {
		return errors.New("URL userinfo is not allowed")
	}
	if port := u.Port(); port != "" && port != "443" {
		return errors.New("non-standard ports are not allowed")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if !allowedMediaProxyHosts[host] {
		return errors.New("image host is not allowlisted")
	}
	return nil
}

func (h *Handler) mediaHTTPClient() *http.Client {
	base := h.MediaHTTPClient
	if base == nil {
		base = &http.Client{Timeout: 10 * time.Second}
	}
	// Clone so CheckRedirect is always enforced even if a custom test client is injected.
	client := *base
	if client.Timeout == 0 {
		client.Timeout = 10 * time.Second
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxMediaProxyRedirects {
			return errors.New("too many redirects")
		}
		return validateMediaProxyURL(req.URL)
	}
	return &client
}

// HandleMediaProxy proxies allowlisted HTTPS raster images (Discord CDN & TMDB posters)
// so Discord Activity iframes can render them under Discord's strict external-domain CSP.
func (h *Handler) HandleMediaProxy(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeError(w, http.StatusBadRequest, "Missing url parameter")
		return
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid url parameter")
		return
	}
	if err := validateMediaProxyURL(parsed); err != nil {
		log.Printf("media-proxy blocked url=%q: %v", parsed.Host, err)
		writeError(w, http.StatusForbidden, err.Error())
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid upstream request")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; PerfectOddsBot/1.0)")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif,*/*;q=0.1")

	resp, err := h.mediaHTTPClient().Do(req)
	if err != nil {
		log.Printf("media-proxy upstream error host=%q: %v", parsed.Host, err)
		writeError(w, http.StatusBadGateway, "Failed fetching upstream image")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		http.NotFound(w, r)
		return
	}
	if resp.StatusCode != http.StatusOK {
		log.Printf("media-proxy upstream status=%d host=%q", resp.StatusCode, parsed.Host)
		writeError(w, http.StatusBadGateway, "Upstream image server returned an error")
		return
	}

	mediaType, _, parseErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	normalizedType, ok := allowedMediaProxyTypes[mediaType]
	if parseErr != nil || !ok {
		log.Printf("media-proxy disallowed content-type=%q host=%q", mediaType, parsed.Host)
		writeError(w, http.StatusBadGateway, "Upstream response is not an allowed image type")
		return
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaProxyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed reading upstream image")
		return
	}
	if len(data) > maxMediaProxyBytes {
		writeError(w, http.StatusBadGateway, "Upstream image exceeds maximum allowed size")
		return
	}

	w.Header().Set("Content-Type", normalizedType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
