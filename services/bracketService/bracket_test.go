package bracketService

import (
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func TestNextPowerOfTwoAndTotalRounds(t *testing.T) {
	cases := []struct {
		n      int
		size   int
		rounds int
	}{
		{4, 4, 2},
		{5, 8, 3},
		{6, 8, 3},
		{8, 8, 3},
		{9, 16, 4},
		{12, 16, 4},
		{16, 16, 4},
		{17, 32, 5},
		{32, 32, 5},
	}
	for _, tc := range cases {
		s := NextPowerOfTwo(tc.n)
		r := TotalRoundsForSize(s)
		if s != tc.size || r != tc.rounds {
			t.Errorf("n=%d: got size=%d rounds=%d, want size=%d rounds=%d", tc.n, s, r, tc.size, tc.rounds)
		}
	}
}

func TestStandardSeedOrder(t *testing.T) {
	s4 := StandardSeedOrder(4)
	want4 := []int{1, 4, 2, 3}
	for i := range want4 {
		if s4[i] != want4[i] {
			t.Fatalf("size 4: got %v, want %v", s4, want4)
		}
	}

	s8 := StandardSeedOrder(8)
	want8 := []int{1, 8, 4, 5, 2, 7, 3, 6}
	for i := range want8 {
		if s8[i] != want8[i] {
			t.Fatalf("size 8: got %v, want %v", s8, want8)
		}
	}

	s16 := StandardSeedOrder(16)
	if len(s16) != 16 || s16[0] != 1 || s16[8] != 2 {
		t.Fatalf("expected #1 in top half and #2 in bottom half for 16-seed bracket, got %v", s16)
	}

	s32 := StandardSeedOrder(32)
	if len(s32) != 32 || s32[0] != 1 || s32[16] != 2 {
		t.Fatalf("expected #1 in top half and #2 in bottom half for 32-seed bracket, got %v", s32)
	}
}

func TestBuildInitialMatches_ByesAndPropagation(t *testing.T) {
	// 6 entrants -> 8-bracket with top seeds #1 and #2 receiving Round 1 Byes into Round 2.
	entrants := make([]models.BracketEntrant, 6)
	for i := 0; i < 6; i++ {
		entrants[i] = models.BracketEntrant{
			Model:     gorm.Model{ID: uint(100 + i + 1)},
			BracketID: 1,
			Seed:      i + 1,
		}
	}

	matches := BuildInitialMatches(1, entrants, 8, true)
	if len(matches) != 7 {
		t.Fatalf("expected 7 matches for 8-bracket, got %d", len(matches))
	}

	// R1M1 is Seed 1 vs Seed 8 (nil) -> Bye with WinnerID = 101
	r1m1 := matches[0]
	if r1m1.Status != models.BracketMatchStatusBye || r1m1.WinnerID == nil || *r1m1.WinnerID != 101 {
		t.Fatalf("expected R1M1 bye for seed 1 (101), got %+v", r1m1)
	}
	// R1M2 is Seed 4 vs Seed 5 -> Open
	r1m2 := matches[1]
	if r1m2.Status != models.BracketMatchStatusOpen || r1m2.Entrant1ID == nil || r1m2.Entrant2ID == nil {
		t.Fatalf("expected R1M2 open matchup, got %+v", r1m2)
	}
	// R1M3 is Seed 2 vs Seed 7 (nil) -> Bye with WinnerID = 102
	r1m3 := matches[2]
	if r1m3.Status != models.BracketMatchStatusBye || r1m3.WinnerID == nil || *r1m3.WinnerID != 102 {
		t.Fatalf("expected R1M3 bye for seed 2 (102), got %+v", r1m3)
	}

	// R2M1 (matches[4]) should already have Entrant1ID = 101
	r2m1 := matches[4]
	if r2m1.Round != 2 || r2m1.MatchNumber != 1 || r2m1.Entrant1ID == nil || *r2m1.Entrant1ID != 101 {
		t.Fatalf("expected R2M1 Entrant1ID=101 propagated from bye, got %+v", r2m1)
	}
	// R2M2 (matches[5]) should already have Entrant1ID = 102
	r2m2 := matches[5]
	if r2m2.Round != 2 || r2m2.MatchNumber != 2 || r2m2.Entrant1ID == nil || *r2m2.Entrant1ID != 102 {
		t.Fatalf("expected R2M2 Entrant1ID=102 propagated from bye, got %+v", r2m2)
	}
}

func TestSuggestedOddsAndChallengeScoring(t *testing.T) {
	o1, o2 := SuggestedMatchupOdds(1, 8, "equal")
	if o1 != -110 || o2 != -110 {
		t.Fatalf("expected -110/-110 for equal preset, got %d/%d", o1, o2)
	}

	fav, dog := SuggestedMatchupOdds(1, 8, "seed_weighted")
	if fav >= -100 || dog <= 100 {
		t.Fatalf("expected favorite (< -100) and underdog (> +100) for seed 1 vs 8, got %d / %d", fav, dog)
	}

	entrants := []models.BracketEntrant{
		{Model: gorm.Model{ID: 1}, Seed: 1, Name: "A"},
		{Model: gorm.Model{ID: 2}, Seed: 2, Name: "B"},
		{Model: gorm.Model{ID: 3}, Seed: 3, Name: "C"},
		{Model: gorm.Model{ID: 4}, Seed: 4, Name: "D"},
	}
	eqFutures := SuggestedFuturesOdds(entrants, "equal")
	if eqFutures[1] != 280 || eqFutures[4] != 280 {
		t.Fatalf("expected +280 equal futures odds for 4 entrants, got %+v", eqFutures)
	}
	seedFutures := SuggestedFuturesOdds(entrants, "seed_weighted")
	if seedFutures[1] >= seedFutures[4] {
		t.Fatalf("expected seed #1 lower odds than seed #4, got #1=%d #4=%d", seedFutures[1], seedFutures[4])
	}

	// Score escalating rounds: R1=1, R2=2, R3=4
	elimRound := 1
	entrants[1].EliminatedRound = &elimRound // Entrant 2 eliminated in R1
	w1 := uint(1)
	w4 := uint(4)
	matches := []models.BracketMatch{
		{Round: 1, MatchNumber: 1, Status: models.BracketMatchStatusCompleted, WinnerID: &w1},
		{Round: 1, MatchNumber: 2, Status: models.BracketMatchStatusCompleted, WinnerID: &w4},
		{Round: 2, MatchNumber: 1, Status: models.BracketMatchStatusOpen},
	}
	picks := map[string]uint{
		"R1M1": 1, // +1 correct
		"R1M2": 2, // wrong (0 pts, eliminated)
		"R2M1": 1, // still alive (+2 maxPossible)
	}
	score, correct, maxPos := ScoreChallengePicks(picks, matches, entrants, 2)
	if score != 1 || correct != 1 || maxPos != 3 {
		t.Fatalf("got score=%d correct=%d maxPos=%d, want 1/1/3", score, correct, maxPos)
	}
}

func TestResolveBracketBetChannel(t *testing.T) {
	// Always prefers guild.BetChannelID even when bracket.ChannelID (announcements) is set
	g := &models.Guild{BetChannelID: "bet-chan-1"}
	b := &models.Bracket{ChannelID: "announce-chan-1"}
	ch, err := resolveBracketBetChannel(g, b)
	if err != nil || ch != "bet-chan-1" {
		t.Fatalf("expected bet-chan-1, got ch=%q err=%v", ch, err)
	}

	// Falls back to bracket.ChannelID if BetChannelID is empty
	gNoBet := &models.Guild{BetChannelID: ""}
	ch, err = resolveBracketBetChannel(gNoBet, b)
	if err != nil || ch != "announce-chan-1" {
		t.Fatalf("expected fallback announce-chan-1, got ch=%q err=%v", ch, err)
	}

	// Returns error if neither channel is configured
	if _, err := resolveBracketBetChannel(&models.Guild{}, &models.Bracket{}); err == nil {
		t.Fatal("expected error when neither BetChannelID nor bracket.ChannelID is set")
	}
}

func TestBracketPortalButtonsDeepLink(t *testing.T) {
	rows := bracketPortalButtons("en", "123456", 42)
	if len(rows) != 1 {
		t.Fatalf("expected 1 action row, got %d", len(rows))
	}
	row := rows[0].(discordgo.ActionsRow)
	if len(row.Components) != 2 {
		t.Fatalf("expected 2 buttons, got %d", len(row.Components))
	}
	launchBtn := row.Components[0].(discordgo.Button)
	if launchBtn.CustomID != common.LaunchActivityCustomID {
		t.Fatalf("expected launch CustomID %q, got %q", common.LaunchActivityCustomID, launchBtn.CustomID)
	}
	portalBtn := row.Components[1].(discordgo.Button)
	if !strings.HasSuffix(portalBtn.URL, "/servers/123456/brackets/42") {
		t.Fatalf("expected portal URL to end with /servers/123456/brackets/42, got %q", portalBtn.URL)
	}

	emptyRows := bracketPortalButtons("en", "123456", 0)
	emptyPortalBtn := emptyRows[0].(discordgo.ActionsRow).Components[1].(discordgo.Button)
	if strings.Contains(emptyPortalBtn.URL, "/brackets/") {
		t.Fatalf("expected no bracket ID suffix when bracketID=0, got %q", emptyPortalBtn.URL)
	}
	if !strings.HasSuffix(emptyPortalBtn.URL, "/servers/123456/brackets") {
		t.Fatalf("expected portal URL to end with /servers/123456/brackets, got %q", emptyPortalBtn.URL)
	}
}
