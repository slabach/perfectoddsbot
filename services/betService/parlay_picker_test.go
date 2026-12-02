package betService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

func makeTestBets(n int) []models.Bet {
	bets := make([]models.Bet, 0, n)
	for i := 1; i <= n; i++ {
		bets = append(bets, models.Bet{
			ID:          uint(i),
			Description: fmt.Sprintf("Game %d Spread", i),
			Option1:     fmt.Sprintf("Team A%d", i),
			Option2:     fmt.Sprintf("Team B%d", i),
			Odds1:       -110,
			Odds2:       110,
			Active:      true,
		})
	}
	return bets
}

func assertValidDiscordRows(t *testing.T, components []discordgo.MessageComponent) {
	t.Helper()
	if len(components) > 5 {
		t.Fatalf("exceeds Discord 5 ActionRow limit: got %d", len(components))
	}
	for rIdx, comp := range components {
		row, ok := comp.(discordgo.ActionsRow)
		if !ok {
			t.Fatalf("component %d is not an ActionsRow", rIdx)
		}
		if len(row.Components) < 1 || len(row.Components) > 5 {
			t.Errorf("row %d has %d components (Discord requires 1..5)", rIdx, len(row.Components))
		}
		for bIdx, c := range row.Components {
			if btn, isBtn := c.(discordgo.Button); isBtn {
				if len([]rune(btn.Label)) > 80 || !utf8.ValidString(btn.Label) {
					t.Errorf("row %d btn %d label invalid (len=%d valid=%v): %q", rIdx, bIdx, len([]rune(btn.Label)), utf8.ValidString(btn.Label), btn.Label)
				}
				if btn.Style != discordgo.LinkButton && len(btn.CustomID) > 100 {
					t.Errorf("row %d btn %d customID too long (%d)", rIdx, bIdx, len(btn.CustomID))
				}
			}
		}
	}
}

func TestFormatParlayOdds(t *testing.T) {
	tests := []struct {
		multiplier float64
		want       string
	}{
		{6.95, "+595 (6.95x)"},
		{2.0, "+100 (2.00x)"},
		{1.5, "-200 (1.50x)"},
		{3.6446, "+264 (3.64x)"},
	}
	for _, tt := range tests {
		got := common.FormatParlayOdds(tt.multiplier)
		if got != tt.want {
			t.Errorf("FormatParlayOdds(%.4f) = %q, want %q", tt.multiplier, got, tt.want)
		}
	}
}

func TestParlayBoard_62OpenBetsRespectsDiscordLimits(t *testing.T) {
	bets := makeTestBets(62)
	sess := &ParlaySlipSession{
		GuildID: "1308644853676118127",
		Stage:   "board",
		Page:    0,
		Legs:    []ParlaySlipLeg{},
	}

	data := buildParlayBoardResponseData("123456789012345678", sess, bets, "")
	assertValidDiscordRows(t, data.Components)

	// 4 matchups = 2 rows of 4 buttons + 1 nav row + 1 cancel/portal row = 4 rows
	if len(data.Components) != 4 {
		t.Fatalf("expected 4 action rows on full 4-bet board page, got %d", len(data.Components))
	}
	if len(data.Embeds[0].Fields) != 4 {
		t.Fatalf("expected 4 inline matchup fields, got %d", len(data.Embeds[0].Fields))
	}

	navRow := data.Components[2].(discordgo.ActionsRow)
	prevBtn := navRow.Components[0].(discordgo.Button)
	nextBtn := navRow.Components[1].(discordgo.Button)
	reviewBtn := navRow.Components[3].(discordgo.Button)
	if !prevBtn.Disabled {
		t.Errorf("expected Prev disabled on page 0")
	}
	if nextBtn.Disabled {
		t.Errorf("expected Next enabled on page 0 of 16")
	}
	if !reviewBtn.Disabled {
		t.Errorf("expected Review Slip disabled with 0 legs")
	}

	portalRow := data.Components[3].(discordgo.ActionsRow)
	linkBtn := portalRow.Components[1].(discordgo.Button)
	if linkBtn.Style != discordgo.LinkButton || !strings.Contains(linkBtn.URL, "guild=1308644853676118127&tab=betting") {
		t.Errorf("unexpected portal link button: %+v", linkBtn)
	}
}

