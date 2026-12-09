package extService

import (
	"errors"
	"os"
	"perfectOddsBot/models/external"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestSportConfigTeamsURL(t *testing.T) {
	cbbCfg, ok := GetSportConfig("cbb")
	if !ok {
		t.Fatal("expected cbb in sportRegistry")
	}
	wantCBB := "https://site.api.espn.com/apis/site/v2/sports/basketball/mens-college-basketball/teams?groups=50&limit=1000"
	if got := cbbCfg.TeamsURL(); got != wantCBB {
		t.Errorf("cbb TeamsURL = %q, want %q", got, wantCBB)
	}

	nflCfg, ok := GetSportConfig("nfl")
	if !ok {
		t.Fatal("expected nfl in sportRegistry")
	}
	wantNFL := "https://site.api.espn.com/apis/site/v2/sports/football/nfl/teams?limit=100"
	if got := nflCfg.TeamsURL(); got != wantNFL {
		t.Errorf("nfl TeamsURL = %q, want %q", got, wantNFL)
	}
}

func makePFTeam(name, mascot, conf, abbr, logo string) struct {
	Abbreviation   string               `json:"abbreviation"`
	ApiId          int                  `json:"apiID"`
	Conference     string               `json:"conference"`
	CreatedAt      string               `json:"createdAt"`
	DefPfi         float64              `json:"defPfi"`
	DeletedAt      external.DeletedAt   `json:"deletedAt"`
	ID             int                  `json:"id"`
	LogoURL        string               `json:"logoUrl"`
	Mascot         string               `json:"mascot"`
	Movement       int                  `json:"movement"`
	Name           string               `json:"name"`
	OffPfi         float64              `json:"offPfi"`
	Pfi            float64              `json:"pfi"`
	PrimaryColor   string               `json:"primaryColor"`
	Scheme         float64              `json:"scheme"`
	SchoolVenue    external.SchoolVenue `json:"schoolVenue"`
	SchoolVenueID  int                  `json:"schoolVenueID"`
	SecondaryColor string               `json:"secondaryColor"`
	TalentMod      float64              `json:"talentMod"`
	UpdatedAt      string               `json:"updatedAt"`
} {
	return struct {
		Abbreviation   string               `json:"abbreviation"`
		ApiId          int                  `json:"apiID"`
		Conference     string               `json:"conference"`
		CreatedAt      string               `json:"createdAt"`
		DefPfi         float64              `json:"defPfi"`
		DeletedAt      external.DeletedAt   `json:"deletedAt"`
		ID             int                  `json:"id"`
		LogoURL        string               `json:"logoUrl"`
		Mascot         string               `json:"mascot"`
		Movement       int                  `json:"movement"`
		Name           string               `json:"name"`
		OffPfi         float64              `json:"offPfi"`
		Pfi            float64              `json:"pfi"`
		PrimaryColor   string               `json:"primaryColor"`
		Scheme         float64              `json:"scheme"`
		SchoolVenue    external.SchoolVenue `json:"schoolVenue"`
		SchoolVenueID  int                  `json:"schoolVenueID"`
		SecondaryColor string               `json:"secondaryColor"`
		TalentMod      float64              `json:"talentMod"`
		UpdatedAt      string               `json:"updatedAt"`
	}{
		Name:         name,
		Mascot:       mascot,
		Conference:   conf,
		Abbreviation: abbr,
		LogoURL:      logo,
	}
}

func TestMergeCollegeTeams(t *testing.T) {
	pf := external.TeamList{
		// Tier 1: Matched by ESPN logo ID (Connecticut <-> UConn ID 41)
		makePFTeam("Connecticut", "Huskies", "Big East", "CONN", "https://a.espncdn.com/i/teamlogos/ncaa/500/41.png"),
		// Tier 2: Matched by Name + Mascot (disambiguates Miami vs Miami OH)
		makePFTeam("Miami", "Hurricanes", "ACC", "MIA", ""),
		makePFTeam("Miami (OH)", "RedHawks", "MAC", "M-OH", ""),
		// Tier 3: Matched by normalized diacritics (San José State, Hawai'i)
		makePFTeam("San José State", "Spartans", "Mountain West", "SJSU", ""),
		makePFTeam("Hawai'i", "Rainbow Warriors", "Mountain West", "HAW", ""),
		// Tier 4: Matched by explicit alias map (Appalachian State <-> App State)
		makePFTeam("Appalachian State", "Mountaineers", "Sun Belt", "APP", ""),
		// Overlapping prefixes that MUST NOT merge with similarly prefixed CBB-only schools
		makePFTeam("Texas", "Longhorns", "SEC", "TEX", "https://a.espncdn.com/i/teamlogos/ncaa/500/251.png"),
		makePFTeam("Ohio", "Bobcats", "MAC", "OHIO", "https://a.espncdn.com/i/teamlogos/ncaa/500/195.png"),
		makePFTeam("North Carolina", "Tar Heels", "ACC", "UNC", "https://a.espncdn.com/i/teamlogos/ncaa/500/153.png"),
	}

	espn := []SportTeamOption{
		{ID: "41", Name: "UConn Huskies", ShortName: "UConn", Mascot: "Huskies", Abbreviation: "CONN", LogoURL: "https://espn/41.png", Sport: "cbb"},
		{ID: "2390", Name: "Miami Hurricanes", ShortName: "Miami", Mascot: "Hurricanes", Abbreviation: "MIA", LogoURL: "https://espn/2390.png", Sport: "cbb"},
		{ID: "193", Name: "Miami (OH) RedHawks", ShortName: "Miami (OH)", Mascot: "RedHawks", Abbreviation: "M-OH", LogoURL: "https://espn/193.png", Sport: "cbb"},
		{ID: "23", Name: "San Jose State Spartans", ShortName: "San Jose State", Mascot: "Spartans", Abbreviation: "SJSU", LogoURL: "https://espn/23.png", Sport: "cbb"},
		{ID: "62", Name: "Hawai'i Rainbow Warriors", ShortName: "Hawaii", Mascot: "Rainbow Warriors", Abbreviation: "HAW", LogoURL: "https://espn/62.png", Sport: "cbb"},
		{ID: "2026", Name: "App State Mountaineers", ShortName: "App State", Mascot: "Mountaineers", Abbreviation: "APP", LogoURL: "https://espn/2026.png", Sport: "cbb"},
		{ID: "251", Name: "Texas Longhorns", ShortName: "Texas", Mascot: "Longhorns", Abbreviation: "TEX", LogoURL: "https://espn/251.png", Sport: "cbb"},
		{ID: "195", Name: "Ohio Bobcats", ShortName: "Ohio", Mascot: "Bobcats", Abbreviation: "OHIO", LogoURL: "https://espn/195.png", Sport: "cbb"},
		{ID: "153", Name: "North Carolina Tar Heels", ShortName: "North Carolina", Mascot: "Tar Heels", Abbreviation: "UNC", LogoURL: "https://espn/153.png", Sport: "cbb"},
		// Non-FBS CBB-only schools:
		{ID: "2640", Name: "Texas Southern Tigers", ShortName: "Texas Southern", Mascot: "Tigers", Abbreviation: "TXSO", LogoURL: "https://espn/2640.png", Sport: "cbb"},
		{ID: "194", Name: "Ohio State Buckeyes", ShortName: "Ohio State", Mascot: "Buckeyes", Abbreviation: "OSU", LogoURL: "https://espn/194.png", Sport: "cbb"},
		{ID: "2448", Name: "North Carolina A&T Aggies", ShortName: "North Carolina A&T", Mascot: "Aggies", Abbreviation: "NCAT", LogoURL: "https://espn/2448.png", Sport: "cbb"},
		{ID: "2086", Name: "Butler Bulldogs", ShortName: "Butler", Mascot: "Bulldogs", Abbreviation: "BUT", LogoURL: "https://espn/2086.png", Sport: "cbb"},
		{ID: "2507", Name: "Providence Friars", ShortName: "Providence", Mascot: "Friars", Abbreviation: "PROV", LogoURL: "https://espn/2507.png", Sport: "cbb"},
		{ID: "2250", Name: "Gonzaga Bulldogs", ShortName: "Gonzaga", Mascot: "Bulldogs", Abbreviation: "GONZ", LogoURL: "https://espn/2250.png", Sport: "cbb"},
		{ID: "222", Name: "Villanova Wildcats", ShortName: "Villanova", Mascot: "Wildcats", Abbreviation: "VILL", LogoURL: "https://espn/222.png", Sport: "cbb"},
	}

	merged, diag := mergeCollegeTeamsWithDiagnostics(pf, espn)
	if len(diag.unmatchedPF) != 0 {
		t.Fatalf("expected 0 unmatched PF teams, got %v", diag.unmatchedPF)
	}
	if len(merged) != len(espn) {
		t.Fatalf("expected %d total deduplicated teams, got %d", len(espn), len(merged))
	}

	byName := make(map[string]SportTeamOption, len(merged))
	for _, team := range merged {
		if _, dup := byName[team.Name]; dup {
			t.Fatalf("duplicate team name %q in merged list", team.Name)
		}
		byName[team.Name] = team
	}

	// Verify FBS schools keep PerfectFall identity + logo backfill.
	if conn, ok := byName["Connecticut"]; !ok || conn.ID != "Connecticut" || conn.Conference != "Big East" {
		t.Errorf("unexpected Connecticut entry: %+v", conn)
	}
	if _, dupUConn := byName["UConn"]; dupUConn {
		t.Errorf("UConn should have been deduplicated into Connecticut")
	}
	if mia, ok := byName["Miami"]; !ok || mia.LogoURL != "https://espn/2390.png" {
		t.Errorf("expected Miami logo backfilled from ESPN, got %+v", mia)
	}
	if mioh, ok := byName["Miami (OH)"]; !ok || mioh.LogoURL != "https://espn/193.png" {
		t.Errorf("expected Miami (OH) logo backfilled from ESPN, got %+v", mioh)
	}

	// Verify non-FBS CBB-only schools use ESPN ID, clean school Name, and "CBB Only" conference.
	for _, want := range []struct {
		name   string
		id     string
		mascot string
	}{
		{"Butler", "2086", "Bulldogs"},
		{"Providence", "2507", "Friars"},
		{"Gonzaga", "2250", "Bulldogs"},
		{"Villanova", "222", "Wildcats"},
		{"Texas Southern", "2640", "Tigers"},
		{"Ohio State", "194", "Buckeyes"},
		{"North Carolina A&T", "2448", "Aggies"},
	} {
		got, ok := byName[want.name]
		if !ok {
			t.Errorf("expected %q in merged list", want.name)
			continue
		}
		if got.ID != want.id || got.Mascot != want.mascot || got.Conference != CollegeCBBOnlyConference || got.Sport != "college" {
			t.Errorf("unexpected %q entry: %+v", want.name, got)
		}
	}

	// Verify alphabetical order.
	for i := 1; i < len(merged); i++ {
		if strings.ToLower(merged[i-1].Name) > strings.ToLower(merged[i].Name) {
			t.Errorf("list not sorted alphabetically at index %d: %q > %q", i, merged[i-1].Name, merged[i].Name)
		}
	}
}

func resetCollegeTeamsCacheForTest() {
	collegeTeamsCacheMu.Lock()
	collegeTeamsCache = collegeTeamsCacheEntry{}
	collegeTeamsCacheMu.Unlock()
}

func TestGetCollegeTeamsCacheAndFallback(t *testing.T) {
	origPF := fetchPerfectFallTeamsFunc
	origESPN := fetchESPNCBBTeamsFunc
	origNow := collegeTeamsNowFunc
	defer func() {
		fetchPerfectFallTeamsFunc = origPF
		fetchESPNCBBTeamsFunc = origESPN
		collegeTeamsNowFunc = origNow
		resetCollegeTeamsCacheForTest()
	}()

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	collegeTeamsNowFunc = func() time.Time { return now }

	t.Run("cold cache both fail returns error", func(t *testing.T) {
		resetCollegeTeamsCacheForTest()
		fetchPerfectFallTeamsFunc = func() (external.TeamList, error) { return nil, errors.New("pf down") }
		fetchESPNCBBTeamsFunc = func() ([]SportTeamOption, error) { return nil, errors.New("espn down") }

		if _, err := GetCollegeTeams(); err == nil {
			t.Fatal("expected error when both upstreams fail on cold cache")
		}
	})

	t.Run("cold cache partial failure caches short retry TTL and recovers", func(t *testing.T) {
		resetCollegeTeamsCacheForTest()
		pfCalls := 0
		espnCalls := 0
		fetchPerfectFallTeamsFunc = func() (external.TeamList, error) {
			pfCalls++
			return nil, errors.New("pf timeout")
		}
		fetchESPNCBBTeamsFunc = func() ([]SportTeamOption, error) {
			espnCalls++
			return []SportTeamOption{
				{ID: "2086", Name: "Butler Bulldogs", ShortName: "Butler", Mascot: "Bulldogs", Sport: "cbb"},
			}, nil
		}

		got, err := GetCollegeTeams()
		if err != nil {
			t.Fatalf("expected partial fallback without error, got %v", err)
		}
		if len(got) != 1 || got[0].Name != "Butler" {
			t.Fatalf("unexpected partial teams: %+v", got)
		}

		// Within 2m retry TTL -> served from cache without hitting upstreams again.
		now = now.Add(1 * time.Minute)
		if _, err := GetCollegeTeams(); err != nil {
			t.Fatalf("unexpected err on cached partial: %v", err)
		}
		if pfCalls != 1 || espnCalls != 1 {
			t.Fatalf("expected cached partial within retry TTL (calls pf=%d espn=%d)", pfCalls, espnCalls)
		}

		// After 2m retry TTL -> refreshes and recovers complete list.
		now = now.Add(2 * time.Minute)
		fetchPerfectFallTeamsFunc = func() (external.TeamList, error) {
			pfCalls++
			return external.TeamList{makePFTeam("Purdue", "Boilermakers", "Big Ten", "PUR", "")}, nil
		}
		fetchESPNCBBTeamsFunc = func() ([]SportTeamOption, error) {
			espnCalls++
			return []SportTeamOption{
				{ID: "2509", Name: "Purdue Boilermakers", ShortName: "Purdue", Mascot: "Boilermakers", Sport: "cbb"},
				{ID: "2086", Name: "Butler Bulldogs", ShortName: "Butler", Mascot: "Bulldogs", Sport: "cbb"},
			}, nil
		}
		got, err = GetCollegeTeams()
		if err != nil {
			t.Fatalf("expected recovery after retry TTL, got %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("expected 2 merged teams after recovery, got %d", len(got))
		}

		// Complete list stays cached for 24h; if refresh fails after 24h, stale complete list is preserved.
		now = now.Add(25 * time.Hour)
		fetchPerfectFallTeamsFunc = func() (external.TeamList, error) { return nil, errors.New("pf blip") }
		fetchESPNCBBTeamsFunc = func() ([]SportTeamOption, error) { return nil, errors.New("espn blip") }
		stale, err := GetCollegeTeams()
		if err != nil {
			t.Fatalf("expected stale complete cache fallback, got %v", err)
		}
		if len(stale) != 2 {
			t.Fatalf("expected 2 teams from stale complete cache, got %d", len(stale))
		}
	})
}

func TestLiveCollegeTeamsDedup(t *testing.T) {
	if os.Getenv("RUN_LIVE_DEDUP_TEST") != "1" {
		t.Skip("skipping live API dedup test (set RUN_LIVE_DEDUP_TEST=1 to run)")
	}
	_ = godotenv.Load("../../.env")

	pfTeams, err := fetchPerfectFallTeams()
	if err != nil {
		t.Fatalf("fetchPerfectFallTeams failed: %v", err)
	}
	espnCBB, err := GetESPNTeams("cbb")
	if err != nil {
		t.Fatalf("GetESPNTeams(cbb) failed: %v", err)
	}

	merged, diag := mergeCollegeTeamsWithDiagnostics(pfTeams, espnCBB)
	t.Logf("Live counts: PerfectFall=%d, ESPN_CBB=%d, Merged=%d, UnmatchedPF=%d",
		len(pfTeams), len(espnCBB), len(merged), len(diag.unmatchedPF))
	if len(diag.unmatchedPF) > 0 {
		t.Errorf("unmatched PerfectFall FBS schools (risk of duplicates): %v", diag.unmatchedPF)
	}

	seenID := make(map[string]bool, len(merged))
	seenNameMascot := make(map[string]bool, len(merged))
	var foundButler, foundProvidence bool
	for _, team := range merged {
		if seenID[strings.ToLower(team.ID)] {
			t.Errorf("duplicate ID in merged list: %q", team.ID)
		}
		seenID[strings.ToLower(team.ID)] = true

		key := normalizeCollegeName(team.Name + " " + team.Mascot)
		if seenNameMascot[key] {
			t.Errorf("duplicate Name+Mascot in merged list: %q (%+v)", key, team)
		}
		seenNameMascot[key] = true

		if team.Name == "Butler" && team.Conference == CollegeCBBOnlyConference && team.ID != "" {
			foundButler = true
		}
		if team.Name == "Providence" && team.Conference == CollegeCBBOnlyConference && team.ID != "" {
			foundProvidence = true
		}
	}
	if !foundButler {
		t.Errorf("expected Butler (CBB Only) in live merged list")
	}
	if !foundProvidence {
		t.Errorf("expected Providence (CBB Only) in live merged list")
	}
}
