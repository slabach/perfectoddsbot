package handlers

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type mediaRoundTripFunc func(*http.Request) (*http.Response, error)

func (f mediaRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestHandleMediaProxy_StreamsAllowlistedImage(t *testing.T) {
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	h := &Handler{
		MediaHTTPClient: &http.Client{
			Transport: mediaRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "image.tmdb.org" {
					t.Fatalf("unexpected upstream host: %s", r.URL.Host)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(pngBytes)),
				}, nil
			}),
		},
	}

	target := "https://image.tmdb.org/t/p/w500/poster.png"
	req := httptest.NewRequest(http.MethodGet, "/api/media-proxy?url="+url.QueryEscape(target), nil)
	rec := httptest.NewRecorder()
	h.HandleMediaProxy(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected image/png, got %q", rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age=86400") {
		t.Fatalf("expected Cache-Control header, got %q", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("unexpected proxied body bytes")
	}
}

func TestHandleMediaProxy_RejectsDisallowedURLsAndTypes(t *testing.T) {
	h := &Handler{
		MediaHTTPClient: &http.Client{
			Transport: mediaRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.Contains(r.URL.Path, "svg") {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"image/svg+xml"}},
						Body:       io.NopCloser(strings.NewReader("<svg></svg>")),
					}, nil
				}
				if strings.Contains(r.URL.Path, "redirect-evil") {
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     http.Header{"Location": []string{"https://evil.example.com/secret.png"}},
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html"}},
					Body:       io.NopCloser(strings.NewReader("<html>nope</html>")),
				}, nil
			}),
		},
	}

	blockedURLs := []string{
		"http://image.tmdb.org/t/p/w500/poster.jpg",
		"https://evil.example.com/avatar.png",
		"https://127.0.0.1/internal.png",
		"https://cdn.discordapp.com:8443/icons/1/2.png",
		"https://user:pass@cdn.discordapp.com/icons/1/2.png",
	}
	for _, bad := range blockedURLs {
		req := httptest.NewRequest(http.MethodGet, "/api/media-proxy?url="+url.QueryEscape(bad), nil)
		rec := httptest.NewRecorder()
		h.HandleMediaProxy(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %q, got %d (%s)", bad, rec.Code, rec.Body.String())
		}
	}

	// Disallowed SVG MIME type rejected with 502
	reqSVG := httptest.NewRequest(http.MethodGet, "/api/media-proxy?url="+url.QueryEscape("https://cdn.discordapp.com/svg.svg"), nil)
	recSVG := httptest.NewRecorder()
	h.HandleMediaProxy(recSVG, reqSVG)
	if recSVG.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for image/svg+xml, got %d", recSVG.Code)
	}

	// Redirect to non-allowlisted host blocked
	reqRedir := httptest.NewRequest(http.MethodGet, "/api/media-proxy?url="+url.QueryEscape("https://cdn.discordapp.com/redirect-evil"), nil)
	recRedir := httptest.NewRecorder()
	h.HandleMediaProxy(recRedir, reqRedir)
	if recRedir.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on redirect to disallowed host, got %d", recRedir.Code)
	}
}