func TestParlayBoard_PickedButtonsTurnGreenAndSearchWorks(t *testing.T) {
	bets := makeTestBets(40)
	bets[0].Description = "Ohio State @ Michigan — Spread"
	bets[0].Option1 = "Ohio State -6.5"
	bets[0].Option2 = "Michigan +6.5"

	sess := &ParlaySlipSession{
		GuildID: "g1",
		Stage:   "board",
		Legs: []ParlaySlipLeg{
			{BetID: 1, Option: 1, Description: bets[0].Description, Option1: bets[0].Option1, Option2: bets[0].Option2, Odds1: -110, Odds2: 110, OptionName: bets[0].Option1, AmericanOdds: -110},
			{BetID: 2, Option: 2, Description: bets[1].Description, Option1: bets[1].Option1, Option2: bets[1].Option2, Odds1: -110, Odds2: 110, OptionName: bets[1].Option2, AmericanOdds: 110},
		},
	}

	data := buildParlayBoardResponseData("1234567890", sess, bets, "")
	assertValidDiscordRows(t, data.Components)

	row0 := data.Components[0].(discordgo.ActionsRow)
	bet1Opt1 := row0.Components[0].(discordgo.Button)
	bet1Opt2 := row0.Components[1].(discordgo.Button)
	bet2Opt1 := row0.Components[2].(discordgo.Button)
	bet2Opt2 := row0.Components[3].(discordgo.Button)
	if bet1Opt1.Style != discordgo.SuccessButton || bet1Opt2.Style == discordgo.SuccessButton {
		t.Errorf("expected bet 1 option 1 green, got %v / %v", bet1Opt1.Style, bet1Opt2.Style)
	}
	if bet2Opt2.Style != discordgo.SuccessButton || bet2Opt1.Style == discordgo.SuccessButton {
		t.Errorf("expected bet 2 option 2 green, got %v / %v", bet2Opt1.Style, bet2Opt2.Style)
	}

	navRow := data.Components[2].(discordgo.ActionsRow)
	reviewBtn := navRow.Components[3].(discordgo.Button)
	if reviewBtn.Disabled {
		t.Errorf("expected Review Slip enabled with 2 legs")
	}

	// Search filter matches Ohio State + adds Clear Filter button (5 buttons in navRow <= 5)
	sess.SearchQuery = "ohio"
	filtered := buildParlayBoardResponseData("1234567890", sess, bets, "")
	assertValidDiscordRows(t, filtered.Components)
	if len(filtered.Embeds[0].Fields) != 1 {
		t.Fatalf("expected 1 matching field for 'ohio', got %d", len(filtered.Embeds[0].Fields))
	}

	// Zero matches omits matchup rows cleanly
	sess.SearchQuery = "no-such-matchup-xyz"
	empty := buildParlayBoardResponseData("1234567890", sess, bets, "")
	assertValidDiscordRows(t, empty.Components)
	if len(empty.Components) != 2 {
		t.Fatalf("expected 2 rows (nav + cancel/portal) on 0 search matches, got %d", len(empty.Components))
	}
}

func TestParlayReview_8LegsFitsExactly5DiscordRows(t *testing.T) {
	legs := make([]ParlaySlipLeg, 0, MaxParlayLegs)
	for i := 1; i <= MaxParlayLegs; i++ {
		legs = append(legs, ParlaySlipLeg{
			BetID:        uint(i),
			Option:       (i % 2) + 1,
			Description:  fmt.Sprintf("Game %d Spread", i),
			Option1:      fmt.Sprintf("Home %d", i),
			Option2:      fmt.Sprintf("Away %d", i),
			Odds1:        -110,
			Odds2:        110,
			OptionName:   fmt.Sprintf("Pick %d", i),
			AmericanOdds: -110,
		})
	}
	sess := &ParlaySlipSession{GuildID: "g1", Stage: "review", Legs: legs}

	data := buildParlayReviewResponseData("1234567890", sess, "")
	assertValidDiscordRows(t, data.Components)

	// 8 legs = 4 rows of 4 buttons + 1 final control row = exactly 5 rows (Discord max)
	if len(data.Components) != 5 {
		t.Fatalf("expected exactly 5 action rows for 8 legs, got %d", len(data.Components))
	}
	if len(data.Embeds[0].Fields) != 8 {
		t.Fatalf("expected 8 leg fields, got %d", len(data.Embeds[0].Fields))
	}
	if !strings.Contains(data.Embeds[0].Description, "Combined Odds:") {
		t.Errorf("expected Combined Odds in review embed, got: %s", data.Embeds[0].Description)
	}
}

