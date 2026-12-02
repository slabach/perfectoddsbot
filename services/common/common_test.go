package common

import (
	"io"
	"math"
	"net/http"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"strings"
	"testing"
)

func TestPickESPNLine(t *testing.T) {
	t.Run("prefers ESPN BET with moneyline over DraftKings", func(t *testing.T) {
		dk := external.ESPN_Line{Spread: -3.5}
		dk.Provider.Name = "DraftKings"
		dk.HomeTeamOdds.MoneyLine = -165
		dk.AwayTeamOdds.MoneyLine = 140

		espn := external.ESPN_Line{Spread: -4.0}
		espn.Provider.Name = "ESPN BET"
		espn.HomeTeamOdds.MoneyLine = -175
		espn.AwayTeamOdds.MoneyLine = 145

		got, err := PickESPNLine(external.ESPN_Lines{Items: []external.ESPN_Line{dk, espn}})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got.Provider.Name != "ESPN BET" || got.Spread != -4.0 {
			t.Errorf("got provider=%q spread=%.1f, want ESPN BET -4.0", got.Provider.Name, got.Spread)
		}
	})

	t.Run("falls back to preferred spread-only provider when no ML exists", func(t *testing.T) {
		stub := external.ESPN_Line{}
		stub.Provider.Name = "ESPN BET" // stub with zero spread & no ML must be skipped

		dk := external.ESPN_Line{Spread: -5.5}
		dk.Provider.Name = "DraftKings"

		got, err := PickESPNLine(external.ESPN_Lines{Items: []external.ESPN_Line{stub, dk}})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got.Provider.Name != "DraftKings" || got.Spread != -5.5 {
			t.Errorf("got provider=%q spread=%.1f, want DraftKings -5.5", got.Provider.Name, got.Spread)
		}
	})

	t.Run("accepts EVEN spread with Spread == 0", func(t *testing.T) {
		even := external.ESPN_Line{Spread: 0, Details: "EVEN"}
		even.Provider.Name = "FanDuel"

		got, err := PickESPNLine(external.ESPN_Lines{Items: []external.ESPN_Line{even}})
		if err != nil {
			t.Fatalf("expected EVEN line to be accepted, got err: %v", err)
		}
		if got.Details != "EVEN" {
			t.Errorf("expected Details=EVEN, got %q", got.Details)
		}
	})

	t.Run("rejects empty ESPN odds stubs instead of fabricating +0.5 spread", func(t *testing.T) {
		stub1 := external.ESPN_Line{}
		stub1.Provider.Name = "ESPN BET"
		stub2 := external.ESPN_Line{}
		stub2.Provider.Name = "Unknown Book"

		if got, err := PickESPNLine(external.ESPN_Lines{Items: []external.ESPN_Line{stub1, stub2}}); err == nil {
			t.Fatalf("expected error for empty ESPN odds stubs, got %+v", got)
		}
	})

	t.Run("accepts non-preferred provider when valid ML exists", func(t *testing.T) {
		other := external.ESPN_Line{}
		other.Provider.Name = "Consensus"
		other.HomeTeamOdds.MoneyLine = -120
		other.AwayTeamOdds.MoneyLine = 100

		got, err := PickESPNLine(external.ESPN_Lines{Items: []external.ESPN_Line{other}})
		if err != nil || got.Provider.Name != "Consensus" {
			t.Fatalf("expected Consensus ML fallback, got %+v err=%v", got, err)
		}
	})
}

func TestPickLine_CFBD(t *testing.T) {
	sp1 := -7.0
	sp2 := -6.5
	hml := -260
	aml := 215

	lines := []external.CFBD_Line{
		{Provider: "Bovada", Spread: &sp1},
		{Provider: "DraftKings", Spread: &sp2, HomeMoneyline: &hml, AwayMoneyline: &aml},
	}
	got, err := PickLine(lines)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Provider != "DraftKings" {
		t.Errorf("expected DraftKings (has ML + spread), got %q", got.Provider)
	}

	if _, err := PickLine([]external.CFBD_Line{{Provider: "DraftKings"}}); err == nil {
		t.Errorf("expected error when no CFBD line has a spread")
	}
}

