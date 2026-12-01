package watchlistService

import (
	"perfectOddsBot/models"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestComputeParimutuelPayouts(t *testing.T) {
	// Empty pool
	empty := ComputeParimutuelPayouts(nil, 10)
	if empty.TotalPool != 0 || len(empty.Payouts) != 0 {
		t.Fatalf("expected empty summary, got %+v", empty)
	}

	// Multiple winners split entire pot proportionally (100 + 50 on winner #10, 150 on loser #20 => 300 pot)
	wagers := []models.WatchlistSpinWager{
		{ID: 1, UserID: 1, DiscordID: "u1", WatchlistItemID: 10, Amount: 100},
		{ID: 2, UserID: 2, DiscordID: "u2", WatchlistItemID: 10, Amount: 50},
		{ID: 3, UserID: 3, DiscordID: "u3", WatchlistItemID: 20, Amount: 150},
	}
	res := ComputeParimutuelPayouts(wagers, 10)
	if res.RefundedAll || res.TotalPool != 300 || res.WinningStake != 150 || res.WinningWagerCnt != 2 || res.LosingWagerCnt != 1 {
		t.Fatalf("unexpected parimutuel summary: %+v", res)
	}
	if len(res.Payouts) != 2 || res.Payouts[0].Payout != 200.0 || res.Payouts[1].Payout != 100.0 {
		t.Fatalf("expected payouts [200.0, 100.0], got %+v", res.Payouts)
	}

	// Zero winners => 100% refund to every wagerer
	noWinners := ComputeParimutuelPayouts(wagers, 99)
	if !noWinners.RefundedAll || len(noWinners.Payouts) != 3 {
		t.Fatalf("expected RefundedAll with 3 refunds, got %+v", noWinners)
	}
	for idx, p := range noWinners.Payouts {
		if !p.IsRefund || p.Payout != wagers[idx].Amount {
			t.Errorf("wager %d expected refund %.1f, got %+v", idx, wagers[idx].Amount, p)
		}
	}
}

func TestEvaluateRatingOverUnder(t *testing.T) {
	if got := EvaluateRatingOverUnder(8.2, 7.5); got != 1 {
		t.Errorf("8.2 vs 7.5 = %d, want 1 (Over)", got)
	}
	if got := EvaluateRatingOverUnder(6.9, 7.5); got != 2 {
		t.Errorf("6.9 vs 7.5 = %d, want 2 (Under)", got)
	}
	if got := EvaluateRatingOverUnder(7.5, 7.5); got != 0 {
		t.Errorf("7.5 vs 7.5 = %d, want 0 (Push)", got)
	}
	if got := EvaluateRatingOverUnder(7.49, 7.5); got != 0 {
		t.Errorf("7.49 (rounds 7.5) vs 7.5 = %d, want 0 (Push)", got)
	}
}

func TestBuildSpinPoolEmbedAndComponents(t *testing.T) {
	list := &models.WatchlistList{ID: 1, Name: "Movie Club"}
	candidates := []models.WatchlistItem{
		{ID: 10, Title: "Dune", AddedByUsername: "Byron"},
		{ID: 20, Title: "Matrix", AddedByUsername: "Frog"},
	}
	pool := &models.WatchlistSpinPool{ID: 3, ListID: 1, TotalPool: 250}
	wagers := []models.WatchlistSpinWager{
		{ID: 1, DiscordID: "u1", WatchlistItemID: 10, Amount: 100},
		{ID: 2, DiscordID: "u2", WatchlistItemID: 20, Amount: 150},
	}

	openRows := BuildSpinPoolComponents(pool, candidates)
	if len(openRows) != 2 { // select menu + admin controls
		t.Fatalf("expected 2 component rows for open pool, got %d", len(openRows))
	}

	pool.Locked = true
	lockedRows := BuildSpinPoolComponents(pool, candidates)
	if len(lockedRows) != 1 { // admin cancel row only
		t.Fatalf("expected 1 component row for locked pool, got %d", len(lockedRows))
	}

	winID := uint(10)
	pool.Resolved = true
	pool.WinnerItemID = &winID
	summary := ComputeParimutuelPayouts(wagers, 10)
	embed := BuildSpinPoolEmbed(list, pool, candidates, wagers, &summary)
	if !strings.Contains(embed.Description, "Settled") || !strings.Contains(embed.Description, "Dune") {
		t.Errorf("unexpected settled pool embed description: %q", embed.Description)
	}
	if resolvedRows := BuildSpinPoolComponents(pool, candidates); len(resolvedRows) != 0 {
		t.Errorf("expected 0 component rows for resolved pool, got %d", len(resolvedRows))
	}
}

func TestRatingOUBetEmbedAndComponents(t *testing.T) {
	item := &models.WatchlistItem{
		ID:                   42,
		Title:                "The Big Lebowski",
		ExternalRating:       8.1,
		ExternalRatingSource: "imdb",
		PosterURL:            "https://example.com/poster.jpg",
	}
	closesAt := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)

	openEmbed := BuildRatingOUBetEmbed(item, "Watchlist", 8.1, -110, -110, &closesAt, false)
	if !strings.Contains(openEmbed.Description, "Server Avg Rating for The Big Lebowski — Over or Under 8.1?") {
		t.Errorf("unexpected open embed description: %q", openEmbed.Description)
	}
	if !strings.Contains(openEmbed.Description, "(IMDb: 8.1)") {
		t.Errorf("expected IMDb reference in open embed description: %q", openEmbed.Description)
	}
	if len(openEmbed.Fields) != 3 || !strings.Contains(openEmbed.Fields[2].Name, "Betting Closes") {
		t.Fatalf("expected 3 fields including Betting Closes, got %d", len(openEmbed.Fields))
	}

	openRows := GetRatingOUBetComponents("Over 8.1", "Under 8.1", 99, false)
	if len(openRows) != 1 {
		t.Fatalf("expected single component row for open Rating O/U bet, got %d", len(openRows))
	}
	row := openRows[0].(discordgo.ActionsRow)
	if len(row.Components) != 3 {
		t.Fatalf("expected 3 buttons (Over, Under, Resolve Bet) with no Close Betting button, got %d", len(row.Components))
	}
	resolveBtn := row.Components[2].(discordgo.Button)
	if resolveBtn.Label != "Resolve Bet" || resolveBtn.CustomID != "wl_bet_autoresolve_99" {
		t.Errorf("unexpected resolve button: label=%q customID=%q", resolveBtn.Label, resolveBtn.CustomID)
	}

	closedEmbed := BuildRatingOUBetEmbed(item, "Watchlist", 8.1, -110, -110, &closesAt, true)
	if !strings.Contains(closedEmbed.Title, "Betting Closed") {
		t.Errorf("expected closed title, got %q", closedEmbed.Title)
	}
	closedRows := GetRatingOUBetComponents("Over 8.1", "Under 8.1", 99, true)
	if len(closedRows) != 1 {
		t.Fatalf("expected 1 component row for closed Rating O/U bet, got %d", len(closedRows))
	}
	closedRow := closedRows[0].(discordgo.ActionsRow)
	if len(closedRow.Components) != 1 {
		t.Fatalf("expected only Resolve Bet button after wagering closes, got %d", len(closedRow.Components))
	}
	closedResolveBtn := closedRow.Components[0].(discordgo.Button)
	if closedResolveBtn.CustomID != "wl_bet_autoresolve_99" {
		t.Errorf("unexpected closed resolve button CustomID: %q", closedResolveBtn.CustomID)
	}
}