func TestParlayBoard_SanitizesLongUTF8Labels(t *testing.T) {
	bets := []models.Bet{
		{
			ID:          7,
			Description: "   ",
			Option1:     strings.Repeat("🏈", 110),
			Option2:     strings.Repeat("é", 120),
			Odds1:       -110,
			Odds2:       110,
			Active:      true,
		},
	}
	sess := &ParlaySlipSession{GuildID: "g1", Stage: "board"}
	data := buildParlayBoardResponseData("1234567890", sess, bets, "")
	assertValidDiscordRows(t, data.Components)
	if !strings.Contains(data.Embeds[0].Fields[0].Name, "Bet #7") {
		t.Errorf("expected fallback Bet #7 in field name, got %q", data.Embeds[0].Fields[0].Name)
	}
}

func TestBuildParlayTicketEmbed(t *testing.T) {
	b1 := models.Bet{ID: 1, Description: "Ohio State @ Michigan", Option1: "Ohio State -6.5", Option2: "Michigan +6.5", Odds1: -110, Odds2: -110}
	b2 := models.Bet{ID: 2, Description: "Duke @ UNC", Option1: "Duke ML", Option2: "UNC ML", Odds1: 145, Odds2: -170}
	parlay := models.Parlay{
		ID:        99,
		Amount:    100,
		TotalOdds: common.CalculateParlayOddsMultiplier([]int{-110, 145}),
		ParlayEntries: []models.ParlayEntry{
			{BetID: 1, Bet: b1, SelectedOption: 1, AmericanOdds: -110},
			{BetID: 2, Bet: b2, SelectedOption: 1, AmericanOdds: 145},
		},
	}

	embed := BuildParlayTicketEmbed("<@123>", parlay, map[uint]models.Bet{1: b1, 2: b2})
	if !strings.Contains(embed.Title, "2-Leg Parlay") {
		t.Errorf("unexpected title: %s", embed.Title)
	}
	if !strings.Contains(embed.Description, "<@123>") ||
		!strings.Contains(embed.Description, "Ohio State -6.5") ||
		!strings.Contains(embed.Description, "Duke ML") ||
		!strings.Contains(embed.Description, "+") {
		t.Errorf("unexpected ticket embed description: %s", embed.Description)
	}
}

func TestEvaluateParlayLegWin(t *testing.T) {
	s75 := -7.5
	s55 := -5.5

	tests := []struct {
		name          string
		bet           models.Bet
		entry         models.ParlayEntry
		winningOption int
		scoreDiff     int
		want          bool
	}{
		{
			name:          "custom bet manually resolved (scoreDiff=0) — picked winning option 2 wins",
			bet:           models.Bet{ID: 1, Spread: nil},
			entry:         models.ParlayEntry{SelectedOption: 2},
			winningOption: 2,
			scoreDiff:     0,
			want:          true,
		},
		{
			name:          "custom bet manually resolved (scoreDiff=0) — picked losing option 1 loses",
			bet:           models.Bet{ID: 1, Spread: nil},
			entry:         models.ParlayEntry{SelectedOption: 1},
			winningOption: 2,
			scoreDiff:     0,
			want:          false,
		},
		{
			name:          "tie with no winner (winningOption=0, scoreDiff=0) loses",
			bet:           models.Bet{ID: 1, Spread: nil},
			entry:         models.ParlayEntry{SelectedOption: 1},
			winningOption: 0,
			scoreDiff:     0,
			want:          false,
		},
		{
			name:          "sports moneyline (scoreDiff!=0) — picked winning option wins",
			bet:           models.Bet{ID: 2, Spread: nil},
			entry:         models.ParlayEntry{SelectedOption: 1},
			winningOption: 1,
			scoreDiff:     10,
			want:          true,
		},
		{
			name:          "ATS bet resolved with scoreDiff uses entry locked spread",
			bet:           models.Bet{ID: 3, Spread: &s55},
			entry:         models.ParlayEntry{SelectedOption: 1, Spread: &s75},
			winningOption: 1,
			scoreDiff:     6,
			want:          false,
		},
		{
			name:          "ATS bet manually resolved (scoreDiff=0) uses explicit winningOption",
			bet:           models.Bet{ID: 3, Spread: &s75},
			entry:         models.ParlayEntry{SelectedOption: 2, Spread: &s75},
			winningOption: 2,
			scoreDiff:     0,
			want:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluateParlayLegWin(tt.bet, tt.entry, tt.winningOption, tt.scoreDiff)
			if got != tt.want {
				t.Errorf("evaluateParlayLegWin() = %v, want %v", got, tt.want)
			}
		})
	}
}