func TestCalculatePayoutAndFormatOdds(t *testing.T) {
	bet := models.Bet{Odds1: -110, Odds2: 150}

	// Negative odds: 110 staked at -110 -> 110 + 100 = 210
	p1 := CalculatePayout(110, 1, bet)
	if math.Abs(p1-210.0) > 0.01 {
		t.Errorf("CalculatePayout(110, -110) = %.2f, want 210.00", p1)
	}

	// Positive odds: 100 staked at +150 -> 100 + 150 = 250
	p2 := CalculatePayout(100, 2, bet)
	if math.Abs(p2-250.0) > 0.01 {
		t.Errorf("CalculatePayout(100, +150) = %.2f, want 250.00", p2)
	}

	if got := FormatOdds(150); got != "+150" {
		t.Errorf("FormatOdds(150) = %q, want +150", got)
	}
	if got := FormatOdds(-110); got != "-110" {
		t.Errorf("FormatOdds(-110) = %q, want -110", got)
	}
	if got := FormatOdds(-3.5); got != "-3.5" {
		t.Errorf("FormatOdds(-3.5) = %q, want -3.5", got)
	}
	if got := FormatOdds(3.5); got != "+3.5" {
		t.Errorf("FormatOdds(3.5) = %q, want +3.5", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestESPNWrapper_HeadersAndFallback(t *testing.T) {
	orig := espnHTTPClientOverride
	defer func() { espnHTTPClientOverride = orig }()

	t.Run("sets browser headers and retries site.web.api.espn.com on 403", func(t *testing.T) {
		var seenURLs []string
		espnHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				seenURLs = append(seenURLs, req.URL.String())
				if ua := req.Header.Get("User-Agent"); !strings.Contains(ua, "Mozilla/5.0") {
					t.Errorf("expected browser User-Agent, got %q", ua)
				}
				if acc := req.Header.Get("Accept"); !strings.Contains(acc, "application/json") {
					t.Errorf("expected JSON Accept header, got %q", acc)
				}
				if ref := req.Header.Get("Referer"); ref != "https://www.espn.com/" {
					t.Errorf("expected ESPN Referer, got %q", ref)
				}

				if req.URL.Host == "site.api.espn.com" {
					return &http.Response{
						StatusCode: http.StatusForbidden,
						Body:       io.NopCloser(strings.NewReader("forbidden")),
						Header:     make(http.Header),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"events":[]}`)),
					Header:     make(http.Header),
				}, nil
			}),
		}

		resp, err := ESPNWrapper("http://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard?groups=50&limit=500")
		if err != nil {
			t.Fatalf("expected fallback to succeed, got err: %v", err)
		}
		resp.Body.Close()

		if len(seenURLs) != 2 {
			t.Fatalf("expected 2 requests (primary + fallback), got %d: %v", len(seenURLs), seenURLs)
		}
		if seenURLs[0] != "https://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard?groups=50&limit=500" {
			t.Errorf("expected primary URL upgraded to https, got %q", seenURLs[0])
		}
		if seenURLs[1] != "https://site.web.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard?groups=50&limit=500" {
			t.Errorf("expected fallback to site.web.api.espn.com, got %q", seenURLs[1])
		}
	})

	t.Run("returns HTTP 403 error when both primary and fallback fail", func(t *testing.T) {
		espnHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Body:       io.NopCloser(strings.NewReader("forbidden")),
					Header:     make(http.Header),
				}, nil
			}),
		}

		_, err := ESPNWrapper("https://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/scoreboard")
		if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
			t.Fatalf("expected HTTP 403 error, got %v", err)
		}
	})
}
