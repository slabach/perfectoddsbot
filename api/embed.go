package api

import (
	"embed"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

//go:embed all:dist
var embeddedDist embed.FS

var (
	reHTMLTitle      = regexp.MustCompile(`(?is)<title>.*?</title>`)
	reHTMLCanonical  = regexp.MustCompile(`(?is)\s*<link\s+rel=["']canonical["'][^>]*/?>`)
	reMetaRobots     = regexp.MustCompile(`(?is)\s*<meta\s+name=["']robots["'][^>]*/?>`)
	reMetaDesc       = regexp.MustCompile(`(?is)<meta\s+name=["']description["'][^>]*/?>`)
	reOGTitle        = regexp.MustCompile(`(?is)<meta\s+property=["']og:title["'][^>]*/?>`)
	reOGDesc         = regexp.MustCompile(`(?is)<meta\s+property=["']og:description["'][^>]*/?>`)
	reOGURL          = regexp.MustCompile(`(?is)<meta\s+property=["']og:url["'][^>]*/?>`)
	reOGImageAlt     = regexp.MustCompile(`(?is)<meta\s+property=["']og:image:alt["'][^>]*/?>`)
	reTwitterTitle   = regexp.MustCompile(`(?is)<meta\s+name=["']twitter:title["'][^>]*/?>`)
	reTwitterDesc    = regexp.MustCompile(`(?is)<meta\s+name=["']twitter:description["'][^>]*/?>`)
	reTwitterImgAlt  = regexp.MustCompile(`(?is)<meta\s+name=["']twitter:image:alt["'][^>]*/?>`)
	validGuildIDSeg  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	validNumericIDSeg = regexp.MustCompile(`^[0-9]{1,20}$`)
	validPortalTabs  = map[string]bool{
		"overview":    true,
		"activity":    true,
		"betting":     true,
		"leaderboard": true,
		"cards":       true,
		"store":       true,
		"brackets":    true,
		"watchlist":   true,
		"settings":    true,
		"bot-info":    true,
		"polls":       true,
		"insights":    true,
	}
)

func isPortalAppRoute(urlPath string) bool {
	trimmed := strings.Trim(path.Clean(urlPath), "/")
	if trimmed == "" || trimmed == "." {
		return false
	}
	segs := strings.Split(trimmed, "/")
	switch len(segs) {
	case 1:
		return segs[0] == "servers" || segs[0] == "inbox" || validPortalTabs[segs[0]]
	case 2:
		return (segs[0] == "servers" && validGuildIDSeg.MatchString(segs[1])) ||
			(segs[0] == "inbox" && validNumericIDSeg.MatchString(segs[1])) ||
			(segs[0] == "watchlist" && (segs[1] == "polls" || segs[1] == "insights")) ||
			(segs[0] == "brackets" && validNumericIDSeg.MatchString(segs[1]))
	case 3:
		return segs[0] == "servers" && validGuildIDSeg.MatchString(segs[1]) && validPortalTabs[segs[2]]
	case 4:
		return segs[0] == "servers" && validGuildIDSeg.MatchString(segs[1]) &&
			((segs[2] == "watchlist" && (segs[3] == "polls" || segs[3] == "insights")) ||
				(segs[2] == "brackets" && validNumericIDSeg.MatchString(segs[3])))
	default:
		return false
	}
}

const notFoundHTML = `<!doctype html>
<html lang="en" class="dark">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <meta name="robots" content="noindex, nofollow" />
    <title>Page Not Found — PerfectOddsBot</title>
  </head>
  <body style="margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0b1224;color:#ffffff;font-family:system-ui,-apple-system,sans-serif;padding:1.5rem;">
    <main style="max-width:460px;width:100%;background:#0c1733;border:1px solid rgba(255,255,255,0.08);border-radius:12px;padding:2rem;text-align:center;">
      <div style="font-size:0.75rem;font-weight:700;letter-spacing:0.16em;text-transform:uppercase;color:#ff7346;margin-bottom:0.5rem;">404 • Not Found</div>
      <h1 style="margin:0 0 0.75rem;font-size:1.5rem;">Page Not Found</h1>
      <p style="margin:0 0 1.5rem;font-size:0.875rem;color:#9ba7c7;line-height:1.6;">
        The page you requested does not exist or has moved.
      </p>
      <a href="/" style="display:inline-block;background:#ff7346;color:#ffffff;text-decoration:none;font-weight:600;font-size:0.875rem;padding:0.625rem 1.25rem;border-radius:6px;">
        Back to PerfectOddsBot
      </a>
    </main>
  </body>
</html>`

func replaceLiteral(re *regexp.Regexp, src, replacement string) string {
	return re.ReplaceAllStringFunc(src, func(string) string {
		return replacement
	})
}

func injectNoIndexMeta(htmlStr string) string {
	out := replaceLiteral(reHTMLCanonical, htmlStr, "")
	out = replaceLiteral(reMetaRobots, out, "")
	if idx := strings.Index(strings.ToLower(out), "</head>"); idx != -1 {
		out = out[:idx] + `  <meta name="robots" content="noindex, nofollow" />` + "\n  " + out[idx:]
	}
	return out
}

func injectShareMeta(htmlStr, title, desc, shareURL string) string {
	escapedTitle := html.EscapeString(title)
	escapedDesc := html.EscapeString(desc)
	escapedURL := html.EscapeString(shareURL)

	out := injectNoIndexMeta(htmlStr)
	out = replaceLiteral(reHTMLTitle, out, `<title>`+escapedTitle+`</title>`)
	out = replaceLiteral(reMetaDesc, out, `<meta name="description" content="`+escapedDesc+`" />`)
	out = replaceLiteral(reOGTitle, out, `<meta property="og:title" content="`+escapedTitle+`" />`)
	out = replaceLiteral(reOGDesc, out, `<meta property="og:description" content="`+escapedDesc+`" />`)
	out = replaceLiteral(reOGURL, out, `<meta property="og:url" content="`+escapedURL+`" />`)
	out = replaceLiteral(reOGImageAlt, out, `<meta property="og:image:alt" content="`+escapedTitle+`" />`)
	out = replaceLiteral(reTwitterTitle, out, `<meta name="twitter:title" content="`+escapedTitle+`" />`)
	out = replaceLiteral(reTwitterDesc, out, `<meta name="twitter:description" content="`+escapedDesc+`" />`)
	out = replaceLiteral(reTwitterImgAlt, out, `<meta name="twitter:image:alt" content="`+escapedTitle+`" />`)
	return out
}

func staticCacheControl(cleanPath string) string {
	switch {
	case strings.HasPrefix(cleanPath, "assets/") || strings.HasPrefix(cleanPath, "fonts/"):
		return "public, max-age=31536000, immutable"
	case cleanPath == "logo.jpg" || cleanPath == "og-image.png" || cleanPath == "apple-touch-icon.png":
		return "public, max-age=86400"
	case cleanPath == "robots.txt" || cleanPath == "sitemap.xml":
		return "public, max-age=3600"
	default:
		return ""
	}
}

func spaHandler(db *gorm.DB, baseURL string) http.Handler {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web assets unavailable", http.StatusInternalServerError)
		})
	}
	fileServer := http.FileServer(http.FS(sub))

	writeIndex := func(w http.ResponseWriter, statusCode int, body []byte) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(statusCode)
		_, _ = w.Write(body)
	}

	readIndex := func() ([]byte, bool) {
		indexBytes, readErr := fs.ReadFile(sub, "index.html")
		if readErr != nil {
			return []byte(`<!doctype html><html><body style="font-family:sans-serif;background:#0b1224;color:#fff;padding:2rem;">
				<h2>PerfectOddsBot Web Console</h2>
				<p>Frontend assets are not built yet. Run <code>cd web && npm install && npm run build</code>.</p>
			</body></html>`), false
		}
		return indexBytes, true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
			http.NotFound(w, r)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}

		// Serve static assets (excluding index.html so it always receives no-cache headers)
		if r.URL.Path != "/" && cleanPath != "index.html" {
			if f, openErr := sub.Open(cleanPath); openErr == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					if cc := staticCacheControl(cleanPath); cc != "" {
						w.Header().Set("Cache-Control", cc)
					}
					fileServer.ServeHTTP(w, r)
					return
				}
			}
		}

		indexBytes, hasIndex := readIndex()

		// Landing page
		if r.URL.Path == "/" || cleanPath == "index.html" {
			writeIndex(w, http.StatusOK, indexBytes)
			return
		}

		// Owner Bot Admin SPA route (unlisted)
		if r.URL.Path == "/admin" || r.URL.Path == "/admin/" {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			if hasIndex {
				indexBytes = []byte(injectNoIndexMeta(string(indexBytes)))
			}
			writeIndex(w, http.StatusOK, indexBytes)
			return
		}

		// Web Portal routes (/servers, /servers/<guildId>/<tab>, /<tab>, etc.)
		if isPortalAppRoute(r.URL.Path) {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			if hasIndex {
				indexBytes = []byte(injectNoIndexMeta(string(indexBytes)))
			}
			writeIndex(w, http.StatusOK, indexBytes)
			return
		}

		// Public shared watchlist SPA route (unlisted + dynamic guild OG tags)
		if strings.HasPrefix(r.URL.Path, "/share/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			token := strings.Trim(strings.TrimPrefix(r.URL.Path, "/share/"), "/")

			if token != "" && !strings.Contains(token, "/") && db != nil {
				var guild models.Guild
				if err := db.Where("watchlist_share_token = ? AND watchlist_expansion = ?", token, true).First(&guild).Error; err == nil {
					var itemCount int64
					db.Model(&models.WatchlistItem{}).Where("guild_id = ?", guild.GuildID).Count(&itemCount)

					title := guild.GuildName + " Watchlist — PerfectOddsBot"
					noun := "titles"
					if itemCount == 1 {
						noun = "title"
					}
					desc := fmt.Sprintf("Browse %s's shared Movie Club watchlist (%d %s) and insights on PerfectOddsBot.", guild.GuildName, itemCount, noun)
					shareURL := strings.TrimRight(auth.RequestBaseURL(r, baseURL), "/") + "/share/" + url.PathEscape(token)

					if hasIndex {
						indexBytes = []byte(injectShareMeta(string(indexBytes), title, desc, shareURL))
					}
					writeIndex(w, http.StatusOK, indexBytes)
					return
				}
			}

			if hasIndex {
				modified := injectNoIndexMeta(string(indexBytes))
				modified = replaceLiteral(reHTMLTitle, modified, `<title>Watchlist Not Found — PerfectOddsBot</title>`)
				indexBytes = []byte(modified)
			}
			writeIndex(w, http.StatusNotFound, indexBytes)
			return
		}

		// True 404 for unknown routes (prevents SPA soft-404 indexing)
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		writeIndex(w, http.StatusNotFound, []byte(notFoundHTML))
	})
}
