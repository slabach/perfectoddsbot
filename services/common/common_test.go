package common

import (
	"context"
	"io"
	"math"
	"net/http"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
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

func TestEqualOddsForOptionCountAndMultiOptionPayout(t *testing.T) {
	expected := map[int]int{
		2:  -110,
		3:  185,
		4:  280,
		5:  375,
		6:  470,
		7:  565,
		8:  660,
		9:  755,
		10: 850,
	}
	for count, want := range expected {
		if got := EqualOddsForOptionCount(count); got != want {
			t.Errorf("EqualOddsForOptionCount(%d) = %d, want %d", count, got, want)
		}
	}

	multi := models.Bet{
		Options: []models.BetOption{
			{OptionNumber: 1, Label: "A", Odds: 185},
			{OptionNumber: 2, Label: "B", Odds: 280},
			{OptionNumber: 3, Label: "C", Odds: 375},
		},
	}
	if got := GetOddsFromBet(multi, 3); got != 375 {
		t.Errorf("GetOddsFromBet(multi, 3) = %d, want 375", got)
	}
	if p := CalculatePayout(100, 3, multi); math.Abs(p-475.0) > 0.01 {
		t.Errorf("CalculatePayout(100, 3, multi) = %.2f, want 475.00", p)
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

func TestCFBDWrapper_TimeoutAndRetry(t *testing.T) {
	origClient := cfbdHTTPClientOverride
	origDelay := cfbdRetryDelay
	cfbdRetryDelay = 0
	defer func() {
		cfbdHTTPClientOverride = origClient
		cfbdRetryDelay = origDelay
	}()

	t.Setenv("ENV", "development")
	t.Setenv("CFBD_TOKEN", "test-token")

	if cfbdHTTPClient.Timeout != 30*time.Second {
		t.Fatalf("expected cfbdHTTPClient.Timeout = 30s, got %v", cfbdHTTPClient.Timeout)
	}

	t.Run("retries once on timeout error and succeeds", func(t *testing.T) {
		attempts := 0
		cfbdHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts++
				if got := req.Header.Get("Authorization"); got != "Bearer test-token" {
					t.Errorf("expected Bearer token header, got %q", got)
				}
				if attempts == 1 {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`[]`)),
					Header:     make(http.Header),
				}, nil
			}),
		}

		resp, err := CFBDWrapper("https://api.collegefootballdata.com/lines?year=2026&seasonType=regular&week=14")
		if err != nil {
			t.Fatalf("expected retry to succeed, got err: %v", err)
		}
		resp.Body.Close()
		if attempts != 2 {
			t.Fatalf("expected 2 attempts, got %d", attempts)
		}
	})

	t.Run("retries once on HTTP 502 and succeeds", func(t *testing.T) {
		attempts := 0
		cfbdHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts++
				if attempts == 1 {
					return &http.Response{
						StatusCode: http.StatusBadGateway,
						Body:       io.NopCloser(strings.NewReader("bad gateway")),
						Header:     make(http.Header),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`[]`)),
					Header:     make(http.Header),
				}, nil
			}),
		}

		resp, err := CFBDWrapper("https://api.collegefootballdata.com/lines?year=2026&seasonType=regular&week=14")
		if err != nil {
			t.Fatalf("expected retry to succeed, got err: %v", err)
		}
		resp.Body.Close()
		if attempts != 2 {
			t.Fatalf("expected 2 attempts, got %d", attempts)
		}
	})

	t.Run("does not retry on 4xx", func(t *testing.T) {
		attempts := 0
		cfbdHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts++
				return &http.Response{
					StatusCode: http.StatusUnauthorized,
					Body:       io.NopCloser(strings.NewReader("unauthorized")),
					Header:     make(http.Header),
				}, nil
			}),
		}

		_, err := CFBDWrapper("https://api.collegefootballdata.com/lines?year=2026&seasonType=regular&week=14")
		if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
			t.Fatalf("expected HTTP 401 error, got %v", err)
		}
		if attempts != 1 {
			t.Fatalf("expected 1 attempt for 4xx, got %d", attempts)
		}
	})

	t.Run("returns error when both attempts fail with 5xx", func(t *testing.T) {
		attempts := 0
		cfbdHTTPClientOverride = &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts++
				return &http.Response{
					StatusCode: http.StatusServiceUnavailable,
					Body:       io.NopCloser(strings.NewReader("unavailable")),
					Header:     make(http.Header),
				}, nil
			}),
		}

		_, err := CFBDWrapper("https://api.collegefootballdata.com/lines?year=2026&seasonType=regular&week=14")
		if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
			t.Fatalf("expected HTTP 503 error, got %v", err)
		}
		if attempts != 2 {
			t.Fatalf("expected 2 attempts, got %d", attempts)
		}
	})
}

func TestPortalLaunchButtons(t *testing.T) {
	rows := PortalLaunchButtons("https://bot.perfectfall.com/?guild=123456&tab=settings")
	if len(rows) != 1 {
		t.Fatalf("expected 1 action row, got %d", len(rows))
	}
	row, ok := rows[0].(discordgo.ActionsRow)
	if !ok || len(row.Components) != 2 {
		t.Fatalf("expected ActionsRow with 2 buttons, got %#v", rows[0])
	}
	launchBtn, ok := row.Components[0].(discordgo.Button)
	if !ok {
		t.Fatalf("expected discordgo.Button, got %T", row.Components[0])
	}
	if launchBtn.Style != discordgo.PrimaryButton || launchBtn.Label != "Launch Discord App" || launchBtn.CustomID != LaunchActivityCustomID {
		t.Errorf("unexpected launch button: style=%v label=%q customID=%q", launchBtn.Style, launchBtn.Label, launchBtn.CustomID)
	}
	webBtn, ok := row.Components[1].(discordgo.Button)
	if !ok {
		t.Fatalf("expected discordgo.Button, got %T", row.Components[1])
	}
	if webBtn.Style != discordgo.LinkButton || webBtn.Label != "Open Web Portal" {
		t.Errorf("unexpected web button style/label: style=%v label=%q", webBtn.Style, webBtn.Label)
	}
	if webBtn.URL != "https://bot.perfectfall.com/?guild=123456&tab=settings" {
		t.Errorf("unexpected portal URL: %q", webBtn.URL)
	}
}
